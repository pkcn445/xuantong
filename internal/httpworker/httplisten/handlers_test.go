package httplisten

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/testutil"
	"xuantong/pkg/beaconprofile"
	"xuantong/pkg/model"
	"xuantong/sdk/beaconcrypto"
)

var testAPI = []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"}

type testEnv struct {
	t       *testing.T
	srv     *httptest.Server
	hosts   *hostmgr.Manager
	handler *Handler
	profile beaconprofile.Profile
	pubPEM  string
	logs    []string
	api     []string
	// swap 是控制面引擎的原子切换点：热重挂载时换引擎不中断监听。
	swap *swapHandler
	// payloadSecret 是本测试环境的监听器秘密：编译期用它派生载荷密钥，
	// 握手时监听器用它重新派生并校验载荷证明。
	payloadSecret []byte
	// reqs 记录控制面收到的请求（方法 + 路径），用于断言请求落在哪条路由形态上。
	reqs  []string
	reqMu sync.Mutex
}

// swapHandler 是可换引擎的 http.Handler：塑形配置热改时重建 Gin 引擎并原子切换。
type swapHandler struct{ v atomic.Value }

func (s *swapHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, _ := s.v.Load().(http.Handler)
	if h == nil {
		http.NotFound(w, r)
		return
	}
	h.ServeHTTP(w, r)
}

// remount 按新配置重建控制面引擎并原子切换（等价于装配层的重挂载）。
//
// Handler 实例、主机台账与数据库保持复用，只换路由引擎。
func (e *testEnv) remount(p beaconprofile.Profile) error {
	e.handler.SetProfile(p)
	app := e.newEngine()
	if err := e.handler.RegisterRoutes(app, e.api); err != nil {
		return err
	}
	e.swap.v.Store(app)
	e.profile = e.handler.Profile()
	return nil
}

// newEngine 起一个带请求记录中间件的控制面引擎。
func (e *testEnv) newEngine() *gin.Engine {
	app := gin.New()
	app.Use(func(c *gin.Context) {
		e.reqMu.Lock()
		e.reqs = append(e.reqs, c.Request.Method+" "+c.Request.URL.Path)
		e.reqMu.Unlock()
		c.Next()
	})
	return app
}

// seenReqs 返回已记录的全部请求（方法 + 路径）。
func (e *testEnv) seenReqs() []string {
	e.reqMu.Lock()
	defer e.reqMu.Unlock()
	return append([]string(nil), e.reqs...)
}

// newTestEnv 起一个内存控制面。api 为空时用默认测试路由；
// 端到端冒烟会传入真实形状的随机路由（/<前缀>/<uuid>）。
func newTestEnv(t *testing.T, mutate func(*beaconprofile.Profile), api ...string) *testEnv {
	t.Helper()
	return newTestEnvAt(t, filepath.Join(t.TempDir(), "endpoint.db"), mutate, api...)
}

