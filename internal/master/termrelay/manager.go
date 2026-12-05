package termrelay

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// 中转会话的规模上限与空闲时限。
const (
	// defaultPerKeyLimit 是单把 MCP key 可同时持有的中转条数。
	defaultPerKeyLimit = 4
	// defaultGlobalLimit 是 master 进程内中转的总条数。
	defaultGlobalLimit = 32
	// defaultIdleTTL 是空闲回收时限：超过该时间没有读写的中转被关闭。
	defaultIdleTTL = 20 * time.Minute
)

// Manager 管理全部中转会话：归属校验、并发上限与空闲回收。
//
// 中转只存在内存里：master 重启后全部 relay_id 失效（AI 需重新 open）。
type Manager struct {
	mu     sync.Mutex
	relays map[string]*Relay

	// seq 是登记序号：按登记顺序发号，列表按它排序。不能用创建时间排——
	// 秒级时间戳分辨不出同一秒内开出的多条中转，排序会随 map 遍历顺序抖动。
	seq int64

	perKeyLimit int
	globalLimit int
	idleTTL     time.Duration
	now         func() time.Time
}

// NewManager 构造中转管理器（缺省上限与空闲时限）。
func NewManager() *Manager {
	return &Manager{
		relays:      map[string]*Relay{},
		perKeyLimit: defaultPerKeyLimit,
		globalLimit: defaultGlobalLimit,
		idleTTL:     defaultIdleTTL,
		now:         time.Now,
	}
}

// Limits 调整规模上限与空闲时限（测试与运维调参用）。
func (m *Manager) Limits(perKey, global int, idleTTL time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if perKey > 0 {
		m.perKeyLimit = perKey
	}
	if global > 0 {
		m.globalLimit = global
	}
	if idleTTL > 0 {
		m.idleTTL = idleTTL
	}
}

// Open 拨号建立一条中转并登记。
func (m *Manager) Open(meta Meta, wsAddr, token string) (*Relay, error) {
	m.mu.Lock()
	if len(m.relays) >= m.globalLimit {
		m.mu.Unlock()
		return nil, fmt.Errorf("中转会话已达全局上限（%d 条），请先关闭闲置会话", m.globalLimit)
	}
	perKey := 0
	for _, r := range m.relays {
		if r.Meta.KeyID == meta.KeyID {
			perKey++
		}
	}
	if perKey >= m.perKeyLimit {
		m.mu.Unlock()
		return nil, fmt.Errorf("本 key 的中转会话已达上限（%d 条），请先关闭闲置会话", m.perKeyLimit)
	}
	m.mu.Unlock()

	relay, err := Dial(meta, wsAddr, token)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	// 拨号期间可能又开出了会话，再核一次上限（单 key 与全局都核）。
	if len(m.relays) >= m.globalLimit {
		m.mu.Unlock()
		_ = relay.Close()
		return nil, fmt.Errorf("中转会话已达全局上限（%d 条），请先关闭闲置会话", m.globalLimit)
	}
	perKey = 0
	for _, r := range m.relays {
		if r.Meta.KeyID == meta.KeyID {
			perKey++
		}
	}
	if perKey >= m.perKeyLimit {
		m.mu.Unlock()
		_ = relay.Close()
		return nil, fmt.Errorf("本 key 的中转会话已达上限（%d 条），请先关闭闲置会话", m.perKeyLimit)
	}
	m.seq++
	relay.seq = m.seq
	m.relays[relay.ID] = relay
	m.mu.Unlock()
	return relay, nil
}

// Get 取本 key 名下的中转（归属不符按「不存在」处理）。
func (m *Manager) Get(keyID, relayID string) (*Relay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.relays[relayID]
	if !ok || r.Meta.KeyID != keyID {
		return nil, fmt.Errorf("中转不存在或已回收")
	}
	if r.Closed() {
		return nil, fmt.Errorf("中转已关闭")
	}
	return r, nil
}

// List 列出本 key 名下的中转（新的在前）。
func (m *Manager) List(keyID string) []Info {
	return m.list(keyID, "")
}

// ListKind 列出本 key 名下指定类型的中转（新的在前）。
//
// 超级终端与 NC 反弹终端分属两族工具，各自的 list 只回自己那一族。
func (m *Manager) ListKind(keyID string, kind Kind) []Info {
	return m.list(keyID, kind)
}

// list 收集本 key 名下（kind 非空时限定类型）的中转，按登记序号倒序输出。
func (m *Manager) list(keyID string, kind Kind) []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	picked := make([]*Relay, 0, len(m.relays))
	for _, r := range m.relays {
		if r.Meta.KeyID != keyID {
			continue
		}
		if kind != "" && r.Kind != kind {
			continue
		}
		picked = append(picked, r)
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].seq > picked[j].seq })
	out := make([]Info, 0, len(picked))
	for _, r := range picked {
		out = append(out, r.Info())
	}
	return out
}

// Close 关闭并移除本 key 名下的一条中转。
func (m *Manager) Close(keyID, relayID string) error {
	m.mu.Lock()
	r, ok := m.relays[relayID]
	if ok && r.Meta.KeyID == keyID {
		delete(m.relays, relayID)
	}
	m.mu.Unlock()
	if !ok || r.Meta.KeyID != keyID {
		return fmt.Errorf("中转不存在或已回收")
	}
	return r.Close()
}

// Count 返回当前中转条数。
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.relays)
}

// StartJanitor 启动空闲回收协程，直到 stop 关闭。
//
// 回收走与 Close 相同的语义：pty 侧通知节点释放会话，nc 侧断开连接释放占用。
func (m *Manager) StartJanitor(stop <-chan struct{}) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				m.Sweep()
			}
		}
	}()
}

// Sweep 立即执行一次空闲回收（测试与运维手动触发用）。
func (m *Manager) Sweep() {
	now := m.now()
	m.mu.Lock()
	var expired []*Relay
	for id, r := range m.relays {
		if r.Closed() || now.Sub(r.LastUsed()) > m.idleTTL {
			expired = append(expired, r)
			delete(m.relays, id)
		}
	}
	m.mu.Unlock()
	for _, r := range expired {
		_ = r.Close()
	}
}
