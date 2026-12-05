package transfer

import (
	"testing"
	"time"

	pb "xuantong/sdk/proto"
)

// TestCredentialIs32Hex 断言三类凭据统一为 32 位十六进制（解码后 16 字节，
// 正好是 AES-128 的密钥长度），且两次签发不同。
func TestCredentialIs32Hex(t *testing.T) {
	m := NewManager(time.Minute)
	t1, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "obj-1", "a.bin")
	t2, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "obj-2", "b.bin")
	if len(t1) != CredentialHexLen {
		t.Fatalf("凭据长度 = %d，期望 %d", len(t1), CredentialHexLen)
	}
	if len(t2) != CredentialHexLen {
		t.Fatalf("凭据长度 = %d，期望 %d", len(t2), CredentialHexLen)
	}
	if t1 == t2 {
		t.Fatal("两次签发的凭据应不同")
	}
}

// TestGrantOperatorCredentialShape 断言操作员面凭据同样是 32 位。
func TestGrantOperatorCredentialShape(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _ := m.GrantOperator("file", pb.TransferDirection_TRANSFER_PULL, "obj-1", "a.bin", "admin", time.Minute)
	if len(credential) != CredentialHexLen {
		t.Fatalf("凭据长度 = %d，期望 %d", len(credential), CredentialHexLen)
	}
	g, ok := m.Peek(credential, pb.TransferDirection_TRANSFER_PULL)
	if !ok {
		t.Fatal("操作员凭据应可用")
	}
	if g.Username != "admin" {
		t.Fatalf("Username = %q，期望 admin", g.Username)
	}
}

// TestGrantBindsBucket 断言拉取方向的凭据绑定申请时指定的分区。
func TestGrantBindsBucket(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "file", "obj-1", "a.bin")
	g, ok := m.Peek(credential, pb.TransferDirection_TRANSFER_PULL)
	if !ok {
		t.Fatal("凭据应可用")
	}
	if g.Bucket != "file" {
		t.Fatalf("Bucket = %q，期望 file", g.Bucket)
	}
	if g.ObjectKey != "obj-1" {
		t.Fatalf("ObjectKey = %q，期望 obj-1", g.ObjectKey)
	}
}

// TestGrantExpires 断言凭据带有效期（默认 TTL）。
func TestGrantExpires(t *testing.T) {
	m := NewManager(time.Minute)
	credential, expires := m.GrantWithTTL(pb.TransferDirection_TRANSFER_PULL, "temp", "obj-1", "a.bin", 30*time.Second)
	if expires <= time.Now().Unix() {
		t.Fatalf("到期时间 %d 应在未来", expires)
	}
	g, ok := m.Peek(credential, pb.TransferDirection_TRANSFER_PULL)
	if !ok {
		t.Fatal("凭据应可用")
	}
	if g.ExpiresAt.Sub(time.Now()) > 30*time.Second {
		t.Fatal("到期时间超出设定 TTL")
	}
}

// TestClaimConsumesOnce 断言凭据一次性：握手命中消费后不可再用。
func TestClaimConsumesOnce(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "obj-1", "a.bin")
	if _, ok := m.Claim(credential, pb.TransferDirection_TRANSFER_PULL); !ok {
		t.Fatal("首次消费应成功")
	}
	if _, ok := m.Claim(credential, pb.TransferDirection_TRANSFER_PULL); ok {
		t.Fatal("二次消费应失败")
	}
	if _, ok := m.Peek(credential, pb.TransferDirection_TRANSFER_PULL); ok {
		t.Fatal("消费后不应再可 peek")
	}
}

// TestClaimDirectionMismatch 断言方向不符的凭据不可消费。
func TestClaimDirectionMismatch(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "obj-1", "a.bin")
	if _, ok := m.Claim(credential, pb.TransferDirection_TRANSFER_PUSH); ok {
		t.Fatal("方向不符的凭据不应通过校验")
	}
}

// TestCandidatesOnlyBeaconClass 握手试解的候选只含被控端类凭据：
// 操作员与 curl 凭据只做 bearer，不参与密文试解。
func TestCandidatesOnlyBeaconClass(t *testing.T) {
	m := NewManager(time.Minute)
	beacon, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k", "f")
	operator, _ := m.GrantOperator("file", pb.TransferDirection_TRANSFER_PULL, "k", "f", "admin", time.Minute)
	curl, _, _, _ := m.GrantCurl("admin", time.Minute)

	candidates := m.Candidates()
	if len(candidates) != 1 || candidates[0] != beacon {
		t.Fatalf("候选应只含被控端凭据，实际 %v", candidates)
	}
	for _, c := range candidates {
		if c == operator || c == curl {
			t.Fatal("操作员与 curl 凭据不得进入握手候选")
		}
	}
}

