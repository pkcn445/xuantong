package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/testutil"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

func newJSONRequest(path, body, key string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req
}

func performRequest(router *gin.Engine, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

const testSecureKey = "0123456789abcdef"
const testMcpKey = "abcdefgh12345678"

type testEnv struct {
	srv     *Server
	router  *gin.Engine
	execCnt int32
	audits  int32

	mu       sync.Mutex
	auditLog []auditEntry
}

// auditEntry 是一次执行日志的记录（用于断言审计内容）。
type auditEntry struct {
	username string
	ip       string
	action   string
	targetID string
	content  string
	ok       bool
	message  string
}

// auditEntries 返回已记录的审计条目。
func (e *testEnv) auditEntries() []auditEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]auditEntry(nil), e.auditLog...)
}

func setupMCPTest(t *testing.T) *testEnv {
	t.Helper()
	return setupMCPTestWithPerms(t, map[string]bool{"host:view": true, "host:op": true, "mcp:view": true})
}

// setupMCPTestWithPerms 用指定权限点集合搭建测试环境（模拟不同角色绑定 key）。
func setupMCPTestWithPerms(t *testing.T, perms map[string]bool) *testEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(db, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := model.DB.Create(&model.UserInfoDb{Id: "u1", Username: "alice", Rolename: "operator"}).Error; err != nil {
		t.Fatalf("创建测试用户失败：%v", err)
	}
	if err := model.CreateMcpKey(&model.McpKey{
		Id: "k1", KeyCipher: crypto.AESEncrypt(testMcpKey, testSecureKey),
		BoundUsername: "alice", CreatedBy: "alice", CreatedAt: time.Now().Unix(), Enabled: true,
	}); err != nil {
		t.Fatalf("创建测试 key 失败：%v", err)
	}
	if err := model.SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存服务开关失败：%v", err)
	}

	env := &testEnv{}
	srv := NewServer(Config{
		SecretKey: testSecureKey,
		Version:   "test",
		ResolvePerms: func(username string) map[string]bool {
			return perms
		},
		HasCapableNode: func(op *Op) bool { return true },
		Audit: func(username, ip, action, targetID, content string, ok bool, message string) {
			atomic.AddInt32(&env.audits, 1)
			env.mu.Lock()
			env.auditLog = append(env.auditLog, auditEntry{
				username: username, ip: ip, action: action, targetID: targetID,
				content: content, ok: ok, message: message,
			})
			env.mu.Unlock()
		},
		Now: func() time.Time { return time.Now() },
	})
	_ = srv.Catalog.Register(&Op{
		ID: "host.echo", Title: "回显", Description: "测试用只读操作",
		Category: "测试", Risk: workersdk.RiskSafe,
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"text": {Type: "string", Description: "文本"},
			},
			Required: []string{"text"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			atomic.AddInt32(&env.execCnt, 1)
			return map[string]interface{}{"echo": args["text"], "user": caller.Username}, nil
		},
	})
	_ = srv.Catalog.Register(&Op{
		ID: "host.delete_test", Title: "删除测试", Description: "测试用危险操作",
		Category: "测试", Risk: workersdk.RiskDangerous, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"path": {Type: "string", Description: "路径"},
			},
			Required: []string{"path"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			atomic.AddInt32(&env.execCnt, 1)
			return map[string]interface{}{"deleted": args["path"]}, nil
		},
	})
	_ = srv.Catalog.Register(&Op{
		ID: "host.upload_test", Title: "投递测试", Description: "测试用组合权限操作",
		Category: "测试", Risk: workersdk.RiskNormal, PermKey: "host:op",
		ExtraPerms: []string{"file:op"},
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"path": {Type: "string", Description: "路径"},
			},
			Required: []string{"path"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			atomic.AddInt32(&env.execCnt, 1)
			return map[string]interface{}{"uploaded": args["path"]}, nil
		},
	})
	env.srv = srv

	router := gin.New()
	router.POST("/mcp", srv.Handle)
	router.GET("/mcp", srv.Handle)
	env.router = router
	return env
}

