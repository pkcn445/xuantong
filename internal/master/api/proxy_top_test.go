package api

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// fakeTopListener 是只为代理 TOP 测试服务的假监听器：可返回多台主机，
// 并记录收到的 0xB5 任务。
type fakeTopListener struct {
	pb.UnimplementedListenerWorkerServiceServer

	hosts   []*pb.HostInfoMsg
	sent    []string
	sendErr error
}

func (f *fakeTopListener) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"}, nil
}

func (f *fakeTopListener) ListHosts(context.Context, *pb.Empty) (*pb.HostList, error) {
	return &pb.HostList{Hosts: f.hosts}, nil
}

func (f *fakeTopListener) GetHostInfo(_ context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	for _, info := range f.hosts {
		if info.GetId() == req.GetHostId() {
			return info, nil
		}
	}
	return nil, status.Error(codes.NotFound, "host not found")
}

func (f *fakeTopListener) SendCommand(_ context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	f.sent = append(f.sent, req.GetType()+"|"+req.GetContent())
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeTopListener) sentCommands() []string {
	return append([]string(nil), f.sent...)
}

// startListenerFakeServer 启动一个实现监听器服务接口的假 gRPC 节点。
func startListenerFakeServer(t *testing.T, fake *fakeTopListener) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// proxyTopTestHost 构造一台测试主机（具备代理面全部能力）。
func proxyTopTestHost(id, hostname, localIP string, online bool) *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: id, Hostname: hostname, LocalIp: localIP, RemoteIp: localIP,
		OsType: "windows", Online: online,
		Caps: "proxy_stream_key_v1,proxy_socks_v1,proxy_relay_v1",
	}
}

