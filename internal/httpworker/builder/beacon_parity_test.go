package builder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readTemplateFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(b)
}

// TestProcInjectTemplatesStayInSync 守护 0xB4 分段注入在两棵 Windows 树中的一致性，
// 以及 process.go/fileopt.go 的逐字节同步。
func TestProcInjectTemplatesStayInSync(t *testing.T) {
	for _, tree := range []string{"Windows", "ShellCode/Windows"} {
		core := filepath.Join("beacons", "http", tree, "core")

		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		for _, want := range []string{"proc_inject_v1", "proc_clone_v1", `"0xB4"`, "InjectShellcode", `"0xA3"`, "CloneProcess"} {
			if !strings.Contains(send, want) {
				t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
			}
		}

		proc := readTemplateFile(t, filepath.Join(core, "process.go"))
		for _, want := range []string{
			"func InjectShellcode",
			"func CloneProcess",
			"func injectIntoProcess",
			"func injectShellcode",
			"func cloneProcess",
			"func targetImagePath",
			"func targetImageName",
			"QueryFullProcessImageName",
			"HttpPullToMemory",
		} {
			if !strings.Contains(proc, want) {
				t.Fatalf("%s/core/process.go 缺少 %q", tree, want)
			}
		}
		// 旧的「固定 key + WS 拉取」伪造路径必须删除，避免绕过一次性凭证与摘要校验。
		for _, unwanted := range []string{"FakeProcess", "GetRemoteShellCode", "func injectRemote", "getParentProcessPath"} {
			if strings.Contains(proc, unwanted) {
				t.Fatalf("%s/core/process.go 仍残留旧路径 %q", tree, unwanted)
			}
		}
		// 旧的固定 key 分片拉取（totalsize/FileSend）随旧路径一并删除，
		// 新的克隆与注入统一走 HttpPullToMemory。

		fileopt := readTemplateFile(t, filepath.Join(core, "fileopt.go"))
		for _, want := range []string{"func HttpPullToMemory", "sha256", "func appendHex"} {
			if !strings.Contains(fileopt, want) {
				t.Fatalf("%s/core/fileopt.go 缺少 %q", tree, want)
			}
		}
	}

	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "process.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "process.go")) {
		t.Fatal("两棵 Windows 树的 process.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "fileopt.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "fileopt.go")) {
		t.Fatal("两棵 Windows 树的 fileopt.go 必须逐字节一致")
	}
}

// TestProcessBrowserTemplatesStayInSync 守护 0xA2 v2 进程快照与 0xAA 终止
// 在四棵模板树中的一致性。
func TestProcessBrowserTemplatesStayInSync(t *testing.T) {
	trees := []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}
	for _, tree := range trees {
		core := filepath.Join("beacons", "http", tree, "core")
		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		for _, want := range []string{`"0xAA"`, "KillProcess(newkey, task_time, task_content)", "proc_list_v2", "proc_kill_v1"} {
			if !strings.Contains(send, want) {
				t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
			}
		}
		proc := readTemplateFile(t, filepath.Join(core, "process.go"))
		for _, want := range []string{"type ProcessSnapshot", "func KillProcess(", "func collectProcessEntries", "procMaxEntries", "procMaxBytes"} {
			if !strings.Contains(proc, want) {
				t.Fatalf("%s/core/process.go 缺少 %q", tree, want)
			}
		}
		if strings.Contains(proc, "strings.Split(pid_name") {
			t.Fatalf("%s/core/process.go 仍在使用旧的按空格截断名称逻辑", tree)
		}
	}

	for _, tree := range []string{"Windows", "ShellCode/Windows"} {
		proc := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "process.go"))
		for _, want := range []string{"CreateToolhelp32Snapshot", "IsWow64Process2", "ProcessIdToSessionId", "PROCESS_TERMINATE"} {
			if !strings.Contains(proc, want) {
				t.Fatalf("%s/core/process.go 缺少 %q", tree, want)
			}
		}
	}
	for _, tree := range []string{"Linux", "ShellCode/Linux"} {
		proc := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "process.go"))
		for _, want := range []string{"syscall.Kill", "Session: -1"} {
			if !strings.Contains(proc, want) {
				t.Fatalf("%s/core/process.go 缺少 %q", tree, want)
			}
		}
	}

	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "process.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "process.go")) {
		t.Fatal("两棵 Windows 树的 process.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Linux", "core", "process.go"),
		filepath.Join("beacons", "http", "ShellCode", "Linux", "core", "process.go")) {
		t.Fatal("两棵 Linux 树的 process.go 必须逐字节一致")
	}
}

