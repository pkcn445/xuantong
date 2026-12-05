package forward

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// SOCKS5 协议常量（RFC 1928 / RFC 1929）。
const (
	socks5Version = 0x05

	socks5MethodNoAuth       = 0x00 // 无认证（仅当来源 IP 持有效票据时允许）
	socks5MethodUserPass     = 0x02 // 用户名/口令（RFC 1929）
	socks5MethodNoAcceptable = 0xFF

	socks5AuthVersion = 0x01 // RFC 1929 子协商版本
	socks5AuthOK      = 0x00
	socks5AuthFailed  = 0x01

	socks5CmdConnect = 0x01

	socks5AtypIPv4   = 0x01
	socks5AtypDomain = 0x03
	socks5AtypIPv6   = 0x04

	socks5ReplySucceeded          = 0x00
	socks5ReplyGeneralFailure     = 0x01
	socks5ReplyNotAllowed         = 0x02
	socks5ReplyNetworkUnreachable = 0x03
	socks5ReplyHostUnreachable    = 0x04
	socks5ReplyConnectionRefused  = 0x05
	socks5ReplyTTLExpired         = 0x06
	socks5ReplyCmdNotSupported    = 0x07
	socks5ReplyAtypNotSupported   = 0x08

	// socks5MaxFieldLen 是 SOCKS5 里「长度前缀为 1 字节」的字段上限。
	socks5MaxFieldLen = 255

	// socks5ReplyNoReply 是本端内部哨兵：协商阶段失败时不再补发 SOCKS 应答
	// （方法协商已回 0xFF、认证失败已回 RFC1929 状态，继续写会污染协议流）。
	socks5ReplyNoReply = 0xFF
)

// SOCKS5 监听口的运行参数。
const (
	// socks5NegotiateTimeout 限制「方法协商 + 认证 + 请求」的最长耗时：
	// 公开端口上不允许半开连接长期挂起。
	socks5NegotiateTimeout = 10 * time.Second
	// socks5DialTimeout 是 worker 出口本机拨目标、以及连上游代理节点的超时。
	socks5DialTimeout = 10 * time.Second
)

// errSocks5Auth 表示 SOCKS5 认证失败。
var errSocks5Auth = errors.New("SOCKS5 认证失败")

// socks5Session 是一条 SOCKS5 连接处理期间用到的转发快照。
//
// 快照里带上客户端凭据明文与出口模式：协商与出口分派不再反复加锁读 f.row，
// 也避免与列表/关闭路径的字段写入竞争。
type socks5Session struct {
	f         *Forward
	row       model.ProxyForward
	clientKey string
}

// snapshotSocks5Session 取一条转发的处理快照。
func (f *Forward) snapshotSocks5Session() socks5Session {
	f.mu.Lock()
	row := f.row
	f.mu.Unlock()
	return socks5Session{
		f:         f,
		row:       row,
		clientKey: clientKeyOfForward(&row, f.mgr.cfg.LocalKey),
	}
}

// handleSocks5 处理一条 SOCKS5 监听口连接（mode=socks5）。
//
// 固定模式（mode=port）的监听口保持裸 TCP 透明 + 源 IP 票据，不进入本函数。
func (f *Forward) handleSocks5(conn net.Conn) {
	s := f.snapshotSocks5Session()
	target, rep := s.negotiate(conn)
	if rep != socks5ReplySucceeded {
		if rep != socks5ReplyNoReply {
			_ = writeSocks5Reply(conn, rep)
		}
		_ = conn.Close()
		return
	}
	switch s.row.ExitModeOrDefault() {
	case model.ProxyForwardExitWorker:
		s.exitWorker(conn, target)
	case model.ProxyForwardExitUpstream:
		s.exitUpstream(conn, target)
	default:
		s.exitBeacon(conn, target)
	}
}

