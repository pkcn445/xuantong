package api

import (
	"context"
	"fmt"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/sdk/workersdk"
)

// ptyMcpTools 返回超级终端类 MCP 工具。
//
// 编排复用控制台链路：向终端节点 CreateSession 铸发双侧凭证 → 经主机归属的
// 监听器节点下发 0xB3 → 把操作员凭证回给调用方。浏览器/终端客户端凭凭证直连
// 终端节点，字节流不经过 master。
func (h *Handler) ptyMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "host.terminal.open", Title: "打开超级终端会话",
			Description: "为主机申请超级终端会话，返回终端 ws 地址与操作员 token（单次使用、TTL 10 分钟）。调用方需自行建立 WebSocket 连接；终端字节流不经过 master。凭证明文只在本次响应出现，不写日志与审批记录。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindListener, registry.KindPty},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"host_id":       strProp("主机标识"),
				"terminal_node": strProp("终端节点名（缺省取最早添加的终端节点）"),
				"exec":          strProp("终端可执行路径（可空，按主机平台选择 /bin/bash 或 cmd.exe）"),
			}, "host_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				node := argString(args, "terminal_node")
				if node == "" {
					w, err := h.Registry.Default(registry.KindPty)
					if err != nil {
						return nil, fmt.Errorf("尚无已添加的终端节点")
					}
					node = w.Name
				}
				return h.callInternal(caller, h.PTYTask, "/api/v1/c2/pty", nil, map[string]interface{}{
					"id":     argString(args, "host_id"),
					"worker": node,
					"exec":   argString(args, "exec"),
				})
			},
		},
	}
}
