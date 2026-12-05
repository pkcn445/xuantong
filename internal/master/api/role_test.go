package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
	"xuantong/pkg/perm"
)

// roleResp 是角色接口的通用响应结构。
type roleResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    []struct {
		Rolename    string   `json:"rolename"`
		Description string   `json:"description"`
		Builtin     bool     `json:"builtin"`
		Permissions []string `json:"permissions"`
		UserCount   int64    `json:"user_count"`
	} `json:"data"`
}

// callRole 以指定操作员身份调用角色接口。
func callRole(t *testing.T, h *Handler, user, path string, body any) roleResp {
	t.Helper()
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", path, bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", user)
	c.Set("role", user)
	switch path {
	case "/api/v1/role/list":
		h.RoleList(c)
	case "/api/v1/role/add":
		h.RoleAdd(c)
	case "/api/v1/role/modperms":
		h.RoleModPerms(c)
	case "/api/v1/role/del":
		h.RoleDelete(c)
	case "/api/v1/role/perms":
		h.RolePermCatalog(c)
	default:
		t.Fatalf("未知角色接口：%s", path)
	}
	var resp roleResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp
}

// TestRoleLifecycle 覆盖角色的新建、列举、改权限与删除。
func TestRoleLifecycle(t *testing.T) {
	h := setupAPITest(t)

	// 新建自定义角色。
	resp := callRole(t, h, "admin", "/api/v1/role/add", map[string]any{
		"rolename": "auditor", "description": "只读审计",
		"permissions": []string{perm.KeyHostView},
	})
	if resp.Code != 200 {
		t.Fatalf("新建角色应成功：code=%d msg=%s", resp.Code, resp.Message)
	}

	// 列举：能看到新角色及其权限点。
	list := callRole(t, h, "admin", "/api/v1/role/list", nil)
	if list.Code != 200 {
		t.Fatalf("角色列表应成功：code=%d", list.Code)
	}
	var found bool
	for _, r := range list.Data {
		if r.Rolename != "auditor" {
			continue
		}
		found = true
		if r.Builtin {
			t.Fatal("自定义角色不应标记为内置")
		}
		if len(r.Permissions) != 1 || r.Permissions[0] != perm.KeyHostView {
			t.Fatalf("角色权限集异常：%v", r.Permissions)
		}
	}
	if !found {
		t.Fatal("角色列表里没有新角色")
	}

	// 改权限：权限变更即时生效。
	resp = callRole(t, h, "admin", "/api/v1/role/modperms", map[string]any{
		"rolename": "auditor", "description": "只读审计",
		"permissions": []string{perm.KeyHostView, perm.KeyHostOp},
	})
	if resp.Code != 200 {
		t.Fatalf("改权限应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	role, _ := model.FindRole("auditor")
	if role == nil {
		t.Fatal("角色不存在")
	}
	keys, ok := perm.DecodePermissions(role.Permissions)
	if !ok || len(keys) != 2 {
		t.Fatalf("改权限后权限集异常：%v", keys)
	}

	// 删除：无人引用时可删。
	resp = callRole(t, h, "admin", "/api/v1/role/del", map[string]any{"rolename": "auditor"})
	if resp.Code != 200 {
		t.Fatalf("删除角色应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	if r, _ := model.FindRole("auditor"); r != nil {
		t.Fatal("角色未删除")
	}
}

// TestRoleRejectsUnknownPermission 断言权限点标识必须存在于目录中。
func TestRoleRejectsUnknownPermission(t *testing.T) {
	h := setupAPITest(t)

	resp := callRole(t, h, "admin", "/api/v1/role/add", map[string]any{
		"rolename": "broken", "permissions": []string{"host:super"},
	})
	if resp.Code != 400 {
		t.Fatalf("未知权限点应被拒绝：code=%d msg=%s", resp.Code, resp.Message)
	}
	role, _ := model.FindRole("broken")
	if role != nil {
		t.Fatal("非法权限点的角色不应落库")
	}
}

// TestBuiltinRoleIsImmutable 断言内置角色不可修改、不可删除。
func TestBuiltinRoleIsImmutable(t *testing.T) {
	h := setupAPITest(t)

	resp := callRole(t, h, "admin", "/api/v1/role/modperms", map[string]any{
		"rolename": "admin", "permissions": []string{perm.KeyHostView},
	})
	if resp.Code != 400 {
		t.Fatalf("内置角色不应可改：code=%d msg=%s", resp.Code, resp.Message)
	}
	resp = callRole(t, h, "admin", "/api/v1/role/del", map[string]any{"rolename": "admin"})
	if resp.Code != 400 {
		t.Fatalf("内置角色不应可删：code=%d msg=%s", resp.Code, resp.Message)
	}
	role, _ := model.FindRole("admin")
	if role == nil || len(role.Permissions) == 0 {
		t.Fatal("内置管理员角色被破坏")
	}
}

// TestRoleInUseCannotBeDeleted 断言仍有用户引用的角色不能删除。
func TestRoleInUseCannotBeDeleted(t *testing.T) {
	h := setupAPITest(t)

	resp := callRole(t, h, "admin", "/api/v1/role/add", map[string]any{
		"rolename": "auditor", "permissions": []string{perm.KeyHostView},
	})
	if resp.Code != 200 {
		t.Fatalf("新建角色应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	// 把一个账号挂到该角色上。
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "operator1").
		Update("rolename", "auditor").Error; err != nil {
		t.Fatalf("调整账号角色失败：%v", err)
	}

	resp = callRole(t, h, "admin", "/api/v1/role/del", map[string]any{"rolename": "auditor"})
	if resp.Code != 400 {
		t.Fatalf("在用角色不应可删：code=%d msg=%s", resp.Code, resp.Message)
	}
	role, _ := model.FindRole("auditor")
	if role == nil {
		t.Fatal("在用角色不应被删除")
	}
}

// TestRoleEndpointsRequireRoleManage 断言角色接口要角色管理权限。
func TestRoleEndpointsRequireRoleManage(t *testing.T) {
	h := setupAPITest(t)

	resp := callRole(t, h, "operator1", "/api/v1/role/list", nil)
	if resp.Code != 403 {
		t.Fatalf("无角色管理权限应返回 403：code=%d msg=%s", resp.Code, resp.Message)
	}
}

// TestRoleAuditTrail 断言角色增删改写入执行日志。
func TestRoleAuditTrail(t *testing.T) {
	h := setupAPITest(t)

	callRole(t, h, "admin", "/api/v1/role/add", map[string]any{
		"rolename": "auditor", "permissions": []string{perm.KeyHostView},
	})
	callRole(t, h, "admin", "/api/v1/role/modperms", map[string]any{
		"rolename": "auditor", "permissions": []string{perm.KeyHostView, perm.KeyHostOp},
	})
	callRole(t, h, "admin", "/api/v1/role/del", map[string]any{"rolename": "auditor"})

	for _, action := range []string{
		model.AuditActionRoleAdd, model.AuditActionRoleMod, model.AuditActionRoleDel,
	} {
		var logs []model.UserOptLog
		if err := model.DB.Where("action=?", action).Find(&logs).Error; err != nil {
			t.Fatalf("读审计日志失败：%v", err)
		}
		if len(logs) == 0 {
			t.Fatalf("动作 %s 没有写审计", action)
		}
		if logs[len(logs)-1].Result != "true" {
			t.Fatalf("动作 %s 的审计结果应为成功", action)
		}
	}
}

// TestPermissionTakesEffectImmediately 断言改角色后目标用户的既有令牌
// 在下一次请求即按新权限判定，无需重新登录。
func TestPermissionTakesEffectImmediately(t *testing.T) {
	h := setupAPITest(t)

	// operator1 起初是操作员：能下发命令。
	if !h.hasPermFor("operator1", perm.KeyHostOp) {
		t.Fatal("操作员应持有 host:op")
	}
	// 换成观察者：立即失去 host:op。
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "operator1").
		Update("rolename", perm.RoleObserver).Error; err != nil {
		t.Fatalf("调整账号角色失败：%v", err)
	}
	if h.hasPermFor("operator1", perm.KeyHostOp) {
		t.Fatal("改为观察者后不应再持有 host:op")
	}
	// 换回操作员：立即恢复。
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "operator1").
		Update("rolename", perm.RoleOperator).Error; err != nil {
		t.Fatalf("调整账号角色失败：%v", err)
	}
	if !h.hasPermFor("operator1", perm.KeyHostOp) {
		t.Fatal("换回操作员后应恢复 host:op")
	}
}

// TestCustomRoleClosedLoop 断言自定义角色（只读主机）能正常生效：
// 账号只能看主机，下发命令被拒。
func TestCustomRoleClosedLoop(t *testing.T) {
	h := setupAPITest(t)

	resp := callRole(t, h, "admin", "/api/v1/role/add", map[string]any{
		"rolename": "readonly", "permissions": []string{perm.KeyHostView},
	})
	if resp.Code != 200 {
		t.Fatalf("新建角色应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "operator1").
		Update("rolename", "readonly").Error; err != nil {
		t.Fatalf("调整账号角色失败：%v", err)
	}

	// 只读角色：能看主机，不能下发命令。
	if !h.hasPermFor("operator1", perm.KeyHostView) {
		t.Fatal("只读角色应持有 host:view")
	}
	if h.hasPermFor("operator1", perm.KeyHostOp) {
		t.Fatal("只读角色不应持有 host:op")
	}
	// 权限点清单按目录顺序返回。
	keys := h.permKeysOf("operator1")
	if len(keys) != 1 || keys[0] != perm.KeyHostView {
		t.Fatalf("只读角色的权限点清单异常：%v", keys)
	}
}
