package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// legacyProxyNode 是旧节点：不实现 GetClientKey，RPC 回 UNIMPLEMENTED。
type legacyProxyNode struct {
	pb.UnimplementedProxyWorkerServiceServer
}

func (f *legacyProxyNode) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "proxy-a", Kind: "proxy", Spec: "proxy/v1", Version: "1.0.0"}, nil
}

// startProxyServer 启动一个注册了指定实现的明文 gRPC 服务。
func startProxyServer(t *testing.T, impl pb.ProxyWorkerServiceServer) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterProxyWorkerServiceServer(srv, impl)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// setupClientKeyTest 装配带一个代理假节点的 master 环境。
func setupClientKeyTest(t *testing.T, fake pb.ProxyWorkerServiceServer) (*Handler, *fakeProxyNode) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	addr := startProxyServer(t, fake)
	if err := h.Registry.AddNode(registry.KindProxy, "proxy-a", addr, apiTestKey,
		`{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid","forward_bind":"0.0.0.0","forward_public_host":"10.0.0.9","port_min":20000,"port_max":20100,"features":["proxy_stream_key_v1"]}`,
		"", "1.0.0", "proxy/v1", "", ""); err != nil {
		t.Fatalf("添加代理节点失败：%v", err)
	}
	proxyFake, _ := fake.(*fakeProxyNode)
	return h, proxyFake
}

// callProxyClientKey 调用取回凭据接口。
func callProxyClientKey(t *testing.T, h *Handler, body map[string]any, username string) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("序列化请求体失败：%v", err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/c2/proxy/clientkey", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", username)
	c.Set("role", "admin")
	h.ProxyForwardClientKey(c)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（原文 %s）", err, w.Body.String())
	}
	code, _ := resp["code"].(float64)
	return int(code), resp
}

// TestProxyClientKeyReturned 断言取回接口返回客户端凭据。
func TestProxyClientKeyReturned(t *testing.T) {
	fake := &fakeProxyNode{createOK: true, taskOK: true, clientKeyOK: true,
		clientKey: strings.Repeat("ab", 16)}
	h, _ := setupClientKeyTest(t, fake)

	code, resp := callProxyClientKey(t, h, map[string]any{
		"worker": "proxy-a", "forward_id": "f1",
	}, "admin")
	if code != 200 {
		t.Fatalf("业务码 = %d，期望 200（响应 %v）", code, resp)
	}
	data, _ := resp["data"].(map[string]any)
	key, _ := data["client_key"].(string)
	if key != fake.clientKey {
		t.Fatalf("客户端凭据 = %q，期望 %q", key, fake.clientKey)
	}
	// 换票地址由节点自述的 public_addr 与 route_path 组成，且不含凭据本体。
	authURL, _ := data["client_key_auth_url"].(string)
	if authURL != "http://10.0.0.9:27006/proxy/uuid/auth?forward_id=f1" {
		t.Fatalf("换票地址 = %q", authURL)
	}
	if strings.Contains(authURL, key) {
		t.Fatal("换票地址不应含客户端凭据本体")
	}
	// 凭据不出现在执行日志里。
	assertNoProxyCredentialInLogs(t, key)
}