// setupProxyTopTest 装配 TOP 测试环境：一个已升级代理节点 + 一个假监听器
// （host-1 已建转发、host-2 未代理、host-3 是 host-1 的内网叶子）。
func setupProxyTopTest(t *testing.T) (*Handler, *fakeProxyNode, *fakeTopListener) {
	t.Helper()
	h := setupAPITest(t)
	proxyFake := &fakeProxyNode{
		createOK: true, taskOK: true, trackCreated: true,
		controlConnected: true, probePort: 30001,
		probeTargetRsp: &pb.ProbeForwardRsp{Ok: true, RttMs: 8},
	}
	addFakeProxyNode(t, h, "proxy-s", proxyFake,
		`{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid","forward_bind":"0.0.0.0","forward_public_host":"10.0.0.9","port_min":20000,"port_max":60000,"features":["proxy_stream_key_v1","socks5_v1","upstream_v1","port_probe_v1"]}`)

	child := proxyTopTestHost("host-3", "WIN7-LEAF", "10.0.0.3", true)
	child.Lateral = &pb.LateralInfo{
		LinkId: "l1", ParentHostId: "host-1", RootHostId: "host-1", Depth: 1,
		Transport: "tcp", Direction: "bind", State: "active",
	}
	listener := &fakeTopListener{hosts: []*pb.HostInfoMsg{
		proxyTopTestHost("host-1", "WIN7-TEST", "10.0.0.2", true),
		proxyTopTestHost("host-2", "WIN7-SECOND", "10.0.0.4", true),
		child,
	}}
	addr := startListenerFakeServer(t, listener)
	if err := h.Registry.AddNode(registryKindListener, "node-a", addr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	for _, host := range listener.hosts {
		h.Registry.RememberHost(host.GetId(), "node-a")
	}
	return h, proxyFake, listener
}

// registryKindListener 是监听器在台账中的类型标识。
const registryKindListener = "listener"

// proxyTopGraphBody 构造 plan/save 的 graph body。
func proxyTopGraphBody(nodes, edges []map[string]interface{}) map[string]interface{} {
	if nodes == nil {
		nodes = []map[string]interface{}{}
	}
	if edges == nil {
		edges = []map[string]interface{}{}
	}
	return map[string]interface{}{"nodes": nodes, "edges": edges}
}

// proxyTopPlannedNode 构造一个 planned 主机节点（前端从左侧拖入的形态）。
func proxyTopPlannedNode(hostID, hostname, localIP string) map[string]interface{} {
	return map[string]interface{}{
		"id": "h:" + hostID, "kind": "host", "worker": "proxy-s", "host_id": hostID,
		"name": hostname, "x": 420, "y": 120,
		"meta": map[string]interface{}{
			"planned": true, "local_ip": localIP, "os": "windows", "host_id": hostID,
		},
	}
}

// parseProgress 解析 plan 的进度 JSON。
func parseProgress(t *testing.T, plan *model.ProxyTopPlan) map[string]interface{} {
	t.Helper()
	var progress map[string]interface{}
	if err := json.Unmarshal([]byte(plan.ProgressJSON), &progress); err != nil {
		t.Fatalf("解析进度失败：%v（%s）", err, plan.ProgressJSON)
	}
	return progress
}

// waitTopPlanStatus 轮询等待 plan 进入指定状态。
func waitTopPlanStatus(t *testing.T, worker, wanted string, timeout time.Duration) *model.ProxyTopPlan {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		plan, err := model.GetProxyTopPlan(worker)
		if err != nil {
			t.Fatalf("读取 plan 失败：%v", err)
		}
		if plan != nil && plan.Status == wanted {
			return plan
		}
		if time.Now().After(deadline) {
			state := ""
			if plan != nil {
				state = plan.Status + " " + plan.Error + " " + plan.ProgressJSON
			}
			t.Fatalf("等待 plan 状态 %s 超时，当前：%s", wanted, state)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestProxyTopGraphAggregates 验证 TOP 图聚合：worker/host/lateral/attach 边、
// 未代理主机与统计。
func TestProxyTopGraphAggregates(t *testing.T) {
	h, proxyFake, _ := setupProxyTopTest(t)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f1", ListenerWorker: "node-a", HostId: "host-1", HostName: "WIN7-TEST",
		HostIp: "10.0.0.2", HostOs: "windows", Target: "-", ListenPort: 30001,
		Status: "active", ControlConnected: true, Mode: proxyModeSocks5,
		ExitMode: proxyExitBeacon, RelayTransport: proxyRelayDirect,
	}}

	res := callProxyTestHandler(t, h, h.ProxyTopGraph, "/api/v1/c2/proxy/top/graph",
		map[string]interface{}{"worker": "proxy-s"}, "operator")
	if res.Code != 200 {
		t.Fatalf("TOP 图查询失败：%s", res.Raw)
	}
	var graph proxyTopGraphRsp
	envelope := struct {
		Data *proxyTopGraphRsp `json:"data"`
	}{Data: &graph}
	if err := json.Unmarshal([]byte(res.Raw), &envelope); err != nil {
		t.Fatalf("解析 TOP 图失败：%v", err)
	}
	if len(graph.Nodes) < 3 {
		t.Fatalf("节点数不足（worker + host-1 + host-3）：%s", res.Raw)
	}
	ids := map[string]proxyTopNode{}
	for _, n := range graph.Nodes {
		ids[n.ID] = n
	}
	if _, ok := ids["w:proxy-s"]; !ok {
		t.Fatalf("缺少 worker 节点：%v", ids)
	}
	if node, ok := ids["h:host-1"]; !ok {
		t.Fatalf("缺少已代理主机节点：%v", ids)
	} else if node.Meta.ForwardID != "f1" || node.Meta.Mode != proxyModeSocks5 {
		t.Fatalf("已代理主机 meta 异常：%+v", node.Meta)
	}
	if _, ok := ids["h:host-3"]; !ok {
		t.Fatalf("缺少内网叶子节点：%v", ids)
	}

	kinds := map[string]int{}
	for _, e := range graph.Edges {
		kinds[e.Kind]++
	}
	if kinds[proxyTopEdgeAttach] != 1 || kinds[proxyTopEdgeLateral] != 1 {
		t.Fatalf("边类型统计异常：%v（%s）", kinds, res.Raw)
	}
	if graph.Stats.Proxied != 1 || graph.Stats.Socks5 != 1 || graph.Stats.Workers != 1 {
		t.Fatalf("统计异常：+%+v", graph.Stats)
	}
	unproxied := map[string]bool{}
	for _, u := range graph.UnproxiedHosts {
		unproxied[u.HostID] = true
	}
	if !unproxied["host-2"] {
		t.Fatalf("未代理主机缺少 host-2：%+v", graph.UnproxiedHosts)
	}
	if !unproxied["host-3"] {
		t.Fatalf("内网叶子也应列出并标注 lateral_parent：+%+v", graph.UnproxiedHosts)
	}
}

// TestProxyTopPlanSaveAndLock 验证草稿保存、状态查询与执行期锁定。
func TestProxyTopPlanSaveAndLock(t *testing.T) {
	h, _, _ := setupProxyTopTest(t)
	body := proxyTopGraphBody([]map[string]interface{}{
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
	}, nil)
	res := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "name": "草稿", "graph": body}, "operator")
	if res.Code != 200 || res.Data["status"] != model.ProxyTopDraft {
		t.Fatalf("保存草稿失败：%s", res.Raw)
	}
	planID, _ := res.Data["plan_id"].(string)
	if planID == "" {
		t.Fatalf("缺少 plan_id：%s", res.Raw)
	}

	res = callProxyTestHandler(t, h, h.ProxyTopStatus, "/api/v1/c2/proxy/top/status",
		map[string]interface{}{"worker": "proxy-s", "plan_id": planID}, "operator")
	if res.Code != 200 || res.Data["status"] != model.ProxyTopDraft {
		t.Fatalf("状态查询失败：%s", res.Raw)
	}
	if res.Data["plan_id"] != planID {
		t.Fatalf("状态响应 plan_id 不一致：%s", res.Raw)
	}

	// 人为置 running：保存草稿必须被拒（执行期锁定）。
	if err := model.UpdateProxyTopPlanRun(planID, model.ProxyTopRunning, "", "{}", time.Now().Unix(), time.Now().Unix(), 0); err != nil {
		t.Fatalf("置 running 失败：%v", err)
	}
	res = callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": body}, "operator")
	if res.Code != 400 || !containsText(res.Message, "执行中") {
		t.Fatalf("running 时保存草稿未被拒绝：%s", res.Raw)
	}
}

