package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// consoleFakeHTTP 是带控制台的假监听器：可配置应答或回 UNIMPLEMENTED。
type consoleFakeHTTP struct {
	pb.UnimplementedListenerWorkerServiceServer

	rsp    *pb.ConsoleExecRsp
	err    error
	gotReq *pb.ConsoleExecReq
}

func (f *consoleFakeHTTP) ConsoleExec(_ context.Context, req *pb.ConsoleExecReq) (*pb.ConsoleExecRsp, error) {
	f.gotReq = req
	if f.err != nil {
		return nil, f.err
	}
	return f.rsp, nil
}

// startConsoleListener 起一个假监听器 gRPC 服务并登记进台账。
func startConsoleListener(t *testing.T, h *Handler, fake *consoleFakeHTTP, name string) {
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
	if err := h.Registry.AddNode(registry.KindListener, name, lis.Addr().String(), apiTestKey,
		`{"public_addr":"9.9.9.9:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
}

type consoleAPIResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

func callWorkerConsole(t *testing.T, h *Handler, body string, username string) consoleAPIResp {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/worker/console", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", username)
	h.WorkerConsole(c)
	var resp consoleAPIResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp
}

// TestWorkerConsolePermission 断言 worker:danger 档把守：operator 拿 403。
func TestWorkerConsolePermission(t *testing.T) {
	h := setupAPITest(t)

	resp := callWorkerConsole(t, h, `{"kind":"listener","name":"node-a","command":"help"}`, "operator1")
	if resp.Code != 403 {
		t.Fatalf("无 worker:danger 应得业务码 403，实际 %d", resp.Code)
	}
}

// TestWorkerConsoleExecutes 断言命令与操作员名透传、输出回传。
func TestWorkerConsoleExecutes(t *testing.T) {
	h := setupAPITest(t)
	fake := &consoleFakeHTTP{rsp: &pb.ConsoleExecRsp{Ok: true, Output: "可用命令：…"}}
	startConsoleListener(t, h, fake, "node-a")

	resp := callWorkerConsole(t, h, `{"kind":"listener","name":"node-a","command":"help"}`, "admin")
	if resp.Code != 200 {
		t.Fatalf("执行应返回业务码 200，实际 %d（%s）", resp.Code, resp.Message)
	}
	if fake.gotReq == nil || fake.gotReq.GetCommand() != "help" || fake.gotReq.GetOperator() != "admin" {
		t.Fatalf("请求透传不符：%+v", fake.gotReq)
	}
	if ok, _ := resp.Data["ok"].(bool); !ok {
		t.Fatalf("data.ok 应为 true：%+v", resp.Data)
	}
	if out, _ := resp.Data["output"].(string); out != "可用命令：…" {
		t.Fatalf("输出未回传：%+v", resp.Data)
	}
}

// TestWorkerConsoleBusinessFail 断言命令业务失败仍是成功 RPC：code 200 + data.ok=false。
func TestWorkerConsoleBusinessFail(t *testing.T) {
	h := setupAPITest(t)
	fake := &consoleFakeHTTP{rsp: &pb.ConsoleExecRsp{Ok: false, Message: "未知命令：x"}}
	startConsoleListener(t, h, fake, "node-a")

	resp := callWorkerConsole(t, h, `{"kind":"listener","name":"node-a","command":"x"}`, "admin")
	if resp.Code != 200 {
		t.Fatalf("业务失败应返回业务码 200，实际 %d", resp.Code)
	}
	if ok, _ := resp.Data["ok"].(bool); ok {
		t.Fatalf("data.ok 应为 false：%+v", resp.Data)
	}
	if m, _ := resp.Data["message"].(string); m != "未知命令：x" {
		t.Fatalf("失败原因未透传：%+v", resp.Data)
	}
}

// TestWorkerConsoleUnimplemented 断言旧节点降级提示且不写台账离线原因。
func TestWorkerConsoleUnimplemented(t *testing.T) {
	h := setupAPITest(t)
	// 未实现 ConsoleExec 的假节点（embed Unimplemented）。
	fake := &consoleFakeHTTP{}
	fake.err = status.Error(codes.Unimplemented, "该节点未实现节点控制台")
	startConsoleListener(t, h, fake, "old-node")

	resp := callWorkerConsole(t, h, `{"kind":"listener","name":"old-node","command":"help"}`, "admin")
	if resp.Code != 500 || !strings.Contains(resp.Message, "未升级") {
		t.Fatalf("旧节点应得降级提示，实际 %d（%s）", resp.Code, resp.Message)
	}
	w, err := h.Registry.Get(registry.KindListener, "old-node")
	if err != nil {
		t.Fatalf("查台账失败：%v", err)
	}
	if w.LastError != "" {
		t.Fatalf("UNIMPLEMENTED 不得写台账离线原因，实际 last_error=%q", w.LastError)
	}
}

// TestWorkerConsoleParamChecks 断言非 listener 类别与超长命令被前置拒绝。
func TestWorkerConsoleParamChecks(t *testing.T) {
	h := setupAPITest(t)

	if resp := callWorkerConsole(t, h, `{"kind":"file","name":"node-a","command":"help"}`, "admin"); resp.Code != 400 {
		t.Fatalf("非监听器类别应 400，实际 %d", resp.Code)
	}
	long := `{"kind":"listener","name":"node-a","command":"` + strings.Repeat("a", 5000) + `"}`
	if resp := callWorkerConsole(t, h, long, "admin"); resp.Code != 400 {
		t.Fatalf("超长命令应 400，实际 %d", resp.Code)
	}
}

// TestWorkerConsoleAuditRule 断言审计只记命令行与结果，绝不记输出正文。
func TestWorkerConsoleAuditRule(t *testing.T) {
	rule, ok := auditRules["/api/v1/c2/worker/console"]
	if !ok {
		t.Fatal("缺少 /api/v1/c2/worker/console 审计规则")
	}
	if action := rule.Action(map[string]any{}, nil); action != model.AuditActionWorkerConsoleExec {
		t.Fatalf("action = %q", action)
	}
	fields := map[string]any{"kind": "listener", "name": "node-a", "command": "status"}
	rsp := map[string]any{"ok": true, "message": "", "output": "SECRET_OUTPUT_TOKEN"}
	_, _, content := rule.Describe(fields, rsp)
	if !strings.Contains(content, "status") || !strings.Contains(content, "node-a") {
		t.Fatalf("content 缺节点名或命令行：%q", content)
	}
	if strings.Contains(content, "SECRET_OUTPUT_TOKEN") {
		t.Fatalf("审计泄露输出正文：%q", content)
	}
	// 失败分支带原因摘要。
	rspFail := map[string]any{"ok": false, "message": "未知命令：x", "output": "SECRET_OUTPUT_TOKEN"}
	_, _, content = rule.Describe(fields, rspFail)
	if !strings.Contains(content, "未知命令：x") || strings.Contains(content, "SECRET_OUTPUT_TOKEN") {
		t.Fatalf("失败分支 content 不符：%q", content)
	}
}
