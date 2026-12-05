package forward

import (
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/pkg/model"
)

// newProbeManager 构造一个只用于端口探测的管理器（端口区间可定制）。
func newProbeManager(t *testing.T, min, max int, reserved map[int]struct{}) *Manager {
	t.Helper()
	setupDB(t)
	mgr := NewManager(Config{
		LocalKey: testLocalKey, Bind: "127.0.0.1",
		PublicAddr: "127.0.0.1:1", RoutePath: "/x", PublicHost: "127.0.0.1",
		PortMin: min, PortMax: max, ReservedPorts: reserved,
	})
	t.Cleanup(mgr.Shutdown)
	return mgr
}

// TestProbePortRecommend 断言推荐端口在区间内、跳过 active 转发与节点保留端口。
func TestProbePortRecommend(t *testing.T) {
	base := freePort(t)
	if base > 65535-100 {
		base = 40000
	}
	// 找一个连续 100 个端口都不被外部占用的窗口：逐个试绑确认。
	start := 0
	for candidate := base; candidate < base+200 && start == 0; candidate++ {
		ok := true
		var holders []net.Listener
		for p := candidate; p < candidate+100; p++ {
			ln, err := net.Listen("tcp", "127.0.0.1:"+itoaTest(p))
			if err != nil {
				ok = false
				break
			}
			holders = append(holders, ln)
		}
		for _, ln := range holders {
			_ = ln.Close()
		}
		if ok {
			start = candidate
		}
	}
	if start == 0 {
		t.Skip("找不到连续空闲端口窗口，跳过推荐测试")
	}
	end := start + 99

	// 保留一个节点自身端口（取区间尽头），再建一条 active 转发占用区间中的端口。
	reservedPort := end
	mgr := newProbeManager(t, start, end, map[int]struct{}{reservedPort: {}})

	req := CreateRequest{
		ForwardID: "probe-active", HostID: "h1", Target: "127.0.0.1:1",
		ListenPort: start + 1, Mode: "port", ExitMode: "worker",
	}
	if _, err := mgr.Create(req); err != nil {
		t.Fatalf("创建占位转发失败：%v", err)
	}

	res, err := mgr.ProbePort(0)
	if err != nil {
		t.Fatalf("推荐端口失败：%v", err)
	}
	if res.Port < start || res.Port > end {
		t.Fatalf("推荐端口 %d 越界（%d-%d）", res.Port, start, end)
	}
	if !res.Available {
		t.Fatalf("推荐端口应标记可用：%+v", res)
	}
	if res.Port == start+1 || res.Port == reservedPort {
		t.Fatalf("推荐端口 %d 不应是 active 转发或保留端口", res.Port)
	}
	if res.PortMin != start || res.PortMax != end {
		t.Fatalf("应答端口区间 = %d-%d", res.PortMin, res.PortMax)
	}
	taken := map[int]bool{}
	for _, p := range res.TakenPorts {
		taken[p] = true
	}
	if !taken[start+1] || !taken[reservedPort] {
		t.Fatalf("taken_ports 未包含 active 转发/保留端口：%v", res.TakenPorts)
	}

	// 游标单调：第二次推荐不应重复同一个端口（除非区间只剩它）。
	second, err := mgr.ProbePort(0)
	if err != nil {
		t.Fatalf("二次推荐失败：%v", err)
	}
	if second.Port == res.Port {
		t.Fatalf("游标未前进：两次推荐都是 %d", res.Port)
	}
}

