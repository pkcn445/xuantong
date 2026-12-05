package api

import (
	"fmt"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
	"xuantong/pkg/perm"
)

// 权限判定在本文件集中实现：
//   - 路由声明：控制台注册路由时声明所需权限点（DeclarePerm），启动期自检
//   - 运行时判定：按操作员当前角色实时解析权限点集合，中间件与 handler 共用
//
// 权限点的定义在 pkg/perm（代码事实），角色的权限集落在 master.db 的
// userrole 表；权限变更在下一个请求即生效，不要求操作员重新登录。

// 权限点常量。路由声明处（internal/master/console.go）按这些标识声明需求。
const (
	PermDashboardView = perm.KeyDashboardView

	PermWorkerView   = perm.KeyWorkerView
	PermWorkerOp     = perm.KeyWorkerOp
	PermWorkerDanger = perm.KeyWorkerDanger

	PermHostView   = perm.KeyHostView
	PermHostOp     = perm.KeyHostOp
	PermHostDanger = perm.KeyHostDanger

	PermImplantView   = perm.KeyImplantView
	PermImplantOp     = perm.KeyImplantOp
	PermImplantDanger = perm.KeyImplantDanger

	PermFileView   = perm.KeyFileView
	PermFileOp     = perm.KeyFileOp
	PermFileDanger = perm.KeyFileDanger

	PermProxyView   = perm.KeyProxyView
	PermProxyOp     = perm.KeyProxyOp
	PermProxyDanger = perm.KeyProxyDanger

	PermLogView   = perm.KeyLogView
	PermLogDanger = perm.KeyLogDanger

	PermMcpView   = perm.KeyMcpView
	PermMcpOp     = perm.KeyMcpOp
	PermMcpDanger = perm.KeyMcpDanger

	PermUserManage = perm.KeyUserManage
	PermRoleManage = perm.KeyRoleManage
)

// permRules 记录「路由完整路径 -> 所需权限点」。
//
// 由控制台在注册路由时声明，启动期由 AuditPermRoutes 自检：每条受保护路由
// 都必须声明权限点，且声明的权限点必须存在于权限点目录中。
var permRules = map[string]string{}

// DeclarePerm 声明某条路由所需的权限点。
func DeclarePerm(fullPath, key string) {
	permRules[fullPath] = key
}

// exemptPermPaths 是不声明权限点的路由：登录、登录验证码、当前用户信息、注销与
// 自助改密。它们只要求"已登录"（登录与登录验证码本身除外）。
var exemptPermPaths = map[string]bool{
	"/api/v1/login":         true,
	"/api/v1/login/captcha": true,
	"/api/v1/version":       true,
	"/api/v1/user/info":     true,
	"/api/v1/user/logout":   true,
	"/api/v1/user/modpwd":   true,
}

// AuditPermRoutes 是启动期自检：受保护路由必须有权限声明，且声明的权限点必须
// 存在于目录中。不满足时返回可读原因，由 master 拒绝启动。
func AuditPermRoutes(routes gin.RoutesInfo) error {
	for _, r := range routes {
		if !strings.HasPrefix(r.Path, "/api/v1/") {
			continue
		}
		if exemptPermPaths[r.Path] {
			continue
		}
		key, ok := permRules[r.Path]
		if !ok {
			return fmt.Errorf("路由 %s %s 未声明权限点", r.Method, r.Path)
		}
		if !perm.Has(key) {
			return fmt.Errorf("路由 %s %s 声明了权限点目录中不存在的标识 %q", r.Method, r.Path, key)
		}
	}
	for path, key := range permRules {
		if !perm.Has(key) {
			return fmt.Errorf("路由 %s 声明了权限点目录中不存在的标识 %q", path, key)
		}
	}
	return nil
}

// permResolver 缓存「角色名 -> 权限点集合」。
//
// 缓存只为省掉重复的 JSON 解析；角色记录变更时显式失效，因此权限的生效时机
// 仍是"该操作员的下一次请求"。
type permResolver struct {
	mu    sync.RWMutex
	roles map[string]map[string]bool
}

func newPermResolver() *permResolver {
	return &permResolver{roles: map[string]map[string]bool{}}
}

// invalidate 让角色的权限缓存失效；rolename 为空时清空全部缓存。
func (r *permResolver) invalidate(rolename string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rolename == "" {
		r.roles = map[string]map[string]bool{}
		return
	}
	delete(r.roles, rolename)
}

