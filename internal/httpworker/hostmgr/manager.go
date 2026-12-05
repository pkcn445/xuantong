// Package hostmgr 维护端点侧的主机注册表、v2 会话与任务队列。
//
// 控制面 v2 的会话密钥由 Beacon 生成并通过 RSA-OAEP 交给监听器；
// 本包只保存 pending/active 会话、nonce 重放缓存与按主机维度的任务队列。
// 主机 ID 是稳定的 beacon_id，不再等于会话密钥。
//
// 会话的权威关系：pending（握手登记、尚未经载荷校验）与 active（已通过上线
// 载荷校验）之间，active 是权威的——pending 永远不顶替 active。提升只发生在
// 上线载荷通过 GCM 解封与防重放校验之后。
package hostmgr

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"xuantong/pkg/model"
)

const (
	// pendingLimit 是待确认握手的上限，超过则清理最早过期的记录。
	pendingLimit = 256
	// pendingTTL 是 RSA 握手到 Alive 之间的最长等待时间。
	pendingTTL = 120 * time.Second
	// nonceLimit 是单个主机标识的 nonce 缓存容量上限。
	nonceLimit = 4096
	// nonceSpaceLimit 是 nonce 缓存里主机标识空间的总数上限。
	// 没有会话密钥的一方过不了 GCM 校验，造不出有效条目；这里再兜一层上限，
	// 防止反复握手把标识空间撑大。
	nonceSpaceLimit = 8192
	// sessionTTLMin / sessionTTLMax 是会话存活期（秒）的下限与上限。
	sessionTTLMin = 120
	sessionTTLMax = 1800
)

// Task 是一个排队等待后门取走的任务。
type Task struct {
	ID       string
	Type     string
	Content  string
	Operator string
	Time     int64 // 下发时间（秒），展示用
	Token    int64 // 结果匹配令牌：后门原样回带

	// Seq 是入队序号（节点内部使用）：跨主机的稳定展示顺序，
	// 也是控制台 queue 命令的排序依据；不随任务下发给后门。
	Seq int64
}

// PendingTask 是队列快照中的一条任务，附带归属主机。
type PendingTask struct {
	HostID string
	Task   Task
}

// Payload 转换成后门可解出的任务结构。
func (t Task) Payload() model.HostTask {
	return model.HostTask{Id: t.ID, Type: t.Type, Time: t.Token, TaskContent: t.Content}
}

// NewToken 生成一个结果匹配令牌：纳秒时间戳，天然唯一。
func NewToken() int64 { return time.Now().UnixNano() }

type pendingSession struct {
	key     []byte
	expires time.Time
}

// Session 是一个已激活的后门会话。
type Session struct {
	Key      []byte
	BeaconID string
	LastSeen int64
	// Expires 是会话存活期截止的 Unix 秒。0 表示不按存活期淘汰。
	Expires int64
	// SleepSeconds / JitterPercent 是后端上报的心跳间隔与抖动，
	// 会话存活期由它们推导（见 SessionTTL）。
	SleepSeconds  int
	JitterPercent int
}

// nonceBucket 是单个主机标识的 nonce 重放缓存。
type nonceBucket struct {
	entries  map[string]time.Time
	lastUsed time.Time
}

// Manager 是并发安全的主机会话与任务管理器。
type Manager struct {
	// RecoverSessionFn 在内存会话未命中时回查持久化主机表，返回会话密钥
	// 与后端上报的心跳参数（用于按同一口径推导恢复后的会话存活期）。
	// 须在开始服务前设置；为 nil 时不做恢复。
	RecoverSessionFn func(beaconID string) (key []byte, sleepSeconds, jitterPercent int, found bool)

	// Logf 记录会话生命周期异常事件（诊断用）；可为 nil。
	Logf func(path, msg string)

	mu          sync.Mutex
	pending     map[string]pendingSession
	sessions    map[string]*Session
	tasks       map[string][]Task
	nonces      map[string]*nonceBucket
	proofHosts  map[string]bool
	maxSessions int

	// pendingTotal 是节点上全部待执行任务的总数（与主机数无关），
	// enqueueSeq 是跨主机递增的入队序号。
	pendingTotal int
	enqueueSeq   int64
}

