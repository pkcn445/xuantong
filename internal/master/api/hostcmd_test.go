package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// callExecCommand 直接调用 /c2/cmd 的 handler，返回解码后的响应。
func callExecCommand(t *testing.T, h *Handler, hostID, cmd string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"id": hostID, "cmd": cmd})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/cmd", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "admin")
	c.Set("role", "admin")
	h.ExecCommand(c)
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp
}

// TestExecCommandShell 断言 /c2/cmd 经 HostExec 下发 shell 任务并回带 task_id。
func TestExecCommandShell(t *testing.T) {
	h, _, _ := setupTaskMcpTest(t, false)
	resp := callExecCommand(t, h, "host-1", "shell whoami")
	if code, _ := resp["code"].(float64); code != 200 {
		t.Fatalf("/c2/cmd 应成功：%+v", resp)
	}
	if id, _ := resp["task_id"].(string); id == "" {
		t.Fatalf("响应未带 task_id：%+v", resp)
	}
	if queued, _ := resp["queued"].(bool); !queued {
		t.Fatalf("queued 应为 true：%+v", resp)
	}
	if typ, _ := resp["type"].(string); typ != "0xA1" {
		t.Fatalf("任务类型应为 0xA1：%+v", resp)
	}
}

// TestExecCommandHelp 断言 help 返回本地输出、不产生任务。
func TestExecCommandHelp(t *testing.T) {
	h, _, _ := setupTaskMcpTest(t, false)
	resp := callExecCommand(t, h, "host-1", "help")
	if code, _ := resp["code"].(float64); code != 200 {
		t.Fatalf("help 应成功：%+v", resp)
	}
	out, _ := resp["output"].(string)
	if !strings.Contains(out, "shell") || !strings.Contains(out, "execute") {
		t.Fatalf("help 输出不符：%+v", resp)
	}
	if _, hasTask := resp["task_id"]; hasTask {
		t.Fatalf("help 不应带 task_id：%+v", resp)
	}
}

// TestExecCommandUnknown 断言未知指令以业务失败返回。
func TestExecCommandUnknown(t *testing.T) {
	h, _, _ := setupTaskMcpTest(t, false)
	resp := callExecCommand(t, h, "host-1", "nosuch")
	if code, _ := resp["code"].(float64); code != 400 {
		t.Fatalf("未知指令应失败：%+v", resp)
	}
	if msg, _ := resp["message"].(string); !strings.Contains(msg, "未知指令") {
		t.Fatalf("失败原因不符：%+v", resp)
	}
}

// noHostExecFake 只实现 GetStatus：HostExec 走 Unimplemented 默认实现。
type noHostExecFake struct {
	pb.UnimplementedListenerWorkerServiceServer
	st *pb.WorkerStatus
}

func (f *noHostExecFake) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

// TestExecCommandUnimplemented 断言未实现 HostExec 的节点返回可读错误，
// 不写节点离线原因、不回落 shell 任务。
func TestExecCommandUnimplemented(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, &noHostExecFake{st: &pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
	}})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() { srv.Stop(); _ = lis.Close() })
	if err := h.Registry.AddNode(registry.KindListener, "node-a", lis.Addr().String(), apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")

	resp := callExecCommand(t, h, "host-1", "shell whoami")
	if code, _ := resp["code"].(float64); code != 400 {
		t.Fatalf("未实现 HostExec 应失败：%+v", resp)
	}
	if msg, _ := resp["message"].(string); !strings.Contains(msg, "未实现主机指令") {
		t.Fatalf("失败原因不符：%+v", resp)
	}
	w, err := h.Registry.Get(registry.KindListener, "node-a")
	if err != nil {
		t.Fatalf("节点台账丢失：%v", err)
	}
	if w.LastError != "" {
		t.Fatalf("UNIMPLEMENTED 不应写离线原因：%q", w.LastError)
	}
}

// TestMcpHostCommandTools 断言通用指令工具与 help 工具。
func TestMcpHostCommandTools(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)

	res, err := runMcpOp(t, cat, "host.command", mcpArgs("host-1", "shell whoami"))
	if err != nil {
		t.Fatalf("host.command 执行失败：%v", err)
	}
	if id, _ := res["task_id"].(string); id == "" {
		t.Fatalf("host.command 未带 task_id：%+v", res)
	}
	if typ, _ := res["task_type"].(string); typ != "0xA1" {
		t.Fatalf("host.command 任务类型不符：%+v", res)
	}

	help, err := runMcpOp(t, cat, "host.command.help", mcpArgs("host-1", ""))
	if err != nil {
		t.Fatalf("host.command.help 执行失败：%v", err)
	}
	out, _ := help["output"].(string)
	if !strings.Contains(out, "shell") || !strings.Contains(out, "execute") {
		t.Fatalf("help 输出不符：%+v", help)
	}
	if _, ok := help["task_id"]; ok {
		t.Fatalf("help 不应产生任务：%+v", help)
	}
}

// mcpArgs 构造一个最小参数表。
func mcpArgs(hostID, command string) mcp.Args {
	args := mcp.Args{"host_id": hostID}
	if command != "" {
		args["command"] = command
	}
	return args
}
