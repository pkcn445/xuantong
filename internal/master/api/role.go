package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
	"xuantong/pkg/perm"
)

// 角色管理接口（/api/v1/role/*）。
//
// 角色是权限的载体：一条角色记录 = 一组权限点。用户只挂角色，不直接挂权限点。
// 内置角色（admin / operator / observer）的权限集由代码定义，不可修改与删除；
// 自定义角色可自由勾选权限点，但仍有用户引用时不能删除。

// roleInfo 是角色列表的返回结构。
type roleInfo struct {
	Rolename    string   `json:"rolename"`
	Description string   `json:"description"`
	Builtin     bool     `json:"builtin"`
	Permissions []string `json:"permissions"`
	UserCount   int64    `json:"user_count"`
}

// RoleList 列出全部角色及其权限集。
func (h *Handler) RoleList(c *gin.Context) {
	if !h.requirePerm(c, PermRoleManage) {
		return
	}
	roles, err := model.ListRoles()
	if err != nil {
		h.log(c.FullPath(), "查询角色错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	out := make([]roleInfo, 0, len(roles))
	for _, r := range roles {
		perms, _ := perm.DecodePermissions(r.Permissions)
		count, err := model.RoleUserCount(r.Rolename)
		if err != nil {
			h.log(c.FullPath(), "统计角色用户数错误！"+err.Error())
		}
		out = append(out, roleInfo{
			Rolename:    r.Rolename,
			Description: r.Description,
			Builtin:     r.Builtin,
			Permissions: perms,
			UserCount:   count,
		})
	}
	c.JSON(200, gin.H{"code": 200, "message": "查询成功!", "data": out})
}

// RolePermCatalog 返回权限点目录（按模块分组），供前端渲染权限矩阵。
func (h *Handler) RolePermCatalog(c *gin.Context) {
	if !h.requirePerm(c, PermRoleManage) {
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "查询成功!", "data": PermCatalog()})
}

// RoleAdd 新建自定义角色。
func (h *Handler) RoleAdd(c *gin.Context) {
	if !h.requirePerm(c, PermRoleManage) {
		return
	}
	var params struct {
		Rolename    string   `json:"rolename"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	c.ShouldBindJSON(&params)
	name := strings.TrimSpace(params.Rolename)
	if !validRoleName(name) {
		h.audit(c, model.AuditActionRoleAdd, "role", name, name,
			"新建角色 "+name, false, "参数错误！")
		failJSON(c, 400, "角色名不合法！")
		return
	}
	exist, err := model.FindRole(name)
	if err != nil {
		h.log(c.FullPath(), "查询角色错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if exist != nil {
		h.audit(c, model.AuditActionRoleAdd, "role", name, name,
			"新建角色 "+name, false, "角色名重复！")
		failJSON(c, 400, "角色名已存在！")
		return
	}
	perms, ok := h.checkPermissions(params.Permissions)
	if !ok {
		h.audit(c, model.AuditActionRoleAdd, "role", name, name,
			"新建角色 "+name, false, "权限点非法！")
		failJSON(c, 400, "权限点标识不存在！")
		return
	}
	role := model.UserRoleDb{
		Rolename:     name,
		Route:        "all",
		Permissions:  perm.EncodePermissions(perms),
		Builtin:      false,
		Description:  strings.TrimSpace(params.Description),
		UserRoleTime: time.Now().UnixMilli(),
	}
	if err := model.CreateRole(&role); err != nil {
		h.log(c.FullPath(), "新建角色错误！"+err.Error())
		h.audit(c, model.AuditActionRoleAdd, "role", name, name,
			"新建角色 "+name, false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	// 权限缓存失效：新角色立即可用。
	h.perms.invalidate("")
	h.audit(c, model.AuditActionRoleAdd, "role", name, name,
		"新建角色 "+name+"（权限点 "+strconv.Itoa(len(perms))+" 个）", true, "新建成功！")
	okJSON(c, "新建成功！")
}

// RoleModPerms 修改角色权限集与描述。
func (h *Handler) RoleModPerms(c *gin.Context) {
	if !h.requirePerm(c, PermRoleManage) {
		return
	}
	var params struct {
		Rolename    string   `json:"rolename"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	c.ShouldBindJSON(&params)
	name := strings.TrimSpace(params.Rolename)
	exist, err := model.FindRole(name)
	if err != nil {
		h.log(c.FullPath(), "查询角色错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if exist == nil {
		failJSON(c, 400, "角色不存在！")
		return
	}
	if exist.Builtin {
		// 内置角色的权限集由代码定义，改了就和代码对不上，也会让 admin 失去
		// 全量权限——不可修改。
		h.audit(c, model.AuditActionRoleMod, "role", name, name,
			"修改角色 "+name+" 的权限", false, "内置角色不可修改！")
		failJSON(c, 400, "内置角色不可修改！")
		return
	}
	perms, ok := h.checkPermissions(params.Permissions)
	if !ok {
		h.audit(c, model.AuditActionRoleMod, "role", name, name,
			"修改角色 "+name+" 的权限", false, "权限点非法！")
		failJSON(c, 400, "权限点标识不存在！")
		return
	}
	if err := model.UpdateRolePermissions(name, perm.EncodePermissions(perms),
		strings.TrimSpace(params.Description)); err != nil {
		h.log(c.FullPath(), "更新角色权限错误！"+err.Error())
		h.audit(c, model.AuditActionRoleMod, "role", name, name,
			"修改角色 "+name+" 的权限", false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	// 权限缓存失效：持有该角色的操作员下一次请求即按新权限判定。
	h.perms.invalidate(name)
	h.audit(c, model.AuditActionRoleMod, "role", name, name,
		"修改角色 "+name+" 的权限（权限点 "+strconv.Itoa(len(perms))+" 个）", true, "修改成功！")
	okJSON(c, "修改成功！")
}

// RoleDelete 删除自定义角色。
func (h *Handler) RoleDelete(c *gin.Context) {
	if !h.requirePerm(c, PermRoleManage) {
		return
	}
	var params struct {
		Rolename string `json:"rolename"`
	}
	c.ShouldBindJSON(&params)
	name := strings.TrimSpace(params.Rolename)
	exist, err := model.FindRole(name)
	if err != nil {
		h.log(c.FullPath(), "查询角色错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if exist == nil {
		failJSON(c, 400, "角色不存在！")
		return
	}
	if exist.Builtin {
		h.audit(c, model.AuditActionRoleDel, "role", name, name,
			"删除角色 "+name, false, "内置角色不可删除！")
		failJSON(c, 400, "内置角色不可删除！")
		return
	}
	count, err := model.RoleUserCount(name)
	if err != nil {
		h.log(c.FullPath(), "统计角色用户数错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if count > 0 {
		// 还有账号挂在该角色上：直接删掉会让这些账号的权限解析成空集，
		// 账号表面还在、实际什么都做不了。
		h.audit(c, model.AuditActionRoleDel, "role", name, name,
			"删除角色 "+name, false, "角色仍有用户引用！")
		failJSON(c, 400, "该角色仍有 "+strconv.FormatInt(count, 10)+" 个用户使用，请先调整这些用户的角色！")
		return
	}
	if err := model.DeleteRole(name); err != nil {
		h.log(c.FullPath(), "删除角色错误！"+err.Error())
		h.audit(c, model.AuditActionRoleDel, "role", name, name,
			"删除角色 "+name, false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	h.perms.invalidate(name)
	h.audit(c, model.AuditActionRoleDel, "role", name, name,
		"删除角色 "+name, true, "删除成功！")
	okJSON(c, "删除成功！")
}

// checkPermissions 校验权限点标识必须都在目录中，返回展开后的权限点集合。
func (h *Handler) checkPermissions(list []string) ([]string, bool) {
	for _, p := range list {
		if !perm.Has(strings.TrimSpace(p)) {
			return nil, false
		}
	}
	return perm.Expand(list), true
}

// validRoleName 校验角色名：非空、不含空白、长度受限。
func validRoleName(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	return !strings.ContainsAny(name, " \t\r\n\t\v\f")
}