// containsText 判断 s 是否包含子串（测试断言用）。
func containsText(s, sub string) bool { return strings.Contains(s, sub) }

// TestProxyTopRunSuccess 验证编排执行成功：planned 主机建 SOCKS5 转发、
// 下发 0xB5、等待隧道接入后置 success。
func TestProxyTopRunSuccess(t *testing.T) {
	h, proxyFake, listener := setupProxyTopTest(t)
	body := proxyTopGraphBody([]map[string]interface{}{
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
	}, nil)
	save := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": body}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存草稿失败：%s", save.Raw)
	}

	run := callProxyTestHandler(t, h, h.ProxyTopRun, "/api/v1/c2/proxy/top/run",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if run.Code != 200 || run.Data["status"] != model.ProxyTopRunning {
		t.Fatalf("执行编排失败：%s", run.Raw)
	}

	plan := waitTopPlanStatus(t, "proxy-s", model.ProxyTopSuccess, 8*time.Second)
	if plan.Error != "" {
		t.Fatalf("成功任务不应有错误：%s", plan.Error)
	}
	if len(proxyFake.created) != 1 {
		t.Fatalf("CreateForward 次数 = %d", len(proxyFake.created))
	}
	req := proxyFake.created[0]
	if req.GetMode() != proxyModeSocks5 || req.GetExitMode() != proxyExitBeacon || req.GetTarget() != "-" {
		t.Fatalf("planned 主机转发模式异常：%+v", req)
	}
	sent := listener.sentCommands()
	if len(sent) != 1 || !containsText(sent[0], "|socks5|direct") {
		t.Fatalf("0xB5 内容异常：%v", sent)
	}
	progress := parseProgress(t, plan)
	nodes, _ := progress["nodes"].([]interface{})
	if len(nodes) != 1 {
		t.Fatalf("进度节点数 = %d（%s）", len(nodes), plan.ProgressJSON)
	}
	step := nodes[0].(map[string]interface{})
	if step["status"] != proxyTopStepSuccess || step["forward_id"] != req.GetForwardId() {
		t.Fatalf("节点进度异常：%+v", step)
	}
	if step["id"] != "h:host-2" {
		t.Fatalf("进度视图 id 应为图内节点 id：%+v", step)
	}
}

// TestProxyTopRunReusesExistingForward 验证幂等：草稿里的 planned 主机若已
// 有生效转发（上一轮执行留下），执行时直接复用、不重复创建。
func TestProxyTopRunReusesExistingForward(t *testing.T) {
	h, proxyFake, _ := setupProxyTopTest(t)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f-existing", ListenerWorker: "node-a", HostId: "host-2", HostName: "WIN7-SECOND",
		Target: "-", ListenPort: 30005, Status: "active", ControlConnected: true,
		Mode: proxyModeSocks5, ExitMode: proxyExitBeacon,
	}}
	body := proxyTopGraphBody([]map[string]interface{}{
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
	}, nil)
	save := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": body}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存草稿失败：%s", save.Raw)
	}
	run := callProxyTestHandler(t, h, h.ProxyTopRun, "/api/v1/c2/proxy/top/run",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if run.Code != 200 {
		t.Fatalf("执行编排失败：%s", run.Raw)
	}
	plan := waitTopPlanStatus(t, "proxy-s", model.ProxyTopSuccess, 8*time.Second)
	if len(proxyFake.created) != 0 {
		t.Fatalf("已有生效转发时不应重复创建：%d", len(proxyFake.created))
	}
	if !containsText(plan.ProgressJSON, "f-existing") {
		t.Fatalf("进度应记录复用的已有转发：%s", plan.ProgressJSON)
	}
}

