package auth

import (
	"testing"
	"time"
)

// TestLoginThrottleLocksAfterMaxFails 断言连续失败达上限后进入冷却。
func TestLoginThrottleLocksAfterMaxFails(t *testing.T) {
	th := NewLoginThrottle()
	for i := 0; i < MaxLoginFails-1; i++ {
		if !th.Allow("admin", "1.2.3.4") {
			t.Fatalf("第 %d 次失败前不应被锁定", i+1)
		}
		th.Fail("admin", "1.2.3.4")
	}
	// 最后一次失败触发锁定。
	if !th.Allow("admin", "1.2.3.4") {
		t.Fatal("达到上限的那次失败前不应被锁定")
	}
	th.Fail("admin", "1.2.3.4")
	if th.Allow("admin", "1.2.3.4") {
		t.Fatal("达到失败上限后应进入冷却")
	}
}

// TestLoginThrottleLocksEvenWithCorrectPassword 断言冷却期内不放行。
//
// 冷却的意义在于压低试错速率：若冷却期内正确口令仍能通过，攻击者就能
// 靠「错一次对一次」持续试错，冷却就退化成了单纯的延迟提示。
func TestLoginThrottleLocksEvenWithCorrectPassword(t *testing.T) {
	th := NewLoginThrottle()
	for i := 0; i < MaxLoginFails; i++ {
		th.Fail("admin", "1.2.3.4")
	}
	if th.Allow("admin", "1.2.3.4") {
		t.Fatal("冷却期内不应放行")
	}
}

// TestLoginThrottleIsolatesUsernameAndSource 断言计数按「账号 + 来源」隔离。
func TestLoginThrottleIsolatesUsernameAndSource(t *testing.T) {
	th := NewLoginThrottle()
	for i := 0; i < MaxLoginFails; i++ {
		th.Fail("admin", "1.2.3.4")
	}
	if th.Allow("admin", "1.2.3.4") {
		t.Fatal("同一账号同一来源应被锁定")
	}
	// 换来源：不受牵连。
	if !th.Allow("admin", "5.6.7.8") {
		t.Fatal("换来源不应被锁定")
	}
	// 换账号：不受牵连。
	if !th.Allow("operator", "1.2.3.4") {
		t.Fatal("换账号不应被锁定")
	}
}

// TestLoginThrottleResetClearsFailures 断言登录成功后失败计数清零。
//
// 不清零的话「连错 4 次 + 对 1 次」的组合会让累计失败数持续增长，
// 正常使用的账号迟早被自己的误操作锁住。
func TestLoginThrottleResetClearsFailures(t *testing.T) {
	th := NewLoginThrottle()
	for i := 0; i < MaxLoginFails-1; i++ {
		th.Fail("admin", "1.2.3.4")
	}
	th.Reset("admin", "1.2.3.4")
	// 计数已清零：再失败一次不该触发锁定（不重置的话这次就是第 5 次）。
	th.Fail("admin", "1.2.3.4")
	if !th.Allow("admin", "1.2.3.4") {
		t.Fatal("重置后不应触发锁定")
	}
}

// TestLoginThrottleNilIsPermissive 断言零值限流器不限流。
//
// 测试代码直接构造 Handler 时不会注入限流器，零值必须可用。
func TestLoginThrottleNilIsPermissive(t *testing.T) {
	var th *LoginThrottle
	if !th.Allow("admin", "1.2.3.4") {
		t.Fatal("零值限流器不应拦截")
	}
	th.Fail("admin", "1.2.3.4")
	th.Reset("admin", "1.2.3.4")
}

// TestLoginThrottleCooldownExpires 断言冷却期过后重新放行。
func TestLoginThrottleCooldownExpires(t *testing.T) {
	th := NewLoginThrottle()
	for i := 0; i < MaxLoginFails; i++ {
		th.Fail("admin", "1.2.3.4")
	}
	if th.Allow("admin", "1.2.3.4") {
		t.Fatal("应处于冷却中")
	}
	// 把冷却截止时间往回拨，模拟冷却期自然流逝。
	th.mu.Lock()
	th.entries[throttleKey("admin", "1.2.3.4")].lockedUntil = time.Now().Add(-time.Second)
	th.mu.Unlock()
	if !th.Allow("admin", "1.2.3.4") {
		t.Fatal("冷却期过后应重新放行")
	}
}
