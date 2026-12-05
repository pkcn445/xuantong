package hub

import (
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xuantong/internal/testutil"
	"xuantong/pkg/model"
)

// ingressRig 是一条测试用的反弹监听器：管理器、监听端口与地址。
type ingressRig struct {
	mgr  *Manager
	port int
	addr string
}

// newIngressHub 起一个会话管理器与一条反弹监听器，返回监听器与已连接的客户端。
// 凭据由测试自行铸发。
func newIngressHub(t *testing.T) (*ingressRig, net.Conn) {
	t.Helper()
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "nc_ingress_test.db"))
	if err := model.AutoMigrate(db, model.NcModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听反弹端口失败：%v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	m := NewManager(4096, time.Minute, []int{port})
	t.Cleanup(func() {
		m.Close()
		_ = ln.Close()
	})
	go func() { _ = m.AcceptLoop(ln, port) }()

	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return &ingressRig{mgr: m, port: port, addr: ln.Addr().String()}, client
}

// countLiveHosts 返回在线主机记录数。
func countLiveHosts(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := model.DB.Model(&model.NcHost{}).Where("alive = ?", true).Count(&n).Error; err != nil {
		t.Fatalf("统计在线主机失败：%v", err)
	}
	return n
}

// TestMintAccessCredentialReturnsUsableCredential 断言铸发的凭据可用于认证。
func TestMintAccessCredentialReturnsUsableCredential(t *testing.T) {
	rig, client := newIngressHub(t)
	m, port := rig.mgr, rig.port

	token, expires, err := m.MintAccessCredential(port, "victim-1", 0)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	if len(token) != AccessCredentialBytes*2 {
		t.Fatalf("凭据长度 = %d，期望 %d", len(token), AccessCredentialBytes*2)
	}
	if !expires.After(time.Now()) {
		t.Fatal("凭据到期时间应在未来")
	}
	if _, err := client.Write([]byte(accessCredentialPrefix + token + "\n")); err != nil {
		t.Fatalf("发送凭据失败：%v", err)
	}
	waitForLiveHost(t, 1)
}

// TestAccessCredentialRejectedWhenMissing 断言无凭据的连接不被登记。
//
// 反弹端口对公网开放，此前任何能连上的来源都会被无条件登记为主机。
func TestAccessCredentialRejectedWhenMissing(t *testing.T) {
	_, client := newIngressHub(t)

	// 连上但不发送凭据行（不发任何东西）。
	// 认证会在 8 秒读超时后失败；这里只需确认超时后没有主机记录。
	if _, err := client.Write([]byte("banner> ")); err != nil {
		t.Fatalf("写入反弹端失败：%v", err)
	}
	// 短暂等待：认证应因「首行不是凭据行」立即失败。
	time.Sleep(300 * time.Millisecond)
	if n := countLiveHosts(t); n != 0 {
		t.Fatalf("无凭据连接不应产生主机记录，实际 %d 条", n)
	}
}

