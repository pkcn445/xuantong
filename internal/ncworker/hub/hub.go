// Package hub 实现 nc 监听器节点的数据面：多个裸 TCP 端口的 accept/读写、
// 连接级主机记录、操作员终端凭证与单占用、以及浏览器 ↔ 裸 TCP 的 WebSocket 中继。
//
// 裸 TCP 没有认证、加密、心跳或主机标识；本包只负责如实登记每次连接，
// 并在操作员挂载时把最近输出回放、把键盘输入原样写回 socket。
// 终端字节流只经过本进程，不经过 master。
package hub

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/pkg/httplimit"
	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

const (
	// pingInterval / pongWait 用于检测浏览器半开连接（与 pty_worker 保持一致）。
	pingInterval = 25 * time.Second
	pongWait     = 60 * time.Second
	writeWait    = 10 * time.Second

	// maxMessageSize 是浏览器输入单帧上限。
	maxMessageSize = 1 << 20

	// readChunk 是裸 TCP 单次读取的缓冲大小。
	readChunk = 32 * 1024

	// attachQueue 是每个操作员附件的输出队列长度；队列满时断开该操作员，
	// 不阻塞裸 TCP 读循环。
	attachQueue = 256

	// janitorInterval 是过期操作员凭证的清理周期。
	janitorInterval = 15 * time.Second

	// maxOfflineHistory 是离线主机历史的保留上限（内置常量，不进配置）。
	//
	// 反弹端口是对外暴露的（compose 默认发布 4444），任何能连上的人都能制造
	// 记录：此前每接入一条裸 TCP 就无条件写一行 nc_host，没有任何速率或条数
	// 限制，只有操作员手工删除一条路径。扫描器持续建连/断开就能让节点库无限
	// 增长，随后主机列表全量回灌 master。在线记录不受此上限约束。
	maxOfflineHistory = 2000

	// maxLiveHosts 是在线主机记录的槽位上限（内置常量，不进配置）。
	//
	// 在线行此前完全不受限：反弹端口对公网开放，扫描器持续建连并保持连接
	// 就能占满在线槽位，把真实受害主机的记录挤出上限——受害主机随后上线时
	// 无处可登记，等于被攻击者用资源占用顶掉。
	//
	// 上限取值远高于正常部署规模：nc 节点通常只承载几十台受害主机。
	maxLiveHosts = 2000

	// maxPendingConns 是尚未登记为在线主机的并发接入数上限。
	//
	// 登记路径要写库并分配 ring buffer，成本高于 accept 本身。不封顶时，
	// 攻击者可以用大量并发建连把节点的内存与 goroutine 吃光。
	maxPendingConns = 256

	// ncAcceptBurst / ncAcceptPerSecond 是反弹端口的接入限流参数。
	//
	// 桶容量 100、每秒补 60：正常受害主机的上线与重连节奏远低于此，
	// 而扫描器持续建连会被削到无法持续占位。
	ncAcceptBurst     = 100
	ncAcceptPerSecond = 60
)

var (
	// ErrHostNotFound 表示主机记录不存在。
	ErrHostNotFound = errors.New("主机不存在")
	// ErrHostOnline 表示主机仍在在线，不能删除记录。
	ErrHostOnline = errors.New("主机在线，请先下线")
	// ErrLeaseNotFound 表示操作员凭证不存在、已释放或已被终端消费。
	ErrLeaseNotFound = errors.New("操作员凭证不存在、已释放或已被终端消费")
	// ErrLeaseMismatch 表示凭证与请求的主机不是同一条预占。
	ErrLeaseMismatch = errors.New("操作员凭证与主机不匹配")
	// ErrLeaseConsumed 表示凭证已被终端接入消费，挂载后的占用不由释放接口处理。
	ErrLeaseConsumed = errors.New("终端已挂载或正在接入，占用随连接断开释放")
)

