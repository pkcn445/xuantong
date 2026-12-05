package master

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/api"
	"xuantong/pkg/auth"
	"xuantong/sdk/safedog"
)

// registerConsole 注册控制台 API 路由。
// 路径与旧版 /api/v1 完全一致，前端在此次重构中无需改接口名。
//
// 每条受保护路由都通过 permPost 声明所需权限点：声明与注册在同一步完成，
// 启动期由 api.AuditPermRoutes 复核"每条受保护路由都有权限声明"。
func registerConsole(app *gin.Engine, h *api.Handler, tokens *auth.TokenService) {
	// MCP 接入面：无状态 JSON-RPC，走 16 位 MCP key 而非控制台会话令牌。
	// 挂在 /api/v1 之外，因此不参与 AuditPermRoutes 的权限声明自检。
	if h.Mcp != nil {
		app.POST("/mcp", h.Mcp.Handle)
		app.GET("/mcp", h.Mcp.Handle)
	}

	v1 := app.Group("/api/v1")
	// 执行日志：只对 audit.go 规则表内的变更类路由生效，读请求与轮询直接放行。
	v1.Use(h.AuditMiddleware())
	{
		// 无需鉴权：登录、登录图片验证码与版本号（登录页要在未登录时展示版本）。
		v1.POST("/login", h.Login)
		v1.POST("/login/captcha", h.LoginCaptcha)
		v1.POST("/version", h.VersionInfo)

		// 需要鉴权但不在 /c2 分组下的路由：空前缀分组，路径与鉴权中间件都不变。
		// 注意不能直接挂在 v1 上——v1 只有审计中间件，缺 tokens.Middleware 时
		// PermGuard 拿不到登录身份，任何账号都会被判成「权限不足」。
		authed := v1.Group("", tokens.Middleware)

		// 需要鉴权：系统日志
		permPost(authed, "/getsyslog", api.PermLogView, h, h.SysLog)

		user := v1.Group("/user", tokens.Middleware)
		{
			// 这三条只要求已登录，不声明权限点。
			user.GET("/info", h.UserInfo)
			user.GET("/logout", h.Logout)
			user.POST("/modpwd", h.UserModPwd)

			// 用户与角色管理。
			permPost(user, "/list", api.PermUserManage, h, h.UserList)
			permPost(user, "/add", api.PermUserManage, h, h.UserAdd)
			permPost(user, "/modusername", api.PermUserManage, h, h.UserModName)
			permPost(user, "/modrole", api.PermUserManage, h, h.UserModRole)
			permPost(user, "/reset", api.PermUserManage, h, h.UserResetPwd)
			permPost(user, "/deluser", api.PermUserManage, h, h.UserDel)
			permPost(user, "/loginlog", api.PermUserManage, h, h.LoginLog)
			permPost(user, "/roles", api.PermUserManage, h, h.UserRoles)

			// 执行日志：所有已登录操作员可查，仅危险操作权限持有者可清空（清空动作留痕）。
			permPost(user, "/optlog", api.PermLogView, h, h.OptLogList)
			permPost(user, "/optlog/clear", api.PermLogDanger, h, h.OptLogClear)
		}

		// 角色管理。
		role := v1.Group("/role", tokens.Middleware)
		{
			permPost(role, "/list", api.PermRoleManage, h, h.RoleList)
			permPost(role, "/add", api.PermRoleManage, h, h.RoleAdd)
			permPost(role, "/modperms", api.PermRoleManage, h, h.RoleModPerms)
			permPost(role, "/del", api.PermRoleManage, h, h.RoleDelete)
			permPost(role, "/perms", api.PermRoleManage, h, h.RolePermCatalog)
		}

		// MCP 服务管理：服务开关/统计、调用 key、拦截与审批记录。
		// 变更类动作在 handler 内显式写执行日志（key 明文绝不入日志）。
		mcpGroup := v1.Group("/mcp", tokens.Middleware)
		{
			permPost(mcpGroup, "/status", api.PermMcpView, h, h.McpStatus)
			permPost(mcpGroup, "/stats", api.PermMcpView, h, h.McpCallStats)
			permPost(mcpGroup, "/setting", api.PermMcpDanger, h, h.McpSettingUpdate)
			permPost(mcpGroup, "/key/list", api.PermMcpView, h, h.McpKeyList)
			permPost(mcpGroup, "/key/add", api.PermMcpDanger, h, h.McpKeyAdd)
			permPost(mcpGroup, "/key/del", api.PermMcpDanger, h, h.McpKeyDel)
			permPost(mcpGroup, "/approval/list", api.PermMcpView, h, h.McpApprovalList)
			permPost(mcpGroup, "/approval/decide", api.PermMcpOp, h, h.McpApprovalDecide)
			// 危险命令模式清单：查看与增删改都要 mcp:danger；内置清单是代码
			// 常量、只读，mcp:view 即可看。
			permPost(mcpGroup, "/danger/list", api.PermMcpDanger, h, h.McpDangerPatternList)
			permPost(mcpGroup, "/danger/builtin", api.PermMcpView, h, h.McpDangerBuiltinList)
			permPost(mcpGroup, "/danger/add", api.PermMcpDanger, h, h.McpDangerPatternAdd)
			permPost(mcpGroup, "/danger/del", api.PermMcpDanger, h, h.McpDangerPatternDel)
			permPost(mcpGroup, "/danger/save", api.PermMcpDanger, h, h.McpDangerPatternSave)
		}

		// 文件资源临时访问凭证（操作员直传的编排入口：上传/下载字节流都走它）
		permPost(authed, "/c2/filegrant", api.PermFileOp, h, h.FileGrant)

		c2 := v1.Group("/c2", tokens.Middleware)
		{
			// 仪表盘：平台资源快照与汇总统计
			permPost(c2, "/sysinfo", api.PermDashboardView, h, h.SysInfo)
			permPost(c2, "/dashboard/overview", api.PermDashboardView, h, h.DashboardOverview)

			// 主机与状态
			permPost(c2, "/gethostinfo", api.PermHostView, h, h.HostList)
			permPost(c2, "/gethostinfobyid", api.PermHostView, h, h.HostByID)
			permPost(c2, "/getserverip", api.PermWorkerView, h, h.ServerAddr)
			permPost(c2, "/modserverip", api.PermWorkerOp, h, h.ModServerAddr)
			permPost(c2, "/getyunfunc", api.PermWorkerView, h, h.GetYunFunc)
			permPost(c2, "/updateyunfunc", api.PermWorkerOp, h, h.UpdateYunFunc)
			permPost(c2, "/hostremove", api.PermHostDanger, h, h.HostRemove)
			permPost(c2, "/hostexit", api.PermHostOp, h, h.HostExit)
			permPost(c2, "/setremark", api.PermHostOp, h, h.HostRemark)
			permPost(c2, "/settime", api.PermHostOp, h, h.HostSetTime)
			// worker 台账（添加/列表/探活/移除；列表为数据源，零 RPC）
			permPost(c2, "/worker/add", api.PermWorkerDanger, h, h.WorkerAdd)
			permPost(c2, "/worker/list", api.PermWorkerView, h, h.WorkerList)
			permPost(c2, "/worker/probe", api.PermWorkerView, h, h.WorkerProbe)
			permPost(c2, "/worker/remove", api.PermWorkerDanger, h, h.WorkerRemove)
			// 监听器节点控制台：命令语义由节点开发者自定义，master 无法预知
			// 风险，按最高档把守；审计只记命令行与结果（不记输出正文）。
			permPost(c2, "/worker/console", api.PermWorkerDanger, h, h.WorkerConsole)
			// 兼容旧前端路径：getendpoints 列监听器节点，getresources 列文件节点
			permPost(c2, "/getendpoints", api.PermWorkerView, h, h.EndpointList)
			permPost(c2, "/getresources", api.PermWorkerView, h, h.ResourceList)

			// 命令与文件操作类
			permPost(c2, "/cmd", api.PermHostOp, h, h.ExecCommand)
			permPost(c2, "/getproc", api.PermHostView, h, h.GetProcess)
			permPost(c2, "/killproc", api.PermHostDanger, h, h.KillProcess)
			permPost(c2, "/clone", api.PermHostDanger, h, h.CloneProcess)
			// 旧路径名保留为进程克隆的兼容别名（权限随克隆一起提到 host:danger）。
			permPost(c2, "/fakeproc", api.PermHostDanger, h, h.CloneProcess)
			permPost(c2, "/inject", api.PermHostDanger, h, h.InjectShellcode)
			permPost(c2, "/executefile", api.PermHostOp, h, h.ExecFile)
			permPost(c2, "/getfilelist", api.PermHostView, h, h.FileList)
			permPost(c2, "/zipfile", api.PermHostOp, h, h.FileZip)
			permPost(c2, "/createdir", api.PermHostOp, h, h.CreateDir)
			permPost(c2, "/renamefile", api.PermHostOp, h, h.FileRename)
			permPost(c2, "/delfileonhost", api.PermHostOp, h, h.DelFileOnHost)
			permPost(c2, "/uploadtohost", api.PermHostOp, h, h.UpFileToHost)
			permPost(c2, "/downfileonhost", api.PermHostOp, h, h.DownFileOnHost)
			permPost(c2, "/gettasklog", api.PermHostView, h, h.TaskLog)
			permPost(c2, "/cleartasklog", api.PermHostDanger, h, h.ClearTaskLog)

			// 横向链路（host 维度；密钥不经过 master）
			permPost(c2, "/lateral/list", api.PermHostView, h, h.LateralList)
			permPost(c2, "/lateral/create", api.PermHostDanger, h, h.LateralCreate)
			permPost(c2, "/lateral/start", api.PermHostDanger, h, h.LateralStart)
			permPost(c2, "/lateral/close", api.PermHostDanger, h, h.LateralClose)
			permPost(c2, "/lateral/remove", api.PermHostDanger, h, h.LateralRemove)
			permPost(c2, "/lateral/exec", api.PermHostDanger, h, h.LateralExec)
			permPost(c2, "/token/steal", api.PermHostOp, h, h.TokenSteal)
			permPost(c2, "/token/make", api.PermHostOp, h, h.TokenMake)
			permPost(c2, "/token/revert", api.PermHostOp, h, h.TokenRevert)
			permPost(c2, "/token/status", api.PermHostOp, h, h.TokenStatus)

			// 拓扑视图（只读聚合：主机 + 横向链路 + 投递终态）
			permPost(c2, "/topology/graph", api.PermHostView, h, h.TopologyGraph)
			// 会话树（只读聚合：入口根 + 内网子级；平铺列表仍走 /gethostinfo）
			permPost(c2, "/host/tree", api.PermHostView, h, h.HostTree)

			// 回传文件（列表/删除经 RPC；下载走临时凭证 + 浏览器直连）
			permPost(c2, "/syncfilelist", api.PermFileView, h, h.SyncList)
			permPost(c2, "/syncfiledel", api.PermFileDanger, h, h.SyncFileDel)

			// 存储文件（操作员直传到 file 分区：列表/登记/删除经 RPC，字节流走临时凭证）
			permPost(c2, "/filelist", api.PermFileView, h, h.FileStoreList)
			permPost(c2, "/fileinfo", api.PermFileOp, h, h.FileRegister)
			permPost(c2, "/filedel", api.PermFileDanger, h, h.FileDelete)

			// 临时上传凭证（面向「只有 curl 的目标机」：铸发/列举/撤销，
			// 凭证本体由文件节点铸造并只在创建响应里出现一次）
			permPost(c2, "/curlkey/create", api.PermFileOp, h, h.CurlKeyCreate)
			permPost(c2, "/curlkey/list", api.PermFileView, h, h.CurlKeyList)
			permPost(c2, "/curlkey/revoke", api.PermFileOp, h, h.CurlKeyRevoke)

			// 凭据本（平台级凭据资产，持有方是文件节点：密文落 cred 分区，
			// master 只编排——列表只给元数据，明文由操作员按需单独取回）
			permPost(c2, "/cred/list", api.PermHostView, h, h.CredList)
			permPost(c2, "/cred/get", api.PermHostDanger, h, h.CredGet)
			permPost(c2, "/cred/put", api.PermHostDanger, h, h.CredPut)
			permPost(c2, "/cred/del", api.PermHostDanger, h, h.CredDel)

			// 插件（上传走临时凭证直传 temp 桶；加工/列表/删除经 RPC）
			permPost(c2, "/plugininfo", api.PermFileDanger, h, h.PluginInfo)
			permPost(c2, "/getallplugin", api.PermFileView, h, h.PluginList)
			permPost(c2, "/plugin/categories", api.PermFileView, h, h.PluginCategories)
			permPost(c2, "/delplugin", api.PermFileDanger, h, h.PluginDelete)
			permPost(c2, "/loadplugin", api.PermHostOp, h, h.PluginLoad)
			// 插件治理（0xAB 运行中插件 list / kill）：结果经任务日志回流。
			permPost(c2, "/plugin/list", api.PermHostView, h, h.HostPluginList)
			permPost(c2, "/plugin/kill", api.PermHostDanger, h, h.HostPluginKill)

			// 后门产物列表与删除（产物本身由通用生成链路写入文件节点）
			permPost(c2, "/getalltrojan", api.PermImplantView, h, h.TrojanList)
			permPost(c2, "/deltrojan", api.PermFileDanger, h, h.TrojanDel)

			// 标准生成参数菜单与通用载荷生成（唯一生成入口）
			// 敏感载荷在 handler 内二次校验 implant:danger。
			permPost(c2, "/builder/menu", api.PermImplantView, h, h.BuilderMenu)
			permPost(c2, "/builder/generate", api.PermImplantOp, h, h.BuilderGenerate)

			// 超级终端
			permPost(c2, "/pty", api.PermHostOp, h, h.PTYTask)

			// NC 监听器：主机列表/备注/下线/删除/终端凭证
			// 终端字节流由浏览器凭凭证直连 nc 节点，不经过 master。
			permPost(c2, "/nc/hosts", api.PermHostView, h, h.NcHostList)
			permPost(c2, "/nc/setremark", api.PermHostOp, h, h.NcHostRemark)
			permPost(c2, "/nc/close", api.PermHostOp, h, h.NcHostClose)
			permPost(c2, "/nc/remove", api.PermHostOp, h, h.NcHostRemove)
			permPost(c2, "/nc/session", api.PermHostOp, h, h.NcSession)
			// 反弹接入凭据：让受害端带凭据连回反弹端口，未授权连接不再被登记。
			permPost(c2, "/nc/credential", api.PermHostOp, h, h.NcCredential)

			// 代理节点：端口转发创建/列表/关闭/删除/备注/重新下发
			// 转发字节流由外部客户端与后门直连 proxy_worker，不经过 master。
			permPost(c2, "/proxy/list", api.PermProxyView, h, h.ProxyForwardList)
			permPost(c2, "/proxy/create", api.PermProxyDanger, h, h.ProxyForwardCreate)
			permPost(c2, "/proxy/close", api.PermProxyOp, h, h.ProxyForwardClose)
			permPost(c2, "/proxy/remove", api.PermProxyDanger, h, h.ProxyForwardRemove)
			permPost(c2, "/proxy/setremark", api.PermProxyOp, h, h.ProxyForwardRemark)
			permPost(c2, "/proxy/redispatch", api.PermProxyDanger, h, h.ProxyForwardRedispatch)
			// 外部客户端凭据：转发端口的使用者凭它换票才能接入。
			permPost(c2, "/proxy/clientkey", api.PermProxyDanger, h, h.ProxyForwardClientKey)
			// 代理端口探测（只读）：新建转发弹窗的推荐与失焦校验。
			permPost(c2, "/proxy/port/recommend", api.PermProxyView, h, h.ProxyPortRecommend)
			permPost(c2, "/proxy/port/check", api.PermProxyView, h, h.ProxyPortCheck)
			// 经已建立的转发探测目标可达性（只读）：控制台「测试连通」与 MCP 工具共用。
			permPost(c2, "/proxy/probe", api.PermProxyView, h, h.ProxyForwardProbe)
			// 代理节点互联通道（上游 SOCKS5 出口）：创建/删除是危险操作。
			permPost(c2, "/proxy/link/list", api.PermProxyView, h, h.ProxyLinkList)
			permPost(c2, "/proxy/link/create", api.PermProxyDanger, h, h.ProxyLinkCreate)
			permPost(c2, "/proxy/link/remove", api.PermProxyDanger, h, h.ProxyLinkRemove)
			// 代理 TOP：只读图/状态、保存草稿、执行/终止/恢复编排。
			permPost(c2, "/proxy/top/graph", api.PermProxyView, h, h.ProxyTopGraph)
			permPost(c2, "/proxy/top/plan/save", api.PermProxyOp, h, h.ProxyTopPlanSave)
			permPost(c2, "/proxy/top/status", api.PermProxyView, h, h.ProxyTopStatus)
			permPost(c2, "/proxy/top/run", api.PermProxyDanger, h, h.ProxyTopRun)
			permPost(c2, "/proxy/top/abort", api.PermProxyDanger, h, h.ProxyTopAbort)
			permPost(c2, "/proxy/top/restore", api.PermProxyDanger, h, h.ProxyTopRestore)
		}
	}
}

// permPost 注册一条需要权限点的 POST 路由：声明权限点并挂上权限中间件。
//
// 权限声明与路由注册在同一步完成，避免二者走散；启动期由 api.AuditPermRoutes
// 复核"每条受保护路由都有权限声明、声明的权限点都在目录中"。
func permPost(g *gin.RouterGroup, path, permKey string, h *api.Handler, handler gin.HandlerFunc) {
	api.DeclarePerm(g.BasePath()+path, permKey)
	g.POST(path, h.PermGuard(permKey), handler)
}

// noRoute 未匹配路由统一返回伪装页（与旧版一致）。
func noRoute(c *gin.Context) {
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(safedog.HTML))
}

// cors 允许前端跨域直连。
func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusOK)
		}
	}
}