// negotiate 完成方法协商、认证与 CONNECT 请求解析，返回目标 host:port。
//
// 返回 rep==socks5ReplySucceeded 表示成功；其它值是需要回给客户端的 REP，
// socks5ReplyNoReply 表示本端已按子协议回过错误、调用方只需关闭连接。
func (s *socks5Session) negotiate(conn net.Conn) (string, byte) {
	_ = conn.SetDeadline(time.Now().Add(socks5NegotiateTimeout))

	// 方法协商：只接受 0x02（用户名/口令）与 0x00（来源 IP 持有效票据）。
	var head [2]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return "", socks5ReplyNoReply
	}
	if head[0] != socks5Version {
		return "", socks5ReplyNoReply
	}
	count := int(head[1])
	if count == 0 {
		_, _ = conn.Write([]byte{socks5Version, socks5MethodNoAcceptable})
		return "", socks5ReplyNoReply
	}
	methods := make([]byte, count)
	if _, err := io.ReadFull(conn, methods); err != nil {
		return "", socks5ReplyNoReply
	}
	hasUserPass, hasNoAuth := false, false
	for _, m := range methods {
		switch m {
		case socks5MethodUserPass:
			hasUserPass = true
		case socks5MethodNoAuth:
			hasNoAuth = true
		}
	}

	// 优先用户名/口令：它自带凭据、不依赖来源 IP 绑定，比票据更强。
	// 只有客户端没有提供 0x02 时才考虑票据路径，避免白白消费一张票。
	method := byte(socks5MethodNoAcceptable)
	switch {
	case hasUserPass:
		method = socks5MethodUserPass
	case hasNoAuth && s.f.mgr.clientKeys.consumeGrant(remoteIPOf(conn), s.row.Id):
		method = socks5MethodNoAuth
	}
	if _, err := conn.Write([]byte{socks5Version, method}); err != nil {
		return "", socks5ReplyNoReply
	}
	if method == socks5MethodNoAcceptable {
		return "", socks5ReplyNoReply
	}
	if method == socks5MethodUserPass {
		if err := s.auth(conn); err != nil {
			return "", socks5ReplyNoReply
		}
	}

	return readSocks5Request(conn)
}

// auth 完成 RFC 1929 用户名/口令子协商。
//
// 用户名必须是转发 ID、口令必须是该转发的外部客户端凭据（常量时间比较）。
// 存量转发没有客户端凭据时按未授权处理，不回落无鉴权。
func (s *socks5Session) auth(conn net.Conn) error {
	var head [2]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return err
	}
	if head[0] != socks5AuthVersion || head[1] == 0 {
		return errSocks5Auth
	}
	username := make([]byte, int(head[1]))
	if _, err := io.ReadFull(conn, username); err != nil {
		return err
	}
	var passLen [1]byte
	if _, err := io.ReadFull(conn, passLen[:]); err != nil {
		return err
	}
	if passLen[0] == 0 {
		return errSocks5Auth
	}
	password := make([]byte, int(passLen[0]))
	if _, err := io.ReadFull(conn, password); err != nil {
		return err
	}
	ok := subtle.ConstantTimeCompare(username, []byte(s.row.Id)) == 1
	if ok {
		ok = s.clientKey != "" && subtle.ConstantTimeCompare(password, []byte(s.clientKey)) == 1
	}
	if !ok {
		_, _ = conn.Write([]byte{socks5AuthVersion, socks5AuthFailed})
		return errSocks5Auth
	}
	_, err := conn.Write([]byte{socks5AuthVersion, socks5AuthOK})
	return err
}

// readSocks5Request 读取并解析 SOCKS5 请求（仅 CONNECT）。
//
// 即使命令不受支持，也先完整读取地址与端口再回应：带未读数据的连接被关闭会
// 触发 TCP RST，可能把我们刚写出的拒绝应答丢掉（客户端看到的是连接被强制
// 关闭而不是 REP=0x07）。
func readSocks5Request(conn net.Conn) (string, byte) {
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return "", socks5ReplyNoReply
	}
	if head[0] != socks5Version {
		return "", socks5ReplyNoReply
	}
	host, rep := readSocks5Addr(conn, head[3])
	if rep != socks5ReplySucceeded {
		return "", rep
	}
	var portRaw [2]byte
	if _, err := io.ReadFull(conn, portRaw[:]); err != nil {
		return "", socks5ReplyNoReply
	}
	port := binary.BigEndian.Uint16(portRaw[:])
	if head[1] != socks5CmdConnect {
		// 只支持 TCP CONNECT：BIND / UDP ASSOCIATE 明确回 Command not supported。
		return "", socks5ReplyCmdNotSupported
	}
	if host == "" || port == 0 {
		return "", socks5ReplyGeneralFailure
	}
	// 目标会作为控制帧 open 的第 4 段下发：段分隔符与控制字符都必须拒绝，
	// 否则后门侧解析出的目标会被注入额外段。
	if strings.ContainsAny(host, "|\r\n\x00") {
		return "", socks5ReplyGeneralFailure
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port))), socks5ReplySucceeded
}

