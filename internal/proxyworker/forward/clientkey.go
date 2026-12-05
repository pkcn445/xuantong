package forward

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// 外部客户端凭据与票据的参数。
const (
	// clientKeyBytes 是外部客户端凭据的随机字节数（32 字节 = 128 位）。
	//
	// 取 128 位而非后端侧 key 的 93 位：客户端凭据会被操作员分发出去
	//（贴在文档、工单、聊天记录里），熵要高。
	clientKeyBytes = 16

	// clientTicketTTL 是票据的有效期（60 秒）。
	//
	// 客户端拿凭据换票后要立刻连转发端口，60 秒足够；再长就意味着凭据
	// 泄露后的可用窗口过大。
	clientTicketTTL = 60 * time.Second

	// maxClientTickets 是票据表容量上限。
	//
	// 防的是「反复换票把内存吃光」：换票要持客户端凭据（有 128 位熵），
	// 但一个拿到凭据的人可以短时间换大量票据。
	maxClientTickets = 1024
)

// grantKey 是「来源地址 → 已授权票据」的索引。
//
// 为什么需要这张索引：换票发生在 HTTP 端点上，而使用转发端口是**另一次**
// 独立的 TCP 连接——两者之间没有可传递的通道（裸 TCP 不携带任何东西，
// 在协议首行插入凭据会破坏 HTTP/SSH 的字节透明性）。唯一能把两次连接
// 关联起来的是来源 IP。
//
// 因此鉴权端点换票时，把「来源 IP → 票据」记在这张表里；转发端口接入时
// 按来源 IP 查表并消费那张票。
type grantKey struct {
	// remoteIP 是来源地址。
	remoteIP string

	// ticket 是该来源持有的票据串。
	ticket string

	// forwardID 是票据所属转发。
	forwardID string

	// expires 是到期时间。
	expires time.Time

	// createdAt 是换票时刻，用于容量超限时淘汰最早的条目。
	createdAt time.Time
}

// clientKeyStore 管理外部客户端凭据的读取与票据表。
//
// 凭据本身加密落库（沿用节点本地 keys.local_key），票据只在内存里——
// 票据是 60 秒的临时授权，落盘没有价值，反而给防守方留下取证物。
type clientKeyStore struct {
	mu sync.Mutex

	// grants 按票据串索引：一张票放行一次连接。
	grants map[string]*grantKey

	// bySource 是「来源地址 → 票据串集合」的索引。
	//
	// 必须是多值：同一个来源地址可能同时持有多张票（并发客户端、
	// 同一台机器上开多个连接）。按来源单值索引会让后一次换票覆盖前一次，
	// 并发场景下只有最后一张有效。
	bySource map[string]map[string]struct{}

	// localKey 是节点本地密钥：客户端凭据用它加密落库。
	localKey string

	// now 供测试注入的时钟；零值时用 time.Now。
	now func() time.Time

	// lastSweep 是上次回收的时刻，与 grants 同锁。
	lastSweep time.Time
}

// newClientKeyStore 构造客户端凭据存储。
func newClientKeyStore(localKey string) *clientKeyStore {
	return &clientKeyStore{
		grants:   make(map[string]*grantKey),
		bySource: make(map[string]map[string]struct{}),
		localKey: localKey,
		now:      time.Now,
	}
}

