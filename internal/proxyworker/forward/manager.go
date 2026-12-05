// Package forward 实现端口转发代理节点的转发状态机、控制隧道与数据通道。
//
// 一条转发 = 一个长期监听的操作员指定端口 + 一个固定目标 host:port。
// 后门用 16 位 access key 出站连接控制 WebSocket；每个外部客户端由控制帧
// open|<stream_token> 触发后门再拨数据 WebSocket，节点把数据 WS 与外部 TCP
// 对接，帧内容用代理节点按 stream 铸发并经控制帧下发的 AES-128-CBC 密钥加密。
package forward

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// 隧道与数据面的运行参数。
const (
	pingInterval    = 25 * time.Second
	pongWait        = 60 * time.Second
	writeWait       = 10 * time.Second
	helloWait       = 10 * time.Second
	pendingTTL      = 10 * time.Second
	maxMessageSize  = 1 << 20 // 单条 WS 消息上限 1 MiB
	frameChunk      = 32 * 1024
	controlQueue    = 256
	rebindInterval  = 30 * time.Second
	lingeringPeriod = 2 * time.Minute
)

// 每条转发的资源上限（防止公开端口被耗尽）。
const (
	defaultMaxStreams = 128
	defaultMaxPending = 64
)

// finFrame 是数据 WS 上的明文半关闭哨兵。AES 帧是 hex 文本，不会与该前缀冲突。
const finFrame = "vbfwd1:fin"

// 控制/数据 WebSocket 的自定义关闭码。
const (
	closeForwardClosed = 4001 // 操作员关闭转发：后门永久退出
	closeReplaced      = 4002 // 控制连接被新连接取代：旧后门永久退出
	closeProtocol      = 4003 // 协议错误：永久退出
)

// 转发对外状态（列表展示用）。
const (
	StatusWaiting    = "waiting"    // 监听中，等待后门控制连接
	StatusForwarding = "forwarding" // 控制隧道在线
	StatusClosed     = "closed"
	StatusBindError  = "bind_error"
)

// Config 是 Manager 的运行参数（由 localcfg 与 rpcserver 装配）。
type Config struct {
	// LocalKey 是本节点自持的落库加密密钥（keys.local_key）：只用于保护本节点
	// 库里的转发密钥密文，不与任何其它进程共享。
	LocalKey      string
	Bind          string           // 转发监听绑定地址
	PublicAddr    string           // 数据面对外地址，如 1.2.3.4:27006
	RoutePath     string           // 隧道路径
	PublicHost    string           // 外部访问转发端口时展示的主机
	PortMin       int              // 允许的端口下限
	PortMax       int              // 允许的端口上限
	ReservedPorts map[int]struct{} // 节点自身占用的端口（listen/rpc）
	MaxStreams    int
	MaxPending    int
	Logf          func(path, msg string)
}

// CreateRequest 是创建转发的入参（由 RPC 层从 proto 转换）。
//
// Mode / ExitMode / RelayTransport 是本轮新增的模式矩阵（空串按缺省
// port / beacon / direct 归一）；UpstreamLinkID 仅在 exit_mode=upstream 时必填。
type CreateRequest struct {
	ForwardID      string
	ListenerWorker string
	HostID         string
	HostName       string
	HostIP         string
	HostOS         string
	CreatedBy      string
	ListenPort     int
	Target         string
	Remark         string
	Mode           string
	ExitMode       string
	UpstreamLinkID string
	RelayTransport string
}

// CreateResult 是创建转发的返回（AccessKey 只在创建/重新下发路径出现）。
type CreateResult struct {
	Row           model.ProxyForward
	AccessKey     string
	ControlWSAddr string
	PublicAddr    string
	// ClientKey 是外部客户端凭据：只在创建响应与一次性展示接口里回显。
	// 与 AccessKey（后端侧控制隧道凭据）完全分离。
	ClientKey string
}

// View 是转发列表行（合并数据库字段与运行期状态）。
type View struct {
	Id               string `json:"id"`
	ListenerWorker   string `json:"listener_worker"`
	HostID           string `json:"host_id"`
	HostName         string `json:"host_name"`
	HostIP           string `json:"host_ip"`
	HostOS           string `json:"host_os"`
	Target           string `json:"target"`
	ListenPort       int    `json:"listen_port"`
	PublicAddr       string `json:"public_addr"`
	Status           string `json:"status"`
	ControlConnected bool   `json:"control_connected"`
	ActiveConns      int    `json:"active_conns"`
	BytesIn          int64  `json:"bytes_in"`
	BytesOut         int64  `json:"bytes_out"`
	CreatedAt        int64  `json:"created_at"`
	ConnectedAt      int64  `json:"connected_at"`
	DisconnectedAt   int64  `json:"disconnected_at"`
	CreatedBy        string `json:"created_by"`
	Remark           string `json:"remark"`
	LastError        string `json:"last_error"`
	// ---- 模式矩阵与互联通道 ----
	Mode             string `json:"mode"`             // port / socks5
	ExitMode         string `json:"exit_mode"`        // beacon / worker / upstream
	UpstreamLinkID   string `json:"upstream_link_id"` // exit_mode=upstream 时的互联通道 ID
	UpstreamLinkName string `json:"upstream_link_name"`
	RelayTransport   string `json:"relay_transport"` // direct / lateral
	Socks5           bool   `json:"socks5"`          // 是否 SOCKS5 监听（等价于 mode=socks5）
}

