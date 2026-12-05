package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

// registerAuditOps 注册用于审计断言的测试操作：
//   - host.cmd_test：normal 档，参数含命令、PID 与路径
//   - host.upload_b64：normal 档，参数含 base64 正文与凭证
//   - host.del_test：dangerous 档，用于审批链路
func registerAuditOps(t *testing.T, env *testEnv) {
	t.Helper()
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.cmd_test", Title: "命令测试", Description: "测试用命令操作",
		Category: "测试", Risk: workersdk.RiskNormal, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"command": {Type: "string", Description: "命令"},
				"pid":     {Type: "integer", Description: "进程号"},
				"path":    {Type: "string", Description: "路径"},
			},
			Required: []string{"command"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			return map[string]interface{}{"ok": true}, nil
		},
	})
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.upload_b64", Title: "上传测试", Description: "测试用含 base64 与凭证的操作",
		Category: "测试", Risk: workersdk.RiskNormal, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"content_base64": {Type: "string", Description: "文件正文"},
				"access_key":     {Type: "string", Description: "节点接入密钥"},
				"operator_token": {Type: "string", Description: "操作员凭证"},
				"object_key":     {Type: "string", Description: "对象键"},
			},
			Required: []string{"content_base64"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			return map[string]interface{}{"ok": true}, nil
		},
	})
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.del_test", Title: "删除测试", Description: "测试用危险操作",
		Category: "测试", Risk: workersdk.RiskDangerous, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"path": {Type: "string", Description: "路径"},
			},
			Required: []string{"path"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			return map[string]interface{}{"deleted": args["path"]}, nil
		},
	})
}

