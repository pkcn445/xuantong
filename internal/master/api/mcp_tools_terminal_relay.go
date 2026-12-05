package api

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/internal/master/termrelay"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// AI 终端中转类 MCP 工具：host.terminal.relay.*（超级终端）与 nc.relay.*（NC 反弹终端）。
//
// 为什么需要中转：host.terminal.open / nc.host.session 只回一次性终端凭证与 ws
// 地址，浏览器能凭它直连节点，纯 HTTP 的 AI 客户端却持不住 WebSocket。中转由
// master 自己持凭证直连节点，把终端会话变成「打开 → 执行 → 读输出 → 关闭」
// 四个工具。
//
// 边界：
//   - AI 路径的终端字节流经过 master（AI 侧的固有属性）；浏览器路径不变，仍直连
//     节点，字节流不经 master。
//   - 操作员凭证只存在 master 进程内存里，不进工具结果、不进日志、不进审批记录；
//     调用方只拿到 relay_id，且必须持发起该中转的那把 key 才能使用它。
//   - exec 挂按次危险判定：命中危险命令模式的调用不执行，落待审批记录等待
//     操作员人工审批（与 host.cmd 同一套规则）。
func (h *Handler) terminalRelayMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "host.terminal.relay.open", Title: "打开超级终端中转",
			Description: "为主机打开一条超级终端中转：master 持操作员凭证直连终端节点，返回 relay_id 供后续 exec/read/close 使用。终端字节流在 AI 路径上经过 master。返回不含任何凭证。打开后需等待后门接入终端才能拿到输出。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindListener, registry.KindPty},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"host_id":       strProp("主机标识"),
				"terminal_node": strProp("终端节点名（缺省取最早添加的终端节点）"),
				"exec":          strProp("终端可执行路径（可空，按主机平台选择）"),
			}, "host_id"),
			Executor: h.mcpRelayOpenPTY,
		},
		{
			ID: "host.terminal.relay.exec", Title: "在超级终端中转执行命令",
			Description: "在指定中转里执行一条命令并回传窗口内的输出。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindPty},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"relay_id":  strProp("中转标识（host.terminal.relay.open 返回）"),
				"command":   strProp("要执行的命令"),
				"wait_ms":   intProp("采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": intProp("单次返回的输出字节上限（缺省 65536）"),
			}, "relay_id", "command"),
			RiskCheck: func(args mcp.Args) (bool, string, error) {
				return commandRiskCheck(argString(args, "command"))
			},
			Executor: h.mcpRelayExecFor(termrelay.KindPTY),
		},
		{
			ID: "host.terminal.relay.read", Title: "读取超级终端中转输出",
			Description: "只读取中转里尚未取走的输出（不写入终端）。后门尚未接入时返回空输出，可稍后重试。",
			Category:    "主机管理", Risk: workersdk.RiskSafe, PermKey: PermHostView,
			RequiredKinds: []string{registry.KindPty},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"relay_id":  strProp("中转标识"),
				"wait_ms":   intProp("采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": intProp("单次返回的输出字节上限（缺省 65536）"),
			}, "relay_id"),
			Executor: h.mcpRelayReadFor(termrelay.KindPTY),
		},
		{
			ID: "host.terminal.relay.close", Title: "关闭超级终端中转",
			Description: "关闭并回收一条超级终端中转：断开 master 与终端节点的连接，并通知节点释放会话。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindPty},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"relay_id": strProp("中转标识"),
			}, "relay_id"),
			Executor: h.mcpRelayCloseFor(termrelay.KindPTY),
		},
		{
			ID: "host.terminal.relay.list", Title: "列出超级终端中转",
			Description: "列出本 key 名下的超级终端中转（标识、类型、主机、节点、最近使用时间与已采集字节数）。只读操作。",
			Category:    "主机管理", Risk: workersdk.RiskSafe, PermKey: PermHostView,
			RequiredKinds: []string{registry.KindPty},
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return map[string]interface{}{"relays": h.termRelay().ListKind(caller.KeyID, termrelay.KindPTY)}, nil
			},
		},
		{
			ID: "nc.relay.open", Title: "打开 NC 终端中转",
			Description: "为在线 NC 反弹主机打开一条终端中转：master 持操作员凭证直连 NC 节点并挂载终端，返回 relay_id 供后续 exec/read/close 使用。挂载即回放该主机的历史输出。返回不含任何凭证。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"nc_node": strProp("NC 监听器节点名（缺省取最早添加的节点）"),
				"host_id": strProp("NC 主机标识（nc.host.list 的 id）"),
			}, "host_id"),
			Executor: h.mcpRelayOpenNC,
		},
		{
			ID: "nc.relay.exec", Title: "在 NC 终端中转执行命令",
			Description: "在指定 NC 中转里执行一条命令并回传窗口内的输出。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"relay_id":  strProp("中转标识（nc.relay.open 返回）"),
				"command":   strProp("要执行的命令"),
				"wait_ms":   intProp("采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": intProp("单次返回的输出字节上限（缺省 65536）"),
			}, "relay_id", "command"),
			RiskCheck: func(args mcp.Args) (bool, string, error) {
				return commandRiskCheck(argString(args, "command"))
			},
			Executor: h.mcpRelayExecFor(termrelay.KindNC),
		},
		{
			ID: "nc.relay.read", Title: "读取 NC 终端中转输出",
			Description: "只读取 NC 中转里尚未取走的输出（不写入终端）。",
			Category:    "主机管理", Risk: workersdk.RiskSafe, PermKey: PermHostView,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"relay_id":  strProp("中转标识"),
				"wait_ms":   intProp("采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": intProp("单次返回的输出字节上限（缺省 65536）"),
			}, "relay_id"),
			Executor: h.mcpRelayReadFor(termrelay.KindNC),
		},
		{
			ID: "nc.relay.close", Title: "关闭 NC 终端中转",
			Description: "关闭并回收一条 NC 终端中转：断开 master 与 NC 节点的连接，释放该主机的终端占用。",
			Category:    "主机管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindNc},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"relay_id": strProp("中转标识"),
			}, "relay_id"),
			Executor: h.mcpRelayCloseFor(termrelay.KindNC),
		},
		{
			ID: "nc.relay.list", Title: "列出 NC 终端中转",
			Description: "列出本 key 名下的 NC 终端中转（标识、类型、主机、节点、最近使用时间与已采集字节数）。只读操作。",
			Category:    "主机管理", Risk: workersdk.RiskSafe, PermKey: PermHostView,
			RequiredKinds: []string{registry.KindNc},
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return map[string]interface{}{"relays": h.termRelay().ListKind(caller.KeyID, termrelay.KindNC)}, nil
			},
		},
	}
}