// upgrader 允许任意来源：浏览器与 nc 端点通常不同源，令牌本身即凭证。
var upgrader = websocket.Upgrader{
	ReadBufferSize:   1024,
	WriteBufferSize:  1024,
	HandshakeTimeout: 10 * time.Second,
	CheckOrigin:      func(r *http.Request) bool { return true },
}

// attachment 是一个已挂载的操作员连接。
type attachment struct {
	ws       *websocket.Conn
	username string
	out      chan []byte
	done     chan struct{}
}

// lease 是一次性操作员凭证；在 WS 挂载前占用主机（pending），
// 挂载成功后转为 active 并从 Manager.leases 中移除。
type lease struct {
	token    string
	hostID   string
	username string
	session  *Session
	expires  time.Time
	used     bool
}

// Session 是一条仍在线的裸 TCP 连接。
type Session struct {
	ID          string
	RemoteIP    string
	RemotePort  int
	ListenPort  int
	ConnectedAt int64
	conn        net.Conn
	// reader 是包住 conn 的缓冲读器：首行认证用它读走凭据行，
	// 读循环接着从它读——中途换读器会丢掉缓冲里的数据。
	reader     *bufio.Reader
	ring       *ringBuffer
	manager    *Manager
	writeMu    sync.Mutex // 保护对 conn 的写入
	mu         sync.Mutex // 保护下面所有可变字段
	attached   *attachment
	pending    *lease
	closed     bool
	bytesIn    int64
	finishOnce sync.Once
}

// HostView 是主机列表的行数据（由 RPC 层转成 proto）。
type HostView struct {
	ID             string
	RemoteIP       string
	RemotePort     int
	ListenPort     int
	ConnectedAt    int64
	DisconnectedAt int64
	Alive          bool
	Remark         string
	OccupiedBy     string
	BytesIn        int64
}

// CreateSessionResult 是操作员终端凭证的铸发结果。
type CreateSessionResult struct {
	Ok      bool
	Message string
	HostID  string
	Token   string
	Expires time.Time
}

// Manager 管理本节点的全部在线连接、操作员凭证与输出缓存。
type Manager struct {
	scrollback int
	defaultTTL time.Duration
	shellPorts []int
	started    time.Time

	logf func(path, msg string)

	mu       sync.Mutex
	sessions map[string]*Session
	leases   map[string]*lease
	// accessCreds 是反弹接入凭据表（内存态、单次使用、短 TTL）。
	// 反弹端口对公网开放，没有这把凭据的连接不得被登记为主机。
	accessCreds map[string]*accessCredential
	// pendingCount 是正在登记途中的连接数：登记要写库并分配 ring buffer，
	// 攻击者可用大量并发建连让节点始终停在登记途中。
	pendingCount int
	// closed 置位后不再接受新连接：Close 置位后才 Wait，
	// 保证不会出现「Add 与 Wait 并发」的 WaitGroup 误用。
	closed bool

	stopOnce sync.Once
	stopCh   chan struct{}

	// connWG 跟踪在途的连接读循环：节点退出前等它们收尾完，避免读循环在
	// 进程退出后还在写库。
	connWG sync.WaitGroup

	// acceptLimiter 是反弹端口的接入限流器：按来源 IP 限制建连速率。
	//
	// 反弹端口对公网开放，此前任何能连上的人都能无限建连：每条连接写一行
	// nc_host、起一个 goroutine 与一块 ring buffer。限流把「扫端口」的成本
	// 抬到不可持续，同时给正常受害主机的接入留足额度。
	acceptLimiter *httplimit.RateLimiter
}

