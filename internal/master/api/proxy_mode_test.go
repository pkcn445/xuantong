package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
)

// setupProxyModeTest 搭一套「已升级代理节点 + 具备代理能力的监听器」环境。
//
// 代理节点自述 socks5/upstream/port_probe 特征；主机 caps 同时具备
// per-stream 密钥、SOCKS5 动态目标与横向中继能力，便于覆盖模式矩阵。
func setupProxyModeTest(t *testing.T) (*Handler, *fakeProxyNode, *addFakeHTTP) {
	t.Helper()
	h := setupAPITest(t)
	proxyFake := &fakeProxyNode{
		createOK: true, taskOK: true, trackCreated: true,
		clientKey: "clientkey0123456789abcdef0123456789abcd",
	}
	addFakeProxyNode(t, h, "proxy-s", proxyFake,
		`{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid","forward_bind":"0.0.0.0","forward_public_host":"10.0.0.9","port_min":20000,"port_max":60000,"features":["proxy_stream_key_v1","socks5_v1","upstream_v1","port_probe_v1"]}`)

	httpFake := &addFakeHTTP{
		st:  &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"},
		ack: &pb.Ack{Ok: true},
		hostInfo: &pb.HostInfoMsg{
			Id: "host-1", Hostname: "victim", LocalIp: "10.0.0.2", RemoteIp: "203.0.113.5",
			OsType: "windows", Online: true,
			Caps: "proxy_stream_key_v1,proxy_socks_v1,proxy_relay_v1",
		},
	}
	addr, _ := startServerWithFake(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")
	return h, proxyFake, httpFake
}

// addFakeProxyNode 启动一个假代理节点并加入台账。
func addFakeProxyNode(t *testing.T, h *Handler, name string, fake *fakeProxyNode, meta string) {
	t.Helper()
	addr := startProxyFakeServer(t, fake)
	if err := h.Registry.AddNode(registry.KindProxy, name, addr, apiTestKey,
		meta, "", "1.0.0", "proxy/v1", "", ""); err != nil {
		t.Fatalf("添加代理节点 %s 失败：%v", name, err)
	}
}

// legacyModeProxyNode 是只实现存量方法、未升级的代理节点（可选 RPC 回 UNIMPLEMENTED）。
type legacyModeProxyNode struct {
	pb.UnimplementedProxyWorkerServiceServer
	mu      sync.Mutex
	created []*pb.CreateForwardReq
}

func (f *legacyModeProxyNode) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "proxy-old", Kind: "proxy", Spec: "proxy/v1"}, nil
}

func (f *legacyModeProxyNode) CreateForward(_ context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
	f.mu.Lock()
	f.created = append(f.created, req)
	f.mu.Unlock()
	return &pb.CreateForwardRsp{
		Ok: true, ForwardId: req.GetForwardId(),
		ControlWsAddr: "ws://10.0.0.9:27006/proxy/uuid", AccessKey: "0123456789abcdef",
		PublicAddr: "10.0.0.9:20080", ListenPort: req.GetListenPort(),
		Target: req.GetTarget(), Status: "active",
	}, nil
}

func (f *legacyModeProxyNode) ListForwards(context.Context, *pb.ListForwardsReq) (*pb.ListForwardsRsp, error) {
	return &pb.ListForwardsRsp{}, nil
}

// addLegacyProxyNode 启动一个未升级的假代理节点并加入台账（特征只有流密钥）。
func addLegacyProxyNode(t *testing.T, h *Handler, name string) *legacyModeProxyNode {
	t.Helper()
	fake := &legacyModeProxyNode{}
	addr := startProxyServer(t, fake)
	if err := h.Registry.AddNode(registry.KindProxy, name, addr, apiTestKey,
		`{"public_addr":"10.0.0.9:27006","features":["proxy_stream_key_v1"]}`,
		"", "0.9.0", "proxy/v1", "", ""); err != nil {
		t.Fatalf("添加旧代理节点失败：%v", err)
	}
	return fake
}

// proxyTestCallResult 是一次 handler 调用的解析结果。
type proxyTestCallResult struct {
	Code    int                    `json:"code"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data"`
	Raw     string
}

