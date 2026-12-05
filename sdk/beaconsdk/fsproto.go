// Package beacondp 是文件数据面的共享协议：帧格式与推送客户端。
//
// 文件节点的数据面（internal/fileworker/beaconapi）、监听器节点推送编译产物的
// 客户端（pkg/beacondp/push.go）与四棵后门模板树（tools/fsproto.go）共用这里
// 的帧定义——协议只有一份，避免同一协议出现第二份副本。
//
// 本文件只用标准库：加密原语由调用方注入（服务端用 pkg/crypto，后门树用
// tools/aestools.go，两者逐字节一致），因此本文件可以原样复制进后门模板树，
// 由 internal/httpworker/builder 下的 parity 测试守护。
//
// 协议形态：
//
//	帧：加密载荷 = AES-128-GCM(nonce12 ‖ enc(明文) ‖ tag16)
//	    明文 = [4B 大端: 帧头 JSON 长度][帧头 JSON][原始数据]
//	    帧头 JSON 承载帧类型、分片序号、字节偏移、分片长度、总长度、展示名等
//	    元数据，与数据一同被加密——链路上不暴露文件名与偏移；
//	包：HTTP 请求体或 WebSocket 消息，都是上面那个加密载荷本身
//	    （两种传输都是消息边界自明的，不需要额外的长度前缀）。
//
// 线上包大小上限：HTTP 512 KiB、WebSocket 1 MiB。原始数据按「上限减去协议
// 开销」切分，保证任何合法帧都不超限；接收端超限直接拒绝。
package beaconsdk

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// 协议常量。
const (
	// FSMagic 是文件面帧的魔数，明文与应答都带它。
	//
	// 与旧协议（"XTDPC1"）不同：魔数落在密文内，节点试解命中凭据后据此判别
	// 对端是否在说新协议。旧后门连新节点时不会误被当作合法帧接受。
	FSMagic = "XTDPC2"

	// FSVersion 是文件面协议版本号。
	FSVersion = 2

	// SessionHeader 是 HTTP 通道携带会话标识的请求头。
	//
	// HTTP 通道每请求独立，服务端只能靠这个头把多次请求串到同一个会话上；
	// 会话标识是公开标识（非秘密），会话密钥不出现在任何明文通道。
	SessionHeader = "X-VB-Session"

	// FSHTTPFrameLimit 是 HTTP 传输的线上包上限（字节）。
	FSHTTPFrameLimit = 512 * 1024

	// FSWSFrameLimit 是 WebSocket 传输的线上包上限（字节）。
	FSWSFrameLimit = 1024 * 1024

	// FSHeaderBudget 是帧头 JSON 的长度上限（字节）。
	//
	// 帧头里最长的字段是展示文件名（最长 255 字符，UTF-8 最长三字节/字符）
	// 与附加元数据；按 1 KiB 预算留足余量。分片块长按「包上限减去协议开销与
	// 帧头预算」计算，保证帧头再长也不会让包超限。
	FSHeaderBudget = 1024

	// fsOverhead 是每个包除帧头与数据外的固定开销：
	// GCM nonce 12 字节 + 认证标签 16 字节 + 帧头长度前缀 4 字节。
	fsOverhead = 12 + 16 + 4

	// FSHTTPChunkSize 是 HTTP 传输的原始数据块长（字节）。
	FSHTTPChunkSize = FSHTTPFrameLimit - fsOverhead - FSHeaderBudget

	// FSWSChunkSize 是 WebSocket 传输的原始数据块长（字节）。
	FSWSChunkSize = FSWSFrameLimit - fsOverhead - FSHeaderBudget
)

