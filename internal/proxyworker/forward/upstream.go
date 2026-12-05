package forward

import (
	"crypto/subtle"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// 互联通道的运行参数。
const (
	// upstreamValidateTimeout 是创建互联通道时「SOCKS5 握手 + CONNECT 探测」
	// 的超时。创建失败即回滚（不落记录），由 master 删除上游节点上的转发。
	upstreamValidateTimeout = 8 * time.Second
)

// UpstreamLink 是一条「代理节点互联通道」的运行期状态。
//
// 口令明文只在内存里：落库是 keys.local_key 加密的密文，列表与日志绝不回显。
// 累计流量与活动连接数是运行期计数，不落库。
type UpstreamLink struct {
	row      model.ProxyUpstream
	password string // 上游转发的客户端凭据明文（仅内存）

	bytesIn     int64 // 下游 -> 上游（本节点视角的发送字节）
	bytesOut    int64 // 上游 -> 下游（本节点视角的接收字节）
	activeConns int64
}

// UpstreamLinkView 是互联通道的列表行（不含任何凭据）。
type UpstreamLinkView struct {
	ID            string
	Name          string
	PeerAddr      string
	PeerForwardID string
	Status        string
	LastError     string
	CreatedAt     int64
	CreatedBy     string
	Remark        string
	BytesIn       int64
	BytesOut      int64
	ActiveConns   int
	LastOKAt      int64
}

// CreateUpstreamLinkRequest 是创建互联通道的入参（由 RPC 层从 proto 转换）。
//
// Password 是上游转发的一次性外部客户端凭据：节点必须加密落库、
// 不得写入日志/审计/任何应答。
type CreateUpstreamLinkRequest struct {
	LinkID        string
	Name          string
	PeerAddr      string
	PeerForwardID string
	Username      string
	Password      string
	CreatedBy     string
	Remark        string
}

// CreateUpstreamLink 创建一条到上游代理节点的互联通道。
//
// 流程：参数校验 → 用一次真实 SOCKS5 握手 + CONNECT 探测（目标取上游节点自身
// 地址）验证可用 → AES 加密口令落库。**探测失败不落记录**（回滚语义由 master
// 删除上游节点上的转发完成）。
//
// 幂等：同 link_id 已存在且参数一致时返回既有记录；参数不一致返回冲突错误。
func (m *Manager) CreateUpstreamLink(req CreateUpstreamLinkRequest) (*UpstreamLinkView, error) {
	if len(m.cfg.LocalKey) != 16 {
		return nil, fmt.Errorf("节点本地密钥 keys.local_key 必须为 16 位")
	}
	req.LinkID = strings.TrimSpace(req.LinkID)
	req.PeerAddr = strings.TrimSpace(req.PeerAddr)
	req.PeerForwardID = strings.TrimSpace(req.PeerForwardID)
	req.Username = strings.TrimSpace(req.Username)
	if req.LinkID == "" {
		return nil, fmt.Errorf("link_id 不能为空")
	}
	if req.PeerAddr == "" {
		return nil, fmt.Errorf("上游代理节点地址不能为空")
	}
	host, port, err := net.SplitHostPort(req.PeerAddr)
	if err != nil || strings.TrimSpace(host) == "" {
		return nil, fmt.Errorf("上游代理节点地址必须是 host:port：%s", req.PeerAddr)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("上游代理节点端口非法：%s", req.PeerAddr)
	}
	// username 约定等于上游转发的 forward_id（SOCKS5 用户名）。
	username := req.Username
	if username == "" {
		username = req.PeerForwardID
	}
	if req.PeerForwardID == "" {
		req.PeerForwardID = username
	}
	if username == "" {
		return nil, fmt.Errorf("SOCKS5 用户名（上游转发 ID）不能为空")
	}
	if req.Password == "" {
		return nil, fmt.Errorf("上游客户端凭据不能为空")
	}
	if req.Name == "" {
		req.Name = req.LinkID
	}

	// 幂等：同 ID 同参数直接返回既有记录，不重复握手（也避免每次重试都打上游）。
	if existing, err := m.upstreamRuntime(req.LinkID); err == nil {
		if existing.row.PeerAddr != req.PeerAddr || existing.row.PeerForwardID != req.PeerForwardID ||
			existing.row.Username != username {
			return nil, fmt.Errorf("互联通道 %s 已存在且参数不一致", req.LinkID)
		}
		if subtle.ConstantTimeCompare([]byte(existing.password), []byte(req.Password)) != 1 {
			return nil, fmt.Errorf("互联通道 %s 已存在且口令不一致", req.LinkID)
		}
		view := existing.view()
		return &view, nil
	}

	// 用一次真实握手 + CONNECT 验证链路：CONNECT 目标取上游节点自身地址
	// （上游的 SOCKS5 转发若是 worker 出口，拨该地址必然成功；若是 beacon 出口
	// 而没有后门，握手能过、CONNECT 会被拒，同样证明协议层可用）。
	if err := m.probeUpstream(req.PeerAddr, username, req.Password, req.PeerAddr); err != nil {
		return nil, fmt.Errorf("互联通道验证失败：%w", err)
	}

	cipherText := crypto.AESEncrypt(req.Password, m.cfg.LocalKey)
	if cipherText == "" {
		return nil, fmt.Errorf("加密互联通道口令失败（节点本地密钥非法）")
	}
	row := model.ProxyUpstream{
		Id:             req.LinkID,
		Name:           req.Name,
		PeerAddr:       req.PeerAddr,
		PeerForwardID:  req.PeerForwardID,
		Username:       username,
		PasswordCipher: cipherText,
		Status:         model.ProxyUpstreamActive,
		CreatedBy:      req.CreatedBy,
		CreatedAt:      time.Now().Unix(),
		LastOkAt:       time.Now().Unix(),
		Remark:         req.Remark,
	}
	if err := model.CreateProxyUpstream(&row); err != nil {
		return nil, fmt.Errorf("写入互联通道记录失败：%w", err)
	}

	link := &UpstreamLink{row: row, password: req.Password}
	m.upMu.Lock()
	m.upstreams[row.Id] = link
	m.upMu.Unlock()
	m.log("代理互联", "创建互联通道 "+row.Id)
	view := link.view()
	return &view, nil
}

// ListUpstreamLinks 返回全部互联通道（元数据 + 运行期计数，不含凭据）。
func (m *Manager) ListUpstreamLinks() ([]UpstreamLinkView, error) {
	rows, err := model.ListProxyUpstreams()
	if err != nil {
		return nil, err
	}
	out := make([]UpstreamLinkView, 0, len(rows))
	for i := range rows {
		link := m.mergeUpstreamRow(rows[i])
		out = append(out, link.view())
	}
	return out, nil
}

// RemoveUpstreamLink 删除一条互联通道（幂等）。
//
// 仍被 active 转发引用时拒绝删除：删掉通道会让那些转发的每条外部连接都
// 拨不出去，必须在删除前先清理转发（fail-closed，避免静默断流）。
func (m *Manager) RemoveUpstreamLink(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("缺少互联通道标识")
	}
	rows, err := model.ListProxyForwards(true)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.UpstreamLinkID == id && row.Status != model.ProxyForwardClosed {
			return fmt.Errorf("互联通道 %s 正被转发 %s 使用，请先删除该转发", id, row.Id)
		}
	}
	m.upMu.Lock()
	delete(m.upstreams, id)
	m.upMu.Unlock()
	if err := model.DeleteProxyUpstream(id); err != nil {
		return err
	}
	m.log("代理互联", "删除互联通道 "+id)
	return nil
}