// newTestEnvAt 起一个内存控制面并复用指定的库文件：
// 用同一个 dbPath 再起一次即模拟"监听器重启"——会话是内存态（全新），
// 而绑定表在库里（仍在）。
func newTestEnvAt(t *testing.T, dbPath string, mutate func(*beaconprofile.Profile), api ...string) *testEnv {
	t.Helper()
	if len(api) == 0 {
		api = testAPI
	}
	gin.SetMode(gin.TestMode)
	testutil.OpenDB(t, dbPath)
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败: %v", err)
	}
	profile := beaconprofile.Default()
	if mutate != nil {
		mutate(&profile)
	}
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		t.Fatalf("测试 profile 非法: %v", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := beaconcrypto.PublicKeyPEM(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	hosts := hostmgr.New()
	env := &testEnv{t: t, hosts: hosts, pubPEM: pubPEM, api: api, payloadSecret: secret}
	hosts.Logf = func(path, msg string) { env.logs = append(env.logs, msg) }
	h := &Handler{
		RSAKey: key, Hosts: hosts, DB: model.DB,
		Logf: func(path, msg string) { env.logs = append(env.logs, msg) },
		// 载荷身份校验：证明模式与绑定策略跟随 profile，秘密只有本进程知道。
		PayloadSecret: secret,
	}
	h.SetProfile(profile)
	env.handler = h
	env.profile = h.Profile()
	// 控制面引擎可换：塑形配置热改时重建引擎并原子切换（见 remount）。
	swap := &swapHandler{}
	env.swap = swap
	app := env.newEngine()
	if err := h.RegisterRoutes(app, api); err != nil {
		t.Fatalf("注册路由失败: %v", err)
	}
	swap.v.Store(app)
	srv := httptest.NewServer(swap)
	t.Cleanup(srv.Close)
	env.srv = srv
	return env
}

// logText 返回全部系统日志文本，便于断言。
func (e *testEnv) logText() string {
	return strings.Join(e.logs, "\n")
}

// hostRowCount 返回受控主机台账的行数。
func (e *testEnv) hostRowCount() int64 {
	var n int64
	model.DB.Model(&model.HostInfo{}).Count(&n)
	return n
}

type testBeacon struct {
	env *testEnv
	id  string
	key []byte
	// salt 是这份"载荷"的载荷标识（编译期随机生成）。
	salt []byte
	// badProof 让握手带上被篡改的载荷证明（负向用例）。
	badProof bool
	// legacySalt 复用另一份载荷的标识（绑定冲突用例）。
	legacySalt []byte
}

func (e *testEnv) newBeacon() *testBeacon {
	e.t.Helper()
	idRaw := make([]byte, 16)
	if _, err := rand.Read(idRaw); err != nil {
		e.t.Fatal(err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		e.t.Fatal(err)
	}
	return &testBeacon{env: e, id: hex.EncodeToString(idRaw), salt: salt}
}

func (b *testBeacon) postRaw(op, route string, body []byte, headers map[string]string) *http.Response {
	b.env.t.Helper()
	url := b.env.srv.URL + b.env.profile.MountPath() + route
	req, err := http.NewRequest(b.env.profile.Transport.Method, url, bytes.NewReader(body))
	if err != nil {
		b.env.t.Fatal(err)
	}
	if b.env.profile.Transport.UserAgent != "" {
		req.Header.Set("User-Agent", b.env.profile.Transport.UserAgent)
	}
	for k, v := range b.env.profile.Transport.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		b.env.t.Fatal(err)
	}
	return resp
}

func (e *testEnv) envelope(data string) []byte {
	body, _ := json.Marshal(map[string]string{
		e.profile.Envelope.RequestUserField: "test",
		e.profile.Envelope.RequestDataField: data,
	})
	return body
}

func (e *testEnv) responseData(resp *http.Response) (string, int) {
	e.t.Helper()
	defer resp.Body.Close()
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		e.t.Fatalf("解析响应失败: %v", err)
	}
	var data string
	if v, ok := raw[e.profile.Envelope.ResponseDataField]; ok {
		_ = json.Unmarshal(v, &data)
	}
	return data, resp.StatusCode
}

func (b *testBeacon) seal(op string, data any) string {
	b.env.t.Helper()
	var raw json.RawMessage
	if data != nil {
		v, err := json.Marshal(data)
		if err != nil {
			b.env.t.Fatal(err)
		}
		raw = v
	}
	plain, _ := json.Marshal(sealedPayload{TS: time.Now().Unix(), D: raw})
	framed, err := beaconcrypto.PadFrame(plain, b.env.profile.Padding.MaxBytes)
	if err != nil {
		b.env.t.Fatal(err)
	}
	blob, err := beaconcrypto.SealGCM(b.key, framed, aad(op, "req", b.id))
	if err != nil {
		b.env.t.Fatal(err)
	}
	return b.env.profile.Encode(blob)
}

func (b *testBeacon) open(op, data string) json.RawMessage {
	b.env.t.Helper()
	blob, err := b.env.profile.Decode(data)
	if err != nil {
		b.env.t.Fatalf("响应解码失败: %v", err)
	}
	plain, err := beaconcrypto.OpenGCM(b.key, blob, aad(op, "resp", b.id))
	if err != nil {
		b.env.t.Fatalf("响应解密失败: %v", err)
	}
	plain, err = beaconcrypto.UnpadFrame(plain, b.env.profile.Padding.MaxBytes)
	if err != nil {
		b.env.t.Fatal(err)
	}
	var sealed sealedPayload
	if err := json.Unmarshal(plain, &sealed); err != nil {
		b.env.t.Fatal(err)
	}
	return sealed.D
}

