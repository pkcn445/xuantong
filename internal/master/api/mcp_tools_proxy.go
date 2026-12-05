package api

import (
	"context"
	"fmt"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/sdk/workersdk"
)

// proxyMcpTools 返回端口转发类 MCP 工具。
//
// 转发由代理节点自治（监听端口、控制/数据隧道、流量统计），master 负责编排：
// 创建时先让代理节点绑定端口并铸发 16 位转发 key，再经主机归属的监听器节点下发
// 0xB5。列表与控制/数据地址、转发 key 绝不回显。
func (h *Handler) proxyMcpTools() []*mcp.Op {
	proxyNode := strProp("代理节点名（缺省取最早添加的节点）")
	forwardID := strProp("转发标识（proxy.forward.list 的 id）")
	return []*mcp.Op{
		{
			ID: "proxy.forward.list", Title: "列出端口转发",
			Description: "列出代理节点上的全部转发：监听地址、固定目标、关联主机、监听器节点、状态、连接数、流量与备注。只读操作。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(withPaging(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
			})),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				res, err := h.callInternal(caller, h.ProxyForwardList, "/api/v1/c2/proxy/list", nil, map[string]interface{}{
					"worker": argString(args, "proxy_node"),
				})
				if err != nil {
					return nil, err
				}
				return paginateWithDefault(res, args, 100), nil
			},
		},
		{
			ID: "proxy.forward.create", Title: "创建端口转发",
			Description: "在代理节点绑定监听端口并铸发转发 key，再经监听器节点向在线主机下发 0xB5。任一步失败会回收已创建的转发。监听端口必须落在代理节点声明的区间内。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy, registry.KindListener},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node":      proxyNode,
				"listener_worker": strProp("主机归属的监听器节点名（可空，由 master 解析）"),
				"host_id":         strProp("主机标识（必须在监听器台账中在线）"),
				"listen_port":     intProp("代理节点监听端口（1–65535，且落在节点端口区间内）"),
				"target":          strProp("固定目标地址 host:port"),
				"remark":          strProp("备注（可空）"),
			}, "host_id", "listen_port", "target"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyForwardCreate, "/api/v1/c2/proxy/create", nil, map[string]interface{}{
					"worker":          argString(args, "proxy_node"),
					"listener_worker": argString(args, "listener_worker"),
					"host_id":         argString(args, "host_id"),
					"listen_port":     argInt(args, "listen_port"),
					"target":          argString(args, "target"),
					"remark":          argString(args, "remark"),
				})
			},
		},
		{
			ID: "proxy.forward.close", Title: "关闭端口转发",
			Description: "关闭一条转发的监听器、控制隧道与全部活动连接；转发记录保留，可用 proxy.forward.redispatch 重新下发恢复。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyOp,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"forward_id": forwardID,
			}, "forward_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyForwardClose, "/api/v1/c2/proxy/close", nil, map[string]interface{}{
					"worker":     argString(args, "proxy_node"),
					"forward_id": argString(args, "forward_id"),
				})
			},
		},
		{
			ID: "proxy.forward.remove", Title: "删除端口转发",
			Description: "删除一条转发记录（代理节点会先关停活动转发）。不可恢复，MCP 调用需人工审批。",
			Category:    "代理管理", Risk: workersdk.RiskDangerous, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"forward_id": forwardID,
			}, "forward_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyForwardRemove, "/api/v1/c2/proxy/remove", nil, map[string]interface{}{
					"worker":     argString(args, "proxy_node"),
					"forward_id": argString(args, "forward_id"),
				})
			},
		},
		{
			ID: "proxy.forward.remark", Title: "设置转发备注",
			Description: "修改一条转发的备注；空字符串表示清空。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyOp,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"forward_id": forwardID,
				"remark":     strProp("备注内容（空字符串表示清空）"),
			}, "forward_id", "remark"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyForwardRemark, "/api/v1/c2/proxy/setremark", nil, map[string]interface{}{
					"worker":     argString(args, "proxy_node"),
					"forward_id": argString(args, "forward_id"),
					"remark":     argString(args, "remark"),
				})
			},
		},
		{
			ID: "proxy.forward.redispatch", Title: "重新下发端口转发",
			Description: "把已创建转发的 0xB5 任务重新下发到主机（后门进程重启后的恢复手段）。控制地址与转发 key 只在代理节点内存中使用，不回显、不写日志。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"forward_id": forwardID,
			}, "forward_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyForwardRedispatch, "/api/v1/c2/proxy/redispatch", nil, map[string]interface{}{
					"worker":     argString(args, "proxy_node"),
					"forward_id": argString(args, "forward_id"),
				})
			},
		},
		{
			ID: "proxy.port.recommend", Title: "推荐监听端口",
			Description: "让代理节点推荐一个可绑定的转发监听端口：跳过节点自身端口、已占用端口与试绑失败的端口，并返回节点允许的端口区间。只读操作。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"mode":       enumProp("转发模式提示（port/socks5，可空）", "port", "socks5"),
				"purpose":    strProp("端口用途提示（forward/socks5/link，可空）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyPortRecommend, "/api/v1/c2/proxy/port/recommend", nil, map[string]interface{}{
					"worker":  argString(args, "proxy_node"),
					"mode":    argString(args, "mode"),
					"purpose": argString(args, "purpose"),
				})
			},
		},
		{
			ID: "proxy.port.check", Title: "检查监听端口",
			Description: "检查指定端口能否在代理节点上绑定：越界、节点保留端口、已有转发占用与试绑失败都返回 available=false 与可读原因。只读操作，不长期占用端口。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"port":       intProp("要检查的监听端口（1–65535）"),
			}, "port"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyPortCheck, "/api/v1/c2/proxy/port/check", nil, map[string]interface{}{
					"worker": argString(args, "proxy_node"),
					"port":   argInt(args, "port"),
				})
			},
		},
		{
			ID: "proxy.forward.probe", Title: "探测转发目标",
			Description: "经一条已建立转发的 SOCKS5 出口向目标地址发一次 CONNECT，返回 RTT。编排执行与连通性排查用；只读探测，不长期占用连接。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"forward_id": forwardID,
				"target":     strProp("探测目标 host:port"),
				"timeout_ms": intProp("探测超时（毫秒，缺省 8000，上限 30000）"),
			}, "forward_id", "target"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyForwardProbe, "/api/v1/c2/proxy/probe", nil, map[string]interface{}{
					"worker":     argString(args, "proxy_node"),
					"forward_id": argString(args, "forward_id"),
					"target":     argString(args, "target"),
					"timeout_ms": argInt(args, "timeout_ms"),
				})
			},
		},
		{
			ID: "proxy.link.list", Title: "列出互联通道",
			Description: "列出代理节点的互联通道（上游 SOCKS5 出口）：对端地址、上游转发、状态与流量。绝不返回口令。只读操作。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(withPaging(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
			})),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				res, err := h.callInternal(caller, h.ProxyLinkList, "/api/v1/c2/proxy/link/list", nil, map[string]interface{}{
					"worker": argString(args, "proxy_node"),
				})
				if err != nil {
					return nil, err
				}
				return paginateWithDefault(res, args, 100), nil
			},
		},
		{
			ID: "proxy.link.create", Title: "创建互联通道",
			Description: "编排一次代理节点接力：在上游节点建 SOCKS5 出口转发，再让下游节点保存互联通道并完成一次握手校验；失败自动回滚。凭据只在节点间流转，不回显。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node":      strProp("下游代理节点名（链路属主）"),
				"upstream_worker": strProp("上游代理节点名"),
				"name":            strProp("链路名称（可空）"),
				"remark":          strProp("备注（可空）"),
			}, "proxy_node", "upstream_worker"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyLinkCreate, "/api/v1/c2/proxy/link/create", nil, map[string]interface{}{
					"worker":          argString(args, "proxy_node"),
					"upstream_worker": argString(args, "upstream_worker"),
					"name":            argString(args, "name"),
					"remark":          argString(args, "remark"),
				})
			},
		},
		{
			ID: "proxy.link.remove", Title: "删除互联通道",
			Description: "删除一条互联通道：先删下游节点通道，再清理上游节点上的 SOCKS5 出口转发。不可恢复，MCP 调用需人工审批。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"link_id":    strProp("互联通道标识（proxy.link.list 的 id）"),
			}, "link_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyLinkRemove, "/api/v1/c2/proxy/link/remove", nil, map[string]interface{}{
					"worker":  argString(args, "proxy_node"),
					"link_id": argString(args, "link_id"),
				})
			},
		},
		{
			ID: "proxy.top.graph", Title: "查询代理 TOP 图",
			Description: "聚合代理节点、已建转发主机、横向链路、未代理主机与编排草稿，返回 TOP 关系图（节点/边/统计，见 design §6.1）。只读操作。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": strProp("代理节点名（可空=全部在线代理节点）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyTopGraph, "/api/v1/c2/proxy/top/graph", nil, map[string]interface{}{
					"worker": argString(args, "proxy_node"),
				})
			},
		},
		{
			ID: "proxy.top.status", Title: "查询编排执行状态",
			Description: "返回代理 TOP 编排任务的当前状态与逐节点/逐边执行进度（失败原因、RTT 与已创建转发标识）。只读操作。",
			Category:    "代理管理", Risk: workersdk.RiskSafe, PermKey: PermProxyView,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"plan_id":    strProp("编排任务标识（可空=取该节点当前 plan）"),
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyTopStatus, "/api/v1/c2/proxy/top/status", nil, map[string]interface{}{
					"worker":  argString(args, "proxy_node"),
					"plan_id": argString(args, "plan_id"),
				})
			},
		},
		{
			ID: "proxy.top.save", Title: "保存编排草稿",
			Description: "保存代理 TOP 编排草稿：graph 为 {nodes,edges}，节点 kind 取 worker/host，边 kind 取 attach/lateral/probe。执行中的任务不可修改。",
			Category:    "代理管理", Risk: workersdk.RiskNormal, PermKey: PermProxyOp,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"name":       strProp("草稿名称（可空）"),
				"graph":      {Type: "object", Description: "编排图 {nodes:[],edges:[]}"},
			}, "proxy_node", "graph"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				graph, ok := args["graph"].(map[string]interface{})
				if !ok {
					return nil, fmt.Errorf("graph 必须是对象 {nodes,edges}")
				}
				return h.callInternal(caller, h.ProxyTopPlanSave, "/api/v1/c2/proxy/top/plan/save", nil, map[string]interface{}{
					"worker": argString(args, "proxy_node"),
					"name":   argString(args, "name"),
					"graph":  graph,
				})
			},
		},
		{
			ID: "proxy.top.run", Title: "执行编排",
			Description: "执行已保存的代理 TOP 编排：按节点/边串行建链并探测连通性。任一步失败即终止，已建资源保留供恢复。不可逆编排，MCP 调用需人工审批。",
			Category:    "代理管理", Risk: workersdk.RiskDangerous, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"plan_id":    strProp("编排任务标识（可空=取该节点当前 plan）"),
			}, "proxy_node"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyTopRun, "/api/v1/c2/proxy/top/run", nil, map[string]interface{}{
					"worker":  argString(args, "proxy_node"),
					"plan_id": argString(args, "plan_id"),
				})
			},
		},
		{
			ID: "proxy.top.abort", Title: "终止编排",
			Description: "终止执行中的代理 TOP 编排：取消剩余步骤、尽力清理本轮创建的转发并恢复执行前图。MCP 调用需人工审批。",
			Category:    "代理管理", Risk: workersdk.RiskDangerous, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"plan_id":    strProp("编排任务标识（可空=取该节点当前 plan）"),
			}, "proxy_node"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyTopAbort, "/api/v1/c2/proxy/top/abort", nil, map[string]interface{}{
					"worker":  argString(args, "proxy_node"),
					"plan_id": argString(args, "plan_id"),
				})
			},
		},
		{
			ID: "proxy.top.restore", Title: "恢复执行前 TOP",
			Description: "删除本轮编排创建的转发、把图恢复为执行前快照并回到草稿状态。成功或失败后都可调用；执行中的任务需先终止。MCP 调用需人工审批。",
			Category:    "代理管理", Risk: workersdk.RiskDangerous, PermKey: PermProxyDanger,
			RequiredKinds: []string{registry.KindProxy},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"proxy_node": proxyNode,
				"plan_id":    strProp("编排任务标识（可空=取该节点当前 plan）"),
			}, "proxy_node"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.ProxyTopRestore, "/api/v1/c2/proxy/top/restore", nil, map[string]interface{}{
					"worker":  argString(args, "proxy_node"),
					"plan_id": argString(args, "plan_id"),
				})
			},
		},
	}
}