// pendingClient 是一条等待后门数据通道配对的外部连接。
//
// socks5=true 的 pending 来自 SOCKS5 监听口：它带动态目标、需要等数据 WS
// 配对成功后由 SOCKS5 处理协程补发成功应答，再开始双向泵；固定转发
// （socks5=false）保持原有语义——配对成功即开始泵、断开即关闭连接。
type pendingClient struct {
	conn net.Conn
	gen  uint64
	// streamKey 是本 stream 的一次性帧密钥（32 个十六进制字符，解码后 16 字节），
	// 由代理节点铸发并经控制帧下发给后门——数据面不依赖任何部署级共享秘密。
	streamKey string
	// socks5 表示该 pending 来自 SOCKS5 监听口。
	socks5 bool
	// target 是 SOCKS5 动态目标（host:port），随 open 控制帧第 4 段下发。
	target string
	// ready 由数据 WS 配对路径投递已就绪的 stream；fail 由后门 error 帧、
	// 控制连接断开或数据通道建立失败时投递原因（均带缓冲、非阻塞）。
	ready chan *stream
	fail  chan string
	// probe 是节点自探测的观察者通道（外部客户端连接为 nil）：
	// 数据通道配对成功或等待失败时通知，nil 表示目标可达。
	probe chan error
}

// abort 让仍在等待的 SOCKS5 处理协程醒来并回失败应答。
//
// 固定转发的 pending 没有等待协程：直接关闭外部连接（保持既有行为）。
func (p *pendingClient) abort(reason string) {
	notifyProbe(p.probe, errors.New(reason))
	if p.fail != nil {
		select {
		case p.fail <- reason:
		default:
		}
		return
	}
	if p.conn != nil {
		_ = p.conn.Close()
	}
}

// Forward 是一条转发的运行期状态。
type Forward struct {
	mgr *Manager
	row model.ProxyForward

	mu         sync.Mutex
	accessKey  string // 内存明文；落库为 KeyCipher
	ln         net.Listener
	control    *controlConn
	generation uint64
	pending    map[string]*pendingClient
	streams    map[streamCloser]struct{}
	// probes 是节点自探测（ProbeForwardTarget 探测 mode=port 的转发）的观察者，
	// 按探测为自身签发的票据索引（票据只会被探测那一条连接消费，拨号前即登记，
	// 因此监听侧处理连接与登记之间没有竞态）：配对成功或失败时由 handleData、
	// handleFixedDirect 与 pendingClient.abort 通知。
	// 外部客户端的票据不在表里，查不到观察者。
	probes   map[string]chan error
	closed   bool
	bytesIn  int64
	bytesOut int64
}

// Manager 管理节点上的全部转发。
type Manager struct {
	cfg Config

	mu       sync.Mutex
	forwards map[string]*Forward // id -> forward
	byKey    map[string]*Forward // access key -> forward
	byPort   map[int]*Forward    // 已绑定端口 -> forward

	// probeCursor 是「推荐端口」的单调游标（回绕），受 mu 保护。
	probeCursor int

	// upMu / upstreams 管理代理节点互联通道的运行期状态（解密口令只在内存）。
	upMu      sync.Mutex
	upstreams map[string]*UpstreamLink

	// clientKeys 管理外部客户端凭据与绑定源 IP 的短期票据。
	clientKeys *clientKeyStore

	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewManager 创建管理器（不绑定端口；Restore/Create 负责绑定）。
func NewManager(cfg Config) *Manager {
	if cfg.MaxStreams <= 0 {
		cfg.MaxStreams = defaultMaxStreams
	}
	if cfg.MaxPending <= 0 {
		cfg.MaxPending = defaultMaxPending
	}
	if cfg.ReservedPorts == nil {
		cfg.ReservedPorts = map[int]struct{}{}
	}
	return &Manager{
		cfg:        cfg,
		forwards:   make(map[string]*Forward),
		byKey:      make(map[string]*Forward),
		byPort:     make(map[int]*Forward),
		upstreams:  make(map[string]*UpstreamLink),
		clientKeys: newClientKeyStore(cfg.LocalKey),
		stopCh:     make(chan struct{}),
	}
}

// SetLogger 注入落库日志。
func (m *Manager) SetLogger(f func(path, msg string)) { m.cfg.Logf = f }

func (m *Manager) log(path, msg string) {
	if m.cfg.Logf != nil {
		m.cfg.Logf(path, msg)
	}
}

// ControlWSAddr 返回控制/数据隧道的对外地址（不含查询串）。
func (m *Manager) ControlWSAddr() string {
	addr := strings.TrimSpace(m.cfg.PublicAddr)
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr + m.cfg.RoutePath
	}
	return "ws://" + addr + m.cfg.RoutePath
}