// upstreamLinkName 返回互联通道的展示名（列表展示用）；不存在时返回空串。
func (m *Manager) upstreamLinkName(id string) string {
	if id == "" {
		return ""
	}
	m.upMu.Lock()
	link := m.upstreams[id]
	m.upMu.Unlock()
	if link == nil {
		row, err := model.GetProxyUpstream(id)
		if err != nil {
			return ""
		}
		return row.Name
	}
	return link.row.Name
}

// restoreUpstreams 在进程启动时装载互联通道（解密口令到内存）。
//
// 解密失败的口令不可能恢复：把记录标为 error 并保留，由操作员删除/重建，
// 不回落成任何默认口令。
func (m *Manager) restoreUpstreams() {
	rows, err := model.ListProxyUpstreams()
	if err != nil {
		return
	}
	m.upMu.Lock()
	defer m.upMu.Unlock()
	for i := range rows {
		row := rows[i]
		link := &UpstreamLink{row: row}
		password := crypto.AESDecrypt(row.PasswordCipher, m.cfg.LocalKey)
		if password == "" {
			link.row.Status = model.ProxyUpstreamError
			link.row.LastError = "互联通道口令解密失败（节点本地密钥可能已变更）"
			_ = model.UpdateProxyUpstreamStatus(row.Id, model.ProxyUpstreamError, link.row.LastError)
		} else {
			link.password = password
		}
		m.upstreams[row.Id] = link
	}
}

