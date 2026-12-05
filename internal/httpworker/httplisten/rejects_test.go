package httplisten

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/beaconcrypto"
)

// TestStaleHandshakeRecorded 断言时钟偏差导致的握手失败会留下可读原因。
//
// 这是「节点在线但主机不上线」最常见的成因：目标机时钟偏差超过窗口后，
// 握手在时间戳校验被拒，后门只会重试、不会留下主机记录。拒绝原因必须
// 出现在探活详情里（含偏差秒数），否则操作员只能靠猜。
func TestStaleHandshakeRecorded(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	b.key = key
	idRaw, _ := hex.DecodeString(b.id)
	ts := time.Now().Add(-2 * time.Hour).Unix()
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)

	material := append([]byte{0x02}, be64(ts)...)
	material = append(material, nonce...)
	material = append(material, key...)
	material = append(material, idRaw...)
	material = append(material, b.salt...)
	payloadKey := beaconcrypto.DerivePayloadKey(env.payloadSecret, b.salt)
	proof := beaconcrypto.PayloadProof(payloadKey,
		beaconcrypto.PayloadProofMaterial(ts, nonce, idRaw, key))
	material = append(material, proof...)

	ct, err := beaconcrypto.RSAEncryptOAEP(env.pubPEM, material)
	if err != nil {
		t.Fatal(err)
	}
	body := env.envelope(env.profile.Encode(ct))
	headers := map[string]string{
		env.profile.Crypto.IDHeader:        b.id,
		env.profile.Crypto.HandshakeHeader: "rsa",
	}
	resp := b.postRaw("alive", env.api[0], body, headers)
	_, status := env.responseData(resp)
	if status == env.profile.Response.StatusOK {
		t.Fatal("两小时前的握手不应被接受")
	}

	rejects := env.handler.RecentHandshakeRejects()
	if len(rejects) == 0 {
		t.Fatal("握手被拒但没有任何可读原因")
	}
	r := rejects[0]
	if r.Reason != "stale handshake" {
		t.Fatalf("拒绝原因 = %q，期望 stale handshake", r.Reason)
	}
	if r.Skew < 7000 || r.Skew > 7400 {
		t.Fatalf("偏差秒数 = %d，期望约 7200", r.Skew)
	}
	if r.Beacon == "" || r.IP == "" {
		t.Fatalf("拒绝记录缺少主机标识/来源 IP：%+v", r)
	}
	if r.Detail == "" {
		t.Fatal("拒绝记录缺少可读说明")
	}
}

// TestRejectRingKeepsNewest 断言环形缓冲只保留最近 20 条且新的在前。
func TestRejectRingKeepsNewest(t *testing.T) {
	var ring rejectRing
	for i := 0; i < 25; i++ {
		ring.add(HandshakeReject{Time: int64(i), Reason: "r"})
	}
	got := ring.snapshot(0)
	if len(got) != rejectRingSize {
		t.Fatalf("保留条数 = %d，期望 %d", len(got), rejectRingSize)
	}
	if got[0].Time != 24 || got[len(got)-1].Time != 5 {
		t.Fatalf("顺序不对：first=%d last=%d", got[0].Time, got[len(got)-1].Time)
	}
	if snap := ring.snapshot(3); len(snap) != 3 || snap[0].Time != 24 {
		t.Fatalf("limit 未生效：%+v", snap)
	}
}
