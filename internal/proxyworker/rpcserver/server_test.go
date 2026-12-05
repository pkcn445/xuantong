package rpcserver

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xuantong/internal/proxyworker/forward"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

const testLocalKey = "0123456789abcdef"

// freePort 取一个空闲端口（测试辅助）。
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("取空闲端口失败：%v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// newTestServer 构造一个连到测试库的 RPC 服务端。
func newTestServer(t *testing.T) (*Server, *forward.Manager) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "proxy_worker.db")
	testutil.OpenDB(t, dbPath)
	if err := model.AutoMigrate(model.DB, model.ProxyModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := model.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	base := freePort(t)
	if base > 65535-400 {
		base = 30000
	}
	mgr := forward.NewManager(forward.Config{
		LocalKey: testLocalKey, Bind: "127.0.0.1",
		PublicAddr: "127.0.0.1:27006", RoutePath: "/proxy/test",
		PublicHost: "127.0.0.1", PortMin: base, PortMax: base + 200,
	})
	t.Cleanup(mgr.Shutdown)
	srv := &Server{
		Name: "proxy-test", Version: "test", Started: time.Now(), Manager: mgr,
		PublicAddr: "127.0.0.1:27006", RoutePath: "/proxy/test",
		ForwardBind: "127.0.0.1", ForwardPublicHost: "127.0.0.1",
		PortMin: base, PortMax: base + 200,
	}
	return srv, mgr
}

// TestGetStatusFeatures 断言 GetStatus 的 meta features 自述三个新特征。
func TestGetStatusFeatures(t *testing.T) {
	srv, _ := newTestServer(t)
	status, err := srv.GetStatus(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("GetStatus 失败：%v", err)
	}
	if status.GetKind() != "proxy" || status.GetSpec() != "proxy/v1" {
		t.Fatalf("节点身份异常：kind=%q spec=%q", status.GetKind(), status.GetSpec())
	}
	meta := workersdk.ParseProxyMeta(status.GetMetaJson())
	want := map[string]bool{
		workersdk.FeatureProxyStreamKeyV1: false,
		workersdk.FeatureSocksV1:          false,
		workersdk.FeatureUpstreamV1:       false,
		workersdk.FeaturePortProbeV1:      false,
	}
	for _, f := range meta.Features {
		if _, ok := want[f]; ok {
			want[f] = true
		}
	}
	for feature, found := range want {
		if !found {
			t.Fatalf("meta features 缺少 %s：%v", feature, meta.Features)
		}
	}
	if meta.PortMin != srv.PortMin || meta.PortMax != srv.PortMax {
		t.Fatalf("meta 端口区间异常：%+v", meta)
	}
	// 能力清单必须可解析，且声明了本轮新增的探测/互联操作。
	manifest, err := workersdk.ParseCapabilityManifest(status.GetCapabilityJson())
	if err != nil {
		t.Fatalf("能力清单不可解析：%v", err)
	}
	ids := map[string]bool{}
	for _, op := range manifest.Operations {
		ids[op.ID] = true
	}
	for _, id := range []string{
		"proxy.port.recommend", "proxy.port.check", "proxy.link.list", "proxy.link.create",
		"proxy.link.remove", "proxy.forward.probe", "proxy.top.graph", "proxy.top.status",
		"proxy.top.save", "proxy.top.run", "proxy.top.abort", "proxy.top.restore",
	} {
		if !ids[id] {
			t.Fatalf("能力清单缺少操作 %s", id)
		}
	}
}

