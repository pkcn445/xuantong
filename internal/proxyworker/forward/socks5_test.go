package forward

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/pkg/model"
)

// createForwardWith 建一条指定模式矩阵的转发，返回创建结果与监听端口。
func createForwardWith(t *testing.T, mgr *Manager, id, mode, exitMode, target, upstreamLinkID string) (*CreateResult, int) {
	t.Helper()
	port := freePort(t)
	res, err := mgr.Create(CreateRequest{
		ForwardID: id, ListenerWorker: "http1", HostID: "h1",
		HostName: "victim", HostIP: "127.0.0.1", HostOS: "linux",
		CreatedBy: "admin", ListenPort: port, Target: target,
		Mode: mode, ExitMode: exitMode, UpstreamLinkID: upstreamLinkID,
	})
	if err != nil {
		t.Fatalf("创建转发 %s（mode=%s exit=%s）失败：%v", id, mode, exitMode, err)
	}
	return res, port
}

// dialTCP 连接本机端口。
func dialTCP(t *testing.T, port int) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("连接转发端口失败：%v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return conn
}

// readSocks5Reply 读取一条 SOCKS5 应答并返回 REP（消费 BND.ADDR/BND.PORT）。
func readSocks5Reply(t *testing.T, conn net.Conn) byte {
	t.Helper()
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		t.Fatalf("读取 SOCKS5 应答失败：%v", err)
	}
	if head[0] != socks5Version {
		t.Fatalf("SOCKS5 应答版本 = 0x%02x", head[0])
	}
	switch head[3] {
	case socks5AtypIPv4:
		if _, err := io.ReadFull(conn, make([]byte, net.IPv4len+2)); err != nil {
			t.Fatalf("读取 BND 失败：%v", err)
		}
	case socks5AtypDomain:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			t.Fatalf("读取 BND 域名长度失败：%v", err)
		}
		if _, err := io.ReadFull(conn, make([]byte, int(n[0])+2)); err != nil {
			t.Fatalf("读取 BND 失败：%v", err)
		}
	case socks5AtypIPv6:
		if _, err := io.ReadFull(conn, make([]byte, net.IPv6len+2)); err != nil {
			t.Fatalf("读取 BND 失败：%v", err)
		}
	default:
		t.Fatalf("SOCKS5 应答地址类型非法：0x%02x", head[3])
	}
	return head[1]
}

// socks5AuthenticateOK 在连接上完成 RFC1929 认证（断言成功）。
func socks5AuthenticateOK(t *testing.T, conn net.Conn, username, password string) {
	t.Helper()
	if _, err := conn.Write([]byte{socks5Version, 1, socks5MethodUserPass}); err != nil {
		t.Fatalf("发送方法协商失败：%v", err)
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil {
		t.Fatalf("读取方法协商失败：%v", err)
	}
	if method[1] != socks5MethodUserPass {
		t.Fatalf("服务端选择的方法 = 0x%02x，期望用户名/口令", method[1])
	}
	req := []byte{socks5AuthVersion, byte(len(username))}
	req = append(req, username...)
	req = append(req, byte(len(password)))
	req = append(req, password...)
	if _, err := conn.Write(req); err != nil {
		t.Fatalf("发送认证失败：%v", err)
	}
	var authResp [2]byte
	if _, err := io.ReadFull(conn, authResp[:]); err != nil {
		t.Fatalf("读取认证应答失败：%v", err)
	}
	if authResp[1] != socks5AuthOK {
		t.Fatalf("认证失败：status=0x%02x", authResp[1])
	}
}

// socks5ConnectOK 发送 CONNECT 并断言成功。
func socks5ConnectOK(t *testing.T, conn net.Conn, target string) {
	t.Helper()
	rep, err := socks5ClientConnect(conn, target)
	if err != nil {
		t.Fatalf("SOCKS5 CONNECT 失败：%v", err)
	}
	if rep != socks5ReplySucceeded {
		t.Fatalf("SOCKS5 CONNECT REP=0x%02x，期望成功", rep)
	}
}

// echoOnce 写入并读回等长字节。
func echoOnce(t *testing.T, conn net.Conn, payload string) {
	t.Helper()
	if _, err := conn.Write([]byte(payload)); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	buf := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("读取回显失败：%v", err)
	}
	if string(buf) != payload {
		t.Fatalf("回显 = %q，期望 %q", string(buf), payload)
	}
}