// AccessAddr 返回某监听端口的外部访问地址。
func (m *Manager) AccessAddr(port int) string {
	return net.JoinHostPort(m.cfg.PublicHost, strconv.Itoa(port))
}

// Restore 在进程启动时重新绑定所有 active 转发；单条失败置 bind_error，
// 不阻塞其它转发，并启动 30 秒退避重试。
//
// 存量记录（模式列为空）在这里归一为 port/beacon/direct 并补写库；
// worker/upstream 出口的转发没有后门参与，恢复后直接视为「控制隧道在线」。
func (m *Manager) Restore() error {
	rows, err := model.ListActiveProxyForwards()
	if err != nil {
		return err
	}
	m.restoreUpstreams()
	for i := range rows {
		row := rows[i]
		// 存量迁移：补写模式列，之后所有读取路径都拿到明确枚举值。
		if row.Mode == "" || row.ExitMode == "" || row.RelayTransport == "" {
			row.ApplyModeDefaults()
			_ = model.UpdateProxyForwardModes(row.Id, row.Mode, row.ExitMode, row.RelayTransport)
		}
		f := &Forward{
			mgr:       m,
			row:       row,
			pending:   make(map[string]*pendingClient),
			streams:   make(map[streamCloser]struct{}),
			accessKey: "",
		}
		key := crypto.AESDecrypt(row.KeyCipher, m.cfg.LocalKey)
		if key == "" {
			f.row.Status = model.ProxyForwardBindError
			f.row.LastError = "转发密钥解密失败（节点本地密钥可能已变更）"
			_ = model.UpdateProxyForwardStatus(f.row.Id, f.row.Status, f.row.LastError)
			m.register(f)
			continue
		}
		f.accessKey = key
		if err := m.bind(f); err != nil {
			f.row.Status = model.ProxyForwardBindError
			f.row.LastError = err.Error()
			_ = model.UpdateProxyForwardStatus(f.row.Id, f.row.Status, f.row.LastError)
			m.register(f)
			m.log("代理转发", fmt.Sprintf("转发 %s 端口 %d 恢复绑定失败：%v", f.row.Id, f.row.ListenPort, err))
			continue
		}
		f.row.Status = model.ProxyForwardActive
		f.row.LastError = ""
		_ = model.UpdateProxyForwardStatus(f.row.Id, model.ProxyForwardActive, "")
		m.register(f)
		go f.acceptLoop()
	}
	go m.rebindLoop()
	m.log("代理转发", fmt.Sprintf("已恢复 %d 条 active 转发", len(rows)))
	return nil
}

// Shutdown 关闭全部监听与隧道，但保持数据库中的 active 状态，供重启恢复。
func (m *Manager) Shutdown() {
	m.stopOnce.Do(func() { close(m.stopCh) })
	m.mu.Lock()
	list := make([]*Forward, 0, len(m.forwards))
	for _, f := range m.forwards {
		list = append(list, f)
	}
	m.mu.Unlock()
	for _, f := range list {
		f.stop(websocket.CloseGoingAway, "worker shutdown")
	}
	m.log("代理转发", "proxy_worker 停机，转发记录保持 active 等待重启恢复")
}

// rebindLoop 周期重试 bind_error 的转发。
func (m *Manager) rebindLoop() {
	ticker := time.NewTicker(rebindInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
		}
		m.mu.Lock()
		list := make([]*Forward, 0)
		for _, f := range m.forwards {
			f.mu.Lock()
			// 密钥不可用的记录重绑也无法恢复鉴权，交给管理员删除，不参与退避重试。
			retry := !f.closed && f.ln == nil && f.row.Status == model.ProxyForwardBindError && f.accessKey != ""
			f.mu.Unlock()
			if retry {
				list = append(list, f)
			}
		}
		m.mu.Unlock()
		for _, f := range list {
			if err := m.bind(f); err != nil {
				f.mu.Lock()
				f.row.LastError = err.Error()
				f.mu.Unlock()
				continue
			}
			f.mu.Lock()
			f.row.Status = model.ProxyForwardActive
			f.row.LastError = ""
			f.mu.Unlock()
			_ = model.UpdateProxyForwardStatus(f.row.Id, model.ProxyForwardActive, "")
			m.log("代理转发", fmt.Sprintf("转发 %s 端口 %d 重绑成功", f.row.Id, f.row.ListenPort))
			go f.acceptLoop()
		}
	}
}

