package forward

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"xuantong/pkg/model"
)

// 端口探测的默认参数。
const (
	// defaultProbeTimeout 是「经转发探测目标」的缺省超时（RPC 未指定时）。
	defaultProbeTimeout = 10 * time.Second
	// minProbeTimeout 是探测超时的下限：再短会把正常的内网 RTT 误判为失败。
	minProbeTimeout = time.Second

	// probeCloseGrace 是探测连接「读到关闭」的观察窗口比探测超时多出的余量：
	// 让超时定时器先到期，避免两者同时就绪时 select 随机选分支。
	probeCloseGrace = 2 * time.Second
)

// PortProbeResult 是 ProbePort 的探测结果。
//
// Port=0 表示「推荐」：Port 为第一个可绑定端口，Available 恒为 true；
// Port>0 表示「检查」：Available 说明该端口当前是否可绑定，Reason 给出原因。
// TakenPorts 是节点当前占用的端口（active 转发监听 + 节点自身端口），供前端
// 提示「哪些口不能选」。
type PortProbeResult struct {
	Port       int
	Available  bool
	Reason     string
	PortMin    int
	PortMax    int
	TakenPorts []int
}

// ProbePort 探测转发监听端口。
//
// port=0：从节点内单调游标开始遍历 port_min..port_max（游标回绕），跳过已被
// active 转发占用的端口、节点自身端口（gRPC/数据面）与试绑失败的端口，返回
// 第一个可绑定端口。
//
// port>0：检查该端口是否可用；越界、节点保留端口、已转发占用、试绑失败都
// 返回 available=false 与可读原因。
//
// 探测即试绑：在 forward_bind 上 net.Listen 成功后立即 Close，**不长期占用
// 端口**。探测与真正创建之间存在竞态，创建时仍以真实绑定结果为准
// （失败回 bind_error 可读原因），探测结果只是提前提示。
func (m *Manager) ProbePort(port int) (PortProbeResult, error) {
	res := PortProbeResult{PortMin: m.cfg.PortMin, PortMax: m.cfg.PortMax}
	if m.cfg.PortMin < 1 || m.cfg.PortMax > 65535 || m.cfg.PortMin > m.cfg.PortMax {
		return res, fmt.Errorf("转发端口区间非法：%d–%d", m.cfg.PortMin, m.cfg.PortMax)
	}
	res.TakenPorts = m.takenPorts()
	if port > 0 {
		res.Port = port
		if reason := m.portUnavailableReason(port); reason != "" {
			res.Reason = reason
			return res, nil
		}
		res.Available = true
		return res, nil
	}
	if port < 0 {
		return res, fmt.Errorf("端口不能为负数：%d", port)
	}
	recommended, err := m.recommendPort()
	if err != nil {
		return res, err
	}
	res.Port = recommended
	res.Available = true
	return res, nil
}

// portUnavailableReason 返回端口不可用的原因；空串表示当前可绑定。
//
// 只做静态判定 + 一次瞬时试绑，不进入任何长期占用状态。
func (m *Manager) portUnavailableReason(port int) string {
	if port < m.cfg.PortMin || port > m.cfg.PortMax {
		return fmt.Sprintf("监听端口 %d 不在允许区间 %d–%d 内", port, m.cfg.PortMin, m.cfg.PortMax)
	}
	if _, ok := m.cfg.ReservedPorts[port]; ok {
		return fmt.Sprintf("监听端口 %d 与节点自身端口冲突", port)
	}
	m.mu.Lock()
	f := m.byPort[port]
	m.mu.Unlock()
	if f != nil {
		return fmt.Sprintf("监听端口 %d 已被转发 %s 占用", port, f.row.Id)
	}
	if err := m.tryBind(port); err != nil {
		return fmt.Sprintf("监听端口 %d 试绑失败：%v", port, err)
	}
	return ""
}