// mintClientKey 生成一条外部客户端凭据，返回明文与其密文。
//
// 明文只出现在创建响应与一次性展示接口里；密文落库。
func (s *clientKeyStore) mintClientKey() (plain string, cipher string, err error) {
	raw := make([]byte, clientKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	plain = hex.EncodeToString(raw)
	cipher = crypto.AESEncrypt(plain, s.localKey)
	if cipher == "" {
		return "", "", errClientKeyEncrypt
	}
	return plain, cipher, nil
}

// decryptClientKey 解出落库的客户端凭据明文。
func (s *clientKeyStore) decryptClientKey(cipher string) string {
	if cipher == "" {
		return ""
	}
	return crypto.AESDecrypt(cipher, s.localKey)
}

// issueTicket 凭客户端凭据换一张绑定源 IP 的票据。
//
// 凭据错误、票据表已满且无法淘汰时都返回失败；失败原因不区分「凭据不存在」
// 与「凭据错误」——外部客户端拿到的是同一个 401。
//
// 票据按**来源地址**索引：换票与使用转发端口是两次独立的 TCP 连接，
// 唯一能把它们关联起来的是来源 IP。
func (s *clientKeyStore) issueTicket(forwardID, clientKey, remoteIP string) (string, bool) {
	if forwardID == "" || clientKey == "" || remoteIP == "" {
		return "", false
	}
	now := s.currentTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(now)

	raw := make([]byte, clientKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", false
	}
	ticket := hex.EncodeToString(raw)
	s.grants[ticket] = &grantKey{
		remoteIP:  remoteIP,
		ticket:    ticket,
		forwardID: forwardID,
		expires:   now.Add(clientTicketTTL),
		createdAt: now,
	}
	if s.bySource[remoteIP] == nil {
		s.bySource[remoteIP] = make(map[string]struct{})
	}
	s.bySource[remoteIP][ticket] = struct{}{}
	// 容量超限：淘汰最早换票且未过期的条目。
	for len(s.grants) > maxClientTickets {
		oldestKey := ""
		var oldest time.Time
		first := true
		for key, g := range s.grants {
			if first || g.createdAt.Before(oldest) {
				oldestKey, oldest, first = key, g.createdAt, false
			}
		}
		if oldestKey == "" {
			break
		}
		s.dropGrant(oldestKey)
	}
	return ticket, true
}

// dropGrant 删除一张票据及其来源索引项。
func (s *clientKeyStore) dropGrant(ticket string) {
	g, ok := s.grants[ticket]
	if !ok {
		return
	}
	delete(s.grants, ticket)
	if set := s.bySource[g.remoteIP]; set != nil {
		delete(set, ticket)
		if len(set) == 0 {
			delete(s.bySource, g.remoteIP)
		}
	}
}

// consumeGrant 校验并消费某来源地址持有的票据。
//
// 校验点：来源有票、票未过期、票属于该转发。
// 通过即消费（单次使用）：一张票只放行一次连接。
func (s *clientKeyStore) consumeGrant(remoteIP, forwardID string) bool {
	_, ok := s.consumeGrantTicket(remoteIP, forwardID)
	return ok
}

// consumeGrantTicket 校验并消费某来源地址持有的票据，返回被消费的票据串。
//
// 节点自探测用它把「探测连接」与外部客户端连接区分开：探测为自身签发的票据
// 在拨号前就登记了观察者，连接消费到这张票据即关联到该观察者。
func (s *clientKeyStore) consumeGrantTicket(remoteIP, forwardID string) (string, bool) {
	if remoteIP == "" || forwardID == "" {
		return "", false
	}
	now := s.currentTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	// 该来源可能持有多张票：找一张属于本转发且未过期的。
	// 命中即消费（单次使用）：即使后续校验不通过，这张票也不再可用。
	for ticket := range s.bySource[remoteIP] {
		g, ok := s.grants[ticket]
		if !ok {
			continue
		}
		s.dropGrant(ticket)
		if now.After(g.expires) {
			continue
		}
		if g.forwardID != forwardID {
			continue
		}
		return ticket, true
	}
	return "", false
}

// sweepLocked 回收过期票据。
func (s *clientKeyStore) sweepLocked(now time.Time) {
	if now.Sub(s.lastSweep) < clientTicketTTL {
		return
	}
	s.lastSweep = now
	for key, g := range s.grants {
		if now.After(g.expires) {
			s.dropGrant(key)
		}
	}
}

// currentTime 取当前时刻（测试可注入固定时钟）。
func (s *clientKeyStore) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// errClientKeyEncrypt 表示客户端凭据加密失败。
var errClientKeyEncrypt = &clientKeyError{"客户端凭据加密失败"}

// clientKeyError 是客户端凭据相关的错误。
type clientKeyError struct{ msg string }

func (e *clientKeyError) Error() string { return e.msg }

// remoteIPOf 从连接上取来源 IP。
func remoteIPOf(conn net.Conn) string {
	if conn == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return conn.RemoteAddr().String()
	}
	return host
}