// mcpRelayOpenPTY 打开超级终端中转：复用控制台的 PTYTask 编排，再由 master 自持凭证接入。
func (h *Handler) mcpRelayOpenPTY(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	node := argString(args, "terminal_node")
	if node == "" {
		w, err := h.Registry.Default(registry.KindPty)
		if err != nil {
			return nil, fmt.Errorf("尚无已添加的终端节点")
		}
		node = w.Name
	}
	hostID := argString(args, "host_id")

	res, err := h.callInternal(caller, h.PTYTask, "/api/v1/c2/pty", nil, map[string]interface{}{
		"id": hostID, "worker": node, "exec": argString(args, "exec"),
	})
	if err != nil {
		return nil, err
	}
	var data struct {
		WsAddr        string `json:"ws_addr"`
		SessionID     string `json:"session_id"`
		OperatorToken string `json:"operator_token"`
	}
	if raw, ok := res["data"].(json.RawMessage); ok {
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, fmt.Errorf("终端会话信息解析失败")
		}
	}
	if data.WsAddr == "" || data.OperatorToken == "" {
		return nil, fmt.Errorf("终端节点返回的会话信息不完整")
	}

	meta := termrelay.Meta{
		Kind:      termrelay.KindPTY,
		KeyID:     caller.KeyID,
		Username:  caller.Username,
		HostID:    hostID,
		NodeName:  node,
		SessionID: data.SessionID,
		OnClose: func() {
			h.closePtySession(node, data.SessionID)
		},
	}
	relay, err := h.termRelay().Open(meta, data.WsAddr, data.OperatorToken)
	if err != nil {
		// 拨号失败时回收已铸发的会话，凭证不留在节点里。
		h.closePtySession(node, data.SessionID)
		return nil, err
	}
	h.auditAs(caller.Username, "", model.AuditActionPTYOpen, "host", hostID, hostID,
		"AI 中转打开超级终端会话（中转 "+relay.ID+"，终端节点 "+node+"）", true, "")
	return map[string]interface{}{
		"relay_id":  relay.ID,
		"kind":      string(termrelay.KindPTY),
		"host_id":   hostID,
		"node_name": node,
		"status":    "opened",
		"note":      "会话已建立，等待后门接入终端后即可执行命令并读取输出。",
	}, nil
}

