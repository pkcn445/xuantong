package httplisten

import (
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/pkg/beaconprofile"
	"xuantong/pkg/model"
	"xuantong/sdk/beaconcrypto"
)

// withProofMode 造一个指定载荷证明模式与绑定策略的 profile 补丁。
func withProofMode(proof, bind string) func(*beaconprofile.Profile) {
	return func(p *beaconprofile.Profile) {
		p.Crypto.PayloadProof = proof
		p.Crypto.PayloadBind = bind
	}
}

// TestPayloadProofAccepted 断言带有效证明的握手被接受，
// 主机进入列表，且该主机被记为"已通过载荷证明"。
func TestPayloadProofAccepted(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()
	b.handshake()

	if !env.hosts.ProofVerified(b.id) {
		t.Fatal("通过证明的主机应被标记为已验证")
	}
	if env.hostRowCount() != 1 {
		t.Fatalf("主机台账行数 = %d，期望 1", env.hostRowCount())
	}
	// 绑定记录应已落库：载荷标识 → 主机标识。
	row, err := model.LookupPayloadBinding(model.DB, hex.EncodeToString(b.salt))
	if err != nil {
		t.Fatalf("查询绑定记录失败：%v", err)
	}
	if row == nil || row.BeaconID != b.id {
		t.Fatalf("绑定记录不正确：%+v", row)
	}
}

// TestPayloadProofBadProofRejected 断言证明错误的握手被拒：
// 不建会话、不建主机条目、系统日志留痕。
func TestPayloadProofBadProofRejected(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.badProof = true

	if status := b.handshakeStatus(true); status == env.profile.Response.StatusOK {
		t.Fatal("证明错误的握手不应成功")
	}
	if env.hosts.ProofVerified(b.id) {
		t.Fatal("证明失败的主机不应被标记为已验证")
	}
	// 没有会话 → 上线阶段拿不到密钥，主机不会进列表。
	if status := b.alive(); status == env.profile.Response.StatusOK {
		t.Fatal("证明失败后不应能上线")
	}
	if env.hostRowCount() != 0 {
		t.Fatalf("主机台账行数 = %d，期望 0", env.hostRowCount())
	}
	if !strings.Contains(env.logText(), "载荷证明校验失败") {
		t.Fatalf("系统日志缺少证明失败留痕：\n%s", env.logText())
	}
}

// TestPayloadProofRequiredRejectsLegacy 断言 required 模式下
// 无证明的旧握手被拒并留痕。
func TestPayloadProofRequiredRejectsLegacy(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()

	if status := b.handshakeStatus(false); status == env.profile.Response.StatusOK {
		t.Fatal("required 模式不应接受无证明的握手")
	}
	if env.hosts.ProofVerified(b.id) {
		t.Fatal("无证明的主机不应被标记为已验证")
	}
	if env.hostRowCount() != 0 {
		t.Fatalf("主机台账行数 = %d，期望 0", env.hostRowCount())
	}
	if !strings.Contains(env.logText(), "payload proof required") {
		t.Fatalf("系统日志缺少拒绝留痕：\n%s", env.logText())
	}
	// 拒绝原因必须同时进探活详情：`节点在线但主机不上线` 时这是唯一线索。
	if rejects := env.handler.RecentHandshakeRejects(); len(rejects) == 0 ||
		rejects[0].Reason != "payload proof required" {
		t.Fatalf("探活详情缺少拒绝原因：%+v", rejects)
	}
}

// TestPayloadProofOptionalAcceptsLegacy 断言 optional 模式下
// 存量载荷仍能上线并产生告警日志，且不被记为"已通过载荷证明"。
func TestPayloadProofOptionalAcceptsLegacy(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofOptional, beaconprofile.PayloadBindLoose))
	b := env.newBeacon()
	b.doHandshakeLegacy()
	if status := b.alive(); status != env.profile.Response.StatusOK {
		t.Fatalf("上线状态 = %d", status)
	}
	if env.hostRowCount() != 1 {
		t.Fatalf("主机台账行数 = %d，期望 1", env.hostRowCount())
	}
	if env.hosts.ProofVerified(b.id) {
		t.Fatal("无证明的主机不应被标记为已验证")
	}
	if !strings.Contains(env.logText(), "接受无载荷证明的握手") {
		t.Fatalf("系统日志缺少告警留痕：\n%s", env.logText())
	}
}

