package forward

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/pkg/model"
)

// controlConn 是一条后门控制隧道。
//
// gorilla/websocket 不允许并发 WriteMessage：open/ready 全部经 sendCh 交给唯一
// 写协程；ping/close 使用 WriteControl（gorilla 允许与其它写方法并发）。
type controlConn struct {
	f      *Forward
	ws     *websocket.Conn
	gen    uint64
	sendCh chan string
	done   chan struct{}

	// peerCipherVer 是后端在 hello 里声明的密文格式能力版本（0 = 旧后端）。
	//
	// 声明走控制隧道（access_key 鉴权），链路上的攻击者无法伪造它——
	// 明文请求头可以被剥掉，放在那里就等于没有声明。
	peerCipherVer int

	closeOnce sync.Once
}

func (c *controlConn) close() {
	c.closeWithCode(websocket.CloseGoingAway, "closed")
}

func (c *controlConn) closeWithCode(code int, reason string) {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.ws.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(code, reason), time.Now().Add(writeWait))
		_ = c.ws.Close()
	})
}

// handleControl 处理控制 WS 接入：鉴权、接管旧连接、hello/ready、读循环与清理。
func (m *Manager) handleControl(c *gin.Context) {
	key := c.Query("key")
	f := m.lookupKey(key)
	if f == nil {
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发无效"})
		return
	}

	f.mu.Lock()
	status := f.row.Status
	closed := f.closed
	f.mu.Unlock()
	if closed || status == model.ProxyForwardClosed {
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发已关闭"})
		return
	}
	if status == model.ProxyForwardBindError {
		c.AbortWithStatusJSON(503, gin.H{"code": 503, "message": "转发监听器未就绪"})
		return
	}

	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	ctrl := &controlConn{
		f:      f,
		ws:     ws,
		sendCh: make(chan string, controlQueue),
		done:   make(chan struct{}),
	}

	// 接管：递增 generation，安装新控制连接，收集旧 generation 的资源。
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		ctrl.closeWithCode(closeForwardClosed, "forward closed")
		return
	}
	f.generation++
	gen := f.generation
	ctrl.gen = gen
	old := f.control
	f.control = ctrl
	var oldGen uint64
	if old != nil {
		oldGen = old.gen
	}
	var oldPending []*pendingClient
	var oldStreams []streamCloser
	if oldGen != 0 {
		for token, p := range f.pending {
			if p.gen == oldGen {
				delete(f.pending, token)
				oldPending = append(oldPending, p)
			}
		}
		for s := range f.streams {
			if gens, ok := s.(controlGenerational); ok && gens.controlGeneration() == oldGen {
				delete(f.streams, s)
				oldStreams = append(oldStreams, s)
			}
		}
	}
	f.row.ConnectedAt = time.Now().Unix()
	rowID := f.row.Id
	listenPort := f.row.ListenPort
	f.mu.Unlock()

	if old != nil {
		old.closeWithCode(closeReplaced, "replaced by newer connection")
	}
	for _, p := range oldPending {
		p.abort("控制连接被新连接取代")
	}
	for _, s := range oldStreams {
		s.close()
	}
	_ = model.MarkProxyForwardConnected(rowID, time.Now().Unix())
	m.log("代理转发", fmt.Sprintf("转发 %s 控制隧道已接入（代次 %d）", rowID, gen))

	go ctrl.writeLoop()
	go ctrl.pingLoop()

	code, reason := ctrl.readLoop(listenPort)
	ctrl.closeWithCode(code, reason)
	f.controlClosed(gen, reason)
}

// writeLoop 是控制 WS 的唯一写协程。
func (c *controlConn) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.sendCh:
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.ws.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
				c.close()
				return
			}
		}
	}
}

// pingLoop 周期性发 ping；pong 由读循环的 PongHandler 续期读超时。
func (c *controlConn) pingLoop() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				c.close()
				return
			}
		}
	}
}