// TestProbePortCheck 断言 port>0 的检查路径：越界、保留端口、active 转发、
// 外部占用与可用端口。
func TestProbePortCheck(t *testing.T) {
	base := freePort(t)
	if base > 65535-10 {
		base = 40000
	}
	mgr := newProbeManager(t, base, base+9, map[int]struct{}{base + 1: {}})

	// 越界。
	if res, err := mgr.ProbePort(1); err != nil || res.Available {
		t.Fatalf("越界端口应判不可用：res=%+v err=%v", res, err)
	} else if !strings.Contains(res.Reason, "不在允许区间") {
		t.Fatalf("越界原因不明确：%q", res.Reason)
	}
	// 节点保留端口。
	if res, _ := mgr.ProbePort(base + 1); res.Available {
		t.Fatalf("保留端口应判不可用：%+v", res)
	} else if !strings.Contains(res.Reason, "节点自身端口") {
		t.Fatalf("保留端口原因不明确：%q", res.Reason)
	}
	// active 转发占用。
	if _, err := mgr.Create(CreateRequest{
		ForwardID: "probe-check", HostID: "h1", Target: "127.0.0.1:1",
		ListenPort: base + 2, Mode: "port", ExitMode: "worker",
	}); err != nil {
		t.Fatalf("创建占位转发失败：%v", err)
	}
	if res, _ := mgr.ProbePort(base + 2); res.Available {
		t.Fatalf("已转发占用的端口应判不可用：%+v", res)
	} else if !strings.Contains(res.Reason, "已被转发") {
		t.Fatalf("占用原因不明确：%q", res.Reason)
	}
	// 外部进程占用。
	blocker, err := net.Listen("tcp", "127.0.0.1:"+itoaTest(base+3))
	if err != nil {
		t.Skipf("无法占用测试端口：%v", err)
	}
	defer blocker.Close()
	if res, _ := mgr.ProbePort(base + 3); res.Available {
		t.Fatalf("外部占用端口应判不可用：%+v", res)
	} else if !strings.Contains(res.Reason, "试绑失败") {
		t.Fatalf("试绑失败原因不明确：%q", res.Reason)
	}
	// 可用端口。
	if res, _ := mgr.ProbePort(base + 4); !res.Available {
		t.Fatalf("空闲端口应判可用：%+v", res)
	}
	// 检查不得长期占用端口：探测后应能真实绑定。
	ln, err := net.Listen("tcp", "127.0.0.1:"+itoaTest(base+4))
	if err != nil {
		t.Fatalf("探测后端口未释放：%v", err)
	}
	_ = ln.Close()
}

// TestProbePortRangeExhausted 断言区间内无可绑端口时返回可读错误。
func TestProbePortRangeExhausted(t *testing.T) {
	port := freePort(t)
	blocker, err := net.Listen("tcp", "127.0.0.1:"+itoaTest(port))
	if err != nil {
		t.Skipf("无法占用测试端口：%v", err)
	}
	defer blocker.Close()
	mgr := newProbeManager(t, port, port, nil)
	if _, err := mgr.ProbePort(0); err == nil {
		t.Fatal("端口区间被占满时应返回错误")
	}
}

// TestProbeForwardTarget 断言经 SOCKS5 转发的目标探测，以及固定目标转发探测自身目标。
func TestProbeForwardTarget(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	socksRes, _ := createForwardWith(t, mgr, "probe-s5", "socks5", "worker", "", "")
	fixedRes, _ := createForwardWith(t, mgr, "probe-fixed", "port", "worker", echoAddr, "")
	deadAddr := "127.0.0.1:" + itoaTest(freePort(t))
	deadRes, _ := createForwardWith(t, mgr, "probe-fixed-dead", "port", "worker", deadAddr, "")

	// SOCKS5 成功：RTT 可度量。
	rtt, err := mgr.ProbeForwardTarget(socksRes.Row.Id, echoAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("探测成功路径失败：%v", err)
	}
	if rtt < 0 {
		t.Fatalf("RTT = %v", rtt)
	}

	// SOCKS5 目标不可达。
	if _, err := mgr.ProbeForwardTarget(socksRes.Row.Id, deadAddr, 3*time.Second); err == nil {
		t.Fatal("不可达目标应返回错误")
	}
	// 固定目标转发（worker 出口）：探测它自己的目标。
	if rtt, err := mgr.ProbeForwardTarget(fixedRes.Row.Id, echoAddr, 3*time.Second); err != nil {
		t.Fatalf("固定目标转发探测失败：%v", err)
	} else if rtt < 0 {
		t.Fatalf("RTT = %v", rtt)
	}
	// 固定目标转发只探测自己的目标。
	if _, err := mgr.ProbeForwardTarget(fixedRes.Row.Id, deadAddr, 3*time.Second); err == nil {
		t.Fatal("固定目标转发不应接受别的目标")
	}
	// 固定目标不可达。
	if _, err := mgr.ProbeForwardTarget(deadRes.Row.Id, deadAddr, 3*time.Second); err == nil {
		t.Fatal("固定目标不可达应返回错误")
	}
	// 未知转发。
	if _, err := mgr.ProbeForwardTarget("no-such", echoAddr, 3*time.Second); err == nil {
		t.Fatal("未知转发应返回错误")
	}
	// 非法目标。
	if _, err := mgr.ProbeForwardTarget(socksRes.Row.Id, "not-a-target", 3*time.Second); err == nil {
		t.Fatal("非法目标应返回错误")
	}
	// 已关闭转发。
	if err := mgr.Close(fixedRes.Row.Id); err != nil {
		t.Fatalf("关闭转发失败：%v", err)
	}
	if _, err := mgr.ProbeForwardTarget(fixedRes.Row.Id, echoAddr, 3*time.Second); err == nil {
		t.Fatal("已关闭转发应返回错误")
	}
}

