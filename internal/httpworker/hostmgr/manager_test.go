package hostmgr

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPendingActivateSession(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("beacon-1", key)
	if _, ok := m.PendingKey("beacon-1"); !ok {
		t.Fatal("pending 未登记")
	}
	if _, ok := m.SessionKey("beacon-1"); ok {
		t.Fatal("未激活前不应有 active session")
	}
	if !m.ActivateSession("beacon-1", key) {
		t.Fatal("提升应成功")
	}
	got, ok := m.SessionKey("beacon-1")
	if !ok || string(got) != string(key) {
		t.Fatalf("激活后的会话密钥不正确: %x ok=%v", got, ok)
	}
	if _, ok := m.PendingKey("beacon-1"); ok {
		t.Fatal("激活后 pending 应被清除")
	}
}

// TestPendingDoesNotReplaceActive 验证 pending 永远不顶替已激活的会话。
func TestPendingDoesNotReplaceActive(t *testing.T) {
	m := New()
	active := []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	pending := []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	m.PutPending("b", active)
	if !m.ActivateSession("b", active) {
		t.Fatal("首次提升应成功")
	}
	m.PutPending("b", pending)
	if m.ActivateSession("b", pending) {
		t.Fatal("已有活跃会话时不应完成提升")
	}
	got, ok := m.SessionKey("b")
	if !ok || string(got) != string(active) {
		t.Fatalf("活跃会话被顶替: %x ok=%v", got, ok)
	}
}

// TestPromoteRequiresNoActiveSession 验证提升不会覆盖已存在的活跃会话，
// 且提升后待确认会话被消费。
func TestPromoteRequiresNoActiveSession(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("b", key)
	if !m.PromoteSession("b", key, 10, 20) {
		t.Fatal("无活跃会话时应能提升")
	}
	if _, ok := m.PendingKey("b"); ok {
		t.Fatal("提升后待确认会话应被消费")
	}
	if m.PromoteSession("b", key, 10, 20) {
		t.Fatal("已有活跃会话时不应再次提升")
	}
}

// TestPromoteRecordsReportedTiming 验证提升时按上报值固定存活期。
func TestPromoteRecordsReportedTiming(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("b", key)
	if !m.PromoteSession("b", key, 300, 0) {
		t.Fatal("提升应成功")
	}
	m.mu.Lock()
	s := m.sessions["b"]
	expires := s.Expires
	m.mu.Unlock()
	want := time.Now().Add(360 * time.Second).Unix()
	if expires < want-5 || expires > want+5 {
		t.Fatalf("存活期截止 = %d，期望约 %d", expires, want)
	}
}

func TestNonceReplay(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("b", key)
	m.ActivateSession("b", key)
	if !m.CheckNonce("b", "nonce-1", time.Minute) {
		t.Fatal("首次 nonce 应通过")
	}
	if m.CheckNonce("b", "nonce-1", time.Minute) {
		t.Fatal("重复 nonce 应被拒绝")
	}
	if !m.CheckNonce("b", "nonce-2", time.Minute) {
		t.Fatal("不同 nonce 应通过")
	}
}

// TestNonceContinuousAcrossPromotion 验证防重放缓存不随会话提升而重置：
// pending 阶段登记的 nonce 在提升为 active 后仍然拒绝重放。
func TestNonceContinuousAcrossPromotion(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("b", key)
	if !m.CheckNonce("b", "nonce-1", time.Minute) {
		t.Fatal("pending 阶段的 nonce 应登记成功")
	}
	if !m.ActivateSession("b", key) {
		t.Fatal("提升应成功")
	}
	if m.CheckNonce("b", "nonce-1", time.Minute) {
		t.Fatal("提升后同一 nonce 仍应被拒绝")
	}
	if !m.CheckNonce("b", "nonce-2", time.Minute) {
		t.Fatal("提升后的新 nonce 应通过")
	}
}

// TestSessionTTL 验证会话存活期的推导与上下限。
func TestSessionTTL(t *testing.T) {
	cases := []struct {
		sleep  int
		jitter int
		want   time.Duration
	}{
		{0, 0, 120 * time.Second},
		{5, 50, 120 * time.Second},
		{300, 0, 360 * time.Second},
		{60, 50, 150 * time.Second},
		{3000, 50, 1800 * time.Second},
	}
	for _, c := range cases {
		if got := SessionTTL(c.sleep, c.jitter); got != c.want {
			t.Fatalf("SessionTTL(%d,%d) = %v，期望 %v", c.sleep, c.jitter, got, c.want)
		}
	}
}