// TestCredentialLimitEvictsOldestUnoccupied 达统一上限时淘汰最早创建且未被占用的那把。
func TestCredentialLimitEvictsOldestUnoccupied(t *testing.T) {
	m := NewManager(time.Minute)
	m.SetLimit(3)

	first, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k1", "f1")
	second, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k2", "f2")
	third, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k3", "f3")

	// 占用最早的那把：它不该被淘汰，被淘汰的是次早的第二把。
	if !m.Acquire(first) {
		t.Fatal("占用应成功")
	}
	m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k4", "f4")

	if _, ok := m.Peek(first, pb.TransferDirection_TRANSFER_PULL); !ok {
		t.Fatal("被占用的凭据不应被淘汰")
	}
	if _, ok := m.Peek(second, pb.TransferDirection_TRANSFER_PULL); ok {
		t.Fatal("最早创建且未占用的凭据应被淘汰")
	}
	if _, ok := m.Peek(third, pb.TransferDirection_TRANSFER_PULL); !ok {
		t.Fatal("其它凭据不应受影响")
	}

	// 释放占用后，最早的那把重新成为淘汰目标。
	m.Release(first)
	m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k5", "f5")
	if _, ok := m.Peek(first, pb.TransferDirection_TRANSFER_PULL); ok {
		t.Fatal("最早创建且未占用的凭据应被淘汰")
	}
}

// TestCredentialLimitAppliesToAllClasses 三类凭据共用同一个上限。
func TestCredentialLimitAppliesToAllClasses(t *testing.T) {
	m := NewManager(time.Minute)
	m.SetLimit(2)

	m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k1", "f1")
	m.GrantOperator("file", pb.TransferDirection_TRANSFER_PULL, "k2", "f2", "admin", time.Minute)
	m.GrantCurl("admin", time.Minute)

	if got := m.Count(); got > 2 {
		t.Fatalf("存活凭据数 %d 超过统一上限 2", got)
	}
}

// TestGrantCurlCredentialShape 临时上传凭据本体是 32 位，且标识与之分离。
func TestGrantCurlCredentialShape(t *testing.T) {
	m := NewManager(time.Minute)
	credential, id, expires, evicted := m.GrantCurl("admin", time.Minute)
	if len(credential) != CredentialHexLen {
		t.Fatalf("凭据本体应为 %d 位，实际 %d 位", CredentialHexLen, len(credential))
	}
	if id == "" {
		t.Fatal("凭据标识不应为空")
	}
	if id == credential {
		t.Fatal("凭据标识必须与凭据本体分离")
	}
	if expires <= 0 {
		t.Fatal("过期时间应大于 0")
	}
	if evicted {
		t.Fatal("首次签发不应发生淘汰")
	}
}

// TestConsumeCurlOneShot 凭据受理一次后立即失效，且拒绝语义可区分。
func TestConsumeCurlOneShot(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _, _, _ := m.GrantCurl("admin", time.Minute)

	grant, st := m.ConsumeCurl(credential)
	if st != CurlOK || grant == nil {
		t.Fatalf("首次消费应成功，实际状态 %q", st)
	}
	if grant.ID == "" {
		t.Fatal("消费结果应带凭据标识")
	}

	_, st = m.ConsumeCurl(credential)
	if st != CurlUsed {
		t.Fatalf("重复消费应报「已被使用」，实际 %q", st)
	}
	if _, st = m.ConsumeCurl("never-issued-credential"); st != CurlInvalid {
		t.Fatalf("无效凭据应报 invalid，实际 %q", st)
	}
}

