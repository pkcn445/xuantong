// Package httplimit 提供请求体体积上限与速率限制中间件。
package httplimit

import (
	"sync"
	"time"
)

// RateLimiter 是按来源键计数的令牌桶限流器。
//
// 用途：给「未认证即可触发的昂贵计算」加一道闸。典型场景是后门控制面的
// RSA 握手——任何能连到监听端口的人都能驱动一次 2048 位私钥运算，
// 单请求约 1–3 毫秒，几十个并发连接就能把节点 CPU 打满。
//
// 状态只在进程内存：限流的目标是抬高攻击成本，不是提供持久访问控制，
// 因此不需要落盘（落盘反而给攻击者一个可篡改的判据）。
type RateLimiter struct {
	mu sync.Mutex

	// buckets 按来源键索引，每个来源一个令牌桶。
	buckets map[string]*rateBucket

	// now 供测试注入的时钟；零值时用 time.Now。
	now func() time.Time

	// lastSweep 是上次回收的时刻，与 buckets 同锁。
	lastSweep time.Time

	// burstCount 是令牌桶容量，perSecond 是每秒补充的令牌数。
	burstCount int
	perSecond  float64
}

// rateBucket 是一个来源的令牌桶。
type rateBucket struct {
	// tokens 是当前可用令牌数。
	tokens float64

	// lastRefill 是上次补充令牌的时刻。
	lastRefill time.Time

	// lastUsed 是最近一次访问的时刻，用于回收长期不用的来源。
	lastUsed time.Time
}

// 令牌桶参数。
const (
	// DefaultRateBurst 是令牌桶容量：短时间内的突发额度。
	//
	// 取值要大到让正常后端上线（同一出口 IP 下可能有成百上千台主机同时
	// 握手）不被误伤，又要小到让攻击者的并发打满变成排队而不是抢占。
	DefaultRateBurst = 200

	// DefaultRatePerSecond 是每秒补充的令牌数。
	//
	// 约等于每秒 200 次握手——正常部署的上线与重连节奏远低于此，
	// 而攻击者想把节点打满需要持续维持远超此值的并发。
	DefaultRatePerSecond = 200

	// rateSweepInterval 是长期不用的来源条目的回收周期。
	rateSweepInterval = 10 * time.Minute
)

// NewRateLimiter 构造限流器。
func NewRateLimiter(burst int, perSecond float64) *RateLimiter {
	if burst <= 0 {
		burst = DefaultRateBurst
	}
	if perSecond <= 0 {
		perSecond = DefaultRatePerSecond
	}
	return &RateLimiter{
		buckets:    make(map[string]*rateBucket),
		now:        time.Now,
		burstCount: burst,
		perSecond:  perSecond,
	}
}

// Allow 判断某来源此刻是否还有令牌可用。
//
// 返回 true 时消耗一个令牌；返回 false 表示该来源已被限流，
// 调用方应立即拒绝请求（不要再做任何昂贵计算）。
//
// 令牌桶按「补充速率」而非「固定窗口」计量：固定窗口在窗口边界上允许
// 2 倍突发，令牌桶不会。
func (r *RateLimiter) Allow(key string) bool {
	if r == nil {
		return true
	}
	now := r.currentTime()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked(now)

	bucket, ok := r.buckets[key]
	if !ok {
		bucket = &rateBucket{tokens: float64(r.burstCount), lastRefill: now}
		r.buckets[key] = bucket
	}
	// 补充令牌：按流逝时间补充，上限为桶容量。
	elapsed := now.Sub(bucket.lastRefill).Seconds()
	if elapsed > 0 {
		bucket.tokens += elapsed * r.perSecond
		if bucket.tokens > float64(r.burstCount) {
			bucket.tokens = float64(r.burstCount)
		}
		bucket.lastRefill = now
	}
	bucket.lastUsed = now
	if bucket.tokens < 1 {
		return false
	}
	bucket.tokens--
	return true
}

// currentTime 取当前时刻（测试可注入固定时钟）。
func (r *RateLimiter) currentTime() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// sweepLocked 回收长期不用的来源条目。
func (r *RateLimiter) sweepLocked(now time.Time) {
	if now.Sub(r.lastSweep) < rateSweepInterval {
		return
	}
	r.lastSweep = now
	for key, bucket := range r.buckets {
		if now.Sub(bucket.lastUsed) > rateSweepInterval {
			delete(r.buckets, key)
		}
	}
}