// New 创建管理器。
func New() *Manager {
	return &Manager{
		pending:    make(map[string]pendingSession),
		sessions:   make(map[string]*Session),
		tasks:      make(map[string][]Task),
		nonces:     make(map[string]*nonceBucket),
		proofHosts: make(map[string]bool),
	}
}

// MarkProofVerified 标记该主机标识已通过载荷证明校验。
//
// 只有握手携带并通过了载荷证明的主机标识才会被标记；过渡模式下
// 未携带证明的存量载荷**不会**被标记——它们能上线，但不能被当作
// "这份客户端是我发出去的那份载荷"。
func (m *Manager) MarkProofVerified(beaconID string) {
	if beaconID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proofHosts == nil {
		m.proofHosts = make(map[string]bool)
	}
	m.proofHosts[beaconID] = true
}

// ProofVerified 返回该主机标识是否通过过载荷证明校验。
// 未通过过（例如过渡模式下未携带证明的存量载荷）返回 false。
func (m *Manager) ProofVerified(beaconID string) bool {
	if beaconID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proofHosts[beaconID]
}

// SetMaxSessions 设置内存会话数上限；n<=0 表示不限制。
func (m *Manager) SetMaxSessions(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.maxSessions = n
}

// MaxSessions 返回当前会话数上限。
func (m *Manager) MaxSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.maxSessions
}

// SessionTTL 由后端上报的心跳间隔与抖动推导会话存活期：
// clamp(sleep + sleep×jitter/100 + 60, 120s, 1800s)。
//
// 下限 120 秒给心跳很密的后端留出重试余量；上限 1800 秒让心跳很稀的后端
// 不会因为一次长时间静默就被判定掉线。
func SessionTTL(sleepSeconds, jitterPercent int) time.Duration {
	if sleepSeconds < 0 {
		sleepSeconds = 0
	}
	if jitterPercent < 0 {
		jitterPercent = 0
	}
	secs := sleepSeconds + sleepSeconds*jitterPercent/100 + 60
	if secs < sessionTTLMin {
		secs = sessionTTLMin
	}
	if secs > sessionTTLMax {
		secs = sessionTTLMax
	}
	return time.Duration(secs) * time.Second
}

// PutPending 登记一次 RSA 握手；同一 beacon_id 重试会覆盖旧 pending。
func (m *Manager) PutPending(beaconID string, key []byte) {
	if beaconID == "" || len(key) == 0 {
		return
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prunePendingLocked(now)
	if _, ok := m.pending[beaconID]; !ok && len(m.pending) >= pendingLimit {
		var oldestID string
		var oldest time.Time
		for id, p := range m.pending {
			if oldestID == "" || p.expires.Before(oldest) {
				oldestID, oldest = id, p.expires
			}
		}
		delete(m.pending, oldestID)
	}
	copied := append([]byte(nil), key...)
	m.pending[beaconID] = pendingSession{key: copied, expires: now.Add(pendingTTL)}
}

// PendingKey 返回待确认握手的会话密钥。
func (m *Manager) PendingKey(beaconID string) ([]byte, bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prunePendingLocked(now)
	p, ok := m.pending[beaconID]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), p.key...), true
}

// ActiveKey 返回已激活会话的密钥。已过存活期的会话会被顺手淘汰。
func (m *Manager) ActiveKey(beaconID string) ([]byte, bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneSessionsLocked(now)
	s, ok := m.sessions[beaconID]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), s.Key...), true
}

// HasActive 判断该标识是否已有活跃会话。
func (m *Manager) HasActive(beaconID string) bool {
	_, ok := m.ActiveKey(beaconID)
	return ok
}