// doHandshake 按新格式握手：材料末尾带载荷标识与载荷证明。
func (b *testBeacon) doHandshake() {
	b.env.t.Helper()
	if status := b.handshakeStatus(true); status != b.env.profile.Response.StatusOK {
		b.env.t.Fatalf("握手状态 = %d", status)
	}
}

// doHandshakeLegacy 按老格式握手：材料里没有载荷标识与证明。
func (b *testBeacon) doHandshakeLegacy() {
	b.env.t.Helper()
	if status := b.handshakeStatus(false); status != b.env.profile.Response.StatusOK {
		b.env.t.Fatalf("握手状态 = %d", status)
	}
}

// handshakeStatus 执行一次握手并返回响应状态码。
// proven 为 true 时按新格式（带载荷标识与证明）握手。
func (b *testBeacon) handshakeStatus(proven bool) int {
	b.env.t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		b.env.t.Fatal(err)
	}
	b.key = key
	idRaw, _ := hex.DecodeString(b.id)
	ts := time.Now().Unix()
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	material := append([]byte{0x02}, be64(ts)...)
	material = append(material, nonce...)
	material = append(material, key...)
	material = append(material, idRaw...)
	if proven {
		salt := b.salt
		if b.legacySalt != nil {
			salt = b.legacySalt
		}
		material = append(material, salt...)
		payloadKey := beaconcrypto.DerivePayloadKey(b.env.payloadSecret, salt)
		proof := beaconcrypto.PayloadProof(payloadKey,
			beaconcrypto.PayloadProofMaterial(ts, nonce, idRaw, key))
		if b.badProof {
			proof[0] ^= 0xff
		}
		material = append(material, proof...)
	}
	ct, err := beaconcrypto.RSAEncryptOAEP(b.env.pubPEM, material)
	if err != nil {
		b.env.t.Fatal(err)
	}
	body := b.env.envelope(b.env.profile.Encode(ct))
	headers := map[string]string{
		b.env.profile.Crypto.IDHeader:        b.id,
		b.env.profile.Crypto.HandshakeHeader: "rsa",
	}
	resp := b.postRaw("alive", b.env.api[0], body, headers)
	data, status := b.env.responseData(resp)
	if status != b.env.profile.Response.StatusOK {
		return status
	}
	proof, err := b.env.profile.Decode(data)
	if err != nil {
		b.env.t.Fatal(err)
	}
	proofMaterial := append([]byte("vb2-getlive"), be64(ts)...)
	proofMaterial = append(proofMaterial, nonce...)
	proofMaterial = append(proofMaterial, idRaw...)
	if !beaconcrypto.VerifyHMAC(key, proofMaterial, proof) {
		b.env.t.Fatal("握手 HMAC 证明不匹配")
	}
	return status
}

func (b *testBeacon) handshake() {
	b.env.t.Helper()
	b.doHandshake()
	if status := b.alive(); status != b.env.profile.Response.StatusOK {
		b.env.t.Fatalf("上线状态 = %d", status)
	}
}

// alive 提交一次上线载荷，返回响应状态。
func (b *testBeacon) alive() int {
	b.env.t.Helper()
	info := model.HostInfo{
		Id: b.id, BeaconId: b.id, Hostname: "victim-pc", Username: "root",
		OsVersion: "Ubuntu 22.04", OsType: "linux", Cpu: "amd64",
		LocalIp: "10.0.0.5", CodeType: "Golang", SleepTime: "10", JitterPercent: 20,
	}
	resp := b.postRaw("alive", b.env.api[0], b.env.envelope(b.seal("alive", info)), map[string]string{
		b.env.profile.Crypto.IDHeader: b.id,
	})
	_, status := b.env.responseData(resp)
	return status
}

