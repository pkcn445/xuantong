// Package termrelay 实现 AI 终端中转：master 作为「又一个操作员客户端」直连
// pty / nc 节点的终端 WebSocket 端点，把终端会话变成 MCP 工具能驱动的对象。
//
// 为什么 AI 路径的字节流要经过 master：AI 是纯 HTTP 的 JSON-RPC 客户端，
// 持不住 WebSocket，也没有 xterm。浏览器路径不受影响——浏览器仍直连节点，
// 字节流不经 master。
//
// 凭证处理：操作员 token 只存在于 Relay 对象内存里，不落库、不进执行日志、
// 不进审批记录、不回给调用方。relay_id 只是 master 内部对象的句柄，调用方
// 还必须持有发起该中转的那把 MCP key 才能使用它。
package termrelay

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/sdk/util"
)

// Kind 是中转承载的终端类型。
type Kind string

const (
	// KindPTY 是超级终端（pty_worker 承载）。
	KindPTY Kind = "pty"
	// KindNC 是 NC 反弹终端（nc_worker 承载）。
	KindNC Kind = "nc"
)

// 中转的规模与时限参数。
const (
	// maxRingBytes 是单条中转保留的输出缓冲上限（256 KiB）。
	maxRingBytes = 256 << 10
	// dialTimeout 是终端 WebSocket 握手超时。
	dialTimeout = 10 * time.Second
	// dialRetryDelay 是握手失败后的重试间隔。
	dialRetryDelay = 300 * time.Millisecond
	// writeWait 是单次写入超时。
	writeWait = 10 * time.Second
	// pollInterval 是采集输出时的轮询间隔。
	pollInterval = 40 * time.Millisecond
	// exitGrace 是关闭前等待 "exit" 送达节点的时间。
	exitGrace = 50 * time.Millisecond

	// defaultWaitMs 是采集窗口的缺省时长。
	defaultWaitMs = 3000
	// maxWaitMs 是采集窗口的上限（60 秒）。
	maxWaitMs = 60000
	// defaultMaxBytes 是单次返回的输出上限。
	defaultMaxBytes = 64 << 10
	// maxMaxBytes 是单次返回的输出上限（256 KiB，与缓冲同量级）。
	maxMaxBytes = 256 << 10
)

// Meta 是中转会话的归属与展示信息。
type Meta struct {
	Kind     Kind
	KeyID    string
	Username string
	HostID   string
	NodeName string
	// SessionID 是节点侧的会话标识（pty 侧用于回收会话），不上线路径。
	SessionID string
	// OnClose 是关闭时的回收回调（best-effort）：pty 侧据此通知节点释放会话。
	OnClose func()
}

// Info 是中转会话的对外视图（不含凭证与终端地址）。
type Info struct {
	RelayID   string `json:"relay_id"`
	Kind      string `json:"kind"`
	HostID    string `json:"host_id"`
	NodeName  string `json:"node_name"`
	CreatedAt int64  `json:"created_at"`
	LastUsed  int64  `json:"last_used_at"`
	OutputLen int64  `json:"output_bytes"`
	Closed    bool   `json:"closed"`
}

// Relay 是一条中转会话：master 持操作员侧 WebSocket 连接，读到的输出进环形
// 缓冲，写入走文本帧。
type Relay struct {
	ID   string
	Kind Kind
	Meta Meta

	conn *websocket.Conn
	ring *ringBuffer

	// opMu 串行化同一中转上的读写：并发 exec 的输出不交错，游标也不被两个
	// 消费者同时推进。
	opMu sync.Mutex
	// writeMu 串行化 WebSocket 写。
	writeMu sync.Mutex

	stateMu  sync.Mutex
	cursor   int64
	closed   bool
	created  time.Time
	lastUsed time.Time

	// seq 是登记序号（由 Manager 分配），列表按它排序。
	seq int64

	closeOnce sync.Once
}

