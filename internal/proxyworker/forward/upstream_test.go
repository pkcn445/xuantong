package forward

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// newTwinManagers 构造共享同一个测试库的两个管理器（模拟两个代理节点）。
func newTwinManagers(t *testing.T) (*Manager, *Manager) {
	t.Helper()
	setupDB(t)
	cfg := Config{
		LocalKey: testLocalKey, Bind: "127.0.0.1",
		PublicAddr: "127.0.0.1:1", RoutePath: "/a", PublicHost: "127.0.0.1",
		PortMin: 1, PortMax: 65535,
	}
	a := NewManager(cfg)
	cfgB := cfg
	cfgB.PublicAddr = "127.0.0.1:2"
	cfgB.RoutePath = "/b"
	b := NewManager(cfgB)
	t.Cleanup(func() {
		a.Shutdown()
		b.Shutdown()
	})
	return a, b
}

// upstreamPeer 在上游节点 B 上创建一条 worker 出口的 SOCKS5 转发，
// 返回互联通道需要的 peer_addr / 转发 ID / 客户端凭据。
func upstreamPeer(t *testing.T, b *Manager) (peerAddr, forwardID, clientKey string) {
	t.Helper()
	res, port := createForwardWith(t, b, "peer-socks", "socks5", "worker", "", "")
	return fmt.Sprintf("127.0.0.1:%d", port), res.Row.Id, res.ClientKey
}

// TestCreateUpstreamLinkValidation 断言互联通道的入参校验与失败不落库。
func TestCreateUpstreamLinkValidation(t *testing.T) {
	a, _ := newTwinManagers(t)
	cases := []CreateUpstreamLinkRequest{
		{PeerAddr: "127.0.0.1:1", Password: "x"},                  // 缺 link id
		{LinkID: "l", PeerAddr: "not-a-host-port", Password: "x"}, // 地址非法
		{LinkID: "l", PeerAddr: "127.0.0.1:1"},                    // 缺口令
		{LinkID: "l", PeerAddr: "127.0.0.1:1", Password: "x"},     // 缺用户名/上游转发
	}
	for i, req := range cases {
		if _, err := a.CreateUpstreamLink(req); err == nil {
			t.Fatalf("用例 %d 应被拒绝：%+v", i, req)
		}
	}
	views, err := a.ListUpstreamLinks()
	if err != nil {
		t.Fatalf("列表失败：%v", err)
	}
	if len(views) != 0 {
		t.Fatalf("校验失败的创建不应落库：%+v", views)
	}
}