// Create 创建或幂等返回一条转发。
//
// 模式矩阵（mode / exit_mode / relay_transport）在此归一与校验；存量记录
// （模式列为空）按 port/beacon/direct 参与幂等比较，避免升级后重复创建被误判
// 为「参数不一致」。
func (m *Manager) Create(req CreateRequest) (*CreateResult, error) {
	if len(m.cfg.LocalKey) != 16 {
		return nil, fmt.Errorf("节点本地密钥 keys.local_key 必须为 16 位")
	}
	mode, exitMode, relayTransport, err := model.NormalizeProxyForwardModes(req.Mode, req.ExitMode, req.RelayTransport)
	if err != nil {
		return nil, err
	}
	req.Mode, req.ExitMode, req.RelayTransport = mode, exitMode, relayTransport
	// SOCKS5 转发的目标由每个 CONNECT 动态给出：记录与任务内容的目标段
	// 固定写 "-"（后门不使用固定目标）。
	if mode == model.ProxyForwardModeSocks5 {
		if t := strings.TrimSpace(req.Target); t != "" && t != "-" {
			return nil, fmt.Errorf("SOCKS5 转发的目标必须为 -（当前 %q）", t)
		}
		req.Target = "-"
	}
	req.UpstreamLinkID = strings.TrimSpace(req.UpstreamLinkID)
	if exitMode == model.ProxyForwardExitUpstream {
		if req.UpstreamLinkID == "" {
			return nil, fmt.Errorf("exit_mode=upstream 时必须指定 upstream_link_id")
		}
		link, err := m.upstreamRuntime(req.UpstreamLinkID)
		if err != nil {
			return nil, fmt.Errorf("上游互联通道不可用：%w", err)
		}
		// 口令解不出来（节点本地密钥变更）时 link 存在但不可用：fail-closed，
		// 不允许挂着一条永远拨不出去的转发。
		if link.password == "" {
			return nil, fmt.Errorf("上游互联通道 %s 的口令不可用（节点本地密钥可能已变更），请删除后重建该通道", req.UpstreamLinkID)
		}
	} else if req.UpstreamLinkID != "" {
		return nil, fmt.Errorf("只有 exit_mode=upstream 才能指定 upstream_link_id")
	}
	if err := validateCreate(req); err != nil {
		return nil, err
	}

	// 幂等：同 ID 已存在时，参数一致返回既有记录与 key。
	if existing := m.lookup(req.ForwardID); existing != nil {
		existing.mu.Lock()
		row := existing.row
		key := existing.accessKey
		existing.mu.Unlock()
		if row.Status == model.ProxyForwardClosed {
			return nil, fmt.Errorf("转发 %s 已关闭，请新建转发", req.ForwardID)
		}
		if row.Status == model.ProxyForwardBindError {
			// bind_error 的转发监听器根本没起来（端口被占等）：幂等创建若返回
			// 「成功」，master 与控制台都会以为转发可用，而后门拿 0xB5 去连
			// 控制 WS 时会被以 503 拒掉——控制台显示一切正常，实际永远连不上。
			reason := row.LastError
			if reason == "" {
				reason = "监听端口绑定失败"
			}
			return nil, fmt.Errorf("转发 %s 处于 bind_error 状态（%s），请先解决绑定失败", req.ForwardID, reason)
		}
		row.ApplyModeDefaults()
		if row.HostID != req.HostID || row.Target != req.Target || row.ListenPort != req.ListenPort ||
			row.ListenerWorker != req.ListenerWorker || row.Mode != req.Mode || row.ExitMode != req.ExitMode ||
			row.UpstreamLinkID != req.UpstreamLinkID || row.RelayTransport != req.RelayTransport {
			return nil, fmt.Errorf("转发 %s 已存在且参数不一致", req.ForwardID)
		}
		if key == "" {
			return nil, fmt.Errorf("转发 %s 的密钥不可用（节点本地密钥可能已变更）", req.ForwardID)
		}
		// 存量转发（升级前创建）没有客户端凭据：按未授权处理，不回落无鉴权。
		// 此时幂等创建也拿不到凭据，操作员需用「取回客户端凭据」接口补发。
		clientKey := clientKeyOfForward(&row, m.cfg.LocalKey)
		return &CreateResult{
			Row: row, AccessKey: key, ControlWSAddr: m.ControlWSAddr(),
			PublicAddr: m.AccessAddr(row.ListenPort), ClientKey: clientKey,
		}, nil
	}

	if err := m.checkPort(req.ListenPort); err != nil {
		return nil, err
	}

	accessKey := util.RandomKey(16)
	keyCipher := crypto.AESEncrypt(accessKey, m.cfg.LocalKey)
	if keyCipher == "" {
		return nil, fmt.Errorf("加密转发密钥失败（节点本地密钥非法）")
	}

	// 外部客户端凭据：与后端侧 access key 完全分离，只给操作员分发给
	// 转发端口的使用者。
	clientKey, clientKeyCipher, err := m.clientKeys.mintClientKey()
	if err != nil {
		return nil, fmt.Errorf("铸发客户端凭据失败：%w", err)
	}

	now := time.Now().Unix()
	row := model.ProxyForward{
		Id:              req.ForwardID,
		ListenerWorker:  req.ListenerWorker,
		HostID:          req.HostID,
		HostName:        req.HostName,
		HostIP:          req.HostIP,
		HostOS:          req.HostOS,
		Target:          req.Target,
		ListenPort:      req.ListenPort,
		Mode:            req.Mode,
		ExitMode:        req.ExitMode,
		UpstreamLinkID:  req.UpstreamLinkID,
		RelayTransport:  req.RelayTransport,
		KeyCipher:       keyCipher,
		ClientKeyCipher: clientKeyCipher,
		Status:          model.ProxyForwardActive,
		CreatedBy:       req.CreatedBy,
		CreatedAt:       now,
		Remark:          req.Remark,
	}
	f := &Forward{
		mgr:       m,
		row:       row,
		accessKey: accessKey,
		pending:   make(map[string]*pendingClient),
		streams:   make(map[streamCloser]struct{}),
	}
	if err := m.bind(f); err != nil {
		return nil, err
	}
	if err := model.CreateProxyForward(&row); err != nil {
		_ = f.ln.Close()
		f.ln = nil
		m.mu.Lock()
		if m.byPort[row.ListenPort] == f {
			delete(m.byPort, row.ListenPort)
		}
		m.mu.Unlock()
		return nil, fmt.Errorf("写入转发记录失败：%w", err)
	}
	f.row = row
	m.register(f)
	go f.acceptLoop()
	m.log("代理转发", fmt.Sprintf("创建转发 %s：%s:%d → %s（模式 %s/%s，主机 %s）",
		row.Id, m.cfg.Bind, row.ListenPort, row.Target, row.Mode, row.ExitMode, row.HostID))
	return &CreateResult{
		Row: row, AccessKey: accessKey, ControlWSAddr: m.ControlWSAddr(),
		PublicAddr: m.AccessAddr(row.ListenPort), ClientKey: clientKey,
	}, nil
}

