package lateral

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/internal/httpworker/localcfg"
	"xuantong/pkg/model"
	sdklateral "xuantong/sdk/lateral"
)

// 数据面中转相关的固定口径。
const (
	// relayDialTimeout 是 OPEN(connect) 时监听器节点代拨目标的超时。
	relayDialTimeout = 10 * time.Second
	// relayLogPath 是数据面中转与多级中继的系统日志路径。
	relayLogPath = "/httpworker/lateral/relay"
)

// session 是一条已建立链路会话（ws 中继形态与 OPEN(relay) stream 形态共用）。
type session struct {
	link   *sdklateral.Link
	srv    *http.Server
	ln     *streamListener
	linkID string
	// active 是当前占用中的中转 stream 数（OPEN(connect) + OPEN(relay)），
	// 上限取 lateral.max_streams。
	active atomic.Int32
}

func (m *Manager) hasSession(linkID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.sessions[linkID]
	return ok
}

// sessionCount 返回进程内活跃链路会话数（用于 max_links 复核）。
func (m *Manager) sessionCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

func (m *Manager) closeSession(linkID string, code uint16, reason string) {
	m.mu.Lock()
	s := m.sessions[linkID]
	delete(m.sessions, linkID)
	m.mu.Unlock()
	if s == nil {
		return
	}
	if s.link != nil {
		_ = s.link.CloseWithCode(code, reason)
	}
	if s.srv != nil {
		_ = s.srv.Close()
	}
}

// Close 关闭全部中继会话。
func (m *Manager) Close() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.closeSession(id, 11, "shutting down")
	}
}

// RelayHandler 返回中继 WebSocket 端点。
func (m *Manager) RelayHandler() http.Handler {
	up := websocket.Upgrader{
		ReadBufferSize:  32 << 10,
		WriteBufferSize: 32 << 10,
		CheckOrigin:     func(*http.Request) bool { return true },
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		linkID := strings.TrimSpace(r.URL.Query().Get("link"))
		edgeID := strings.TrimSpace(r.Header.Get("X-XT-Edge-Id"))
		relayKey := strings.TrimSpace(r.Header.Get("X-XT-Relay-Key"))
		row, err := m.Get(linkID)
		if err != nil || relayKey == "" || edgeID == "" || row.ParentHostId != edgeID {
			http.NotFound(w, r)
			return
		}
		want, err := m.relayKey(linkID)
		if err != nil || !equalHex(want, relayKey) {
			http.NotFound(w, r)
			return
		}
		switch row.State {
		case statePending, stateOffline, stateActive:
		default:
			http.NotFound(w, r)
			return
		}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		mt, hello, err := conn.ReadMessage()
		if err != nil || mt != websocket.TextMessage || !strings.HasPrefix(string(hello), "hello|xtlateral-relay/v1|") {
			_ = conn.Close()
			return
		}
		parts := strings.SplitN(string(hello), "|", 4)
		if len(parts) != 4 || parts[2] != linkID || parts[3] != edgeID {
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(4003, "link/edge mismatch"), time.Now().Add(time.Second))
			_ = conn.Close()
			return
		}
		if err := conn.WriteMessage(websocket.TextMessage, []byte("ready|"+linkID)); err != nil {
			_ = conn.Close()
			return
		}
		_ = conn.SetReadDeadline(time.Time{})
		_ = conn.SetWriteDeadline(time.Time{})
		ws := &wsConn{conn: conn}
		if err := m.attachRelay(ws, linkID, edgeID); err != nil {
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()), time.Now().Add(time.Second))
			_ = conn.Close()
		}
	})
}

// attachRelay 处理 ws 形态的中继：校验父级后建立链路会话。
func (m *Manager) attachRelay(conn net.Conn, linkID, edgeID string) error {
	row, err := m.Get(linkID)
	if err != nil {
		return err
	}
	if row.ParentHostId != edgeID {
		return errors.New("中继父级不匹配")
	}
	if err := m.attachSession(linkID, conn); err != nil {
		return err
	}
	return nil
}

