package lateral

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"xuantong/internal/httpworker/localcfg"
	"xuantong/pkg/model"
	sdklateral "xuantong/sdk/lateral"
)

// newRelayTestManager 创建带内存库的链路管理器；未指定的装配参数取测试缺省值。
func newRelayTestManager(t *testing.T, opts Options) (*Manager, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(db, model.EndpointModels()...); err != nil {
		t.Fatal(err)
	}
	// 内存库 + 共享缓存下多写者会报 "database table is locked"；测试里把连接池
	// 收敛到一条连接串行化写操作。生产库由 model.Connect 的 busy_timeout 与
	// _txlock=immediate 保证并发写排队，不依赖这个设置。
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	opts.DB = db
	if len(opts.Secret) == 0 {
		opts.Secret = bytes.Repeat([]byte{0x33}, 32)
	}
	if opts.PublicAddr == "" {
		opts.PublicAddr = "127.0.0.1:27001"
	}
	if opts.Route == "" {
		opts.Route = "/lat/relay-test"
	}
	if opts.Control == nil {
		opts.Control = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "2")
			_, _ = w.Write([]byte("ok"))
		})
	}
	m := NewManager(opts)
	t.Cleanup(m.Close)
	return m, db
}

// addDirectParent 插入一台直连父级主机。
func addDirectParent(t *testing.T, db *gorm.DB, hostID string) {
	t.Helper()
	if err := db.Create(&model.HostInfo{
		Id: hostID, Caps: "lateral_parent_v1", OsType: "linux", RemoteIp: "10.0.0.5",
	}).Error; err != nil {
		t.Fatal(err)
	}
}

// createTestLink 在指定父级下创建一条 pending 链路。
func createTestLink(t *testing.T, m *Manager, parentHostID, linkID string, port int32) *model.LateralLink {
	t.Helper()
	row, err := m.Create(&CreateRequest{
		ParentHostID: parentHostID, LinkID: linkID,
		Transport: "tcp", Direction: "bind", TargetHost: "10.0.0.9", Port: port, OS: "linux",
	})
	if err != nil {
		t.Fatalf("创建链路失败：%v", err)
	}
	return row
}

// addMultihopChain 铺一条「直连父级 edge1 → 内网叶子 leaf1 → 下一层链路 L2」
// 的台账：L1 的 child_host_id 是 leaf1，L2 的 parent_host_id 也是 leaf1。
func addMultihopChain(t *testing.T, m *Manager, db *gorm.DB) (l1, l2 *model.LateralLink) {
	t.Helper()
	addDirectParent(t, db, "edge1")
	l1 = createTestLink(t, m, "edge1", strings.Repeat("11", 16), 4444)

	info := &model.HostInfo{Id: "leaf1"}
	if err := m.ApplyHost(info, l1.LinkId); err != nil {
		t.Fatalf("绑定叶子失败：%v", err)
	}
	if err := db.Create(&model.HostInfo{
		Id: "leaf1", Caps: "lateral_parent_v1,lateral_multi_hop_v1",
		OsType: "linux", LateralJSON: info.LateralJSON,
	}).Error; err != nil {
		t.Fatal(err)
	}
	l2 = createTestLink(t, m, "leaf1", strings.Repeat("22", 16), 4445)
	return l1, l2
}

// attachTestLink 为指定链路在内存管道上建立会话并返回叶子侧 Link。
func attachTestLink(t *testing.T, m *Manager, linkID, edgeID string) *sdklateral.Link {
	t.Helper()
	key, err := m.linkKey(linkID)
	if err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
	})
	attached := make(chan error, 1)
	go func() { attached <- m.attachRelay(serverConn, linkID, edgeID) }()
	link, err := sdklateral.NewClient(clientConn, sdklateral.Config{
		LinkID: linkID, LinkKey: key, Transport: "tcp", Direction: "bind",
		BeaconID: "leaf-beacon", ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("叶子握手失败：%v", err)
	}
	if err := <-attached; err != nil {
		t.Fatalf("建立会话失败：%v", err)
	}
	t.Cleanup(func() { _ = link.Close() })
	return link
}

