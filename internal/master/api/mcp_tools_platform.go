package api

import (
	"context"
	"net/url"

	"xuantong/internal/master/mcp"
	"xuantong/sdk/workersdk"
)

// platformMcpTools 返回平台级（与具体节点类型无关）MCP 工具。
//
// 这类工具不依赖任何节点类型，因此不声明 RequiredKinds：台账为空时也可见。
func (h *Handler) platformMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "platform.worker.list", Title: "列出节点台账",
			Description: "返回已添加的 worker 节点（类型、地址、规范标识、版本、在线状态、备注）。可用 kind 过滤：listener=监听器节点（协议中立，内置实现走 HTTP）、file=文件管理节点、pty=终端节点、nc=NC 节点、proxy=代理节点。只读操作。",
			Category:    "节点管理", Risk: workersdk.RiskSafe, PermKey: PermWorkerView,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"kind": enumProp("节点类型过滤（可空）", "listener", "pty", "file", "nc", "proxy"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				q := url.Values{}
				if kind := argString(args, "kind"); kind != "" {
					q.Set("kind", kind)
				}
				return h.callInternal(caller, h.WorkerList, "/api/v1/c2/worker/list", q, nil)
			},
		},
		{
			ID: "platform.dashboard", Title: "平台概览",
			Description: "返回五类节点、主机、会话、任务与产物统计及近 7 日趋势。只读操作。",
			Category:    "仪表盘", Risk: workersdk.RiskSafe, PermKey: PermDashboardView,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.DashboardOverview, "/api/v1/c2/dashboard/overview", nil, nil)
			},
		},
		{
			ID: "platform.sysinfo", Title: "查看平台资源采样",
			Description: "返回 master 所在主机的资源快照：CPU 使用率与核心数、内存、负载、磁盘用量与运行时长（来自 Linux /proc 采样；非 Linux 平台标记不可用）。只读操作。",
			Category:    "仪表盘", Risk: workersdk.RiskSafe, PermKey: PermDashboardView,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.SysInfo, "/api/v1/c2/sysinfo", nil, nil)
			},
		},
	}
}