// TestProbePortRPC 断言端口探测 RPC 的推荐与检查语义。
func TestProbePortRPC(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()

	rsp, err := srv.ProbePort(ctx, &pb.ProbePortReq{Port: 0})
	if err != nil {
		t.Fatalf("推荐端口失败：%v", err)
	}
	if !rsp.GetOk() || !rsp.GetAvailable() {
		t.Fatalf("推荐端口应答异常：%+v", rsp)
	}
	if int(rsp.GetPort()) < srv.PortMin || int(rsp.GetPort()) > srv.PortMax {
		t.Fatalf("推荐端口 %d 越界（%d-%d）", rsp.GetPort(), srv.PortMin, srv.PortMax)
	}
	if rsp.GetPortMin() != int32(srv.PortMin) || rsp.GetPortMax() != int32(srv.PortMax) {
		t.Fatalf("应答端口区间异常：%+v", rsp)
	}

	// 越界检查：ok=true（查询本身成功）但 available=false + reason。
	check, err := srv.ProbePort(ctx, &pb.ProbePortReq{Port: 1})
	if err != nil {
		t.Fatalf("检查端口失败：%v", err)
	}
	if !check.GetOk() || check.GetAvailable() || check.GetReason() == "" {
		t.Fatalf("越界端口检查结果异常：%+v", check)
	}
}

// TestCreateForwardRPC 断言 CreateForward 的模式字段、列表透出与六段任务内容。
func TestCreateForwardRPC(t *testing.T) {
	srv, mgr := newTestServer(t)
	ctx := context.Background()

	// SOCKS5 + worker 出口：不依赖后门。
	probe, _ := mgr.ProbePort(0)
	created, err := srv.CreateForward(ctx, &pb.CreateForwardReq{
		ForwardId: "fwd-socks", ListenPort: int32(probe.Port),
		Target: "-", Mode: "socks5", ExitMode: "worker",
	})
	if err != nil {
		t.Fatalf("CreateForward 调用失败：%v", err)
	}
	if !created.GetOk() {
		t.Fatalf("创建 SOCKS5 转发失败：%s", created.GetMessage())
	}
	if created.GetMode() != "socks5" || created.GetExitMode() != "worker" {
		t.Fatalf("创建应答模式字段异常：%+v", created)
	}
	if created.GetClientKey() == "" || created.GetAccessKey() == "" {
		t.Fatalf("创建应答缺少凭据：%+v", created)
	}

	// 列表透出模式字段，且不含 access key / 客户端凭据。
	list, err := srv.ListForwards(ctx, &pb.ListForwardsReq{AliveOnly: true})
	if err != nil {
		t.Fatalf("ListForwards 失败：%v", err)
	}
	if len(list.GetForwards()) != 1 {
		t.Fatalf("列表条数 = %d", len(list.GetForwards()))
	}
	msg := list.GetForwards()[0]
	if msg.GetMode() != "socks5" || msg.GetExitMode() != "worker" || !msg.GetSocks5() || msg.GetTarget() != "-" {
		t.Fatalf("列表模式字段异常：%+v", msg)
	}
	if msg.GetStatus() != forward.StatusForwarding || !msg.GetControlConnected() {
		t.Fatalf("worker 出口的状态应为 forwarding：%+v", msg)
	}

	// worker 出口没有重新下发语义。
	task, err := srv.GetForwardTask(ctx, &pb.ForwardIdReq{ForwardId: "fwd-socks"})
	if err != nil {
		t.Fatalf("GetForwardTask 调用失败：%v", err)
	}
	if task.GetOk() {
		t.Fatalf("worker 出口不应有重新下发内容：%+v", task)
	}

	// 固定目标 + beacon 出口：六段任务内容。
	probeFixed, err := mgr.ProbePort(0)
	if err != nil {
		t.Fatalf("推荐端口失败：%v", err)
	}
	fixedPort := probeFixed.Port
	fixed, err := srv.CreateForward(ctx, &pb.CreateForwardReq{
		ForwardId: "fwd-fixed", ListenPort: int32(fixedPort),
		Target: "127.0.0.1:3389", Mode: "port", ExitMode: "beacon", RelayTransport: "lateral",
	})
	if err != nil || !fixed.GetOk() {
		t.Fatalf("创建固定转发失败：%+v err=%v", fixed, err)
	}
	fixedTask, err := srv.GetForwardTask(ctx, &pb.ForwardIdReq{ForwardId: "fwd-fixed"})
	if err != nil {
		t.Fatalf("GetForwardTask 调用失败：%v", err)
	}
	if !fixedTask.GetOk() {
		t.Fatalf("固定转发重新下发失败：%s", fixedTask.GetMessage())
	}
	parts := strings.Split(fixedTask.GetContent(), "|")
	if len(parts) != 6 || parts[2] != "127.0.0.1:3389" || parts[3] != "fwd-fixed" ||
		parts[4] != "port" || parts[5] != "lateral" {
		t.Fatalf("任务内容不是六段：%q", fixedTask.GetContent())
	}
}