func postRPC(t *testing.T, router *gin.Engine, key, body string) (int, map[string]interface{}) {
	t.Helper()
	req := newJSONRequest("/mcp", body, key)
	w := performRequest(router, req)
	out := map[string]interface{}{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestMcpAuthAndInitialize(t *testing.T) {
	env := setupMCPTest(t)

	// 无 key → HTTP 401 + JSON-RPC 错误。
	code, out := postRPC(t, env.router, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if code != 401 {
		t.Fatalf("无 key 应返回 401，实际 %d", code)
	}
	if out["error"] == nil {
		t.Fatal("无 key 响应缺少 error")
	}

	// 错误 key → 401。
	code, _ = postRPC(t, env.router, "wrong-key-000000", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if code != 401 {
		t.Fatalf("错误 key 应返回 401，实际 %d", code)
	}

	// 客户端版本可协商。
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`)
	result, _ := out["result"].(map[string]interface{})
	if result == nil || result["protocolVersion"] != "2024-11-05" {
		t.Fatalf("协议版本协商失败：%+v", out)
	}
	if result["serverInfo"] == nil || result["capabilities"] == nil {
		t.Fatalf("initialize 结果缺少 serverInfo/capabilities：%+v", result)
	}

	// 未知版本回最新支持版本。
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1900-01-01"}}`)
	result, _ = out["result"].(map[string]interface{})
	if result == nil || result["protocolVersion"] != SupportedProtocolVersions[0] {
		t.Fatalf("未知版本未回最新：%+v", out)
	}

	// 通知返回 202 空体。
	req := newJSONRequest("/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, testMcpKey)
	w := performRequest(env.router, req)
	if w.Code != 202 || w.Body.Len() != 0 {
		t.Fatalf("通知应答应为 202 空体，实际 %d %q", w.Code, w.Body.String())
	}

	// GET 返回 405。
	req = newJSONRequest("/mcp", "", testMcpKey)
	req.Method = "GET"
	if w := performRequest(env.router, req); w.Code != 405 {
		t.Fatalf("GET 应返回 405，实际 %d", w.Code)
	}
}

func TestMcpServiceDisabled(t *testing.T) {
	env := setupMCPTest(t)
	if err := model.SaveMcpSetting(false, 600, nil, "admin"); err != nil {
		t.Fatalf("保存开关失败：%v", err)
	}
	_, out := postRPC(t, env.router, testMcpKey, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	errObj, _ := out["error"].(map[string]interface{})
	if errObj == nil || int(errObj["code"].(float64)) != ErrServiceDisabled {
		t.Fatalf("关闭后应返回服务未开启错误：%+v", out)
	}
	// ping 仍可用（健康检查）。
	_, out = postRPC(t, env.router, testMcpKey, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if out["result"] == nil {
		t.Fatalf("ping 应正常应答：%+v", out)
	}
}

func TestMcpToolsListAndCall(t *testing.T) {
	env := setupMCPTest(t)

	_, out := postRPC(t, env.router, testMcpKey, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	result, _ := out["result"].(map[string]interface{})
	tools, _ := result["tools"].([]interface{})
	if len(tools) == 0 {
		t.Fatalf("工具列表为空：%+v", out)
	}
	found := false
	for _, item := range tools {
		m := item.(map[string]interface{})
		if m["name"] == "host.echo" {
			found = true
			if m["inputSchema"] == nil {
				t.Fatal("工具缺少 inputSchema")
			}
		}
	}
	if !found {
		t.Fatalf("工具列表缺少 host.echo：%+v", tools)
	}

	// 只读工具直接执行。
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"host.echo","arguments":{"text":"你好"}}}`)
	res, _ := out["result"].(map[string]interface{})
	content, _ := res["content"].([]interface{})
	if len(content) == 0 || !strings.Contains(content[0].(map[string]interface{})["text"].(string), "你好") {
		t.Fatalf("工具执行结果不正确：%+v", out)
	}

	// 缺必填参数 → 参数错误。
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"host.echo","arguments":{}}}`)
	errObj, _ := out["error"].(map[string]interface{})
	if errObj == nil || int(errObj["code"].(float64)) != ErrInvalidParams {
		t.Fatalf("缺参未返回参数错误：%+v", out)
	}

	// 未知工具 → 工具不存在。
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"no.such","arguments":{}}}`)
	errObj, _ = out["error"].(map[string]interface{})
	if errObj == nil || int(errObj["code"].(float64)) != ErrToolNotFound {
		t.Fatalf("未知工具未返回工具不存在：%+v", out)
	}
}

func TestMcpDangerousApprovalFlow(t *testing.T) {
	env := setupMCPTest(t)

	_, out := postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"host.delete_test","arguments":{"path":"C:\\tmp\\a.txt"}}}`)
	res, _ := out["result"].(map[string]interface{})
	content, _ := res["content"].([]interface{})
	text := content[0].(map[string]interface{})["text"].(string)
	if !strings.Contains(text, "approval_id=") {
		t.Fatalf("危险操作未返回 approval_id：%s", text)
	}
	if atomic.LoadInt32(&env.execCnt) != 0 {
		t.Fatal("危险操作在审批前被执行")
	}
	id := text[strings.Index(text, "approval_id=")+len("approval_id="):]
	if i := strings.IndexAny(id, "，,。 "); i > 0 {
		id = id[:i]
	}

	// 未审批时轮询为 pending。
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"mcp.approval.status","arguments":{"approval_id":"`+id+`"}}}`)
	res, _ = out["result"].(map[string]interface{})
	content, _ = res["content"].([]interface{})
	if !strings.Contains(content[0].(map[string]interface{})["text"].(string), "pending") {
		t.Fatalf("审批状态应为 pending：%+v", out)
	}

	// 批准后执行一次。
	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err != nil {
		t.Fatalf("批准失败：%v", err)
	}
	if atomic.LoadInt32(&env.execCnt) != 1 {
		t.Fatalf("批准后应执行一次，实际 %d", env.execCnt)
	}
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mcp.approval.status","arguments":{"approval_id":"`+id+`"}}}`)
	res, _ = out["result"].(map[string]interface{})
	content, _ = res["content"].([]interface{})
	if !strings.Contains(content[0].(map[string]interface{})["text"].(string), "approved") {
		t.Fatalf("审批状态应为 approved：%+v", out)
	}

	// 二次批准被拒绝且不重复执行。
	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err == nil {
		t.Fatal("二次批准应失败")
	}
	if atomic.LoadInt32(&env.execCnt) != 1 {
		t.Fatalf("重复批准导致重复执行：%d", env.execCnt)
	}
}