// NewManager 创建会话管理器并启动过期凭证清理。
func NewManager(scrollback int, defaultTTL time.Duration, shellPorts []int) *Manager {
	if defaultTTL <= 0 {
		defaultTTL = 60 * time.Second
	}
	m := &Manager{
		scrollback:  scrollback,
		defaultTTL:  defaultTTL,
		shellPorts:  append([]int(nil), shellPorts...),
		started:     time.Now(),
		sessions:    make(map[string]*Session),
		leases:      make(map[string]*lease),
		accessCreds: make(map[string]*accessCredential),
		stopCh:      make(chan struct{}),
		acceptLimiter: httplimit.NewRateLimiter(ncAcceptBurst,
			ncAcceptPerSecond),
	}
	go m.janitor()
	return m
}

// Close 停止后台清理协程，停止接受新连接，并等待在途的连接读循环收尾。
//
// 等读循环结束有两个理由：读循环收尾时要写库（置离线），不等它结束就换掉
// 存储后端会让这次写落到别处；而节点退出时也不该有半截的收尾动作。
//
// 置 closed 与 Wait 的先后是刻意的：closed 在同一把锁下置位，之后 AcceptLoop
// 不再 Add，避免「Add 与 Wait 并发」的 WaitGroup 误用。
func (m *Manager) Close() {
	m.stopOnce.Do(func() { close(m.stopCh) })
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.connWG.Wait()
}

// SetLogger 注入落库日志。
func (m *Manager) SetLogger(f func(path, msg string)) { m.logf = f }

func (m *Manager) log(path, msg string) {
	if m.logf != nil {
		m.logf(path, msg)
	}
}

// ShellPorts 返回部署配置的反弹端口（副本）。
func (m *Manager) ShellPorts() []int { return append([]int(nil), m.shellPorts...) }

// StartedAt 返回管理器创建时间。
func (m *Manager) StartedAt() time.Time { return m.started }

// Counts 返回当前在线连接数与历史记录总数。
func (m *Manager) Counts() (live int, total int64) {
	m.mu.Lock()
	live = len(m.sessions)
	m.mu.Unlock()
	total, _ = model.CountNcHosts()
	return live, total
}

// AcceptLoop 在一个已绑定的监听器上接受连接，直到监听器关闭。
//
// Accept 返回的错误分两类：
//   - 临时性错误（连接被 RST 打断、fd 耗尽、EINTR）：只影响这一次 accept，
//     退避后继续；否则一次网络抖动就会让整个 nc_worker 退出（错误会一路
//     传到 cmd/nc_worker 的 log.Fatalln）。
//   - 致命错误（监听器已关闭）：退出循环。
func (m *Manager) AcceptLoop(ln net.Listener, listenPort int) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if isTemporaryAcceptError(err) {
				// fd 耗尽时退避更久些，避免空转烧 CPU。
				if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) {
					time.Sleep(500 * time.Millisecond)
				} else {
					time.Sleep(20 * time.Millisecond)
				}
				continue
			}
			return err
		}
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			_ = conn.Close()
			return nil
		}
		m.connWG.Add(1)
		m.mu.Unlock()
		go func() {
			defer m.connWG.Done()
			m.capture(conn, listenPort)
		}()
	}
}

// isTemporaryAcceptError 判断 Accept 的错误是否为可重试的临时性错误。
func isTemporaryAcceptError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, net.ErrClosed) {
		return false
	}
	if errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EINTR) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EMFILE) ||
		errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOBUFS) ||
		errors.Is(err, syscall.ENOMEM) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return false
}