// TestCreateUpstreamLinkEncryptsPassword 断言口令 AES 加密落库、列表脱敏、
// 幂等语义与「重启后仍可解密」。
func TestCreateUpstreamLinkEncryptsPassword(t *testing.T) {
	a, b := newTwinManagers(t)
	peerAddr, forwardID, clientKey := upstreamPeer(t, b)

	view, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", Name: "up-1", PeerAddr: peerAddr,
		PeerForwardID: forwardID, Username: forwardID, Password: clientKey,
		CreatedBy: "admin", Remark: "test",
	})
	if err != nil {
		t.Fatalf("创建互联通道失败：%v", err)
	}
	if view.ID != "link-1" || view.PeerAddr != peerAddr || view.PeerForwardID != forwardID {
		t.Fatalf("返回的通道元数据异常：%+v", view)
	}
	if view.Status != model.ProxyUpstreamActive {
		t.Fatalf("新通道状态 = %q，期望 active", view.Status)
	}

	// 落库的是密文，不是明文；用节点本地密钥能解回。
	row, err := model.GetProxyUpstream("link-1")
	if err != nil {
		t.Fatalf("读取通道记录失败：%v", err)
	}
	if row.PasswordCipher == "" || row.PasswordCipher == clientKey {
		t.Fatalf("口令未加密落库：%q", row.PasswordCipher)
	}
	if got := crypto.AESDecrypt(row.PasswordCipher, testLocalKey); got != clientKey {
		t.Fatalf("解密口令 = %q，期望上游客户端凭据", got)
	}

	// 列表不含任何凭据（视图结构里没有口令字段；序列化后也不该出现明文）。
	views, err := a.ListUpstreamLinks()
	if err != nil || len(views) != 1 {
		t.Fatalf("列表异常：views=%+v err=%v", views, err)
	}
	raw, _ := json.Marshal(views)
	if strings.Contains(string(raw), clientKey) {
		t.Fatalf("列表泄露了上游凭据：%s", raw)
	}
	if strings.Contains(string(raw), "password") {
		t.Fatalf("列表泄漏了口令字段：%s", raw)
	}

	// 幂等：同 ID 同参数返回既有记录，不重复落库。
	again, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", Name: "up-1", PeerAddr: peerAddr,
		PeerForwardID: forwardID, Username: forwardID, Password: clientKey,
	})
	if err != nil {
		t.Fatalf("幂等创建失败：%v", err)
	}
	if again.ID != view.ID {
		t.Fatalf("幂等创建返回了不同记录：%+v", again)
	}
	if list, _ := a.ListUpstreamLinks(); len(list) != 1 {
		t.Fatalf("幂等创建重复落库：%d 条", len(list))
	}
	// 参数不一致必须拒绝。
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", PeerAddr: peerAddr, PeerForwardID: forwardID,
		Username: forwardID, Password: "different-password",
	}); err == nil {
		t.Fatal("同 ID 不同口令应被拒绝")
	}

	// 模拟进程重启：新管理器从库里重新解密口令后仍能拨通上游。
	a2 := NewManager(a.cfg)
	t.Cleanup(a2.Shutdown)
	a2.restoreUpstreams()
	link, err := a2.upstreamRuntime("link-1")
	if err != nil {
		t.Fatalf("重启后装载通道失败：%v", err)
	}
	if link.password != clientKey {
		t.Fatalf("重启后口令解密不一致")
	}
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	conn, _, err := a2.dialThroughUpstream("link-1", echoAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("重启后经通道拨号失败：%v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("restart")); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	buf := make([]byte, len("restart"))
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "restart" {
		t.Fatalf("回显 = %q err=%v", string(buf), err)
	}
}

// TestCreateUpstreamLinkProbeFailure 断言上游不可达/非 SOCKS5 时创建失败且不落库。
func TestCreateUpstreamLinkProbeFailure(t *testing.T) {
	a, b := newTwinManagers(t)
	_ = b
	// 上游不可达（端口没人监听）。
	deadPort := freePort(t)
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "dead", PeerAddr: fmt.Sprintf("127.0.0.1:%d", deadPort),
		PeerForwardID: "fwd", Username: "fwd", Password: "pass",
	}); err == nil {
		t.Fatal("上游不可达时应创建失败")
	}
	// 上游不是 SOCKS5（普通 echo 服务）。
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "echo", PeerAddr: echoAddr,
		PeerForwardID: "fwd", Username: "fwd", Password: "pass",
	}); err == nil {
		t.Fatal("上游不是 SOCKS5 时应创建失败")
	}
	if views, _ := a.ListUpstreamLinks(); len(views) != 0 {
		t.Fatalf("验证失败不应落库：%+v", views)
	}
}