// mcpRelayOpenNC 打开 NC 终端中转：复用控制台的 NcSession 编排，再由 master 自持凭证挂载。
func (h *Handler) mcpRelayOpenNC(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	node := argString(args, "nc_node")
	if node == "" {
		w, err := h.Registry.Default(registry.KindNc)
		if err != nil {
			return nil, fmt.Errorf("尚无已添加的 NC 监听器节点")
		}
		node = w.Name
	}
	hostID := argString(args, "host_id")

	res, err := h.callInternal(caller, h.NcSession, "/api/v1/c2/nc/session", nil, map[string]interface{}{
		"worker": node, "id": hostID,
	})
	if err != nil {
		return nil, err
	}
	var data struct {
		WsAddr        string `json:"ws_addr"`
		OperatorToken string `json:"operator_token"`
	}
	if raw, ok := res["data"].(json.RawMessage); ok {
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, fmt.Errorf("NC 会话信息解析失败")
		}
	}
	if data.WsAddr == "" || data.OperatorToken == "" {
		return nil, fmt.Errorf("NC 节点返回的会话信息不完整")
	}

	meta := termrelay.Meta{
		Kind:     termrelay.KindNC,
		KeyID:    caller.KeyID,
		Username: caller.Username,
		HostID:   hostID,
		NodeName: node,
	}
	relay, err := h.termRelay().Open(meta, data.WsAddr, data.OperatorToken)
	if err != nil {
		// NC 节点在铸发凭证时就预占了主机：master 挂载失败时节点可能根本没收到
		// 数据面连接，无从得知这次申请已作废，预占只能干等凭证 TTL 到期。
		// 主动请求节点释放，预占即刻解除，人工接入不必等。
		if h.releaseNcOccupancy(ctx, node, hostID, data.OperatorToken) {
			return nil, fmt.Errorf("打开 NC 终端中转失败：%v；本次申请预占的主机占用已释放，可立即重新接入", err)
		}
		return nil, fmt.Errorf("打开 NC 终端中转失败：%v；该主机终端已被本次申请预占，占用保留到节点侧凭证有效期结束（期间人工接入会提示已被占用）", err)
	}
	h.auditAs(caller.Username, "", model.AuditActionNcOpen, "nc_host", hostID, hostID,
		"AI 中转打开 NC 终端会话（中转 "+relay.ID+"，节点 "+node+"）", true, "")
	return map[string]interface{}{
		"relay_id":  relay.ID,
		"kind":      string(termrelay.KindNC),
		"host_id":   hostID,
		"node_name": node,
		"status":    "attached",
		"note":      "终端已挂载，可直接执行命令并读取输出（挂载时回放了历史输出）。",
	}, nil
}

// releaseNcOccupancy 释放 NC 节点上本次申请预占的主机占用，返回是否释放成功。
//
// 节点未实现释放调用的旧版本返回 UNIMPLEMENTED——按可选能力降级：不写台账离线
// 原因、不改变节点在线状态，只让调用方沿用「占用保留到凭证有效期结束」的提示。
func (h *Handler) releaseNcOccupancy(ctx context.Context, node, hostID, token string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallNcOptional(ctx, node, func(client pb.NcWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.ReleaseOperatorSession(ctx, &pb.ReleaseNcSessionReq{
			HostId: hostID, OperatorToken: token,
		})
		return callErr
	})
	if err != nil {
		return false
	}
	return ack != nil && ack.GetOk()
}

// relayOf 取本 key 名下的中转，并校验中转类型与工具族一致。
//
// 两族中转（超级终端 / NC 反弹终端）各有各的工具：串族执行会让审计里的
// 「在超级终端执行」与实际发生的终端对不上，也会让能力清单的语义失真。
func (h *Handler) relayOf(caller mcp.Caller, args mcp.Args, kind termrelay.Kind) (*termrelay.Relay, error) {
	relay, err := h.termRelay().Get(caller.KeyID, argString(args, "relay_id"))
	if err != nil {
		return nil, err
	}
	if relay.Kind != kind {
		return nil, fmt.Errorf("中转类型不匹配：该中转是 %s 中转，请用 %s 系列的中转工具", relay.Kind, kind)
	}
	return relay, nil
}

// mcpRelayExecFor 在中转里执行命令并回传窗口内的输出（按工具族绑定中转类型）。
func (h *Handler) mcpRelayExecFor(kind termrelay.Kind) mcp.Executor {
	return func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
		relay, err := h.relayOf(caller, args, kind)
		if err != nil {
			return nil, err
		}
		command := argString(args, "command")
		if command == "" {
			return nil, fmt.Errorf("command 不能为空")
		}
		out, err := relay.Exec(command, int(argIntDefault(args, "wait_ms", 3000)), int(argIntDefault(args, "max_bytes", 65536)))
		if err != nil {
			return nil, err
		}
		result := map[string]interface{}{
			"relay_id": relay.ID,
			"command":  command,
			"output":   out,
		}
		if out == "" {
			result["note"] = "采集窗口内没有新输出（后门可能尚未接入终端，或命令本身没有输出）。"
		}
		return result, nil
	}
}

// mcpRelayReadFor 读取中转里尚未取走的输出（按工具族绑定中转类型）。
func (h *Handler) mcpRelayReadFor(kind termrelay.Kind) mcp.Executor {
	return func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
		relay, err := h.relayOf(caller, args, kind)
		if err != nil {
			return nil, err
		}
		out, err := relay.Read(int(argIntDefault(args, "wait_ms", 3000)), int(argIntDefault(args, "max_bytes", 65536)))
		if err != nil {
			return nil, err
		}
		result := map[string]interface{}{
			"relay_id": relay.ID,
			"output":   out,
		}
		if out == "" {
			result["note"] = "没有待读取的输出。"
		}
		return result, nil
	}
}

// mcpRelayCloseFor 关闭并回收一条中转（按工具族绑定中转类型）。
func (h *Handler) mcpRelayCloseFor(kind termrelay.Kind) mcp.Executor {
	return func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
		relayID := argString(args, "relay_id")
		if _, err := h.relayOf(caller, args, kind); err != nil {
			return nil, err
		}
		if err := h.termRelay().Close(caller.KeyID, relayID); err != nil {
			return nil, err
		}
		return map[string]interface{}{"relay_id": relayID, "status": "closed"}, nil
	}
}