// startEchoServer 启动本地 TCP 回显服务，返回监听地址。
func startEchoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()
	return ln.Addr().String()
}

// openErrOf 断言 OpenStream 以业务拒绝返回，返回错误码与可读原因。
func openErrOf(t *testing.T, err error) (uint16, string) {
	t.Helper()
	if err == nil {
		t.Fatal("期望 OPEN 被拒绝，实际成功")
	}
	var lce *sdklateral.LinkClosedError
	if !errors.As(err, &lce) {
		t.Fatalf("拒绝应为 *LinkClosedError，实际 %T：%v", err, err)
	}
	return lce.Code, lce.Reason
}

// TestGetTaskStreamFormForLateralLeafParent 断言父级本身是内网叶子时
// 0xB6 下发 stream 形式（不含中继地址与 relay_key）。
func TestGetTaskStreamFormForLateralLeafParent(t *testing.T) {
	m, db := newRelayTestManager(t, Options{})
	l1, l2 := addMultihopChain(t, m, db)
	_ = l1

	content, err := m.GetTask(l2.LinkId)
	if err != nil {
		t.Fatalf("取任务失败：%v", err)
	}
	wantPrefix := "xtl1|stream|-|" + l2.LinkId + "|tcp|bind|10.0.0.9:4445|"
	if !strings.HasPrefix(content, wantPrefix) {
		t.Fatalf("stream 形式内容不对：%s", content)
	}
	key, err := m.relayKey(l2.LinkId)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(content, key) {
		t.Fatalf("stream 形式不得包含 relay_key：%s", content)
	}
}

// TestGetTaskWSFormForDirectParent 断言父级是直连主机时维持既有 ws 形式。
func TestGetTaskWSFormForDirectParent(t *testing.T) {
	m, db := newRelayTestManager(t, Options{})
	addDirectParent(t, db, "edge1")
	row := createTestLink(t, m, "edge1", strings.Repeat("44", 16), 4444)

	content, err := m.GetTask(row.LinkId)
	if err != nil {
		t.Fatalf("取任务失败：%v", err)
	}
	if !strings.HasPrefix(content, "xtl1|ws|ws://127.0.0.1:27001/lat/relay-test?link="+row.LinkId+"|") {
		t.Fatalf("ws 形式内容不对：%s", content)
	}
}

// TestConnectRelayAllowAndDeny 断言 OPEN(connect) 只在白名单命中时代拨，
// 白名单外回 OPEN_ERR(CodeTargetDenied) 且不尝试拨号。
func TestConnectRelayAllowAndDeny(t *testing.T) {
	echoAddr := startEchoServer(t)
	m, db := newRelayTestManager(t, Options{
		Relay: localcfg.Relay{Enabled: true, Allow: []string{echoAddr}},
	})
	addDirectParent(t, db, "edge1")
	row := createTestLink(t, m, "edge1", strings.Repeat("55", 16), 4444)
	link := attachTestLink(t, m, row.LinkId, "edge1")

	s, err := link.OpenStream(sdklateral.PurposeConnect, echoAddr)
	if err != nil {
		t.Fatalf("白名单内目标应放行：%v", err)
	}
	if _, err := s.Write([]byte("relay-ok")); err != nil {
		t.Fatalf("写中转流：%v", err)
	}
	got := make([]byte, len("relay-ok"))
	if _, err := io.ReadFull(s, got); err != nil {
		t.Fatalf("读中转回显：%v", err)
	}
	if string(got) != "relay-ok" {
		t.Fatalf("回显不匹配：%q", got)
	}
	_ = s.Close()

	_, err = link.OpenStream(sdklateral.PurposeConnect, "127.0.0.1:1")
	code, reason := openErrOf(t, err)
	if code != sdklateral.CodeTargetDenied {
		t.Fatalf("拒绝码 = %d，期望 %d", code, sdklateral.CodeTargetDenied)
	}
	if !strings.Contains(reason, "白名单") {
		t.Fatalf("拒绝原因应说明白名单：%q", reason)
	}
}