// rolePerms 返回角色的权限点集合。
//
// 角色记录缺失或权限集不可解析时返回空集合（fail-closed），并记系统日志——
// 解析失败绝不回落成高权限角色。
func (r *permResolver) rolePerms(rolename string, logf func(path, msg string)) map[string]bool {
	if rolename == "" {
		return map[string]bool{}
	}
	r.mu.RLock()
	set, ok := r.roles[rolename]
	r.mu.RUnlock()
	if ok {
		return set
	}

	set = map[string]bool{}
	role, err := model.FindRole(rolename)
	switch {
	case err != nil:
		logSys(logf, "查询角色失败，权限按最小权限处理："+err.Error())
	case role == nil:
		logSys(logf, "角色记录不存在，权限按最小权限处理："+rolename)
	default:
		keys, ok := perm.DecodePermissions(role.Permissions)
		if !ok {
			logSys(logf, "角色权限集不可解析，权限按最小权限处理："+rolename)
		}
		for _, k := range keys {
			set[k] = true
		}
	}

	r.mu.Lock()
	if r.roles == nil {
		r.roles = map[string]map[string]bool{}
	}
	r.roles[rolename] = set
	r.mu.Unlock()
	return set
}

// logSys 写系统日志；logf 为空时静默跳过（测试场景）。
func logSys(logf func(path, msg string), msg string) {
	if logf == nil {
		return
	}
	logf("master.log", msg)
}

// permContextKey 是把权限点集合缓存进 gin 上下文的键。
const permContextKey = "perm_set"

// permissionsOf 返回指定账号当前的权限点集合。
//
// 账号的角色归属每次都实时查库（角色被改后立即生效），角色的权限集走进程内缓存。
func (h *Handler) permissionsOf(username string) map[string]bool {
	role, ok := h.roleOf(username)
	if !ok {
		return map[string]bool{}
	}
	return h.perms.rolePerms(role, h.log)
}

// roleOf 返回账号当前的角色名。账号不存在时返回 ("", false)。
func (h *Handler) roleOf(username string) (string, bool) {
	if username == "" || username == "未知用户" {
		return "", false
	}
	user, err := model.FindUser(username)
	if err != nil {
		logSys(h.log, "查询操作员角色失败："+err.Error())
		return "", false
	}
	if user == nil {
		return "", false
	}
	return user.Rolename, true
}

// permsOf 返回当前请求操作员的权限点集合（按请求缓存，避免同一请求内重复查库）。
func (h *Handler) permsOf(c *gin.Context) map[string]bool {
	if v, ok := c.Get(permContextKey); ok {
		if set, ok := v.(map[string]bool); ok {
			return set
		}
	}
	set := h.permissionsOf(h.currentUser(c))
	c.Set(permContextKey, set)
	return set
}

// hasPerm 判断当前操作员是否具备指定权限点。
func (h *Handler) hasPerm(c *gin.Context, key string) bool {
	if key == "" {
		return true
	}
	return h.permsOf(c)[key]
}

// missingPerms 返回当前操作员缺少的权限点（空切片表示全部具备）。
//
// 与 mcp.Caller.CanAll 同语义：组合权限点必须全部成立，缺哪个点就报哪个点。
func (h *Handler) missingPerms(c *gin.Context, keys []string) []string {
	set := h.permsOf(c)
	var missing []string
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if !set[key] {
			missing = append(missing, key)
		}
	}
	return missing
}

// hasPermFor 判断指定账号是否具备权限点（不依赖请求上下文）。
func (h *Handler) hasPermFor(username, key string) bool {
	if key == "" {
		return true
	}
	return h.permissionsOf(username)[key]
}

// requirePerm 校验权限点，不通过时已写 403 响应并返回 false。
func (h *Handler) requirePerm(c *gin.Context, key string) bool {
	if h.hasPerm(c, key) {
		return true
	}
	c.JSON(200, gin.H{"code": 403, "message": "权限不足"})
	return false
}

// permKeysOf 返回指定账号的权限点清单（按权限点目录顺序）。
func (h *Handler) permKeysOf(username string) []string {
	set := h.permissionsOf(username)
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return perm.OrderKeys(keys)
}

// permKeysOfRequest 返回当前请求操作员的权限点清单。
func (h *Handler) permKeysOfRequest(c *gin.Context) []string {
	set := h.permsOf(c)
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return perm.OrderKeys(keys)
}

// PermGuard 返回权限中间件：调用方缺少所需权限点时以 403 业务码拒绝
// （HTTP 状态码仍是 200，与既有接口风格一致；未认证请求由鉴权中间件返回 401）。
//
// 中间件必须挂在鉴权中间件之后。
func (h *Handler) PermGuard(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.hasPerm(c, key) {
			c.JSON(200, gin.H{"code": 403, "message": "权限不足"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// PermCatalog 返回权限点目录（按模块分组），供前端渲染权限矩阵。
func PermCatalog() []perm.Module {
	return perm.Catalog()
}