// capture 登记一条新连接并进入读循环。
func (m *Manager) capture(conn net.Conn, listenPort int) {
	remoteIP, remotePort := remoteAddr(conn)

	// 接入限流：按来源 IP 削峰。
	//
	// 反弹端口对公网开放，此前任何人都能无限建连——每条连接写一行
	// nc_host、起一个 goroutine 与一块 ring buffer。限流放在登记之前，
	// 被限流的来源连一行库记录都不会留下。
	if !m.acceptLimiter.Allow(remoteIP) {
		m.log("nc 主机", "接入限流：来源 "+remoteIP+" 的建连过快，已拒绝")
		_ = conn.Close()
		return
	}

	// 在线槽位封顶：超出即拒绝新接入。
	//
	// 在线记录此前完全不受限：扫描器持续建连并保持连接就能占满在线槽位，
	// 真实受害主机随后上线时无处登记——等于被攻击者用资源占用顶掉。
	m.mu.Lock()
	liveCount := len(m.sessions)
	m.mu.Unlock()
	if liveCount >= maxLiveHosts {
		m.log("nc 主机", fmt.Sprintf("在线主机数已达上限 %d，拒绝新接入：%s", maxLiveHosts, remoteIP))
		_ = conn.Close()
		return
	}

	// 接入认证：读首行并校验凭据。**必须在写库之前**——
	// 校验失败不得留下任何主机记录。
	//
	// 认证放在待登记计数**之前**：未认证的连接连上就占住名额的话，攻击者
	// 用一批「连上不说话」的连接就能把正常受害主机挤掉——那等于限流反过来
	// 成了攻击者的武器。认证失败（首行不是凭据行）在本机立即判定，不占用名额。
	//
	// 但认证期间连接仍占着 goroutine 与 fd，因此下面仍有一道「并发认证数」
	// 的封顶兜底。
	m.mu.Lock()
	pendingCount := m.pendingCount
	m.mu.Unlock()
	if pendingCount >= maxPendingConns {
		m.log("nc 主机", fmt.Sprintf("并发认证数已达上限 %d，拒绝新接入：%s", maxPendingConns, remoteIP))
		_ = conn.Close()
		return
	}
	m.mu.Lock()
	m.pendingCount++
	m.mu.Unlock()
	// 登记完成后（含失败路径）归还计数。
	defer func() {
		m.mu.Lock()
		m.pendingCount--
		m.mu.Unlock()
	}()

	now := time.Now().Unix()

	// 首行是 `XVB1 <token>\n`：受害端在反弹命令里先把凭据写出去，
	// 随后 nc 接管同一个 stdin/stdout 继续承载 shell。读走首行后，
	// 凭据既不会进操作员终端的回显缓冲，也不会进节点日志。
	reader := bufio.NewReaderSize(conn, readChunk)
	// 认证期间设读超时：连上不说话的扫描器只占用 8 秒。
	// 认证通过后清除，让正常 shell 会话不受时限约束。
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetReadDeadline(time.Now().Add(accessCredentialReadTimeout))
	}
	if !m.authenticateIngress(reader, listenPort, remoteIP) {
		_ = conn.Close()
		return
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetReadDeadline(time.Time{})
	}

	host := &model.NcHost{
		Id:          util.CreateUUID(),
		RemoteIP:    remoteIP,
		RemotePort:  remotePort,
		ListenPort:  listenPort,
		ConnectedAt: now,
		Alive:       true,
	}
	if err := model.CreateNcHost(host); err != nil {
		m.log("nc 主机", "写入主机记录失败："+err.Error())
		_ = conn.Close()
		return
	}
	// 离线历史封顶：反弹端口对外暴露，不能让记录无限增长。
	if n, err := model.TrimOfflineHistory(maxOfflineHistory); err != nil {
		m.log("nc 主机", "清理离线历史失败："+err.Error())
	} else if n > 0 {
		m.log("nc 主机", fmt.Sprintf("离线历史超出上限，淘汰 %d 条最旧记录", n))
	}

	s := &Session{
		ID:          host.Id,
		RemoteIP:    remoteIP,
		RemotePort:  remotePort,
		ListenPort:  listenPort,
		ConnectedAt: now,
		conn:        conn,
		reader:      reader,
		ring:        newRing(m.scrollback),
		manager:     m,
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(30 * time.Second)
	}
	m.log("nc 主机", fmt.Sprintf("主机 %s 上线（%s，监听端口 %d）", s.ID, s.Address(), listenPort))
	m.readLoop(s)
}