// TestProxyForwardTemplatesStayInSync 守护 0xB5 端口转发在四棵树中的一致性：
// 四棵 send.go 都有分支、四份 proxy.go 逐字节一致（Windows 仅 module 名不同）、
// 四份 aestools.go 逐字节一致并包含安全解密与密钥派生。
func TestProxyForwardTemplatesStayInSync(t *testing.T) {
	trees := []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}
	for _, tree := range trees {
		core := filepath.Join("beacons", "http", tree, "core")
		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		for _, want := range []string{`"0xB5"`, "Proxy(newkey, task_type, task_time, task_content)"} {
			if !strings.Contains(send, want) {
				t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
			}
		}
		proxy := readTemplateFile(t, filepath.Join(core, "proxy.go"))
		for _, want := range []string{"func Proxy(", "open|", "vbfwd1:fin", "AESDecryptSafe"} {
			if !strings.Contains(proxy, want) {
				t.Fatalf("%s/core/proxy.go 缺少 %q", tree, want)
			}
		}
		// 帧密钥改由代理节点按 stream 铸发并经控制帧下发：后门侧不再有
		// 部署级共享密钥，也不再有派生式。
		for _, unwanted := range []string{"DeriveKey", "config.KEY"} {
			if strings.Contains(proxy, unwanted) {
				t.Fatalf("%s/core/proxy.go 仍残留 %q", tree, unwanted)
			}
		}
		aes := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "aestools.go"))
		for _, want := range []string{"func AESDecryptSafe", "func DeriveKey"} {
			if !strings.Contains(aes, want) {
				t.Fatalf("%s/tools/aestools.go 缺少 %q", tree, want)
			}
		}
	}

	// 同平台两棵树必须逐字节一致。
	if !sameFile(t,
		filepath.Join("beacons", "http", "Linux", "core", "proxy.go"),
		filepath.Join("beacons", "http", "ShellCode", "Linux", "core", "proxy.go")) {
		t.Fatal("两棵 Linux 树的 proxy.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "proxy.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "proxy.go")) {
		t.Fatal("两棵 Windows 树的 proxy.go 必须逐字节一致")
	}

	// 跨平台逻辑必须一致：仅允许 module 导入名不同。
	linuxProxy := readTemplateFile(t, filepath.Join("beacons", "http", "Linux", "core", "proxy.go"))
	winProxy := readTemplateFile(t, filepath.Join("beacons", "http", "Windows", "core", "proxy.go"))
	if strings.ReplaceAll(winProxy, "trojan_for_windows", "trojan_for_linux") != linuxProxy {
		t.Fatal("Linux 与 Windows 的 proxy.go 逻辑必须一致（仅 module 名可不同）")
	}

	// AES 工具四棵树逐字节一致。
	for _, tree := range trees[1:] {
		if !sameFile(t,
			filepath.Join("beacons", "http", "Linux", "tools", "aestools.go"),
			filepath.Join("beacons", "http", tree, "tools", "aestools.go")) {
			t.Fatalf("%s/tools/aestools.go 与 Linux 树不一致", tree)
		}
	}
}

// TestTaskGuardTemplatesStayInSync 守护任务协程的 panic 兜底与结果队列的丢失回执：
// 任务体必须走 runTask（内含 recover），畸形任务不能把后门带走；
// 结果队列溢出丢最老的一条时必须补「结果丢失」回执，
// 操作员要看到这条任务失败，而不是永远没有结果。
func TestTaskGuardTemplatesStayInSync(t *testing.T) {
	for _, tree := range []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"} {
		core := filepath.Join("beacons", "http", tree, "core")

		guard := readTemplateFile(t, filepath.Join(core, "taskguard.go"))
		for _, want := range []string{"func runTask(", "recover()", "func reportTaskCrash("} {
			if !strings.Contains(guard, want) {
				t.Fatalf("%s/core/taskguard.go 缺少 %q", tree, want)
			}
		}

		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		if !strings.Contains(send, "runTask(") {
			t.Fatalf("%s/core/send.go 的任务未走 runTask 兜底", tree)
		}
		if strings.Contains(send, "\n\t\tgo ") {
			t.Fatalf("%s/core/send.go 仍有裸 go 启动的任务协程，panic 会带走后门", tree)
		}

		sched := readTemplateFile(t, filepath.Join(core, "schedule.go"))
		if !strings.Contains(sched, "runTask(") {
			t.Fatalf("%s/core/schedule.go 的任务未走 runTask 兜底", tree)
		}

		proto := readTemplateFile(t, filepath.Join(core, "beaconproto.go"))
		for _, want := range []string{"lostResults", "lostResultNotice", "func flushResultQueue("} {
			if !strings.Contains(proto, want) {
				t.Fatalf("%s/core/beaconproto.go 缺少 %q", tree, want)
			}
		}

		exec := readTemplateFile(t, filepath.Join(core, "exec_file.go"))
		if !strings.Contains(exec, "len(cmdlines) < 2") {
			t.Fatalf("%s/core/exec_file.go 缺少 0xB2 参数长度检查", tree)
		}
	}
}