// TestProbeFixedForwardBeacon 断言 beacon 出口的固定目标转发：数据通道配对成功即可达，
// 探测不改变转发记录与状态，自签票据只被探测连接消费。
func TestProbeFixedForwardBeacon(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, _ := createForward(t, mgr, echoAddr)
	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	closeBackdoorAndWait(t, mgr, res.Row.Id, fb.Close)
	waitControlReady(t, mgr, res.Row.Id)

	rtt, err := mgr.ProbeForwardTarget(res.Row.Id, echoAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("固定目标转发探测失败：%v", err)
	}
	if rtt < 0 {
		t.Fatalf("RTT = %v", rtt)
	}

	f := mgr.lookup(res.Row.Id)
	f.mu.Lock()
	status, target, observers := f.row.Status, f.row.Target, len(f.probes)
	f.mu.Unlock()
	if status != model.ProxyForwardActive || target != echoAddr || observers != 0 {
		t.Fatalf("探测不应改变转发：status=%s target=%s observers=%d", status, target, observers)
	}
	mgr.clientKeys.mu.Lock()
	left, total := len(mgr.clientKeys.bySource["127.0.0.1"]), len(mgr.clientKeys.grants)
	mgr.clientKeys.mu.Unlock()
	if left != 0 || total != 0 {
		t.Fatalf("探测票据应被探测连接消费：来源剩余 %d、票据剩余 %d", left, total)
	}
}

// TestProbeFixedForwardBeaconErrorFrame 断言后门回报目标不可达时探测失败并带出原因。
func TestProbeFixedForwardBeaconErrorFrame(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	deadAddr := "127.0.0.1:" + itoaTest(freePort(t))
	res, _ := createForward(t, mgr, deadAddr)
	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, deadAddr)
	closeBackdoorAndWait(t, mgr, res.Row.Id, fb.Close)
	waitControlReady(t, mgr, res.Row.Id)

	_, err := mgr.ProbeForwardTarget(res.Row.Id, deadAddr, 3*time.Second)
	if err == nil || !strings.Contains(err.Error(), "target unreachable") {
		t.Fatalf("应带出后门回报的原因：%v", err)
	}
	if strings.Contains(err.Error(), res.ClientKey) || strings.Contains(err.Error(), res.AccessKey) {
		t.Fatal("探测错误不应含凭据")
	}
}