// TestConnectRelayDisabledRejectsAll 断言默认配置（relay.enabled=false）
// 拒绝全部 OPEN(connect)。
func TestConnectRelayDisabledRejectsAll(t *testing.T) {
	echoAddr := startEchoServer(t)
	m, db := newRelayTestManager(t, Options{
		Relay: localcfg.Relay{Enabled: false, Allow: []string{echoAddr}},
	})
	addDirectParent(t, db, "edge1")
	row := createTestLink(t, m, "edge1", strings.Repeat("66", 16), 4444)
	link := attachTestLink(t, m, row.LinkId, "edge1")

	_, err := link.OpenStream(sdklateral.PurposeConnect, echoAddr)
	code, reason := openErrOf(t, err)
	if code != sdklateral.CodeTargetDenied || !strings.Contains(reason, "未启用") {
		t.Fatalf("默认关闭时应拒绝：code=%d reason=%q", code, reason)
	}
}

// TestConnectRelayMaxStreams 断言单链路并发中转 stream 达到上限后新请求被拒。
func TestConnectRelayMaxStreams(t *testing.T) {
	echoAddr := startEchoServer(t)
	m, db := newRelayTestManager(t, Options{
		Relay: localcfg.Relay{Enabled: true, Allow: []string{echoAddr}, MaxStreams: 1},
	})
	addDirectParent(t, db, "edge1")
	row := createTestLink(t, m, "edge1", strings.Repeat("77", 16), 4444)
	link := attachTestLink(t, m, row.LinkId, "edge1")

	first, err := link.OpenStream(sdklateral.PurposeConnect, echoAddr)
	if err != nil {
		t.Fatalf("第一条中转应放行：%v", err)
	}
	defer first.Close()

	_, err = link.OpenStream(sdklateral.PurposeConnect, echoAddr)
	code, reason := openErrOf(t, err)
	if code != sdklateral.CodeTargetDenied || !strings.Contains(reason, "上限") {
		t.Fatalf("超并发上限应拒绝：code=%d reason=%q", code, reason)
	}
}

// TestRelayConnByteLimit 断言数据面中转的单流字节上限：超限关闭底层连接、
// 记一条系统日志，并且并发额度只释放一次。
func TestRelayConnByteLimit(t *testing.T) {
	pr, pw := net.Pipe()
	defer pr.Close()
	go func() {
		buf := make([]byte, 256)
		for {
			if _, err := pr.Read(buf); err != nil {
				return
			}
		}
	}()

	var logs []string
	sess := &session{}
	sess.active.Add(1)
	c := &relayConn{
		conn: pw, session: sess, target: "10.0.0.1:1", maxBytes: 4,
		logf: func(_, msg string) { logs = append(logs, msg) },
	}
	if _, err := c.Write([]byte("12345")); err != nil && !strings.Contains(err.Error(), "closed") {
		// 超限会关闭对端，写操作可能直接报错；这里只关心日志与额度释放。
		t.Logf("超限写入返回：%v", err)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "字节上限") {
		t.Fatalf("超限应记一条系统日志，实际 %v", logs)
	}
	if got := sess.active.Load(); got != 1 {
		t.Fatalf("超限关闭底层连接不应提前释放额度：%d", got)
	}
	_ = c.Close()
	_ = c.Close()
	if got := sess.active.Load(); got != 0 {
		t.Fatalf("Close 后并发额度应归零且只释放一次，实际 %d", got)
	}
}