// TestUpstreamExitEndToEnd 断言 A 的转发经互联通道由 B 的 SOCKS5 出口访问目标：
// SOCKS5 模式（每 CONNECT 动态目标）与固定目标模式都支持。
func TestUpstreamExitEndToEnd(t *testing.T) {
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

	// SOCKS5 目标模式 + upstream 出口。
	socksRes, socksPort := createForwardWith(t, a, "a-socks", "socks5", "upstream", "", "link-1")
	conn := dialTCP(t, socksPort)
	socks5AuthenticateOK(t, conn, socksRes.Row.Id, socksRes.ClientKey)
	socks5ConnectOK(t, conn, echoAddr)
	echoOnce(t, conn, "upstream-socks5")

	// 固定目标模式 + upstream 出口（票据接入，字节透明）。
	fixedRes, fixedPort := createForwardWith(t, a, "a-fixed", "port", "upstream", echoAddr, "link-1")
	grantForTest(t, a, fixedRes.Row.Id)
	conn2 := dialTCP(t, fixedPort)
	echoOnce(t, conn2, "upstream-fixed")

	// 列表：upstream 出口没有后门，控制隧道视为在线，并透出链路名称。
	views, err := a.List(false)
	if err != nil {
		t.Fatalf("列表失败：%v", err)
	}
	var found bool
	for _, v := range views {
		if v.Id != "a-socks" {
			continue
		}
		found = true
		if v.Status != StatusForwarding || !v.ControlConnected {
			t.Fatalf("upstream 转发的状态应为 forwarding：%+v", v)
		}
		if v.ExitMode != model.ProxyForwardExitUpstream || v.UpstreamLinkID != "link-1" || v.UpstreamLinkName != "up-1" {
			t.Fatalf("upstream 转发的链路字段异常：%+v", v)
		}
	}
	if !found {
		t.Fatalf("列表缺少 upstream 转发：%+v", views)
	}
}

// TestUpstreamLinkFailureStatus 断言上游断开后链路状态转 error 且记录原因。
func TestUpstreamLinkFailureStatus(t *testing.T) {
	a, b := newTwinManagers(t)
	peerAddr, forwardID, clientKey := upstreamPeer(t, b)
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", PeerAddr: peerAddr, PeerForwardID: forwardID,
		Username: forwardID, Password: clientKey,
	}); err != nil {
		t.Fatalf("创建互联通道失败：%v", err)
	}
	// 上游转发的监听器关闭：链路变成不可用。
	if err := b.Close(forwardID); err != nil {
		t.Fatalf("关闭上游转发失败：%v", err)
	}
	deadTarget := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	if _, _, err := a.dialThroughUpstream("link-1", deadTarget, time.Second); err == nil {
		t.Fatal("上游断开后拨号应失败")
	}
	views, err := a.ListUpstreamLinks()
	if err != nil || len(views) != 1 {
		t.Fatalf("列表异常：views=%+v err=%v", views, err)
	}
	if views[0].Status != model.ProxyUpstreamError {
		t.Fatalf("链路状态 = %q，期望 error", views[0].Status)
	}
	if views[0].LastError == "" {
		t.Fatal("链路失败应记录 last_error")
	}
}

// TestUpstreamSocks5RejectsTarget 断言上游 REP 原样回给本地 SOCKS5 客户端。
func TestUpstreamSocks5RejectsTarget(t *testing.T) {
	a, b := newTwinManagers(t)
	peerAddr, forwardID, clientKey := upstreamPeer(t, b)
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", PeerAddr: peerAddr, PeerForwardID: forwardID,
		Username: forwardID, Password: clientKey,
	}); err != nil {
		t.Fatalf("创建互联通道失败：%v", err)
	}
	res, port := createForwardWith(t, a, "a-socks", "socks5", "upstream", "", "link-1")
	deadTarget := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	conn := dialTCP(t, port)
	socks5AuthenticateOK(t, conn, res.Row.Id, res.ClientKey)
	rep, err := socks5ClientConnect(conn, deadTarget)
	if err != nil {
		t.Fatalf("CONNECT 协议失败：%v", err)
	}
	if rep != socks5ReplyConnectionRefused {
		t.Fatalf("上游目标拒绝应原样回 0x05，实际 0x%02x", rep)
	}
}

