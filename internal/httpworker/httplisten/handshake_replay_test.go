package httplisten

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"xuantong/pkg/beaconprofile"
	"xuantong/pkg/httplimit"
	"xuantong/sdk/beaconcrypto"
)

// replayHandshake 造一份握手报文并原样发送两次。
//
// 返回两次的响应状态码。第一次应成功，第二次必须被拒——
// 抓到的握手报文在时间戳窗口内原样重放会重置该标识的 pending 会话，
// 等于一次拒绝服务。
func (b *testBeacon) replayHandshake() (first, second int) {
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
	salt := b.salt
	material = append(material, salt...)
	payloadKey := beaconcrypto.DerivePayloadKey(b.env.payloadSecret, salt)
	proof := beaconcrypto.PayloadProof(payloadKey,
		beaconcrypto.PayloadProofMaterial(ts, nonce, idRaw, key))
	material = append(material, proof...)

	ct, err := beaconcrypto.RSAEncryptOAEP(b.env.pubPEM, material)
	if err != nil {
		b.env.t.Fatal(err)
	}
	body := b.env.envelope(b.env.profile.Encode(ct))
	headers := map[string]string{
		b.env.profile.Crypto.IDHeader:        b.id,
		b.env.profile.Crypto.HandshakeHeader: "rsa",
	}
	// 同一份报文发两次。
	resp1 := b.postRaw("alive", b.env.api[0], body, headers)
	_, first = b.env.responseData(resp1)
	resp2 := b.postRaw("alive", b.env.api[0], body, headers)
	_, second = b.env.responseData(resp2)
	return first, second
}

// TestHandshakeReplayRejected 断言同一份握手报文重放被拒。
func TestHandshakeReplayRejected(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()

	first, second := b.replayHandshake()
	if first != env.profile.Response.StatusOK {
		t.Fatalf("首次握手状态 = %d，期望成功", first)
	}
	if second == env.profile.Response.StatusOK {
		t.Fatal("重放的握手报文不应被接受")
	}
}

// TestHandshakeDistinctNoncesAccepted 断言 nonce 不同的握手都能通过。
//
// 重放防护按 nonce 判定，正常后端每次握手都生成新 nonce，
// 因此不能误伤正常上线。
func TestHandshakeDistinctNoncesAccepted(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()

	b.doHandshake()
	b.doHandshake()
	b.doHandshake()
}

// TestHandshakeReplayDoesNotBlockAlivePath 断言握手重放防护不影响
// 握手成功后走 alive 路径上线。
//
// 握手 nonce 与 alive 路径的 GCM nonce 是两个不同的空间：
// 前者是材料里的 16 字节，后者是密文前 12 字节、逐帧变化。
// 两者若共用同一个防重放空间，正常上线会被误判成重放。
func TestHandshakeReplayDoesNotBlockAlivePath(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()

	b.doHandshake()
	if status := b.alive(); status != env.profile.Response.StatusOK {
		t.Fatalf("上线状态 = %d，期望成功", status)
	}
	if env.hostRowCount() != 1 {
		t.Fatalf("主机台账行数 = %d，期望 1", env.hostRowCount())
	}
}

// TestHandshakeRateLimited 断言握手路径的来源限流生效。
//
// 握手是控制面上唯一「未认证即可触发昂贵计算」的路径：任何能连到监听
// 端口的人都能驱动一次 RSA 私钥运算。限流必须发生在 RSA 运算之前。
func TestHandshakeRateLimited(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	// 桶容量 1：第一次握手后，第二次应被限流。
	env.handler.HandshakeLimiter = httplimit.NewRateLimiter(1, 1)
	b := env.newBeacon()

	b.doHandshake()
	if status := b.handshakeStatus(true); status == env.profile.Response.StatusOK {
		t.Fatal("超出限流额度后握手不应成功")
	}
}