// TestRelayStreamMultihop 验证多级：L1 用自己的上行链路 OPEN(relay, L2)，
// 监听器在该中继流上为 L2 起子链路会话，L2 的控制面与数据面中转都经中继可达。
func TestRelayStreamMultihop(t *testing.T) {
	echoAddr := startEchoServer(t)
	m, db := newRelayTestManager(t, Options{
		Relay: localcfg.Relay{Enabled: true, Allow: []string{echoAddr}},
	})
	l1, l2 := addMultihopChain(t, m, db)
	link1 := attachTestLink(t, m, l1.LinkId, "edge1")

	// 校验：不属于本链路下级的链路被拒绝。
	l3 := createTestLink(t, m, "edge1", strings.Repeat("33", 16), 4446)
	_, err := link1.OpenStream(sdklateral.PurposeRelay, l3.LinkId)
	code, reason := openErrOf(t, err)
	if code != sdklateral.CodeTargetDenied || !strings.Contains(reason, "父级") {
		t.Fatalf("跨父级中继应拒绝：code=%d reason=%q", code, reason)
	}
	// 校验：不存在的链路被拒绝。
	_, err = link1.OpenStream(sdklateral.PurposeRelay, strings.Repeat("99", 16))
	_, reason = openErrOf(t, err)
	if !strings.Contains(reason, "不存在") {
		t.Fatalf("不存在的子链路应拒绝：%q", reason)
	}
	// 校验：链路不能中继给自己。
	_, err = link1.OpenStream(sdklateral.PurposeRelay, l1.LinkId)
	_, reason = openErrOf(t, err)
	if !strings.Contains(reason, "自己") {
		t.Fatalf("自中继应拒绝：%q", reason)
	}
	if got := m.sessionCount(); got != 1 {
		t.Fatalf("被拒绝的中继不应建立会话，当前会话数 %d", got)
	}

	// 合法中继：模拟父级把 L2 的叶子传输字节接到中继流上——直接让 L2 叶子
	// 在中继流上握手，等价于父级做完双向 copy 之后的效果。
	relayStream, err := link1.OpenStream(sdklateral.PurposeRelay, l2.LinkId)
	if err != nil {
		t.Fatalf("合法子链路中继应放行：%v", err)
	}
	key2, err := m.linkKey(l2.LinkId)
	if err != nil {
		t.Fatal(err)
	}
	leaf2, err := sdklateral.NewClient(relayStream, sdklateral.Config{
		LinkID: l2.LinkId, LinkKey: key2, Transport: "tcp", Direction: "bind",
		BeaconID: "leaf2-beacon", ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("L2 经中继握手失败：%v", err)
	}
	t.Cleanup(func() { _ = leaf2.Close() })

	// L2 的控制面（stream 0）应被还原成 HTTP 连接交给监听器控制面 handler。
	ctrl, err := leaf2.OpenStream(sdklateral.PurposeControl, "")
	if err != nil {
		t.Fatalf("L2 控制面 stream 打开失败：%v", err)
	}
	req, _ := http.NewRequest("GET", "http://lateral/", nil)
	req.Header.Set("Connection", "close")
	if err := req.Write(ctrl); err != nil {
		t.Fatalf("写控制面请求失败：%v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(ctrl), req)
	if err != nil {
		t.Fatalf("读控制面响应失败：%v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("控制面经多级中继响应不对：%d %q", resp.StatusCode, body)
	}

	// L2 的数据面 OPEN(connect) 也应经「L2 → L1 中继 → 监听器」到达监听器，
	// 由监听器按白名单代拨（代理隧道的横向传输入口走的正是这条路径）。
	nested, err := leaf2.OpenStream(sdklateral.PurposeConnect, echoAddr)
	if err != nil {
		t.Fatalf("L2 的 OPEN(connect) 经多级中继应放行：%v", err)
	}
	if _, err := nested.Write([]byte("nested-relay")); err != nil {
		t.Fatalf("写 L2 中转流：%v", err)
	}
	nestedGot := make([]byte, len("nested-relay"))
	if _, err := io.ReadFull(nested, nestedGot); err != nil {
		t.Fatalf("读 L2 中转回显：%v", err)
	}
	if string(nestedGot) != "nested-relay" {
		t.Fatalf("L2 中转回显不匹配：%q", nestedGot)
	}
	_ = nested.Close()

	var got model.LateralLink
	if err := db.Where("link_id=?", l2.LinkId).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.State != stateActive {
		t.Fatalf("L2 会话建立后台账应为 active，实际 %s", got.State)
	}

	// 子链路断开后会话清理应把台账置 offline（与 ws 中继形态同一状态机）。
	_ = leaf2.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := db.Where("link_id=?", l2.LinkId).First(&got).Error; err == nil && got.State == stateOffline {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("L2 断开后台账应置 offline，实际 %s", got.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
