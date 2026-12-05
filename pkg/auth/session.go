package auth

import (
	"errors"
	"sync"
	"time"
)

// SessionStore 是登录会话的存储抽象。
//
// 语义只覆盖登录链路需要的三个操作，与 Redis 对应命令一致：
//   - Set：写入一条会话，ttl <= 0 表示永不过期；同名键覆盖旧值。
//   - Get：读取一条会话。记录不存在或已过期都表现为「不存在」；返回 err 表示
//     存储自身出错——这与「不存在」是两回事，调用方必须能区分。
//   - Del：删除一条会话。记录不存在不算错误。
type SessionStore interface {
	Set(key, value string, ttl time.Duration) error
	Get(key string) (value string, found bool, err error)
	Del(key string) error
}

// NewSessionStore 创建进程内的内存会话存储。
//
// 存储只存在于 master 进程内存中：不落盘、不监听任何端口、不依赖外部中间件，
// 随 master 进程启停。
func NewSessionStore() SessionStore {
	return &memSessionStore{data: make(map[string]sessionEntry)}
}

// sessionSweepInterval 是过期条目的回收间隔。
//
// 回收由写入触发（见 memSessionStore.Set）：条目数只随写入增长，没有写入就没有
// 增长，因此不需要独立的清理协程与它的启停生命周期。
const sessionSweepInterval = time.Minute

// memSessionStore 是带过期时间的内存键值表，并发安全。
type memSessionStore struct {
	mu   sync.Mutex
	data map[string]sessionEntry

	// lastSweep 是上次回收的时刻，与 data 同锁。
	lastSweep time.Time
}

// sessionEntry 是一条会话记录。expiresAt 为零值表示永不过期。
type sessionEntry struct {
	value     string
	expiresAt time.Time
}

// Set 写入一条会话记录；ttl <= 0 表示永不过期，同名键覆盖旧值。
func (s *memSessionStore) Set(key, value string, ttl time.Duration) error {
	if s == nil {
		return errors.New("会话存储不可用")
	}
	if key == "" {
		return errors.New("会话键不能为空")
	}
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	entry := sessionEntry{value: value}
	if ttl > 0 {
		entry.expiresAt = now.Add(ttl)
	}
	s.data[key] = entry

	// 回收只在写入时触发——条目数只随写入增长。
	if now.Sub(s.lastSweep) >= sessionSweepInterval {
		s.sweepLocked(now)
	}
	return nil
}

// Get 读取一条会话记录。记录不存在或已过期都返回 found=false。
//
// 读取不延长有效期：会话的截止时刻是签发时刻起算的固定时长，不因后续请求而顺延。
func (s *memSessionStore) Get(key string) (string, bool, error) {
	if s == nil {
		return "", false, errors.New("会话存储不可用")
	}
	if key == "" {
		return "", false, errors.New("会话键不能为空")
	}
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.data[key]
	if !ok {
		return "", false, nil
	}
	if entry.expired(now) {
		delete(s.data, key)
		return "", false, nil
	}
	return entry.value, true, nil
}

// Del 删除一条会话记录；记录不存在不算错误。
func (s *memSessionStore) Del(key string) error {
	if s == nil {
		return errors.New("会话存储不可用")
	}
	if key == "" {
		return errors.New("会话键不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

// sweepLocked 回收已过期的条目，调用方必须持有锁。
func (s *memSessionStore) sweepLocked(now time.Time) {
	for key, entry := range s.data {
		if entry.expired(now) {
			delete(s.data, key)
		}
	}
	s.lastSweep = now
}

// expired 判断条目是否已过期。
func (e sessionEntry) expired(now time.Time) bool {
	return !e.expiresAt.IsZero() && !now.Before(e.expiresAt)
}