// readLoop 持续 drain 裸 TCP：输出进 ring buffer 并 fan-out 给操作员，
// 读错误时结束会话。永远不因浏览器慢而停止读取。
func (m *Manager) readLoop(s *Session) {
	buf := make([]byte, readChunk)
	for {
		// 从 s.reader 读而不是直接读 conn：首行认证用 bufio.Reader 读走了
		// 凭据行，reader 的缓冲里可能还留着受害端紧接着发来的 shell 输出。
		// 直接读 conn 会把那部分数据丢掉（shell 的第一屏）。
		n, err := s.reader.Read(buf)
		if n > 0 {
			s.appendOutput(buf[:n])
		}
		if err != nil {
			m.finish(s, "反弹端断开")
			return
		}
	}
}

// appendOutput 写入滚动缓存，并在有操作员时投递到其发送队列。
// 队列满时断开该操作员，但保留 shell 与 ring buffer。
func (s *Session) appendOutput(p []byte) {
	chunk := append([]byte(nil), p...)
	s.mu.Lock()
	s.ring.Write(chunk)
	s.bytesIn += int64(len(chunk))
	att := s.attached
	slow := false
	if att != nil {
		select {
		case att.out <- chunk:
		default:
			slow = true
		}
	}
	s.mu.Unlock()
	if slow {
		s.manager.detach(s, att, "浏览器发送队列拥塞")
	}
}

// finish 结束一条连接：置离线、释放凭证、关闭操作员 WS。幂等。
func (m *Manager) finish(s *Session, reason string) {
	s.finishOnce.Do(func() {
		m.mu.Lock()
		s.mu.Lock()
		delete(m.sessions, s.ID)
		s.closed = true
		if s.pending != nil {
			delete(m.leases, s.pending.token)
			s.pending = nil
		}
		cur := s.attached
		s.attached = nil
		if cur != nil {
			close(cur.done)
			close(cur.out)
		}
		s.mu.Unlock()
		m.mu.Unlock()

		_ = s.conn.Close()
		if cur != nil {
			_ = cur.ws.Close()
		}
		if err := model.MarkNcHostOffline(s.ID, time.Now().Unix()); err != nil {
			m.log("nc 主机", "更新离线状态失败："+err.Error())
		}
		m.log("nc 主机", fmt.Sprintf("主机 %s 下线（%s，%s）", s.ID, s.Address(), reason))
	})
}

// detach 断开指定操作员（att 为 nil 时断开当前操作员），保留裸 TCP 与 ring buffer。
func (m *Manager) detach(s *Session, att *attachment, reason string) {
	m.mu.Lock()
	s.mu.Lock()
	if s.attached == nil || (att != nil && s.attached != att) {
		s.mu.Unlock()
		m.mu.Unlock()
		return
	}
	cur := s.attached
	s.attached = nil
	close(cur.done)
	close(cur.out)
	s.mu.Unlock()
	m.mu.Unlock()

	_ = cur.ws.Close()
	m.log("nc 终端", fmt.Sprintf("操作员 %s 断开主机 %s（%s）", displayName(cur.username), s.ID, reason))
}

// writeInput 把浏览器输入原样写入裸 TCP。
func (m *Manager) writeInput(s *Session, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return io.ErrClosedPipe
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(writeWait))
	if _, err := s.conn.Write(data); err != nil {
		m.finish(s, "反弹端写入失败")
		return err
	}
	return nil
}

