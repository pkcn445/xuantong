package auth

import (
	"sync"
	"time"
)

// 登录图片验证码的失败计数参数。
const (
	// CaptchaFailThreshold 是触发图片验证码的连续口令失败次数。
	//
	// 取 3 而不是沿用失败限流的 5：第 4 次尝试就开始要验证码，而冷却仍然
	// 留到 5 次——验证码管单位成本，冷却管时间成本，两者互补。
	CaptchaFailThreshold = 3

	// CaptchaGateWindow 是连续失败计数的静默有效期：超过该时长没有新的失败，
	// 计数视为失效（「连续失败」不会跨天累计）。
	CaptchaGateWindow = 30 * time.Minute

	// captchaGateMaxEntries 是计数表的硬上限，防止用随机用户名把内存打满。
	captchaGateMaxEntries = 8192

	// captchaGateSweepInterval 是过期条目回收周期（按写入触发，不启后台协程）。
	captchaGateSweepInterval = 10 * time.Minute
)

// captchaGateEntry 是一个用户名的连续失败计数。
type captchaGateEntry struct {
	fails    int
	lastFail time.Time
}

// CaptchaGate 记录登录口令的连续失败次数，并在达到阈值后要求图片验证码。
//
// 计数键只用用户名，不掺来源地址：登录请求体里的 ip 是调用方自报字段，
// 按它分桶等于让攻击者换字段就重置计数；来源地址派生自 TCP 连接，
// 但分布式试错仍能绕开。按用户名聚合后，攻击者无法靠换 IP 重置闸门。
//
// 状态只在进程内存：master 重启即清空，与既有登录限流同一取舍。
type CaptchaGate struct {
	mu        sync.Mutex
	entries   map[string]*captchaGateEntry
	now       func() time.Time
	lastSweep time.Time
}

// NewCaptchaGate 构造失败计数闸门。
func NewCaptchaGate() *CaptchaGate {
	return &CaptchaGate{entries: make(map[string]*captchaGateEntry), now: time.Now}
}

// Required 判断某用户名此刻的登录是否必须先通过图片验证码。
func (g *CaptchaGate) Required(username string) bool {
	if g == nil || username == "" {
		return false
	}
	now := g.currentTime()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sweepLocked(now)
	entry, ok := g.entries[username]
	if !ok {
		return false
	}
	if now.Sub(entry.lastFail) > CaptchaGateWindow {
		delete(g.entries, username)
		return false
	}
	return entry.fails >= CaptchaFailThreshold
}

// Fail 记录一次口令失败；达到阈值后该用户名进入验证码态。
func (g *CaptchaGate) Fail(username string) {
	if g == nil || username == "" {
		return
	}
	now := g.currentTime()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sweepLocked(now)
	entry, ok := g.entries[username]
	if !ok {
		if len(g.entries) >= captchaGateMaxEntries {
			g.evictOldestLocked()
		}
		entry = &captchaGateEntry{}
		g.entries[username] = entry
	} else if now.Sub(entry.lastFail) > CaptchaGateWindow {
		// 距上次失败已超过静默期：这是一段新的连续失败序列。
		entry.fails = 0
	}
	entry.fails++
	entry.lastFail = now
}

// Reset 清零某用户名的连续失败计数（登录成功时调用）。
func (g *CaptchaGate) Reset(username string) {
	if g == nil || username == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.entries, username)
}

// currentTime 取当前时刻（测试可注入固定时钟）。
func (g *CaptchaGate) currentTime() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// sweepLocked 回收静默期已过的条目。
func (g *CaptchaGate) sweepLocked(now time.Time) {
	if now.Sub(g.lastSweep) < captchaGateSweepInterval {
		return
	}
	g.lastSweep = now
	for username, entry := range g.entries {
		if now.Sub(entry.lastFail) > CaptchaGateWindow {
			delete(g.entries, username)
		}
	}
}

// evictOldestLocked 在计数表达到上限时淘汰最久未失败的一条。
//
// 上限只在「大量不同用户名失败」时才会触发；线性扫描在 8192 条量级下
// 可接受，且不需要额外的堆结构与一致性维护。
func (g *CaptchaGate) evictOldestLocked() {
	var oldestKey string
	var oldest time.Time
	first := true
	for username, entry := range g.entries {
		if first || entry.lastFail.Before(oldest) {
			oldestKey, oldest, first = username, entry.lastFail, false
		}
	}
	if oldestKey != "" {
		delete(g.entries, oldestKey)
	}
}