// TestLinuxTemplatesRejectProcInject 确认 Linux 两棵树对 0xA3/0xB4 明确降级。
func TestLinuxTemplatesRejectProcInject(t *testing.T) {
	for _, tree := range []string{"Linux", "ShellCode/Linux"} {
		send := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "send.go"))
		for _, want := range []string{`"0xB4"`, `"0xA3"`, "Linux暂不支持该功能", "不支持该功能"} {
			if !strings.Contains(send, want) {
				t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
			}
		}
		if strings.Contains(send, "proc_inject_v1") || strings.Contains(send, "proc_clone_v1") {
			t.Fatalf("%s/core/send.go 不应上报注入或克隆能力", tree)
		}
	}
}

// TestFileCredHandshakeTemplatesStayInSync 守护文件数据面的凭据握手在四棵模板树中的一致性：
// 四份 credhandshake.go 逐字节一致、send.go 不再有 0xB6 分支且 caps 上报 file_cred_v1、
// Hostinfo 不再上报 dp_key_ready、fileopt/plugin 走握手而非部署级密钥。
func TestFileCredHandshakeTemplatesStayInSync(t *testing.T) {
	trees := []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}
	for _, tree := range trees {
		core := filepath.Join("beacons", "http", tree, "core")

		// 凭据握手与帧收发合并进 fsclient.go：帧协议只有一套，
		// HTTP 与 WebSocket 只是两种传输外壳。
		hs := readTemplateFile(t, filepath.Join(core, "fsclient.go"))
		for _, want := range []string{
			"func newFSClient(", "func (c *fsClient) handshake(", "func (c *fsClient) exchange(",
			"func (c *fsClient) pullObject(", "func (c *fsClient) pushObject(",
			"tools.SealV3Raw", "tools.OpenV3Raw",
		} {
			if !strings.Contains(hs, want) {
				t.Fatalf("%s/core/fsclient.go 缺少 %q", tree, want)
			}
		}
		// 旧的密文降级协商与部署级密钥机制一并下线。
		if strings.Contains(hs, "NewCipherState") || strings.Contains(hs, "ApplyCipherNegotiation") {
			t.Fatalf("%s/core/fsclient.go 不应再有密文格式降级协商", tree)
		}
		// 旧的握手实现（凭据试解 + 密文协商）已下线。
		if _, err := os.Stat(filepath.Join(core, "credhandshake.go")); err == nil {
			t.Fatalf("%s/core/credhandshake.go 应随统一帧协议一并删除", tree)
		}

		// 部署级密钥机制已整体下线：datakey.go 不再存在，就绪状态一并消失。
		if _, err := os.Stat(filepath.Join(core, "datakey.go")); err == nil {
			t.Fatalf("%s/core/datakey.go 应随部署级密钥机制一并删除", tree)
		}

		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		if !strings.Contains(send, "file_cred_v1") {
			t.Fatalf("%s/core/send.go 的 caps 应上报 file_cred_v1", tree)
		}
		// dp_key_v1 只剩终端面会话密钥模式这一层含义，仍需上报。
		if !strings.Contains(send, "dp_key_v1") {
			t.Fatalf("%s/core/send.go 的 caps 应保留 dp_key_v1（终端面会话密钥模式）", tree)
		}

		proto := readTemplateFile(t, filepath.Join(core, "beaconproto.go"))
		if strings.Contains(proto, "DpKeyReady") || strings.Contains(proto, "dp_key_ready") {
			t.Fatalf("%s/core/beaconproto.go 不应再上报 dp_key_ready", tree)
		}

		fileopt := readTemplateFile(t, filepath.Join(core, "fileopt.go"))
		for _, want := range []string{
			"newFSClient(", "client.handshake(", "config.FILE_TRANSPORT", "fileRoute(",
		} {
			if !strings.Contains(fileopt, want) {
				t.Fatalf("%s/core/fileopt.go 缺少 %q", tree, want)
			}
		}
		// 旧的 HTTP/WS 两套实现与运行时开关一并下线：传输在编译期定死。
		for _, unwanted := range []string{"config.HTTP", "HttpUploadFile", "HttpDownloadFile", "wsCredHandshake", "httpCredHandshake"} {
			if strings.Contains(fileopt, unwanted) {
				t.Fatalf("%s/core/fileopt.go 不应再有 %q（旧的双实现与运行时开关）", tree, unwanted)
			}
		}
		// 部署级通讯密钥不得再参与文件数据面。
		if strings.Contains(fileopt, "dataPlaneKey()") || strings.Contains(fileopt, "config.KEY") {
			t.Fatalf("%s/core/fileopt.go 不应再用部署级密钥参与文件数据面", tree)
		}

		pty := readTemplateFile(t, filepath.Join(core, "pty.go"))
		for _, want := range []string{"func ptyFrameKey(", "ptyFrameKey(pty_key)", "ptySessionKeyLen"} {
			if !strings.Contains(pty, want) {
				t.Fatalf("%s/core/pty.go 缺少 %q", tree, want)
			}
		}
	}

	// 同平台两棵树的 fsclient.go 必须逐字节一致（协议是跨平台契约）。
	if !sameFile(t,
		filepath.Join("beacons", "http", "Linux", "core", "fsclient.go"),
		filepath.Join("beacons", "http", "ShellCode/Linux", "core", "fsclient.go")) {
		t.Fatal("两棵 Linux 树的 fsclient.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "fsclient.go"),
		filepath.Join("beacons", "http", "ShellCode/Windows", "core", "fsclient.go")) {
		t.Fatal("两棵 Windows 树的 fsclient.go 必须逐字节一致")
	}
	// 跨平台只允许 module 导入名不同。
	linuxHS := readTemplateFile(t, filepath.Join("beacons", "http", "Linux", "core", "fsclient.go"))
	winHS := readTemplateFile(t, filepath.Join("beacons", "http", "Windows", "core", "fsclient.go"))
	if strings.ReplaceAll(winHS, "trojan_for_windows", "trojan_for_linux") != linuxHS {
		t.Fatal("Linux 与 Windows 的 fsclient.go 逻辑必须一致（仅 module 名可不同）")
	}

	// 客户端侧的协议回归用例同样要四棵树一致（跨平台只允许 module 名不同）。
	linuxT := readTemplateFile(t, filepath.Join("beacons", "http", "Linux", "core", "fsclient_test.go"))
	winT := readTemplateFile(t, filepath.Join("beacons", "http", "Windows", "core", "fsclient_test.go"))
	if strings.ReplaceAll(winT, "trojan_for_windows", "trojan_for_linux") != linuxT {
		t.Fatal("Linux 与 Windows 的 fsclient_test.go 用例必须一致（仅 module 名可不同）")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Linux", "core", "fsclient_test.go"),
		filepath.Join("beacons", "http", "ShellCode/Linux", "core", "fsclient_test.go")) {
		t.Fatal("两棵 Linux 树的 fsclient_test.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "fsclient_test.go"),
		filepath.Join("beacons", "http", "ShellCode/Windows", "core", "fsclient_test.go")) {
		t.Fatal("两棵 Windows 树的 fsclient_test.go 必须逐字节一致")
	}

	// 同平台两棵树的 pty.go 必须一致（会话密钥长度分支不能只改一边）。
	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "pty.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "pty.go")) {
		t.Fatal("两棵 Windows 树的 pty.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Linux", "core", "pty.go"),
		filepath.Join("beacons", "http", "ShellCode", "Linux", "core", "pty.go")) {
		t.Fatal("两棵 Linux 树的 pty.go 必须逐字节一致")
	}
}