// attachRelayStream 以一条 OPEN(relay) stream（的多级中继字节流）为传输，
// 为子链路起一个新的链路会话。语义与 attachRelay 完全一致：
//
//   - 以该字节流完成 xt-lateral/v1 握手（子链路叶子是发起方）；
//   - 把控制面 stream 还原成 net.Conn 交给既有控制面 HTTP handler；
//   - 落台账状态（active → offline）、同一 link 的新会话接管旧会话（superseded）。
//
// OPEN(relay) 的处理器必须尽快返回（OPEN_OK 只能在处理器返回后发送），
// 因此本方法由处理器所在的 goroutine 异步执行；握手失败只关闭该中继流，
// 不影响父链路。
func (m *Manager) attachRelayStream(linkID string, stream net.Conn) error {
	return m.attachSession(linkID, stream)
}

// attachSession 在给定字节流上建立一条链路会话（ws 中继与 OPEN(relay)
// stream 形态共用）。成功返回后会话已注册进 m.sessions 并开始服务控制面。
func (m *Manager) attachSession(linkID string, conn net.Conn) error {
	row, err := m.Get(linkID)
	if err != nil {
		return err
	}
	linkKey, err := m.linkKey(linkID)
	if err != nil {
		return err
	}
	// 同一 link 出现新中继时关闭旧会话并接受新连接（4006 superseded 语义）。
	m.closeSession(linkID, 3, "superseded")

	// 先完成链路握手，再把 stream 交给控制面 handler。
	l, err := sdklateral.NewServer(conn, sdklateral.Config{
		LinkID:         linkID,
		LinkKey:        linkKey,
		Transport:      row.Transport,
		Direction:      row.Direction,
		ConnectTimeout: 15 * time.Second,
		MaxFrameBytes:  64 << 10,
	})
	if err != nil {
		return err
	}
	s := &session{link: l, linkID: linkID}
	ln := &streamListener{link: l, linkID: linkID, tlsConfig: m.opts.TLSConfig}
	s.ln = ln
	s.srv = &http.Server{
		Handler: m.opts.Control,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if lc, ok := c.(interface{ LinkID() string }); ok {
				return WithLinkID(ctx, lc.LinkID())
			}
			return ctx
		},
	}
	// 叶子数据面中转与多级中继处理器：只能在会话建立后设置（处理器绑定本会话）。
	l.SetConnectHandler(m.connectHandler(s))
	l.SetRelayHandler(m.relayHandler(s))

	m.mu.Lock()
	m.sessions[linkID] = s
	m.mu.Unlock()

	now := time.Now().Unix()
	_ = m.opts.DB.Model(&model.LateralLink{}).Where("link_id=?", linkID).
		Updates(map[string]any{"state": stateActive, "updated_at": now, "last_error": ""}).Error

	go func() {
		_ = s.srv.Serve(s.ln)
		m.mu.Lock()
		cur := m.sessions[linkID] == s
		if cur {
			delete(m.sessions, linkID)
		}
		m.mu.Unlock()
		_ = l.Close()
		if !cur {
			return
		}
		// 操作员撤销时台账已是 closed，不再覆盖。
		var latest model.LateralLink
		if err := m.opts.DB.Where("link_id=?", linkID).First(&latest).Error; err == nil && latest.State != stateClosed && latest.State != stateExpired {
			_ = m.opts.DB.Model(&model.LateralLink{}).Where("link_id=?", linkID).
				Updates(map[string]any{"state": stateOffline, "updated_at": time.Now().Unix()}).Error
		}
	}()
	return nil
}

// connectHandler 返回 OPEN(connect) 处理器：按 lateral.relay 配置决定是否
// 代拨目标。默认关闭且白名单为空时一律拒绝，不提供任意 CONNECT/SOCKS/UDP。
func (m *Manager) connectHandler(s *session) func(target string) (io.ReadWriteCloser, error) {
	return func(target string) (io.ReadWriteCloser, error) {
		target = strings.TrimSpace(target)
		if !m.opts.Relay.Enabled {
			return nil, errors.New("节点未启用数据面中转")
		}
		if !localcfg.MatchRelayAllow(m.relayRules, target) {
			m.logf(relayLogPath, "拒绝数据面中转（目标不在白名单）："+target)
			return nil, fmt.Errorf("目标 %s 不在 lateral.relay.allow 白名单", target)
		}
		if s.active.Add(1) > int32(m.opts.Relay.MaxStreams) {
			s.active.Add(-1)
			m.logf(relayLogPath, "拒绝数据面中转：并发 stream 已达上限")
			return nil, fmt.Errorf("并发中转 stream 已达上限 %d", m.opts.Relay.MaxStreams)
		}
		conn, err := net.DialTimeout("tcp", target, relayDialTimeout)
		if err != nil {
			s.active.Add(-1)
			m.logf(relayLogPath, "数据面中转拨号失败："+err.Error())
			return nil, fmt.Errorf("拨号 %s 失败：%v", target, err)
		}
		return &relayConn{
			conn: conn, session: s, target: target,
			maxBytes: m.opts.Relay.MaxBytesPerStream, logf: m.logf,
		}, nil
	}
}

