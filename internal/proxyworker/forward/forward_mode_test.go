package forward

import (
	"strings"
	"testing"
	"time"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// TestGetForwardTaskSixSegments 断言 0xB5 六段内容（模式与传输方式直接取转发记录）。
func TestGetForwardTaskSixSegments(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()

	// 固定目标 + 后门出口 + lateral 传输。
	lateralRes, _ := createForwardWith(t, mgr, "task-port", "port", "beacon", echoAddr, "")
	lateralTask, err := mgr.GetForwardTask(lateralRes.Row.Id)
	if err != nil {
		t.Fatalf("GetForwardTask 失败：%v", err)
	}
	parts := strings.Split(lateralTask, "|")
	if len(parts) != 6 || parts[1] != lateralRes.AccessKey || parts[2] != echoAddr ||
		parts[3] != "task-port" || parts[4] != "port" || parts[5] != "direct" {
		t.Fatalf("固定转发任务内容异常：%q", lateralTask)
	}

	// SOCKS5 + 后门出口：目标段为 "-"。
	socksRes, _ := createForwardWith(t, mgr, "task-socks", "socks5", "beacon", "", "")
	socksTask, err := mgr.GetForwardTask(socksRes.Row.Id)
	if err != nil {
		t.Fatalf("SOCKS5 GetForwardTask 失败：%v", err)
	}
	parts = strings.Split(socksTask, "|")
	if len(parts) != 6 || parts[2] != "-" || parts[4] != "socks5" || parts[5] != "direct" {
		t.Fatalf("SOCKS5 任务内容异常：%q", socksTask)
	}

	// worker / upstream 出口没有后门，不存在重新下发语义。
	workerRes, _ := createForwardWith(t, mgr, "task-worker", "port", "worker", echoAddr, "")
	if _, err := mgr.GetForwardTask(workerRes.Row.Id); err == nil {
		t.Fatal("worker 出口的转发不应返回重新下发内容")
	}
}

// TestGetForwardTaskRelayLateral 断言 relay_transport=lateral 写进任务第 6 段。
func TestGetForwardTaskRelayLateral(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	port := freePort(t)
	res, err := mgr.Create(CreateRequest{
		ForwardID: "task-lateral", HostID: "h1", ListenerWorker: "http1",
		Target: echoAddr, ListenPort: port,
		Mode: "port", ExitMode: "beacon", RelayTransport: "lateral",
	})
	if err != nil {
		t.Fatalf("创建 lateral 转发失败：%v", err)
	}
	task, err := mgr.GetForwardTask(res.Row.Id)
	if err != nil {
		t.Fatalf("GetForwardTask 失败：%v", err)
	}
	parts := strings.Split(task, "|")
	if len(parts) != 6 || parts[5] != "lateral" {
		t.Fatalf("lateral 传输未写进任务内容：%q", task)
	}

	// lateral 只允许 beacon 出口：worker 出口必须拒绝。
	if _, err := mgr.Create(CreateRequest{
		ForwardID: "bad-lateral", HostID: "h1", Target: echoAddr, ListenPort: freePort(t),
		Mode: "port", ExitMode: "worker", RelayTransport: "lateral",
	}); err == nil {
		t.Fatal("lateral 传输配 worker 出口应被拒绝")
	}
}

// TestCreateIdempotentModeSemantics 断言幂等比较包含模式矩阵。
func TestCreateIdempotentModeSemantics(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	port := freePort(t)
	req := CreateRequest{
		ForwardID: "idem", ListenerWorker: "http1", HostID: "h1",
		Target: echoAddr, ListenPort: port, Mode: "port", ExitMode: "worker",
	}
	first, err := mgr.Create(req)
	if err != nil {
		t.Fatalf("首次创建失败：%v", err)
	}
	again, err := mgr.Create(req)
	if err != nil {
		t.Fatalf("幂等重试失败：%v", err)
	}
	if again.AccessKey != first.AccessKey {
		t.Fatal("幂等重试返回了不同的 access key")
	}
	// 同 ID 但模式不同：参数不一致。
	changed := req
	changed.ExitMode = "beacon"
	if _, err := mgr.Create(changed); err == nil {
		t.Fatal("模式不同应判定参数不一致")
	}
	// 同 ID 但状态是 closed：拒绝覆盖。
	if err := mgr.Close("idem"); err != nil {
		t.Fatalf("关闭转发失败：%v", err)
	}
	if _, err := mgr.Create(req); err == nil {
		t.Fatal("已关闭的转发不应被幂等创建重新激活")
	}
}

// TestCreateModeValidation 断言 SOCKS5 目标约定与非法模式拒绝。
func TestCreateModeValidation(t *testing.T) {
	mgr, _ := newTestManager(t)
	// mode=socks5 时目标必须是 "-"（空也归一为 "-"）。
	if _, err := mgr.Create(CreateRequest{
		ForwardID: "bad-socks", HostID: "h1", Target: "127.0.0.1:3389",
		ListenPort: freePort(t), Mode: "socks5", ExitMode: "worker",
	}); err == nil {
		t.Fatal("SOCKS5 转发带固定目标应被拒绝")
	}
	// 非法模式。
	if _, err := mgr.Create(CreateRequest{
		ForwardID: "bad-mode", HostID: "h1", Target: "-",
		ListenPort: freePort(t), Mode: "http",
	}); err == nil {
		t.Fatal("非法目标模式应被拒绝")
	}
	// 非法出口。
	if _, err := mgr.Create(CreateRequest{
		ForwardID: "bad-exit", HostID: "h1", Target: "-",
		ListenPort: freePort(t), Mode: "socks5", ExitMode: "relay",
	}); err == nil {
		t.Fatal("非法出口模式应被拒绝")
	}
	// SOCKS5 空目标归一为 "-"。
	res, err := mgr.Create(CreateRequest{
		ForwardID: "ok-socks", HostID: "h1", Target: "",
		ListenPort: freePort(t), Mode: "socks5", ExitMode: "worker",
	})
	if err != nil {
		t.Fatalf("SOCKS5 空目标应归一为 -：%v", err)
	}
	if res.Row.Target != "-" {
		t.Fatalf("SOCKS5 目标 = %q，期望 -", res.Row.Target)
	}
}

// TestRestoreMigratesLegacyRows 断言存量记录（模式列为空）在恢复时归一并补写库。
func TestRestoreMigratesLegacyRows(t *testing.T) {
	setupDB(t)
	port := freePort(t)
	key := "0123456789abcdef"
	row := model.ProxyForward{
		Id: "legacy", ListenerWorker: "http1", HostID: "h1", HostName: "victim",
		Target: "127.0.0.1:3389", ListenPort: port,
		KeyCipher: crypto.AESEncrypt(key, testLocalKey),
		Status:    model.ProxyForwardActive, CreatedAt: time.Now().Unix(),
	}
	if err := model.CreateProxyForward(&row); err != nil {
		t.Fatalf("写入存量记录失败：%v", err)
	}

	mgr := NewManager(Config{
		LocalKey: testLocalKey, Bind: "127.0.0.1", PublicAddr: "127.0.0.1:1",
		RoutePath: "/x", PublicHost: "127.0.0.1", PortMin: 1, PortMax: 65535,
	})
	defer mgr.Shutdown()
	if err := mgr.Restore(); err != nil {
		t.Fatalf("Restore 失败：%v", err)
	}

	// 库里的模式列被补写为缺省值。
	stored, err := model.GetProxyForward("legacy")
	if err != nil {
		t.Fatalf("读取迁移后的记录失败：%v", err)
	}
	if stored.Mode != model.ProxyForwardModePort || stored.ExitMode != model.ProxyForwardExitBeacon ||
		stored.RelayTransport != model.ProxyForwardRelayDirect {
		t.Fatalf("存量记录模式列未迁移：%+v", stored)
	}

	// 列表按归一后的模式展示。
	views, err := mgr.List(false)
	if err != nil || len(views) != 1 {
		t.Fatalf("列表异常：views=%+v err=%v", views, err)
	}
	if views[0].Mode != "port" || views[0].ExitMode != "beacon" || views[0].Socks5 {
		t.Fatalf("存量记录的展示模式异常：%+v", views[0])
	}

	// 存量记录仍可幂等创建（空模式请求按缺省归一后与记录一致）。
	if _, err := mgr.Create(CreateRequest{
		ForwardID: "legacy", ListenerWorker: "http1", HostID: "h1",
		Target: "127.0.0.1:3389", ListenPort: port,
	}); err != nil {
		t.Fatalf("存量记录幂等创建失败：%v", err)
	}

	// 重新下发内容为六段。
	task, err := mgr.GetForwardTask("legacy")
	if err != nil {
		t.Fatalf("GetForwardTask 失败：%v", err)
	}
	if parts := strings.Split(task, "|"); len(parts) != 6 || parts[4] != "port" || parts[5] != "direct" {
		t.Fatalf("存量记录任务内容异常：%q", task)
	}
}

// TestForwardListBeaconWaiting 断言 beacon 出口、未接入后门时状态为 waiting。
func TestForwardListBeaconWaiting(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	createForwardWith(t, mgr, "beacon-wait", "port", "beacon", echoAddr, "")
	views, err := mgr.List(false)
	if err != nil || len(views) != 1 {
		t.Fatalf("列表异常：views=%+v err=%v", views, err)
	}
	if views[0].Status != StatusWaiting || views[0].ControlConnected {
		t.Fatalf("beacon 出口未接入后门时应为 waiting：%+v", views[0])
	}
}
