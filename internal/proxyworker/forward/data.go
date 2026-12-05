package forward

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/pkg/crypto"

	"xuantong/pkg/model"
)

// streamCloser 是转发内一条活动数据流的公共接口。
//
// 后门数据 WS 流（stream）与代理节点直连/经上游链路的中转流（directStream）
// 都实现它：统一登记在 Forward.streams 里，参与并发上限、流量统计与关闭清理。
type streamCloser interface {
	close()
}

// controlGenerational 是绑定后门控制连接代次的数据流。
//
// 控制连接被新连接取代时只清理旧代次的后门数据流；直连/上游流转发没有
// 控制连接，不参与代次清理。
type controlGenerational interface {
	controlGeneration() uint64
}

// stream 是一条外部 TCP 连接与后门数据 WebSocket 的配对。
type stream struct {
	f     *Forward
	ws    *websocket.Conn
	conn  net.Conn
	gen   uint64
	token string
	key   string // 本 stream 的 AES 密钥
	// cipherVer 是本 stream 协商出的密文格式版本（0 = 旧格式）。
	cipherVer int

	mu        sync.Mutex
	readDone  bool
	writeDone bool
	closed    bool
	done      chan struct{}
	closeOnce sync.Once
}

// handleData 处理数据 WS：校验 key + 一次性 stream token，与等待中的外部 TCP 配对。
//
// SOCKS5 pending 的配对只「登记 + 通知」，不在这里开始泵：SOCKS5 处理协程还要先
// 给客户端补成功应答，目标数据绝不能抢在应答之前写进客户端连接。
func (m *Manager) handleData(c *gin.Context) {
	key := c.Query("key")
	token := c.Query("stream")
	f := m.lookupKey(key)
	if f == nil {
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发无效"})
		return
	}

	f.mu.Lock()
	status := f.row.Status
	closed := f.closed
	p := f.pending[token]
	if closed || status == model.ProxyForwardClosed {
		f.mu.Unlock()
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "转发已关闭"})
		return
	}
	if status == model.ProxyForwardBindError {
		f.mu.Unlock()
		c.AbortWithStatusJSON(503, gin.H{"code": 503, "message": "转发监听器未就绪"})
		return
	}
	if p == nil || p.gen != f.generation || f.control == nil || len(f.streams) >= m.cfg.MaxStreams {
		f.mu.Unlock()
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "stream 无效"})
		return
	}
	delete(f.pending, token)
	gen := p.gen
	streamKey := p.streamKey
	// AAD 的内容标识用**节点自己生成的** stream token（pending 的键），
	// 不是客户端在 query 里回传的：后者是客户端可控的，攻击者可以传任意
	// 值，让 AAD 绑定失去意义。
	streamToken := token
	// 后端在 hello 里声明的密文格式能力（经控制隧道，攻击者无法伪造）。
	peerCipherVer := 0
	if f.control != nil {
		peerCipherVer = f.control.peerCipherVer
	}
	f.mu.Unlock()

	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		p.abort("数据通道升级失败")
		return
	}
	ws.SetReadLimit(maxMessageSize)

	// 帧密钥是本 stream 铸发时经控制帧下发给后端的那一把。
	raw, decErr := hex.DecodeString(streamKey)
	if decErr != nil || len(raw) != 16 {
		_ = ws.Close()
		p.abort("数据通道帧密钥非法")
		return
	}

	s := &stream{
		f:     f,
		ws:    ws,
		conn:  p.conn,
		gen:   gen,
		token: streamToken,
		key:   string(raw),
		// 密文格式按后端在 hello 里声明的能力协商：双方都支持才用
		// 认证加密格式，存量后端（未声明）仍走旧格式。
		cipherVer: negotiatedCipherVer(peerCipherVer),
		done:      make(chan struct{}),
	}

	f.mu.Lock()
	if f.closed || f.control == nil || f.generation != gen {
		f.mu.Unlock()
		_ = ws.Close()
		p.abort("控制连接代次已变化")
		return
	}
	f.streams[s] = struct{}{}
	f.mu.Unlock()

	if p.socks5 {
		// 交给 SOCKS5 处理协程：它补发成功应答后调用 start()。
		select {
		case p.ready <- s:
		default:
			s.close()
		}
		return
	}
	// 节点自探测：数据通道配对成功即目标可达。
	notifyProbe(p.probe, nil)
	s.start()
}