// 帧类型。两种传输共用同一套帧词汇。
const (
	// FSFrameHello 是握手首帧：以一次性凭据加密，凭据即该帧的密钥。
	FSFrameHello = "hello"
	// FSFrameHelloAck 是握手应答：同样以凭据加密，回带会话标识与会话密钥。
	FSFrameHelloAck = "helloack"
	// FSFrameOpen 是打开传输（推送方向）：声明展示名与总长度。
	FSFrameOpen = "open"
	// FSFrameOpenOK 是打开应答：回带对象 key 与总长度。
	FSFrameOpenOK = "openok"
	// FSFrameGet 是取数请求（拉取方向）。
	FSFrameGet = "get"
	// FSFrameChunk 是数据分片。
	FSFrameChunk = "chunk"
	// FSFrameChunkOK 是分片确认：回带已落盘的偏移与累计字节数。
	FSFrameChunkOK = "chunkok"
	// FSFrameEnd 是传输结束。
	FSFrameEnd = "end"
	// FSFrameEndOK 是结束应答：回带最终对象 key 与大小。
	FSFrameEndOK = "endok"
	// FSFrameErr 是错误回执：原因不含任何凭据或密钥材料。
	FSFrameErr = "err"
)

// 握手操作。
const (
	// FSOpPull 是拉取方向（文件节点 → 被控端）。
	FSOpPull = "pull"
	// FSOpPush 是推送方向（被控端 / 监听器 → 文件节点）。
	FSOpPush = "push"
)

// 方向标识（用于构造附加认证数据）。
const (
	// FSRequest 是请求方向。
	FSRequest = "req"
	// FSResponse 是应答方向。
	FSResponse = "rsp"
)

// FSFrame 是一帧的元数据。原始数据不进 JSON，跟在帧头后面一起被加密。
type FSFrame struct {
	// Magic 是握手帧的魔数（FSMagic），握手帧 MUST 携带。
	Magic string `json:"m,omitempty"`
	// Fingerprint 是凭据指纹（hex(sha256(凭据)[:8])），握手首帧 MUST 携带。
	//
	// 指纹在密文内传递，不构成凭据泄露：它的作用是让「试解命中」这一判定是
	// 确定性的——CBC 无认证时错误密钥有约 1/256 概率解出合法填充，仅凭
	// 「能解出 JSON」不够。
	Fingerprint string `json:"f,omitempty"`
	// Nonce 是握手首帧的随机数（hex）。
	Nonce string `json:"n,omitempty"`
	// Op 是握手操作（pull / push）。
	Op string `json:"o,omitempty"`

	// Type 是帧类型（FSFrame* 常量）。
	Type string `json:"t"`
	// Session 是会话标识，由文件节点在握手应答里签发。
	Session string `json:"id,omitempty"`
	// Seq 是分片序号，从 0 递增，供接收方检漏。
	Seq int64 `json:"seq,omitempty"`
	// Offset 是本片数据在对象内的字节偏移。
	Offset int64 `json:"off,omitempty"`
	// Length 是本帧携带的数据长度（不带数据时为 0）。
	Length int64 `json:"len,omitempty"`
	// Received 是推送方向分片确认里的累计已收字节数。
	//
	// 与 Length 分开：Length 是本帧的数据长度，Received 是整个对象的已收
	// 字节数（同一分片重传时它不重复累加）。
	Received int64 `json:"rcv,omitempty"`
	// Total 是对象总长度。
	Total int64 `json:"total,omitempty"`
	// Name 是展示文件名。
	Name string `json:"name,omitempty"`
	// Extra 是元数据附加字段（产物：operator|arch|payload_salt）。
	Extra string `json:"extra,omitempty"`
	// ObjectKey 是对象 key（推送方向由服务端在握手应答或结束应答里回带）。
	ObjectKey string `json:"obj,omitempty"`
	// Key 是握手应答回带的会话密钥（hex）。
	Key string `json:"k,omitempty"`
	// Error 是错误原因。
	Error string `json:"err,omitempty"`
}

// FSSealFunc 是密封函数签名：明文 + 密钥 + 附加认证数据 → 密文。
//
// 调用方注入自己的实现（服务端 pkg/crypto.SealV3Raw，后门树 tools.SealV3Raw），
// 帧协议本身不绑定任何密文实现。
type FSSealFunc func(plaintext, key []byte, aad string) ([]byte, error)