// readLoop 等待 hello，发送 ready，然后处理 error 控制帧。
// 返回建议的关闭码与原因。
func (c *controlConn) readLoop(listenPort int) (int, string) {
	c.ws.SetReadLimit(maxMessageSize)
	_ = c.ws.SetReadDeadline(time.Now().Add(helloWait))

	_, hello, err := c.ws.ReadMessage()
	if err != nil {
		return websocket.CloseNormalClosure, "后门在 hello 前断开"
	}
	// 后端在 hello 里声明密文格式能力：hello|proxyv1|<能力版本>。
	//
	// 声明走控制隧道（由 access_key 鉴权），链路上的攻击者无法伪造它。
	// 旧后端不带第三段（版本视为 0）——节点按旧格式与其互通。
	helloText := string(hello)
	peerCipherVer := 0
	if strings.HasPrefix(helloText, "hello|proxyv1") {
		rest := strings.TrimPrefix(helloText, "hello|proxyv1")
		if rest != "" {
			if !strings.HasPrefix(rest, "|") {
				return closeProtocol, "协议版本不匹配"
			}
			peerCipherVer, _ = strconv.Atoi(strings.TrimPrefix(rest, "|"))
		}
	} else {
		return closeProtocol, "协议版本不匹配"
	}
	c.peerCipherVer = peerCipherVer

	_ = c.ws.SetReadDeadline(time.Now().Add(pongWait))
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(pongWait))
	})
	select {
	case c.sendCh <- "ready|" + c.f.row.Id + "|" + strconv.Itoa(listenPort) + "|" + strconv.Itoa(ProxyCipherVersion):
	case <-c.done:
		return closeProtocol, "控制连接已关闭"
	default:
		return closeProtocol, "控制写队列已满"
	}

	for {
		_, msg, err := c.ws.ReadMessage()
		if err != nil {
			return websocket.CloseNormalClosure, "后门控制连接断开"
		}
		text := string(msg)
		if strings.HasPrefix(text, "cipher|") {
			// 后端的能力声明帧：走控制隧道（access_key 鉴权），链路上的
			// 攻击者无法伪造它，也就无法谎称对端不支持认证加密格式。
			if v, err := strconv.Atoi(strings.TrimPrefix(text, "cipher|")); err == nil {
				c.peerCipherVer = v
			}
			continue
		}
		if strings.HasPrefix(text, "error|") {
			parts := strings.SplitN(text, "|", 3)
			if len(parts) == 3 {
				c.f.handleStreamError(c.gen, parts[1], parts[2])
			}
		}
	}
}

// handleStreamError 处理后门上报的目标拨号失败：关闭等待中的外部连接并记录原因。
//
// SOCKS5 pending 不在这里关闭连接：它由 SOCKS5 处理协程负责回失败应答
// （REP=0x05）后再关闭，这里只投递原因把它唤醒。
func (f *Forward) handleStreamError(gen uint64, token, msg string) {
	f.mu.Lock()
	p := f.pending[token]
	record := false
	if p != nil && p.gen == gen && !f.closed {
		delete(f.pending, token)
		f.row.LastError = msg
		record = true
	} else {
		p = nil
	}
	id := f.row.Id
	f.mu.Unlock()
	if p != nil {
		p.abort(msg)
	}
	if record {
		// 只更新 last_error，绝不改状态：关闭/删除可能与本错误并发发生。
		_ = model.SetProxyForwardLastError(id, msg)
		f.mgr.log("代理转发", fmt.Sprintf("转发 %s 的目标不可达：%s", id, msg))
	}
}

// controlClosed 清理某代控制连接：当前连接置空、本代 pending/stream 全部关闭。
func (f *Forward) controlClosed(gen uint64, reason string) {
	f.mu.Lock()
	isCurrent := f.control != nil && f.control.gen == gen
	if isCurrent {
		f.control = nil
	}
	var pending []*pendingClient
	for token, p := range f.pending {
		if p.gen == gen {
			delete(f.pending, token)
			pending = append(pending, p)
		}
	}
	var streams []streamCloser
	for s := range f.streams {
		if gens, ok := s.(controlGenerational); ok && gens.controlGeneration() == gen {
			delete(f.streams, s)
			streams = append(streams, s)
		}
	}
	id := f.row.Id
	f.mu.Unlock()

	for _, p := range pending {
		p.abort("控制连接断开")
	}
	for _, s := range streams {
		s.close()
	}
	if isCurrent {
		_ = model.MarkProxyForwardDisconnected(id, time.Now().Unix())
		f.mgr.log("代理转发", fmt.Sprintf("转发 %s 控制隧道断开：%s", id, reason))
	}
}