// relayHandler 返回 OPEN(relay) 处理器：把对端交给当前链路的那条 stream
// 当作子链路的中继通道，在监听器侧为子链路起一个新的链路会话。
//
// parent 是当前链路的会话——校验「子链路必须是本链路的下级」必须站在
// 当前链路视角，不能只看全局台账。
func (m *Manager) relayHandler(parent *session) func(linkID string) (io.ReadWriteCloser, error) {
	return func(linkID string) (io.ReadWriteCloser, error) {
		return m.openRelayStream(parent, linkID)
	}
}

// openRelayStream 校验并预留一条多级中继 stream。
//
// 返回的连接由 SDK dispatch 与中继 stream 对接；其 Close 释放本会话的并发
// stream 额度。子链路会话在独立 goroutine 中起，避免握手阻塞 OPEN 应答。
func (m *Manager) openRelayStream(parent *session, childLinkID string) (io.ReadWriteCloser, error) {
	childLinkID = strings.ToLower(strings.TrimSpace(childLinkID))
	if childLinkID == "" {
		return nil, errors.New("中继目标 link_id 为空")
	}
	if childLinkID == parent.linkID {
		return nil, errors.New("不能把链路中继给它自己")
	}
	parentRow, err := m.Get(parent.linkID)
	if err != nil {
		return nil, errors.New("当前链路台账不存在")
	}
	childRow, err := m.Get(childLinkID)
	if err != nil {
		return nil, fmt.Errorf("子链路 %s 不存在", childLinkID)
	}
	// 子链路的父级主机必须是当前链路接入的那台内网叶子主机（多级：
	// L2 的父级是 L1 叶子，也就是当前链路 L1 的 child_host_id）。
	if parentRow.ChildHostId == "" || !strings.EqualFold(childRow.ParentHostId, parentRow.ChildHostId) {
		m.logf(relayLogPath, "拒绝多级中继：子链路 "+childLinkID+" 不属于当前链路 "+parent.linkID)
		return nil, errors.New("子链路不属于当前链路（父级不匹配）")
	}
	switch childRow.State {
	case statePending, stateOffline, stateActive:
	default:
		return nil, fmt.Errorf("子链路状态 %s 不能接入中继", childRow.State)
	}
	if m.sessionCount() >= m.opts.MaxLinks {
		m.logf(relayLogPath, "拒绝多级中继：活跃链路数已达上限")
		return nil, fmt.Errorf("活跃链路数已达上限 %d", m.opts.MaxLinks)
	}
	if parent.active.Add(1) > int32(m.opts.MaxStreams) {
		parent.active.Add(-1)
		m.logf(relayLogPath, "拒绝多级中继：并发 stream 已达上限")
		return nil, fmt.Errorf("并发中继 stream 已达上限 %d", m.opts.MaxStreams)
	}
	// 用一条管道把「本 stream 的字节」交给子链路解析器：SDK dispatch 负责
	// 在中继 stream 与管道之间搬字节，attachRelayStream 在另一端跑握手。
	pr, pw := net.Pipe()
	go func() {
		if err := m.attachRelayStream(childLinkID, pr); err != nil {
			m.logf(relayLogPath, "子链路 "+childLinkID+" 经中继建立失败："+err.Error())
			_ = pr.Close()
		}
	}()
	return &relayConn{conn: pw, session: parent, target: "relay:" + childLinkID, logf: m.logf}, nil
}