// callProxyTestHandler 用内嵌 gin 上下文调用一个控制面 handler。
func callProxyTestHandler(t *testing.T, h *Handler, handler gin.HandlerFunc,
	path string, body map[string]interface{}, role string) proxyTestCallResult {
	t.Helper()
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", path, bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", testUserOfRole(role))
	c.Set("role", role)
	handler(c)
	var res proxyTestCallResult
	res.Raw = w.Body.String()
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if res.Data == nil {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(w.Body.Bytes(), &envelope) == nil && len(envelope.Data) > 0 {
			_ = json.Unmarshal(envelope.Data, &res.Data)
		}
	}
	return res
}

// TestProxyForwardCreateSocks5SixSegments 验证 SOCKS5 转发的模式字段、端口
// 自动推荐与六段 0xB5 内容。
func TestProxyForwardCreateSocks5SixSegments(t *testing.T) {
	h, proxyFake, httpFake := setupProxyModeTest(t)
	res := callProxyTestHandler(t, h, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", map[string]interface{}{
		"worker": "proxy-s", "host_id": "host-1", "listen_port": 0,
		"mode": "socks5", "exit_mode": "beacon",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("创建 SOCKS5 转发失败：%s", res.Raw)
	}
	if len(proxyFake.created) != 1 {
		t.Fatalf("CreateForward 调用次数 = %d", len(proxyFake.created))
	}
	req := proxyFake.created[0]
	if req.GetMode() != proxyModeSocks5 || req.GetExitMode() != proxyExitBeacon {
		t.Fatalf("模式字段未透传：mode=%q exit=%q", req.GetMode(), req.GetExitMode())
	}
	if req.GetTarget() != "-" {
		t.Fatalf("SOCKS5 目标段应为 -，实际 %q", req.GetTarget())
	}
	if req.GetListenPort() != 30001 {
		t.Fatalf("未使用 ProbePort 推荐端口：%d", req.GetListenPort())
	}
	sent := httpFake.sentCommands()
	if len(sent) != 1 {
		t.Fatalf("未下发 0xB5：%v", sent)
	}
	want := "0xB5|ws://10.0.0.9:27006/proxy/uuid|0123456789abcdef|-|" +
		req.GetForwardId() + "|socks5|direct"
	if sent[0] != want {
		t.Fatalf("0xB5 = %q，期望 %q", sent[0], want)
	}
	// 后端侧 access key（16 位）不进入响应；外部客户端凭据允许一次性回显。
	if strings.Contains(res.Raw, "ws://") || strings.Contains(res.Raw, `"access_key"`) {
		t.Fatalf("响应泄露控制 ws/后端 access key：%s", res.Raw)
	}
}

// TestProxyForwardCreateLeafUsesLateral 验证内网叶子主机自动置 lateral 传输。
func TestProxyForwardCreateLeafUsesLateral(t *testing.T) {
	h, proxyFake, httpFake := setupProxyModeTest(t)
	httpFake.hostInfo.Lateral = &pb.LateralInfo{
		LinkId: "l1", ParentHostId: "host-p", RootHostId: "host-p", Depth: 1, State: "active",
	}
	res := callProxyTestHandler(t, h, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", map[string]interface{}{
		"worker": "proxy-s", "host_id": "host-1", "listen_port": 30500,
		"mode": "port", "target": "127.0.0.1:3389",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("内网叶子主机创建失败：%s", res.Raw)
	}
	req := proxyFake.created[0]
	if req.GetRelayTransport() != proxyRelayLateral {
		t.Fatalf("内网叶子应自动置 lateral，实际 %q", req.GetRelayTransport())
	}
	sent := httpFake.sentCommands()
	if len(sent) != 1 || !strings.HasSuffix(sent[0], "|port|lateral") {
		t.Fatalf("0xB5 未带 lateral 传输段：%v", sent)
	}
}

