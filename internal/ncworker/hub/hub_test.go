package hub

import (
	"errors"
	"net"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeListener 是一个按脚本返回错误的监听器，用于验证 AcceptLoop 的容错。
//
// Accept 在 accept 循环的 goroutine 里跑，断言在测试 goroutine 里读——
// 两者并发访问 calls，必须加锁（否则该包无法用 -race 当门禁）。
type fakeListener struct {
	mu sync.Mutex
	errs []error
	// defaultErr 是脚本用尽后持续返回的错误；为 nil 时返回一次性致命错误。
	defaultErr error
	calls      int
}

func (f *fakeListener) Accept() (net.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls-1 < len(f.errs) {
		return nil, f.errs[f.calls-1]
	}
	if f.defaultErr != nil {
		return nil, f.defaultErr
	}
	return nil, errors.New("no more scripted errors")
}

// callCount 返回已 accept 的次数（加锁读取）。
func (f *fakeListener) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeListener) Close() error   { return nil }
func (f *fakeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4444} }

// TestIsTemporaryAcceptError 临时性错误可重试，致命错误不可重试。
func TestIsTemporaryAcceptError(t *testing.T) {
	retryable := []error{
		syscall.ECONNABORTED,
		syscall.EINTR,
		syscall.ECONNRESET,
		syscall.EMFILE,
		syscall.ENFILE,
		syscall.ENOBUFS,
	}
	for _, err := range retryable {
		if !isTemporaryAcceptError(err) {
			t.Fatalf("%v 应视为临时性错误", err)
		}
	}
	if isTemporaryAcceptError(net.ErrClosed) {
		t.Fatal("监听器已关闭不应重试")
	}
	if isTemporaryAcceptError(errors.New("boom")) {
		t.Fatal("未知错误不应视为临时性错误")
	}
	if isTemporaryAcceptError(nil) {
		t.Fatal("nil 不应是临时性错误")
	}
}

// TestAcceptLoopSurvivesTemporaryError 临时性错误不得让 accept 循环退出。
//
// 旧实现对任何 Accept 错误都 return，错误一路传到 cmd/nc_worker 的
// log.Fatalln，一次网络抖动就会让整个节点退出。
func TestAcceptLoopSurvivesTemporaryError(t *testing.T) {
	// 脚本用尽后持续返回临时性错误：循环必须一直活着。
	ln := &fakeListener{
		errs: []error{
			syscall.ECONNABORTED,
			syscall.EINTR,
		},
		defaultErr: syscall.ECONNABORTED,
	}
	m := NewManager(64*1024, 60*time.Second, []int{4444})
	done := make(chan error, 1)
	go func() { done <- m.AcceptLoop(ln, 4444) }()

	select {
	case err := <-done:
		t.Fatalf("临时性错误不应终止循环，实际返回：%v", err)
	case <-time.After(300 * time.Millisecond):
	}
	// 两个脚本错误都被消费掉，且循环仍在继续 accept。
	if n := ln.callCount(); n < 5 {
		t.Fatalf("循环应继续 accept，实际调用 %d 次", n)
	}
}

// TestAcceptLoopReturnsOnFatalError 致命错误（监听器关闭）应退出循环。
func TestAcceptLoopReturnsOnFatalError(t *testing.T) {
	ln := &fakeListener{errs: []error{net.ErrClosed}}
	m := NewManager(64*1024, 60*time.Second, []int{4444})
	done := make(chan error, 1)
	go func() { done <- m.AcceptLoop(ln, 4444) }()

	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("应返回监听器关闭错误，实际：%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("致命错误后循环应退出")
	}
}
