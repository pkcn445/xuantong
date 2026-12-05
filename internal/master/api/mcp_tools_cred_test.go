package api

import (
	"strings"
	"testing"
	"time"

	"xuantong/internal/master/registry"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/pkg/perm"
)

// setupCredMcp 准备一个带文件节点的 MCP 环境（文件节点自述凭据本能力）。
func setupCredMcp(t *testing.T, fake *credFakeFile) (*Handler, string) {
	t.Helper()
	h, key := setupBusinessMcp(t)
	addr := startCredServer(t, fake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002","features":["cred_store_v1"]}`,
		"", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h, key
}

// TestMcpCredGetReturnsPlaintext 断言 file.cred.get 出现在工具目录里、能按需取回
// 明文，且明文不落任何持久化记录（审计与审批表都不含明文正文）。
func TestMcpCredGetReturnsPlaintext(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	h, key := setupCredMcp(t, fake)

	names := toolNames(t, h, key)
	if !names["file.cred.get"] {
		t.Fatal("tools/list 缺少 file.cred.get")
	}

	text := mustCallTool(t, h, key, "file.cred.get",
		map[string]any{"file_node": "file-a", "id": "c1"})
	if !strings.Contains(text, "S3cret!") {
		t.Fatalf("工具结果未回显明文：%s", text)
	}

	// 明文不得落库：风险档 normal 不建审批记录，审计内容也不含明文。
	approvals, _, err := model.ListMcpApprovals("", "", 1, 50)
	if err != nil {
		t.Fatalf("查询审批记录失败：%v", err)
	}
	for _, a := range approvals {
		if strings.Contains(a.ArgsJSON, "S3cret!") || strings.Contains(a.ResultJSON, "S3cret!") {
			t.Fatalf("审批记录含明文：%+v", a)
		}
	}
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 100})
	found := false
	for _, item := range logs.Items {
		if strings.Contains(item.Content, "S3cret!") || strings.Contains(item.Message, "S3cret!") {
			t.Fatalf("审计记录含明文：%+v", item)
		}
		if item.Action == model.AuditActionMcpToolCall && item.TargetId == "file.cred.get" {
			found = true
		}
	}
	if !found {
		t.Fatal("MCP 调用应按既有口径写 mcp_tool_call 审计")
	}
}

// TestMcpCredGetHiddenWithoutFileNode 断言没有文件节点时工具整组隐藏
// （能力探测 fail-closed，不暴露一个必然失败的工具）。
func TestMcpCredGetHiddenWithoutFileNode(t *testing.T) {
	h, key := setupBusinessMcp(t)
	if names := toolNames(t, h, key); names["file.cred.get"] {
		t.Fatal("无文件节点时 file.cred.get 应隐藏")
	}
}

// TestMcpCredGetDeniedForObserver 断言绑定观察员账号的 key 取不到明文，
// 且被拒时不触达文件节点。
func TestMcpCredGetDeniedForObserver(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	h, _ := setupCredMcp(t, fake)

	if err := model.DB.Create(&model.UserInfoDb{
		Id: "uid-observer-mcp", Username: "observer-mcp", Rolename: perm.RoleObserver,
		Password: "x",
	}).Error; err != nil {
		t.Fatalf("造观察员账号失败：%v", err)
	}
	plain := "McpKeyObserver001"
	if err := model.CreateMcpKey(&model.McpKey{
		Id: "k-observer", KeyCipher: crypto.AESEncrypt(plain, apiSecureKey),
		BoundUsername: "observer-mcp", CreatedBy: "admin", CreatedAt: time.Now().Unix(), Enabled: true,
	}); err != nil {
		t.Fatalf("创建 MCP key 失败：%v", err)
	}

	payload := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"file.cred.get","arguments":{"file_node":"file-a","id":"c1"}}}`
	res := mcpPost(t, h, plain, payload)
	errObj, ok := res["error"].(map[string]any)
	if !ok {
		t.Fatalf("观察员调用应被拒：%v", res)
	}
	if code, _ := errObj["code"].(float64); code != -32003 {
		t.Fatalf("应回权限不足错误（-32003）：%v", errObj)
	}
	fake.mu.Lock()
	gets := fake.gets
	fake.mu.Unlock()
	if len(gets) != 0 {
		t.Fatalf("拒绝时不应触达节点，实际调用 %d 次", len(gets))
	}
}

// TestMcpCredGetRejectsMissingId 断言缺凭据 id 时直接拒绝，不触达节点。
func TestMcpCredGetRejectsMissingId(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	h, key := setupCredMcp(t, fake)

	payload := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"file.cred.get","arguments":{"file_node":"file-a"}}}`
	res := mcpPost(t, h, key, payload)
	errObj, ok := res["error"].(map[string]any)
	if !ok {
		t.Fatalf("缺 id 时应返回协议错误：%v", res)
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "id") {
		t.Fatalf("错误信息应指出缺少 id：%v", errObj)
	}
	fake.mu.Lock()
	gets := fake.gets
	fake.mu.Unlock()
	if len(gets) != 0 {
		t.Fatalf("参数非法时不应触达节点，实际调用 %d 次", len(gets))
	}
}