func TestMcpApprovalExpireAndOwnership(t *testing.T) {
	env := setupMCPTest(t)

	// 直接造一条已过期的待审批记录。
	a := &model.McpApproval{
		Id: "expired-1", KeyId: "k1", BoundUsername: "alice", OpId: "host.delete_test",
		ArgsJSON: `{"path":"x"}`, Status: model.McpApprovalPending,
		RequestedAt: time.Now().Add(-time.Hour).Unix(), ExpiresAt: time.Now().Add(-time.Minute).Unix(),
	}
	if err := model.CreateMcpApproval(a); err != nil {
		t.Fatalf("创建审批失败：%v", err)
	}
	if _, err := env.srv.DecideApproval(a.Id, "approve", "admin"); err == nil {
		t.Fatal("过期记录不应能批准")
	}
	got, _ := model.GetMcpApproval(a.Id)
	if got.Status != model.McpApprovalExpired {
		t.Fatalf("过期记录状态为 %s", got.Status)
	}

	// 其他 key 无法轮询。
	other := &model.McpApproval{
		Id: "other-1", KeyId: "k2", BoundUsername: "bob", OpId: "host.delete_test",
		Status: model.McpApprovalPending, RequestedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}
	if err := model.CreateMcpApproval(other); err != nil {
		t.Fatalf("创建审批失败：%v", err)
	}
	_, err := env.srv.pollApproval(Caller{Username: "alice", KeyID: "k1", Perms: map[string]bool{}}, other.Id)
	if err == nil {
		t.Fatal("不应能读取其他 key 的审批记录")
	}
}

func TestMcpPermissionFiltering(t *testing.T) {
	env := setupMCPTest(t)
	// 用一个只有 host:view 的账号模拟权限不足：直接调用会返回权限错误。
	perms := map[string]bool{"host:view": true}
	caller := Caller{Username: "alice", KeyID: "k1", Perms: perms}
	op, _ := env.srv.Catalog.Get("host.delete_test")
	if caller.Can(op.PermKey) {
		t.Fatal("权限判定错误")
	}
}