// TestProxyTopRunFailureAndRestore 验证边探测失败 → 任务 failed、已建资源保留，
// restore 删除本轮创建的转发并恢复执行前图。
func TestProxyTopRunFailureAndRestore(t *testing.T) {
	h, proxyFake, listener := setupProxyTopTest(t)
	proxyFake.probeTargetRsp = &pb.ProbeForwardRsp{Ok: false, Message: "目标端口拒绝连接"}
	nodes := []map[string]interface{}{
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
		proxyTopPlannedNode("host-1", "WIN7-TEST", "10.0.0.2"),
	}
	edges := []map[string]interface{}{{
		"id": "e:probe:1", "from": "h:host-2", "to": "h:host-1", "kind": "probe",
		"probe_target": "10.0.0.2:445",
	}}
	body := proxyTopGraphBody(nodes, edges)
	save := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": body}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存草稿失败：%s", save.Raw)
	}
	run := callProxyTestHandler(t, h, h.ProxyTopRun, "/api/v1/c2/proxy/top/run",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if run.Code != 200 {
		t.Fatalf("执行编排失败：%s", run.Raw)
	}
	plan := waitTopPlanStatus(t, "proxy-s", model.ProxyTopFailed, 8*time.Second)
	if !containsText(plan.Error, "探测") {
		t.Fatalf("失败原因应包含探测错误：%q", plan.Error)
	}
	if len(proxyFake.created) != 2 {
		t.Fatalf("两个 planned 主机应各建一条转发：%d", len(proxyFake.created))
	}
	// 已建转发保留（供恢复）。
	if len(listener.sentCommands()) != 2 {
		t.Fatalf("0xB5 下发次数 = %d", len(listener.sentCommands()))
	}
	progress := parseProgress(t, plan)
	edgeSteps, _ := progress["edges"].([]interface{})
	if len(edgeSteps) != 1 || edgeSteps[0].(map[string]interface{})["status"] != proxyTopStepFailed {
		t.Fatalf("边进度应为 failed：%s", plan.ProgressJSON)
	}

	restore := callProxyTestHandler(t, h, h.ProxyTopRestore, "/api/v1/c2/proxy/top/restore",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if restore.Code != 200 {
		t.Fatalf("恢复失败：%s", restore.Raw)
	}
	if restore.Data["status"] != model.ProxyTopDraft {
		t.Fatalf("恢复后状态应为 draft：%s", restore.Raw)
	}
	if len(proxyFake.removed) != 2 {
		t.Fatalf("恢复应删除本轮创建的 2 条转发：%v", proxyFake.removed)
	}
	reloaded, err := model.GetProxyTopPlan("proxy-s")
	if err != nil || reloaded == nil {
		t.Fatalf("读取恢复后的 plan 失败：%v", err)
	}
	if reloaded.GraphJSON != reloaded.SnapshotJSON {
		t.Fatalf("图未恢复为执行前快照：graph=%s snapshot=%s", reloaded.GraphJSON, reloaded.SnapshotJSON)
	}
}

// TestProxyTopRunAbort 验证执行中终止：取消剩余步骤、清理本轮创建的转发、
// 图恢复为执行前快照、状态 aborted。
func TestProxyTopRunAbort(t *testing.T) {
	h, proxyFake, _ := setupProxyTopTest(t)
	// 控制隧道永不接入：任务停在等待步骤，便于测试中止。
	proxyFake.controlConnected = false
	body := proxyTopGraphBody([]map[string]interface{}{
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
	}, nil)
	save := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": body}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存草稿失败：%s", save.Raw)
	}
	run := callProxyTestHandler(t, h, h.ProxyTopRun, "/api/v1/c2/proxy/top/run",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if run.Code != 200 {
		t.Fatalf("执行编排失败：%s", run.Raw)
	}
	// 等 goroutine 建好转发（进度里出现 forward_id）再中止。
	deadline := time.Now().Add(5 * time.Second)
	for {
		plan, err := model.GetProxyTopPlan("proxy-s")
		if err == nil && plan != nil && containsText(plan.ProgressJSON, "forward_id") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待转发创建超时：%+v", plan)
		}
		time.Sleep(50 * time.Millisecond)
	}
	abort := callProxyTestHandler(t, h, h.ProxyTopAbort, "/api/v1/c2/proxy/top/abort",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if abort.Code != 200 || abort.Data["status"] != model.ProxyTopAborted {
		t.Fatalf("终止失败：%s", abort.Raw)
	}
	// goroutine 收尾：清理资源后状态仍为 aborted。
	deadline = time.Now().Add(8 * time.Second)
	for {
		if len(proxyFake.removed) >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("中止后未清理本轮创建的转发：removed=%v", proxyFake.removed)
		}
		time.Sleep(50 * time.Millisecond)
	}
	plan := waitTopPlanStatus(t, "proxy-s", model.ProxyTopAborted, 8*time.Second)
	if plan.GraphJSON != plan.SnapshotJSON {
		t.Fatalf("中止后图未恢复：graph=%s snapshot=%s", plan.GraphJSON, plan.SnapshotJSON)
	}
}

