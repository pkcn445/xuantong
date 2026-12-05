package core

import (
	"strings"
	"testing"
	"time"
)

// resetPending 清空待发队列，用例之间互相隔离。
func resetPending() {
	pendingMu.Lock()
	pendingResults = nil
	lostResults = nil
	pendingMu.Unlock()
}

// TestRunTaskRecoversPanic 验证任务体崩溃不会带走后门：
// panic 被兜住，并转成一条带原任务令牌的失败结果——
// 没有这道兜底，一个畸形任务就能远程杀掉后门。
func TestRunTaskRecoversPanic(t *testing.T) {
	resetPending()
	const token = int64(42)
	done := make(chan struct{})
	runTask("beacon", token, func() {
		defer close(done)
		panic("boom")
	})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("任务体未在预期时间内结束")
	}

	// 崩溃回执走的是「先发送、失败再入队」的路径，没有会话时留在待发队列里。
	deadline := time.Now().Add(2 * time.Second)
	for {
		pendingMu.Lock()
		queued := len(pendingResults)
		pendingMu.Unlock()
		if queued > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("任务崩溃应回执一条失败结果")
		}
		time.Sleep(10 * time.Millisecond)
	}

	pendingMu.Lock()
	got := pendingResults[0]
	pendingMu.Unlock()
	if got.Time != token {
		t.Fatalf("失败结果应带原任务令牌: %d != %d", got.Time, token)
	}
	if !strings.Contains(got.Result, "任务执行异常") {
		t.Fatalf("失败结果正文不对: %s", got.Result)
	}
}

// TestResultQueueOverflowReportsLost 验证结果队列溢出时丢最老的一条，
// 并给它补一张丢失回执：丢可以，但操作员要看到这条任务失败，
// 而不是永远没有结果、也没有失败标记。
func TestResultQueueOverflowReportsLost(t *testing.T) {
	resetPending()
	for i := 0; i < maxPendingResult+1; i++ {
		enqueueResult(TaskRst{Time: int64(i + 1), Result: "r"})
	}

	pendingMu.Lock()
	pending := len(pendingResults)
	lost := append([]TaskRst(nil), lostResults...)
	pendingMu.Unlock()

	if pending != maxPendingResult {
		t.Fatalf("待发队列长度应保持在上限: %d != %d", pending, maxPendingResult)
	}
	if len(lost) != 1 {
		t.Fatalf("被丢弃的结果应补一张丢失回执: %d != 1", len(lost))
	}
	if lost[0].Time != 1 {
		t.Fatalf("丢失回执应指向被丢弃的最老一条: %d != 1", lost[0].Time)
	}
	if !strings.Contains(lost[0].Result, "结果丢失") {
		t.Fatalf("丢失回执正文不对: %s", lost[0].Result)
	}
}