// TestProxyForwardCreateExitModes 验证 worker/upstream 出口不关联主机、不下发 0xB5。
func TestProxyForwardCreateExitModes(t *testing.T) {
	h, proxyFake, httpFake := setupProxyModeTest(t)

	// exit=worker：不需要主机，也不下发 0xB5。
	res := callProxyTestHandler(t, h, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", map[string]interface{}{
		"worker": "proxy-s", "listen_port": 30600, "target": "127.0.0.1:8080",
		"mode": "port", "exit_mode": "worker",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("本机出口创建失败：%s", res.Raw)
	}
	if len(proxyFake.created) != 1 || proxyFake.created[0].GetExitMode() != proxyExitWorker {
		t.Fatalf("本机出口未透传：%+v", proxyFake.created)
	}
	if got := len(httpFake.sentCommands()); got != 0 {
		t.Fatalf("本机出口不应下发 0xB5：%d", got)
	}

	// mode=socks5 + exit=upstream：允许，不关联主机；需存在可用互联通道。
	proxyFake.links = []*pb.UpstreamLinkMsg{{Id: "link-1", Status: "active"}}
	res = callProxyTestHandler(t, h, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", map[string]interface{}{
		"worker": "proxy-s", "listen_port": 30601, "mode": "socks5",
		"exit_mode": "upstream", "upstream_link_id": "link-1",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("SOCKS5+upstream 创建失败：%s", res.Raw)
	}
	last := proxyFake.created[len(proxyFake.created)-1]
	if last.GetMode() != proxyModeSocks5 || last.GetExitMode() != proxyExitUpstream ||
		last.GetUpstreamLinkId() != "link-1" {
		t.Fatalf("upstream 字段未透传：%+v", last)
	}
	if got := len(httpFake.sentCommands()); got != 0 {
		t.Fatalf("upstream 出口不应下发 0xB5：%d", got)
	}

	// 引用不存在的互联通道必须被拒绝。
	proxyFake.links = nil
	res = callProxyTestHandler(t, h, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", map[string]interface{}{
		"worker": "proxy-s", "listen_port": 30602, "mode": "socks5",
		"exit_mode": "upstream", "upstream_link_id": "link-missing",
	}, "admin")
	if res.Code != 400 || !strings.Contains(res.Message, "不存在") {
		t.Fatalf("缺失互联通道未被拒绝：%s", res.Raw)
	}
}

// TestProxyForwardCreateCapabilityGates 覆盖创建前的能力门控分支（fail-closed）。
func TestProxyForwardCreateCapabilityGates(t *testing.T) {
	cases := []struct {
		name       string
		params     map[string]interface{}
		hostCaps   string
		proxyMeta  string
		lateral    bool
		wantSubstr string
	}{
		{
			name:       "旧后门不支持 socks5",
			params:     map[string]interface{}{"mode": "socks5", "exit_mode": "beacon", "host_id": "host-1", "listen_port": 20080},
			hostCaps:   "proxy_stream_key_v1",
			wantSubstr: "SOCKS5",
		},
		{
			name:       "旧代理节点不支持 socks5",
			params:     map[string]interface{}{"mode": "socks5", "exit_mode": "beacon", "host_id": "host-1", "listen_port": 20080},
			proxyMeta:  `{"public_addr":"10.0.0.9:27006","features":["proxy_stream_key_v1"]}`,
			wantSubstr: "SOCKS5",
		},
		{
			name:       "旧代理节点不支持本机出口",
			params:     map[string]interface{}{"mode": "port", "exit_mode": "worker", "listen_port": 20080, "target": "127.0.0.1:1"},
			proxyMeta:  `{"public_addr":"10.0.0.9:27006","features":["proxy_stream_key_v1"]}`,
			wantSubstr: "互联通道",
		},
		{
			name:       "内网叶子缺 relay 能力",
			params:     map[string]interface{}{"mode": "port", "exit_mode": "beacon", "host_id": "host-1", "listen_port": 20080, "target": "127.0.0.1:3389"},
			hostCaps:   "proxy_stream_key_v1",
			lateral:    true,
			wantSubstr: "横向链路",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, proxyFake, httpFake := setupProxyModeTest(t)
			if tc.hostCaps != "" {
				httpFake.hostInfo.Caps = tc.hostCaps
			}
			if tc.lateral {
				httpFake.hostInfo.Lateral = &pb.LateralInfo{LinkId: "l1", ParentHostId: "host-p", Depth: 1}
			}
			if tc.proxyMeta != "" {
				// 重新添加同名节点即覆盖台账 meta（特征缺少新能力）。
				addFakeProxyNode(t, h, "proxy-s", &fakeProxyNode{createOK: true, taskOK: true}, tc.proxyMeta)
			}
			params := map[string]interface{}{"worker": "proxy-s"}
			for k, v := range tc.params {
				params[k] = v
			}
			res := callProxyTestHandler(t, h, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", params, "admin")
			if res.Code != 400 {
				t.Fatalf("能力门控未拦截：code=%d %s", res.Code, res.Raw)
			}
			if !strings.Contains(res.Message, tc.wantSubstr) {
				t.Fatalf("失败原因不含 %q：%s", tc.wantSubstr, res.Message)
			}
			if len(proxyFake.created) != 0 {
				t.Fatalf("门控失败不应创建转发：%d", len(proxyFake.created))
			}
		})
	}
}