// callToolText 调用一个工具并返回文本内容。
func callToolText(t *testing.T, env *testEnv, name, argsJSON string) string {
	t.Helper()
	_, out := postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"`+name+`","arguments":`+argsJSON+`}}`)
	if errObj, _ := out["error"].(map[string]interface{}); errObj != nil {
		t.Fatalf("调用 %s 失败：%+v", name, out)
	}
	res, _ := out["result"].(map[string]interface{})
	content, _ := res["content"].([]interface{})
	if len(content) == 0 {
		t.Fatalf("调用 %s 无内容返回：%+v", name, out)
	}
	first, _ := content[0].(map[string]interface{})
	text, _ := first["text"].(string)
	return text
}

// lastAuditContent 返回最后一条审计记录的 content。
func lastAuditContent(t *testing.T, env *testEnv) string {
	t.Helper()
	entries := env.auditEntries()
	if len(entries) == 0 {
		t.Fatal("没有审计记录")
	}
	return entries[len(entries)-1].content
}

// TestMcpAuditRecordsBusinessArgs 验证 normal 及以上档位的工具调用把业务参数
// （命令、PID、路径、对象键）写进执行日志。
func TestMcpAuditRecordsBusinessArgs(t *testing.T) {
	env := setupMCPTest(t)
	registerAuditOps(t, env)

	callToolText(t, env, "host.cmd_test", `{"command":"whoami","pid":1234,"path":"C:\\Windows\\System32"}`)

	content := lastAuditContent(t, env)
	for _, want := range []string{"whoami", "1234", `C:\\Windows\\System32`} {
		if !strings.Contains(content, want) {
			t.Fatalf("审计内容缺少业务参数 %q：%s", want, content)
		}
	}
	if !strings.Contains(content, "调用工具") {
		t.Fatalf("审计内容缺少动作说明：%s", content)
	}
}

// TestMcpAuditMasksSecrets 验证 base64 正文与凭证类参数不进入执行日志。
func TestMcpAuditMasksSecrets(t *testing.T) {
	env := setupMCPTest(t)
	registerAuditOps(t, env)

	const b64 = "TVqQAAAAIAAAAEAAAA//8ALg=="
	callToolText(t, env, "host.upload_b64", `{"content_base64":"`+b64+`","access_key":"SECRETACCESSKEY","operator_token":"OPERATORTOKEN","object_key":"trojan/abc"}`)

	content := lastAuditContent(t, env)
	if strings.Contains(content, b64) {
		t.Fatalf("审计内容泄露了 base64 正文：%s", content)
	}
	if strings.Contains(content, "SECRETACCESSKEY") {
		t.Fatalf("审计内容泄露了 access_key：%s", content)
	}
	if strings.Contains(content, "OPERATORTOKEN") {
		t.Fatalf("审计内容泄露了操作员凭证：%s", content)
	}
	// 非敏感参数仍要留痕，便于溯源。
	if !strings.Contains(content, "trojan/abc") {
		t.Fatalf("审计内容缺少对象键：%s", content)
	}
	// base64 只留长度说明。
	if !strings.Contains(content, "base64") {
		t.Fatalf("审计内容未标注 base64 已省略：%s", content)
	}
}

// TestMcpAuditSafeToolOmitsArgs 验证 safe 档只读工具不把参数写进日志。
func TestMcpAuditSafeToolOmitsArgs(t *testing.T) {
	env := setupMCPTest(t)
	registerAuditOps(t, env)

	callToolText(t, env, "host.echo", `{"text":"只读内容"}`)

	content := lastAuditContent(t, env)
	if strings.Contains(content, "只读内容") {
		t.Fatalf("safe 工具不应把参数写进审计：%s", content)
	}
}

// TestMcpApprovedExecutionAuditsWithoutRecount 验证危险操作审批通过后：
// 真实执行结果写进审计，且调用统计只按「被拦截」计一次、执行阶段不重复计数。
func TestMcpApprovedExecutionAuditsWithoutRecount(t *testing.T) {
	env := setupMCPTest(t)
	registerAuditOps(t, env)

	text := callToolText(t, env, "host.del_test", `{"path":"C:\\tmp\\a.txt"}`)
	idx := strings.Index(text, "approval_id=")
	if idx < 0 {
		t.Fatalf("危险操作未返回 approval_id：%s", text)
	}
	id := strings.TrimSpace(text[idx+len("approval_id="):])
	if sp := strings.IndexAny(id, "，, \n"); sp > 0 {
		id = id[:sp]
	}

	// 拦截阶段：一条审计 + 一次「被拦截」计数。
	entries := env.auditEntries()
	if len(entries) != 1 {
		t.Fatalf("拦截阶段应只有一条审计，实际 %d", len(entries))
	}
	if !strings.Contains(entries[0].content, "已拦截待审批") {
		t.Fatalf("拦截审计内容不正确：%s", entries[0].content)
	}
	if !strings.Contains(entries[0].content, `C:\\tmp\\a.txt`) {
		t.Fatalf("拦截审计缺少路径参数：%s", entries[0].content)
	}

	totals, err := model.McpCallStatTotals()
	if err != nil {
		t.Fatalf("读取调用统计失败：%v", err)
	}
	if totals.Intercept != 1 || totals.Success != 0 || totals.Failure != 0 {
		t.Fatalf("拦截阶段统计不正确：%+v", totals)
	}

	// 批准执行。
	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err != nil {
		t.Fatalf("批准执行失败：%v", err)
	}

	// 审计新增一条：记录真实执行结果。
	entries = env.auditEntries()
	if len(entries) != 2 {
		t.Fatalf("批准执行后应新增一条审计，实际 %d", len(entries))
	}
	approved := entries[1]
	if !strings.Contains(approved.content, "审批后执行") || !strings.Contains(approved.content, "admin") {
		t.Fatalf("审批执行审计内容不正确：%s", approved.content)
	}
	if !approved.ok {
		t.Fatal("审批执行成功的审计应标记为成功")
	}

	// 统计不重复计数。
	totals, err = model.McpCallStatTotals()
	if err != nil {
		t.Fatalf("读取调用统计失败：%v", err)
	}
	if totals.Intercept != 1 || totals.Success != 0 || totals.Failure != 0 {
		t.Fatalf("审批执行不应重复计数：%+v", totals)
	}
}

// TestMcpApprovedExecutionFailureAudits 验证审批后执行失败同样写审计（失败结果）。
func TestMcpApprovedExecutionFailureAudits(t *testing.T) {
	env := setupMCPTest(t)
	registerAuditOps(t, env)
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.fail_test", Title: "失败测试", Description: "测试用必定失败的危险操作",
		Category: "测试", Risk: workersdk.RiskDangerous, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type:       "object",
			Properties: map[string]workersdk.CapabilityParamProperty{"path": {Type: "string"}},
			Required:   []string{"path"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			return nil, errors.New("测试用执行失败")
		},
	})

	text := callToolText(t, env, "host.fail_test", `{"path":"/tmp/x"}`)
	idx := strings.Index(text, "approval_id=")
	if idx < 0 {
		t.Fatalf("危险操作未返回 approval_id：%s", text)
	}
	id := strings.TrimSpace(text[idx+len("approval_id="):])
	if sp := strings.IndexAny(id, "，, \n"); sp > 0 {
		id = id[:sp]
	}

	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err == nil {
		t.Fatal("执行失败应返回错误")
	}

	entries := env.auditEntries()
	if len(entries) != 2 {
		t.Fatalf("应有两条审计记录，实际 %d", len(entries))
	}
	if entries[1].ok {
		t.Fatal("执行失败的审计应标记为失败")
	}
	if !strings.Contains(entries[1].content, "执行失败") {
		t.Fatalf("失败审计内容不正确：%s", entries[1].content)
	}
}

// errFailTest 是测试用的执行失败错误。

// TestMcpAuditArgsCustomSummary 验证工具可用 AuditArgs 自定义摘要格式。
func TestMcpAuditArgsCustomSummary(t *testing.T) {
	env := setupMCPTest(t)
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.custom_audit", Title: "自定义审计", Description: "测试用自定义摘要",
		Category: "测试", Risk: workersdk.RiskNormal, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"host_id": {Type: "string"},
				"secret":  {Type: "string"},
			},
			Required: []string{"host_id"},
		},
		AuditArgs: func(args Args) string {
			// 自定义实现也必须脱敏。
			return "host=" + argString(args, "host_id")
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			return map[string]interface{}{"ok": true}, nil
		},
	})

	callToolText(t, env, "host.custom_audit", `{"host_id":"host-1","secret":"SHOULD-NOT-APPEAR"}`)

	content := lastAuditContent(t, env)
	if !strings.Contains(content, "host=host-1") {
		t.Fatalf("自定义摘要未生效：%s", content)
	}
	if strings.Contains(content, "SHOULD-NOT-APPEAR") {
		t.Fatalf("自定义摘要泄露了秘密：%s", content)
	}
}
