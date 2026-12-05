package api

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// 业务工具链路的 MCP 测试：自带 MCP 服务、管理员 key 与假节点。

// attachMcp 给既有 handler 装上 MCP 服务并返回绑定管理员的 16 位 key。
func attachMcp(t *testing.T, h *Handler) string {
	t.Helper()
	h.Cfg = &config.Config{Keys: config.Keys{SecureKey: apiSecureKey}}
	if _, err := h.NewMcpServer("test"); err != nil {
		t.Fatalf("装配 MCP 服务失败：%v", err)
	}
	if err := model.SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存服务开关失败：%v", err)
	}
	plain := "McpKeyBusiness01"
	if err := model.CreateMcpKey(&model.McpKey{
		Id: "k-business", KeyCipher: crypto.AESEncrypt(plain, apiSecureKey),
		BoundUsername: "admin", CreatedBy: "admin", CreatedAt: time.Now().Unix(), Enabled: true,
	}); err != nil {
		t.Fatalf("创建 MCP key 失败：%v", err)
	}
	return plain
}

// setupBusinessMcp 准备一个空台账的 MCP 环境。
func setupBusinessMcp(t *testing.T) (*Handler, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	return h, attachMcp(t, h)
}

// callTool 走完整 MCP 端点调用一个工具，返回文本结果与 isError。
func callTool(t *testing.T, h *Handler, key, name string, args map[string]any) (string, bool) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatalf("编码调用参数失败：%v", err)
	}
	res := mcpPost(t, h, key, string(payload))
	if errObj, ok := res["error"]; ok {
		t.Fatalf("调用 %s 返回协议错误：%v", name, errObj)
	}
	result, _ := res["result"].(map[string]any)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("调用 %s 缺少 content：%v", name, res)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	isErr, _ := result["isError"].(bool)
	return text, isErr
}

// mustCallTool 调用工具并要求成功。
func mustCallTool(t *testing.T, h *Handler, key, name string, args map[string]any) string {
	t.Helper()
	text, isErr := callTool(t, h, key, name, args)
	if isErr {
		t.Fatalf("调用 %s 失败：%s", name, text)
	}
	return text
}

// toolNames 返回当前 tools/list 里的工具名集合。
func toolNames(t *testing.T, h *Handler, key string) map[string]bool {
	t.Helper()
	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	result, _ := res["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	names := map[string]bool{}
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		names[name] = true
	}
	return names
}

// toolJSON 把工具结果解析成 JSON 对象。
func toolJSON(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("工具结果不是 JSON：%v（%s）", err, text)
	}
	return out
}

var approvalIDPattern = regexp.MustCompile(`approval_id=([0-9a-fA-F-]{36})`)

// interceptedApproval 断言危险工具被拦截并返回审批标识。
func interceptedApproval(t *testing.T, text string) string {
	t.Helper()
	m := approvalIDPattern.FindStringSubmatch(text)
	if len(m) != 2 {
		t.Fatalf("危险工具未被拦截：%s", text)
	}
	return m[1]
}

// approve 直接批准一条审批记录（绕过控制台 HTTP 层，执行权限仍按绑定账号复核）。
func approve(t *testing.T, h *Handler, id string) {
	t.Helper()
	a, err := h.Mcp.DecideApproval(id, "approve", "admin")
	if err != nil {
		status := ""
		if a != nil {
			status = a.Status
		}
		t.Fatalf("批准审批记录失败：%v（状态：%s）", err, status)
	}
}

// ---------- NC 假节点 ----------

type fakeNcNode struct {
	pb.UnimplementedNcWorkerServiceServer

	mu      sync.Mutex
	hosts   []*pb.NcHostMsg
	remarks []string
	closed  []string
	removed []string
}

func (f *fakeNcNode) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "nc-a", Kind: "nc", Spec: "nc/v1", Version: "1.0.0"}, nil
}

func (f *fakeNcNode) ListHosts(context.Context, *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &pb.ListNcHostsRsp{Hosts: append([]*pb.NcHostMsg(nil), f.hosts...)}, nil
}

func (f *fakeNcNode) SetHostRemark(_ context.Context, req *pb.NcHostRemarkReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.remarks = append(f.remarks, req.GetHostId()+"|"+req.GetRemark())
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeNcNode) CloseHost(_ context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.closed = append(f.closed, req.GetHostId())
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeNcNode) RemoveHost(_ context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.removed = append(f.removed, req.GetHostId())
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeNcNode) CreateOperatorSession(_ context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error) {
	return &pb.CreateNcSessionRsp{
		Ok: true, HostId: req.GetHostId(),
		WsAddr: "ws://10.0.0.7:27005/nc/abc", OperatorToken: "nc-operator-token", Expires: 1700000600,
	}, nil
}