// TestProxyPortRecommendAndCheck 覆盖端口推荐/检查与旧节点降级。
func TestProxyPortRecommendAndCheck(t *testing.T) {
	h, proxyFake, _ := setupProxyModeTest(t)
	proxyFake.probePort = 31000
	proxyFake.probeMin, proxyFake.probeMax = 20000, 40000

	res := callProxyTestHandler(t, h, h.ProxyPortRecommend, "/api/v1/c2/proxy/port/recommend",
		map[string]interface{}{"worker": "proxy-s"}, "operator")
	if res.Code != 200 || res.Data["port"] != float64(31000) || res.Data["available"] != true {
		t.Fatalf("端口推荐异常：%s", res.Raw)
	}

	res = callProxyTestHandler(t, h, h.ProxyPortCheck, "/api/v1/c2/proxy/port/check",
		map[string]interface{}{"worker": "proxy-s", "port": 31000}, "operator")
	if res.Code != 200 || res.Data["available"] != true {
		t.Fatalf("端口检查（可用）异常：%s", res.Raw)
	}

	proxyFake.probeUnavailable = true
	proxyFake.probeReason = "端口已被占用"
	res = callProxyTestHandler(t, h, h.ProxyPortCheck, "/api/v1/c2/proxy/port/check",
		map[string]interface{}{"worker": "proxy-s", "port": 31000}, "operator")
	if res.Code != 200 || res.Data["available"] != false {
		t.Fatalf("端口检查（占用）异常：%s", res.Raw)
	}
	if res.Data["reason"] != "端口已被占用" {
		t.Fatalf("占用原因未透传：%v", res.Data["reason"])
	}

	// 越界端口被拒。
	res = callProxyTestHandler(t, h, h.ProxyPortCheck, "/api/v1/c2/proxy/port/check",
		map[string]interface{}{"worker": "proxy-s", "port": 70000}, "operator")
	if res.Code != 400 {
		t.Fatalf("越界端口未被拒绝：%s", res.Raw)
	}

	// 旧节点未实现 ProbePort：明确提示未升级。
	h2, _, _ := setupProxyModeTest(t)
	addLegacyProxyNode(t, h2, "proxy-old")
	res = callProxyTestHandler(t, h2, h2.ProxyPortRecommend, "/api/v1/c2/proxy/port/recommend",
		map[string]interface{}{"worker": "proxy-old"}, "operator")
	if res.Code != 400 || !strings.Contains(res.Message, "未升级") {
		t.Fatalf("旧节点端口推荐应提示未升级：%s", res.Raw)
	}
}

// TestProxyForwardRedispatchRebuildsSixSegments 验证新节点重新下发时按
// ListForwards 的模式字段重建六段内容。
func TestProxyForwardRedispatchRebuildsSixSegments(t *testing.T) {
	h, proxyFake, httpFake := setupProxyModeTest(t)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f1", ListenerWorker: "node-a", HostId: "host-1", HostName: "victim",
		HostIp: "10.0.0.2", Target: "-", ListenPort: 30001, Status: "active",
		Mode: proxyModeSocks5, ExitMode: proxyExitBeacon, RelayTransport: proxyRelayDirect,
	}}
	proxyFake.task = "ws://10.0.0.9:27006/proxy/uuid|0123456789abcdef|-|f1"

	res := callProxyTestHandler(t, h, h.ProxyForwardRedispatch, "/api/v1/c2/proxy/redispatch",
		map[string]interface{}{"worker": "proxy-s", "forward_id": "f1"}, "admin")
	if res.Code != 200 {
		t.Fatalf("重新下发失败：%s", res.Raw)
	}
	sent := httpFake.sentCommands()
	want := "0xB5|ws://10.0.0.9:27006/proxy/uuid|0123456789abcdef|-|f1|socks5|direct"
	if len(sent) != 1 || sent[0] != want {
		t.Fatalf("重新下发内容 = %v，期望 %q", sent, want)
	}
	if strings.Contains(res.Raw, "0123456789abcdef") || strings.Contains(res.Raw, "ws://") {
		t.Fatalf("响应泄露 key/ws：%s", res.Raw)
	}
}

