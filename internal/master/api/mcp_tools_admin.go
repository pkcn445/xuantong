package api

import (
	"context"

	"xuantong/internal/master/mcp"
	"xuantong/sdk/workersdk"
)

// adminMcpTools 返回用户与角色管理类 MCP 工具。
//
// 这两组是管理面单档权限（user:manage / role:manage），工具权限与控制台路由一一
// 对应。删除类工具走人工审批；新增/改名/改角色/重置口令是可逆或追加型操作，
// 直接执行并把一次性口令回给调用方（不写日志、不进审批记录）。
func (h *Handler) adminMcpTools() []*mcp.Op {
	roleName := strProp("角色名（内置 admin/operator/observer 或自定义角色）")
	return []*mcp.Op{
		{
			ID: "user.list", Title: "列出用户",
			Description: "返回全部用户（id、用户名、角色、创建时间）。口令密文不会出现在结果中。只读操作。",
			Category:    "用户管理", Risk: workersdk.RiskSafe, PermKey: PermUserManage,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				res, err := h.callInternal(caller, h.UserList, "/api/v1/user/list", nil, nil)
				if err != nil {
					return nil, err
				}
				return stripDataFields(res, "password"), nil
			},
		},
		{
			ID: "user.add", Title: "创建用户",
			Description: "创建账号并绑定角色。password 为空时随机生成 16 位初始口令，明文只在本次响应的 initial_password 字段出现一次。",
			Category:    "用户管理", Risk: workersdk.RiskNormal, PermKey: PermUserManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"username": strProp("新用户名"),
				"role":     roleName,
				"password": strProp("初始口令（可空，留空自动生成；需通过强度校验）"),
			}, "username", "role"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.UserAdd, "/api/v1/user/add", nil, map[string]interface{}{
					"username": argString(args, "username"),
					"role":     argString(args, "role"),
					"password": argString(args, "password"),
				})
			},
		},
		{
			ID: "user.rename", Title: "修改用户名",
			Description: "修改用户名；该账号已有的控制台会话立即失效，之后用新用户名登录。",
			Category:    "用户管理", Risk: workersdk.RiskNormal, PermKey: PermUserManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"username": strProp("当前用户名"),
				"newname":  strProp("新用户名"),
			}, "username", "newname"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.UserModName, "/api/v1/user/modusername", nil, map[string]interface{}{
					"username": argString(args, "username"),
					"newname":  argString(args, "newname"),
				})
			},
		},
		{
			ID: "user.role.set", Title: "修改用户角色",
			Description: "把账号改挂到另一个已存在的角色；权限按账号当前角色实时解析，下一次请求即生效，无需重新登录。",
			Category:    "用户管理", Risk: workersdk.RiskNormal, PermKey: PermUserManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"username": strProp("用户名"),
				"newrole":  roleName,
			}, "username", "newrole"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.UserModRole, "/api/v1/user/modrole", nil, map[string]interface{}{
					"username": argString(args, "username"),
					"newrole":  argString(args, "newrole"),
				})
			},
		},
		{
			ID: "user.password.reset", Title: "重置用户口令",
			Description: "重置指定账号的口令（不能重置自己）。password 为空时随机生成 16 位口令，明文只在本次响应的 initial_password 字段出现一次；重置后该账号已有会话立即失效。",
			Category:    "用户管理", Risk: workersdk.RiskNormal, PermKey: PermUserManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"user_id":  strProp("用户 id（user.list 的 id）"),
				"password": strProp("新口令（可空，留空自动生成；需通过强度校验）"),
			}, "user_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.UserResetPwd, "/api/v1/user/reset", nil, map[string]interface{}{
					"id":       argString(args, "user_id"),
					"password": argString(args, "password"),
				})
			},
		},
		{
			ID: "user.delete", Title: "删除用户",
			Description: "删除账号（不能删除自己）；该账号的控制台会话与名下 MCP key 立即失效。不可恢复，MCP 调用需人工审批。",
			Category:    "用户管理", Risk: workersdk.RiskDangerous, PermKey: PermUserManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"user_id": strProp("用户 id（user.list 的 id）"),
			}, "user_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.UserDel, "/api/v1/user/deluser", nil, map[string]interface{}{
					"id": argString(args, "user_id"),
				})
			},
		},
		{
			ID: "user.loginlog", Title: "查询登录日志",
			Description: "返回全部登录日志（时间、用户名、来源 IP、结果），按时间倒序；结果多时用 offset/limit 翻页。只读操作。",
			Category:    "用户管理", Risk: workersdk.RiskSafe, PermKey: PermUserManage,
			Params: paramSchema(withPaging(map[string]workersdk.CapabilityParamProperty{})),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				res, err := h.callInternal(caller, h.LoginLog, "/api/v1/user/loginlog", nil, nil)
				if err != nil {
					return nil, err
				}
				return paginateWithDefault(res, args, 100), nil
			},
		},
		{
			ID: "user.role.options", Title: "列出可选角色",
			Description: "返回角色名、描述与是否内置，供创建/改角色时选择。只读操作。",
			Category:    "用户管理", Risk: workersdk.RiskSafe, PermKey: PermUserManage,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.UserRoles, "/api/v1/user/roles", nil, nil)
			},
		},
		{
			ID: "role.list", Title: "列出角色",
			Description: "返回全部角色及其权限点集合、内置标记与引用用户数。只读操作。",
			Category:    "角色管理", Risk: workersdk.RiskSafe, PermKey: PermRoleManage,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.RoleList, "/api/v1/role/list", nil, nil)
			},
		},
		{
			ID: "role.add", Title: "新建角色",
			Description: "新建自定义角色并设置权限点；权限点标识取自 role.perm.catalog，全部必须存在。",
			Category:    "角色管理", Risk: workersdk.RiskNormal, PermKey: PermRoleManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"rolename":    strProp("角色名（不含空白，≤32 字符）"),
				"description": strProp("角色说明（可空）"),
				"permissions": {Type: "array", Description: "权限点标识数组（可空，如 [\"host:view\",\"host:op\"]）"},
			}, "rolename"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.RoleAdd, "/api/v1/role/add", nil, map[string]interface{}{
					"rolename":    argString(args, "rolename"),
					"description": argString(args, "description"),
					"permissions": argStringSlice(args, "permissions"),
				})
			},
		},
		{
			ID: "role.perms.set", Title: "修改角色权限",
			Description: "整体替换自定义角色的权限点集合与说明（内置角色不可修改）。permissions 是完整清单，传空数组表示清空权限。",
			Category:    "角色管理", Risk: workersdk.RiskNormal, PermKey: PermRoleManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"rolename":    strProp("角色名"),
				"description": strProp("角色说明（可空）"),
				"permissions": {Type: "array", Description: "完整的权限点标识数组"},
			}, "rolename", "permissions"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.RoleModPerms, "/api/v1/role/modperms", nil, map[string]interface{}{
					"rolename":    argString(args, "rolename"),
					"description": argString(args, "description"),
					"permissions": argStringSlice(args, "permissions"),
				})
			},
		},
		{
			ID: "role.delete", Title: "删除角色",
			Description: "删除自定义角色；仍有用户引用时会被拒绝，内置角色不可删除。不可恢复，MCP 调用需人工审批。",
			Category:    "角色管理", Risk: workersdk.RiskDangerous, PermKey: PermRoleManage,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"rolename": strProp("角色名"),
			}, "rolename"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.RoleDelete, "/api/v1/role/del", nil, map[string]interface{}{
					"rolename": argString(args, "rolename"),
				})
			},
		},
		{
			ID: "role.perm.catalog", Title: "查询权限点目录",
			Description: "返回按模块分组的全部权限点（23 个、10 个模块），新建/修改角色时按此选择标识。只读操作。",
			Category:    "角色管理", Risk: workersdk.RiskSafe, PermKey: PermRoleManage,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.RolePermCatalog, "/api/v1/role/perms", nil, nil)
			},
		},
	}
}
