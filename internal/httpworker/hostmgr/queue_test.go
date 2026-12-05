package hostmgr

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestQueueRejectsWhenNodeFull 断言节点待执行任务总数有硬上界（跨主机合计）。
//
// 此前只有「单主机 512 条」一个上限，节点总量随主机数线性放大；现在总数
// 固定在 MaxPendingTasks，与主机数量无关，超限返回 ErrQueueFull。
func TestQueueRejectsWhenNodeFull(t *testing.T) {
	m := New()
	// 分散到两台主机，证明上限是节点级而不是单主机级。
	for i := 0; i < MaxPendingTasks; i++ {
		host := "a"
		if i%2 == 1 {
			host = "b"
		}
		if err := m.Queue(host, Task{ID: fmt.Sprintf("t%d", i), Content: "x"}); err != nil {
			t.Fatalf("第 %d 条任务不应被拒：%v", i, err)
		}
	}
	if n := m.TaskCount(); n != MaxPendingTasks {
		t.Fatalf("节点待执行任务数 = %d，期望 %d", n, MaxPendingTasks)
	}

	err := m.Queue("c", Task{ID: "overflow", Content: "x"})
	if err == nil {
		t.Fatal("超出节点级上限时应拒绝入队")
	}
	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("失败原因应可用 errors.Is 判为 ErrQueueFull：%v", err)
	}
	for _, want := range []string{"任务队列已满", fmt.Sprintf("%d", MaxPendingTasks)} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("失败原因应包含 %q：%q", want, err.Error())
		}
	}
	if n := m.TaskCount(); n != MaxPendingTasks {
		t.Fatalf("拒绝后节点任务数 = %d，期望 %d", n, MaxPendingTasks)
	}
}

// TestQueueKeepsPerHostFIFO 断言上限改造没有破坏「按主机维度先进先出」：
// 不同主机的任务互不串序，各自按入队顺序被取走。
func TestQueueKeepsPerHostFIFO(t *testing.T) {
	m := New()
	for _, item := range []struct{ host, id string }{
		{"a", "a1"}, {"b", "b1"}, {"a", "a2"}, {"b", "b2"}, {"a", "a3"},
	} {
		if err := m.Queue(item.host, Task{ID: item.id, Content: item.id}); err != nil {
			t.Fatalf("入队 %s 失败：%v", item.id, err)
		}
	}

	if got, ok := m.Take("b"); !ok || got.ID != "b1" {
		t.Fatalf("b 的第一个任务 = %v/%v，期望 b1", got.ID, ok)
	}
	if n := m.TaskCount(); n != 4 {
		t.Fatalf("取走一条后节点任务数 = %d，期望 4", n)
	}
	for _, want := range []string{"a1", "a2", "a3"} {
		got, ok := m.Take("a")
		if !ok || got.ID != want {
			t.Fatalf("a 队列取出 = %v/%v，期望 %s", got.ID, ok, want)
		}
	}
	if _, ok := m.Take("a"); ok {
		t.Fatal("a 队列应已取空")
	}
	if got, ok := m.Take("b"); !ok || got.ID != "b2" {
		t.Fatalf("b 的第二个任务 = %v/%v，期望 b2", got.ID, ok)
	}
	if n := m.TaskCount(); n != 0 {
		t.Fatalf("全部取走后节点任务数 = %d，期望 0", n)
	}
}

// TestQueueRejectsOversizedContent 断言每主机内容体积上限仍然生效
// （条数上限之外的正交护栏）。
func TestQueueRejectsOversizedContent(t *testing.T) {
	m := New()
	big := strings.Repeat("A", 1<<20)
	for i := 0; i < MaxHostQueueBytes/len(big); i++ {
		if err := m.Queue("b", Task{ID: fmt.Sprintf("t%d", i), Content: big}); err != nil {
			t.Fatalf("第 %d 条任务不应被拒：%v", i, err)
		}
	}
	err := m.Queue("b", Task{ID: "overflow", Content: big})
	if err == nil {
		t.Fatal("超出体积上限时应拒绝入队")
	}
	if errors.Is(err, ErrQueueFull) {
		t.Fatal("体积上限不应被误判为节点任务数已满")
	}
	if n := m.QueueLen("b"); n != MaxHostQueueBytes/len(big) {
		t.Fatalf("队列长度 = %d，期望 %d", n, MaxHostQueueBytes/len(big))
	}
}

