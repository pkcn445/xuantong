package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"xuantong/internal/master/registry"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// toolsListSnapshotPath 是 tools/list 快照文件的位置。
const toolsListSnapshotPath = "testdata/mcp_tools_list.snapshot.json"

// TestMcpToolsListSnapshot 锁定 tools/list 的输出。
//
// 工具注册逻辑按 platform / host / file / implant 拆分到四个文件后，
// 工具集合、标题描述与参数 schema 不得发生意外漂移：拆分只是搬家，
// 不是改协议。快照比对的是真实 MCP 端点的 tools/list 响应（含权限与
// 节点能力过滤），不是内部注册表的直接遍历。
//
// 更新快照：UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot
func TestMcpToolsListSnapshot(t *testing.T) {
	h, key := setupToolsListEnv(t)

	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	if errObj, ok := res["error"]; ok {
		t.Fatalf("tools/list 失败：%v", errObj)
	}
	result, _ := res["result"].(map[string]any)
	if result == nil {
		t.Fatalf("响应缺少 result：%+v", res)
	}
	tools, _ := result["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("tools/list 为空：%+v", result)
	}

	// 归一化：按工具顺序输出「名称 + 描述 + 参数 schema」，schema 用紧凑 JSON。
	type entry struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"inputSchema"`
	}
	normalized := make([]entry, 0, len(tools))
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatalf("序列化工具项失败：%v", err)
		}
		var e entry
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatalf("解析工具项失败：%v", err)
		}
		if len(e.InputSchema) == 0 {
			t.Fatalf("工具 %s 缺少 inputSchema", e.Name)
		}
		normalized = append(normalized, e)
	}
	snapshot, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		t.Fatalf("序列化快照失败：%v", err)
	}
	snapshot = append(snapshot, '\n')

	path := filepath.Join(".", toolsListSnapshotPath)
	if os.Getenv("UPDATE_SNAPSHOT") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("创建快照目录失败：%v", err)
		}
		if err := os.WriteFile(path, snapshot, 0o644); err != nil {
			t.Fatalf("写快照失败：%v", err)
		}
		t.Logf("已更新快照：%s（%d 个工具）", path, len(normalized))
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取快照失败（首次运行请用 UPDATE_SNAPSHOT=1 生成）：%v", err)
	}
	if string(want) != string(snapshot) {
		// Windows 上 Git 可能按 core.autocrlf 把快照检出为 CRLF，
		// 而 UPDATE_SNAPSHOT 写出 LF；比对前统一换行，避免平台差异误报。
		wantNorm := bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
		gotNorm := bytes.ReplaceAll(snapshot, []byte("\r\n"), []byte("\n"))
		if string(wantNorm) == string(gotNorm) {
			return
		}
		t.Fatalf("tools/list 输出与快照不一致：\n--- 期望 ---\n%s\n--- 实际 ---\n%s\n（确属预期变更请用 UPDATE_SNAPSHOT=1 更新快照）",
			string(want), string(snapshot))
	}
}

// TestMcpToolsListGroupsRegistered 断言四个注册文件各自贡献了工具：
// 拆分后不能出现「整组漏注册」这种只在运行期才暴露的回归。
func TestMcpToolsListGroupsRegistered(t *testing.T) {
	h, key := setupToolsListEnv(t)

	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	result, _ := res["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	names := map[string]bool{}
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		names[name] = true
	}

	groups := map[string][]string{
		"platform": {"platform.worker.list", "platform.dashboard", "platform.sysinfo"},
		"worker": {"worker.add", "worker.remove", "worker.probe", "worker.server.get",
			"worker.server.set", "worker.yunfunc.get", "worker.yunfunc.set"},
		"host": {"host.list", "host.cmd", "host.task.get", "host.file.upload", "host.file.download",
			"host.exit", "host.remark", "host.settime", "host.clone", "host.exec",
			"host.file.zip", "host.dir.create", "host.file.rename", "host.tasklog.clear",
			"host.plugin.list", "host.plugin.kill"},
		"file": {"file.store.list", "file.store.upload", "file.store.register", "file.object.grant",
			"file.curlkey.create", "file.curlkey.list", "file.curlkey.revoke", "host.file.dispatch"},
		"plugin":  {"plugin.list", "plugin.info", "plugin.load"},
		"implant": {"implant.menu", "implant.generate", "implant.artifact.list", "implant.artifact.delete"},
		"log":     {"log.system.list", "log.audit.list", "log.audit.clear"},
		"admin":   {"user.list", "user.add", "role.list", "role.add", "role.perm.catalog"},
		"mcp":     {"mcp.status", "mcp.stats", "mcp.setting", "mcp.key.list", "mcp.key.add", "mcp.key.del", "mcp.approval.decide"},
	}
	for group, ids := range groups {
		for _, id := range ids {
			if !names[id] {
				t.Fatalf("%s 分组的工具 %s 未出现在 tools/list 中", group, id)
			}
		}
	}

	// 拆分不得产生重复 id。
	seen := map[string]bool{}
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		if seen[name] {
			t.Fatalf("tools/list 出现重复工具：%s", name)
		}
		seen[name] = true
	}
}

// TestMcpToolsListHiddenWithoutNodes 断言依赖节点的工具在台账为空时隐藏，
// 平台级工具仍可见（拆分没有改变可见性语义）。
func TestMcpToolsListHiddenWithoutNodes(t *testing.T) {
	h, key := setupToolsListEnv(t)
	// 清空台账里的节点：只保留平台级工具。
	h.Registry.Delete(registry.KindListener, "node-a")
	h.Registry.Delete(registry.KindFile, "file-a")

	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	result, _ := res["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	names := map[string]bool{}
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		names[name] = true
	}
	if !names["platform.worker.list"] || !names["platform.dashboard"] {
		t.Fatalf("平台级工具应始终可见：%v", names)
	}
	for _, hidden := range []string{"host.cmd", "file.store.list", "implant.menu"} {
		if names[hidden] {
			t.Fatalf("无节点时工具 %s 应隐藏", hidden)
		}
	}
}

// setupToolsListEnv 装配一个带监听器节点与文件节点的 MCP 服务环境，
// 并返回一把绑定管理员的明文 key。
func setupToolsListEnv(t *testing.T) (*Handler, string) {
	t.Helper()
	h, _ := setupFileOpTest(t, &fileOpFake{objectKey: "obj-snapshot"})
	h.Cfg = &config.Config{Keys: config.Keys{SecureKey: apiSecureKey}}
	if _, err := h.NewMcpServer("test"); err != nil {
		t.Fatalf("装配 MCP 服务失败：%v", err)
	}
	if err := model.SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存服务开关失败：%v", err)
	}
	httpFake := &implantFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	addr := startImplantFakeServer(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		"{}", "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听节点失败：%v", err)
	}
	plain := "McpKeySnapshot1234"
	if err := model.CreateMcpKey(&model.McpKey{
		Id: "k-snapshot", KeyCipher: crypto.AESEncrypt(plain, apiSecureKey),
		BoundUsername: "admin", CreatedBy: "admin", CreatedAt: time.Now().Unix(), Enabled: true,
	}); err != nil {
		t.Fatalf("创建 MCP key 失败：%v", err)
	}
	return h, plain
}

// TestMcpToolCount 断言注册工具总数（文档口径同步）。
func TestMcpToolCount(t *testing.T) {
	h, key := setupToolsListEnv(t)
	res := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	result, _ := res["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	if len(tools) < 79 {
		t.Fatalf("工具数回退：%d", len(tools))
	}
}
