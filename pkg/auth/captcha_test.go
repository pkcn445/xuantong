package auth

import (
	"sync"
	"testing"
	"time"
)

// TestCaptchaGateThreshold 断言连续失败达到阈值后才要求验证码。
func TestCaptchaGateThreshold(t *testing.T) {
	gate := NewCaptchaGate()
	if gate.Required("admin") {
		t.Fatal("未失败时不应要求验证码")
	}
	gate.Fail("admin")
	gate.Fail("admin")
	if gate.Required("admin") {
		t.Fatalf("失败 2 次不应要求验证码（阈值 %d）", CaptchaFailThreshold)
	}
	gate.Fail("admin")
	if !gate.Required("admin") {
		t.Fatalf("失败 %d 次后应要求验证码", CaptchaFailThreshold)
	}
}

// TestCaptchaGateIsolatedByUsername 断言计数按用户名隔离。
func TestCaptchaGateIsolatedByUsername(t *testing.T) {
	gate := NewCaptchaGate()
	for i := 0; i < CaptchaFailThreshold; i++ {
		gate.Fail("admin")
	}
	if gate.Required("operator1") {
		t.Fatal("其他用户名的失败不应影响本用户名")
	}
}

// TestCaptchaGateReset 断言登录成功清零。
func TestCaptchaGateReset(t *testing.T) {
	gate := NewCaptchaGate()
	for i := 0; i < CaptchaFailThreshold; i++ {
		gate.Fail("admin")
	}
	gate.Reset("admin")
	if gate.Required("admin") {
		t.Fatal("清零后不应再要求验证码")
	}
}

// TestCaptchaGateWindow 断言静默期过后计数失效，且之后重新计数。
func TestCaptchaGateWindow(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	gate := NewCaptchaGate()
	gate.now = func() time.Time { return now }
	for i := 0; i < CaptchaFailThreshold; i++ {
		gate.Fail("admin")
	}
	if !gate.Required("admin") {
		t.Fatal("静默期内应保持要求验证码")
	}
	now = now.Add(CaptchaGateWindow + time.Minute)
	if gate.Required("admin") {
		t.Fatal("静默期过后应不再要求验证码")
	}
	// 静默期后的第一次失败属于新的连续失败序列，不应立刻要求验证码。
	gate.Fail("admin")
	if gate.Required("admin") {
		t.Fatal("新序列的第 1 次失败不应要求验证码")
	}
}

// TestCaptchaGateFailAfterSilence 断言跨静默期的失败从 1 重新计数。
func TestCaptchaGateFailAfterSilence(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	gate := NewCaptchaGate()
	gate.now = func() time.Time { return now }
	for i := 0; i < CaptchaFailThreshold-1; i++ {
		gate.Fail("admin")
	}
	now = now.Add(CaptchaGateWindow + time.Minute)
	gate.Fail("admin") // 新序列第 1 次
	gate.Fail("admin") // 新序列第 2 次
	if gate.Required("admin") {
		t.Fatal("跨静默期后应从 1 重新计数，2 次失败不应触发验证码")
	}
	gate.Fail("admin") // 新序列第 3 次
	if !gate.Required("admin") {
		t.Fatal("新序列第 3 次失败应触发验证码")
	}
}

// TestCaptchaGateEmptyUsername 断言空用户名不计数也不要求验证码。
func TestCaptchaGateEmptyUsername(t *testing.T) {
	gate := NewCaptchaGate()
	for i := 0; i < 10; i++ {
		gate.Fail("")
	}
	if gate.Required("") {
		t.Fatal("空用户名不应要求验证码")
	}
	gate.Reset("")
}

// TestCaptchaGateNilIsSafe 断言零值闸门不会 panic。
func TestCaptchaGateNilIsSafe(t *testing.T) {
	var gate *CaptchaGate
	if gate.Required("admin") {
		t.Fatal("nil 闸门不应要求验证码")
	}
	gate.Fail("admin")
	gate.Reset("admin")
}

// TestCaptchaGateConcurrent 断言并发失败计数不丢更新（配合 -race 更有效）。
func TestCaptchaGateConcurrent(t *testing.T) {
	gate := NewCaptchaGate()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gate.Fail("admin")
		}()
	}
	wg.Wait()
	if !gate.Required("admin") {
		t.Fatal("并发失败达到阈值后应要求验证码")
	}
}
