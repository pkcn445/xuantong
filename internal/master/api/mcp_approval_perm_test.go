package api

import (
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/pkg/perm"
)

// seedLimitedApprover 造一个「持有 mcp:op 与 host:op，但没有 file:op」的账号。
//
// 用于验证审批人复核的是该操作的**全部**权限点（PermKey + ExtraPerms），
// 而不是只看主权限点。
func seedLimitedApprover(t *testing.T, role, username string) {
	t.Helper()
	if err := model.CreateRole(&model.UserRoleDb{
		Rolename:    role,
		Permissions: perm.EncodePermissions([]string{perm.KeyMcpOp, perm.KeyHostOp}),
		Description: "测试用受限审批人",
	}); err != nil {
		t.Fatalf("造角色失败：%v", err)
	}
	if err := model.DB.Create(&model.UserInfoDb{
		Id: "uid-" + username, Username: username, Rolename: role,
		Password: crypto.AESEncrypt("Approver12345", apiSecureKey),
	}).Error; err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
}

// TestMcpApprovalDecideNeedsAllCombinedPerms 验证审批人缺少**附加**权限点时
// 不得批准：组合权限（host:op + file:op）必须全部成立，记录保持 pending。
func TestMcpApprovalDecideNeedsAllCombinedPerms(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)
	seedLimitedApprover(t, "approver_limited", "approver1")

	// host.file.upload 的权限点是 host:op + file:op。
	op, ok := h.Mcp.Catalog.Get("host.file.upload")
	if !ok {
		t.Fatal("注册表缺少 host.file.upload")
	}
	perms := op.RequiredPerms()
	if len(perms) != 2 {
		t.Fatalf("host.file.upload 的权限点应为 2 个，实际 %d（%v）", len(perms), perms)
	}

	a := &model.McpApproval{
		Id: "ap-combined", KeyId: "k1", BoundUsername: "operator1", OpId: "host.file.upload",
		ArgsJSON: `{"host_id":"h1"}`, Status: model.McpApprovalPending,
		RequestedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
	}
	if err := model.CreateMcpApproval(a); err != nil {
		t.Fatalf("创建审批失败：%v", err)
	}

	// approver1 有 mcp:op 与 host:op，但没有 file:op → 拒绝批准。
	code, msg, _ := callMCPHandler(t, h, "approver1", h.McpApprovalDecide,
		map[string]any{"id": a.Id, "decision": "approve"})
	if code != 403 {
		t.Fatalf("缺附加权限应返回 403，实际 %d（%s）", code, msg)
	}
	if !strings.Contains(msg, perm.KeyFileOp) {
		t.Fatalf("错误信息未列出缺失的权限点：%q", msg)
	}
	got, _ := model.GetMcpApproval(a.Id)
	if got.Status != model.McpApprovalPending {
		t.Fatalf("记录状态不应改变：%s", got.Status)
	}

	// admin 持有全部权限点 → 可批准。
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpApprovalDecide,
		map[string]any{"id": a.Id, "decision": "reject", "message": "测试拒绝"})
	if code != 200 {
		t.Fatalf("管理员处理失败：%d（%s）", code, msg)
	}
}