// FSOpenFunc 是解封函数签名：密文 + 密钥 + 附加认证数据 → 明文。
type FSOpenFunc func(sealed, key []byte, aad string) ([]byte, error)

// FSAAD 构造文件面帧的附加认证数据。
//
// 格式："vb2fs|<方向>|<会话标识>"。方向取 req/rsp；会话标识在握手阶段尚未
// 产生，此时为空串。命名空间与既有数据面帧（"vb3|"）隔离——两个协议面互不
// 接受对方的帧。
func FSAAD(direction, session string) string {
	return "vb2fs|" + direction + "|" + session
}

// FSKey 解析凭据为 16 字节原始密钥（hex 解码）。格式非法时返回 false。
func FSKey(credential string) ([]byte, bool) {
	raw, err := hex.DecodeString(credential)
	if err != nil || len(raw) != 16 {
		return nil, false
	}
	return raw, true
}

// FSFingerprint 计算凭据指纹：hex(sha256(原始密钥)[:8])。
func FSFingerprint(credential string) string {
	key, ok := FSKey(credential)
	if !ok {
		return ""
	}
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:8])
}

// FSNonce 生成握手用的随机 nonce（16 字节十六进制）。
func FSNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// EncodeFrame 序列化一帧：帧头 JSON + 原始数据 → 加密载荷。
//
// 返回值就是线上包（HTTP 请求体或 WebSocket 消息）。调用方负责保证
// len(结果) 不超过该传输的包上限。
func EncodeFrame(f *FSFrame, data []byte, key []byte, aad string, seal FSSealFunc) ([]byte, error) {
	if f == nil {
		return nil, errors.New("帧为空")
	}
	if seal == nil {
		return nil, errors.New("缺少密封实现")
	}
	head, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("序列化帧头失败：%w", err)
	}
	if len(head) > FSHeaderBudget {
		return nil, fmt.Errorf("帧头过长（%d 字节，上限 %d）", len(head), FSHeaderBudget)
	}
	plain := make([]byte, 0, 4+len(head)+len(data))
	var lb [4]byte
	binary.BigEndian.PutUint32(lb[:], uint32(len(head)))
	plain = append(plain, lb[:]...)
	plain = append(plain, head...)
	plain = append(plain, data...)
	return seal(plain, key, aad)
}

// DecodeFrame 解析一个包：解密 → 帧头 + 原始数据。
func DecodeFrame(pkt []byte, key []byte, aad string, open FSOpenFunc) (*FSFrame, []byte, error) {
	if open == nil {
		return nil, nil, errors.New("缺少解封实现")
	}
	plain, err := open(pkt, key, aad)
	if err != nil {
		return nil, nil, fmt.Errorf("解封失败：%w", err)
	}
	if len(plain) < 4 {
		return nil, nil, errors.New("帧体过短")
	}
	headLen := int(binary.BigEndian.Uint32(plain[:4]))
	if headLen < 0 || headLen > FSHeaderBudget || 4+headLen > len(plain) {
		return nil, nil, errors.New("帧头长度非法")
	}
	var f FSFrame
	if err := json.Unmarshal(plain[4:4+headLen], &f); err != nil {
		return nil, nil, fmt.Errorf("解析帧头失败：%w", err)
	}
	data := plain[4+headLen:]
	if f.Length != 0 && f.Length != int64(len(data)) {
		return nil, nil, errors.New("分片长度与帧头声明不一致")
	}
	return &f, data, nil
}

// NewHelloFrame 构造握手首帧：以凭据加密，携带魔数、凭据指纹与随机数。
func NewHelloFrame(credential, op string) (*FSFrame, error) {
	if _, ok := FSKey(credential); !ok {
		return nil, errors.New("凭据格式非法")
	}
	nonce, err := FSNonce()
	if err != nil {
		return nil, fmt.Errorf("生成握手随机数失败：%w", err)
	}
	return &FSFrame{
		Magic:       FSMagic,
		Fingerprint: FSFingerprint(credential),
		Nonce:       nonce,
		Op:          op,
		Type:        FSFrameHello,
	}, nil
}