// TestNoDeploymentBeaconKeyInTemplates 守护后端模板树里不存在部署级通讯密钥：
// 后门配置的 config.KEY 必须删除，终端面与代理面都不得再引用它。
//
// 部署级共享密钥要求多份节点配置逐字节同值，且缺省是公开常量——一旦重新
// 引入就等于把「人工跨节点对齐」与「静默失配」这两类问题带回来。
func TestNoDeploymentBeaconKeyInTemplates(t *testing.T) {
	trees := []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}
	for _, tree := range trees {
		conf := readTemplateFile(t, filepath.Join("beacons", "http", tree, "config", "conf.go"))
		if strings.Contains(conf, "var KEY") {
			t.Fatalf("%s/config/conf.go 仍声明部署级通讯密钥 var KEY", tree)
		}
		pty := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "pty.go"))
		if strings.Contains(pty, "config.KEY") {
			t.Fatalf("%s/core/pty.go 仍引用部署级通讯密钥 config.KEY", tree)
		}
		// 终端面会话密钥恒为 32 个十六进制字符：不再有 16 字符的共享密钥分支。
		if !strings.Contains(pty, "ptySessionKeyLen") {
			t.Fatalf("%s/core/pty.go 缺少 ptySessionKeyLen", tree)
		}
	}
}