// ActivateSession 把 pending 提升为 active。
//
// 只有该标识当前**没有**活跃会话时才会提升；已有活跃会话时保持原会话不动，
// 返回 false。key 是刚刚通过上线载荷校验的那把密钥。
//
// 返回 true 表示本次确实完成了提升。存活期按缺省心跳参数推导；
// 需要按后端上报值固定存活期时用 PromoteSession。
func (m *Manager) ActivateSession(beaconID string, key []byte) bool {
	return m.PromoteSession(beaconID, key, 0, 0)
}

// PromoteSession 按后端上报的心跳参数完成会话提升：
// 该标识当前没有活跃会话时，把 key 登记为活跃会话，并按上报值固定存活期。
// 返回 true 表示本次确实完成了提升。
//
// 调用方必须已经用 key 成功解封过上线载荷——这里不再校验 key 与 pending
// 是否一致：解封本身就是"持有这把密钥"的证明。
func (m *Manager) PromoteSession(beaconID string, key []byte, sleepSeconds, jitterPercent int) bool {
	if beaconID == "" || len(key) == 0 {
		return false
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[beaconID]; exists {
		// 已有活跃会话：不被顶替。待确认会话继续登记，直到 pendingTTL 到期。
		return false
	}
	delete(m.pending, beaconID)
	m.pruneSessionsLocked(now)
	m.reserveSessionSlotLocked()
	s := &Session{
		Key:           append([]byte(nil), key...),
		BeaconID:      beaconID,
		LastSeen:      now.Unix(),
		SleepSeconds:  sleepSeconds,
		JitterPercent: jitterPercent,
	}
	s.Expires = now.Add(SessionTTL(sleepSeconds, jitterPercent)).Unix()
	m.sessions[beaconID] = s
	return true
}

// RestoreSession 用持久化密钥恢复会话（worker 重启后惰性调用）。
//
// 恢复出来的会话同样受存活期约束：按后端上报的心跳参数推导，
// 到期后按存活期淘汰，后端重新握手时得以恢复为活跃会话。
// 早先的实现给恢复会话设了永不过期（Expires=0），结果是后端一重启、
// 再重新编译重投载荷，新后门永远顶不掉那条陈旧会话——握手被反复拒绝，
// 主机永久离线且没有任何恢复手段。
func (m *Manager) RestoreSession(beaconID string, key []byte, sleepSeconds, jitterPercent int) {
	if beaconID == "" || len(key) == 0 {
		return
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[beaconID]; ok {
		return
	}
	m.pruneSessionsLocked(now)
	m.reserveSessionSlotLocked()
	// LastSeen=0：恢复的会话只有在一次成功解密并 Touch 后才算在线，
	// 避免仅凭一个 ID 头就把主机刷成在线。
	m.sessions[beaconID] = &Session{
		Key:           append([]byte(nil), key...),
		BeaconID:      beaconID,
		LastSeen:      0,
		Expires:       now.Add(SessionTTL(sleepSeconds, jitterPercent)).Unix(),
		SleepSeconds:  sleepSeconds,
		JitterPercent: jitterPercent,
	}
}

// SessionKey 返回已激活会话密钥；未命中时尝试从持久化表恢复。
func (m *Manager) SessionKey(beaconID string) ([]byte, bool) {
	m.mu.Lock()
	m.pruneSessionsLocked(time.Now())
	s, ok := m.sessions[beaconID]
	if ok {
		m.mu.Unlock()
		return append([]byte(nil), s.Key...), true
	}
	m.mu.Unlock()
	fn := m.RecoverSessionFn
	if fn == nil {
		return nil, false
	}
	key, sleepSeconds, jitterPercent, found := fn(beaconID)
	if !found {
		return nil, false
	}
	m.RestoreSession(beaconID, key, sleepSeconds, jitterPercent)
	// 恢复可能因「该标识已有活跃会话」而空操作——并发路径（后端紧接着发起的
	// alive 请求经 PromoteSession 建会话）可能已经先建好一把**不同**的密钥。
	// 此时 DB 里的旧密钥并不是生效的那把：拿它解封心跳/结果会 GCM 校验失败，
	// 那一次心跳或结果回报就被丢弃了（结果不重传）。因此以内存会话为准。
	m.mu.Lock()
	s, ok = m.sessions[beaconID]
	m.mu.Unlock()
	if !ok {
		return nil, false
	}
	return append([]byte(nil), s.Key...), true
}

// Touch 刷新会话活跃时间与存活期；返回会话是否存在。
func (m *Manager) Touch(beaconID string) bool {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[beaconID]
	if !ok {
		return false
	}
	s.LastSeen = now.Unix()
	if s.Expires > 0 {
		s.Expires = now.Add(SessionTTL(s.SleepSeconds, s.JitterPercent)).Unix()
	}
	return true
}

// SetSessionSleep 更新活跃会话的基础 sleep，并按新间隔重算存活期。
//
// 后门回报新的基础 sleep（0x002 调大/调小）时调用。会话存活期必须立刻跟上
// 新心跳间隔：否则把 sleep 调到 10 分钟后，会话仍按旧 sleep（例如 10 秒）
// 推导出的存活期在两次心跳之间到期，主机被判离线，操作员再也下发不了任务。
// 返回 false 表示会话不存在（例如已到期淘汰）。
func (m *Manager) SetSessionSleep(beaconID string, sleepSeconds int) bool {
	if beaconID == "" || sleepSeconds < 1 {
		return false
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[beaconID]
	if !ok {
		return false
	}
	s.SleepSeconds = sleepSeconds
	s.Expires = now.Add(SessionTTL(sleepSeconds, s.JitterPercent)).Unix()
	return true
}

// ExpireSession 立即让该标识的活跃会话到期：把存活期截止时间提前到当下，
// 下一次会话访问会把它淘汰掉（主机随之显示为离线）。
//
// 用于诊断与"强制下线"这类运维动作；正常淘汰由存活期自动完成。
func (m *Manager) ExpireSession(beaconID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[beaconID]
	if !ok {
		return false
	}
	s.Expires = time.Now().Add(-time.Second).Unix()
	return true
}

// CheckNonce 检查并登记 nonce；已存在（重放）时返回 false。
//
// 防重放缓存按主机标识索引，不挂在会话对象上：待确认与活跃会话共用同一块空间，
// 这样"先校验载荷、后提升会话"的顺序不会与防重放互相阻塞，
// 同一标识在两次握手之间的 nonce 也保持连续。
func (m *Manager) CheckNonce(beaconID, nonce string, ttl time.Duration) bool {
	if beaconID == "" || nonce == "" {
		return false
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneNoncesLocked(now)
	bucket, ok := m.nonces[beaconID]
	if !ok {
		bucket = &nonceBucket{entries: make(map[string]time.Time)}
		m.nonces[beaconID] = bucket
		m.evictNonceSpaceLocked(now)
	}
	bucket.lastUsed = now
	for k, exp := range bucket.entries {
		if now.After(exp) {
			delete(bucket.entries, k)
		}
	}
	if _, exists := bucket.entries[nonce]; exists {
		return false
	}
	if len(bucket.entries) >= nonceLimit {
		// 丢掉最早过期的一条，避免缓存无限增长。
		var oldestKey string
		var oldestExp time.Time
		for k, exp := range bucket.entries {
			if oldestKey == "" || exp.Before(oldestExp) {
				oldestKey, oldestExp = k, exp
			}
		}
		delete(bucket.entries, oldestKey)
	}
	bucket.entries[nonce] = now.Add(ttl)
	return true
}

// AliveTime 返回最近心跳时间。
// 超过存活期的会话在这里被顺手淘汰，因此取不到即表示该主机已经离线。
func (m *Manager) AliveTime(beaconID string) (int64, bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneSessionsLocked(now)
	s, ok := m.sessions[beaconID]
	if !ok {
		return 0, false
	}
	return s.LastSeen, true
}

// OnlineWithin 判断会话在 grace 秒内是否活跃。
func (m *Manager) OnlineWithin(beaconID string, now, grace int64) bool {
	last, ok := m.AliveTime(beaconID)
	return ok && now-last <= grace
}

// OnlineCount 统计 grace 秒内有心跳的会话数。
func (m *Manager) OnlineCount(now, grace int64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.sessions {
		if now-s.LastSeen <= grace {
			n++
		}
	}
	return n
}

// 任务队列的容量上限（内置常量，不进配置）。
//
// 节点的任务队列此前只有「每主机 512 条」与「每主机 16 MiB」两个上限：
// 没有节点级总量上限时，队列总容量随主机数线性放大（512 × N 条、N × 16 MiB），
// 连续下发即可让监听器节点内存无界增长直至 OOM——而这条路径只需要 host:op 权限。
// 现在待执行任务总数固定在节点级上限内，与主机数量无关；每主机仍保留内容体积
// 上限（50 条 × 数十 MB 的插件参数仍可能压垮节点内存）。
const (
	// MaxPendingTasks 是节点待执行任务总数的上限（跨全部主机）。
	MaxPendingTasks = 50
	// MaxHostQueueBytes 是单主机待下发任务内容的总字节上限。
	MaxHostQueueBytes = 16 << 20
)

// ErrQueueFull 表示节点待执行任务已达上限。
//
// 调用方（SendCommand）据此给出可读的失败原因并把原因写进任务日志行，
// 让操作员在主机执行日志窗口看到「任务队列已满」，而不是只有一次瞬时提示。
var ErrQueueFull = errors.New("任务队列已满")

// Queue 把一个任务排入该主机的待下发队列。
//
// 节点待执行任务总数超出上限时返回 ErrQueueFull 包装的错误且不入队；
// 单主机内容体积超限时返回可读错误。两种失败都不改变既有队列。
func (m *Manager) Queue(hostID string, t Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pendingTotal >= MaxPendingTasks {
		return fmt.Errorf("%w（节点待执行任务已达上限 %d 条），本次任务未入队", ErrQueueFull, MaxPendingTasks)
	}
	q := m.tasks[hostID]
	size := 0
	for _, item := range q {
		size += len(item.Content)
	}
	if size+len(t.Content) > MaxHostQueueBytes {
		return fmt.Errorf("主机 %s 的待下发任务体积已达上限（%d 字节）", hostID, MaxHostQueueBytes)
	}
	m.enqueueSeq++
	t.Seq = m.enqueueSeq
	m.tasks[hostID] = append(q, t)
	m.pendingTotal++
	return nil
}

// QueueLen 返回该主机待下发任务数。
func (m *Manager) QueueLen(hostID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tasks[hostID])
}

// Take 取出该主机的下一个任务（FIFO）。
func (m *Manager) Take(hostID string) (Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.tasks[hostID]
	if len(q) == 0 {
		return Task{}, false
	}
	t := q[0]
	if len(q) == 1 {
		delete(m.tasks, hostID)
	} else {
		m.tasks[hostID] = q[1:]
	}
	m.pendingTotal--
	return t, true
}

// Pending 返回节点上全部待执行任务的快照，按入队顺序（先入在前）排列。
//
// 快照用于控制台 queue 命令：它只读取、不改队列；返回的是任务副本，
// 调用方后续的取消必须走 Cancel（按任务 ID 重新定位）。
func (m *Manager) Pending() []PendingTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PendingTask, 0, m.pendingTotal)
	for hostID, q := range m.tasks {
		for _, t := range q {
			out = append(out, PendingTask{HostID: hostID, Task: t})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Task.Seq < out[j].Task.Seq })
	return out
}

// Cancel 从待执行队列中移除指定任务（任务 ID 精确匹配），返回被取消的任务。
//
// 与 Take 共用同一把锁：任务要么还在队列里被取消，要么已被心跳取走，
// 不存在「取走后又撤回」的窗口。未命中（不存在、已被取走、已被取消）返回 false。
func (m *Manager) Cancel(taskID string) (Task, bool) {
	if taskID == "" {
		return Task{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for hostID, q := range m.tasks {
		for i := range q {
			if q[i].ID != taskID {
				continue
			}
			t := q[i]
			rest := append(q[:i], q[i+1:]...)
			if len(rest) == 0 {
				delete(m.tasks, hostID)
			} else {
				m.tasks[hostID] = rest
			}
			m.pendingTotal--
			return t, true
		}
	}
	return Task{}, false
}

// Forget 移除主机的会话、待发任务与 nonce 缓存。
func (m *Manager) Forget(hostID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, hostID)
	delete(m.sessions, hostID)
	m.pendingTotal -= len(m.tasks[hostID])
	delete(m.tasks, hostID)
	delete(m.nonces, hostID)
	delete(m.proofHosts, hostID)
}

// PendingCount 返回待确认握手数（诊断用）。
func (m *Manager) PendingCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prunePendingLocked(time.Now())
	return len(m.pending)
}

// TaskCount 返回全部待下发任务数（节点级，跨主机）。
func (m *Manager) TaskCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pendingTotal
}