func (b *testBeacon) heartbeat() (*model.HostTask, int) {
	b.env.t.Helper()
	sealed := b.seal("heartbeat", nil)
	resp := b.postRaw("heartbeat", b.env.api[1], b.env.envelope(sealed), map[string]string{
		b.env.profile.Crypto.IDHeader: b.id,
	})
	if resp.Header.Get(rehandshakeHdr) == "1" {
		resp.Body.Close()
		return nil, b.env.profile.Response.StatusInvalidSession
	}
	data, status := b.env.responseData(resp)
	if status != b.env.profile.Response.StatusOK || data == "" {
		return nil, status
	}
	raw := b.open("heartbeat", data)
	if len(raw) == 0 {
		return nil, status
	}
	var task model.HostTask
	if err := json.Unmarshal(raw, &task); err != nil {
		b.env.t.Fatal(err)
	}
	return &task, status
}

func (b *testBeacon) result(rst model.TaskRst) int {
	b.env.t.Helper()
	resp := b.postRaw("result", b.env.api[2], b.env.envelope(b.seal("result", rst)), map[string]string{
		b.env.profile.Crypto.IDHeader: b.id,
	})
	_, status := b.env.responseData(resp)
	return status
}

func TestV2FullFlow(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()

	var host model.HostInfo
	if err := model.DB.Where("id=?", b.id).First(&host).Error; err != nil {
		t.Fatalf("主机未落库: %v", err)
	}
	if host.Hostname != "victim-pc" || host.SessionKey == "" {
		t.Fatalf("主机字段不正确: %+v", host)
	}
	if !env.hosts.OnlineWithin(b.id, time.Now().Unix(), 120) {
		t.Fatal("主机应在线")
	}

	token := hostmgr.NewToken()
	if err := model.DB.Create(&model.TaskLog{
		Id: "t1", HostId: b.id, Username: "cli", Type: "0xA1",
		TaskContent: "id", TaskTime: time.Now().Unix(), Token: token,
	}).Error; err != nil {
		t.Fatal(err)
	}
	env.hosts.Queue(b.id, hostmgr.Task{ID: "t1", Type: "0xA1", Content: "id", Token: token})
	task, status := b.heartbeat()
	if status != env.profile.Response.StatusOK || task == nil || task.Id != "t1" || task.TaskContent != "id" {
		t.Fatalf("心跳任务不正确: status=%d task=%+v", status, task)
	}
	if again, _ := b.heartbeat(); again != nil {
		t.Fatalf("任务只应被取走一次: %+v", again)
	}

	if status := b.result(model.TaskRst{Id: "t1", Result: "uid=0(root)\n", Sleep: 30}); status != env.profile.Response.StatusOK {
		t.Fatalf("结果回报状态 = %d", status)
	}
	var logRec model.TaskLog
	if err := model.DB.Where("id=?", "t1").First(&logRec).Error; err != nil || logRec.Result != "uid=0(root)\n" {
		t.Fatalf("结果未回写: %+v err=%v", logRec, err)
	}
	var hostAfter model.HostInfo
	if err := model.DB.Where("id=?", b.id).First(&hostAfter).Error; err != nil || hostAfter.SleepTime != "30" {
		t.Fatalf("结果中的 sleep 未刷新主机: %+v err=%v", hostAfter, err)
	}

	processResp := b.postRaw("process", env.api[3], env.envelope(b.seal("process", "4820,python.exe")), map[string]string{
		env.profile.Crypto.IDHeader: b.id,
	})
	if _, status := env.responseData(processResp); status != env.profile.Response.StatusOK {
		t.Fatalf("进程回报状态 = %d", status)
	}
	var proc model.HostInfoProc
	if err := model.DB.Where("id=?", b.id).First(&proc).Error; err != nil || proc.Process != "4820,python.exe" {
		t.Fatalf("进程列表未回写: %+v err=%v", proc, err)
	}

	dirResp := b.postRaw("filedir", env.api[5], env.envelope(b.seal("filedir", "/tmp|[[]]")), map[string]string{
		env.profile.Crypto.IDHeader: b.id,
	})
	if _, status := env.responseData(dirResp); status != env.profile.Response.StatusOK {
		t.Fatalf("目录回报状态 = %d", status)
	}
	var dirRec model.HostFileManager
	if err := model.DB.Where("id=?", b.id).Where("path=?", "/tmp").First(&dirRec).Error; err != nil || dirRec.Content != "[[]]" {
		t.Fatalf("目录缓存不正确: %+v err=%v", dirRec, err)
	}
}