// TestPendingOrderedByEnqueueSeq 断言控制台队列快照按入队顺序跨主机稳定排序。
func TestPendingOrderedByEnqueueSeq(t *testing.T) {
	m := New()
	for _, item := range []struct{ host, id string }{
		{"a", "a1"}, {"b", "b1"}, {"a", "a2"},
	} {
		if err := m.Queue(item.host, Task{ID: item.id, Content: "x"}); err != nil {
			t.Fatalf("入队 %s 失败：%v", item.id, err)
		}
	}
	pending := m.Pending()
	if len(pending) != 3 {
		t.Fatalf("快照条数 = %d，期望 3", len(pending))
	}
	wantIDs := []string{"a1", "b1", "a2"}
	wantHosts := []string{"a", "b", "a"}
	for i, p := range pending {
		if p.Task.ID != wantIDs[i] || p.HostID != wantHosts[i] {
			t.Fatalf("第 %d 条快照 = %s@%s，期望 %s@%s", i, p.Task.ID, p.HostID, wantIDs[i], wantHosts[i])
		}
	}
	// 快照是副本：改动它不影响真实队列。
	pending[0].Task.Content = "tampered"
	if got, _ := m.Take("a"); got.Content != "x" {
		t.Fatalf("快照被修改后影响了真实队列：%q", got.Content)
	}
}

// TestCancelRemovesOnlyTarget 断言取消只移除目标任务，其余任务相对顺序不变。
func TestCancelRemovesOnlyTarget(t *testing.T) {
	m := New()
	for _, id := range []string{"a1", "a2", "a3"} {
		if err := m.Queue("a", Task{ID: id, Content: id}); err != nil {
			t.Fatalf("入队 %s 失败：%v", id, err)
		}
	}
	if err := m.Queue("b", Task{ID: "b1", Content: "b1"}); err != nil {
		t.Fatalf("入队 b1 失败：%v", err)
	}

	canceled, ok := m.Cancel("a2")
	if !ok || canceled.ID != "a2" || canceled.Content != "a2" {
		t.Fatalf("取消结果不符：%+v / %v", canceled, ok)
	}
	if n := m.TaskCount(); n != 3 {
		t.Fatalf("取消后节点任务数 = %d，期望 3", n)
	}
	if n := m.QueueLen("a"); n != 2 {
		t.Fatalf("a 队列长度 = %d，期望 2", n)
	}
	for _, want := range []string{"a1", "a3"} {
		if got, ok := m.Take("a"); !ok || got.ID != want {
			t.Fatalf("取消后 a 队列顺序不符：取到 %v/%v，期望 %s", got.ID, ok, want)
		}
	}
	if got, ok := m.Take("b"); !ok || got.ID != "b1" {
		t.Fatalf("取消 a2 不应影响 b 队列：%v/%v", got.ID, ok)
	}
}

// TestCancelMisses 断言未命中（不存在、空 ID、已被取走）都返回 false 且不改队列。
func TestCancelMisses(t *testing.T) {
	m := New()
	if err := m.Queue("a", Task{ID: "a1", Content: "a1"}); err != nil {
		t.Fatalf("入队失败：%v", err)
	}
	if _, ok := m.Cancel("nope"); ok {
		t.Fatal("不存在的任务不应取消成功")
	}
	if _, ok := m.Cancel(""); ok {
		t.Fatal("空任务 ID 不应取消成功")
	}
	if got, ok := m.Take("a"); !ok || got.ID != "a1" {
		t.Fatalf("取消未命中不应影响队列：%v/%v", got.ID, ok)
	}
	if _, ok := m.Cancel("a1"); ok {
		t.Fatal("已被心跳取走的任务不应能取消")
	}
}

// TestForgetDropsPendingCount 断言移除主机时节点任务计数同步回收。
func TestForgetDropsPendingCount(t *testing.T) {
	m := New()
	for i := 0; i < 3; i++ {
		if err := m.Queue("a", Task{ID: fmt.Sprintf("a%d", i), Content: "x"}); err != nil {
			t.Fatalf("入队失败：%v", err)
		}
	}
	if err := m.Queue("b", Task{ID: "b1", Content: "x"}); err != nil {
		t.Fatalf("入队失败：%v", err)
	}
	m.Forget("a")
	if n := m.TaskCount(); n != 1 {
		t.Fatalf("移除主机后节点任务数 = %d，期望 1", n)
	}
	if n := m.QueueLen("a"); n != 0 {
		t.Fatalf("移除主机后该主机队列长度 = %d，期望 0", n)
	}
}

// TestSessionKeyPrefersLiveSessionOverStaleRecovery 断言恢复路径返回生效的那把密钥。
//
// 恢复期间并发路径（后端紧接着发起的 alive 请求）可能已经用新密钥建好了会话；
// 此时 DB 里的旧密钥并不是生效的那把——拿它解封心跳/结果会 GCM 校验失败，
// 那一次心跳或结果回报就被丢弃了（结果不重传）。
func TestSessionKeyPrefersLiveSessionOverStaleRecovery(t *testing.T) {
	m := New()
	live := []byte("live-live-live-live-")
	stale := []byte("stale-stale-stale-")
	m.RecoverSessionFn = func(beaconID string) ([]byte, int, int, bool) {
		// 模拟并发路径先建好了会话（密钥与 DB 里的持久化密钥不同）。
		m.RestoreSession(beaconID, live, 10, 20)
		return stale, 10, 20, true
	}
	got, ok := m.SessionKey("beacon-1")
	if !ok {
		t.Fatal("会话应可用")
	}
	if string(got) != string(live) {
		t.Fatalf("应返回内存会话的密钥 %q，实际 %q", live, got)
	}
}
