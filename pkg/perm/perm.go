// Package perm 定义 master 控制台的权限点目录与内置角色定义。
//
// 权限点以「模块:档位」标识：模块对应控制台的业务域，档位表示风险级别。
// 档位取值：
//   - view   查看：只读���径
//   - op     操作：常规可逆的业务动作
//   - danger 危险操作：不可逆或影响面大的动作
//   - manage 管理：用户与角色等管理面能力
//
// 本包不依赖数据库：权限点目录是代码事实，内置角色的权限集也在这里写死，
// 由 pkg/model 在启动时落库。运行时的权限解析在 internal/master/api/perm.go。
package perm

import (
	"encoding/json"
	"sort"
	"strings"
)

// 权限档位。
const (
	TierView   = "view"
	TierOp     = "op"
	TierDanger = "danger"
	TierManage = "manage"
)

// 权限点常量。权限点即最小授权单位，路由与 handler 都按这些标识声明需求。
const (
	KeyDashboardView = "dashboard:view"

	KeyWorkerView   = "worker:view"
	KeyWorkerOp     = "worker:op"
	KeyWorkerDanger = "worker:danger"

	KeyHostView   = "host:view"
	KeyHostOp     = "host:op"
	KeyHostDanger = "host:danger"

	KeyImplantView   = "implant:view"
	KeyImplantOp     = "implant:op"
	KeyImplantDanger = "implant:danger"

	KeyFileView   = "file:view"
	KeyFileOp     = "file:op"
	KeyFileDanger = "file:danger"

	KeyProxyView   = "proxy:view"
	KeyProxyOp     = "proxy:op"
	KeyProxyDanger = "proxy:danger"

	KeyLogView   = "log:view"
	KeyLogDanger = "log:danger"

	KeyMcpView   = "mcp:view"
	KeyMcpOp     = "mcp:op"
	KeyMcpDanger = "mcp:danger"

	KeyUserManage = "user:manage"
	KeyRoleManage = "role:manage"
)

// All 是「全量权限」的通配标识，仅内置 admin 角色使用。
const All = "*"

// Point 是一个权限点的元数据。
type Point struct {
	Key    string `json:"key"`    // 权限点标识，模块:档位
	Name   string `json:"name"`   // 中文名
	Tier   string `json:"tier"`   // 档位
	Module string `json:"module"` // 所属模块标识
}

// Module 是一个业务模块及其权限点集合。
type Module struct {
	Key    string  `json:"key"`    // 模块标识
	Name   string  `json:"name"`   // 模块中文名
	Points []Point `json:"points"` // 该模块下的权限点
}

// catalog 是权限点目录的事实来源，顺序即前端展示顺序。
var catalog = []Module{
	{
		Key:  "dashboard",
		Name: "仪表盘",
		Points: []Point{
			{KeyDashboardView, "查看仪表盘", TierView, "dashboard"},
		},
	},
	{
		Key:  "worker",
		Name: "节点管理",
		Points: []Point{
			{KeyWorkerView, "查看节点与平台配置", TierView, "worker"},
			{KeyWorkerOp, "修改平台配置（服务器地址、云函数）", TierOp, "worker"},
			{KeyWorkerDanger, "添加与移除节点、监听器节点控制台命令", TierDanger, "worker"},
		},
	},
	{
		Key:  "host",
		Name: "主机管理",
		Points: []Point{
			{KeyHostView, "查看主机、进程与任务日志", TierView, "host"},
			{KeyHostOp, "主机常规操作（命令、文件、终端、插件）", TierOp, "host"},
			{KeyHostDanger, "主机危险操作（终止进程、注入、清理日志、移除主机）", TierDanger, "host"},
		},
	},
	{
		Key:  "implant",
		Name: "后门生成器",
		Points: []Point{
			{KeyImplantView, "查看生成器与后门产物", TierView, "implant"},
			{KeyImplantOp, "生成常规载荷", TierOp, "implant"},
			{KeyImplantDanger, "生成敏感载荷（shellcode / stager / linux loader）", TierDanger, "implant"},
		},
	},
	{
		Key:  "file",
		Name: "文件管理",
		Points: []Point{
			{KeyFileView, "查看文件与元数据", TierView, "file"},
			{KeyFileOp, "文件收发与直传凭证申请", TierOp, "file"},
			{KeyFileDanger, "删除文件元数据与后门产物", TierDanger, "file"},
		},
	},
	{
		Key:  "proxy",
		Name: "代理管理",
		Points: []Point{
			{KeyProxyView, "查看端口转发", TierView, "proxy"},
			{KeyProxyOp, "转发备注与关闭", TierOp, "proxy"},
			{KeyProxyDanger, "创建、移除与重新下发转发", TierDanger, "proxy"},
		},
	},
	{
		Key:  "log",
		Name: "执行日志",
		Points: []Point{
			{KeyLogView, "查看执行日志", TierView, "log"},
			{KeyLogDanger, "清空执行日志", TierDanger, "log"},
		},
	},
	{
		Key:  "mcp",
		Name: "MCP 服务",
		Points: []Point{
			{KeyMcpView, "查看 MCP 服务状态与拦截记录", TierView, "mcp"},
			{KeyMcpOp, "处理危险操作审批", TierOp, "mcp"},
			{KeyMcpDanger, "MCP 服务开关与调用 key 管理", TierDanger, "mcp"},
		},
	},
	{
		Key:  "user",
		Name: "用户管理",
		Points: []Point{
			{KeyUserManage, "用户增删改与登录日志", TierManage, "user"},
		},
	},
	{
		Key:  "role",
		Name: "角色管理",
		Points: []Point{
			{KeyRoleManage, "角色增删改与权限点目录", TierManage, "role"},
		},
	},
}