// TestExpiredSessionPruned 验证超过存活期的会话被淘汰。
func TestExpiredSessionPruned(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("b", key)
	m.PromoteSession("b", key, 10, 0)
	m.mu.Lock()
	m.sessions["b"].Expires = time.Now().Add(-time.Second).Unix()
	m.mu.Unlock()
	if _, ok := m.ActiveKey("b"); ok {
		t.Fatal("过期会话应被淘汰")
	}
	if n := m.SessionCount(); n != 0 {
		t.Fatalf("SessionCount = %d，期望 0", n)
	}
}

// TestRestoredSessionExpiresAfterTTL 验证惰性恢复的会话同样受存活期约束：
// 恢复时按后端上报的心跳参数推导截止时间，到期后按存活期淘汰。
//
// 恢复出来的会话若永不过期，监听器重启后重新编译重投的载荷就永远顶不掉
// 那条陈旧会话——握手反复被拒，主机永久离线且没有恢复手段。
func TestRestoredSessionExpiresAfterTTL(t *testing.T) {
	m := New()
	m.RestoreSession("b", []byte("0123456789abcdef0123456789abcdef"), 10, 20)
	m.mu.Lock()
	expires := m.sessions["b"].Expires
	m.mu.Unlock()
	want := time.Now().Add(SessionTTL(10, 20)).Unix()
	if expires < want-5 || expires > want+5 {
		t.Fatalf("恢复的会话存活期截止 = %d，期望约 %d", expires, want)
	}
	if _, ok := m.ActiveKey("b"); !ok {
		t.Fatal("恢复的会话在存活期内应可用")
	}
	// 存活期到期：按存活期淘汰，后端重新握手时得以恢复为活跃会话。
	m.mu.Lock()
	m.sessions["b"].Expires = time.Now().Add(-time.Second).Unix()
	m.mu.Unlock()
	if _, ok := m.ActiveKey("b"); ok {
		t.Fatal("过期后恢复的会话应被淘汰")
	}
}

// TestSessionCapEvictsOldest 验证会话数超上限时淘汰最久未见者。
func TestSessionCapEvictsOldest(t *testing.T) {
	m := New()
	m.SetMaxSessions(2)
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PutPending("old", key)
	m.PromoteSession("old", key, 10, 0)
	m.mu.Lock()
	m.sessions["old"].LastSeen = 100
	m.mu.Unlock()

	m.PutPending("mid", key)
	m.PromoteSession("mid", key, 10, 0)
	m.mu.Lock()
	m.sessions["mid"].LastSeen = 200
	m.mu.Unlock()

	m.PutPending("new", key)
	m.PromoteSession("new", key, 10, 0)

	if _, ok := m.ActiveKey("old"); ok {
		t.Fatal("最久未见的会话应被淘汰")
	}
	if _, ok := m.ActiveKey("mid"); !ok {
		t.Fatal("较新的会话应保留")
	}
	if _, ok := m.ActiveKey("new"); !ok {
		t.Fatal("新会话应建立")
	}
}

func TestTouchAndOnline(t *testing.T) {
	m := New()
	m.RestoreSession("b", []byte("0123456789abcdef0123456789abcdef"), 10, 20)
	if !m.Touch("b") {
		t.Fatal("已恢复会话应能 Touch")
	}
	now := time.Now().Unix()
	if !m.OnlineWithin("b", now, 60) {
		t.Fatal("刚心跳应在线")
	}
	if m.OnlineWithin("b", now+120, 60) {
		t.Fatal("超过余量应离线")
	}
	if n := m.OnlineCount(now, 60); n != 1 {
		t.Fatalf("OnlineCount = %d，期望 1", n)
	}
	if n := m.OnlineCount(now+120, 60); n != 0 {
		t.Fatalf("过期后 OnlineCount = %d，期望 0", n)
	}
}

func TestRecoverSession(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.RecoverSessionFn = func(beaconID string) ([]byte, int, int, bool) {
		if beaconID == "persisted" {
			return key, 10, 20, true
		}
		return nil, 0, 0, false
	}
	got, ok := m.SessionKey("persisted")
	if !ok || string(got) != string(key) {
		t.Fatalf("持久化会话未恢复: %x ok=%v", got, ok)
	}
	if _, ok := m.SessionKey("unknown"); ok {
		t.Fatal("未知会话不应恢复")
	}
}