// Close 关闭转发：关监听器、控制 WS 4001、全部连接，数据库置 closed。
func (m *Manager) Close(id string) error {
	f := m.lookup(id)
	if f == nil {
		row, err := model.GetProxyForward(id)
		if err != nil {
			return fmt.Errorf("转发不存在")
		}
		if row.Status == model.ProxyForwardClosed {
			return nil
		}
		return model.UpdateProxyForwardStatus(id, model.ProxyForwardClosed, "")
	}
	f.stop(closeForwardClosed, "forward closed")
	m.detach(f)
	_ = model.MarkProxyForwardDisconnected(id, time.Now().Unix())
	return model.UpdateProxyForwardStatus(id, model.ProxyForwardClosed, "")
}

// Remove 关停并删除记录（允许 active，供 master 回滚与管理清理）。
func (m *Manager) Remove(id string) error {
	if f := m.lookup(id); f != nil {
		f.stop(closeForwardClosed, "forward removed")
		m.detach(f)
	}
	return model.DeleteProxyForward(id)
}

// SetRemark 修改备注。
func (m *Manager) SetRemark(id, remark string) error {
	if f := m.lookup(id); f != nil {
		f.mu.Lock()
		f.row.Remark = remark
		f.mu.Unlock()
	}
	return model.SetProxyForwardRemark(id, remark)
}

