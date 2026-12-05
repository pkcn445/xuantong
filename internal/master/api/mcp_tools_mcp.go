package api

import (
	"context"
	"fmt"

	"xuantong/internal/master/mcp"
	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

// mcpSelfTools 返回 MCP 服务自身管理类工具。
//
// 服务开关、调用统计、key 与审批记录都复用控制台 handler（权限点与审计口径
// 完全一致）。审批决定刻意只开放「撤回」：批准必须由操作员在控制台完成，
// 否则 AI 可以自己批准自己被拦截的危险操作，人工把关形同虚设。
func (h *Handler) mcpSelfTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "mcp.status", Title: "查询 MCP 服务状态",
			Description: "返回 MCP 服务开关、审批 TTL、启用中的 key 数量、待审批数与累计拦截数，以及危险命令模式的条数。危险命令模式的**清单**请用 mcp.danger.list 查询——本接口只返回条数。只读操作。",
			Category:    "MCP 服务", Risk: workersdk.RiskSafe, PermKey: PermMcpView,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.McpStatus, "/api/v1/mcp/status", nil, nil)
			},
		},
		{
			ID: "mcp.stats", Title: "查询 MCP 调用统计",
			Description: "返回 MCP 工具调用的累计/当日计数、成功率、按天趋势与按工具明细；days 为趋势窗口，缺省 7 天、上限 30 天。只读操作。",
			Category:    "MCP 服务", Risk: workersdk.RiskSafe, PermKey: PermMcpView,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"days": intProp("趋势窗口天数（缺省 7，上限 30）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.McpCallStats, "/api/v1/mcp/stats", nil, map[string]interface{}{
					"days": argInt(args, "days"),
				})
			},
		},
		{
			ID: "mcp.setting", Title: "修改 MCP 服务设置",
			Description: "开启/关闭 MCP 服务、设置危险操作审批 TTL（秒，缺省 600）与危险命令追加模式（每条一个正则，追加到内置清单之外）。关闭后所有 MCP 调用立即被拒绝，需在控制台重新开启。danger_patterns 是**整表替换**：不传表示保留控制台已配置的清单，传空数组表示清空——修改前务必先用 mcp.danger.list 读出当前清单并原样带回，否则会覆盖操作员已配置的规则。MCP 调用需人工审批。",
			Category:    "MCP 服务", Risk: workersdk.RiskDangerous, PermKey: PermMcpDanger,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"enabled":              boolProp("是否启用 MCP 服务"),
				"approval_ttl_seconds": intProp("审批有效期（秒，缺省 600）"),
				"danger_patterns":      {Type: "array", Description: "危险命令追加模式（每条一个正则，如 [\"mysqldump\\\\s+--all-databases\"]）；不传表示保留既有清单，传空数组表示清空（整表替换，调用前先查 mcp.danger.list）"},
			}, "enabled"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				v, ok := args["enabled"]
				if !ok {
					return nil, fmt.Errorf("enabled 为必填参数")
				}
				enabled, ok := v.(bool)
				if !ok {
					return nil, fmt.Errorf("enabled 必须是布尔值")
				}
				body := map[string]interface{}{
					"enabled":              enabled,
					"approval_ttl_seconds": argInt(args, "approval_ttl_seconds"),
				}
				// danger_patterns 可选：不带这个字段就保留控制台已配置的清单，
				// 带空数组才表示显式清空。
				if raw, ok := args["danger_patterns"]; ok {
					list, err := stringSliceArg(raw)
					if err != nil {
						return nil, err
					}
					body["danger_patterns"] = list
					// 清空是破坏性动作，接口要求显式确认。
					if len(list) == 0 {
						body["confirm_clear"] = true
					}
				}
				return h.callInternal(caller, h.McpSettingUpdate, "/api/v1/mcp/setting", nil, body)
			},
		},
		{
			ID: "mcp.danger.list", Title: "读取危险命令模式清单",
			Description: "返回危险命令判定规则：内置清单（命中原因 + 正则源码）与控制台追加清单（逐条正则及其校验结论）。修改追加清单前必须先调用本工具读出现状——mcp.setting 的 danger_patterns 是整表替换，不带现状直接写会覆盖操作员已配置的规则。只读操作。",
			Category:    "MCP 服务", Risk: workersdk.RiskSafe, PermKey: PermMcpDanger,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.McpDangerPatternList, "/api/v1/mcp/danger/list", nil, nil)
			},
		},
		{
			ID: "mcp.key.list", Title: "列出 MCP key",
			Description: "返回 MCP 调用 key 的备注、绑定账号、创建/最近使用时间与启用状态；不回显明文或密文。只读操作。",
			Category:    "MCP 服务", Risk: workersdk.RiskSafe, PermKey: PermMcpView,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.McpKeyList, "/api/v1/mcp/key/list", nil, nil)
			},
		},
		{
			ID: "mcp.key.add", Title: "创建 MCP key",
			Description: "为当前 key 的绑定账号创建一把新 MCP key；16 位明文只在本次响应的 key 字段出现一次，落库为密文。新 key 拥有与绑定账号相同的实时权限，调用前请确认已获操作员授权。",
			Category:    "MCP 服务", Risk: workersdk.RiskNormal, PermKey: PermMcpDanger,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"remark": strProp("备注（可空）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.McpKeyAdd, "/api/v1/mcp/key/add", nil, map[string]interface{}{
					"remark": argString(args, "remark"),
				})
			},
		},
		{
			ID: "mcp.key.del", Title: "移除 MCP key",
			Description: "移除一把 MCP key，使用该 key 的后续调用立即鉴权失败。不可恢复，MCP 调用需人工审批。",
			Category:    "MCP 服务", Risk: workersdk.RiskDangerous, PermKey: PermMcpDanger,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"key_id": strProp("key 标识（mcp.key.list 的 id）"),
			}, "key_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.McpKeyDel, "/api/v1/mcp/key/del", nil, map[string]interface{}{
					"id": argString(args, "key_id"),
				})
			},
		},
		{
			ID: "mcp.approval.decide", Title: "撤回本人的待审批操作",
			Description: "撤回（拒绝）本 key 自己发起、仍处于 pending 的危险操作，避免误操作在审批通过后执行。批准必须由操作员在控制台「MCP 服务管理」完成，MCP 面不提供批准入口。",
			Category:    "MCP 服务", Risk: workersdk.RiskNormal, PermKey: PermMcpOp,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"approval_id": strProp("审批标识（危险操作被拦截时返回）"),
				"decision":    enumProp("决定（只支持撤回）", "reject"),
				"message":     strProp("撤回理由（可空）"),
			}, "approval_id", "decision"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				id := argString(args, "approval_id")
				if argString(args, "decision") != "reject" {
					return nil, fmt.Errorf("MCP 面只支持撤回（reject）；批准请在控制台完成")
				}
				a, err := model.GetMcpApproval(id)
				if err != nil || a.KeyId != caller.KeyID || a.BoundUsername != caller.Username {
					return nil, fmt.Errorf("未找到该审批记录")
				}
				return h.callInternal(caller, h.McpApprovalDecide, "/api/v1/mcp/approval/decide", nil, map[string]interface{}{
					"id":       id,
					"decision": "reject",
					"message":  argString(args, "message"),
				})
			},
		},
	}
}
