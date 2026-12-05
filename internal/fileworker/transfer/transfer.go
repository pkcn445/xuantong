// Package transfer 实现文件直传的临时访问凭据：
//   - 被控端面：master 调 GrantTransfer，由文件节点铸发 32 位凭据（本包持有），
//     把凭据与数据面地址写进任务内容下发；被控端以凭据加密握手首帧与文件节点
//     建立数据面会话，凭据握手即消费、用后即焚；
//   - 操作员面：master 调 GrantOperatorAccess 铸发短 TTL 访问凭据，浏览器凭它
//     直连操作员面（/api/v1/object）收发文件字节流（PULL 可续传、PUSH 供分片复用）；
//   - 临时上传面：master 调 GrantCurlUpload 铸发一次性凭据，目标机（只有 curl）
//     凭它直连数据面把文件推上来，受理即焚。
//
// 三类凭据共用同一张内存授权表、同一把锁与同一个过期回收器，形态统一为
// 32 位十六进制（解码后 16 字节，正好可作 AES-128 密钥）。
//
// 授权状态在内存中（worker 重启即失效，未完成的任务重发即可）。
package transfer

import (
	"sync"
	"time"

	"xuantong/internal/fileworker/storage"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
)

// 授权类别。三类凭据共用一张表，用类别区分语义。
const (
	ClassBeacon   = "beacon"   // 面向被控端数据面的一次性凭据（同时是会话密钥的引导材料）
	ClassOperator = "operator" // 面向操作员直连面的短期凭据
	ClassCurl     = "curl"     // 面向「只有 curl 的目标机」的临时上传凭据
)

// CredentialBytes 是凭据解码后的字节数。
//
// 16 字节 = AES-128 的密钥长度，因此被控端侧凭据可以直接当数据面会话的
// 加解密密钥用，不需要任何派生步骤；32 位十六进制即 16 字节。
const CredentialBytes = 16

// CredentialHexLen 是凭据本体的十六进制字符数。
const CredentialHexLen = CredentialBytes * 2

// DefaultLimit 是内存授权表的默认容量上限。
//
// 此前被控端类与操作员类凭据没有上限（长期运行是无界增长），只有临时上传
// 凭据有独立的 50 上限。三类合并后统一由这一个配额约束。
const DefaultLimit = 100

// Grant 是一次直传授权的全部信息。
// 被控端面（GrantTransfer）只填 Direction/Bucket/ObjectKey/Filename；
// 操作员面（GrantOperatorAccess）额外填 Username；
// 临时上传面（GrantCurlUpload）填 ID/Class/CreatedAt/Seq 与 Username。
type Grant struct {
	Direction pb.TransferDirection
	ObjectKey string // PULL：目标对象 key（帧里递上来的是凭据，服务端换成它）
	Filename  string // PUSH：回传展示文件名 / PULL：展示名覆写
	ExpiresAt time.Time

	Bucket   string // PULL：目标分区（temp/file/plugin/shellcode）；PUSH：回传或产物分区；操作员面：目标桶
	Username string // 操作员面：申请操作员（审计绑定）

	// MetaKind 是本次传输完成后要登记的元数据类别（pb.FileMetaKind）。
	//
	// FILE_META_UNSPECIFIED 表示不登记元数据（shellcode 常驻载荷即如此）。
	// 被控端回传固定登记 FILE_META_SYNC；产物推送登记 FILE_META_TROJAN。
	MetaKind pb.FileMetaKind

	// ID 是凭据标识（非秘密）：临时上传凭据用它列举与撤销，
	// 与凭据本体分离——本体只出现一次，标识可安全进日志。
	ID string
	// Class 是凭据类别（见上面的常量）。
	Class string
	// CreatedAt 是签发时刻（用于 FIFO 淘汰与状态展示）。
	CreatedAt time.Time
	// Seq 是单调递增的签发序号，用于定位「最早创建」的那一把。
	Seq int64
	// Occupied 标记该凭据正被一个传输会话占用：占用期间不参与 FIFO 淘汰。
	Occupied bool
}

// Manager 是并发安全的授权表。
type Manager struct {
	ttl time.Duration

	// limit 是三类凭据共用的容量上限（<=0 表示不限）。
	limit int

	mu     sync.Mutex
	grants map[string]*Grant
	// curlTomb 记录已被消费或撤销的临时上传凭据，用于给出可区分的拒绝语义
	// （「已被使用」/「已撤销」而不是笼统的「凭据无效」）。只留在内存，不落盘。
	curlTomb map[string]curlTomb
	// seq 是签发序号计数器（单调递增，FIFO 淘汰用）。
	seq int64
}

// curlTomb 是一条临时上传凭据的墓碑。
type curlTomb struct {
	state     CurlStatus
	expiresAt time.Time
}