// GetForwardTask 返回重新下发所需的六段 0xB5 内容：
// 控制WS地址|16位转发key|目标地址或 -|转发ID|模式|传输方式。
//
// 只对「exit_mode=beacon 且 active、控制隧道未连接」的转发开放：
// worker/upstream 出口没有后门参与，不存在重新下发语义。
func (m *Manager) GetForwardTask(id string) (string, error) {
	f := m.lookup(id)
	if f == nil {
		return "", fmt.Errorf("转发不存在或未处于可下发状态")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.row.Status != model.ProxyForwardActive {
		return "", fmt.Errorf("转发当前状态不可下发")
	}
	if !f.row.RequiresBeacon() {
		return "", fmt.Errorf("该转发出口为 %s，不依赖后门，无需重新下发", f.row.ExitModeOrDefault())
	}
	if f.control != nil {
		return "", fmt.Errorf("转发隧道已建立，无需重新下发")
	}
	if f.ln == nil {
		return "", fmt.Errorf("转发监听器未就绪")
	}
	mode := f.row.ModeOrDefault()
	relay := f.row.RelayTransportOrDefault()
	target := f.row.Target
	if mode == model.ProxyForwardModeSocks5 && target == "" {
		target = "-"
	}
	// 第 5/6 段恒为枚举值：旧后门按 SplitN(...,4) 解析时只把它们当成
	// 转发 ID 的剩余部分（仅用于进程内去重与日志），不影响行为。
	return m.ControlWSAddr() + "|" + f.accessKey + "|" + target + "|" + f.row.Id + "|" + mode + "|" + relay, nil
}

// List 返回转发列表；aliveOnly 为 true 时不返回 closed 记录。
//
// 状态语义：exit_mode=beacon 的转发有后门参与，控制隧道在线才是 forwarding；
// worker/upstream 出口由代理节点自己拨号，没有后门，控制隧道视为恒在线——
// 监听器就绪即 forwarding。
func (m *Manager) List(aliveOnly bool) ([]View, error) {
	rows, err := model.ListProxyForwards(aliveOnly)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, row := range rows {
		row.ApplyModeDefaults()
		v := View{
			Id:             row.Id,
			ListenerWorker: row.ListenerWorker,
			HostID:         row.HostID,
			HostName:       row.HostName,
			HostIP:         row.HostIP,
			HostOS:         row.HostOS,
			Target:         row.Target,
			ListenPort:     row.ListenPort,
			PublicAddr:     m.AccessAddr(row.ListenPort),
			Status:         row.Status,
			CreatedAt:      row.CreatedAt,
			ConnectedAt:    row.ConnectedAt,
			DisconnectedAt: row.DisconnectedAt,
			CreatedBy:      row.CreatedBy,
			Remark:         row.Remark,
			LastError:      row.LastError,
			Mode:           row.Mode,
			ExitMode:       row.ExitMode,
			UpstreamLinkID: row.UpstreamLinkID,
			RelayTransport: row.RelayTransport,
			Socks5:         row.IsSocks5(),
		}
		if row.UpstreamLinkID != "" {
			v.UpstreamLinkName = m.upstreamLinkName(row.UpstreamLinkID)
		}
		needsBeacon := row.RequiresBeacon()
		if f := m.lookup(row.Id); f != nil {
			f.mu.Lock()
			v.ActiveConns = len(f.streams)
			v.BytesIn = atomic.LoadInt64(&f.bytesIn)
			v.BytesOut = atomic.LoadInt64(&f.bytesOut)
			if row.Status == model.ProxyForwardActive {
				switch {
				case !needsBeacon && f.ln != nil:
					v.Status = StatusForwarding
					v.ControlConnected = true
				case needsBeacon && f.control != nil:
					v.Status = StatusForwarding
					v.ControlConnected = true
				case f.ln != nil:
					v.Status = StatusWaiting
				}
			}
			if row.Status == model.ProxyForwardBindError {
				v.Status = StatusBindError
			}
			f.mu.Unlock()
		} else if row.Status == model.ProxyForwardActive {
			if !needsBeacon {
				v.Status = StatusForwarding
				v.ControlConnected = true
			} else {
				v.Status = StatusWaiting
			}
		}
		if row.Status == model.ProxyForwardClosed {
			v.Status = StatusClosed
		}
		out = append(out, v)
	}
	return out, nil
}

// Stats 返回 active 转发数与当前 stream 总数（GetStatus 用）。
func (m *Manager) Stats() (active, streams int) {
	m.mu.Lock()
	list := make([]*Forward, 0, len(m.forwards))
	for _, f := range m.forwards {
		list = append(list, f)
	}
	m.mu.Unlock()
	for _, f := range list {
		f.mu.Lock()
		if !f.closed && f.row.Status == model.ProxyForwardActive {
			active++
		}
		streams += len(f.streams)
		f.mu.Unlock()
	}
	return active, streams
}

// ---------- 内部控制 ----------

func (m *Manager) lookup(id string) *Forward {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.forwards[id]
}

func (m *Manager) lookupKey(key string) *Forward {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byKey[key]
}

func (m *Manager) register(f *Forward) {
	m.mu.Lock()
	m.forwards[f.row.Id] = f
	if f.accessKey != "" {
		m.byKey[f.accessKey] = f
	}
	if f.ln != nil {
		m.byPort[f.row.ListenPort] = f
	}
	m.mu.Unlock()
}

func (m *Manager) detach(f *Forward) {
	m.mu.Lock()
	delete(m.forwards, f.row.Id)
	if f.accessKey != "" {
		delete(m.byKey, f.accessKey)
	}
	if cur, ok := m.byPort[f.row.ListenPort]; ok && cur == f {
		delete(m.byPort, f.row.ListenPort)
	}
	m.mu.Unlock()
}

func (m *Manager) checkPort(port int) error {
	if port < m.cfg.PortMin || port > m.cfg.PortMax {
		return fmt.Errorf("监听端口 %d 不在允许区间 %d–%d 内", port, m.cfg.PortMin, m.cfg.PortMax)
	}
	if _, ok := m.cfg.ReservedPorts[port]; ok {
		return fmt.Errorf("监听端口 %d 与节点自身端口冲突", port)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if f, ok := m.byPort[port]; ok && f != nil {
		return fmt.Errorf("监听端口 %d 已被转发 %s 占用", port, f.row.Id)
	}
	return nil
}

func (m *Manager) bind(f *Forward) error {
	// 双重保护：即使配置变更后转发端口与节点自身端口重叠，也置 bind_error 而不是
	// 抢占数据面/gRPC 端口导致整个进程启动失败。
	if _, ok := m.cfg.ReservedPorts[f.row.ListenPort]; ok {
		return fmt.Errorf("监听端口 %d 与节点自身端口冲突", f.row.ListenPort)
	}
	addr := net.JoinHostPort(m.cfg.Bind, strconv.Itoa(f.row.ListenPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("监听转发端口 %s 失败：%w", addr, err)
	}
	f.mu.Lock()
	f.ln = ln
	f.mu.Unlock()
	m.mu.Lock()
	m.byPort[f.row.ListenPort] = f
	m.mu.Unlock()
	return nil
}

func validateCreate(req CreateRequest) error {
	if strings.TrimSpace(req.ForwardID) == "" {
		return fmt.Errorf("forward_id 不能为空")
	}
	if req.ListenPort < 1 || req.ListenPort > 65535 {
		return fmt.Errorf("监听端口必须在 1–65535 之间")
	}
	if req.Mode == model.ProxyForwardModeSocks5 {
		// SOCKS5 转发的目标由每个 CONNECT 动态给出：任务内容与记录里的
		// 目标段固定写 "-"，后门不使用固定目标。
		if t := strings.TrimSpace(req.Target); t != "" && t != "-" {
			return fmt.Errorf("SOCKS5 转发的目标必须为 -（当前 %q）", t)
		}
		req.Target = "-"
		return nil
	}
	target := strings.TrimSpace(req.Target)
	if target == "" || strings.Contains(target, "|") {
		return fmt.Errorf("目标地址非法")
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("目标地址必须是 host:port：%s", target)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("目标端口非法：%s", target)
	}
	return nil
}

// ---------- Forward 运行期 ----------

func (f *Forward) acceptLoop() {
	for {
		f.mu.Lock()
		ln := f.ln
		closed := f.closed
		f.mu.Unlock()
		if closed || ln == nil {
			return
		}
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go f.handleExternal(conn)
	}
}

func (f *Forward) handleExternal(conn net.Conn) {
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}

	f.mu.Lock()
	mode := f.row.ModeOrDefault()
	f.mu.Unlock()
	if mode == model.ProxyForwardModeSocks5 {
		// SOCKS5 监听口按 RFC1928 接入（自己完成认证），不走票据 + open 流程。
		f.handleSocks5(conn)
		return
	}

	// 客户端授权校验：**必须在登记 pending 与发送 open 之前**。
	//
	// 未授权的连接若能走到发 open，后端就会为它拨一次目标——未经认证的连接
	// 洪水就能让受害主机持续对内网目标发起拨号（资源耗尽 + 借受害主机做
	// 间接端口扫描）。校验在前，攻击流量根本到不了后端。
	//
	// 票据绑定源 IP：转发通道保持字节透明，外部客户端仍是裸 TCP，连上即用，
	// HTTP/SSH/mstsc 全部照常，不需要在协议首行插入任何东西。
	ticket, ok := f.mgr.clientKeys.consumeGrantTicket(remoteIPOf(conn), f.row.Id)
	if !ok {
		_ = conn.Close()
		return
	}
	// 节点自探测的观察者（外部客户端连接为 nil）：按被消费的票据关联。
	probe := f.probeFor(ticket)

	f.mu.Lock()
	status := f.row.Status
	closed := f.closed
	exitMode := f.row.ExitModeOrDefault()
	target := f.row.Target
	f.mu.Unlock()
	if closed || status != model.ProxyForwardActive {
		_ = conn.Close()
		return
	}
	// worker / upstream 出口不需要后门：代理节点自己拨目标（固定目标模式）。
	if exitMode != model.ProxyForwardExitBeacon {
		f.handleFixedDirect(conn, exitMode, target, probe)
		return
	}

	f.mu.Lock()
	if f.closed || f.ln == nil || f.row.Status != model.ProxyForwardActive || f.control == nil || len(f.pending) >= f.mgr.cfg.MaxPending {
		f.mu.Unlock()
		_ = conn.Close()
		return
	}
	ctrl := f.control
	token := util.RandomKey(32)
	// 本 stream 的一次性帧密钥：与 token 一起经控制帧下发给后端。
	// 后端用它加解密该 stream 的双向数据帧，无需任何部署级共享密钥。
	streamKey := util.RandomHex(16)
	p := &pendingClient{conn: conn, gen: ctrl.gen, streamKey: streamKey, probe: probe}
	f.pending[token] = p
	f.mu.Unlock()

	select {
	case ctrl.sendCh <- openFrameFor(ctrl.peerCipherVer, false, token, streamKey, ""):
	case <-ctrl.done:
		f.removePending(token, p)
		_ = conn.Close()
		return
	default:
		f.removePending(token, p)
		_ = conn.Close()
		return
	}
	time.AfterFunc(pendingTTL, func() { f.expirePending(token, p) })
}

// removePending 删除一个 pending（仅当它仍是当前登记项时），幂等。
func (f *Forward) removePending(token string, p *pendingClient) {
	f.mu.Lock()
	if cur := f.pending[token]; cur == p {
		delete(f.pending, token)
	}
	f.mu.Unlock()
}

func (f *Forward) expirePending(token string, p *pendingClient) {
	f.mu.Lock()
	cur := f.pending[token]
	matched := cur == p
	if matched {
		delete(f.pending, token)
	}
	f.mu.Unlock()
	if matched {
		p.abort("等待数据通道超时")
	}
}

// stop 关闭转发资源（不修改数据库状态）。
func (f *Forward) stop(code int, reason string) {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	ln := f.ln
	f.ln = nil
	ctrl := f.control
	f.control = nil
	pending := f.pending
	f.pending = make(map[string]*pendingClient)
	streams := f.streams
	f.streams = make(map[streamCloser]struct{})
	f.mu.Unlock()

	if ln != nil {
		_ = ln.Close()
	}
	if ctrl != nil {
		ctrl.closeWithCode(code, reason)
	}
	for _, p := range pending {
		p.abort("转发已关闭")
	}
	for s := range streams {
		s.close()
	}
}

// registerProbe 登记一个探测观察者，返回接收配对结果的通道（缓冲 1、非阻塞投递）。
//
// 键是探测为自身签发的票据；必须在拨号前登记——监听侧处理连接与登记之间
// 没有先后保证，登记晚了就会错过通知。
func (f *Forward) registerProbe(ticket string) chan error {
	ch := make(chan error, 1)
	f.mu.Lock()
	if f.probes == nil {
		f.probes = make(map[string]chan error)
	}
	f.probes[ticket] = ch
	f.mu.Unlock()
	return ch
}

// unregisterProbe 移除探测观察者（探测结束或超时后调用）。
func (f *Forward) unregisterProbe(ticket string) {
	f.mu.Lock()
	delete(f.probes, ticket)
	f.mu.Unlock()
}

// probeFor 按票据取探测观察者；没有时返回 nil（外部客户端连接）。
func (f *Forward) probeFor(ticket string) chan error {
	f.mu.Lock()
	ch := f.probes[ticket]
	f.mu.Unlock()
	return ch
}

// notifyProbe 向观察者投递结果；nil 表示配对成功（目标可达）。无观察者时是空操作。
func notifyProbe(ch chan error, err error) {
	if ch == nil {
		return
	}
	select {
	case ch <- err:
	default:
	}
}

// removeStream 从转发统计中移除一个数据 stream。
func (f *Forward) removeStream(s streamCloser) {
	f.mu.Lock()
	delete(f.streams, s)
	f.mu.Unlock()
}

// HandleWS 是隧道 WebSocket 入口：type=t 控制侧，type=d 数据侧。
func (m *Manager) HandleWS(c *gin.Context) {
	switch c.Query("type") {
	case "t":
		m.handleControl(c)
	case "d":
		m.handleData(c)
	default:
		c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "隧道无效"})
	}
}

// upgrader 与 pty/nc 一致：数据面对端不是浏览器，忽略 Origin 校验。
var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(*http.Request) bool { return true },
}
