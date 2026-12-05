// Package httplisten 是 http_bind_worker 的控制面实现（profile 驱动的 v2）。
//
// 所有控制面请求使用 profile 指定的 beacon id 头、信封字段与编码；
// 载荷为 AES-256-GCM 密封的 JSON，时间戳与 nonce 用于防重放。
package httplisten

import (
	"crypto/rsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/httpworker/lateral"
	"xuantong/pkg/beaconprofile"
	"xuantong/pkg/httplimit"
	"xuantong/sdk/beaconcrypto"
)

const rehandshakeHdr = "X-VB-Rehandshake"

// MaxEnvelopeSize 是控制面伪装信封的体积上限。
//
// 信封只承载主机信息、进程快照与任务载荷（KB 级），1 MiB 绰绰有余。
// 此前 readEnvelope 用无界的 ShouldBindJSON 读整个请求体，且握手路径
// 在 RSA 校验之前就读取——未认证请求即可用超大 body 把进程 OOM。
const MaxEnvelopeSize = 1 << 20

// ErrReplay 表示 nonce 重放或时间戳越界。
var ErrReplay = errors.New("replayed or stale payload")

// Handler 持有控制面需要的依赖。
type Handler struct {
	// profile 是当前生效的塑形配置。
	//
	// 节点装配期会换掉它，因此用原子指针持有：换指针是原子的，
	// 请求处理中读到的要么是旧配置、要么是新配置，不会读到中间态。
	profile atomic.Pointer[beaconprofile.Profile]

	RSAKey *rsa.PrivateKey
	Hosts  *hostmgr.Manager
	DB     *gorm.DB
	Logf   func(path, msg string)

	// HandshakeLimiter 是握手路径的来源限流器。
	//
	// 握手是控制面上唯一「未认证即可触发昂贵计算」的路径：任何能连到监听
	// 端口的人都能驱动一次 2048 位 RSA 私钥运算（单次约 1–3 毫秒），
	// 几十个并发连接就能把节点 CPU 打满。没有限流时，这种攻击在操作员的
	// 系统日志里完全不可见（失败分支不写日志）。
	//
	// 零值表示不限流：直接构造 Handler 的测试代码不必关心这件事，
	// 生产装配必须注入。
	HandshakeLimiter *httplimit.RateLimiter

	// MaxHosts 是受控主机台账的行数上限；<=0 表示不限制。
	MaxHosts int

	// PayloadSecret 是监听器秘密（32 字节原始值）：握手时用它从后端上报的
	// 载荷标识重新派生载荷密钥并校验载荷证明。
	//
	// 为空表示监听器未完成正常启动初始化——此时**任何**新格式握手都会被拒绝
	// （拿不到判据就不放行）。它绝不进后门配置、绝不进日志、绝不进 meta_json。
	PayloadSecret []byte

	// Lateral 是横向链路管理器；nil 表示节点未启用横向链路。
	Lateral *lateral.Manager

	// rejects 保留最近被拒绝的握手，随 GetStatus 的 detail_json 上报。
	// 握手失败的后门不会留下主机记录，这里是操作员唯一能看到原因的入口
	// （最常见的是目标机时钟偏差导致时间戳越界）。
	rejects rejectRing
}

// SetProfile 热替换生效的塑形配置。
//
// 下发方在写入前已做校验与影响分类，这里只负责换指针。
func (h *Handler) SetProfile(p beaconprofile.Profile) {
	h.profile.Store(&p)
}

// Profile 返回当前生效的塑形配置快照。
func (h *Handler) Profile() beaconprofile.Profile {
	if p := h.profile.Load(); p != nil {
		return *p
	}
	return beaconprofile.Profile{}
}

// proofRequired 报告是否强制要求载荷证明。
//
// 判定以当前生效的 profile 为准：塑形配置由节点本地配置装配，证明模式随配置变。
// 缺省即 required：只有显式配成 optional 才放行无证明的存量载荷握手。
func (h *Handler) proofRequired() bool {
	return h.Profile().Crypto.PayloadProof != beaconprofile.PayloadProofOptional
}

// bindStrict 报告是否按严格绑定策略处理载荷标识换主机标识的握手。
//
// 同样以当前生效的 profile 为准（profile 为空时按缺省 loose 处理）。
func (h *Handler) bindStrict() bool {
	return h.Profile().Crypto.PayloadBind == beaconprofile.PayloadBindStrict
}

func (h *Handler) log(path, msg string) {
	if h.Logf != nil {
		h.Logf(path, msg)
	}
}

type sealedPayload struct {
	TS int64           `json:"ts"`
	D  json.RawMessage `json:"d,omitempty"`
}

func aad(op, dir, beaconID string) []byte {
	return []byte("vb2|" + op + "|" + dir + "|" + beaconID)
}

func (h *Handler) beaconID(c *gin.Context) string {
	return c.GetHeader(h.Profile().Crypto.IDHeader)
}

func (h *Handler) applyResponseHeaders(c *gin.Context) {
	for k, v := range h.Profile().Response.Headers {
		c.Header(k, v)
	}
}

