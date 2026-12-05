package captcha

import (
	crand "crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"xuantong/pkg/httplimit"
)

const (
	// CodeLength 是验证码答案长度。
	CodeLength = 6

	// TTL 是验证码的有效期：超时的挑战不可用，登录方必须重新获取。
	TTL = 3 * time.Minute

	// MaxOutstanding 是全局未消费验证码的数量上限。
	//
	// 签发接口无需鉴权，必须给内存占用一个硬上限：超出后先回收过期挑战，
	// 仍然满则拒绝签发（调用方稍后重试即可）。
	MaxOutstanding = 4096

	// idBytes 是验证码标识的随机字节数（16 字节 -> 32 位十六进制）。
	idBytes = 16

	// 签发限流：每个来源地址突发 6 张、之后每秒补充 1 张。
	issueBurst     = 6
	issuePerSecond = 1.0
	sweepInterval  = time.Minute
)

// codeAlphabet 是答案字符集：数字 2-9 与除 I、O 以外的大写字母。
//
// 排除 0/O、1/I 这类人工容易看错的组合；共 32 个字符，恰好是 256 的约数，
// 用随机字节取模即可无偏映射。答案校验不区分大小写。
const codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// challenge 是一张待校验的验证码；服务端只保存答案与过期时间，不保存图片。
type challenge struct {
	code    string
	expires time.Time
}

// Store 是 master 进程内的验证码存储。
//
// 状态只在进程内存：master 重启后全部失效。这与既有登录限流/会话存储的
// 取舍一致——验证码只用于抬高在线试错成本，不需要跨重启的持久性。
type Store struct {
	mu      sync.Mutex
	items   map[string]challenge
	limiter *httplimit.RateLimiter

	// now / ttl / max 供测试注入；零值时分别回落到 time.Now / TTL / MaxOutstanding。
	now       func() time.Time
	ttl       time.Duration
	max       int
	lastSweep time.Time
}

// NewStore 构造验证码存储。
func NewStore() *Store {
	return &Store{
		items:   make(map[string]challenge),
		limiter: httplimit.NewRateLimiter(issueBurst, issuePerSecond),
		now:     time.Now,
		ttl:     TTL,
		max:     MaxOutstanding,
	}
}

// Issue 签发一张验证码：返回标识、答案与是否成功。
//
// ok=false 表示该来源被限流或全局容量已满，调用方应拒绝本次签发。
// limitKey 通常是来源地址；不参与答案生成，只用于限流分桶。
func (s *Store) Issue(limitKey string) (id, code string, ok bool) {
	if s == nil {
		return "", "", false
	}
	if s.limiter != nil && !s.limiter.Allow(limitKey) {
		return "", "", false
	}
	now := s.currentTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(now)
	if s.maxValue() > 0 && len(s.items) >= s.maxValue() {
		return "", "", false
	}
	code, err := newCode()
	if err != nil {
		return "", "", false
	}
	id, err = newID()
	if err != nil {
		return "", "", false
	}
	s.items[id] = challenge{code: code, expires: now.Add(s.ttlValue())}
	return id, code, true
}

// Verify 校验验证码答案。
//
// 无论答案正确与否，只要标识命中就消费该挑战（一次性语义：答错必须换一张）。
// 答案比对不区分大小写，并使用常量时间比较避免逐字节计时侧信道。
func (s *Store) Verify(id, answer string) bool {
	if s == nil || id == "" {
		return false
	}
	now := s.currentTime()
	s.mu.Lock()
	item, ok := s.items[id]
	delete(s.items, id)
	s.mu.Unlock()
	if !ok || !now.Before(item.expires) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(normalizeAnswer(answer)), []byte(item.code)) == 1
}

// Len 返回当前未消费的验证码数量（测试与诊断用）。
func (s *Store) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// currentTime 取当前时刻（测试可注入固定时钟）。
func (s *Store) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// ttlValue 返回有效期（测试可注入）。
func (s *Store) ttlValue() time.Duration {
	if s.ttl > 0 {
		return s.ttl
	}
	return TTL
}

// maxValue 返回容量上限（测试可注入；<=0 表示不限）。
func (s *Store) maxValue() int {
	if s.max != 0 {
		return s.max
	}
	return MaxOutstanding
}

// sweepLocked 回收过期挑战；只在写入路径上按周期触发，不启后台协程。
func (s *Store) sweepLocked(now time.Time) {
	if now.Sub(s.lastSweep) < sweepInterval {
		return
	}
	s.lastSweep = now
	for id, item := range s.items {
		if !now.Before(item.expires) {
			delete(s.items, id)
		}
	}
}

// normalizeAnswer 归一化调用方提交的答案：去首尾空白、统一大写。
func normalizeAnswer(answer string) string {
	return strings.ToUpper(strings.TrimSpace(answer))
}

// newCode 生成一个强制同时含字母与数字的随机答案。
//
// 所有数字/字母组合的概率并不相同（先均匀取字符、再整组拒绝重来），但对
// 在线猜测防护而言差别可以忽略；换来实现简单、无取模偏差。
func newCode() (string, error) {
	var raw [CodeLength]byte
	for attempt := 0; attempt < 32; attempt++ {
		if _, err := crand.Read(raw[:]); err != nil {
			return "", fmt.Errorf("生成验证码失败：%w", err)
		}
		var b strings.Builder
		b.Grow(CodeLength)
		for _, v := range raw {
			b.WriteByte(codeAlphabet[int(v)%len(codeAlphabet)])
		}
		code := b.String()
		if hasLetter(code) && hasDigit(code) {
			return code, nil
		}
	}
	return "", fmt.Errorf("生成验证码失败：未能得到字母数字混合的组合")
}

// newID 生成密码学随机的验证码标识。
func newID() (string, error) {
	var raw [idBytes]byte
	if _, err := crand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("生成验证码标识失败：%w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// hasLetter 判断字符串是否含至少一个字母。
func hasLetter(s string) bool {
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			return true
		}
	}
	return false
}

// hasDigit 判断字符串是否含至少一个数字。
func hasDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}