// CurlStatus 是临时上传凭据的校验结果。
type CurlStatus string

const (
	// CurlOK 表示凭据有效。
	CurlOK CurlStatus = "ok"
	// CurlInvalid 表示凭据从未签发、已被淘汰或已过期回收。
	CurlInvalid CurlStatus = "invalid"
	// CurlExpired 表示凭据已过期。
	CurlExpired CurlStatus = "expired"
	// CurlUsed 表示凭据已被成功受理过一次。
	CurlUsed CurlStatus = "used"
	// CurlRevoked 表示凭据已被撤销或因超出数量上限被淘汰。
	CurlRevoked CurlStatus = "revoked"
)

// NewManager 创建授权表；ttl<=0 时取 10 分钟。
func NewManager(ttl time.Duration) *Manager {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	m := &Manager{
		ttl:      ttl,
		limit:    DefaultLimit,
		grants:   make(map[string]*Grant),
		curlTomb: make(map[string]curlTomb),
	}
	go m.janitor()
	return m
}

// SetLimit 设置三类凭据共用的容量上限（<=0 表示不限）。
// 达上限时再签发会自动淘汰最早创建且未被会话占用的一把。
func (m *Manager) SetLimit(n int) {
	m.mu.Lock()
	m.limit = n
	m.mu.Unlock()
}

// mint 铸发一把凭据并登记到授权表。
//
// 凭据本体是 32 位十六进制（解码后 16 字节，可直接作 AES-128 密钥）。
// 登记时若已达容量上限，淘汰最早创建且未被会话占用的一把。
//
// fill 用于登记语义字段（方向、分区、对象、申请者……），它在**同一把锁内**执行：
// 语义字段与凭据必须同时可见。此前铸发与补字段分两把锁，中间存在一个窗口——
// 凭据已在授权表里但方向还是零值，此刻的握手/校验会因「方向不符」把这次
// 传输判成「凭据无效或已使用」。
func (m *Manager) mint(class string, ttl time.Duration, fill func(*Grant)) (string, *Grant, bool) {
	credential := util.RandomHex(CredentialBytes)
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	evicted := m.evictLocked(now)

	m.seq++
	g := &Grant{
		Class:     class,
		ExpiresAt: now.Add(ttl),
		CreatedAt: now,
		Seq:       m.seq,
	}
	if fill != nil {
		fill(g)
	}
	m.grants[credential] = g
	return credential, g, evicted
}

// evictLocked 在超出容量上限时淘汰最早创建且未被会话占用的一把凭据。
// 调用方须持锁。返回是否发生了淘汰。
func (m *Manager) evictLocked(now time.Time) bool {
	if m.limit <= 0 {
		return false
	}
	for len(m.grants) >= m.limit {
		oldest := ""
		var oldestSeq int64
		for k, g := range m.grants {
			if g.Occupied {
				continue
			}
			if oldest == "" || g.Seq < oldestSeq {
				oldest = k
				oldestSeq = g.Seq
			}
		}
		// 全部凭据都在占用中：本次不淘汰（宁可短暂超限也不打断进行中的传输）。
		if oldest == "" {
			return false
		}
		g := m.grants[oldest]
		delete(m.grants, oldest)
		// 墓碑只服务临时上传凭据：被淘汰的 curl 凭据要能报「已撤销」而不是笼统的
		// 「凭据无效」，另两类凭据没有列举/撤销语义，不需要留墓碑。
		if g.Class == ClassCurl {
			m.curlTomb[oldest] = curlTomb{state: CurlRevoked, expiresAt: now.Add(m.ttl)}
		}
		return true
	}
	return false
}

// Grant 铸发一次性凭据（用管理器默认 TTL）。
// bucket 为拉取方向的目标分区（temp/file/plugin/shellcode），推送方向留空。
func (m *Manager) Grant(dir pb.TransferDirection, bucket, objectKey, filename string) (credential string, expires int64) {
	return m.GrantWithTTL(dir, bucket, objectKey, filename, 0)
}

// GrantWithTTL 铸发一次性凭据；ttl<=0 时用管理器默认值。
// 凭据为 32 位十六进制（解码后 16 字节），并绑定目标分区与对象。
func (m *Manager) GrantWithTTL(dir pb.TransferDirection, bucket, objectKey, filename string, ttl time.Duration) (credential string, expires int64) {
	if ttl <= 0 {
		ttl = m.ttl
	}
	credential, g, _ := m.mint(ClassBeacon, ttl, func(g *Grant) {
		g.Direction = dir
		g.ObjectKey = objectKey
		g.Filename = filename
		g.Bucket = bucket
	})
	return credential, g.ExpiresAt.Unix()
}