func startNcFakeServer(t *testing.T, fake *fakeNcNode) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterNcWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// TestMcpNcHostTools 覆盖 NC 主机的列表/备注/下线/删除/终端凭证。
func TestMcpNcHostTools(t *testing.T) {
	h, key := setupBusinessMcp(t)
	fake := &fakeNcNode{hosts: []*pb.NcHostMsg{{
		Id: "nc-1", RemoteIp: "1.2.3.4", RemotePort: 5555, ListenPort: 4444,
		Alive: true, Remark: "old", ConnectedAt: 100,
	}}}
	addr := startNcFakeServer(t, fake)
	if err := h.Registry.AddNode(registry.KindNc, "nc-a", addr, apiTestKey,
		`{"public_addr":"10.0.0.7:27005","route_path":"/nc/abc","shell_ports":[4444]}`,
		"", "1.0.0", "nc/v1", "", ""); err != nil {
		t.Fatalf("添加 NC 节点失败：%v", err)
	}

	names := toolNames(t, h, key)
	for _, id := range []string{"nc.host.list", "nc.host.remark", "nc.host.close", "nc.host.remove", "nc.host.session"} {
		if !names[id] {
			t.Fatalf("tools/list 缺少 %s", id)
		}
	}

	text := mustCallTool(t, h, key, "nc.host.list", map[string]any{"nc_node": "nc-a"})
	data, _ := toolJSON(t, text)["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("NC 主机列表应有 1 条：%s", text)
	}

	mustCallTool(t, h, key, "nc.host.remark", map[string]any{"nc_node": "nc-a", "host_id": "nc-1", "remark": "new"})
	fake.mu.Lock()
	remarks := append([]string(nil), fake.remarks...)
	fake.mu.Unlock()
	if len(remarks) != 1 || remarks[0] != "nc-1|new" {
		t.Fatalf("备注未下发：%v", remarks)
	}

	mustCallTool(t, h, key, "nc.host.close", map[string]any{"host_id": "nc-1"})
	fake.mu.Lock()
	closed := append([]string(nil), fake.closed...)
	fake.mu.Unlock()
	if len(closed) != 1 || closed[0] != "nc-1" {
		t.Fatalf("下线未下发：%v", closed)
	}

	text = mustCallTool(t, h, key, "nc.host.session", map[string]any{"host_id": "nc-1"})
	session := toolJSON(t, text)
	sessionData, _ := session["data"].(map[string]any)
	if sessionData["operator_token"] != "nc-operator-token" {
		t.Fatalf("终端凭证未回带：%s", text)
	}
	// 凭证与 ws 地址不得进入执行日志。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 100})
	for _, item := range logs.Items {
		if strings.Contains(item.Content, "nc-operator-token") || strings.Contains(item.Content, "ws://") {
			t.Fatalf("执行日志泄露终端凭证：%+v", item)
		}
	}

	// 删除是危险操作：先拦截，批准后才真正下发。
	text, isErr := callTool(t, h, key, "nc.host.remove", map[string]any{"host_id": "nc-1"})
	if isErr {
		t.Fatalf("删除工具返回错误：%s", text)
	}
	approvalID := interceptedApproval(t, text)
	fake.mu.Lock()
	removedBefore := len(fake.removed)
	fake.mu.Unlock()
	if removedBefore != 0 {
		t.Fatal("未审批就执行了删除")
	}
	approve(t, h, approvalID)
	fake.mu.Lock()
	removedAfter := len(fake.removed)
	fake.mu.Unlock()
	if removedAfter != 1 {
		t.Fatalf("批准后未执行删除：%v", fake.removed)
	}

	// 移除节点后 NC 工具整组隐藏。
	if err := h.Registry.Delete(registry.KindNc, "nc-a"); err != nil {
		t.Fatalf("移除 NC 节点失败：%v", err)
	}
	if names := toolNames(t, h, key); names["nc.host.list"] {
		t.Fatal("无 NC 节点时工具应隐藏")
	}
}