// readSocks5Addr 按地址类型读取目标地址（不含端口）。
func readSocks5Addr(conn net.Conn, atyp byte) (string, byte) {
	switch atyp {
	case socks5AtypIPv4:
		raw := make([]byte, net.IPv4len)
		if _, err := io.ReadFull(conn, raw); err != nil {
			return "", socks5ReplyNoReply
		}
		return net.IP(raw).String(), socks5ReplySucceeded
	case socks5AtypIPv6:
		raw := make([]byte, net.IPv6len)
		if _, err := io.ReadFull(conn, raw); err != nil {
			return "", socks5ReplyNoReply
		}
		return net.IP(raw).String(), socks5ReplySucceeded
	case socks5AtypDomain:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			return "", socks5ReplyNoReply
		}
		if n[0] == 0 {
			return "", socks5ReplyGeneralFailure
		}
		raw := make([]byte, int(n[0]))
		if _, err := io.ReadFull(conn, raw); err != nil {
			return "", socks5ReplyNoReply
		}
		return string(raw), socks5ReplySucceeded
	default:
		return "", socks5ReplyAtypNotSupported
	}
}

// writeSocks5Reply 回一条 SOCKS5 应答：BND.ADDR/BND.PORT 固定为 0.0.0.0:0
// （代理节点不感知真实绑定地址，客户端也不需要它）。
func writeSocks5Reply(conn net.Conn, rep byte) error {
	_, err := conn.Write([]byte{socks5Version, rep, 0, socks5AtypIPv4, 0, 0, 0, 0, 0, 0})
	return err
}

// exitBeacon 是 exit_mode=beacon 的 CONNECT 流程：登记 pending（带目标）→
// 控制帧 open 下发目标 → 等数据 WS 配对成功 → 回成功应答 → 双向泵。
func (s *socks5Session) exitBeacon(conn net.Conn, target string) {
	f := s.f
	f.mu.Lock()
	if f.closed || f.control == nil || f.row.Status != model.ProxyForwardActive ||
		len(f.pending) >= f.mgr.cfg.MaxPending || len(f.streams) >= f.mgr.cfg.MaxStreams {
		f.mu.Unlock()
		_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		_ = conn.Close()
		return
	}
	ctrl := f.control
	token := util.RandomKey(32)
	// 本 stream 的一次性帧密钥：与 token 一起经控制帧下发给后门。
	streamKey := util.RandomHex(16)
	p := &pendingClient{
		conn:      conn,
		gen:       ctrl.gen,
		streamKey: streamKey,
		socks5:    true,
		target:    target,
		ready:     make(chan *stream, 1),
		fail:      make(chan string, 1),
	}
	f.pending[token] = p
	f.mu.Unlock()

	sent := false
	select {
	case ctrl.sendCh <- openFrameFor(ctrl.peerCipherVer, true, token, streamKey, target):
		sent = true
	case <-ctrl.done:
	default:
	}
	if !sent {
		f.removePending(token, p)
		_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		_ = conn.Close()
		return
	}

	timer := time.NewTimer(pendingTTL)
	defer timer.Stop()
	select {
	case st := <-p.ready:
		// 数据通道已就绪：先补 SOCKS5 成功应答，再开始双向泵——目标数据
		// 绝不能抢在应答之前写进客户端连接。
		if err := writeSocks5Reply(conn, socks5ReplySucceeded); err != nil {
			st.close()
			return
		}
		_ = conn.SetDeadline(time.Time{})
		st.start()
	case <-p.fail:
		// 后门目标拨号失败（error 帧）或控制连接断开：回 Connection refused。
		_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		_ = conn.Close()
	case <-timer.C:
		f.removePending(token, p)
		_ = writeSocks5Reply(conn, socks5ReplyTTLExpired)
		_ = conn.Close()
	}
}

// exitWorker 是 exit_mode=worker 的 CONNECT 流程：代理节点本机拨目标，
// 成功即回成功应答。不依赖后门，因此没有控制隧道也能工作。
func (s *socks5Session) exitWorker(conn net.Conn, target string) {
	if !s.f.hasStreamCapacity() {
		_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		_ = conn.Close()
		return
	}
	tconn, err := net.DialTimeout("tcp", target, socks5DialTimeout)
	if err != nil {
		_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		_ = conn.Close()
		return
	}
	if err := writeSocks5Reply(conn, socks5ReplySucceeded); err != nil {
		_ = tconn.Close()
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})
	s.f.startDirectStream(conn, tconn)
}