// tryBind 在转发绑定地址上试绑一个端口并立即释放。
func (m *Manager) tryBind(port int) error {
	addr := net.JoinHostPort(m.cfg.Bind, strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return ln.Close()
}

// recommendPort 从单调游标开始推荐第一个可绑定端口；游标回绕。
func (m *Manager) recommendPort() (int, error) {
	total := m.cfg.PortMax - m.cfg.PortMin + 1

	// 游标是纯内存的「上次推荐位置的下一个」，不是持久状态：进程重启后从
	// 区间下限重新开始也可以接受（推荐结果不要求跨重启稳定）。
	m.mu.Lock()
	cursor := m.probeCursor
	m.mu.Unlock()
	if cursor < m.cfg.PortMin || cursor > m.cfg.PortMax {
		cursor = m.cfg.PortMin
	}

	for i := 0; i < total; i++ {
		port := m.cfg.PortMin + (cursor-m.cfg.PortMin+i)%total
		if reason := m.portUnavailableReason(port); reason != "" {
			continue
		}
		next := port + 1
		if next > m.cfg.PortMax {
			next = m.cfg.PortMin
		}
		m.mu.Lock()
		m.probeCursor = next
		m.mu.Unlock()
		return port, nil
	}
	return 0, fmt.Errorf("端口区间 %d–%d 内没有可用端口", m.cfg.PortMin, m.cfg.PortMax)
}

// takenPorts 返回节点当前占用的端口（active 转发监听 + 节点自身端口），升序。
func (m *Manager) takenPorts() []int {
	m.mu.Lock()
	set := make(map[int]struct{}, len(m.byPort)+len(m.cfg.ReservedPorts))
	for port := range m.byPort {
		set[port] = struct{}{}
	}
	m.mu.Unlock()
	for port := range m.cfg.ReservedPorts {
		set[port] = struct{}{}
	}
	out := make([]int, 0, len(set))
	for port := range set {
		out = append(out, port)
	}
	sort.Ints(out)
	return out
}

// ProbeForwardTarget 探测一条 active 转发的目标可达性并测量往返时延
// （控制台「测试连通」与 TOP 编排的探测边用）。
//
// mode=socks5：以 SOCKS5 客户端身份连接本机监听口，走完整的认证
// （用户名=转发 ID、口令=客户端凭据）并 CONNECT 到 target。
//
// mode=port：target 必须是该转发自己的固定目标；节点为自身回连地址签发一张
// 票据、连接本机监听口，以「数据通道配对成功」为可达（beacon 出口），或以
// 「代理节点 / 上游拨号成功」为可达（worker / upstream 出口）。
//
// 两种模式的结果都反映「外部客户端经这条转发能否到达目标」的真实链路，
// 而不是简单的 TCP 端口探活。
func (m *Manager) ProbeForwardTarget(forwardID, target string, timeout time.Duration) (time.Duration, error) {
	target = strings.TrimSpace(target)
	host, port, err := net.SplitHostPort(target)
	if err != nil || strings.TrimSpace(host) == "" {
		return 0, fmt.Errorf("探测目标必须是 host:port：%q", target)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("探测目标端口非法：%q", target)
	}

	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	if timeout < minProbeTimeout {
		timeout = minProbeTimeout
	}

	f := m.lookup(forwardID)
	if f == nil {
		return 0, fmt.Errorf("转发不存在")
	}
	f.mu.Lock()
	status := f.row.Status
	closed := f.closed
	socks5 := f.row.IsSocks5()
	listenPort := f.row.ListenPort
	clientKey := clientKeyOfForward(&f.row, m.cfg.LocalKey)
	f.mu.Unlock()
	switch {
	case closed || status == model.ProxyForwardClosed:
		return 0, fmt.Errorf("转发已关闭")
	case status != model.ProxyForwardActive:
		return 0, fmt.Errorf("转发当前状态不可探测（%s）", status)
	case clientKey == "":
		return 0, fmt.Errorf("该转发没有外部客户端凭据（创建于接入鉴权之前），无法探测")
	}
	if !socks5 {
		return m.probeFixedForward(f, target, timeout)
	}

	// 以 SOCKS5 客户端身份连本机监听口：按绑定地址推导回环可达地址，
	// 绑定在通配地址时用 127.0.0.1（IPv6 通配用 ::1）。
	dialAddr := net.JoinHostPort(localDialHost(m.cfg.Bind), strconv.Itoa(listenPort))
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.Dial("tcp", dialAddr)
	if err != nil {
		return 0, fmt.Errorf("连接本机 SOCKS5 监听口失败：%w", err)
	}
	defer conn.Close()
	deadline := time.Now().Add(timeout)
	_ = conn.SetDeadline(deadline)

	if err := socks5ClientAuth(conn, forwardID, clientKey); err != nil {
		return 0, fmt.Errorf("SOCKS5 握手失败：%w", err)
	}
	start := time.Now()
	rep, err := socks5ClientConnect(conn, target)
	if err != nil {
		return 0, fmt.Errorf("SOCKS5 CONNECT 失败：%w", err)
	}
	if rep != socks5ReplySucceeded {
		return 0, fmt.Errorf("SOCKS5 CONNECT 被拒绝（REP=0x%02x）", rep)
	}
	return time.Since(start), nil
}

// probeFixedForward 探测一条 mode=port 的转发：节点为自身回连地址签发一张票据、
// 连接本机监听口，以「数据通道配对成功」为可达（beacon 出口），或以
// 「代理节点 / 上游拨号成功」为可达（worker / upstream 出口）。
//
// 探测不改变转发记录与状态；自签的票据与外部客户端换票走同一张表，
// 同样单次使用、绑定来源地址，只会被这条探测连接消费。
func (m *Manager) probeFixedForward(f *Forward, target string, timeout time.Duration) (time.Duration, error) {
	f.mu.Lock()
	status := f.row.Status
	closed := f.closed
	port := f.row.ListenPort
	own := f.row.Target
	clientKey := clientKeyOfForward(&f.row, m.cfg.LocalKey)
	f.mu.Unlock()
	switch {
	case closed || status == model.ProxyForwardClosed:
		return 0, fmt.Errorf("转发已关闭")
	case status != model.ProxyForwardActive:
		return 0, fmt.Errorf("转发当前状态不可探测（%s）", status)
	case clientKey == "":
		return 0, fmt.Errorf("该转发没有外部客户端凭据（创建于接入鉴权之前），无法探测")
	case target != own:
		return 0, fmt.Errorf("固定目标转发只能探测它自己的目标（%s）", own)
	}

	dialHost := localDialHost(m.cfg.Bind)
	ticket, ok := m.clientKeys.issueTicket(f.row.Id, clientKey, dialHost)
	if !ok {
		return 0, fmt.Errorf("签发探测票据失败")
	}
	// 观察者必须在拨号前登记：监听侧处理连接与登记之间没有先后保证。
	ch := f.registerProbe(ticket)
	defer f.unregisterProbe(ticket)
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(dialHost, strconv.Itoa(port)), timeout)
	if err != nil {
		return 0, fmt.Errorf("连接本机监听口失败：%w", err)
	}
	defer func() { _ = conn.Close() }()

	// 配对前连接上不会有数据：读到任何字节都说明节点在配对前关闭了连接
	// （控制连接缺失、转发未就绪等），此时观察者通道里没有结论。
	// 读截止时间放在探测超时之后：否则两者同时到期时 select 会随机选分支。
	closedCh := make(chan struct{})
	go func() {
		defer close(closedCh)
		_ = conn.SetReadDeadline(time.Now().Add(timeout + probeCloseGrace))
		_, _ = conn.Read(make([]byte, 1))
	}()

	start := time.Now()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-ch:
		if err != nil {
			return 0, err
		}
		return time.Since(start), nil
	case <-closedCh:
		// 关闭与通知可能同时到达：优先取观察者给出的原因。
		select {
		case err := <-ch:
			if err != nil {
				return 0, err
			}
			return time.Since(start), nil
		default:
		}
		if time.Since(start) >= timeout {
			return 0, fmt.Errorf("等待数据通道超时")
		}
		return 0, fmt.Errorf("代理节点在数据通道配对前关闭了连接（转发未就绪或控制连接缺失）")
	case <-timer.C:
		return 0, fmt.Errorf("等待数据通道超时")
	}
}

// localDialHost 返回一个可用于回连本机监听口的地址：绑定在通配地址时回落到
// 回环地址，绑定在具体地址时原样使用。
func localDialHost(bind string) string {
	bind = strings.TrimSpace(bind)
	switch bind {
	case "", "0.0.0.0":
		return "127.0.0.1"
	case "::", "[::]":
		return "::1"
	}
	if strings.Contains(bind, "%") {
		// IPv6 zone（fe80::1%eth0）不能用于回环探测。
		return "127.0.0.1"
	}
	return bind
}
