//go:build windows

package bof

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

type beaconCallback struct {
	fn  uintptr
	ctx uintptr
}

type bofSession struct {
	out *Output

	mu         sync.Mutex
	cbs        map[int32][]beaconCallback
	cbCount    int
	done       chan struct{}
	doneClosed bool
	expired    bool
	killed     bool
	kill       chan struct{}
	phase      string
}

var (
	sessionMu     sync.Mutex
	activeSession *bofSession

	tlsOnce  sync.Once
	tlsIndex uint32
)

func ensureTLS() {
	tlsOnce.Do(func() {
		idx, _, _ := procTlsAlloc.Call()
		if idx == ^uintptr(0) {
			tlsIndex = 0
			return
		}
		tlsIndex = uint32(idx)
	})
}

func setTLS(s *bofSession) {
	ensureTLS()
	if tlsIndex == 0 {
		return
	}
	var v uintptr
	if s != nil {
		v = uintptr(unsafe.Pointer(s))
	}
	procTlsSetValue.Call(uintptr(tlsIndex), v)
}

func getSession() *bofSession {
	ensureTLS()
	if tlsIndex != 0 {
		if v, _, _ := procTlsGetValue.Call(uintptr(tlsIndex)); v != 0 {
			return (*bofSession)(unsafe.Pointer(v))
		}
	}
	sessionMu.Lock()
	defer sessionMu.Unlock()
	return activeSession
}

func beginSession(out *Output) (*bofSession, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	if activeSession != nil {
		return nil, fmt.Errorf("另一个 BOF 正在执行，请稍后重试")
	}
	s := &bofSession{
		out:   out,
		cbs:   make(map[int32][]beaconCallback),
		done:  make(chan struct{}),
		kill:  make(chan struct{}),
		phase: "entry",
	}
	activeSession = s
	return s, nil
}

func endSession(s *bofSession) {
	sessionMu.Lock()
	if activeSession == s {
		activeSession = nil
	}
	sessionMu.Unlock()
}

// addCallback registers one output callback. It returns false when the
// session has already expired (the BOF entry timed out), so the caller can
// report FAILED instead of pretending the registration succeeded.
func (s *bofSession) addCallback(kind int32, fn, ctx uintptr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expired {
		return false
	}
	s.cbs[kind] = append(s.cbs[kind], beaconCallback{fn: fn, ctx: ctx})
	s.cbCount++
	return true
}

// removeCallback unregisters one output callback. It returns false only when
// the session has already expired; unregistering a callback that is no longer
// registered is still successful (idempotent), so CS-style cleanup code that
// unregisters defensively does not see a spurious failure.
func (s *bofSession) removeCallback(kind int32, fn, ctx uintptr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expired {
		return false
	}
	list := s.cbs[kind]
	for i, c := range list {
		if c.fn == fn && c.ctx == ctx {
			s.cbs[kind] = append(list[:i], list[i+1:]...)
			s.cbCount--
			break
		}
	}
	if s.cbCount <= 0 && !s.doneClosed {
		s.doneClosed = true
		close(s.done)
	}
	return true
}

func (s *bofSession) callbacksFor(kind int32) []beaconCallback {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expired {
		return nil
	}
	return append([]beaconCallback(nil), s.cbs[kind]...)
}

func (s *bofSession) isExpired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expired
}

// waitKill 等待异步回调全部注销或会话被操作员终止；返回 true 表示被终止。
// 不设时限：长跑异步 BOF 的生命周期由操作员经 0xAB 治理。
func (s *bofSession) waitKill() bool {
	s.mu.Lock()
	if s.cbCount <= 0 || s.doneClosed {
		s.mu.Unlock()
		return false
	}
	done := s.done
	s.mu.Unlock()
	select {
	case <-done:
		return false
	case <-s.kill:
		return true
	}
}

// closeKill 请求终止会话（幂等）。只发信号，实际的线程终止与占位释放由
// Run/RunPE 在会话协程里完成。
func (s *bofSession) closeKill() {
	s.mu.Lock()
	if !s.killed {
		s.killed = true
		close(s.kill)
	}
	s.mu.Unlock()
}

func (s *bofSession) setPhase(p string) {
	s.mu.Lock()
	s.phase = p
	s.mu.Unlock()
}

func (s *bofSession) expire() {
	s.mu.Lock()
	s.expired = true
	s.mu.Unlock()
}

// KillActive 请求终止当前活跃的 BOF/PE 会话（0xAB kill）。返回 false 表示
// 当前没有活跃会话。入口线程的终止与异步回传的断开由 Run/RunPE 的会话
// 协程完成——那里才持有线程句柄与等待逻辑。
func KillActive() bool {
	sessionMu.Lock()
	s := activeSession
	sessionMu.Unlock()
	if s == nil {
		return false
	}
	s.closeKill()
	return true
}

// ActiveState 返回当前活跃会话的执行阶段与已收集输出字节数，供 0xAB list
// 组装运行中插件条目。phase 为 entry（入口执行中）或 async（入口已返回、
// 回调未注销）；没有活跃会话时 ok 为 false。
func ActiveState() (ok bool, phase string, bytes int) {
	sessionMu.Lock()
	s := activeSession
	sessionMu.Unlock()
	if s == nil {
		return false, "", 0
	}
	s.mu.Lock()
	phase = s.phase
	s.mu.Unlock()
	return true, phase, s.out.Size()
}

// emit dispatches Beacon output. A registered callback for the type
// intercepts the output; otherwise it is collected for the task result.
func emit(kind int32, dataPtr uintptr, n int32) {
	s := getSession()
	if s == nil || dataPtr == 0 || n <= 0 || s.isExpired() {
		return
	}
	if cbs := s.callbacksFor(kind); len(cbs) > 0 {
		if n > MaxOutput*2 {
			n = MaxOutput * 2
		}
		for _, cb := range cbs {
			safeSyscall(cb.fn, uintptr(kind), dataPtr, uintptr(n), cb.ctx)
		}
		return
	}
	if n > MaxOutput {
		n = MaxOutput
	}
	data := unsafe.Slice((*byte)(unsafe.Pointer(dataPtr)), int(n))
	s.out.Add(kind, data)
}

func emitString(kind int32, text string) {
	if text == "" {
		return
	}
	b := []byte(text)
	p, err := allocNative(len(b), pageReadWrite)
	if err != nil {
		return
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(p)), len(b)), b)
	emit(kind, p, int32(len(b)))
	freeNative(p)
}

func safeSyscall(fn uintptr, args ...uintptr) (r uintptr) {
	defer func() {
		if recover() != nil {
			r = 0
		}
	}()
	r, _, _ = syscall.SyscallN(fn, args...)
	return r
}

// cbRegisterCallback returns TRUE when the callback was recorded, FALSE when
// there is no active BOF session (or it already timed out). Cobalt Strike's
// BeaconRegisterCallback returns TRUE as well, so BOFs that check the result
// keep working after a port.
func cbRegisterCallback(a1, a2, a3 uintptr) uintptr {
	if a2 == 0 {
		return 0
	}
	s := getSession()
	if s == nil || !s.addCallback(int32(a1), a2, a3) {
		return 0
	}
	return 1
}

func cbUnregisterCallback(a1, a2, a3 uintptr) uintptr {
	if a2 == 0 {
		return 0
	}
	s := getSession()
	if s == nil || !s.removeCallback(int32(a1), a2, a3) {
		return 0
	}
	return 1
}