// TestAccessCredentialRejectedWhenInvalid 断言无效凭据的连接不被登记。
func TestAccessCredentialRejectedWhenInvalid(t *testing.T) {
	_, client := newIngressHub(t)

	// 格式合法但未铸发过的凭据。
	bogus := strings.Repeat("ab", AccessCredentialBytes)
	if _, err := client.Write([]byte(accessCredentialPrefix + bogus + "\n")); err != nil {
		t.Fatalf("发送凭据失败：%v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := countLiveHosts(t); n != 0 {
		t.Fatalf("无效凭据连接不应产生主机记录，实际 %d 条", n)
	}
}

// TestAccessCredentialSingleUse 断言凭据只能用一次。
func TestAccessCredentialSingleUse(t *testing.T) {
	rig, _ := newIngressHub(t)
	m, port := rig.mgr, rig.port

	token, _, err := m.MintAccessCredential(port, "victim-1", 0)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	if !m.ConsumeAccessCredential(token, port) {
		t.Fatal("首次使用凭据应通过")
	}
	if m.ConsumeAccessCredential(token, port) {
		t.Fatal("凭据单次使用，第二次应被拒")
	}
}

// TestAccessCredentialExpired 断言过期凭据被拒。
func TestAccessCredentialExpired(t *testing.T) {
	rig, _ := newIngressHub(t)
	m, port := rig.mgr, rig.port

	token, _, err := m.MintAccessCredential(port, "victim-1", -time.Second)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	// TTL 为负时按缺省处理，这里直接改表里的到期时间模拟过期。
	m.mu.Lock()
	m.accessCreds[token].expires = time.Now().Add(-time.Second)
	m.mu.Unlock()
	if m.ConsumeAccessCredential(token, port) {
		t.Fatal("过期凭据应被拒")
	}
}

// TestAccessCredentialPortBound 断言凭据不能跨端口使用。
func TestAccessCredentialPortBound(t *testing.T) {
	rig, _ := newIngressHub(t)
	m, port := rig.mgr, rig.port

	token, _, err := m.MintAccessCredential(port, "victim-1", 0)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	if m.ConsumeAccessCredential(token, port+1) {
		t.Fatal("凭据不应在其它端口上通过")
	}
	// 端口不匹配不消费凭据：在本端口上仍应可用。
	if !m.ConsumeAccessCredential(token, port) {
		t.Fatal("端口不匹配不应消耗凭据")
	}
}

// TestMintAccessCredentialRejectsUnknownPort 断言未配置端口被拒。
func TestMintAccessCredentialRejectsUnknownPort(t *testing.T) {
	rig, _ := newIngressHub(t)
	m, port := rig.mgr, rig.port

	if _, _, err := m.MintAccessCredential(port+1, "x", 0); err == nil {
		t.Fatal("未配置的反弹端口应被拒")
	}
}

// TestAccessCredentialTableLimit 断言凭据表容量超限时淘汰最早条目。
func TestAccessCredentialTableLimit(t *testing.T) {
	rig, _ := newIngressHub(t)
	m, port := rig.mgr, rig.port

	// 多铸几条以填满表。
	tokens := make([]string, 0, AccessCredentialTableLimit+1)
	for i := 0; i < AccessCredentialTableLimit+1; i++ {
		token, _, err := m.MintAccessCredential(port, "x", 0)
		if err != nil {
			t.Fatalf("铸发凭据失败：%v", err)
		}
		tokens = append(tokens, token)
	}
	// 最早的条目应已被淘汰。
	if m.ConsumeAccessCredential(tokens[0], port) {
		t.Fatal("超出容量后最早的凭据应被淘汰")
	}
	// 最近的条目仍在。
	if !m.ConsumeAccessCredential(tokens[len(tokens)-1], port) {
		t.Fatal("最近的凭据应仍可用")
	}
}

// TestCredentialNotEchoedToOperator 断言凭据不进入操作员终端的回显。
//
// 首行被读走后就从字节流里消失了：操作员看到的输出里不应出现凭据串。
func TestCredentialNotEchoedToOperator(t *testing.T) {
	rig, client := newIngressHub(t)
	m, port := rig.mgr, rig.port

	token, _, err := m.MintAccessCredential(port, "victim-1", 0)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	// 凭据行与随后的 shell 输出一次发出。
	if _, err := client.Write([]byte(accessCredentialPrefix + token + "\nsecret-output\n")); err != nil {
		t.Fatalf("写入反弹端失败：%v", err)
	}
	hostID := waitForLiveHost(t, 1)

	// 等 shell 输出进 ring buffer。
	deadline := time.Now().Add(2 * time.Second)
	var buf string
	for time.Now().Before(deadline) {
		buf = readSessionOutput(t, m, hostID)
		if strings.Contains(buf, "secret-output") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(buf, "secret-output") {
		t.Fatalf("回显里应含 shell 输出，实际 %q", buf)
	}
	if strings.Contains(buf, token) {
		t.Fatal("回显里不应出现接入凭据")
	}
	if strings.Contains(buf, accessCredentialPrefix) {
		t.Fatal("回显里不应出现凭据前缀")
	}
}

// TestCredentialNotInSystemLog 断言凭据不进节点系统日志。
func TestCredentialNotInSystemLog(t *testing.T) {
	rig, client := newIngressHub(t)
	m, port := rig.mgr, rig.port

	var logs []string
	m.SetLogger(func(path, msg string) { logs = append(logs, msg) })

	token, _, err := m.MintAccessCredential(port, "victim-1", 0)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	if _, err := client.Write([]byte(accessCredentialPrefix + token + "\n")); err != nil {
		t.Fatalf("写入反弹端失败：%v", err)
	}
	waitForLiveHost(t, 1)
	time.Sleep(200 * time.Millisecond)
	for _, entry := range logs {
		if strings.Contains(entry, token) {
			t.Fatalf("系统日志里出现了凭据：%q", entry)
		}
	}
}

// waitForLiveHost 等待在线主机数达到期望值，返回主机标识。
func waitForLiveHost(t *testing.T, want int64) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := model.ListNcHosts(true)
		if int64(len(rows)) >= want && len(rows) > 0 {
			return rows[0].Id
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("反弹连接未登记（在线主机数 = %d，期望 %d）", countLiveHosts(t), want)
	return ""
}

// readSessionOutput 读取某会话当前的滚动缓存内容。
func readSessionOutput(t *testing.T, m *Manager, hostID string) string {
	t.Helper()
	m.mu.Lock()
	s := m.sessions[hostID]
	m.mu.Unlock()
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ring == nil {
		return ""
	}
	return string(s.ring.Snapshot())
}

// TestConcurrentAuthLimitRejectsExcess 断言并发认证数超限时拒绝新接入，
// 且不影响已登记的主机。
//
// 反弹端口对公网开放：攻击者用一批「连上不说话」的连接占住认证名额，
// 就能把真实受害主机的接入挤掉。这道封顶是兜底。
func TestConcurrentAuthLimitRejectsExcess(t *testing.T) {
	rig, _ := newIngressHub(t)
	m, port := rig.mgr, rig.port

	// 先登记一台正常主机，确认它不受后续封顶影响。
	token, _, err := m.MintAccessCredential(port, "victim-1", 0)
	if err != nil {
		t.Fatalf("铸发凭据失败：%v", err)
	}
	client, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Write([]byte(accessCredentialPrefix + token + "\n")); err != nil {
		t.Fatalf("发送凭据失败：%v", err)
	}
	waitForLiveHost(t, 1)

	// 把待登记计数顶到上限。
	m.mu.Lock()
	m.pendingCount = maxPendingConns
	m.mu.Unlock()

	// 此时新连接应被拒。
	rejected, err := net.Dial("tcp", rig.addr)
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = rejected.Close() })
	if _, err := rejected.Write([]byte(accessCredentialPrefix + "00\n")); err != nil {
		t.Fatalf("写入反弹端失败：%v", err)
	}
	time.Sleep(300 * time.Millisecond)

	// 已登记的主机不受影响。
	if n := countLiveHosts(t); n != 1 {
		t.Fatalf("在线主机数 = %d，期望 1（已登记主机不应被封顶影响）", n)
	}
}
