package api

import (
	"context"

	"xuantong/internal/master/mcp"
	"xuantong/sdk/workersdk"
)

// logMcpTools 返回日志类 MCP 工具。
//
// 执行日志是全局审计（谁在什么时候做了什么），系统日志是进程运行日志；两者都是
// 只读查询。清空只对持有 log:danger 的账号开放，且会留下 log_clear 墓碑。
func (h *Handler) logMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "log.system.list", Title: "查询系统日志",
			Description: "返回 master 系统日志（进程运行、节点探活失败、权限解析异常等），按时间倒序；结果多时用 offset/limit 翻页。只读操作。",
			Category:    "执行日志", Risk: workersdk.RiskSafe, PermKey: PermLogView,
			Params: paramSchema(withPaging(map[string]workersdk.CapabilityParamProperty{})),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				res, err := h.callInternal(caller, h.SysLog, "/api/v1/getsyslog", nil, nil)
				if err != nil {
					return nil, err
				}
				return paginateWithDefault(res, args, 100), nil
			},
		},
		{
			ID: "log.audit.list", Title: "查询执行日志",
			Description: "分页查询全局执行日志（时间、操作人、来源 IP、动作、目标、详情与结果）。可按操作人、动作、关键字与时间范围过滤。只读操作。",
			Category:    "执行日志", Risk: workersdk.RiskSafe, PermKey: PermLogView,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"page":      intProp("页码（缺省 1）"),
				"page_size": intProp("每页条数（缺省 20）"),
				"username":  strProp("操作人过滤（可空）"),
				"action":    strProp("动作标识过滤（可空，如 host_cmd）"),
				"keyword":   strProp("内容关键字（可空）"),
				"start":     intProp("起始时间（Unix 秒，可空）"),
				"end":       intProp("结束时间（Unix 秒，可空）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.OptLogList, "/api/v1/user/optlog", nil, map[string]interface{}{
					"page":      argInt(args, "page"),
					"page_size": argInt(args, "page_size"),
					"username":  argString(args, "username"),
					"action":    argString(args, "action"),
					"keyword":   argString(args, "keyword"),
					"start":     argInt(args, "start"),
					"end":       argInt(args, "end"),
				})
			},
		},
		{
			ID: "log.audit.clear", Title: "清空执行日志",
			Description: "清空全部执行日志，并写入一条 log_clear 墓碑（清空动作本身可审计）。不可恢复，MCP 调用需人工审批。",
			Category:    "执行日志", Risk: workersdk.RiskDangerous, PermKey: PermLogDanger,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.OptLogClear, "/api/v1/user/optlog/clear", nil, nil)
			},
		},
	}
}