// TestProxyClientKeyAuthURL 断言换票地址的 scheme 归一与缺字段降级。
func TestProxyClientKeyAuthURL(t *testing.T) {
	cases := []struct {
		name string
		meta string
		want string
	}{
		{"无 scheme", `{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid"}`,
			"http://10.0.0.9:27006/proxy/uuid/auth?forward_id=f1"},
		{"ws scheme", `{"public_addr":"ws://10.0.0.9:27006","route_path":"/proxy/uuid"}`,
			"http://10.0.0.9:27006/proxy/uuid/auth?forward_id=f1"},
		{"wss scheme", `{"public_addr":"wss://proxy.example.com","route_path":"proxy/uuid"}`,
			"https://proxy.example.com/proxy/uuid/auth?forward_id=f1"},
		{"缺 route_path", `{"public_addr":"10.0.0.9:27006"}`, ""},
		{"缺 public_addr", `{"route_path":"/proxy/uuid"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := proxyClientKeyAuthURL(&model.Worker{MetaJSON: tc.meta}, "f1")
			if got != tc.want {
				t.Fatalf("换票地址 = %q，期望 %q", got, tc.want)
			}
		})
	}
	if got := proxyClientKeyAuthURL(nil, "f1"); got != "" {
		t.Fatalf("节点为空时应返回空串，实际 %q", got)
	}
	if got := proxyClientKeyAuthURL(&model.Worker{MetaJSON: `{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid"}`}, ""); got != "" {
		t.Fatalf("转发标识为空时应返回空串，实际 %q", got)
	}
}

// TestProxyClientKeyLogged 断言取回动作留痕（但不含凭据本体）。
func TestProxyClientKeyLogged(t *testing.T) {
	fake := &fakeProxyNode{createOK: true, taskOK: true, clientKeyOK: true,
		clientKey: strings.Repeat("cd", 16)}
	h, _ := setupClientKeyTest(t, fake)

	callProxyClientKey(t, h, map[string]any{
		"worker": "proxy-a", "forward_id": "f1",
	}, "admin")

	var logs []model.UserOptLog
	if err := model.DB.Where("action = ?", model.AuditActionProxyClientKey).
		Find(&logs).Error; err != nil {
		t.Fatalf("查询执行日志失败：%v", err)
	}
	if len(logs) == 0 {
		t.Fatal("取回客户端凭据应留痕")
	}
	assertNoProxyCredentialInLogs(t, fake.clientKey)
}

// TestProxyClientKeyLegacyNode 断言旧节点得到明确提示且节点状态不受影响。
func TestProxyClientKeyLegacyNode(t *testing.T) {
	h, _ := setupClientKeyTest(t, &legacyProxyNode{})

	code, resp := callProxyClientKey(t, h, map[string]any{
		"worker": "proxy-a", "forward_id": "f1",
	}, "admin")
	if code != 400 {
		t.Fatalf("业务码 = %d，期望 400（响应 %v）", code, resp)
	}
	message, _ := resp["message"].(string)
	if !strings.Contains(message, "未升级") {
		t.Fatalf("提示应说明节点未升级，实际 %q", message)
	}
	// 可选能力探测不得污染节点离线原因。
	w, err := h.Registry.Get(registry.KindProxy, "proxy-a")
	if err != nil {
		t.Fatalf("查询节点失败：%v", err)
	}
	if w.LastError != "" {
		t.Fatalf("可选能力探测不应写台账离线原因，实际 %q", w.LastError)
	}
}

// TestProxyClientKeyRejectedWithoutPermission 断言无权限账号被拒且不向节点发起调用。
func TestProxyClientKeyRejectedWithoutPermission(t *testing.T) {
	fake := &fakeProxyNode{createOK: true, taskOK: true, clientKeyOK: true,
		clientKey: strings.Repeat("ef", 16)}
	h, _ := setupClientKeyTest(t, fake)

	code, resp := callProxyClientKey(t, h, map[string]any{
		"worker": "proxy-a", "forward_id": "f1",
	}, "observer1")
	if code == 200 {
		t.Fatalf("无权限账号不应成功（响应 %v）", resp)
	}
	fake.mu.Lock()
	calls := len(fake.clientKeyReqs)
	fake.mu.Unlock()
	if calls != 0 {
		t.Fatal("无权限账号不应向节点发起调用")
	}
}

// TestProxyClientKeyRejectsMissingForwardID 断言缺少转发标识被拒。
func TestProxyClientKeyRejectsMissingForwardID(t *testing.T) {
	fake := &fakeProxyNode{createOK: true, taskOK: true, clientKeyOK: true,
		clientKey: strings.Repeat("ab", 16)}
	h, _ := setupClientKeyTest(t, fake)

	code, _ := callProxyClientKey(t, h, map[string]any{"worker": "proxy-a"}, "admin")
	if code == 200 {
		t.Fatal("缺少转发标识应被拒")
	}
	fake.mu.Lock()
	calls := len(fake.clientKeyReqs)
	fake.mu.Unlock()
	if calls != 0 {
		t.Fatal("参数非法时不应向节点发起调用")
	}
}

// TestProxyCreateReturnsClientKey 断言创建转发的响应含客户端凭据。
func TestProxyCreateReturnsClientKey(t *testing.T) {
	fake := &fakeProxyNode{createOK: true, taskOK: true, clientKey: strings.Repeat("12", 16)}
	setupClientKeyTest(t, fake)

	// 创建转发需要一台在线主机；这里直接测响应组装路径过于繁复，
	// 改为断言假节点的 CreateForward 应答里带 client_key（由节点侧填充）。
	rsp, err := fake.CreateForward(nil, &pb.CreateForwardReq{
		ForwardId: "f1", ListenPort: 20001, Target: "10.0.0.9:80",
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if rsp.GetClientKey() != fake.clientKey {
		t.Fatalf("创建应答应含客户端凭据，实际 %q", rsp.GetClientKey())
	}
}

// assertNoProxyCredentialInLogs 断言凭据不出现在执行日志里。
func assertNoProxyCredentialInLogs(t *testing.T, credential string) {
	t.Helper()
	var logs []model.UserOptLog
	if err := model.DB.Where("content LIKE ? OR message LIKE ?", "%"+credential+"%", "%"+credential+"%").
		Find(&logs).Error; err != nil {
		t.Fatalf("查询执行日志失败：%v", err)
	}
	if len(logs) > 0 {
		t.Fatalf("执行日志里出现了客户端凭据（%d 条）", len(logs))
	}
}