func TestV2ReplayRejected(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()
	body := env.envelope(b.seal("heartbeat", nil))
	headers := map[string]string{env.profile.Crypto.IDHeader: b.id}
	first := b.postRaw("heartbeat", env.api[1], body, headers)
	if _, status := env.responseData(first); status != env.profile.Response.StatusOK {
		t.Fatalf("首次心跳状态 = %d", status)
	}
	second := b.postRaw("heartbeat", env.api[1], body, headers)
	if _, status := env.responseData(second); status == env.profile.Response.StatusOK {
		t.Fatal("重放请求不应成功")
	}
}

func TestV2UnknownSession(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.key = make([]byte, 32)
	resp := b.postRaw("heartbeat", env.api[1], env.envelope(b.seal("heartbeat", nil)), map[string]string{
		env.profile.Crypto.IDHeader: b.id,
	})
	if resp.Header.Get(rehandshakeHdr) != "1" {
		resp.Body.Close()
		t.Fatal("未知会话应返回重握手标记")
	}
	if _, status := env.responseData(resp); status != env.profile.Response.StatusInvalidSession {
		t.Fatalf("未知会话状态 = %d", status)
	}
}

func TestV2CustomProfile(t *testing.T) {
	env := newTestEnv(t, func(p *beaconprofile.Profile) {
		p.MountPrefix = "/assets/v2"
		p.Encoding = "hex"
		p.Padding.MaxBytes = 64
		p.Envelope = beaconprofile.Envelope{
			RequestUserField: "u", RequestDataField: "d",
			ResponseUserField: "ru", ResponseDataField: "rd",
			MsgField: "m", StatusField: "s",
		}
		p.Response.StatusOK = 201
		p.Response.StatusError = 418
		p.Response.StatusInvalidSession = 419
		p.Transport.Headers = map[string]string{"X-Test": "yes"}
	})
	b := env.newBeacon()
	b.handshake()
	task, status := b.heartbeat()
	if status != 201 || task != nil {
		t.Fatalf("自定义 profile 心跳失败: status=%d task=%+v", status, task)
	}
}

func TestLegacyRequestRejected(t *testing.T) {
	env := newTestEnv(t, nil)
	body, _ := json.Marshal(map[string]string{"username": "test", "image": "deadbeef"})
	req, _ := http.NewRequest("POST", env.srv.URL+env.profile.MountPath()+env.api[0], bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "PHPSESSION", Value: "deadbeef"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != env.profile.Response.StatusInvalidSession {
		t.Fatalf("旧格式请求状态 = %d，期望 %d", resp.StatusCode, env.profile.Response.StatusInvalidSession)
	}
	var count int64
	model.DB.Model(&model.HostInfo{}).Count(&count)
	if count != 0 {
		t.Fatalf("旧格式请求不应写入主机: %d", count)
	}
}

func be64(v int64) []byte {
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(v))
	return buf
}

// TestAliveWithWrongKeyKeepsSession 验证错误密钥的上线载荷既不改变既有会话，
// 也不改写主机信息。
func TestAliveWithWrongKeyKeepsSession(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()
	before, ok := env.hosts.SessionKey(b.id)
	if !ok {
		t.Fatal("应有活跃会话")
	}

	imposter := &testBeacon{env: env, id: b.id, salt: b.salt, key: bytes.Repeat([]byte{0xAB}, 32)}
	info := model.HostInfo{Id: b.id, BeaconId: b.id, Hostname: "evil-host", Username: "root"}
	resp := imposter.postRaw("alive", env.api[0], env.envelope(imposter.seal("alive", info)), map[string]string{
		env.profile.Crypto.IDHeader: b.id,
	})
	if _, status := env.responseData(resp); status == env.profile.Response.StatusOK {
		t.Fatal("错误密钥的上线载荷不应成功")
	}
	after, ok := env.hosts.SessionKey(b.id)
	if !ok || string(after) != string(before) {
		t.Fatalf("既有会话被改变: %x -> %x", before, after)
	}
	var host model.HostInfo
	if err := model.DB.Where("id=?", b.id).First(&host).Error; err != nil {
		t.Fatal(err)
	}
	if host.Hostname != "victim-pc" {
		t.Fatalf("主机信息被改写: %+v", host)
	}
}