// readEnvelope 取出请求里的上行数据字段。
//
// POST 从请求体的伪装信封里取；GET 形态（心跳）没有请求体，密封数据直接放
// query 参数——参数名取自 profile 的 shapes.heartbeat.query_field。
func (h *Handler) readEnvelope(c *gin.Context) (string, error) {
	p := h.Profile()
	if c.Request.Method == http.MethodGet {
		field := p.Shapes.Heartbeat.QueryField
		data := c.Query(field)
		if data == "" {
			return "", fmt.Errorf("缺少 query 参数 %s", field)
		}
		return data, nil
	}
	// 先按长度拒绝超限请求，再把读取量卡死在上限内。
	if !httplimit.MaxBytes(c, MaxEnvelopeSize) {
		return "", errors.New("请求体过大")
	}
	var raw map[string]json.RawMessage
	if err := c.ShouldBindJSON(&raw); err != nil {
		return "", err
	}
	v, ok := raw[p.Envelope.RequestDataField]
	if !ok {
		return "", fmt.Errorf("缺少请求数据字段 %s", p.Envelope.RequestDataField)
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return "", err
	}
	return s, nil
}

func (h *Handler) writeEnvelope(c *gin.Context, status int, dataField, msg string) {
	p := h.Profile()
	h.applyResponseHeaders(c)
	body := map[string]string{
		p.Envelope.ResponseUserField: "test",
		p.Envelope.ResponseDataField: dataField,
		p.Envelope.MsgField:          msg,
		p.Envelope.StatusField:       fmt.Sprintf("%d", status),
	}
	// 响应伪装字段：与信封字段同名时跳过，避免改写后门要解析的字段。
	for k, v := range p.Response.ExtraFields {
		if _, taken := body[k]; taken {
			continue
		}
		body[k] = v
	}
	c.JSON(status, body)
}

func (h *Handler) writeError(c *gin.Context, status int, msg string) {
	h.writeEnvelope(c, status, "", msg)
}

func (h *Handler) invalidSession(c *gin.Context) {
	h.applyResponseHeaders(c)
	c.Header(rehandshakeHdr, "1")
	h.writeEnvelope(c, h.Profile().Response.StatusInvalidSession, "", "session invalid")
}

func (h *Handler) sessionKey(c *gin.Context) (string, []byte, bool) {
	id := h.beaconID(c)
	if id == "" {
		return "", nil, false
	}
	key, ok := h.Hosts.SessionKey(id)
	if !ok {
		return id, nil, false
	}
	return id, key, true
}

// readSealedBlob 读取请求信封并按 profile 解码，返回待解封的密文 blob。
//
// 请求体只能读一次，因此上线流程需要用多把候选密钥尝试时，先把 blob 读出来，
// 再依次交给 openSealed。
func (h *Handler) readSealedBlob(c *gin.Context) ([]byte, error) {
	dataField, err := h.readEnvelope(c)
	if err != nil {
		return nil, err
	}
	blob, err := h.Profile().Decode(dataField)
	if err != nil {
		return nil, fmt.Errorf("解码失败：%w", err)
	}
	if len(blob) < 12+16 {
		return nil, fmt.Errorf("密文过短")
	}
	return blob, nil
}

// openSealed 用给定密钥解封 blob，并校验时间戳窗口与 nonce 防重放。
//
// 返回 ErrReplay 表示时间戳越界或 nonce 重放——这类失败与"密钥不对"性质不同：
// 换一把密钥重试也不会通过。
func (h *Handler) openSealed(blob, key []byte, op, beaconID string) (json.RawMessage, error) {
	if len(blob) < 12+16 {
		return nil, fmt.Errorf("密文过短")
	}
	nonce := blob[:12]
	plain, err := beaconcrypto.OpenGCM(key, blob, aad(op, "req", beaconID))
	if err != nil {
		return nil, fmt.Errorf("GCM 校验失败：%w", err)
	}
	plain, err = beaconcrypto.UnpadFrame(plain, h.Profile().Padding.MaxBytes)
	if err != nil {
		return nil, err
	}
	var sealed sealedPayload
	if err := json.Unmarshal(plain, &sealed); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	p := h.Profile()
	skew := int64(p.Crypto.TimestampSkewSeconds)
	if skew > 0 && (sealed.TS < now-skew || sealed.TS > now+skew) {
		return nil, fmt.Errorf("%w: timestamp out of window", ErrReplay)
	}
	ttl := time.Duration(p.Crypto.ReplayTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if !h.Hosts.CheckNonce(beaconID, hex.EncodeToString(nonce), ttl) {
		return nil, fmt.Errorf("%w: nonce", ErrReplay)
	}
	return sealed.D, nil
}

// decodeSealed 读出请求并解出 GCM 明文，同时校验时间戳/nonce。
func (h *Handler) decodeSealed(c *gin.Context, key []byte, op, beaconID string) (json.RawMessage, error) {
	blob, err := h.readSealedBlob(c)
	if err != nil {
		return nil, err
	}
	return h.openSealed(blob, key, op, beaconID)
}

// sealResponse 把响应数据密封为 profile 编码的字符串。
func (h *Handler) sealResponse(op, beaconID string, key []byte, data any) (string, error) {
	var raw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return "", err
		}
		raw = b
	}
	plain, err := json.Marshal(sealedPayload{TS: time.Now().Unix(), D: raw})
	if err != nil {
		return "", err
	}
	framed, err := beaconcrypto.PadFrame(plain, h.Profile().Padding.MaxBytes)
	if err != nil {
		return "", err
	}
	blob, err := beaconcrypto.SealGCM(key, framed, aad(op, "resp", beaconID))
	if err != nil {
		return "", err
	}
	return h.Profile().Encode(blob), nil
}

// decodeString 把密封请求的 d 字段解析为字符串。
func decodeString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("缺少数据")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}