// ListHosts 返回主机列表（在线优先、上线时间倒序），并补充当前占用者与累计接收量。
func (m *Manager) ListHosts(aliveOnly bool) ([]HostView, error) {
	rows, err := model.ListNcHosts(aliveOnly)
	if err != nil {
		return nil, err
	}
	out := make([]HostView, 0, len(rows))
	for _, row := range rows {
		hv := HostView{
			ID: row.Id, RemoteIP: row.RemoteIP, RemotePort: row.RemotePort,
			ListenPort: row.ListenPort, ConnectedAt: row.ConnectedAt,
			DisconnectedAt: row.DisconnectedAt, Alive: row.Alive, Remark: row.Remark,
		}
		m.mu.Lock()
		s := m.sessions[row.Id]
		m.mu.Unlock()
		if s != nil {
			s.mu.Lock()
			hv.Alive = !s.closed
			hv.BytesIn = s.bytesIn
			switch {
			case s.attached != nil:
				hv.OccupiedBy = s.attached.username
			case s.pending != nil && time.Now().Before(s.pending.expires):
				hv.OccupiedBy = s.pending.username
			}
			s.mu.Unlock()
		} else if row.Alive {
			// 库里有在线标记但内存已无连接（异常退出/竞态）：按离线展示。
			hv.Alive = false
		}
		if aliveOnly && !hv.Alive {
			continue
		}
		out = append(out, hv)
	}
	return out, nil
}

// SetRemark 更新主机备注；空备注表示清空。
func (m *Manager) SetRemark(hostID, remark string) error {
	if _, err := model.GetNcHost(hostID); err != nil {
		return ErrHostNotFound
	}
	return model.SetNcHostRemark(hostID, remark)
}

// CloseHost 主动关闭在线主机（下线）；已离线的记录返回成功。
func (m *Manager) CloseHost(hostID string) error {
	m.mu.Lock()
	s := m.sessions[hostID]
	m.mu.Unlock()
	if s != nil {
		m.finish(s, "操作员下线")
		return nil
	}
	if _, err := model.GetNcHost(hostID); err != nil {
		return ErrHostNotFound
	}
	_ = model.MarkNcHostOffline(hostID, time.Now().Unix())
	return nil
}

// RemoveHost 删除离线记录；在线记录拒绝删除。
func (m *Manager) RemoveHost(hostID string) error {
	m.mu.Lock()
	_, live := m.sessions[hostID]
	m.mu.Unlock()
	if live {
		return ErrHostOnline
	}
	if _, err := model.GetNcHost(hostID); err != nil {
		return ErrHostNotFound
	}
	return model.DeleteNcHost(hostID)
}

// CreateOperatorSession 为某条在线主机铸发一次性操作员凭证，并原子预占主机。
// 第二个操作员在铸发阶段即得到可读的占用错误。
func (m *Manager) CreateOperatorSession(hostID, username string, ttl time.Duration) CreateSessionResult {
	if ttl <= 0 {
		ttl = m.defaultTTL
	}
	ttl = clampTTL(ttl)
	now := time.Now()

	m.mu.Lock()
	s := m.sessions[hostID]
	if s == nil {
		m.mu.Unlock()
		return CreateSessionResult{Ok: false, Message: "主机不在线或已断开", HostID: hostID}
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		m.mu.Unlock()
		return CreateSessionResult{Ok: false, Message: "主机不在线或已断开", HostID: hostID}
	}
	if s.attached != nil {
		msg := "该主机终端正被 " + displayName(s.attached.username) + " 占用"
		s.mu.Unlock()
		m.mu.Unlock()
		return CreateSessionResult{Ok: false, Message: msg, HostID: hostID}
	}
	if s.pending != nil {
		if now.Before(s.pending.expires) {
			msg := "该主机终端正被 " + displayName(s.pending.username) + " 占用"
			s.mu.Unlock()
			m.mu.Unlock()
			return CreateSessionResult{Ok: false, Message: msg, HostID: hostID}
		}
		// 过期但 janitor 尚未清理：就地回收。
		delete(m.leases, s.pending.token)
		s.pending = nil
	}

	token := util.RandomKey(32)
	l := &lease{
		token: token, hostID: hostID, username: username,
		session: s, expires: now.Add(ttl),
	}
	s.pending = l
	m.leases[token] = l
	s.mu.Unlock()
	m.mu.Unlock()

	return CreateSessionResult{Ok: true, Message: "会话已建立", HostID: hostID, Token: token, Expires: l.expires}
}