// Dial 建立中转连接：按操作员侧协议拨号（?type=c&key=<token>）。
//
// 握手失败会重试一次：节点重启、连接瞬断这类抖动不该让一次调用直接失败。
// 凭证被节点拒绝（401）与握手失败是两种情况——重试不会把坏凭证变成好凭证，
// 重试只是给瞬断一次机会。
func Dial(meta Meta, wsAddr, token string) (*Relay, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(dialRetryDelay)
		}
		r, err := dialOnce(meta, wsAddr, token)
		if err == nil {
			return r, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// dialOnce 拨号一次并建立中转。
func dialOnce(meta Meta, wsAddr, token string) (*Relay, error) {
	addr := strings.TrimSpace(wsAddr)
	secret := strings.TrimSpace(token)
	if addr == "" || secret == "" {
		return nil, fmt.Errorf("终端地址或会话凭证不完整")
	}
	u, err := url.Parse(addr)
	if err != nil {
		return nil, fmt.Errorf("终端地址不合法：%v", err)
	}
	q := u.Query()
	q.Set("type", "c")
	q.Set("key", secret)
	u.RawQuery = q.Encode()

	dialer := &websocket.Dialer{HandshakeTimeout: dialTimeout}
	conn, resp, err := dialer.Dial(u.String(), nil)
	if err != nil {
		if resp != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("终端连接被拒绝（HTTP %d）：会话凭证无效或已过期", resp.StatusCode)
		}
		return nil, fmt.Errorf("终端连接失败：%v", err)
	}

	now := time.Now()
	r := &Relay{
		ID:       util.CreateUUID(),
		Kind:     meta.Kind,
		Meta:     meta,
		conn:     conn,
		ring:     newRingBuffer(),
		created:  now,
		lastUsed: now,
	}
	go r.readLoop()
	return r, nil
}

// readLoop 持续读取终端输出进环形缓冲。
func (r *Relay) readLoop() {
	defer r.markClosed()
	for {
		_, msg, err := r.conn.ReadMessage()
		if err != nil {
			return
		}
		r.ring.Write(msg)
	}
}

// Write 向终端写入一段输入（文本帧）。
func (r *Relay) Write(text string) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if r.isClosed() {
		return fmt.Errorf("中转已关闭")
	}
	_ = r.conn.SetWriteDeadline(time.Now().Add(writeWait))
	if err := r.conn.WriteMessage(websocket.TextMessage, []byte(text)); err != nil {
		r.markClosed()
		return fmt.Errorf("写入终端失败：%v", err)
	}
	r.touch()
	return nil
}

// Exec 在终端里执行一条命令：写入命令并回车，采集窗口内产生的新输出。
//
// 返回的是「尚未读取的输出 + 本次命令在窗口内产生的新输出」；窗口结束后才
// 到达的输出留在缓冲里，由后续 read 取走。同一中转上的 exec 串行执行。
func (r *Relay) Exec(command string, waitMs, maxBytes int) (string, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()

	cmd := strings.TrimRight(command, "\r\n")
	if strings.TrimSpace(cmd) == "" {
		return "", fmt.Errorf("命令不能为空")
	}
	if r.isClosed() {
		return "", fmt.Errorf("中转已关闭")
	}
	mark := r.ring.Total()
	// 终端回车统一用 \r：Windows 后门按单独/行尾的 \r 判定回车，Unix 终端的
	// ICRNL 也会把 \r 映射成换行。用 \n 在 Windows 上只会回显、不执行。
	if err := r.Write(cmd + "\r"); err != nil {
		return "", err
	}

	deadline := time.Now().Add(clampWait(waitMs))
	for r.ring.Total() <= mark {
		if r.isClosed() || time.Now().After(deadline) {
			break
		}
		time.Sleep(pollInterval)
	}
	return r.take(maxBytes)
}

// Read 只采集输出，不写入终端。
func (r *Relay) Read(waitMs, maxBytes int) (string, error) {
	r.opMu.Lock()
	defer r.opMu.Unlock()

	deadline := time.Now().Add(clampWait(waitMs))
	for {
		out, _, _ := r.peek()
		if len(out) > 0 {
			return r.take(maxBytes)
		}
		if r.isClosed() || time.Now().After(deadline) {
			break
		}
		time.Sleep(pollInterval)
	}
	return "", nil
}

// peek 取当前可读输出（不推进游标）。
func (r *Relay) peek() ([]byte, int64, int64) {
	from := r.cursorValue()
	data, start, end := r.ring.Since(from)
	return data, start, end
}

// take 取走当前可读输出并推进游标。
func (r *Relay) take(maxBytes int) (string, error) {
	data, start, end := r.peek()
	if len(data) == 0 {
		return "", nil
	}
	if maxBytes > 0 && len(data) > maxBytes {
		data = data[:maxBytes]
		end = start + int64(len(data))
	}
	r.advance(end)
	return string(data), nil
}