// TestProbeFixedForwardTimeout 断言后门收到 open 后既不配对也不回报时，探测超时失败。
func TestProbeFixedForwardTimeout(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, _ := createForward(t, mgr, echoAddr)
	idle := dialIdleBackdoor(t, wsBase, res.AccessKey)
	closeBackdoorAndWait(t, mgr, res.Row.Id, func() { _ = idle.Close() })
	waitControlReady(t, mgr, res.Row.Id)

	start := time.Now()
	_, err := mgr.ProbeForwardTarget(res.Row.Id, echoAddr, 1500*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("应超时失败：%v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("超时探测耗时过长：%v", time.Since(start))
	}
}

// TestProbeFixedForwardNoControl 断言控制连接缺失时探测快速失败且给出可读原因。
func TestProbeFixedForwardNoControl(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, _ := createForward(t, mgr, echoAddr)

	start := time.Now()
	_, err := mgr.ProbeForwardTarget(res.Row.Id, echoAddr, 3*time.Second)
	if err == nil || !strings.Contains(err.Error(), "配对前关闭了连接") {
		t.Fatalf("控制连接缺失应快速失败：%v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("不应等到超时：%v", time.Since(start))
	}
}

// TestProbeFixedForwardUpstream 断言 upstream 出口的固定目标转发：上游拨号成功即可达，
// 失败时给可读结论且不带上游口令。
func TestProbeFixedForwardUpstream(t *testing.T) {
	a, b := newTwinManagers(t)
	peerAddr, forwardID, clientKey := upstreamPeer(t, b)
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", Name: "up-1", PeerAddr: peerAddr,
		PeerForwardID: forwardID, Username: forwardID, Password: clientKey,
	}); err != nil {
		t.Fatalf("创建互联通道失败：%v", err)
	}
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	okRes, _ := createForwardWith(t, a, "up-fixed", "port", "upstream", echoAddr, "link-1")
	deadAddr := "127.0.0.1:" + itoaTest(freePort(t))
	deadRes, _ := createForwardWith(t, a, "up-fixed-dead", "port", "upstream", deadAddr, "link-1")

	if _, err := a.ProbeForwardTarget(okRes.Row.Id, echoAddr, 3*time.Second); err != nil {
		t.Fatalf("上游出口探测失败：%v", err)
	}
	_, err := a.ProbeForwardTarget(deadRes.Row.Id, deadAddr, 3*time.Second)
	if err == nil || !strings.Contains(err.Error(), "上游通道") {
		t.Fatalf("上游拨号失败应给可读结论：%v", err)
	}
	if strings.Contains(err.Error(), clientKey) {
		t.Fatal("探测错误不应含上游口令")
	}
}

// closeBackdoorAndWait 注册用例清理：关闭假后门，并等控制连接彻底收尾。
func closeBackdoorAndWait(t *testing.T, mgr *Manager, forwardID string, closeFn func()) {
	t.Helper()
	t.Cleanup(func() {
		closeFn()
		waitControlTornDown(t, mgr, forwardID)
	})
}

// waitControlTornDown 等转发上的控制连接收尾（含落库的断开时间）。
//
// 收尾在服务端协程里异步进行：不在用例结束前等它做完，它读全局 model.DB
// 就会和下一个用例的 setupDB 换库并发（-race 下报竞态）。
func waitControlTornDown(t *testing.T, mgr *Manager, forwardID string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f := mgr.lookup(forwardID)
		gone := true
		if f != nil {
			f.mu.Lock()
			gone = f.control == nil
			f.mu.Unlock()
		}
		if gone {
			var row model.ProxyForward
			if err := model.DB.Where("id = ?", forwardID).First(&row).Error; err == nil && row.DisconnectedAt > 0 {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("转发 %s 的控制连接未在 3 秒内收尾", forwardID)
}

// dialIdleBackdoor 只建立控制隧道，对 open 控制帧不做任何回应（模拟后门卡住）。
func dialIdleBackdoor(t *testing.T, wsBase, accessKey string) *websocket.Conn {
	t.Helper()
	ws, _, err := websocket.DefaultDialer.Dial(wsBase+"?type=t&key="+url.QueryEscape(accessKey), nil)
	if err != nil {
		t.Fatalf("连接控制 WS 失败：%v", err)
	}
	if err := ws.WriteMessage(websocket.TextMessage, []byte("hello|proxyv1")); err != nil {
		t.Fatalf("发送 hello 失败：%v", err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msg, err := ws.ReadMessage()
	if err != nil || !strings.HasPrefix(string(msg), "ready|") {
		t.Fatalf("未收到 ready：msg=%q err=%v", string(msg), err)
	}
	_ = ws.SetReadDeadline(time.Time{})
	go func() {
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}()
	return ws
}

// itoaTest 是测试内的整数转字符串（避免每个文件重复引入 strconv）。
func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