// exitUpstream 是 exit_mode=upstream 的 CONNECT 流程：向上游代理节点的
// SOCKS5 出口发 CONNECT，把上游应答的 REP 原样回给客户端后转发。
func (s *socks5Session) exitUpstream(conn net.Conn, target string) {
	if !s.f.hasStreamCapacity() {
		_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		_ = conn.Close()
		return
	}
	upConn, rep, err := s.f.mgr.dialThroughUpstream(s.row.UpstreamLinkID, target, socks5DialTimeout)
	if err != nil {
		if rep != socks5ReplySucceeded {
			_ = writeSocks5Reply(conn, rep)
		} else {
			_ = writeSocks5Reply(conn, socks5ReplyConnectionRefused)
		}
		_ = conn.Close()
		if upConn != nil {
			_ = upConn.Close()
		}
		return
	}
	if err := writeSocks5Reply(conn, socks5ReplySucceeded); err != nil {
		_ = upConn.Close()
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})
	_ = upConn.SetDeadline(time.Time{})
	s.f.startDirectStream(conn, upConn)
}

// hasStreamCapacity 判断转发是否还能再承载一条数据流。
func (f *Forward) hasStreamCapacity() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.closed && len(f.streams) < f.mgr.cfg.MaxStreams
}

// ---------- 固定转发的直连出口 ----------

// handleFixedDirect 处理固定目标转发（mode=port）在 worker / upstream 出口下的
// 一条外部连接。
//
// 固定目标的监听口保持字节透明：外部客户端仍是裸 TCP（先凭来源 IP 票据换票），
// 代理节点按出口直接拨目标，不经过 SOCKS5 应答。beacon 出口仍走控制帧 + 数据
// WS 流程（见 handleExternal）。
//
// probe 是节点自探测的观察者通道（外部客户端连接为 nil）：拨号成功即目标可达。
func (f *Forward) handleFixedDirect(conn net.Conn, exitMode, target string, probe chan error) {
	if !f.hasStreamCapacity() {
		notifyProbe(probe, errors.New("转发并发已达上限"))
		_ = conn.Close()
		return
	}
	switch exitMode {
	case model.ProxyForwardExitWorker:
		tconn, err := net.DialTimeout("tcp", target, socks5DialTimeout)
		if err != nil {
			notifyProbe(probe, fmt.Errorf("目标不可达：%v", err))
			_ = conn.Close()
			return
		}
		notifyProbe(probe, nil)
		f.startDirectStream(conn, tconn)
	case model.ProxyForwardExitUpstream:
		upConn, _, err := f.mgr.dialThroughUpstream(f.row.UpstreamLinkID, target, socks5DialTimeout)
		if err != nil {
			// 上游错误原文可能带通道细节，只回可读结论。
			notifyProbe(probe, errors.New("经上游通道拨目标失败"))
			_ = conn.Close()
			if upConn != nil {
				_ = upConn.Close()
			}
			return
		}
		notifyProbe(probe, nil)
		f.startDirectStream(conn, upConn)
	default:
		notifyProbe(probe, errors.New("转发出口方式不支持"))
		_ = conn.Close()
	}
}

// ---------- SOCKS5 客户端 ----------

// socks5ClientAuth 以 SOCKS5 客户端身份完成方法协商与（必要时）RFC1929 认证。
//
// 同时提供 0x00 与 0x02：代理节点优先 0x02；对端若只支持无认证则跳过认证。
// 返回错误表示握手失败（不区分「服务器拒绝」与「网络错误」以外的原因）。
func socks5ClientAuth(conn net.Conn, username, password string) error {
	if _, err := conn.Write([]byte{socks5Version, 2, socks5MethodNoAuth, socks5MethodUserPass}); err != nil {
		return err
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return err
	}
	if resp[0] != socks5Version {
		return fmt.Errorf("SOCKS5 版本不匹配（0x%02x）", resp[0])
	}
	switch resp[1] {
	case socks5MethodNoAuth:
		return nil
	case socks5MethodUserPass:
		if len(username) == 0 || len(username) > socks5MaxFieldLen || len(password) == 0 || len(password) > socks5MaxFieldLen {
			return errSocks5Auth
		}
		req := make([]byte, 0, 3+len(username)+len(password))
		req = append(req, socks5AuthVersion, byte(len(username)))
		req = append(req, username...)
		req = append(req, byte(len(password)))
		req = append(req, password...)
		if _, err := conn.Write(req); err != nil {
			return err
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			return err
		}
		if authResp[1] != socks5AuthOK {
			return errSocks5Auth
		}
		return nil
	default:
		return fmt.Errorf("SOCKS5 服务端不接受认证方式（0x%02x）", resp[1])
	}
}