// GrantPush 铸发一次性推送凭据：绑定目标分区、可选的固定对象 key 与
// 要登记的元数据类别。
//
// 元数据类别按分区推导：回传分区登记回传文件元数据，后门产物分区登记产物
// 元数据，shellcode 常驻分区不登记（常驻载荷由产物元数据条目代表）。
func (m *Manager) GrantPush(bucket, objectKey, filename string, ttl time.Duration) (credential string, expires int64) {
	if ttl <= 0 {
		ttl = m.ttl
	}
	credential, g, _ := m.mint(ClassBeacon, ttl, func(g *Grant) {
		g.Direction = pb.TransferDirection_TRANSFER_PUSH
		g.ObjectKey = objectKey
		g.Filename = filename
		g.Bucket = bucket
		g.MetaKind = pushMetaKind(bucket)
	})
	return credential, g.ExpiresAt.Unix()
}

// pushMetaKind 按分区推导传输完成后要登记的元数据类别。
func pushMetaKind(bucket string) pb.FileMetaKind {
	switch bucket {
	case storage.BucketSync:
		return pb.FileMetaKind_FILE_META_SYNC
	case storage.BucketTrojan:
		return pb.FileMetaKind_FILE_META_TROJAN
	default:
		return pb.FileMetaKind_FILE_META_UNSPECIFIED
	}
}

// GrantOperator 铸发操作员面访问凭据（GrantOperatorAccess 用）：绑定桶、对象、
// 方向与操作员。PULL 凭据在 TTL 内可多次使用（下载续传），PUSH 凭据供分片上传
// 复用（分片各自校验，不消费），过期由 janitor 统一回收。
func (m *Manager) GrantOperator(bucket string, dir pb.TransferDirection, objectKey, filename, username string, ttl time.Duration) (credential string, expires int64) {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	credential, g, _ := m.mint(ClassOperator, ttl, func(g *Grant) {
		g.Direction = dir
		g.ObjectKey = objectKey
		g.Filename = filename
		g.Bucket = bucket
		g.Username = username
	})
	return credential, g.ExpiresAt.Unix()
}

// Peek 校验凭据但不消费：方向不符或已过期返回 false。
//
// 不区分凭据类别——它是授权表的通用只读查询。
func (m *Manager) Peek(credential string, dir pb.TransferDirection) (*Grant, bool) {
	if credential == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.grants[credential]
	if !ok {
		return nil, false
	}
	if g.Direction != dir || time.Now().After(g.ExpiresAt) {
		return nil, false
	}
	return g, true
}

// PeekOperator 校验一把**操作员面**凭据但不消费（操作员面用：PULL 可续传、
// PUSH 分片复用）。
//
// 只接受操作员面凭据：三类凭据共用一张授权表，而 curl 凭据与产物推送凭据的
// 方向同样是 PUSH，仅比对方向会让它们被操作员面接受——绕开 operatorPolicy 里
// 「trojan/shellcode 不开放 PUSH」的保证。
func (m *Manager) PeekOperator(credential string, dir pb.TransferDirection) (*Grant, bool) {
	g, ok := m.Peek(credential, dir)
	if !ok || g.Class != ClassOperator {
		return nil, false
	}
	return g, true
}

// PeekOperatorAny 校验一把**操作员面**凭据但不消费，且不区分方向。
//
// 用于只读查询（HEAD）：查询本身不知道凭据是下载方向还是上传方向，
// 方向由授权记录给出后再分流。只接受操作员面凭据——三类凭据共用一张表，
// curl 凭据与产物推送凭据的方向同样是 PUSH，只比对类别不比对方向才是
// 这里需要的口径。
func (m *Manager) PeekOperatorAny(credential string) (*Grant, bool) {
	if credential == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.grants[credential]
	if !ok || g.Class != ClassOperator || time.Now().After(g.ExpiresAt) {
		return nil, false
	}
	return g, true
}

// Acquire 标记凭据正被一个传输会话占用：占用期间该凭据不参与 FIFO 淘汰。
// 已被占用或不存在时返回 false。
func (m *Manager) Acquire(credential string) bool {
	if credential == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.grants[credential]
	if !ok {
		return false
	}
	g.Occupied = true
	return true
}

// Release 解除凭据的占用标记（传输结束）。
func (m *Manager) Release(credential string) {
	if credential == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if g, ok := m.grants[credential]; ok {
		g.Occupied = false
	}
}

// Candidates 返回当前在册的面向被控端凭据副本（十六进制文本）。
//
// 数据面握手需要「拿密文逐把试解」：后门以凭据加密首帧，文件节点遍历这里
// 返回的候选逐个试解，命中者即为本次连接的凭据。返回副本而非内部引用，
// 调用方在锁外做解密试算。
func (m *Manager) Candidates() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.grants))
	for k, g := range m.grants {
		if g.Class != ClassBeacon {
			continue
		}
		if time.Now().After(g.ExpiresAt) {
			continue
		}
		out = append(out, k)
	}
	return out
}