// mergeUpstreamRow 把库记录与运行期状态合并（不存在运行期记录时补建）。
func (m *Manager) mergeUpstreamRow(row model.ProxyUpstream) *UpstreamLink {
	m.upMu.Lock()
	link, ok := m.upstreams[row.Id]
	if !ok {
		link = &UpstreamLink{row: row}
		password := crypto.AESDecrypt(row.PasswordCipher, m.cfg.LocalKey)
		if password == "" {
			link.row.Status = model.ProxyUpstreamError
			link.row.LastError = "互联通道口令解密失败（节点本地密钥可能已变更）"
		} else {
			link.password = password
		}
		m.upstreams[row.Id] = link
	}
	m.upMu.Unlock()
	return link
}

// upstreamRuntime 取一条互联通道的运行期状态（内存优先，未命中时读库补建）。
func (m *Manager) upstreamRuntime(id string) (*UpstreamLink, error) {
	if id == "" {
		return nil, fmt.Errorf("缺少互联通道标识")
	}
	m.upMu.Lock()
	link := m.upstreams[id]
	m.upMu.Unlock()
	if link != nil {
		return link, nil
	}
	row, err := model.GetProxyUpstream(id)
	if err != nil {
		return nil, fmt.Errorf("互联通道不存在")
	}
	return m.mergeUpstreamRow(*row), nil
}

// view 把运行期状态转换成列表行（不含凭据）。
func (l *UpstreamLink) view() UpstreamLinkView {
	return UpstreamLinkView{
		ID:            l.row.Id,
		Name:          l.row.Name,
		PeerAddr:      l.row.PeerAddr,
		PeerForwardID: l.row.PeerForwardID,
		Status:        l.row.Status,
		LastError:     l.row.LastError,
		CreatedAt:     l.row.CreatedAt,
		CreatedBy:     l.row.CreatedBy,
		Remark:        l.row.Remark,
		BytesIn:       atomic.LoadInt64(&l.bytesIn),
		BytesOut:      atomic.LoadInt64(&l.bytesOut),
		ActiveConns:   int(atomic.LoadInt64(&l.activeConns)),
		LastOKAt:      l.row.LastOkAt,
	}
}

// setStatus 更新运行期与库里的健康状态；状态未变化时不写库。
func (m *Manager) setUpstreamStatus(link *UpstreamLink, status, lastError string) {
	m.upMu.Lock()
	changed := link.row.Status != status || link.row.LastError != lastError
	link.row.Status = status
	link.row.LastError = lastError
	m.upMu.Unlock()
	if changed {
		_ = model.UpdateProxyUpstreamStatus(link.row.Id, status, lastError)
	}
}

// markUpstreamOK 记录一次成功握手（协议层可用即算健康，哪怕 CONNECT 被拒）。
func (m *Manager) markUpstreamOK(link *UpstreamLink) {
	m.upMu.Lock()
	link.row.Status = model.ProxyUpstreamActive
	link.row.LastError = ""
	link.row.LastOkAt = time.Now().Unix()
	lastOK := link.row.LastOkAt
	m.upMu.Unlock()
	_ = model.MarkProxyUpstreamOK(link.row.Id, lastOK)
}