// socks5ClientConnect 以 SOCKS5 客户端身份发 CONNECT 并读取应答，返回 REP。
//
// REP 非 0 表示上游拒绝（地址不可达等）；错误表示协议层失败。
func socks5ClientConnect(conn net.Conn, target string) (byte, error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil || host == "" {
		return 0, fmt.Errorf("目标地址非法：%q", target)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("目标端口非法：%q", target)
	}
	req := []byte{socks5Version, socks5CmdConnect, 0}
	ip := net.ParseIP(host)
	switch {
	case ip != nil && ip.To4() != nil:
		req = append(req, socks5AtypIPv4)
		req = append(req, ip.To4()...)
	case ip != nil:
		req = append(req, socks5AtypIPv6)
		req = append(req, ip.To16()...)
	default:
		if len(host) > 255 {
			return 0, fmt.Errorf("目标域名过长：%q", host)
		}
		req = append(req, socks5AtypDomain, byte(len(host)))
		req = append(req, host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return 0, err
	}

	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return 0, err
	}
	if head[0] != socks5Version {
		return 0, fmt.Errorf("SOCKS5 应答版本不匹配（0x%02x）", head[0])
	}
	// 无论成功失败都还有 BND.ADDR/BND.PORT 要消费，否则后续字节流会错位。
	switch head[3] {
	case socks5AtypIPv4:
		if _, err := io.ReadFull(conn, make([]byte, net.IPv4len+2)); err != nil {
			return head[1], err
		}
	case socks5AtypIPv6:
		if _, err := io.ReadFull(conn, make([]byte, net.IPv6len+2)); err != nil {
			return head[1], err
		}
	case socks5AtypDomain:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			return head[1], err
		}
		if _, err := io.ReadFull(conn, make([]byte, int(n[0])+2)); err != nil {
			return head[1], err
		}
	default:
		return head[1], fmt.Errorf("SOCKS5 应答地址类型非法（0x%02x）", head[3])
	}
	return head[1], nil
}

// ---------- 直连数据流 ----------

// directStream 是「代理节点本机直连目标」与「经上游链路转发」的数据流：
// 没有后门数据 WS，两个 net.Conn 直接对接。
type directStream struct {
	f *Forward
	a net.Conn
	b net.Conn

	mu        sync.Mutex
	done      int
	closeOnce sync.Once
}

// startDirectStream 把外部连接与目标（或上游）连接对接成双向管道，并登记到
// 转发的活动流表（参与并发上限、流量统计与统一关闭）。
func (f *Forward) startDirectStream(external, target net.Conn) {
	s := &directStream{f: f, a: external, b: target}
	f.mu.Lock()
	if f.closed || len(f.streams) >= f.mgr.cfg.MaxStreams {
		f.mu.Unlock()
		_ = external.Close()
		_ = target.Close()
		return
	}
	f.streams[s] = struct{}{}
	f.mu.Unlock()

	go s.pipe(target, external, &f.bytesIn)
	go s.pipe(external, target, &f.bytesOut)
}

// pipe 单向搬运：src -> dst，同时累计转发流量。
func (s *directStream) pipe(dst, src net.Conn, counter *int64) {
	defer s.markDone()
	buf := make([]byte, frameChunk)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
			atomic.AddInt64(counter, int64(n))
		}
		if err != nil {
			if err == io.EOF {
				closeWrite(dst)
			} else {
				s.close()
			}
			return
		}
	}
}

// markDone 记录一个方向结束；两个方向都结束（或单边超时兜底）时关闭整条流。
func (s *directStream) markDone() {
	s.mu.Lock()
	s.done++
	done := s.done
	s.mu.Unlock()
	if done >= 2 {
		s.close()
		return
	}
	time.AfterFunc(lingeringPeriod, s.close)
}

// close 幂等关闭两端连接并从转发统计中移除。
func (s *directStream) close() {
	s.closeOnce.Do(func() {
		_ = s.a.Close()
		_ = s.b.Close()
		s.f.removeStream(s)
	})
}

// closeWriter 是支持半关闭的连接（*net.TCPConn 与互联通道的包装连接）。
type closeWriter interface{ CloseWrite() error }

// closeWrite 尽力把写方向半关闭（不支持半关闭的连接忽略）。
func closeWrite(conn net.Conn) {
	if cw, ok := conn.(closeWriter); ok {
		_ = cw.CloseWrite()
	}
}