// TestMcpCombinedPermissions 验证组合权限点：缺任一权限点即隐藏/拒绝，
// 审批执行前重新校验，权限被收紧后不执行。
func TestMcpCombinedPermissions(t *testing.T) {
	perms := map[string]bool{"host:view": true, "host:op": true, "file:op": true, "mcp:view": true}
	env := setupMCPTestWithPerms(t, perms)

	listTools := func() []string {
		t.Helper()
		_, out := postRPC(t, env.router, testMcpKey, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		result, _ := out["result"].(map[string]interface{})
		tools, _ := result["tools"].([]interface{})
		ids := make([]string, 0, len(tools))
		for _, item := range tools {
			m, _ := item.(map[string]interface{})
			name, _ := m["name"].(string)
			ids = append(ids, name)
		}
		return ids
	}
	has := func(ids []string, want string) bool {
		for _, id := range ids {
			if id == want {
				return true
			}
		}
		return false
	}

	// 权限齐备时工具可见。
	if ids := listTools(); !has(ids, "host.upload_test") {
		t.Fatalf("权限齐备时工具应可见：%v", ids)
	}

	// 缺附加权限点 → 目录隐藏。
	delete(perms, "file:op")
	if ids := listTools(); has(ids, "host.upload_test") {
		t.Fatalf("缺 file:op 时工具应隐藏：%v", ids)
	}

	// 直接调用 → 权限不足（403 语义），且不执行。
	before := atomic.LoadInt32(&env.execCnt)
	_, out := postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"host.upload_test","arguments":{"path":"/tmp/x"}}}`)
	errObj, _ := out["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatalf("缺权限时调用应报错：%+v", out)
	}
	if code, _ := errObj["code"].(float64); int(code) != ErrPermissionDenied {
		t.Fatalf("错误码为 %v，期望 %d", errObj["code"], ErrPermissionDenied)
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "file:op") {
		t.Fatalf("错误信息未列出缺失权限点：%q", msg)
	}
	if atomic.LoadInt32(&env.execCnt) != before {
		t.Fatal("权限不足时不应执行操作")
	}

	// 权限恢复 → 可执行。
	perms["file:op"] = true
	_, out = postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"host.upload_test","arguments":{"path":"/tmp/x"}}}`)
	if out["error"] != nil {
		t.Fatalf("权限齐备时调用应成功：%+v", out)
	}
}