// TestProxyForwardRedispatchSkipsWorkerExit 验证本机/上游出口没有 0xB5，跳过重发。
func TestProxyForwardRedispatchSkipsWorkerExit(t *testing.T) {
	h, proxyFake, httpFake := setupProxyModeTest(t)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f2", Target: "127.0.0.1:8080", ListenPort: 30600, Status: "active",
		Mode: proxyModePort, ExitMode: proxyExitWorker,
	}}
	res := callProxyTestHandler(t, h, h.ProxyForwardRedispatch, "/api/v1/c2/proxy/redispatch",
		map[string]interface{}{"worker": "proxy-s", "forward_id": "f2"}, "admin")
	if res.Code != 200 || !strings.Contains(res.Message, "无需重新下发") {
		t.Fatalf("本机出口重新下发应跳过：%s", res.Raw)
	}
	if got := len(httpFake.sentCommands()); got != 0 {
		t.Fatalf("本机出口不应下发 0xB5：%d", got)
	}
}

// TestProxyForwardListExposesModeFields 验证列表透出模式字段。
func TestProxyForwardListExposesModeFields(t *testing.T) {
	h, proxyFake, _ := setupProxyModeTest(t)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f3", Target: "-", ListenPort: 30002, Status: "active", Socks5: true,
		Mode: proxyModeSocks5, ExitMode: proxyExitUpstream,
		UpstreamLinkId: "link-1", UpstreamLinkName: "A→B", RelayTransport: proxyRelayDirect,
	}}
	res := callProxyTestHandler(t, h, h.ProxyForwardList, "/api/v1/c2/proxy/list",
		map[string]interface{}{"worker": "proxy-s"}, "operator")
	if res.Code != 200 {
		t.Fatalf("列表失败：%s", res.Raw)
	}
	for _, want := range []string{`"mode":"socks5"`, `"exit_mode":"upstream"`, `"socks5":true`, `"upstream_link_id":"link-1"`} {
		if !strings.Contains(res.Raw, want) {
			t.Fatalf("列表缺少字段 %s：%s", want, res.Raw)
		}
	}
}

// TestProxyMcpToolsVisibleWithProxyNode 断言代理节点存在时新增的代理/TOP 工具
// 出现在 tools/list 中（工具可见性依赖 sdk/workersdk 的 proxy 内置能力清单）。
func TestProxyMcpToolsVisibleWithProxyNode(t *testing.T) {
	h, key := setupToolsListEnv(t)
	addFakeProxyNode(t, h, "proxy-m", &fakeProxyNode{createOK: true, taskOK: true},
		`{"public_addr":"10.0.0.9:27006","features":["proxy_stream_key_v1","socks5_v1","upstream_v1","port_probe_v1"]}`)

	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	if errObj, ok := res["error"]; ok {
		t.Fatalf("tools/list 失败：%v", errObj)
	}
	result, _ := res["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	names := map[string]bool{}
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		names[name] = true
	}
	for _, want := range []string{
		"proxy.port.recommend", "proxy.port.check", "proxy.forward.probe",
		"proxy.link.list", "proxy.link.create", "proxy.link.remove",
		"proxy.top.graph", "proxy.top.status", "proxy.top.save",
		"proxy.top.run", "proxy.top.abort", "proxy.top.restore",
	} {
		if !names[want] {
			t.Fatalf("代理节点存在时工具 %s 应可见：%v", want, names)
		}
	}
}
