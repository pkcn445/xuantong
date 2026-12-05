package api

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/sdk/workersdk"
)

// workerMcpTools 返回节点台账生命周期与监听器配置类 MCP 工具。
//
// 台账操作是平台级（不依赖已有节点）：添加节点由 master 现场拨号 GetStatus 鉴权，
// 移除节点只删台账、不通知对端。旧前端的 getendpoints/getresources 分别等价于
// platform.worker.list 的 kind=listener / kind=file，不再重复注册两个工具。
func (h *Handler) workerMcpTools() []*mcp.Op {
	kindProp := enumProp("节点类型", "listener", "pty", "file", "nc", "proxy")
	return []*mcp.Op{
		{
			ID: "worker.add", Title: "添加节点",
			Description: "按 IP、gRPC 端口与 16 位接入密钥现场拨号 GetStatus 鉴权，成功后写入节点台账。接入密钥只用于本次拨号与后续调用，不会回显或写入日志。",
			Category:    "节点管理", Risk: workersdk.RiskNormal, PermKey: PermWorkerDanger,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"ip":         strProp("节点 IP 或主机名"),
				"port":       intProp("节点 gRPC 监听端口（1–65535）"),
				"access_key": strProp("节点终端输出的 16 位接入密钥"),
				"remark":     strProp("备注（可空）"),
			}, "ip", "port", "access_key"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.WorkerAdd, "/api/v1/c2/worker/add", nil, map[string]interface{}{
					"ip":     argString(args, "ip"),
					"port":   argInt(args, "port"),
					"key":    argString(args, "access_key"),
					"remark": argString(args, "remark"),
				})
			},
		},
		{
			ID: "worker.remove", Title: "移除节点",
			Description: "从台账移除一个节点；不通知对端，对端重启也不会自动回册（需重新添加）。不可恢复，MCP 调用需人工审批。",
			Category:    "节点管理", Risk: workersdk.RiskDangerous, PermKey: PermWorkerDanger,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"kind": kindProp,
				"name": strProp("节点名称（platform.worker.list 的 name）"),
			}, "kind", "name"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.WorkerRemove, "/api/v1/c2/worker/remove", nil, map[string]interface{}{
					"kind": argString(args, "kind"),
					"name": argString(args, "name"),
				})
			},
		},
		{
			ID: "worker.probe", Title: "探活节点",
			Description: "按台账地址现场拨号探活一个节点，返回规范标识、版本、主机/任务计数、运行时长与资源详情，并把结果写回台账。只读操作。",
			Category:    "节点管理", Risk: workersdk.RiskSafe, PermKey: PermWorkerView,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"kind": kindProp,
				"name": strProp("节点名称"),
			}, "kind", "name"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.WorkerProbe, "/api/v1/c2/worker/probe", nil, map[string]interface{}{
					"kind": argString(args, "kind"),
					"name": argString(args, "name"),
				})
			},
		},
		{
			ID: "worker.server.get", Title: "查询后门回连地址",
			Description: "返回监听器节点用于生成后门的回连地址、端口与路由（来自节点自述 meta_json）。只读操作。",
			Category:    "节点管理", Risk: workersdk.RiskSafe, PermKey: PermWorkerView,
			RequiredKinds: []string{registry.KindListener},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"listener": strProp("监听器节点名（缺省取最早添加的节点）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				q := url.Values{}
				if name := argString(args, "listener"); name != "" {
					q.Set("worker", name)
				}
				return h.callInternal(caller, h.ServerAddr, "/api/v1/c2/getserverip", q, nil)
			},
		},
		{
			ID: "worker.server.set", Title: "修改后门回连地址",
			Description: "修改监听器节点的后门回连地址与端口（同步后续编译，只影响新生成的载荷）。修改失败或地址不可达不会自动回滚。",
			Category:    "节点管理", Risk: workersdk.RiskNormal, PermKey: PermWorkerOp,
			RequiredKinds: []string{registry.KindListener},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"listener": strProp("监听器节点名（缺省取最早添加的节点）"),
				"ip":       strProp("新的回连 IP 或主机名"),
				"port":     intProp("新的回连端口（1–65535）"),
			}, "ip", "port"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				q := url.Values{}
				if name := argString(args, "listener"); name != "" {
					q.Set("worker", name)
				}
				return h.callInternal(caller, h.ModServerAddr, "/api/v1/c2/modserverip", q, map[string]interface{}{
					"ip":   argString(args, "ip"),
					"port": strconv.FormatInt(argInt(args, "port"), 10),
				})
			},
		},
		{
			ID: "worker.console.exec", Title: "执行监听器节点控制台命令",
			Description: "向监听器节点发送一条控制台命令并返回文本输出。命令集由节点实现者自定义，先执行 help 查看可用命令与摘要；业务失败（未知命令等）以 ok=false 与原因返回。旧节点未实现控制台时提示节点未升级。",
			Category:    "节点管理", Risk: workersdk.RiskNormal, PermKey: PermWorkerDanger,
			RequiredKinds: []string{registry.KindListener},
			Timeout:       45 * time.Second, // 大于 handler 内部 rpc_timeout（缺省 30s），让内部超时先管
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"name":    strProp("监听器节点名称"),
				"command": strProp("整行命令（如 help）"),
			}, "name", "command"),
			// 按次危险判定与 host.cmd 同源：内置 + 控制台追加的危险命令模式，
			// 命中即拦截进审批；常规命令直接执行。
			RiskCheck: func(args mcp.Args) (bool, string, error) {
				return commandRiskCheck(argString(args, "command"))
			},
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.WorkerConsole, "/api/v1/c2/worker/console", nil, map[string]interface{}{
					"kind":    registry.KindListener,
					"name":    argString(args, "name"),
					"command": argString(args, "command"),
				})
			},
		},
		{
			ID: "worker.yunfunc.get", Title: "查询云函数回连地址",
			Description: "返回 master 当前配置的云函数回连地址（编译后门时随生成请求下发）。只读操作。",
			Category:    "节点管理", Risk: workersdk.RiskSafe, PermKey: PermWorkerView,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.GetYunFunc, "/api/v1/c2/getyunfunc", nil, nil)
			},
		},
		{
			ID: "worker.yunfunc.set", Title: "修改云函数回连地址",
			Description: "修改 master 运行时配置的云函数回连地址（空字符串表示清空）；只对之后生成的载荷生效，重启后回到配置文件值。",
			Category:    "节点管理", Risk: workersdk.RiskNormal, PermKey: PermWorkerOp,
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"yun": strProp("云函数回连地址（空字符串表示清空）"),
			}, "yun"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				s, _ := args["yun"].(string)
				return h.callInternal(caller, h.UpdateYunFunc, "/api/v1/c2/updateyunfunc", nil, map[string]interface{}{
					"yun": s,
				})
			},
		},
	}
}
