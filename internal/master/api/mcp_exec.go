package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/mcp"
)

// RegisterMcpTools 把平台能力注册进 MCP 工具目录。
//
// 执行器复用控制台既有 handler：构造一个内嵌 gin 上下文（注入操作员名与权限点），
// 调用同一个 handler 并解析其 {code,message,data} 响应。这样 MCP 面与浏览器面
// 共用同一套编排、校验与错误文案，避免两套实现漂移。
//
// 工具按能力面拆分：
//   - mcp_tools_platform.go：平台级只读（节点台账、概览、资源采样）
//   - mcp_tools_worker.go：节点台账生命周期与监听器回连配置
//   - mcp_tools_host.go：受控主机与主机侧任务
//   - mcp_tools_pty.go：超级终端会话编排
//   - mcp_tools_nc.go：NC 反弹主机（列表/备注/下线/删除/终端凭证）
//   - mcp_tools_terminal_relay.go：AI 终端中转（master 自持凭证驱动 pty/nc 终端）
//   - mcp_tools_proxy.go：端口转发（列表/创建/关闭/删除/备注/重新下发）
//   - mcp_tools_file.go：文件节点对象（上传/登记/投递/直传凭证）
//   - mcp_tools_plugin.go：插件登记、加工与加载
//   - mcp_tools_implant.go：载荷生成菜单与产物
//   - mcp_tools_log.go：系统日志与执行日志
//   - mcp_tools_admin.go：用户与角色管理
//   - mcp_tools_mcp.go：MCP 服务自身的状态、统计、开关、key 与审批撤回
//
// 共享的调用包装与分页助手在 mcp_common.go。
func (h *Handler) RegisterMcpTools(srv *mcp.Server) error {
	groups := [][]*mcp.Op{
		h.platformMcpTools(),
		h.workerMcpTools(),
		h.hostMcpTools(),
		h.ptyMcpTools(),
		h.ncMcpTools(),
		h.lateralMcpTools(),
		h.tokenMcpTools(),
		h.terminalRelayMcpTools(),
		h.proxyMcpTools(),
		h.fileMcpTools(),
		h.pluginMcpTools(),
		h.implantMcpTools(),
		h.logMcpTools(),
		h.adminMcpTools(),
		h.mcpSelfTools(),
	}
	ops := make([]*mcp.Op, 0, 64)
	for _, group := range groups {
		ops = append(ops, group...)
	}
	for _, op := range ops {
		if err := srv.Catalog.Register(op); err != nil {
			return err
		}
	}
	return nil
}

// HasCapableMcpNode 判断台账中是否存在声明了该操作的节点（用于 tools/list 过滤）。
//
// 依赖的每一种节点类型都必须齐备：缺任一类型即整组隐藏（ALL 语义）。
// 每种类型内部按节点的有效能力清单判定（自述优先，未自述时才回落内置缺省）。
func (h *Handler) HasCapableMcpNode(op *mcp.Op) bool {
	if len(op.RequiredKinds) == 0 {
		return true
	}
	for _, kind := range op.RequiredKinds {
		if !h.hasCapableNodeOfKind(kind, op.ID) {
			return false
		}
	}
	return true
}

// hasCapableNodeOfKind 判断某类节点中是否有节点的有效能力清单声明了该操作 id。
func (h *Handler) hasCapableNodeOfKind(kind, opID string) bool {
	for _, w := range h.Registry.List(kind) {
		man := h.Registry.EffectiveCapability(kind, w.Name)
		if man == nil {
			continue
		}
		for i := range man.Operations {
			if man.Operations[i].ID == opID {
				return true
			}
		}
	}
	return false
}

// mcpDeleteFileMeta 删除文件库对象的元数据与字节内容。
//
// 复用控制台的分区删除入口：sync/file/plugin/trojan 各自有对应的删除语义，
// 统一走 fileworker 的 DeleteFileMeta。
func (h *Handler) mcpDeleteFileMeta(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	bucket := argString(args, "bucket")
	id := argString(args, "id")
	q := fileQueryOf(argString(args, "file_node"))
	if id == "" {
		return nil, fmt.Errorf("id 不能为空")
	}
	body := map[string]interface{}{"id": id}
	switch bucket {
	case bucketSync:
		return h.callInternal(caller, h.SyncFileDel, "/api/v1/c2/syncfiledel", q, body)
	case bucketFile:
		return h.callInternal(caller, h.FileDelete, "/api/v1/c2/filedel", q, body)
	case bucketPlugin:
		return h.callInternal(caller, h.PluginDelete, "/api/v1/c2/delplugin", q, body)
	case bucketTrojan:
		return h.callInternal(caller, h.TrojanDel, "/api/v1/c2/deltrojan", q, body)
	default:
		return nil, fmt.Errorf("不支持的分区：%s（可选 sync/file/plugin/trojan）", bucket)
	}
}

// internalContext 造一个只用于内部编排的 gin 上下文（不落任何响应）。
//
// 直传凭证这类编排需要复用带请求上下文的 helper（如 grantOperator），
// 但不能走控制台的 HTTP 入口，这里注入操作员名与权限点即可。
func (h *Handler) internalContext(caller mcp.Caller, query url.Values) *gin.Context {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	target := "/internal"
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	c.Request = httptest.NewRequest("POST", target, nil)
	c.Set("username", caller.Username)
	c.Set("role", "")
	c.Set(permContextKey, caller.Perms)
	return c
}
