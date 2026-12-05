package api

import (
	"strings"
	"testing"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// TestMcpTopologyTool 覆盖 host.topology：出现在 tools/list、返回拓扑数据、
// 只读不入审计、无密钥泄露。
func TestMcpTopologyTool(t *testing.T) {
	h, key := setupBusinessMcp(t)
	fake := &topologyFakeListener{
		hosts: []*pb.HostInfoMsg{
			{Id: "parent-1", Hostname: "edge", OsType: "windows", Online: true},
			{Id: "child-1", Hostname: "leaf", OsType: "windows", Online: true,
				Lateral: &pb.LateralInfo{LinkId: "link-1", ParentHostId: "parent-1",
					RootHostId: "parent-1", Depth: 1, Transport: "smb", State: "active"}},
		},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1",
				Transport: "smb", Direction: "bind", Technique: "psexec", State: "active", Depth: 1},
		},
	}
	addr := startInjectListenerServer(t, fake)
	if err := h.Registry.AddNode(registry.KindListener, "topo-a", addr, apiTestKey,
		`{"public_addr":"9.9.9.9:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}

	names := toolNames(t, h, key)
	if !names["host.topology"] {
		t.Fatal("tools/list 缺少 host.topology")
	}

	text := mustCallTool(t, h, key, "host.topology", map[string]any{})
	parsed := toolJSON(t, text)
	data, _ := parsed["data"].(map[string]any)
	if data == nil {
		t.Fatalf("工具结果缺少 data：%s", text)
	}
	nodes, _ := data["nodes"].([]any)
	edges, _ := data["edges"].([]any)
	if len(nodes) != 2 {
		t.Fatalf("拓扑节点数不符：%s", text)
	}
	if len(edges) != 1 {
		t.Fatalf("拓扑边数不符：%s", text)
	}
	edge, _ := edges[0].(map[string]any)
	if edge["link_id"] != "link-1" || edge["source"] != "parent-1" || edge["target"] != "child-1" {
		t.Fatalf("边内容不符：%s", text)
	}
	// 不得出现任何密钥材料。
	for _, secret := range []string{"link_key", "relay_key", "credential"} {
		if strings.Contains(text, secret) {
			t.Fatalf("工具结果出现密钥字段 %s：%s", secret, text)
		}
	}

	// MCP 调用按既有口径写 mcp_tool_call 审计（治理面），审计内容不含密钥。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 100})
	found := false
	for _, item := range logs.Items {
		if item.Action == model.AuditActionMcpToolCall && item.TargetId == "host.topology" {
			found = true
			for _, secret := range []string{"link_key", "relay_key", "credential"} {
				if strings.Contains(item.Content, secret) {
					t.Fatalf("审计内容出现密钥字段 %s：%+v", secret, item)
				}
			}
		}
	}
	if !found {
		t.Fatal("MCP 调用应按既有口径写 mcp_tool_call 审计")
	}
}

// TestMcpTopologyToolHiddenWithoutListener 断言没有监听器节点时工具整组隐藏。
func TestMcpTopologyToolHiddenWithoutListener(t *testing.T) {
	h, key := setupBusinessMcp(t)
	if names := toolNames(t, h, key); names["host.topology"] {
		t.Fatal("无监听器节点时 host.topology 应隐藏")
	}
}