// clientKeyOfForward 取一条转发记录的客户端凭据明文。
//
// 存量转发（升级前创建、没有客户端凭据）返回空串——调用方据此按未授权处理，
// **不回落到无鉴权**。
func clientKeyOfForward(row *model.ProxyForward, localKey string) string {
	if row == nil || row.ClientKeyCipher == "" {
		return ""
	}
	return crypto.AESDecrypt(row.ClientKeyCipher, localKey)
}

// HandleClientAuth 处理外部客户端的换票请求。
//
// 请求：`GET <route_path>/auth?forward_id=<id>` + 头 `X-VB-Fwd-Key: <client_key>`
//
// 客户端凭据换取一张绑定来源 IP 的短期票据，随后即可使用该转发的监听端口。
// 换票与使用端口是两次独立的 TCP 连接，唯一能把它们关联起来的是来源 IP——
// 转发通道因此保持字节透明（HTTP/SSH/mstsc 都照常能用）。
//
// 凭据错误与凭据不存在返回同一个 401：不区分两者，避免把「凭据有效但转发
// 不存在」这类信息泄漏给扫描器。
func (m *Manager) HandleClientAuth(c *gin.Context) {
	forwardID := strings.TrimSpace(c.Query("forward_id"))
	clientKey := strings.TrimSpace(c.GetHeader(ClientKeyHeader))
	if forwardID == "" || clientKey == "" {
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发凭据无效"})
		return
	}
	f := m.lookup(forwardID)
	if f == nil {
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发凭据无效"})
		return
	}
	// 校验客户端凭据：存量转发（没有客户端凭据）按未授权处理，不回落无鉴权。
	want := clientKeyOfForward(&f.row, m.cfg.LocalKey)
	if want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(clientKey)) != 1 {
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发凭据无效"})
		return
	}
	ticket, ok := m.clientKeys.issueTicket(forwardID, clientKey, remoteIPOfClient(c))
	if !ok {
		c.AbortWithStatusJSON(503, gin.H{"code": 503, "message": "换票失败，请稍后重试"})
		return
	}
	c.JSON(200, gin.H{
		"code":    200,
		"message": "已授权",
		"data": gin.H{
			"forward_id": forwardID,
			"ticket":     ticket,
			"expires":    m.clientKeys.currentTime().Add(clientTicketTTL).Unix(),
		},
	})
}

// ClientKeyHeader 是外部客户端凭据承载的请求头。
//
// 走请求头而不是查询串：查询串会进浏览器历史、反代访问日志与 Referer。
const ClientKeyHeader = "X-VB-Fwd-Key"

// remoteIPOfClient 取请求的来源 IP（按代理头优先）。
func remoteIPOfClient(c *gin.Context) string {
	if forwarded := strings.TrimSpace(c.GetHeader("X-Forwarded-For")); forwarded != "" {
		if idx := strings.Index(forwarded, ","); idx > 0 {
			return strings.TrimSpace(forwarded[:idx])
		}
		return strings.TrimSpace(forwarded)
	}
	return c.ClientIP()
}

// ClientKeyFor 取一条转发的外部客户端凭据明文。
//
// 供「取回客户端凭据」的一次性展示接口使用：操作员可能弄丢了凭据，
// 只在创建时给一次的话转发就废了。
//
// 返回空串表示该转发没有客户端凭据（存量转发），调用方据此提示「该转发
// 创建于接入鉴权功能之前，需重新创建」。
func (m *Manager) ClientKeyFor(forwardID string) string {
	f := m.lookup(forwardID)
	if f == nil {
		return ""
	}
	return clientKeyOfForward(&f.row, m.cfg.LocalKey)
}