// TestMcpCombinedPermissionApprovalRecheck 验证审批执行前重新校验组合权限：
// 审批期间权限被收紧时不得执行。
func TestMcpCombinedPermissionApprovalRecheck(t *testing.T) {
	perms := map[string]bool{"host:view": true, "host:op": true, "file:op": true, "mcp:view": true}
	env := setupMCPTestWithPerms(t, perms)

	// 注册一个危险操作（组合权限）用于审批流程。
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.upload_danger", Title: "危险投递", Description: "测试用组合权限危险操作",
		Category: "测试", Risk: workersdk.RiskDangerous, PermKey: "host:op",
		ExtraPerms: []string{"file:op"},
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"path": {Type: "string", Description: "路径"},
			},
			Required: []string{"path"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			atomic.AddInt32(&env.execCnt, 1)
			return map[string]interface{}{"deleted": args["path"]}, nil
		},
	})

	_, out := postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"host.upload_danger","arguments":{"path":"/tmp/x"}}}`)
	result, _ := out["result"].(map[string]interface{})
	content, _ := result["content"].([]interface{})
	text := ""
	if len(content) > 0 {
		first, _ := content[0].(map[string]interface{})
		text, _ = first["text"].(string)
	}
	idx := strings.Index(text, "approval_id=")
	if idx < 0 {
		t.Fatalf("危险操作应返回 approval_id：%+v", out)
	}
	approvalID := strings.TrimSpace(text[idx+len("approval_id="):])
	if sp := strings.IndexAny(approvalID, "，, \n"); sp > 0 {
		approvalID = approvalID[:sp]
	}
	if approvalID == "" {
		t.Fatalf("危险操作应返回 approval_id：%+v", out)
	}

	// 审批期间权限被收紧 → 执行前重校验失败。
	delete(perms, "file:op")
	before := atomic.LoadInt32(&env.execCnt)
	_, err := env.srv.ExecuteApproved(mustOp(t, env.srv, "host.upload_danger"), "alice", `{"path":"/tmp/x"}`)
	if err == nil {
		t.Fatal("权限被收紧后审批执行应失败")
	}
	if !strings.Contains(err.Error(), "file:op") {
		t.Fatalf("错误信息未列出缺失权限点：%v", err)
	}
	if atomic.LoadInt32(&env.execCnt) != before {
		t.Fatal("权限不足时不应执行操作")
	}
}

// mustOp 取注册表中的操作，缺失时终止测试。
func mustOp(t *testing.T, srv *Server, id string) *Op {
	t.Helper()
	op, ok := srv.Catalog.Get(id)
	if !ok {
		t.Fatalf("注册表缺少操作 %s", id)
	}
	return op
}

// TestMcpRiskCheckPerCall 覆盖按次风险判定：命中被拦截并带命中原因、未命中直接
// 执行、判定入参错误不建审批记录、批准后按完整参数重放（长命令不截断）。
func TestMcpRiskCheckPerCall(t *testing.T) {
	env := setupMCPTest(t)

	var mu sync.Mutex
	var executed string
	_ = env.srv.Catalog.Register(&Op{
		ID: "host.cmd_test", Title: "命令测试", Description: "按次判定的命令工具",
		Category: "测试", Risk: workersdk.RiskNormal, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"command": {Type: "string", Description: "命令"},
			},
			Required: []string{"command"},
		},
		RiskCheck: func(args Args) (bool, string, error) {
			cmd, _ := args["command"].(string)
			if strings.Contains(cmd, "boom") {
				return true, "命令命中危险片段 boom", nil
			}
			if strings.TrimSpace(cmd) == "" {
				return false, "", fmt.Errorf("命令为空，无法判定")
			}
			return false, "", nil
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			atomic.AddInt32(&env.execCnt, 1)
			mu.Lock()
			executed, _ = args["command"].(string)
			mu.Unlock()
			return map[string]interface{}{"cmd": args["command"]}, nil
		},
	})

	call := func(t *testing.T, command string) (string, map[string]interface{}) {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"host.cmd_test","arguments":{"command":"` + command + `"}}}`
		_, out := postRPC(t, env.router, testMcpKey, body)
		res, _ := out["result"].(map[string]interface{})
		if res == nil {
			return "", out
		}
		content, _ := res["content"].([]interface{})
		if len(content) == 0 {
			return "", out
		}
		first, _ := content[0].(map[string]interface{})
		text, _ := first["text"].(string)
		return text, out
	}

	// ① 命中 → 拦截，响应带命中原因，不执行。
	longCmd := strings.Repeat("A", 600) + " boom"
	text, _ := call(t, longCmd)
	if !strings.Contains(text, "approval_id=") {
		t.Fatalf("命中危险模式的调用应被拦截并返回 approval_id：%s", text)
	}
	if !strings.Contains(text, "boom") {
		t.Fatalf("拦截响应应带命中原因：%s", text)
	}
	if atomic.LoadInt32(&env.execCnt) != 0 {
		t.Fatal("被拦截的调用不应执行")
	}
	idx := strings.Index(text, "approval_id=")
	approvalID := strings.TrimSpace(text[idx+len("approval_id="):])
	if sp := strings.IndexAny(approvalID, "，, \n"); sp > 0 {
		approvalID = approvalID[:sp]
	}

	// ② 未命中 → 直接执行。
	text, _ = call(t, "ls -la")
	if strings.Contains(text, "approval_id=") {
		t.Fatalf("未命中的调用不应被拦截：%s", text)
	}
	if atomic.LoadInt32(&env.execCnt) != 1 {
		t.Fatalf("未命中的调用应直接执行，实际执行 %d 次", env.execCnt)
	}

	// ③ 判定入参错误 → 拒绝调用且不创建审批记录。
	pendingBefore, _ := model.CountMcpApprovals(model.McpApprovalPending)
	_, out := call(t, "")
	if out["error"] == nil {
		t.Fatalf("判定入参错误应返回错误：%+v", out)
	}
	pendingAfter, _ := model.CountMcpApprovals(model.McpApprovalPending)
	if pendingAfter != pendingBefore {
		t.Fatalf("判定入参错误不应创建审批记录：%d -> %d", pendingBefore, pendingAfter)
	}
	if atomic.LoadInt32(&env.execCnt) != 1 {
		t.Fatal("判定入参错误不应执行操作")
	}

	// ④ 批准后按完整参数重放：长命令不被截断。
	if _, err := env.srv.DecideApproval(approvalID, "approve", "admin"); err != nil {
		t.Fatalf("批准失败：%v", err)
	}
	mu.Lock()
	got := executed
	mu.Unlock()
	if got != longCmd {
		t.Fatalf("批准后执行的不是完整命令（长度 %d，期望 %d）", len(got), len(longCmd))
	}
}