// SessionCount 返回内存中的会话数（含离线）。
func (m *Manager) SessionCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneSessionsLocked(time.Now())
	return len(m.sessions)
}

// prunePendingLocked 清理已过期的待确认会话，并记录"握手后未完成上线"的事件。
func (m *Manager) prunePendingLocked(now time.Time) {
	for id, p := range m.pending {
		if now.After(p.expires) {
			delete(m.pending, id)
			if m.Logf != nil {
				m.Logf("hostmgr", "待确认会话在存活期内未完成上线，已丢弃：主机标识 "+id)
			}
		}
	}
}

// pruneSessionsLocked 清理超过存活期的活跃会话。
// 惰性恢复的会话（Expires=0）不按存活期淘汰，只受容量上限约束。
func (m *Manager) pruneSessionsLocked(now time.Time) {
	for id, s := range m.sessions {
		if s.Expires > 0 && now.Unix() > s.Expires {
			delete(m.sessions, id)
		}
	}
}

// reserveSessionSlotLocked 为新会话腾位：超上限时淘汰最久未见心跳的那个。
func (m *Manager) reserveSessionSlotLocked() {
	if m.maxSessions <= 0 {
		return
	}
	for len(m.sessions) >= m.maxSessions {
		var oldestID string
		var oldestSeen int64
		first := true
		for id, s := range m.sessions {
			if first || s.LastSeen < oldestSeen {
				oldestID, oldestSeen, first = id, s.LastSeen, false
			}
		}
		if oldestID == "" {
			return
		}
		delete(m.sessions, oldestID)
	}
}

// pruneNoncesLocked 清理过期的 nonce 条目与空的标识空间。
func (m *Manager) pruneNoncesLocked(now time.Time) {
	for id, bucket := range m.nonces {
		for k, exp := range bucket.entries {
			if now.After(exp) {
				delete(bucket.entries, k)
			}
		}
		if len(bucket.entries) == 0 {
			delete(m.nonces, id)
		}
	}
}

// evictNonceSpaceLocked 标识空间超上限时淘汰最久未用到的空间。
func (m *Manager) evictNonceSpaceLocked(now time.Time) {
	for len(m.nonces) > nonceSpaceLimit {
		var oldestID string
		var oldest time.Time
		first := true
		for id, bucket := range m.nonces {
			if first || bucket.lastUsed.Before(oldest) {
				oldestID, oldest, first = id, bucket.lastUsed, false
			}
		}
		if oldestID == "" {
			return
		}
		delete(m.nonces, oldestID)
	}
}