// TestConsumeCurlConcurrent 并发消费只有一个赢家。
func TestConsumeCurlConcurrent(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _, _, _ := m.GrantCurl("admin", time.Minute)

	const n = 8
	results := make(chan CurlStatus, n)
	for i := 0; i < n; i++ {
		go func() {
			_, st := m.ConsumeCurl(credential)
			results <- st
		}()
	}
	ok := 0
	for i := 0; i < n; i++ {
		if <-results == CurlOK {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("并发消费应有且只有一个赢家，实际 %d", ok)
	}
}

// TestConsumeCurlExpiry 过期凭据被拒绝，且拒绝语义是 expired。
func TestConsumeCurlExpiry(t *testing.T) {
	m := NewManager(time.Minute)
	credential, _, _, _ := m.GrantCurl("admin", -1) // ttl<=0 用缺省

	// 直接把到期时间前移，避免 sleep。
	m.mu.Lock()
	m.grants[credential].ExpiresAt = time.Now().Add(-time.Second)
	m.mu.Unlock()

	if _, st := m.ConsumeCurl(credential); st != CurlExpired {
		t.Fatalf("过期凭据应报 expired，实际 %q", st)
	}
}

// TestGrantCurlLimitEvictsOldest 达上限时淘汰最早创建的那一把。
func TestGrantCurlLimitEvictsOldest(t *testing.T) {
	m := NewManager(time.Minute)
	m.SetLimit(3)

	first, _, _, _ := m.GrantCurl("admin", time.Minute)
	second, _, _, _ := m.GrantCurl("admin", time.Minute)
	third, _, _, _ := m.GrantCurl("admin", time.Minute)

	// 第 4 把触发淘汰：第一把（最早创建）应失效。
	fourth, _, _, evicted := m.GrantCurl("admin", time.Minute)
	if !evicted {
		t.Fatal("达上限时签发应报告发生淘汰")
	}
	if _, st := m.ConsumeCurl(first); st != CurlRevoked {
		t.Fatalf("最早创建的凭据应被淘汰，实际 %q", st)
	}
	for _, credential := range []string{second, third, fourth} {
		if _, st := m.ConsumeCurl(credential); st != CurlOK {
			t.Fatalf("其它凭据不应受影响，实际 %q", st)
		}
	}
}

// TestGrantCurlTTLIndependent curl 类凭据的 TTL 不被授权表缺省 TTL 截断。
func TestGrantCurlTTLIndependent(t *testing.T) {
	m := NewManager(time.Minute) // 缺省 TTL 1 分钟
	credential, _, expires, _ := m.GrantCurl("admin", 30*time.Minute)
	if expires <= time.Now().Add(10*time.Minute).Unix() {
		t.Fatalf("curl 类凭据应使用自身 TTL，实际过期时间 %d", expires)
	}
	if _, st := m.ConsumeCurl(credential); st != CurlOK {
		t.Fatalf("凭据应可用，实际 %q", st)
	}
}

// TestListCurlOmitsCredential 列举结果不得包含凭据本体。
func TestListCurlOmitsCredential(t *testing.T) {
	m := NewManager(time.Minute)
	credential, id, _, _ := m.GrantCurl("admin", time.Minute)

	items := m.ListCurl()
	if len(items) != 1 {
		t.Fatalf("应列出 1 把凭据，实际 %d", len(items))
	}
	if items[0].ID != id {
		t.Fatalf("列举的标识应为 %q，实际 %q", id, items[0].ID)
	}
	// Grant 结构里根本没有承载凭据本体的字段——本体是授权表的键。
	for _, g := range items {
		if g.ID == credential {
			t.Fatal("列举结果不得包含凭据本体")
		}
	}
}

// TestListCurlExcludesOtherClasses 列举只含临时上传凭据。
func TestListCurlExcludesOtherClasses(t *testing.T) {
	m := NewManager(time.Minute)
	m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k", "f")
	m.GrantOperator("file", pb.TransferDirection_TRANSFER_PULL, "k", "f", "admin", time.Minute)
	m.GrantCurl("admin", time.Minute)

	if items := m.ListCurl(); len(items) != 1 {
		t.Fatalf("只应列出临时上传凭据，实际 %d 条", len(items))
	}
}

// TestRevokeCurl 撤销后凭据立即失效，其它凭据不受影响。
func TestRevokeCurl(t *testing.T) {
	m := NewManager(time.Minute)
	kept, _, _, _ := m.GrantCurl("admin", time.Minute)
	revoked, id, _, _ := m.GrantCurl("admin", time.Minute)

	if !m.RevokeCurl(id) {
		t.Fatal("撤销应返回成功")
	}
	if _, st := m.ConsumeCurl(revoked); st != CurlRevoked {
		t.Fatalf("已撤销的凭据应被拒绝，实际 %q", st)
	}
	if _, st := m.ConsumeCurl(kept); st != CurlOK {
		t.Fatalf("其它凭据不应受影响，实际 %q", st)
	}
	if m.RevokeCurl("no-such-id") {
		t.Fatal("撤销不存在的标识应返回 false")
	}
}

// TestGrantCurlClassIsolation curl 凭据不影响被控端与操作员凭据。
func TestGrantCurlClassIsolation(t *testing.T) {
	m := NewManager(time.Minute)
	curlCredential, _, _, _ := m.GrantCurl("admin", time.Minute)
	beaconCredential, _ := m.Grant(pb.TransferDirection_TRANSFER_PULL, "temp", "k", "f")
	opCredential, _ := m.GrantOperator("file", pb.TransferDirection_TRANSFER_PUSH, "k", "f", "admin", time.Minute)

	if _, st := m.ConsumeCurl(beaconCredential); st != CurlInvalid {
		t.Fatalf("被控端凭据不应被当作 curl 凭据消费，实际 %q", st)
	}
	if _, st := m.ConsumeCurl(opCredential); st != CurlInvalid {
		t.Fatalf("操作员凭据不应被当作 curl 凭据消费，实际 %q", st)
	}
	if _, st := m.ConsumeCurl(curlCredential); st != CurlOK {
		t.Fatalf("curl 凭据应可用，实际 %q", st)
	}
}
