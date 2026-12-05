package api

import (
	"strings"
	"testing"

	"xuantong/pkg/model"
)

// TestMcpAdminTools 覆盖用户/角色/日志/MCP 自身管理与资源采样工具。
func TestMcpAdminTools(t *testing.T) {
	h, key := setupBusinessMcp(t)

	names := toolNames(t, h, key)
	for _, id := range []string{
		"platform.sysinfo",
		"user.list", "user.add", "user.rename", "user.role.set", "user.password.reset",
		"user.delete", "user.loginlog", "user.role.options",
		"role.list", "role.add", "role.perms.set", "role.delete", "role.perm.catalog",
		"log.system.list", "log.audit.list", "log.audit.clear",
		"mcp.status", "mcp.stats", "mcp.setting", "mcp.key.list", "mcp.key.add",
		"mcp.key.del", "mcp.approval.decide",
	} {
		if !names[id] {
			t.Fatalf("tools/list 缺少 %s", id)
		}
	}

	// 资源采样：返回 data（非 Linux 平台 available=false 也是合法结果）。
	text := mustCallTool(t, h, key, "platform.sysinfo", map[string]any{})
	if toolJSON(t, text)["data"] == nil {
		t.Fatalf("资源采样缺少 data：%s", text)
	}

	// 用户列表不得回显口令密文。
	text = mustCallTool(t, h, key, "user.list", map[string]any{})
	if strings.Contains(text, `"password"`) {
		t.Fatalf("用户列表泄露口令字段：%s", text)
	}
	if !strings.Contains(text, `"username":"admin"`) {
		t.Fatalf("用户列表缺少管理员：%s", text)
	}

	// 创建用户：一次性口令回显。
	text = mustCallTool(t, h, key, "user.add", map[string]any{
		"username": "alice", "role": "observer",
	})
	addData, _ := toolJSON(t, text)["data"].(map[string]any)
	initial, _ := addData["initial_password"].(string)
	if len(initial) < 12 {
		t.Fatalf("创建用户未返回初始口令：%s", text)
	}
	// 口令不得进入执行日志。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 200})
	for _, item := range logs.Items {
		if strings.Contains(item.Content, initial) || strings.Contains(item.Message, initial) {
			t.Fatalf("执行日志泄露初始口令：%+v", item)
		}
	}

	mustCallTool(t, h, key, "user.rename", map[string]any{"username": "alice", "newname": "alice2"})
	mustCallTool(t, h, key, "user.role.set", map[string]any{"username": "alice2", "newrole": "operator"})
	user, err := model.FindUser("alice2")
	if err != nil || user == nil {
		t.Fatalf("用户改名/改角色失败：%v", err)
	}
	if user.Rolename != "operator" {
		t.Fatalf("用户角色未更新：%s", user.Rolename)
	}
	text = mustCallTool(t, h, key, "user.password.reset", map[string]any{"user_id": user.Id})
	resetData, _ := toolJSON(t, text)["data"].(map[string]any)
	if pw, _ := resetData["initial_password"].(string); len(pw) < 12 {
		t.Fatalf("重置口令未回显：%s", text)
	}
	text = mustCallTool(t, h, key, "user.role.options", map[string]any{})
	if !strings.Contains(text, "observer") {
		t.Fatalf("角色选项缺少内置角色：%s", text)
	}
	text = mustCallTool(t, h, key, "user.loginlog", map[string]any{"limit": 10})
	if toolJSON(t, text)["data"] == nil {
		t.Fatalf("登录日志缺少 data：%s", text)
	}

	// 角色：新建、改权限、查目录、删除（删除走审批）。
	mustCallTool(t, h, key, "role.add", map[string]any{
		"rolename": "auditor", "description": "审计", "permissions": []string{"host:view", "log:view"},
	})
	text = mustCallTool(t, h, key, "role.list", map[string]any{})
	if !strings.Contains(text, `"rolename":"auditor"`) || !strings.Contains(text, `"host:view"`) {
		t.Fatalf("角色列表异常：%s", text)
	}
	mustCallTool(t, h, key, "role.perms.set", map[string]any{
		"rolename": "auditor", "description": "审计+", "permissions": []string{"host:view", "log:view", "dashboard:view"},
	})
	role, _ := model.FindRole("auditor")
	if role == nil || !strings.Contains(role.Permissions, "dashboard:view") {
		t.Fatalf("角色权限未更新：%+v", role)
	}
	text = mustCallTool(t, h, key, "role.perm.catalog", map[string]any{})
	catalog, _ := toolJSON(t, text)["data"].([]any)
	if len(catalog) != 10 {
		t.Fatalf("权限点目录应有 10 个模块，实际 %d", len(catalog))
	}

	text, isErr := callTool(t, h, key, "role.delete", map[string]any{"rolename": "auditor"})
	if isErr {
		t.Fatalf("删除角色返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))
	if r, _ := model.FindRole("auditor"); r != nil {
		t.Fatal("批准后角色未删除")
	}

	text, isErr = callTool(t, h, key, "user.delete", map[string]any{"user_id": user.Id})
	if isErr {
		t.Fatalf("删除用户返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))
	if u, _ := model.FindUser("alice2"); u != nil {
		t.Fatal("批准后用户未删除")
	}

	// 日志查询。
	text = mustCallTool(t, h, key, "log.audit.list", map[string]any{"page": 1, "page_size": 20})
	auditData, _ := toolJSON(t, text)["data"].(map[string]any)
	if total, _ := auditData["total"].(float64); total <= 0 {
		t.Fatalf("执行日志应有记录：%s", text)
	}
	mustCallTool(t, h, key, "log.system.list", map[string]any{"limit": 10})

	// MCP 服务自身。
	text = mustCallTool(t, h, key, "mcp.status", map[string]any{})
	status, _ := toolJSON(t, text)["data"].(map[string]any)
	if status["enabled"] != true {
		t.Fatalf("MCP 服务应为开启：%s", text)
	}
	text = mustCallTool(t, h, key, "mcp.stats", map[string]any{"days": 7})
	stats, _ := toolJSON(t, text)["data"].(map[string]any)
	if total, _ := stats["total"].(float64); total <= 0 {
		t.Fatalf("调用统计应有记录：%s", text)
	}
	text = mustCallTool(t, h, key, "mcp.key.list", map[string]any{})
	if !strings.Contains(text, `"id":"k-business"`) {
		t.Fatalf("key 列表缺少当前 key：%s", text)
	}

	// 创建第二把 key，并用它验证审批记录归属隔离。
	text = mustCallTool(t, h, key, "mcp.key.add", map[string]any{"remark": "second"})
	keyData, _ := toolJSON(t, text)["data"].(map[string]any)
	secondKey, _ := keyData["key"].(string)
	secondID, _ := keyData["id"].(string)
	if len(secondKey) != 16 || secondID == "" {
		t.Fatalf("创建 key 响应异常：%s", text)
	}

	text, isErr = callTool(t, h, key, "role.delete", map[string]any{"rolename": "ghost"})
	if isErr {
		t.Fatalf("未知角色删除应创建审批：%s", text)
	}
	approvalID := interceptedApproval(t, text)
	// 另一把 key 不能处理不属于自己的审批记录。
	if otherText, otherErr := callTool(t, h, secondKey, "mcp.approval.decide", map[string]any{
		"approval_id": approvalID, "decision": "reject",
	}); !otherErr {
		t.Fatalf("他人审批记录不应可见：%s", otherText)
	}
	// 批准入口在 MCP 面不存在：approve 被参数枚举拒绝。
	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mcp.approval.decide","arguments":{"approval_id":"`+approvalID+`","decision":"approve"}}}`)
	if _, ok := res["error"]; !ok {
		t.Fatalf("approve 应被参数校验拒绝：%v", res)
	}
	// 本人撤回。
	mustCallTool(t, h, key, "mcp.approval.decide", map[string]any{
		"approval_id": approvalID, "decision": "reject", "message": "不再需要",
	})
	a, _ := model.GetMcpApproval(approvalID)
	if a == nil || a.Status != model.McpApprovalRejected {
		t.Fatalf("审批记录未撤回：%+v", a)
	}

	// 删除第二把 key（危险操作，批准后生效）。
	text, isErr = callTool(t, h, key, "mcp.key.del", map[string]any{"key_id": secondID})
	if isErr {
		t.Fatalf("删除 key 返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))
	if k, _ := model.GetMcpKey(secondID); k != nil {
		t.Fatal("批准后 key 未删除")
	}

	// 清空执行日志（危险操作，最后执行）。
	text, isErr = callTool(t, h, key, "log.audit.clear", map[string]any{})
	if isErr {
		t.Fatalf("清空日志返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))
}
