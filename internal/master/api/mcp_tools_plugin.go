package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/sdk/pluginsdk"
	"xuantong/sdk/workersdk"
)

// pluginMcpTools 返回插件管理类 MCP 工具。
//
// 插件登记与加工在文件节点完成（temp zip → plugin 桶 + manifest），下发经主机
// 归属的监听器节点走 0xA8。BOF 参数是 manifest 驱动的自由结构，工具用 object
// 参数接收，由 master 的插件 SDK 校验与打包；参数正文不进执行日志。
func (h *Handler) pluginMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "plugin.list", Title: "列出插件",
			Description: "列出文件节点已登记的插件元数据（插件名、文件类型、分类、执行方式、版本、作者、说明与 manifest）。可用 category 按分类过滤；分类取值为 privilege_escalation / lateral_movement / credential_access / persistence / proxy / other。只读操作。",
			Category:    "插件管理", Risk: workersdk.RiskSafe, PermKey: PermFileView,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(withPaging(map[string]workersdk.CapabilityParamProperty{
				"file_node": strProp("文件管理节点名（缺省取最早添加的节点）"),
				"category":  strProp("按插件分类过滤（规范 ID 或别名，如 credential_access / 凭据获取；缺省不过滤）"),
			})),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				category := argString(args, "category")
				if category != "" {
					normalized := pluginsdk.NormalizeCategory(category)
					if normalized == "" {
						return nil, fmt.Errorf("未知的插件分类 %q（可选：%s）", category, pluginsdk.CategoryListText())
					}
					category = normalized
				}
				res, err := h.callInternal(caller, h.PluginList, "/api/v1/c2/getallplugin",
					fileQueryOf(argString(args, "file_node")), nil)
				if err != nil {
					return nil, err
				}
				if category != "" {
					res = filterPluginDataByCategory(res, category)
				}
				return paginateWithDefault(res, args, 100), nil
			},
		},
		{
			ID: "plugin.info", Title: "加工插件包",
			Description: "把已上传到 temp 分区的插件 zip 解包、校验并登记为插件（0xA8 的取件来源）。加工会删除 temp 对象；对象 key 来自 file.object.grant(bucket=temp, direction=push)。插件包应在 config.json 声明 category（平台对缺省/未知分类按 other 受理）。",
			Category:    "插件管理", Risk: workersdk.RiskNormal, PermKey: PermFileDanger,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node":  strProp("文件管理节点名（缺省取最早添加的节点）"),
				"object_key": strProp("temp 分区对象 key（push 授权返回）"),
			}, "object_key"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.PluginInfo, "/api/v1/c2/plugininfo",
					fileQueryOf(argString(args, "file_node")), map[string]interface{}{
						"filetime": argString(args, "object_key"),
					})
			},
		},
		{
			ID: "plugin.load", Title: "让主机加载插件",
			Description: "让在线主机加载已登记的插件（0xA8）：必须用 file_node 指定插件取件来源的文件管理节点；BOF 插件按 manifest 打包 params 后内存加载；非 BOF 插件用 arguments 传字符串参数。master 下发前会校验节点、主机平台、插件对象与参数，全部通过才下发。",
			Category:    "插件管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			RequiredKinds: []string{registry.KindListener, registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"host_id":   strProp("主机标识"),
				"plugin_id": strProp("插件元数据 id（plugin.list 的 id）"),
				"file_node": strProp("文件管理节点名（插件登记/取件来源，必填）"),
				"params":    {Type: "object", Description: "BOF 参数对象（键为 manifest 声明的参数名）"},
				"arguments": strProp("非 BOF 插件的参数字符串"),
			}, "host_id", "plugin_id", "file_node"),
			AuditArgs: func(args mcp.Args) string {
				summary := fmt.Sprintf(`{"host_id":%q,"plugin_id":%q,"file_node":%q`,
					argString(args, "host_id"), argString(args, "plugin_id"), argString(args, "file_node"))
				if _, ok := args["params"]; ok {
					summary += `,"params":"<已省略参数正文>"}`
				} else if argString(args, "arguments") != "" {
					summary += `,"arguments":"<已省略参数正文>"}`
				} else {
					summary += "}"
				}
				return summary
			},
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				body := map[string]interface{}{
					"hostid":     argString(args, "host_id"),
					"pluginid":   argString(args, "plugin_id"),
					"fileworker": argString(args, "file_node"),
				}
				_, hasParams := args["params"]
				arguments := argString(args, "arguments")
				if hasParams && arguments != "" {
					return nil, fmt.Errorf("params 与 arguments 只能二选一")
				}
				if arguments != "" {
					body["params"] = arguments
				} else if hasParams {
					body["params"] = args["params"]
				}
				res, err := h.callInternalFields(caller, h.PluginLoad, "/api/v1/c2/loadplugin",
					nil, body, "task_id")
				if err != nil {
					return nil, err
				}
				return taskResult(res), nil
			},
		},
	}
}

// filterPluginDataByCategory 按分类过滤控制台插件列表响应（data 是 json.RawMessage）。
//
// 分类字段已由 master 的 PluginList 归一为规范 ID；这里只做比较，不再维护映射。
func filterPluginDataByCategory(res map[string]interface{}, category string) map[string]interface{} {
	list, ok := dataListOf(res)
	if !ok {
		return res
	}
	out := make([]json.RawMessage, 0, len(list))
	for _, raw := range list {
		var item map[string]interface{}
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		if got, _ := item["category"].(string); strings.EqualFold(got, category) {
			out = append(out, raw)
		}
	}
	if encoded, err := json.Marshal(out); err == nil {
		res["data"] = json.RawMessage(encoded)
	}
	return res
}
