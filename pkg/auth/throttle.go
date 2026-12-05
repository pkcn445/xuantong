package auth

import (
	"sync"
	"time"
)

// 登录失败限流参数。
//
// 控制台默认以明文 HTTP 对外提供服务（ssl.enabled 缺省 false），登录接口
// 没有任何共享秘密可挡暴力破解——唯一的判据就是口令本身。口令强度规则
// 只保证「不是公开默认值、长度 ≥ 8」，不保证不可枚举：8 位口令在离线字典
// 与在线试错面前都很脆弱。因此这里给登录失败加一层进程内的失败计数与
// 冷却窗口，让在线爆破的收益被压到不可接受。
const (
	// MaxLoginFails 是同一账号在同一来源上允许的连续失败次数。
	//
	// 超过后进入冷却：锁定期间一律拒绝，即使口令正确。
	MaxLoginFails = 5

	// LoginCooldown 是达到失败上限后的锁定时长。
	//
	// 锁定按「账号 + 来源 IP」双键计数：只按账号锁，一个攻击者就能用任意
	// 来源把某个合法账号永久锁死（拒绝服务）；只按 IP 锁，则分布式慢速
	// 试错不受约束。双键各自计数、任一超限即锁定该组合，攻击者既拿不到
	// 连续试错额度，也无法用单账号把别人锁死。
	LoginCooldown = 15 * time.Minute

	// throttleCleanupInterval 是失败计数的回收周期。
	//
	// 清理按写入触发：条目数只随失败增长，没有失败就没有增长，
	// 因此不需要独立的后台协程与它的启停生命周期。
	throttleCleanupInterval = 10 * time.Minute
)

// throttleEntry 是一条失败计数。
type throttleEntry struct {
	// fails 是当前窗口内的连续失败次数。
	fails int

	// lastFail 是最近一次失败的时间，用于冷却计时与过期回收。
	lastFail time.Time

	// lockedUntil 是锁定截止时间；零值表示未锁定。
	lockedUntil time.Time
}

// LoginThrottle 记录登录失败次数并对暴力试错做冷却。
//
// 状态只在进程内存：master 重启即清空。这是有意的取舍——把失败计数落盘
// 会让「谁能登录」依赖一个可被离线篡改的文件，而登录防护的目标只是抬高
// 在线爆破的成本，不是提供持久的访问控制。
type LoginThrottle struct {
	mu      sync.Mutex
	entries map[string]*throttleEntry

	// lastSweep 是上次回收的时刻，与 entries 同锁。
	lastSweep time.Time
}

// NewLoginThrottle 构造登录失败限流器。
func NewLoginThrottle() *LoginThrottle {
	return &LoginThrottle{entries: make(map[string]*throttleEntry)}
}

// throttleKey 构造计数键。
//
// 账号与来源用 0x00 分隔：账号名不允许含控制字符，来源也不会，
// 因此不会产生歧义键。
func throttleKey(username, ip string) string {
	return username + "\x00" + ip
}

// Allow 判断某账号在某来源上此刻是否允许尝试登录。
//
// 返回 false 表示处于冷却窗口内，调用方应拒绝这次尝试且**不**校验口令——
// 冷却期内即便口令正确也要拒绝，否则冷却就退化成了「延迟提示」。
//
// 零值（t == nil）表示不限流：直接构造 Handler 的测试代码不必关心这件事，
// 但生产装配必须注入限流器。
func (t *LoginThrottle) Allow(username, ip string) bool {
	if t == nil {
		return true
	}
	if username == "" {
		return false
	}
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sweepLocked(now)
	entry, ok := t.entries[throttleKey(username, ip)]
	if !ok {
		return true
	}
	return !now.Before(entry.lockedUntil)
}

// Fail 记录一次登录失败，并在超过上限时进入冷却。
//
// 成功后调用方应调用 Reset 清零——否则一次成功登录不会重置失败计数。
func (t *LoginThrottle) Fail(username, ip string) {
	if t == nil || username == "" {
		return
	}
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sweepLocked(now)
	key := throttleKey(username, ip)
	entry, ok := t.entries[key]
	if !ok {
		entry = &throttleEntry{}
		t.entries[key] = entry
	}
	entry.fails++
	entry.lastFail = now
	if entry.fails >= MaxLoginFails {
		entry.lockedUntil = now.Add(LoginCooldown)
	}
}

// Reset 清零某账号在某来源上的失败计数。
//
// 登录成功时调用：否则「连错 4 次 + 对 1 次」的组合会让累计失败数持续增长。
func (t *LoginThrottle) Reset(username, ip string) {
	if t == nil || username == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, throttleKey(username, ip))
}

// sweepLocked 回收过期的失败计数条目。
//
// 冷却期已过的条目直接删掉：它已经不再阻挡任何请求，保留只会让表无限增长。
func (t *LoginThrottle) sweepLocked(now time.Time) {
	if now.Sub(t.lastSweep) < throttleCleanupInterval {
		return
	}
	t.lastSweep = now
	for key, entry := range t.entries {
		if now.After(entry.lockedUntil) && now.Sub(entry.lastFail) > throttleCleanupInterval {
			delete(t.entries, key)
		}
	}
}