// TestPayloadBindStrictRejectsSecondHost 断言 strict 模式下
// 同一载荷标识在第二台主机上握手被拒并留痕，既有绑定不被改写。
func TestPayloadBindStrictRejectsSecondHost(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindStrict))

	first := env.newBeacon()
	first.handshake()

	second := env.newBeacon()
	second.legacySalt = first.salt
	if status := second.handshakeStatus(true); status == env.profile.Response.StatusOK {
		t.Fatal("strict 模式下同一载荷换主机标识应被拒绝")
	}
	if env.hosts.ProofVerified(second.id) {
		t.Fatal("被拒的主机不应被标记为已验证")
	}
	if !strings.Contains(env.logText(), "绑定冲突（strict）") {
		t.Fatalf("系统日志缺少绑定冲突留痕：\n%s", env.logText())
	}
	// 既有绑定不得被后来的主机抢走。
	row, err := model.LookupPayloadBinding(model.DB, hex.EncodeToString(first.salt))
	if err != nil {
		t.Fatalf("查询绑定记录失败：%v", err)
	}
	if row == nil || row.BeaconID != first.id {
		t.Fatalf("既有绑定被改写：%+v", row)
	}
}

// TestPayloadBindLooseAllowsSecondHost 断言 loose 模式下
// 同一载荷标识可以对应多个主机标识，冲突只记录不拒绝。
func TestPayloadBindLooseAllowsSecondHost(t *testing.T) {
	env := newTestEnv(t, withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindLoose))

	first := env.newBeacon()
	first.handshake()

	second := env.newBeacon()
	second.legacySalt = first.salt
	second.doHandshake()
	if status := second.alive(); status != env.profile.Response.StatusOK {
		t.Fatalf("第二台上线状态 = %d", status)
	}
	if env.hostRowCount() != 2 {
		t.Fatalf("主机台账行数 = %d，期望 2", env.hostRowCount())
	}
	if !strings.Contains(env.logText(), "绑定冲突（loose）") {
		t.Fatalf("系统日志缺少绑定冲突留痕：\n%s", env.logText())
	}
}

// TestPayloadProofMissingSecretRejected 断言监听器秘密缺失时
// 任何新格式握手都被拒绝（拿不到判据就不放行）。
func TestPayloadProofMissingSecretRejected(t *testing.T) {
	env := newTestEnv(t, nil)
	env.handler.PayloadSecret = nil
	b := env.newBeacon()

	if status := b.handshakeStatus(true); status == env.profile.Response.StatusOK {
		t.Fatal("监听器秘密缺失时不应接受握手")
	}
	if !strings.Contains(env.logText(), "监听器秘密缺失") {
		t.Fatalf("系统日志缺少秘密缺失留痕：\n%s", env.logText())
	}
}

// TestPayloadBindingSurvivesRestart 断言绑定表落盘：监听器重启后
// （会话是全新内存态，绑定仍在库里）同一载荷标识换主机标识仍被拒绝。
func TestPayloadBindingSurvivesRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "endpoint.db")
	strict := withProofMode(beaconprofile.PayloadProofRequired, beaconprofile.PayloadBindStrict)

	env := newTestEnvAt(t, dbPath, strict)
	first := env.newBeacon()
	first.handshake()

	// 重启：同一个库文件，全新的会话状态。
	restarted := newTestEnvAt(t, dbPath, strict)
	second := restarted.newBeacon()
	second.legacySalt = first.salt
	if status := second.handshakeStatus(true); status == restarted.profile.Response.StatusOK {
		t.Fatal("监听器重启后同一载荷换主机标识仍应被拒绝")
	}
	if !strings.Contains(restarted.logText(), "绑定冲突（strict）") {
		t.Fatalf("系统日志缺少绑定冲突留痕：\n%s", restarted.logText())
	}
}

// TestPayloadProofLogNoSecretMaterial 断言留痕里不出现载荷密钥、
// 监听器秘密或会话密钥——日志会被操作员看到。
func TestPayloadProofLogNoSecretMaterial(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.badProof = true
	b.handshakeStatus(true)

	logs := env.logText()
	if strings.Contains(logs, hex.EncodeToString(env.payloadSecret)) {
		t.Fatal("日志出现了监听器秘密")
	}
	payloadKey := beaconcrypto.DerivePayloadKey(env.payloadSecret, b.salt)
	if strings.Contains(logs, hex.EncodeToString(payloadKey)) {
		t.Fatal("日志出现了载荷密钥")
	}
	if strings.Contains(logs, hex.EncodeToString(b.key)) {
		t.Fatal("日志出现了会话密钥")
	}
}