// relayConn 是 OPEN(connect)/OPEN(relay) 处理器交给链路的连接包装：
//
//   - Close 释放父会话的并发 stream 额度，保证每个 OPEN 只释放一次；
//   - maxBytes>0 时累计双向字节数，超限关闭底层连接并记一条系统日志
//     （数据面单流字节上限；多级中继流不设字节上限）。
type relayConn struct {
	conn      io.ReadWriteCloser
	session   *session
	target    string
	maxBytes  int64
	used      atomic.Int64
	closeOnce sync.Once
	closeErr  error
	limitOnce sync.Once
	logf      func(path, msg string)
}

func (c *relayConn) Read(p []byte) (int, error) {
	n, err := c.conn.Read(p)
	c.countBytes(n)
	return n, err
}

func (c *relayConn) Write(p []byte) (int, error) {
	n, err := c.conn.Write(p)
	c.countBytes(n)
	return n, err
}

func (c *relayConn) countBytes(n int) {
	if n <= 0 || c.maxBytes <= 0 {
		return
	}
	if c.used.Add(int64(n)) <= c.maxBytes {
		return
	}
	c.limitOnce.Do(func() {
		if c.logf != nil {
			c.logf(relayLogPath, fmt.Sprintf("中转 stream %s 超过单流字节上限 %d，已关闭", c.target, c.maxBytes))
		}
		_ = c.conn.Close()
	})
}

func (c *relayConn) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.conn.Close()
		if c.session != nil {
			c.session.active.Add(-1)
		}
	})
	return c.closeErr
}

func equalHex(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(a)), []byte(strings.ToLower(b))) == 1
}

// streamListener 把链路的控制面 stream 还原成 net.Listener。
//
// OPEN(connect)/OPEN(relay) 的 stream 由 SDK dispatch 的处理器直接接管
// （见 sdk/lateral 的 SetConnectHandler/SetRelayHandler），不会进入 accept
// 队列；这里只兜底：万一收到非控制流就关闭它，绝不交给 HTTP 控制面。
type streamListener struct {
	link      *sdklateral.Link
	linkID    string
	tlsConfig *tls.Config
}

func (l *streamListener) Accept() (net.Conn, error) {
	for {
		s, err := l.link.AcceptStream()
		if err != nil {
			return nil, err
		}
		if s.Purpose() != sdklateral.PurposeControl {
			_ = s.Close()
			continue
		}
		var c net.Conn = s
		if l.tlsConfig != nil {
			c = tls.Server(c, l.tlsConfig)
		}
		return &linkConn{Conn: c, linkID: l.linkID}, nil
	}
}

func (l *streamListener) Close() error   { return l.link.Close() }
func (l *streamListener) Addr() net.Addr { return lateralAddr("lateral") }

type linkConn struct {
	net.Conn
	linkID string
}

func (c *linkConn) LinkID() string { return c.linkID }

type lateralAddr string

func (a lateralAddr) Network() string { return "lateral" }
func (a lateralAddr) String() string  { return string(a) }

// wsConn 把 gorilla WebSocket 变成 net.Conn（二进制帧承载链路字节）。
type wsConn struct {
	conn *websocket.Conn
	rd   io.Reader
	mu   sync.Mutex
}

func (c *wsConn) Read(p []byte) (int, error) {
	for {
		if c.rd == nil {
			t, r, err := c.conn.NextReader()
			if err != nil {
				return 0, err
			}
			if t != websocket.BinaryMessage {
				return 0, fmt.Errorf("中继只接受二进制帧")
			}
			c.rd = r
		}
		n, err := c.rd.Read(p)
		if err == io.EOF {
			c.rd = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (c *wsConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.conn.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *wsConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.Close()
}

func (c *wsConn) LocalAddr() net.Addr  { return c.conn.LocalAddr() }
func (c *wsConn) RemoteAddr() net.Addr { return c.conn.RemoteAddr() }

func (c *wsConn) SetDeadline(t time.Time) error {
	_ = c.conn.SetReadDeadline(t)
	_ = c.conn.SetWriteDeadline(t)
	return nil
}

func (c *wsConn) SetReadDeadline(t time.Time) error  { return c.conn.SetReadDeadline(t) }
func (c *wsConn) SetWriteDeadline(t time.Time) error { return c.conn.SetWriteDeadline(t) }