// ReleaseOperatorSession 释放一条尚未挂载的待接入预占。
//
// 只认凭证本身：凭证与主机不匹配即拒绝。否则任何一次调用都能踢掉别的操作员的
// 预占，占用语义会从「单占用」退化成「先到先得但可被抢」。
//
// 只释放 pending：终端已挂载（或正在接入）时拒绝——挂载后的占用随连接断开释放。
// 重复释放是幂等的：第二次返回「已释放或不存在」的可读失败，不改变任何状态。
func (m *Manager) ReleaseOperatorSession(hostID, token string) error {
	if token == "" {
		return ErrLeaseNotFound
	}
	m.mu.Lock()
	l := m.leases[token]
	if l == nil {
		m.mu.Unlock()
		return ErrLeaseNotFound
	}
	if l.hostID != hostID {
		m.mu.Unlock()
		return ErrLeaseMismatch
	}
	s := l.session
	if s == nil {
		delete(m.leases, token)
		m.mu.Unlock()
		return ErrLeaseNotFound
	}
	s.mu.Lock()
	switch {
	case l.used || s.attached != nil:
		s.mu.Unlock()
		m.mu.Unlock()
		return ErrLeaseConsumed
	case s.pending != l:
		s.mu.Unlock()
		m.mu.Unlock()
		return ErrLeaseNotFound
	}
	delete(m.leases, token)
	s.pending = nil
	s.mu.Unlock()
	m.mu.Unlock()

	m.log("nc 终端", fmt.Sprintf("释放主机 %s 的待接入终端预占（操作员 %s）", s.ID, displayName(l.username)))
	return nil
}

// HandleWS 是操作员终端端点：GET <route_path>?type=c&key=<operator_token>。
// 文本帧为输入，二进制帧保留（当前忽略）；输出为二进制帧。
func (m *Manager) HandleWS(c *gin.Context) {
	if t := c.Query("type"); t != "" && t != "c" {
		rejectWS(c)
		return
	}
	key := c.Query("key")
	if key == "" {
		key = c.Query("token")
	}
	if key == "" {
		rejectWS(c)
		return
	}

	m.mu.Lock()
	l := m.leases[key]
	if l == nil || l.used || time.Now().After(l.expires) {
		if l != nil && time.Now().After(l.expires) {
			delete(m.leases, key)
			if l.session != nil {
				l.session.mu.Lock()
				if l.session.pending == l {
					l.session.pending = nil
				}
				l.session.mu.Unlock()
			}
		}
		m.mu.Unlock()
		rejectWS(c)
		return
	}
	s := l.session
	if s == nil {
		delete(m.leases, key)
		m.mu.Unlock()
		rejectWS(c)
		return
	}
	s.mu.Lock()
	if s.closed || s.pending != l || s.attached != nil {
		s.mu.Unlock()
		m.mu.Unlock()
		rejectWS(c)
		return
	}
	// 先标记已使用，防止并发复用；升级失败会归还。
	l.used = true
	s.mu.Unlock()
	m.mu.Unlock()

	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		// 浏览器侧握手失败：彻底释放预占，允许操作员立即重新申请。
		// 不能只把凭证标记为未使用——前端重连会申请新 token，旧预占若保留
		// 会让同一操作员在 TTL 内一直被提示“正被自己占用”。
		m.mu.Lock()
		s.mu.Lock()
		if s.pending == l {
			delete(m.leases, l.token)
			s.pending = nil
			l.used = false
		}
		s.mu.Unlock()
		m.mu.Unlock()
		m.log("nc 终端", fmt.Sprintf("主机 %s 的终端 WebSocket 升级失败：%v", s.ID, err))
		return
	}

	att := &attachment{
		ws: ws, username: l.username,
		out: make(chan []byte, attachQueue), done: make(chan struct{}),
	}
	m.mu.Lock()
	s.mu.Lock()
	if s.closed || s.pending != l || s.attached != nil {
		s.mu.Unlock()
		m.mu.Unlock()
		_ = ws.Close()
		return
	}
	s.attached = att
	s.pending = nil
	delete(m.leases, key)
	replay := s.ring.Snapshot()
	s.mu.Unlock()
	m.mu.Unlock()

	ws.SetReadLimit(maxMessageSize)
	_ = ws.SetReadDeadline(time.Now().Add(pongWait))
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(pongWait))
	})

	if len(replay) > 0 {
		_ = ws.SetWriteDeadline(time.Now().Add(writeWait))
		if err := ws.WriteMessage(websocket.BinaryMessage, replay); err != nil {
			m.detach(s, att, "终端回放失败")
			return
		}
	}
	go m.writeLoop(s, att)
	m.log("nc 终端", fmt.Sprintf("操作员 %s 接入主机 %s（%s）", displayName(l.username), s.ID, s.Address()))

	for {
		msgType, msg, err := ws.ReadMessage()
		if err != nil {
			break
		}
		// 文本帧是原始输入；二进制帧保留给未来控制通道，当前忽略。
		if msgType != websocket.TextMessage {
			continue
		}
		if err := m.writeInput(s, msg); err != nil {
			break
		}
	}
	m.detach(s, att, "浏览器连接断开")
}