// TestCreateForwardValidationRPC 断言业务失败用 ok=false + message，而非 gRPC 错误。
func TestCreateForwardValidationRPC(t *testing.T) {
	srv, mgr := newTestServer(t)
	ctx := context.Background()
	probe, _ := mgr.ProbePort(0)

	cases := []*pb.CreateForwardReq{
		{ForwardId: "", ListenPort: int32(probe.Port), Target: "-", Mode: "socks5"},
		{ForwardId: "bad-mode", ListenPort: int32(probe.Port), Target: "-", Mode: "http"},
		{ForwardId: "bad-target", ListenPort: int32(probe.Port), Target: "1.2.3.4:3389", Mode: "socks5"},
		{ForwardId: "bad-exit", ListenPort: int32(probe.Port), Target: "-", Mode: "socks5", ExitMode: "upstream"},
	}
	for i, req := range cases {
		rsp, err := srv.CreateForward(ctx, req)
		if err != nil {
			t.Fatalf("用例 %d 不应返回 gRPC 错误：%v", i, err)
		}
		if rsp.GetOk() {
			t.Fatalf("用例 %d 应业务失败：%+v", i, rsp)
		}
		if rsp.GetMessage() == "" {
			t.Fatalf("用例 %d 缺少可读失败原因", i)
		}
	}
}

// TestProbeForwardTargetRPC 断言目标探测失败路径（非 SOCKS5 转发）。
func TestProbeForwardTargetRPC(t *testing.T) {
	srv, mgr := newTestServer(t)
	ctx := context.Background()
	probe, _ := mgr.ProbePort(0)
	if _, err := srv.CreateForward(ctx, &pb.CreateForwardReq{
		ForwardId: "fwd-fixed", ListenPort: int32(probe.Port),
		Target: "127.0.0.1:3389", Mode: "port", ExitMode: "worker",
	}); err != nil {
		t.Fatalf("CreateForward 失败：%v", err)
	}
	rsp, err := srv.ProbeForwardTarget(ctx, &pb.ProbeForwardReq{
		ForwardId: "fwd-fixed", Target: "127.0.0.1:445", TimeoutMs: 500,
	})
	if err != nil {
		t.Fatalf("ProbeForwardTarget 不应返回 gRPC 错误：%v", err)
	}
	if rsp.GetOk() {
		t.Fatalf("非 SOCKS5 转发不应探测成功：%+v", rsp)
	}
}

// TestUpstreamLinkRPC 断言互联通道 RPC 的失败语义、列表与幂等删除。
func TestUpstreamLinkRPC(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()

	list, err := srv.ListUpstreamLinks(ctx, &pb.Empty{})
	if err != nil {
		t.Fatalf("ListUpstreamLinks 失败：%v", err)
	}
	if len(list.GetLinks()) != 0 {
		t.Fatalf("初始列表应为空：%+v", list)
	}

	// 缺口令：业务失败，不是 gRPC 错误。
	rsp, err := srv.CreateUpstreamLink(ctx, &pb.CreateUpstreamLinkReq{
		LinkId: "link-1", PeerAddr: "127.0.0.1:1", PeerForwardId: "peer", Username: "peer",
	})
	if err != nil {
		t.Fatalf("CreateUpstreamLink 不应返回 gRPC 错误：%v", err)
	}
	if rsp.GetOk() || rsp.GetMessage() == "" {
		t.Fatalf("缺口令应业务失败：%+v", rsp)
	}

	// 删除不存在的通道：幂等成功。
	ack, err := srv.RemoveUpstreamLink(ctx, &pb.UpstreamLinkIdReq{LinkId: "no-such"})
	if err != nil {
		t.Fatalf("RemoveUpstreamLink 调用失败：%v", err)
	}
	if !ack.GetOk() {
		t.Fatalf("删除不存在的通道应幂等成功：%+v", ack)
	}
}
