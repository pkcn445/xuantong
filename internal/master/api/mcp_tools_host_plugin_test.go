package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// TestMcpHostOps 覆盖新增的主机操作工具：确认任务类型与内容拼装正确，
// 危险操作走审批后才真正下发。
func TestMcpHostOps(t *testing.T) {
	h, _, httpFake := setupPtyTest(t)
	key := attachMcp(t, h)

	names := toolNames(t, h, key)
	for _, id := range []string{"host.exit", "host.remark", "host.settime", "host.clone",
		"host.exec", "host.file.zip", "host.dir.create", "host.file.rename", "host.tasklog.clear"} {
		if !names[id] {
			t.Fatalf("tools/list 缺少 %s", id)
		}
	}

	// 强制下线：危险操作，批准后才下发 0x001。
	text, isErr := callTool(t, h, key, "host.exit", map[string]any{"host_id": "host-1"})
	if isErr {
		t.Fatalf("host.exit 返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))

	mustCallTool(t, h, key, "host.remark", map[string]any{"host_id": "host-1", "remark": "lab"})
	httpFake.mu.Lock()
	remark := httpFake.remark
	httpFake.mu.Unlock()
	if remark != "lab" {
		t.Fatalf("主机备注未下发：%q", remark)
	}

	mustCallTool(t, h, key, "host.settime", map[string]any{"host_id": "host-1", "seconds": 5})
	mustCallTool(t, h, key, "host.exec", map[string]any{"host_id": "host-1", "path": "/bin/sh", "args": "-c id"})
	mustCallTool(t, h, key, "host.file.zip", map[string]any{"host_id": "host-1", "target_path": "/tmp/a", "save_name": "a.zip"})
	mustCallTool(t, h, key, "host.dir.create", map[string]any{"host_id": "host-1", "target_path": "/tmp", "dir_name": "d"})
	mustCallTool(t, h, key, "host.file.rename", map[string]any{"host_id": "host-1", "target_path": "/tmp/a", "new_name": "b"})

	// 进程克隆：危险操作，批准后才下发 0xA3。
	// 克隆要走完整的现场生成与一次性凭证编排，测试环境要补上文件节点；
	// 产物落点是操作员选定的文件管理节点，工具参数必须带上。
	httpFake.hostInfo = windowsHost()
	fileAddr := startInjectFileServer(t, &injectFakeFile{statOK: true, statSize: 123})
	if err := h.Registry.AddNode(registry.KindFile, "file-a", fileAddr, apiTestKey,
		injectFileMeta, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	text, isErr = callTool(t, h, key, "host.clone", map[string]any{
		"host_id": "host-1", "pid": 123, "fileworker": "file-a",
	})
	if isErr {
		t.Fatalf("host.clone 返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))

	// 清空任务日志：危险操作，批准后执行。
	text, isErr = callTool(t, h, key, "host.tasklog.clear", map[string]any{"host_id": "host-1"})
	if isErr {
		t.Fatalf("host.tasklog.clear 返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))
	httpFake.mu.Lock()
	cleared := httpFake.cleared
	httpFake.mu.Unlock()
	if !cleared {
		t.Fatal("批准后未清空任务日志")
	}

	// 克隆走异步编排：等后台把 0xA3 下发出去再断言任务内容。
	waitFor(t, "0xA3 下发", func() bool {
		return strings.Contains(strings.Join(httpFake.sentCommands(), "\n"), "0xA3|")
	})

	sent := strings.Join(httpFake.sentCommands(), "\n")
	for _, want := range []string{
		"0x001|", "0x002|5", "0xA3|9.9.9.9:27003|/c2/hpull|TOKEN|123|abc123",
		"0xB2|/bin/sh|-c id",
		"0xA9|/tmp/a,a.zip", "0xB1|/tmp/d", "0xB0|/tmp/a,/tmp/b",
	} {
		if !strings.Contains(sent, want) {
			t.Fatalf("缺少任务 %q：\n%s", want, sent)
		}
	}
}

// TestMcpPluginTools 覆盖插件列表、加工与加载（BOF / 非 BOF）。
func TestMcpPluginTools(t *testing.T) {
	fake := &fileOpFake{
		objectKey: "obj-upload",
		plugins: []*pb.FileMetaMsg{{
			Id: "pl-bof", Filename: "whoami.zip", Key: "obj-key",
			Extra: "whoami|bof|bof|1.0|me|打印当前用户|x64|credential_access",
			Manifest: `{"pluginname":"whoami","filetype":"bof","executor":"bof",` +
				`"arch":"x64","entry":"go","args":[{"name":"target","type":"Z","required":true}]}`,
		}, {
			Id: "pl-exe", Filename: "notepad.exe", Key: "obj-exe",
			Extra: "notepad|exe|cmd|1.0|me|记事本||other", Manifest: "",
		}},
	}
	h, _ := setupFileOpTest(t, fake)
	key := attachMcp(t, h)

	// 插件下发需要文件节点上报数据面地址。
	if err := model.DB.Model(&model.Worker{}).
		Where("kind = ? AND name = ?", registry.KindFile, "file-a").
		Update("meta_json", `{"public_addr_api":"1.2.3.4:27002","public_addr_beacon":"1.2.3.4:27003","features":["cred_handshake_v1"]}`).Error; err != nil {
		t.Fatalf("更新文件节点 meta 失败：%v", err)
	}

	httpFake := &addFakeHTTP{
		st:       &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"},
		hostInfo: &pb.HostInfoMsg{Id: "host-1", OsType: "windows", Cpu: "amd64", Online: true, Caps: "file_cred_v1"},
	}
	httpAddr, _ := startServerWithFake(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", httpAddr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加 http 节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")

	names := toolNames(t, h, key)
	for _, id := range []string{"plugin.list", "plugin.info", "plugin.load"} {
		if !names[id] {
			t.Fatalf("tools/list 缺少 %s", id)
		}
	}

	text := mustCallTool(t, h, key, "plugin.list", map[string]any{"file_node": "file-a"})
	if !strings.Contains(text, `"id":"pl-bof"`) || !strings.Contains(text, `"manifest":{`) {
		t.Fatalf("插件列表缺少元数据或 manifest：%s", text)
	}
	if !strings.Contains(text, `"category":"credential_access"`) || !strings.Contains(text, `"category_label":"凭据获取"`) {
		t.Fatalf("插件列表缺少分类元数据：%s", text)
	}

	// 分类过滤：规范 ID 与中文别名等价，非法分类必须报错而不是返回全量。
	text = mustCallTool(t, h, key, "plugin.list", map[string]any{"file_node": "file-a", "category": "credential_access"})
	if !strings.Contains(text, `"pl-bof"`) || strings.Contains(text, `"pl-exe"`) {
		t.Fatalf("按规范 ID 过滤结果不符：%s", text)
	}
	text = mustCallTool(t, h, key, "plugin.list", map[string]any{"file_node": "file-a", "category": "凭据获取"})
	if !strings.Contains(text, `"pl-bof"`) || strings.Contains(text, `"pl-exe"`) {
		t.Fatalf("按中文别名过滤结果不符：%s", text)
	}
	if _, isErr := callTool(t, h, key, "plugin.list", map[string]any{"file_node": "file-a", "category": "mystery"}); !isErr {
		t.Fatal("未知分类应返回错误")
	}

	// 缺 file_node：工具层参数校验直接拒绝（JSON-RPC 错误），不产生任何动作。
	missingArgs, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "plugin.load",
			"arguments": map[string]any{
				"host_id": "host-1", "plugin_id": "pl-bof",
				"params": map[string]any{"target": "cmd.exe"},
			},
		},
	})
	missingRes := mcpPost(t, h, key, string(missingArgs))
	errObj, hasErr := missingRes["error"]
	if !hasErr || !strings.Contains(fmt.Sprint(errObj), "file_node") {
		t.Fatalf("缺 file_node 应被参数校验拒绝：%v", missingRes)
	}

	mustCallTool(t, h, key, "plugin.info", map[string]any{"object_key": "temp-key"})
	fake.mu.Lock()
	processed := append([]string(nil), fake.processed...)
	fake.mu.Unlock()
	if len(processed) != 1 || processed[0] != "temp-key" {
		t.Fatalf("插件加工未下发：%v", processed)
	}

	// BOF：参数对象按 manifest 打包成 base64，任务内容不出现参数原文。
	text = mustCallTool(t, h, key, "plugin.load", map[string]any{
		"host_id": "host-1", "plugin_id": "pl-bof", "file_node": "file-a",
		"params": map[string]any{"target": "cmd.exe"},
	})
	if !strings.Contains(text, `"task_id"`) && !strings.Contains(text, "note") {
		t.Fatalf("插件加载响应缺少任务标识说明：%s", text)
	}
	sent := httpFake.sentCommands()
	if len(sent) != 1 {
		t.Fatalf("插件加载应下发 1 条任务：%v", sent)
	}
	// sentCommands 以 "类型|内容" 拼接，0xA8 内容共五段。
	parts := strings.Split(sent[0], "|")
	// 第 3 段是文件节点铸造的临时拉取凭据（不再是插件对象 key）。
	if len(parts) != 6 || parts[0] != "0xA8" || parts[1] != "1.2.3.4:27003" ||
		parts[2] != "AbCdEf1234567890" || parts[3] != "bof" || parts[4] != "go" {
		t.Fatalf("0xA8 内容不符：%s", sent[0])
	}
	encoded := parts[5]
	packed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(packed) == 0 {
		t.Fatalf("BOF 参数不是合法 base64：%s", sent[0])
	}
	// 参数正文与 base64 不得进入执行日志。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 100})
	for _, item := range logs.Items {
		if strings.Contains(item.Content, encoded) || strings.Contains(item.Content, "cmd.exe") {
			t.Fatalf("执行日志泄露 BOF 参数：%+v", item)
		}
	}

	// 非 BOF：参数字符串原样拼在最后一段。
	mustCallTool(t, h, key, "plugin.load", map[string]any{
		"host_id": "host-1", "plugin_id": "pl-exe", "file_node": "file-a", "arguments": "hello",
	})
	sent = httpFake.sentCommands()
	// 第 2 段是临时拉取凭据（不再是插件对象 key）。
	if len(sent) != 2 || !strings.HasSuffix(sent[1], "|AbCdEf1234567890|exe|cmd|hello") {
		t.Fatalf("非 BOF 插件参数未拼装：%v", sent)
	}
}

// TestMcpWorkerTools 覆盖节点添加/探活/回连地址/云函数/移除。
func TestMcpWorkerTools(t *testing.T) {
	h, key := setupBusinessMcp(t)
	fake := &addFakeHTTP{st: &pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
		MetaJson:   `{"public_addr":"1.2.3.4:27001","routes":["a","b","c","d","e","f"]}`,
		DetailJson: `{"system":{"os":"Ubuntu 22.04"}}`,
	}}
	addr, port := startServerWithFake(t, fake)

	text := mustCallTool(t, h, key, "worker.add", map[string]any{
		"ip": "127.0.0.1", "port": port, "access_key": apiTestKey, "remark": "lab",
	})
	if !strings.Contains(text, `"name":"node-a"`) {
		t.Fatalf("添加节点响应异常：%s", text)
	}
	if w, err := model.GetWorker(registry.KindListener, "node-a"); err != nil || w.Addr != addr {
		t.Fatalf("节点未写入台账：%+v %v", w, err)
	}

	// 接入密钥不得进入执行日志。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 100})
	for _, item := range logs.Items {
		if strings.Contains(item.Content, apiTestKey) || strings.Contains(item.Message, apiTestKey) {
			t.Fatalf("执行日志泄露接入密钥：%+v", item)
		}
	}

	text = mustCallTool(t, h, key, "platform.worker.list", map[string]any{"kind": "listener"})
	if !strings.Contains(text, `"name":"node-a"`) {
		t.Fatalf("按类型过滤节点列表异常：%s", text)
	}

	text = mustCallTool(t, h, key, "worker.server.get", map[string]any{"listener": "node-a"})
	if !strings.Contains(text, `"server_addr":"1.2.3.4"`) {
		t.Fatalf("回连地址查询异常：%s", text)
	}

	mustCallTool(t, h, key, "worker.server.set", map[string]any{
		"listener": "node-a", "ip": "5.6.7.8", "port": 27002,
	})
	fake.mu.Lock()
	modAddr := fake.modAddr
	fake.mu.Unlock()
	if modAddr != "5.6.7.8:27002" {
		t.Fatalf("回连地址未下发：%q", modAddr)
	}

	mustCallTool(t, h, key, "worker.yunfunc.set", map[string]any{"yun": "https://yun.example"})
	text = mustCallTool(t, h, key, "worker.yunfunc.get", map[string]any{})
	if !strings.Contains(text, "https://yun.example") {
		t.Fatalf("云函数地址未更新：%s", text)
	}

	text = mustCallTool(t, h, key, "worker.probe", map[string]any{"kind": "listener", "name": "node-a"})
	if !strings.Contains(text, `"name":"node-a"`) {
		t.Fatalf("探活响应异常：%s", text)
	}

	text, isErr := callTool(t, h, key, "worker.remove", map[string]any{"kind": "listener", "name": "node-a"})
	if isErr {
		t.Fatalf("移除节点返回错误：%s", text)
	}
	approve(t, h, interceptedApproval(t, text))
	if _, err := model.GetWorker(registry.KindListener, "node-a"); err == nil {
		t.Fatal("批准后节点未从台账移除")
	}
}