// TestProxyTopRunRejectsEmptyAndOffline 验证空编排与离线主机的预检拒绝。
func TestProxyTopRunRejectsEmptyAndOffline(t *testing.T) {
	h, _, listener := setupProxyTopTest(t)
	// 空图
	save := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": proxyTopGraphBody(nil, nil)}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存空草稿失败：%s", save.Raw)
	}
	run := callProxyTestHandler(t, h, h.ProxyTopRun, "/api/v1/c2/proxy/top/run",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if run.Code != 400 || !containsText(run.Message, "编排为空") {
		t.Fatalf("空编排未被拒绝：%s", run.Raw)
	}

	// 离线主机
	listener.hosts[1].Online = false // host-2
	body := proxyTopGraphBody([]map[string]interface{}{
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
	}, nil)
	save = callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": body}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存草稿失败：%s", save.Raw)
	}
	run = callProxyTestHandler(t, h, h.ProxyTopRun, "/api/v1/c2/proxy/top/run",
		map[string]interface{}{"worker": "proxy-s"}, "admin")
	if run.Code != 400 || !containsText(run.Message, "不在线") {
		t.Fatalf("离线主机未被预检拒绝：%s", run.Raw)
	}
}

// TestProxyTopGraphInvalid 验证草稿图结构校验：重复 id、自环、同向重复边。
func TestProxyTopGraphInvalid(t *testing.T) {
	h, _, _ := setupProxyTopTest(t)
	cases := []struct {
		name string
		body map[string]interface{}
	}{
		{
			name: "重复节点 id",
			body: proxyTopGraphBody([]map[string]interface{}{
				proxyTopPlannedNode("host-2", "A", "10.0.0.4"),
				proxyTopPlannedNode("host-2", "B", "10.0.0.5"),
			}, nil),
		},
		{
			name: "自环",
			body: proxyTopGraphBody([]map[string]interface{}{
				proxyTopPlannedNode("host-2", "A", "10.0.0.4"),
			}, []map[string]interface{}{{
				"id": "e1", "from": "h:host-2", "to": "h:host-2", "kind": "probe",
			}}),
		},
		{
			name: "同向重复边",
			body: proxyTopGraphBody([]map[string]interface{}{
				proxyTopPlannedNode("host-2", "A", "10.0.0.4"),
				proxyTopPlannedNode("host-1", "B", "10.0.0.2"),
			}, []map[string]interface{}{
				{"id": "e1", "from": "h:host-2", "to": "h:host-1", "kind": "probe"},
				{"id": "e2", "from": "h:host-2", "to": "h:host-1", "kind": "probe"},
			}),
		},
		{
			name: "边端点不存在",
			body: proxyTopGraphBody([]map[string]interface{}{
				proxyTopPlannedNode("host-2", "A", "10.0.0.4"),
			}, []map[string]interface{}{{
				"id": "e1", "from": "h:host-2", "to": "h:ghost", "kind": "probe",
			}}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
				map[string]interface{}{"worker": "proxy-s", "graph": tc.body}, "operator")
			if res.Code != 400 {
				t.Fatalf("非法草稿未被拒绝：%s", res.Raw)
			}
		})
	}
}

