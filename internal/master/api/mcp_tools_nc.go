package api

import (
	"context"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/sdk/workersdk"
)

// ncMcpTools 返回 NC 反弹主机类 MCP 工具。
//
// NC 主机由 nc 节点自治（裸 TCP 接管、连接级记录、离线历史），master 只做台账
// 编排：列表/备注/下线/删除经 NcWorkerService RPC，终端凭证由 master 向节点申请后
// 交给调用方，字节流由客户端直连节点。工具一律显式传 nc_node（缺省取最早添加的
// 节点），与代理节点选择语义一致。
func (h *Handler) ncMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "nc.host.list", Title: "列出 NC 反弹主机",
			Description: "列出 NC 节点接管的反弹主机（在线优先、上线时间倒序）：反弹 IP/端口、监听端口、上线时间、备注、终端占用与在线状态。只读操作。",
			Category:    "主机管理", Risk: workersdk.RiskSafe, PermKey: PermHostView,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(withPaging(map[string]workersdk.CapabilityParamProperty{
				"nc_node": strProp("NC 监听器节点名（缺省取最早添加的节点）"),
			})),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				res, err := h.callInternal(caller, h.NcHostList, "/api/v1/c2/nc/hosts", nil, map[string]interface{}{
					"worker": argString(args, "nc_node"),
				})
				if err != nil {
					return nil, err
				}
				return paginateWithDefault(res, args, 100), nil
			},
		},
		{
			ID: "nc.host.remark", Title: "设置 NC 主机备注",
			Description: "修改一条 NC 反弹主机的备注；空字符串表示清空。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"nc_node": strProp("NC 监听器节点名（缺省取最早添加的节点）"),
				"host_id": strProp("NC 主机标识（nc.host.list 的 id）"),
				"remark":  strProp("备注内容（空字符串表示清空）"),
			}, "host_id", "remark"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.NcHostRemark, "/api/v1/c2/nc/setremark", nil, map[string]interface{}{
					"worker": argString(args, "nc_node"),
					"id":     argString(args, "host_id"),
					"remark": argString(args, "remark"),
				})
			},
		},
		{
			ID: "nc.host.close", Title: "下线 NC 反弹主机",
			Description: "下线一条在线 NC 反弹主机：关闭裸 TCP 连接并置为离线，离线历史记录保留；重新上线需目标再次反弹。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"nc_node": strProp("NC 监听器节点名（缺省取最早添加的节点）"),
				"host_id": strProp("NC 主机标识"),
			}, "host_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.NcHostClose, "/api/v1/c2/nc/close", nil, map[string]interface{}{
					"worker": argString(args, "nc_node"),
					"id":     argString(args, "host_id"),
				})
			},
		},
		{
			ID: "nc.host.remove", Title: "删除 NC 主机记录",
			Description: "删除一条离线 NC 反弹主机记录。不可恢复，MCP 调用需人工审批。",
			Category:    "主机管理", Risk: workersdk.RiskDangerous, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"nc_node": strProp("NC 监听器节点名（缺省取最早添加的节点）"),
				"host_id": strProp("NC 主机标识"),
			}, "host_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.NcHostRemove, "/api/v1/c2/nc/remove", nil, map[string]interface{}{
					"worker": argString(args, "nc_node"),
					"id":     argString(args, "host_id"),
				})
			},
		},
		{
			ID: "nc.host.session", Title: "申请 NC 终端凭证",
			Description: "为在线 NC 主机申请一次性操作员终端凭证，返回终端 ws 地址与操作员 token（单次使用、TTL 10 分钟）；终端字节流由客户端直连 NC 节点，不经过 master。凭证只在本次响应出现，不会写入日志或审批记录。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"nc_node": strProp("NC 监听器节点名（缺省取最早添加的节点）"),
				"host_id": strProp("NC 主机标识"),
			}, "host_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.NcSession, "/api/v1/c2/nc/session", nil, map[string]interface{}{
					"worker": argString(args, "nc_node"),
					"id":     argString(args, "host_id"),
				})
			},
		},
	}
}