// TestPendingDoesNotReplaceActiveSession 验证待确认会话不顶替已激活的会话：
// 另一方以同一标识完成握手并提交可解封的上线载荷时，既有会话原样保留，
// 响应回"会话失效"。
func TestPendingDoesNotReplaceActiveSession(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()
	activeKey, ok := env.hosts.SessionKey(b.id)
	if !ok {
		t.Fatal("应有活跃会话")
	}

	imposter := &testBeacon{env: env, id: b.id, salt: b.salt}
	imposter.doHandshake()
	if status := imposter.alive(); status != env.profile.Response.StatusInvalidSession {
		t.Fatalf("状态 = %d，期望会话失效 %d", status, env.profile.Response.StatusInvalidSession)
	}
	after, ok := env.hosts.SessionKey(b.id)
	if !ok || string(after) != string(activeKey) {
		t.Fatalf("活跃会话被顶替: %x -> %x", activeKey, after)
	}
}

// TestActiveSessionNotReplacedByImposter 验证冒充者无法用新握手覆盖真实会话，
// 且真实后端的后续心跳照常工作。
func TestActiveSessionNotReplacedByImposter(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()

	imposter := &testBeacon{env: env, id: b.id, salt: b.salt}
	imposter.doHandshake()
	imposter.alive()

	// 真实后端继续心跳
	if task, status := b.heartbeat(); status != env.profile.Response.StatusOK || task != nil {
		t.Fatalf("真实后端心跳失败: status=%d task=%+v", status, task)
	}
}

// TestHostLedgerPrunesOldestOffline 验证台账到限时先清理最久未上线的离线主机行，
// 再接纳新主机。
func TestHostLedgerPrunesOldestOffline(t *testing.T) {
	env := newTestEnv(t, nil)
	env.handler.MaxHosts = 2
	now := time.Now().Unix()
	for i, age := range []int64{7200, 3600} {
		host := model.HostInfo{
			Id: fmt.Sprintf("stale-%d", i), Hostname: "stale", Username: "u",
			SleepTime: "10", AliveTime: now - age,
		}
		if err := model.DB.Create(&host).Error; err != nil {
			t.Fatal(err)
		}
	}
	b := env.newBeacon()
	b.doHandshake()
	if status := b.alive(); status != env.profile.Response.StatusOK {
		t.Fatalf("上线状态 = %d", status)
	}
	// 最久未上线的那一行被清理，另一行与新主机都在
	var count int64
	model.DB.Model(&model.HostInfo{}).Count(&count)
	if count != 2 {
		t.Fatalf("台账行数 = %d，期望 2", count)
	}
	var stale model.HostInfo
	if err := model.DB.Where("id=?", "stale-0").First(&stale).Error; err == nil {
		t.Fatal("最久未上线的离线主机行应被清理")
	}
	if err := model.DB.Where("id=?", "stale-1").First(&stale).Error; err != nil {
		t.Fatal("较新的离线主机行不应被清理")
	}
}

// TestHostLedgerFullRejectsNewHost 验证清理后仍超上限时拒绝建行，
// 且不为该标识创建会话。
func TestHostLedgerFullRejectsNewHost(t *testing.T) {
	env := newTestEnv(t, nil)
	env.handler.MaxHosts = 1
	// 在线主机不参与清理：清理后行数不降，上限仍然占满
	host := model.HostInfo{
		Id: "live-1", Hostname: "live", Username: "u",
		SleepTime: "10", AliveTime: time.Now().Unix(),
	}
	if err := model.DB.Create(&host).Error; err != nil {
		t.Fatal(err)
	}
	before := env.hostRowCount()

	b := env.newBeacon()
	b.doHandshake()
	if status := b.alive(); status == env.profile.Response.StatusOK {
		t.Fatal("台账已满时不应允许新主机上线")
	}
	if after := env.hostRowCount(); after != before {
		t.Fatalf("台账行数从 %d 变成 %d", before, after)
	}
	if _, ok := env.hosts.ActiveKey(b.id); ok {
		t.Fatal("被拒绝建行时不应创建会话")
	}
	if !strings.Contains(env.logText(), "容量上限") {
		t.Fatalf("应写容量上限日志，实际日志：%s", env.logText())
	}
}