// TestMcpProxyForwardTools 覆盖端口转发的列表/创建/备注/关闭/重新下发/删除。
func TestMcpProxyForwardTools(t *testing.T) {
	h, proxyFake, httpFake := setupProxyTest(t)
	key := attachMcp(t, h)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f1", ListenerWorker: "node-a", HostId: "host-1", HostName: "victim",
		HostIp: "10.0.0.2", Target: "127.0.0.1:3389", ListenPort: 20080,
		PublicAddr: "10.0.0.9:20080", Status: "active",
	}}
	proxyFake.task = "ws://10.0.0.9:27006/proxy/uuid|0123456789abcdef|127.0.0.1:3389|f1"

	names := toolNames(t, h, key)
	for _, id := range []string{"proxy.forward.list", "proxy.forward.create", "proxy.forward.close",
		"proxy.forward.remove", "proxy.forward.remark", "proxy.forward.redispatch"} {
		if !names[id] {
			t.Fatalf("tools/list 缺少 %s", id)
		}
	}

	text := mustCallTool(t, h, key, "proxy.forward.list", map[string]any{"proxy_node": "proxy-a"})
	if !strings.Contains(text, `"id":"f1"`) {
		t.Fatalf("转发列表异常：%s", text)
	}
	if strings.Contains(text, "0123456789abcdef") || strings.Contains(text, "ws://") {
		t.Fatalf("转发列表泄露凭据：%s", text)
	}

	text = mustCallTool(t, h, key, "proxy.forward.create", map[string]any{
		"proxy_node": "proxy-a", "listener_worker": "node-a", "host_id": "host-1",
		"listen_port": 20080, "target": "127.0.0.1:3389", "remark": "rdp",
	})
	if !strings.Contains(text, `"forward_id"`) {
		t.Fatalf("创建转发响应异常：%s", text)
	}
	if strings.Contains(text, "0123456789abcdef") || strings.Contains(text, "ws://") {
		t.Fatalf("创建转发响应泄露凭据：%s", text)
	}
	if sent := httpFake.sentCommands(); len(sent) != 1 || !strings.HasPrefix(sent[0], "0xB5|") {
		t.Fatalf("未下发 0xB5：%v", sent)
	}

	mustCallTool(t, h, key, "proxy.forward.remark", map[string]any{"forward_id": "f1", "remark": "keep"})
	mustCallTool(t, h, key, "proxy.forward.close", map[string]any{"forward_id": "f1"})
	mustCallTool(t, h, key, "proxy.forward.redispatch", map[string]any{"forward_id": "f1"})
	if sent := httpFake.sentCommands(); len(sent) != 2 {
		t.Fatalf("重新下发未产生 0xB5：%v", sent)
	}

	text, isErr := callTool(t, h, key, "proxy.forward.remove", map[string]any{"forward_id": "f1"})
	if isErr {
		t.Fatalf("删除转发返回错误：%s", text)
	}
	approvalID := interceptedApproval(t, text)
	if len(proxyFake.removed) != 0 {
		t.Fatal("未审批就删除了转发")
	}
	approve(t, h, approvalID)
	if len(proxyFake.removed) != 1 || proxyFake.removed[0] != "f1" {
		t.Fatalf("批准后未删除转发：%v", proxyFake.removed)
	}
}

// TestMcpPtyOpen 覆盖超级终端编排：下发 0xB3 并回带一次性凭证。
func TestMcpPtyOpen(t *testing.T) {
	h, ptyFake, httpFake := setupPtyTest(t)
	key := attachMcp(t, h)

	if names := toolNames(t, h, key); !names["host.terminal.open"] {
		t.Fatal("tools/list 缺少 host.terminal.open")
	}
	text := mustCallTool(t, h, key, "host.terminal.open", map[string]any{"host_id": "host-1", "terminal_node": "pty-a"})
	data, _ := toolJSON(t, text)["data"].(map[string]any)
	if data["operator_token"] != "operator-token-value" {
		t.Fatalf("未回带操作员凭证：%s", text)
	}
	sent := httpFake.sentCommands()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], "0xB3|") {
		t.Fatalf("未下发 0xB3：%v", sent)
	}
	if len(ptyFake.created) != 1 {
		t.Fatalf("未铸发终端会话：%v", ptyFake.created)
	}
	// 凭证不得进入执行日志。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 100})
	for _, item := range logs.Items {
		if strings.Contains(item.Content, "operator-token-value") || strings.Contains(item.Content, "ws://") {
			t.Fatalf("执行日志泄露终端凭证：%+v", item)
		}
	}
}