// TestProxyTopGraphDedupesPlannedNodeAfterRun 验证执行后同一台主机不重复出现：
// 草稿里 plan:<uuid> 的 planned 节点在真实 h:<host_id> 节点出现后应被跳过，
// 引用它的失败计划边重映射到真实节点并保留失败原因（前端仍标红）。
func TestProxyTopGraphDedupesPlannedNodeAfterRun(t *testing.T) {
	h, proxyFake, _ := setupProxyTopTest(t)
	// host-1 已有真实转发，因此图上会有真实节点 h:host-1。
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f1", ListenerWorker: "node-a", HostId: "host-1", HostName: "WIN7-TEST",
		HostIp: "10.0.0.2", HostOs: "windows", Target: "-", ListenPort: 30001,
		Status: "active", ControlConnected: true, Mode: proxyModeSocks5,
		ExitMode: proxyExitBeacon, RelayTransport: proxyRelayDirect,
	}}
	draftBody := proxyTopGraphBody([]map[string]interface{}{
		{
			"id": "plan:uuid-1", "kind": "host", "worker": "proxy-s",
			"name": "WIN7-TEST", "x": 500, "y": 200,
			"meta": map[string]interface{}{
				"planned": true, "host_id": "host-1", "local_ip": "10.0.0.2", "os": "windows",
			},
		},
		proxyTopPlannedNode("host-2", "WIN7-SECOND", "10.0.0.4"),
	}, []map[string]interface{}{{
		"id": "e:probe:1", "from": "plan:uuid-1", "to": "h:host-2", "kind": "probe",
		"status": "failed", "error": "目标端口拒绝连接", "probe_target": "10.0.0.4:445",
	}})
	save := callProxyTestHandler(t, h, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save",
		map[string]interface{}{"worker": "proxy-s", "graph": draftBody}, "operator")
	if save.Code != 200 {
		t.Fatalf("保存草稿失败：%s", save.Raw)
	}

	res := callProxyTestHandler(t, h, h.ProxyTopGraph, "/api/v1/c2/proxy/top/graph",
		map[string]interface{}{"worker": "proxy-s"}, "operator")
	if res.Code != 200 {
		t.Fatalf("TOP 图查询失败：%s", res.Raw)
	}
	var graph proxyTopGraphRsp
	envelope := struct {
		Data *proxyTopGraphRsp `json:"data"`
	}{Data: &graph}
	if err := json.Unmarshal([]byte(res.Raw), &envelope); err != nil {
		t.Fatalf("解析 TOP 图失败：%v", err)
	}

	ids := map[string]proxyTopNode{}
	hostCount := map[string]int{}
	for _, n := range graph.Nodes {
		ids[n.ID] = n
		if n.Kind == proxyTopNodeHost {
			hostCount[proxyTopHostIDText(n)]++
		}
	}
	if _, ok := ids["plan:uuid-1"]; ok {
		t.Fatalf("执行后同一主机不应重复出现 planned 节点：%v", ids)
	}
	if _, ok := ids["h:host-1"]; !ok {
		t.Fatalf("缺少真实主机节点 h:host-1：%v", ids)
	}
	if hostCount["host-1"] != 1 {
		t.Fatalf("host-1 在图里出现 %d 次，应为 1", hostCount["host-1"])
	}

	var probeEdge *proxyTopEdge
	for i := range graph.Edges {
		if graph.Edges[i].ID == "e:probe:1" {
			probeEdge = &graph.Edges[i]
			break
		}
	}
	if probeEdge == nil {
		t.Fatalf("失败计划边不可见：%s", res.Raw)
	}
	if probeEdge.From != "h:host-1" || probeEdge.To != "h:host-2" {
		t.Fatalf("计划边未重映射到真实节点：%+v", probeEdge)
	}
	if probeEdge.Status != proxyTopStepFailed || probeEdge.Error != "目标端口拒绝连接" {
		t.Fatalf("失败计划边的状态/原因丢失：%+v", probeEdge)
	}
}

// proxyTopHostIDText 取图节点的 host_id（测试用）。
func proxyTopHostIDText(n proxyTopNode) string {
	if strings.TrimSpace(n.HostID) != "" {
		return n.HostID
	}
	return strings.TrimPrefix(n.ID, "h:")
}

// 保留测试文件末尾的空行（避免 Go 工具链对尾随注释的格式告警）。
