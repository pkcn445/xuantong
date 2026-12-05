package httplimit

import (
	"testing"
	"time"
)

// TestRateLimiterAllowsBurst 断言桶容量内的突发请求全部放行。
//
// 正常后端上线时同一出口 IP 下可能有大量主机同时握手，桶容量必须容得下。
func TestRateLimiterAllowsBurst(t *testing.T) {
	rl := NewRateLimiter(10, 1)
	for i := 0; i < 10; i++ {
		if !rl.Allow("1.2.3.4") {
			t.Fatalf("第 %d 次请求不应被限流", i+1)
		}
	}
}

// TestRateLimiterBlocksAfterBurst 断言超出桶容量的请求被限流。
func TestRateLimiterBlocksAfterBurst(t *testing.T) {
	rl := NewRateLimiter(10, 1)
	for i := 0; i < 10; i++ {
		rl.Allow("1.2.3.4")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("超出桶容量后应被限流")
	}
}

// TestRateLimiterIsolatesSources 断言不同来源各自独立计量。
func TestRateLimiterIsolatesSources(t *testing.T) {
	rl := NewRateLimiter(1, 1)
	if !rl.Allow("1.2.3.4") {
		t.Fatal("首个请求不应被限流")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("同一来源超出容量应被限流")
	}
	// 换来源：不受牵连。
	if !rl.Allow("5.6.7.8") {
		t.Fatal("换来源不应被限流")
	}
}

// TestRateLimiterRefillsOverTime 断言令牌随时间补充。
func TestRateLimiterRefillsOverTime(t *testing.T) {
	rl := NewRateLimiter(2, 10) // 容量 2，每秒补 10 个
	base := time.Now()
	rl.now = func() time.Time { return base }
	rl.Allow("1.2.3.4")
	rl.Allow("1.2.3.4")
	if rl.Allow("1.2.3.4") {
		t.Fatal("桶已空，不应放行")
	}
	// 前进 200 毫秒：按速率应补回 2 个令牌。
	rl.now = func() time.Time { return base.Add(200 * time.Millisecond) }
	if !rl.Allow("1.2.3.4") {
		t.Fatal("令牌补充后应放行")
	}
	if !rl.Allow("1.2.3.4") {
		t.Fatal("令牌补充后应放行")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("补满两个令牌后应再次限流")
	}
}

// TestRateLimiterCapsRefillAtBurst 断言补充的令牌不超过桶容量。
//
// 这是令牌桶的标准语义：桶满时多出来的令牌被丢弃，而不是累积成
// 「未来可以一次放行更多」的信用额度。
func TestRateLimiterCapsRefillAtBurst(t *testing.T) {
	rl := NewRateLimiter(1, 10)
	base := time.Now()
	rl.now = func() time.Time { return base }
	rl.Allow("1.2.3.4")
	// 前进 10 秒：按速率能补 100 个，但桶容量只有 1。
	rl.now = func() time.Time { return base.Add(10 * time.Second) }
	if !rl.Allow("1.2.3.4") {
		t.Fatal("令牌补充后应放行")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("桶容量上限应生效：多余令牌应被丢弃")
	}
}

// TestRateLimiterNilIsPermissive 断言零值限流器不限流。
//
// 零值 Handler 在测试里被直接构造，必须可用。
func TestRateLimiterNilIsPermissive(t *testing.T) {
	var rl *RateLimiter
	if !rl.Allow("1.2.3.4") {
		t.Fatal("零值限流器不应拦截")
	}
}