// start 启动数据流的三条协程（ping 保活 + 双向泵）。
//
// 固定转发在配对成功后立即调用；SOCKS5 转发要等成功应答写给客户端之后再调用。
func (s *stream) start() {
	go s.pingLoop()
	go s.pumpTCP()
	go s.pumpWS()
}

// controlGeneration 返回本流绑定的控制连接代次。
func (s *stream) controlGeneration() uint64 { return s.gen }

// pingLoop 周期性给数据 WS 发 ping；后门据此续期读超时并检测半开连接。
func (s *stream) pingLoop() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			if err := s.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				s.close()
				return
			}
		}
	}
}

// pumpTCP 单向泵：外部 TCP -> AES 文本帧 -> 数据 WS。
// TCP EOF 时发送 fin 哨兵并保留反向通道；非 EOF 错误关闭整个 stream。
func (s *stream) pumpTCP() {
	buf := make([]byte, frameChunk)
	for {
		n, err := s.conn.Read(buf)
		if n > 0 {
			// 节点发出的数据：AAD 方向为 rsp。
			frame := encryptFrame(buf[:n], s.key, s.cipherVer, s.token, crypto.CipherAADDirectionResponse)
			_ = s.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if werr := s.ws.WriteMessage(websocket.TextMessage, []byte(frame)); werr != nil {
				s.close()
				return
			}
			atomic.AddInt64(&s.f.bytesIn, int64(n))
		}
		if err != nil {
			if err == io.EOF {
				_ = s.ws.SetWriteDeadline(time.Now().Add(writeWait))
				_ = s.ws.WriteMessage(websocket.TextMessage, []byte(finFrame))
				s.markReadDone()
				return
			}
			s.close()
			return
		}
	}
}

// pumpWS 单向泵：数据 WS 解密 -> 外部 TCP。收到 fin 时对外部 TCP CloseWrite。
func (s *stream) pumpWS() {
	for {
		_, msg, err := s.ws.ReadMessage()
		if err != nil {
			s.close()
			return
		}
		if string(msg) == finFrame {
			if tc, ok := s.conn.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
			s.markWriteDone()
			continue
		}
		// 后端发来的数据：AAD 方向为 req。
		plain, ok := decryptFrame(string(msg), s.key, s.cipherVer, s.token, crypto.CipherAADDirectionRequest)
		if !ok {
			s.close()
			return
		}
		_ = s.conn.SetWriteDeadline(time.Now().Add(writeWait))
		if _, err := s.conn.Write(plain); err != nil {
			s.close()
			return
		}
		atomic.AddInt64(&s.f.bytesOut, int64(len(plain)))
	}
}

func (s *stream) markReadDone() {
	s.mu.Lock()
	s.readDone = true
	both := s.readDone && s.writeDone
	s.mu.Unlock()
	if both {
		s.close()
		return
	}
	time.AfterFunc(lingeringPeriod, s.close)
}

func (s *stream) markWriteDone() {
	s.mu.Lock()
	s.writeDone = true
	both := s.readDone && s.writeDone
	s.mu.Unlock()
	if both {
		s.close()
		return
	}
	time.AfterFunc(lingeringPeriod, s.close)
}

// close 幂等关闭数据 WS 与外部 TCP，并从转发统计中移除。
func (s *stream) close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.done)
		_ = s.ws.Close()
		_ = s.conn.Close()
		s.f.removeStream(s)
		s.f.mgr.log("代理转发", fmt.Sprintf("转发 %s 的 stream 已结束", s.f.row.Id))
	})
}