// RoleDef 是内置角色的定义。
type RoleDef struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Builtin     bool     `json:"builtin"`
	Permissions []string `json:"permissions"`
}

// 内置角色名。
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleObserver = "observer"
)

// viewKeys 返回全部 view 档权限点。
func viewKeys() []string {
	return []string{
		KeyDashboardView,
		KeyWorkerView,
		KeyHostView,
		KeyImplantView,
		KeyFileView,
		KeyProxyView,
		KeyLogView,
		KeyMcpView,
	}
}

// opKeys 返回全部 op 档权限点（不含 user/role 的 manage 档）。
func opKeys() []string {
	return []string{
		KeyWorkerOp,
		KeyHostOp,
		KeyImplantOp,
		KeyFileOp,
		KeyProxyOp,
		KeyMcpOp,
	}
}

// builtinRoles 是预置角色定义：内置角色不可经接口修改或删除。
//
// operator 的权限集等价于升级前「user」角色的可调用接口集合（不含当前仅管理员
// 才可调用的接口），observer 只有查看权限。
var builtinRoles = []RoleDef{
	{
		Name:        RoleAdmin,
		Description: "管理员：拥有全部权限点，不可修改与删除",
		Builtin:     true,
		Permissions: []string{All},
	},
	{
		Name:        RoleOperator,
		Description: "操作员：各业务模块的查看与操作权限",
		Builtin:     true,
		Permissions: append(viewKeys(), opKeys()...),
	},
	{
		Name:        RoleObserver,
		Description: "观察者：各业务模块的只读权限",
		Builtin:     true,
		Permissions: viewKeys(),
	},
}

// Catalog 返回按模块分组的权限点目录（副本，调用方不可修改全局定义）。
func Catalog() []Module {
	out := make([]Module, 0, len(catalog))
	for _, m := range catalog {
		points := make([]Point, len(m.Points))
		copy(points, m.Points)
		out = append(out, Module{Key: m.Key, Name: m.Name, Points: points})
	}
	return out
}

// PointKeys 返回全部权限点标识。
func PointKeys() []string {
	keys := make([]string, 0, 24)
	for _, m := range catalog {
		for _, p := range m.Points {
			keys = append(keys, p.Key)
		}
	}
	return keys
}

// Has 判断权限点标识是否存在于目录中。
func Has(key string) bool {
	for _, k := range PointKeys() {
		if k == key {
			return true
		}
	}
	return false
}

// BuiltinRoles 返回内置角色定义（副本）。
func BuiltinRoles() []RoleDef {
	out := make([]RoleDef, 0, len(builtinRoles))
	for _, r := range builtinRoles {
		perms := make([]string, len(r.Permissions))
		copy(perms, r.Permissions)
		out = append(out, RoleDef{Name: r.Name, Description: r.Description, Builtin: r.Builtin, Permissions: perms})
	}
	return out
}

// IsBuiltin 判断角色名是否为内置角色。
func IsBuiltin(rolename string) bool {
	for _, r := range builtinRoles {
		if r.Name == rolename {
			return true
		}
	}
	return false
}

// Expand 展开权限点集合：含通配符 "*" 时展开为完整目录，并剔除目录中不存在的标识。
// 返回结果按目录顺序排列，保证落库与展示稳定。
func Expand(list []string) []string {
	all := false
	for _, p := range list {
		if strings.TrimSpace(p) == All {
			all = true
			break
		}
	}
	if all {
		return PointKeys()
	}
	known := map[string]bool{}
	for _, k := range PointKeys() {
		known[k] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, p := range list {
		p = strings.TrimSpace(p)
		if p == "" || !known[p] || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// OrderKeys 按权限点目录顺序排列给定的标识（目录中不存在的标识被剔除）。
func OrderKeys(keys []string) []string {
	index := map[string]int{}
	order := PointKeys()
	for i, k := range order {
		index[k] = i
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if _, ok := index[k]; ok {
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return index[out[i]] < index[out[j]] })
	return out
}

// EncodePermissions 把权限点集合编码为落库用的 JSON 字符串。
func EncodePermissions(list []string) string {
	expanded := Expand(list)
	if len(expanded) == 0 {
		return "[]"
	}
	b, err := json.Marshal(expanded)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// DecodePermissions 解析落库的权限点 JSON 字符串；解析失败时返回空集合（fail-closed）。
func DecodePermissions(raw string) ([]string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, false
	}
	return Expand(list), true
}
