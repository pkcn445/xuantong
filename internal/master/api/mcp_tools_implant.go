package api

import (
	"context"
	"net/url"
	"time"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/sdk/workersdk"
)

// implantMcpTools 返回后门生成器类 MCP 工具。
//
// 生成链路复用控制台编排：菜单由监听器节点给出，生成时按菜单键重新校验，
// 产物统一登记到文件节点的 trojan 桶。
func (h *Handler) implantMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "implant.menu", Title: "查询后门生成参数菜单",
			Description: "返回监听器节点的五段式生成参数菜单（目标系统、系统架构、编译选项、载荷生成、特殊参数），含禁用原因与默认值；菜单键可直接用于 implant.generate。依赖具备编译能力（自述 builder_v1）的监听器节点：未声明不阻断调用，缺工具链时菜单为全禁用并给出原因。",
			Category:    "后门生成器", Risk: workersdk.RiskSafe, PermKey: PermImplantView,
			RequiredKinds: []string{registry.KindListener},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"listener": {Type: "string", Description: "监听器节点名（缺省取最早添加）"},
				"os":       {Type: "string", Description: "目标系统（可空）", Enum: []string{"windows", "linux"}},
				"arch":     {Type: "string", Description: "目标架构（可空）", Enum: []string{"amd64", "386", "arm64"}},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				q := url.Values{}
				if name := argString(args, "listener"); name != "" {
					q.Set("worker", name)
				}
				return h.callInternal(caller, h.BuilderMenu, "/api/v1/c2/builder/menu", q, map[string]interface{}{
					"os": argString(args, "os"), "arch": argString(args, "arch"),
				})
			},
		},
		{
			ID: "implant.generate", Title: "生成后门载荷",
			Description: "按监听器节点的生成菜单生成后门产物并写入文件节点产物分区；响应带产物文件名、对象 key 与摘要。依赖具备编译能力（自述 builder_v1）的监听器节点与可达的文件管理节点。敏感载荷仍受 implant:danger 限制。",
			Category:    "后门生成器", Risk: workersdk.RiskNormal, PermKey: PermImplantOp,
			RequiredKinds: []string{registry.KindListener, registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"listener":  {Type: "string", Description: "监听器节点名"},
				"file_node": {Type: "string", Description: "文件管理节点名"},
				"os":        {Type: "string", Description: "目标系统", Enum: []string{"windows", "linux"}},
				"arch":      {Type: "string", Description: "目标架构", Enum: []string{"amd64", "386", "arm64"}},
				"payload":   {Type: "string", Description: "载荷类型键（取自 implant.menu）"},
				"compile":   {Type: "string", Description: "编译选项键（可空）"},
				"special":   {Type: "string", Description: "特殊参数（可空）"},
			}, "listener", "file_node", "os", "arch", "payload"),
			Timeout: 10 * time.Minute,
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				q := url.Values{}
				q.Set("worker", argString(args, "listener"))
				if fn := argString(args, "file_node"); fn != "" {
					q.Set("fileworker", fn)
				}
				opts := []string{}
				if c := argString(args, "compile"); c != "" {
					opts = append(opts, c)
				}
				return h.callInternal(caller, h.BuilderGenerate, "/api/v1/c2/builder/generate", q, map[string]interface{}{
					"payload":         argString(args, "payload"),
					"os":              argString(args, "os"),
					"arch":            argString(args, "arch"),
					"compile_options": opts,
					"special_params":  argString(args, "special"),
				})
			},
		},
		{
			ID: "implant.artifact.list", Title: "列出后门产物",
			Description: "列出文件节点中的后门产物元数据；同时给出删除用的记录 id 与下载用的 object_key（两者不得混用）。",
			Category:    "后门生成器", Risk: workersdk.RiskSafe, PermKey: PermImplantView,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.TrojanList, "/api/v1/c2/getalltrojan", fileQueryOf(argString(args, "file_node")), nil)
			},
		},
		{
			ID: "implant.artifact.delete", Title: "删除后门产物",
			Description: "删除文件节点中的后门产物元数据与字节内容；参数是列表给出的记录 id，不是下载用的 object_key。不可恢复，MCP 调用需人工审批。",
			Category:    "后门生成器", Risk: workersdk.RiskDangerous, PermKey: PermFileDanger,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名"},
				"id":        {Type: "string", Description: "产物元数据记录 id（implant.artifact.list 的 id）"},
			}, "file_node", "id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.TrojanDel, "/api/v1/c2/deltrojan", fileQueryOf(argString(args, "file_node")), map[string]interface{}{
					"id": argString(args, "id"),
				})
			},
		},
	}
}