// Claim 原子地消费一把面向被控端的凭据（握手命中时调用）：方向不符、已过期、
// 已被消费都返回 false。消费即从授权表摘除——凭据的价值止于握手那一刻。
func (m *Manager) Claim(credential string, dir pb.TransferDirection) (*Grant, bool) {
	if credential == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.grants[credential]
	if !ok {
		return nil, false
	}
	if g.Class != ClassBeacon || g.Direction != dir || time.Now().After(g.ExpiresAt) {
		return nil, false
	}
	// 用后即焚：并发复用只有第一个成功
	delete(m.grants, credential)
	return g, true
}

// Count 返回当前未消费的授权数（状态展示用）。
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.grants)
}

// GrantCurl 铸发一把临时上传凭据（面向「只有 curl 的目标机」）。
//
// 凭据本体是 32 位十六进制（crypto/rand），只存在于本表（内存）里；
// 返回的 id 是与之分离的非秘密标识，供列举与撤销使用。
//
// 目标分区固定为 sync，签发方不可指定——这把凭据只能往回传分区写东西。
//
// 存活数达上限时自动淘汰**最早创建且未被占用**的那一把（按签发序号 FIFO），
// 被淘汰者的凭据随即失效。evicted 告知调用方本次是否发生了淘汰。
func (m *Manager) GrantCurl(username string, ttl time.Duration) (credential string, id string, expires int64, evicted bool) {
	if ttl <= 0 {
		ttl = m.ttl
	}
	id = util.CreateUUID()
	credential, g, evicted := m.mint(ClassCurl, ttl, func(g *Grant) {
		g.ID = id
		g.Direction = pb.TransferDirection_TRANSFER_PUSH
		g.Username = username
	})
	return credential, id, g.ExpiresAt.Unix(), evicted
}

// ConsumeCurl 原子地校验并消费一把临时上传凭据。
//
// 「校验 + 摘除」在同一把锁内完成：并发重复上传只有一个赢家。
// 消费失败不改动表内容（凭据仍未被烧掉）。
//
// 返回的 Grant 不含凭据本体——本体是入参 credential，调用方拿它去记账即可。
func (m *Manager) ConsumeCurl(credential string) (*Grant, CurlStatus) {
	if credential == "" {
		return nil, CurlInvalid
	}
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	g, ok := m.grants[credential]
	if !ok {
		if tomb, hit := m.curlTomb[credential]; hit {
			return nil, tomb.state
		}
		return nil, CurlInvalid
	}
	if g.Class != ClassCurl {
		return nil, CurlInvalid
	}
	if now.After(g.ExpiresAt) {
		delete(m.grants, credential)
		m.curlTomb[credential] = curlTomb{state: CurlExpired, expiresAt: g.ExpiresAt}
		return nil, CurlExpired
	}
	// 受理即焚：一次上传后这把凭据即失效。
	delete(m.grants, credential)
	m.curlTomb[credential] = curlTomb{state: CurlUsed, expiresAt: g.ExpiresAt}
	return g, CurlOK
}

// ListCurl 列出存活的临时上传凭据（**不含凭据本体**——本体是表的键，不在 Grant 里）。
//
// 状态按当前时刻计算：过期的标为 expired，其余为 active。
func (m *Manager) ListCurl() []*Grant {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]*Grant, 0, len(m.grants))
	for _, g := range m.grants {
		if g.Class != ClassCurl {
			continue
		}
		out = append(out, g)
	}
	// 按签发顺序排列：最早的在前（与淘汰顺序一致，便于展示）。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Seq < out[j-1].Seq; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// RevokeCurl 按凭据标识撤销一把尚未使用的临时上传凭据。
// 撤销后该凭据立即不可用（后续使用被拒），其它凭据不受影响。
func (m *Manager) RevokeCurl(id string) bool {
	if id == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	for credential, g := range m.grants {
		if g.Class != ClassCurl || g.ID != id {
			continue
		}
		delete(m.grants, credential)
		m.curlTomb[credential] = curlTomb{state: CurlRevoked, expiresAt: g.ExpiresAt}
		return true
	}
	return false
}

// janitor 定期清理过期授权。
func (m *Manager) janitor() {
	for range time.Tick(time.Minute) {
		now := time.Now()
		m.mu.Lock()
		for k, g := range m.grants {
			if now.After(g.ExpiresAt) {
				delete(m.grants, k)
			}
		}
		for k, tomb := range m.curlTomb {
			if now.After(tomb.expiresAt) {
				delete(m.curlTomb, k)
			}
		}
		m.mu.Unlock()
	}
}