// Close 关闭中转：pty 侧先发 "exit"，再断开连接；nc 侧直接断开（释放占用）。
//
// 关闭是幂等的，并会触发 Meta.OnClose 回收节点侧的会话。
func (r *Relay) Close() error {
	r.closeOnce.Do(func() {
		if r.Kind == KindPTY && !r.isClosed() {
			r.writeRaw("exit")
			time.Sleep(exitGrace)
		}
		_ = r.conn.Close()
		r.markClosed()
		if r.Meta.OnClose != nil {
			r.Meta.OnClose()
		}
	})
	return nil
}

// writeRaw 写一帧原始文本（不做关闭检查，关闭流程自身要用）。
func (r *Relay) writeRaw(text string) {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	_ = r.conn.SetWriteDeadline(time.Now().Add(writeWait))
	_ = r.conn.WriteMessage(websocket.TextMessage, []byte(text))
}

// Closed 报告中转是否已关闭。
func (r *Relay) Closed() bool { return r.isClosed() }

// Info 返回中转的对外视图。
func (r *Relay) Info() Info {
	r.stateMu.Lock()
	created, last := r.created, r.lastUsed
	closed := r.closed
	r.stateMu.Unlock()
	return Info{
		RelayID:   r.ID,
		Kind:      string(r.Kind),
		HostID:    r.Meta.HostID,
		NodeName:  r.Meta.NodeName,
		CreatedAt: created.Unix(),
		LastUsed:  last.Unix(),
		OutputLen: r.ring.Total(),
		Closed:    closed,
	}
}

// markClosed 标记中转关闭（幂等）。
func (r *Relay) markClosed() {
	r.stateMu.Lock()
	r.closed = true
	r.stateMu.Unlock()
}

func (r *Relay) isClosed() bool {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.closed
}

// touch 刷新最近使用时间（空闲回收依据）。
func (r *Relay) touch() {
	r.stateMu.Lock()
	r.lastUsed = time.Now()
	r.stateMu.Unlock()
}

// LastUsed 返回最近使用时间。
func (r *Relay) LastUsed() time.Time {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.lastUsed
}

// cursorValue 返回当前读取游标。
func (r *Relay) cursorValue() int64 {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.cursor
}

// advance 推进读取游标（只前进）。
func (r *Relay) advance(offset int64) {
	r.stateMu.Lock()
	if offset > r.cursor {
		r.cursor = offset
	}
	r.stateMu.Unlock()
}

// clampWait 钳制采集窗口时长。
func clampWait(waitMs int) time.Duration {
	if waitMs <= 0 {
		waitMs = defaultWaitMs
	}
	if waitMs > maxWaitMs {
		waitMs = maxWaitMs
	}
	return time.Duration(waitMs) * time.Millisecond
}

// clampMaxBytes 钳制单次返回的字节上限。
func clampMaxBytes(maxBytes int) int {
	if maxBytes <= 0 {
		return defaultMaxBytes
	}
	if maxBytes > maxMaxBytes {
		return maxMaxBytes
	}
	return maxBytes
}

// ringBuffer 是定容输出缓冲：只保留最近 maxRingBytes 字节。
//
// 位置用绝对偏移量（base/total）表示，读者的游标落后于最旧数据时自动落到
// 最旧可用位置，不会因为淘汰而读错。
type ringBuffer struct {
	mu    sync.Mutex
	buf   []byte
	base  int64
	total int64
}

func newRingBuffer() *ringBuffer { return &ringBuffer{} }

// Write 追加输出并淘汰超出的旧数据。
func (b *ringBuffer) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	b.total += int64(len(p))
	if len(b.buf) > maxRingBytes {
		drop := len(b.buf) - maxRingBytes
		b.buf = b.buf[drop:]
		b.base += int64(drop)
	}
}

// Total 返回累计写入的字节数（绝对偏移）。
func (b *ringBuffer) Total() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.total
}

// Since 返回从绝对偏移 off 起的可用字节，以及这段数据的起止偏移。
func (b *ringBuffer) Since(off int64) ([]byte, int64, int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if off < b.base {
		off = b.base
	}
	if off >= b.total {
		return nil, b.total, b.total
	}
	return b.buf[off-b.base : b.total-b.base], off, b.total
}
