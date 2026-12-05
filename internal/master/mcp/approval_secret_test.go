package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

// secretOpRecorder 记录危险测试操作执行时实际收到的参数。
type secretOpRecorder struct {
	mu   sync.Mutex
	args Args
	cnt  int32
}

func (r *secretOpRecorder) record(args Args) {
	atomic.AddInt32(&r.cnt, 1)
	cp := make(Args, len(args))
	for k, v := range args {
		cp[k] = v
	}
	r.mu.Lock()
	r.args = cp
	r.mu.Unlock()
}

func (r *secretOpRecorder) last() Args {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.args
}

func (r *secretOpRecorder) calls() int32 { return atomic.LoadInt32(&r.cnt) }

// registerSecretOp 注册一个危险写凭据操作，参数 secret 属于凭证类（审批表掩码）。
func registerSecretOp(t *testing.T, env *testEnv) *secretOpRecorder {
	t.Helper()
	rec := &secretOpRecorder{}
	err := env.srv.Catalog.Register(&Op{
		ID: "file.cred.put_test", Title: "保存凭据（测试）", Description: "测试用危险写凭据操作",
		Category: "测试", Risk: workersdk.RiskDangerous, PermKey: "host:op",
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"username": {Type: "string", Description: "用户名"},
				"secret":   {Type: "string", Description: "凭据材料"},
				"remark":   {Type: "string", Description: "备注"},
			},
			Required: []string{"username", "secret"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			rec.record(args)
			return map[string]interface{}{"id": "cred-test-1"}, nil
		},
	})
	if err != nil {
		t.Fatalf("注册测试操作失败：%v", err)
	}
	return rec
}

// callSecretOp 调用危险操作并返回 approval_id。
func callSecretOp(t *testing.T, env *testEnv, secret string) string {
	t.Helper()
	_, out := postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"file.cred.put_test","arguments":{"username":"lab-user","secret":"`+secret+`","remark":"测试"}}}`)
	res, _ := out["result"].(map[string]interface{})
	content, _ := res["content"].([]interface{})
	if len(content) == 0 {
		t.Fatalf("工具调用没有返回内容：%+v", out)
	}
	text, _ := content[0].(map[string]interface{})["text"].(string)
	const marker = "approval_id="
	i := strings.Index(text, marker)
	if i < 0 {
		t.Fatalf("危险操作未返回 approval_id：%s", text)
	}
	id := text[i+len(marker):]
	if j := strings.IndexAny(id, "，,。 "); j > 0 {
		id = id[:j]
	}
	return id
}

// pendingExecCount 返回内存里待执行参数的条数。
func pendingExecCount(s *Server) int {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	return len(s.pendingExec)
}

// TestMcpApprovalSecretReplayedFromMemory 断言批准后按内存里的真实值执行，
// 而审批表（args / args_exec）里仍然只有掩码占位符。
func TestMcpApprovalSecretReplayedFromMemory(t *testing.T) {
	env := setupMCPTest(t)
	rec := registerSecretOp(t, env)

	id := callSecretOp(t, env, "S3cret!lab")
	a, err := model.GetMcpApproval(id)
	if err != nil {
		t.Fatalf("读取审批记录失败：%v", err)
	}
	if strings.Contains(a.ArgsJSON, "S3cret!lab") || strings.Contains(a.ArgsExecJSON, "S3cret!lab") {
		t.Fatalf("审批表里出现明文：args=%s args_exec=%s", a.ArgsJSON, a.ArgsExecJSON)
	}
	var execArgs map[string]interface{}
	if err := json.Unmarshal([]byte(a.ArgsExecJSON), &execArgs); err != nil {
		t.Fatalf("args_exec 不是合法 JSON：%v", err)
	}
	if execArgs["secret"] != maskedArgPlaceholder {
		t.Fatalf("args_exec 里的 secret 应为掩码，实际 %v", execArgs["secret"])
	}
	if pendingExecCount(env.srv) != 1 {
		t.Fatalf("待执行参数应有一条，实际 %d", pendingExecCount(env.srv))
	}

	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err != nil {
		t.Fatalf("批准失败：%v", err)
	}
	if rec.calls() != 1 {
		t.Fatalf("批准后应执行一次，实际 %d", rec.calls())
	}
	if got := rec.last()["secret"]; got != "S3cret!lab" {
		t.Fatalf("执行时 secret=%v，期望真实值", got)
	}
	if got := rec.last()["username"]; got != "lab-user" {
		t.Fatalf("执行时 username=%v", got)
	}
	if pendingExecCount(env.srv) != 0 {
		t.Fatalf("执行后内存参数应清空，实际 %d", pendingExecCount(env.srv))
	}
}

// TestMcpApprovalSecretLostFailsClosed 冒烟模拟 master 重启：内存参数丢失时
// 批准必须失败且不执行，绝不能用占位符顶替。
func TestMcpApprovalSecretLostFailsClosed(t *testing.T) {
	env := setupMCPTest(t)
	rec := registerSecretOp(t, env)

	id := callSecretOp(t, env, "S3cret!lab")
	env.srv.dropPendingExec(id) // 进程重启后内存为空
	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err == nil || !strings.Contains(err.Error(), "丢失") {
		t.Fatalf("内存参数丢失时应 fail-closed，实际 err=%v", err)
	}
	if rec.calls() != 0 {
		t.Fatalf("fail-closed 后不应执行，实际 %d", rec.calls())
	}
	a, err := model.GetMcpApproval(id)
	if err != nil {
		t.Fatalf("读取审批记录失败：%v", err)
	}
	if a.Status != model.McpApprovalApproved || !strings.Contains(a.Message, "丢失") {
		t.Fatalf("审批记录应记录失败原因：status=%s message=%s", a.Status, a.Message)
	}
}

// TestMcpApprovalRejectDropsSecret 断言拒绝会清掉内存里的真实参数。
func TestMcpApprovalRejectDropsSecret(t *testing.T) {
	env := setupMCPTest(t)
	registerSecretOp(t, env)

	id := callSecretOp(t, env, "S3cret!lab")
	if pendingExecCount(env.srv) != 1 {
		t.Fatalf("待执行参数应有一条，实际 %d", pendingExecCount(env.srv))
	}
	if _, err := env.srv.DecideApproval(id, "reject", "admin"); err != nil {
		t.Fatalf("拒绝失败：%v", err)
	}
	if pendingExecCount(env.srv) != 0 {
		t.Fatalf("拒绝后内存参数应清空，实际 %d", pendingExecCount(env.srv))
	}
}

// TestMcpApprovalExpireDropsSecret 断言过期会清掉内存里的真实参数。
func TestMcpApprovalExpireDropsSecret(t *testing.T) {
	env := setupMCPTest(t)
	registerSecretOp(t, env)

	id := callSecretOp(t, env, "S3cret!lab")
	a, err := model.GetMcpApproval(id)
	if err != nil {
		t.Fatalf("读取审批记录失败：%v", err)
	}
	a.ExpiresAt = env.srv.now().Add(-time.Second).Unix()
	if err := model.DB.Model(&model.McpApproval{}).Where("id=?", id).Update("expires_at", a.ExpiresAt).Error; err != nil {
		t.Fatalf("改写过期时间失败：%v", err)
	}
	if _, err := env.srv.DecideApproval(id, "approve", "admin"); err == nil {
		t.Fatal("过期审批不应能批准")
	}
	if pendingExecCount(env.srv) != 0 {
		t.Fatalf("过期后内存参数应清空，实际 %d", pendingExecCount(env.srv))
	}
}