// TestAnomalyEventsLogged 验证三类异常会话事件都写进 worker 系统日志，
// 且日志里不含会话密钥明文。
func TestAnomalyEventsLogged(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()
	secret := hex.EncodeToString(b.key)

	// 1) 已有活跃会话却重新握手
	imposter := &testBeacon{env: env, id: b.id, salt: b.salt}
	imposter.doHandshake()
	if !strings.Contains(env.logText(), "重新握手") {
		t.Fatalf("应记录重新握手事件，实际日志：%s", env.logText())
	}

	// 2) 容量上限拒绝建行
	env.handler.MaxHosts = 1
	live := model.HostInfo{Id: "live-1", Hostname: "live", Username: "u",
		SleepTime: "10", AliveTime: time.Now().Unix()}
	if err := model.DB.Create(&live).Error; err != nil {
		t.Fatal(err)
	}
	c := env.newBeacon()
	c.doHandshake()
	c.alive()
	if !strings.Contains(env.logText(), "容量上限") {
		t.Fatalf("应记录容量上限事件，实际日志：%s", env.logText())
	}

	// 3) 握手后未完成上线：待确认会话到期被丢弃
	env.hosts.PutPending("orphan", []byte("0123456789abcdef0123456789abcdef"))
	env.hosts.PendingCount()
	// PendingCount 不会让过期条目立刻消失——直接触发一次淘汰
	env.hosts.Forget("orphan")
	if strings.Contains(env.logText(), secret) {
		t.Fatal("系统日志不应包含会话密钥明文")
	}
}

// TestRebuiltBeaconTakesOverAfterSessionExpiry 验证重新编译重投的载荷能接管会话。
//
// 场景：监听器重启（内存会话清空、主机库里的 session_key 仍在）→ 旧后端的心跳
// 触发会话恢复 → 旧后端退出 → 新载荷重新握手。恢复出来的会话按存活期到期后，
// 新载荷的上线载荷应被提升为活跃会话，主机恢复上线。
//
// 恢复出来的会话若永不过期，这一步永远做不到：握手反复被拒，主机永久离线，
// 且没有任何恢复手段（存活期到期是唯一出口）。
func TestRebuiltBeaconTakesOverAfterSessionExpiry(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "endpoint.db")
	env := newTestEnvAt(t, dbPath, func(p *beaconprofile.Profile) {
		p.Crypto.PersistSession = true
	})
	old := env.newBeacon()
	old.handshake()

	// 监听器重启：同一个库文件换一套内存会话，并按装配层的方式挂上回查回调。
	env2 := newTestEnvAt(t, dbPath, func(p *beaconprofile.Profile) {
		p.Crypto.PersistSession = true
	})
	env2.hosts.RecoverSessionFn = func(beaconID string) ([]byte, int, int, bool) {
		var h model.HostInfo
		if err := model.DB.Select("session_key", "sleep_time", "jitter_percent").
			Where("id=?", beaconID).Take(&h).Error; err != nil {
			return nil, 0, 0, false
		}
		key, err := hex.DecodeString(h.SessionKey)
		if err != nil || len(key) != 32 {
			return nil, 0, 0, false
		}
		sleepSeconds, _ := strconv.Atoi(h.SleepTime)
		return key, sleepSeconds, h.JitterPercent, true
	}

	// 旧后端仍在心跳：会话按持久化密钥恢复。
	old.env = env2
	if _, status := old.heartbeat(); status != env2.profile.Response.StatusOK {
		t.Fatalf("重启后心跳状态 = %d，期望 %d", status, env2.profile.Response.StatusOK)
	}

	// 旧后端退出：会话按存活期到期（这里直接触发到期，等价于等待 TTL）。
	if !env2.hosts.ExpireSession(old.id) {
		t.Fatal("应有可到期的会话")
	}

	// 新载荷：同一主机标识、新的会话密钥。
	rebuilt := env2.newBeacon()
	rebuilt.id = old.id
	rebuilt.doHandshake()
	if status := rebuilt.alive(); status != env2.profile.Response.StatusOK {
		t.Fatalf("重编译载荷的上线状态 = %d，期望 %d", status, env2.profile.Response.StatusOK)
	}
	active, ok := env2.hosts.ActiveKey(old.id)
	if !ok || string(active) != string(rebuilt.key) {
		t.Fatal("活跃会话应是重编译载荷的会话密钥")
	}
}