func TestForgetClearsState(t *testing.T) {
	m := New()
	m.RestoreSession("b", []byte("0123456789abcdef0123456789abcdef"), 10, 20)
	m.Queue("b", Task{ID: "t1"})
	m.CheckNonce("b", "nonce-1", time.Minute)
	m.Forget("b")
	if _, ok := m.SessionKey("b"); ok {
		t.Fatal("Forget 后会话应清除")
	}
	if n := m.QueueLen("b"); n != 0 {
		t.Fatalf("Forget 后队列应为空，实际 %d", n)
	}
	m.mu.Lock()
	_, stillThere := m.nonces["b"]
	m.mu.Unlock()
	if stillThere {
		t.Fatal("Forget 后 nonce 缓存应清空")
	}
}

func TestPendingCap(t *testing.T) {
	m := New()
	for i := 0; i < pendingLimit+20; i++ {
		m.PutPending(fmt.Sprintf("b%d", i), []byte("0123456789abcdef0123456789abcdef"))
	}
	if n := m.PendingCount(); n > pendingLimit {
		t.Fatalf("pending 数量 = %d，超过上限 %d", n, pendingLimit)
	}
}

// TestPendingExpiryLogged 验证握手后未完成上线的待确认会话被丢弃时留痕。
func TestPendingExpiryLogged(t *testing.T) {
	m := New()
	var logs []string
	m.Logf = func(path, msg string) { logs = append(logs, msg) }
	m.PutPending("b", []byte("0123456789abcdef0123456789abcdef"))
	m.mu.Lock()
	p := m.pending["b"]
	p.expires = time.Now().Add(-time.Second)
	m.pending["b"] = p
	m.mu.Unlock()
	m.PendingCount()
	if len(logs) == 0 {
		t.Fatal("待确认会话过期应写系统日志")
	}
	if !strings.Contains(logs[0], "b") {
		t.Fatalf("日志应包含主机标识: %q", logs[0])
	}
}

func TestTaskFIFO(t *testing.T) {
	m := New()
	m.Queue("b", Task{ID: "t1"})
	m.Queue("b", Task{ID: "t2"})
	if task, ok := m.Take("b"); !ok || task.ID != "t1" {
		t.Fatalf("第一个任务 = %+v", task)
	}
	if task, ok := m.Take("b"); !ok || task.ID != "t2" {
		t.Fatalf("第二个任务 = %+v", task)
	}
	if _, ok := m.Take("b"); ok {
		t.Fatal("队列空时不应取到任务")
	}
}

// TestSetSessionSleepFollowsReportedInterval 验证会话存活期跟随后门回报的新 sleep。
//
// 0x002 把基础 sleep 从 10 秒调到 900 秒后，若会话仍按旧的 10 秒推导存活期
// （SessionTTL(10,20) = 120 秒），主机在两次心跳之间就被判离线，后续任务
// 连下发入口都过不去。存活期必须按新间隔重算。
func TestSetSessionSleepFollowsReportedInterval(t *testing.T) {
	m := New()
	key := []byte("0123456789abcdef0123456789abcdef")
	m.PromoteSession("b", key, 10, 20)
	if !m.SetSessionSleep("b", 900) {
		t.Fatal("活跃会话应能更新基础 sleep")
	}
	now := time.Now().Unix()
	m.mu.Lock()
	s := m.sessions["b"]
	sleep, jitter, expires := s.SleepSeconds, s.JitterPercent, s.Expires
	m.mu.Unlock()
	if sleep != 900 {
		t.Fatalf("会话 sleep = %d，期望 900", sleep)
	}
	want := time.Now().Add(SessionTTL(900, jitter)).Unix()
	if expires < want-5 || expires > want+5 {
		t.Fatalf("会话截止 = %d，期望约 %d（旧 sleep 只给 %d 秒）", expires, want, SessionTTL(10, 20)/time.Second)
	}
	if expires-now <= int64(SessionTTL(10, jitter)/time.Second) {
		t.Fatalf("存活期没有跟上新 sleep：剩余 %d 秒仍不大于旧间隔推导值", expires-now)
	}
	if m.SetSessionSleep("missing", 900) {
		t.Fatal("不存在的会话不应返回 true")
	}
	if m.SetSessionSleep("b", 0) {
		t.Fatal("非法 sleep 不应生效")
	}
}