// TestSocks5WorkerExit 断言 exit_mode=worker 的 SOCKS5 转发：认证、CONNECT、
// 双向转发全部由代理节点本机完成（不需要后门）。
func TestSocks5WorkerExit(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForwardWith(t, mgr, "s5-worker", "socks5", "worker", "", "")

	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	socks5ConnectOK(t, conn, echoAddr)
	echoOnce(t, conn, "socks5-worker")

	// 域名目标（ATYP=0x03）：CONNECT localhost:<echo 端口>。
	host, portStr, _ := net.SplitHostPort(echoAddr)
	if host == "127.0.0.1" {
		conn2 := dialTCP(t, port)
		socks5AuthenticateOK(t, conn2, res.Row.Id, res.ClientKey)
		socks5ConnectOK(t, conn2, "localhost:"+portStr)
		echoOnce(t, conn2, "domain")
	}
}

// TestSocks5AuthFailures 断言认证失败路径：错误用户名/口令、无票据时请求无认证。
func TestSocks5AuthFailures(t *testing.T) {
	mgr, _ := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-auth", "socks5", "worker", "", "")

	authFailure := func(t *testing.T, username, password string) {
		t.Helper()
		conn := dialTCP(t, port)
		if _, err := conn.Write([]byte{socks5Version, 1, socks5MethodUserPass}); err != nil {
			t.Fatalf("发送方法协商失败：%v", err)
		}
		var method [2]byte
		if _, err := io.ReadFull(conn, method[:]); err != nil {
			t.Fatalf("读取方法协商失败：%v", err)
		}
		if method[1] != socks5MethodUserPass {
			t.Fatalf("服务端选择的方法 = 0x%02x", method[1])
		}
		req := []byte{socks5AuthVersion, byte(len(username))}
		req = append(req, username...)
		req = append(req, byte(len(password)))
		req = append(req, password...)
		if _, err := conn.Write(req); err != nil {
			t.Fatalf("发送认证失败：%v", err)
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			t.Fatalf("读取认证应答失败：%v", err)
		}
		if authResp[1] == socks5AuthOK {
			t.Fatalf("凭据 username=%q password=%q 不应通过认证", username, password)
		}
	}

	authFailure(t, res.Row.Id, "wrong-password")
	authFailure(t, "wrong-forward", res.ClientKey)

	// 只提供无认证且来源没有票据：方法协商回 0xFF 后关闭。
	conn := dialTCP(t, port)
	if _, err := conn.Write([]byte{socks5Version, 1, socks5MethodNoAuth}); err != nil {
		t.Fatalf("发送方法协商失败：%v", err)
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil {
		t.Fatalf("读取方法协商失败：%v", err)
	}
	if method[1] != socks5MethodNoAcceptable {
		t.Fatalf("无票据的无认证请求应被拒（0xFF），实际 0x%02x", method[1])
	}
}

// TestSocks5NoAuthWithTicket 断言「先换票后无认证接入」的票据路径。
func TestSocks5NoAuthWithTicket(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForwardWith(t, mgr, "s5-ticket", "socks5", "worker", "", "")

	if _, ok := mgr.clientKeys.issueTicket(res.Row.Id, res.ClientKey, "127.0.0.1"); !ok {
		t.Fatal("换票失败")
	}
	conn := dialTCP(t, port)
	if _, err := conn.Write([]byte{socks5Version, 1, socks5MethodNoAuth}); err != nil {
		t.Fatalf("发送方法协商失败：%v", err)
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil {
		t.Fatalf("读取方法协商失败：%v", err)
	}
	if method[1] != socks5MethodNoAuth {
		t.Fatalf("持票请求无认证应以 0x00 放行，实际 0x%02x", method[1])
	}
	socks5ConnectOK(t, conn, echoAddr)
	echoOnce(t, conn, "ticket")

	// 票据单次使用：再连一次（未换票）必须被拒。
	conn2 := dialTCP(t, port)
	if _, err := conn2.Write([]byte{socks5Version, 1, socks5MethodNoAuth}); err != nil {
		t.Fatalf("发送方法协商失败：%v", err)
	}
	var method2 [2]byte
	if _, err := io.ReadFull(conn2, method2[:]); err != nil {
		t.Fatalf("读取方法协商失败：%v", err)
	}
	if method2[1] != socks5MethodNoAcceptable {
		t.Fatalf("票据单次使用，第二次应以 0xFF 拒绝，实际 0x%02x", method2[1])
	}
}

// TestSocks5CommandsAndAtyp 断言 BIND/UDP 回 Command not supported、
// 未知地址类型回 Address type not supported。
func TestSocks5CommandsAndAtyp(t *testing.T) {
	mgr, _ := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-cmd", "socks5", "worker", "", "")

	rawRequest := func(t *testing.T, req []byte) byte {
		t.Helper()
		conn := dialTCP(t, port)
		socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
		if _, err := conn.Write(req); err != nil {
			t.Fatalf("发送请求失败：%v", err)
		}
		return readSocks5Reply(t, conn)
	}

	bindReq := []byte{socks5Version, 0x02, 0, socks5AtypIPv4, 127, 0, 0, 1, 0, 80}
	if rep := rawRequest(t, bindReq); rep != socks5ReplyCmdNotSupported {
		t.Fatalf("BIND 应回 Command not supported（0x07），实际 0x%02x", rep)
	}
	udpReq := []byte{socks5Version, 0x03, 0, socks5AtypIPv4, 0, 0, 0, 0, 0, 0}
	if rep := rawRequest(t, udpReq); rep != socks5ReplyCmdNotSupported {
		t.Fatalf("UDP ASSOCIATE 应回 0x07，实际 0x%02x", rep)
	}
	badAtyp := []byte{socks5Version, socks5CmdConnect, 0, 0x09}
	if rep := rawRequest(t, badAtyp); rep != socks5ReplyAtypNotSupported {
		t.Fatalf("未知地址类型应回 0x08，实际 0x%02x", rep)
	}
}

// TestSocks5WorkerTargetRefused 断言目标不可达时回 Connection refused（0x05）。
func TestSocks5WorkerTargetRefused(t *testing.T) {
	mgr, _ := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-refused", "socks5", "worker", "", "")
	deadPort := freePort(t)
	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	rep, err := socks5ClientConnect(conn, fmt.Sprintf("127.0.0.1:%d", deadPort))
	if err != nil {
		t.Fatalf("CONNECT 协议失败：%v", err)
	}
	if rep != socks5ReplyConnectionRefused {
		t.Fatalf("目标拒绝应回 0x05，实际 0x%02x", rep)
	}
}

// TestSocks5BeaconRoundTrip 断言 exit_mode=beacon 的 SOCKS5 转发：
// 目标经控制帧 open 第 4 段下发给假后门，数据 WS 配对后才回成功应答。
func TestSocks5BeaconRoundTrip(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForwardWith(t, mgr, "s5-beacon", "socks5", "beacon", "", "")
	fb := dialFakeBackdoorDynamic(t, wsBase, res.AccessKey)
	defer fb.Close()
	waitControlReady(t, mgr, res.Row.Id)

	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	socks5ConnectOK(t, conn, echoAddr)
	echoOnce(t, conn, "beacon-socks5")
}

// TestSocks5BeaconTargetError 断言后门 error 帧映射为 REP=0x05 并关闭连接。
func TestSocks5BeaconTargetError(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-beacon-err", "socks5", "beacon", "", "")
	fb := dialFakeBackdoorDynamic(t, wsBase, res.AccessKey)
	defer fb.Close()
	waitControlReady(t, mgr, res.Row.Id)

	deadPort := freePort(t)
	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	rep, err := socks5ClientConnect(conn, fmt.Sprintf("127.0.0.1:%d", deadPort))
	if err != nil {
		t.Fatalf("CONNECT 协议失败：%v", err)
	}
	if rep != socks5ReplyConnectionRefused {
		t.Fatalf("后门目标不可达应回 0x05，实际 0x%02x", rep)
	}
}

// TestSocks5BeaconNoControl 断言控制隧道不存在时立即回 Connection refused，
// 不把连接挂起到 10 秒超时。
func TestSocks5BeaconNoControl(t *testing.T) {
	mgr, _ := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-nocontrol", "socks5", "beacon", "", "")
	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	start := time.Now()
	rep, err := socks5ClientConnect(conn, "127.0.0.1:1")
	if err != nil {
		t.Fatalf("CONNECT 协议失败：%v", err)
	}
	if rep != socks5ReplyConnectionRefused {
		t.Fatalf("无控制隧道应回 0x05，实际 0x%02x", rep)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("无控制隧道时应立即失败，实际耗时 %v", elapsed)
	}
}

// TestFixedModeKeepsRawTCP 断言固定目标（mode=port）监听口不识别 SOCKS5：
// 发送的任意字节原样转发到目标。
func TestFixedModeKeepsRawTCP(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForwardWith(t, mgr, "fixed-raw", "port", "beacon", echoAddr, "")
	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	defer fb.Close()
	waitControlReady(t, mgr, res.Row.Id)

	grantForTest(t, mgr, res.Row.Id)
	conn := dialTCP(t, port)
	// 故意发送 SOCKS5 方法协商字节：固定模式不做协议识别，按透明字节转发。
	payload := string([]byte{socks5Version, 1, socks5MethodNoAuth})
	echoOnce(t, conn, payload)
}

// TestFixedModeWorkerExit 断言固定目标 + worker 出口：不依赖后门，本机拨目标。
func TestFixedModeWorkerExit(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForwardWith(t, mgr, "fixed-worker", "port", "worker", echoAddr, "")

	grantForTest(t, mgr, res.Row.Id)
	conn := dialTCP(t, port)
	echoOnce(t, conn, "fixed-worker")

	// 列表语义：worker 出口没有后门，控制隧道视为在线，状态 forwarding。
	views, err := mgr.List(false)
	if err != nil {
		t.Fatalf("列表失败：%v", err)
	}
	if len(views) != 1 || views[0].Status != StatusForwarding || !views[0].ControlConnected || views[0].Socks5 {
		t.Fatalf("worker 出口的列表状态异常：%+v", views)
	}
}

// TestOpenFrameSegments 断言 open 控制帧的段布局：
// 固定模式三段（无目标），SOCKS5 模式第 4 段为目标。
func TestOpenFrameSegments(t *testing.T) {
	cases := []struct {
		name   string
		peer   int
		socks5 bool
		target string
		want   string
	}{
		{"固定/旧后门", 0, false, "1.2.3.4:3389", "open|tok|key"},
		{"固定/cipherv3", ProxyCipherVersion, false, "1.2.3.4:3389", "open|tok|key|3"},
		{"socks5/旧后门", 0, true, "1.2.3.4:3389", "open|tok|key|1.2.3.4:3389"},
		{"socks5/cipherv3", ProxyCipherVersion, true, "a.com:443", "open|tok|key|a.com:443|3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := openFrameFor(tc.peer, tc.socks5, "tok", "key", tc.target)
			if got != tc.want {
				t.Fatalf("open 帧 = %q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestSocks5OpenFrameCarriesTarget 断言 SOCKS5 转发经控制帧把动态目标下发给后端。
func TestSocks5OpenFrameCarriesTarget(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-open", "socks5", "beacon", "", "")
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()

	// 只接控制 WS，不实现数据通道：读 open 帧后关闭控制连接。
	ws := dialRawControl(t, wsBase, res.AccessKey)
	defer ws.Close()

	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	go func() {
		_, _ = socks5ClientConnect(conn, echoAddr)
	}()

	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			t.Fatalf("读取控制帧失败：%v", err)
		}
		text := string(msg)
		if !strings.HasPrefix(text, "open|") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(text, "open|"), "|")
		if len(parts) != 3 {
			t.Fatalf("SOCKS5 open 帧段数 = %d，期望 3（token/key/target）：%q", len(parts), text)
		}
		if parts[2] != echoAddr {
			t.Fatalf("open 帧目标 = %q，期望 %q", parts[2], echoAddr)
		}
		return
	}
}

// dialRawControl 建立控制 WS 并完成 hello/ready 握手。
func dialRawControl(t *testing.T, wsBase, accessKey string) *websocket.Conn {
	t.Helper()
	u := wsBase + "?type=t&key=" + url.QueryEscape(accessKey)
	ws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("连接控制 WS 失败：%v", err)
	}
	if err := ws.WriteMessage(websocket.TextMessage, []byte("hello|proxyv1")); err != nil {
		t.Fatalf("发送 hello 失败：%v", err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := ws.ReadMessage()
	if err != nil || !strings.HasPrefix(string(msg), "ready|") {
		t.Fatalf("未收到 ready：msg=%q err=%v", string(msg), err)
	}
	_ = ws.SetReadDeadline(time.Time{})
	return ws
}

// TestSocks5IPv6Target 断言 ATYP=0x04（IPv6）目标可被解析与拨号。
func TestSocks5IPv6Target(t *testing.T) {
	ln, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("本机不支持 IPv6 回环，跳过")
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()

	mgr, _ := newTestManager(t)
	res, port := createForwardWith(t, mgr, "s5-ipv6", "socks5", "worker", "", "")
	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	socks5ConnectOK(t, conn, ln.Addr().String())
	echoOnce(t, conn, "ipv6")
}

// TestSocks5ForwardListFields 断言列表透出模式字段与 SOCKS5 标记。
func TestSocks5ForwardListFields(t *testing.T) {
	mgr, _ := newTestManager(t)
	createForwardWith(t, mgr, "s5-list", "socks5", "worker", "", "")
	views, err := mgr.List(false)
	if err != nil {
		t.Fatalf("列表失败：%v", err)
	}
	if len(views) != 1 {
		t.Fatalf("列表条数 = %d", len(views))
	}
	v := views[0]
	if v.Mode != model.ProxyForwardModeSocks5 || v.ExitMode != model.ProxyForwardExitWorker ||
		!v.Socks5 || v.RelayTransport != model.ProxyForwardRelayDirect || v.Target != "-" {
		t.Fatalf("列表模式字段异常：%+v", v)
	}
}

// TestSocks5MaxStreams 断言并发流上限生效（超限的连接被拒绝）。
func TestSocks5MaxStreams(t *testing.T) {
	mgr, _ := newTestManager(t)
	mgr.cfg.MaxStreams = 1
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForwardWith(t, mgr, "s5-max", "socks5", "worker", "", "")

	first := dialTCP(t, port)
	socks5AuthenticateOK(t, first, res.Row.Id, res.ClientKey)
	socks5ConnectOK(t, first, echoAddr)
	echoOnce(t, first, "first")

	second := dialTCP(t, port)
	socks5AuthenticateOK(t, second, res.Row.Id, res.ClientKey)
	rep, err := socks5ClientConnect(second, echoAddr)
	if err != nil {
		t.Fatalf("CONNECT 协议失败：%v", err)
	}
	if rep != socks5ReplyConnectionRefused {
		t.Fatalf("并发流超限应回 0x05，实际 0x%02x", rep)
	}
}