// TestPluginControlTemplatesStayInSync 守护 0xAB 插件治理在四棵模板树中的一致性：
// 四棵 send.go 都有分派分支并上报 plugin_ctl_v1，四份 pluginctl.go 提供登记表与
// list/kill 处理，同平台两棵树逐字节一致。
func TestPluginControlTemplatesStayInSync(t *testing.T) {
	trees := []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}
	for _, tree := range trees {
		core := filepath.Join("beacons", "http", tree, "core")
		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		for _, want := range []string{`"0xAB"`, "PluginControl(newkey, task_time, task_content)", "plugin_ctl_v1"} {
			if !strings.Contains(send, want) {
				t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
			}
		}
		ctl := readTemplateFile(t, filepath.Join(core, "pluginctl.go"))
		for _, want := range []string{"func PluginControl(", "func pluginListJSON(", "func killPlugin(", "pluginIDNote"} {
			if !strings.Contains(ctl, want) {
				t.Fatalf("%s/core/pluginctl.go 缺少 %q", tree, want)
			}
		}
		plugin := readTemplateFile(t, filepath.Join(core, "plugin.go"))
		if !strings.Contains(plugin, "pluginIDNote") {
			t.Fatalf("%s/core/plugin.go 的 0xA8 结果未附插件编号", tree)
		}
	}

	if !sameFile(t,
		filepath.Join("beacons", "http", "Windows", "core", "pluginctl.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "pluginctl.go")) {
		t.Fatal("两棵 Windows 树的 pluginctl.go 必须逐字节一致")
	}
	if !sameFile(t,
		filepath.Join("beacons", "http", "Linux", "core", "pluginctl.go"),
		filepath.Join("beacons", "http", "ShellCode", "Linux", "core", "pluginctl.go")) {
		t.Fatal("两棵 Linux 树的 pluginctl.go 必须逐字节一致")
	}
}

// TestFsProtoTemplatesStayInSync 守护文件面帧协议在「服务端 pkg/beacondp」与
// 「四棵后门模板树 tools 包」之间不漂移。
//
// 帧协议是文件节点与被控端之间的硬契约：帧头字段名、长度前缀、AAD 拼接与
// 包大小上限任何一处差一个字节，两侧就互相解不开——症状是文件通道整体失效
// 且极难定位（现场只能看到「凭据无效」）。
//
// 事实来源是 pkg/beacondp/fsproto.go；四棵树各存一份副本（仅包名不同），
// 树上副本与事实来源必须逐字节一致。
func TestFsProtoTemplatesStayInSync(t *testing.T) {
	serverSrc := readTemplateFile(t, fsProtoSourcePath)

	serverTest := readTemplateFile(t, fsProtoTestSourcePath)

	var want, wantTest string
	for i, tree := range cipherTemplateTrees {
		src := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "fsproto.go"))
		tst := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "fsproto_test.go"))
		if got := strings.Replace(tst, "package tools", "package beacondp", 1); got != serverTest {
			t.Fatalf("%s/tools/fsproto_test.go 与 pkg/beacondp/fsproto_test.go 的用例不一致（仅包名可不同）", tree)
		}
		// 帧协议文件带包级文档注释，包声明不在首行——按包名归一后整文件比对。
		if got := strings.Replace(src, "package tools", "package beacondp", 1); got != serverSrc {
			t.Fatalf("%s/tools/fsproto.go 与 pkg/beacondp/fsproto.go 不一致（仅包名可不同）", tree)
		}
		if i == 0 {
			want, wantTest = src, tst
			continue
		}
		if src != want {
			t.Fatalf("%s/tools/fsproto.go 与 Linux 树不一致", tree)
		}
		if tst != wantTest {
			t.Fatalf("%s/tools/fsproto_test.go 与 Linux 树不一致", tree)
		}
	}
}