// probeUpstream 用一次 SOCKS5 握手 + CONNECT 验证通道可用。
func (m *Manager) probeUpstream(peerAddr, username, password, target string) error {
	conn, err := net.DialTimeout("tcp", peerAddr, upstreamValidateTimeout)
	if err != nil {
		return fmt.Errorf("连接上游代理节点失败：%w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(upstreamValidateTimeout))
	if err := socks5ClientAuth(conn, username, password); err != nil {
		return fmt.Errorf("SOCKS5 握手失败：%w", err)
	}
	rep, err := socks5ClientConnect(conn, target)
	if err != nil {
		return fmt.Errorf("SOCKS5 CONNECT 失败：%w", err)
	}
	if rep != socks5ReplySucceeded {
		return fmt.Errorf("上游拒绝 CONNECT（REP=0x%02x）", rep)
	}
	return nil
}

// dialThroughUpstream 经互联通道向上游 SOCKS5 发起 CONNECT，返回已就绪的字节流。
//
// 返回值：conn 为可用字节流（成功时非 nil）；rep 为上游应答的 REP；
// 本地失败（链路不存在、拨号/认证失败）时 rep 保持 0 并返回错误，
// 由调用方回通用的 Connection refused；上游拒绝时 rep 非 0，调用方原样回给客户端。
func (m *Manager) dialThroughUpstream(linkID, target string, timeout time.Duration) (net.Conn, byte, error) {
	link, err := m.upstreamRuntime(linkID)
	if err != nil {
		return nil, 0, err
	}
	if link.password == "" {
		return nil, 0, fmt.Errorf("互联通道口令不可用（节点本地密钥可能已变更）")
	}
	if timeout <= 0 {
		timeout = socks5DialTimeout
	}
	peerAddr := link.row.PeerAddr
	conn, err := net.DialTimeout("tcp", peerAddr, timeout)
	if err != nil {
		m.setUpstreamStatus(link, model.ProxyUpstreamError, "连接上游代理节点失败："+err.Error())
		return nil, 0, fmt.Errorf("连接上游代理节点 %s 失败：%w", peerAddr, err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := socks5ClientAuth(conn, link.row.Username, link.password); err != nil {
		_ = conn.Close()
		m.setUpstreamStatus(link, model.ProxyUpstreamError, "SOCKS5 认证失败："+err.Error())
		return nil, 0, fmt.Errorf("上游 SOCKS5 认证失败：%w", err)
	}
	rep, err := socks5ClientConnect(conn, target)
	if err != nil {
		_ = conn.Close()
		m.setUpstreamStatus(link, model.ProxyUpstreamError, "SOCKS5 CONNECT 失败："+err.Error())
		return nil, 0, fmt.Errorf("上游 SOCKS5 CONNECT 失败：%w", err)
	}
	// 握手与 CONNECT 应答都拿到即证明上游通道健康；REP 非 0 只是目标不可达。
	m.markUpstreamOK(link)
	if rep != socks5ReplySucceeded {
		_ = conn.Close()
		return nil, rep, fmt.Errorf("上游拒绝 CONNECT（REP=0x%02x）", rep)
	}
	_ = conn.SetDeadline(time.Time{})
	atomic.AddInt64(&link.activeConns, 1)
	return &upstreamConn{Conn: conn, link: link}, socks5ReplySucceeded, nil
}

// upstreamConn 是经互联通道的字节流：透传字节并累计链路流量与活动连接数。
//
// 方向口径与本节点一致：Write（发往上游）计入 bytesIn，Read（上游发回）
// 计入 bytesOut。
type upstreamConn struct {
	net.Conn
	link *UpstreamLink
	once sync.Once
}

// Read 读取上游数据并累计接收字节。
func (c *upstreamConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		atomic.AddInt64(&c.link.bytesOut, int64(n))
	}
	return n, err
}

// Write 向上游发送数据并累计发送字节。
func (c *upstreamConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		atomic.AddInt64(&c.link.bytesIn, int64(n))
	}
	return n, err
}

// CloseWrite 透传 TCP 半关闭（把写方向关掉，读方向保留）。
func (c *upstreamConn) CloseWrite() error {
	if cw, ok := c.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return nil
}

// Close 关闭连接并从活动连接数里移除（幂等）。
func (c *upstreamConn) Close() error {
	var err error
	c.once.Do(func() {
		atomic.AddInt64(&c.link.activeConns, -1)
		err = c.Conn.Close()
	})
	return err
}