// TestRemoveUpstreamLink 断言删除语义：被转发引用时拒绝、引用消失后幂等删除。
func TestRemoveUpstreamLink(t *testing.T) {
	a, b := newTwinManagers(t)
	peerAddr, forwardID, clientKey := upstreamPeer(t, b)
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-1", PeerAddr: peerAddr, PeerForwardID: forwardID,
		Username: forwardID, Password: clientKey,
	}); err != nil {
		t.Fatalf("创建互联通道失败：%v", err)
	}
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	createForwardWith(t, a, "a-fixed", "port", "upstream", echoAddr, "link-1")

	if err := a.RemoveUpstreamLink("link-1"); err == nil {
		t.Fatal("仍有转发引用时不应允许删除互联通道")
	} else if !strings.Contains(err.Error(), "正被转发") {
		t.Fatalf("拒绝原因不明确：%v", err)
	}
	if err := a.Remove("a-fixed"); err != nil {
		t.Fatalf("删除转发失败：%v", err)
	}
	if err := a.RemoveUpstreamLink("link-1"); err != nil {
		t.Fatalf("删除互联通道失败：%v", err)
	}
	// 幂等：再删一次不报错。
	if err := a.RemoveUpstreamLink("link-1"); err != nil {
		t.Fatalf("重复删除应幂等：%v", err)
	}
	if views, _ := a.ListUpstreamLinks(); len(views) != 0 {
		t.Fatalf("删除后列表应为空：%+v", views)
	}
}

// TestUpstreamForwardValidation 断言 exit_mode=upstream 的转发必须引用存在的通道。
func TestUpstreamForwardValidation(t *testing.T) {
	a, b := newTwinManagers(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	port := freePort(t)
	// 缺 upstream_link_id。
	if _, err := a.Create(CreateRequest{
		ForwardID: "f-miss", HostID: "h1", Target: echoAddr, ListenPort: port,
		Mode: "port", ExitMode: "upstream",
	}); err == nil {
		t.Fatal("exit_mode=upstream 缺 upstream_link_id 应被拒绝")
	}
	// 引用不存在的通道。
	if _, err := a.Create(CreateRequest{
		ForwardID: "f-miss", HostID: "h1", Target: echoAddr, ListenPort: port,
		Mode: "port", ExitMode: "upstream", UpstreamLinkID: "no-such",
	}); err == nil {
		t.Fatal("引用不存在的互联通道应被拒绝")
	}
	// 非 upstream 出口却带通道 ID。
	if _, err := a.Create(CreateRequest{
		ForwardID: "f-miss", HostID: "h1", Target: echoAddr, ListenPort: port,
		Mode: "port", ExitMode: "worker", UpstreamLinkID: "x",
	}); err == nil {
		t.Fatal("非 upstream 出口不应接受 upstream_link_id")
	}

	// 通道口令不可解密（节点本地密钥变更）：fail-closed 拒绝创建。
	peerAddr, forwardID, clientKey := upstreamPeer(t, b)
	if _, err := a.CreateUpstreamLink(CreateUpstreamLinkRequest{
		LinkID: "link-broken", PeerAddr: peerAddr, PeerForwardID: forwardID,
		Username: forwardID, Password: clientKey,
	}); err != nil {
		t.Fatalf("创建互联通道失败：%v", err)
	}
	row, err := model.GetProxyUpstream("link-broken")
	if err != nil {
		t.Fatalf("读取通道失败：%v", err)
	}
	row.PasswordCipher = "deadbeef"
	if err := model.DB.Model(&model.ProxyUpstream{}).Where("id = ?", row.Id).Update("password_cipher", row.PasswordCipher).Error; err != nil {
		t.Fatalf("改写通道密文失败：%v", err)
	}
	a.upMu.Lock()
	delete(a.upstreams, row.Id)
	a.upMu.Unlock()
	if _, err := a.Create(CreateRequest{
		ForwardID: "f-broken", HostID: "h1", Target: echoAddr, ListenPort: freePort(t),
		Mode: "port", ExitMode: "upstream", UpstreamLinkID: "link-broken",
	}); err == nil {
		t.Fatal("通道口令不可解密时应拒绝创建转发")
	}
}