// writeLoop 是唯一的 WS 写协程：输出帧 + 周期 ping。
func (m *Manager) writeLoop(s *Session, att *attachment) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-att.done:
			return
		case chunk, ok := <-att.out:
			if !ok {
				return
			}
			_ = att.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := att.ws.WriteMessage(websocket.BinaryMessage, chunk); err != nil {
				m.detach(s, att, "浏览器写入失败")
				return
			}
		case <-ticker.C:
			if err := att.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				m.detach(s, att, "浏览器心跳失败")
				return
			}
		}
	}
}

// janitor 周期回收过期但未被使用的操作员凭证。
func (m *Manager) janitor() {
	ticker := time.NewTicker(janitorInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case now := <-ticker.C:
			m.mu.Lock()
			for token, l := range m.leases {
				if now.After(l.expires) {
					delete(m.leases, token)
					if l.session != nil {
						l.session.mu.Lock()
						if l.session.pending == l {
							l.session.pending = nil
						}
						l.session.mu.Unlock()
					}
				}
			}
			m.mu.Unlock()
		}
	}
}

// Address 返回反弹端地址（IP:源端口）。
func (s *Session) Address() string {
	return net.JoinHostPort(s.RemoteIP, strconv.Itoa(s.RemotePort))
}

// remoteAddr 从 net.Addr 取 IP 与端口。
func remoteAddr(conn net.Conn) (string, int) {
	if conn == nil || conn.RemoteAddr() == nil {
		return "", 0
	}
	if addr, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		return addr.IP.String(), addr.Port
	}
	host, port, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return conn.RemoteAddr().String(), 0
	}
	n, _ := strconv.Atoi(port)
	return host, n
}

// rejectWS 以与 pty_worker 一致的业务码拒绝无效会话。
func rejectWS(c *gin.Context) {
	c.JSON(200, gin.H{"code": 401, "message": "会话无效"})
}

// displayName 兜底操作员显示名，避免日志/提示出现空值。
func displayName(name string) string {
	if name == "" {
		return "其他操作员"
	}
	return name
}

// clampTTL 把凭证 TTL 限制在 10 秒–10 分钟。
func clampTTL(ttl time.Duration) time.Duration {
	if ttl < 10*time.Second {
		return 10 * time.Second
	}
	if ttl > 10*time.Minute {
		return 10 * time.Minute
	}
	return ttl
}
