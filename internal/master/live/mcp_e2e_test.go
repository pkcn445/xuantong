//go:build integration

package live

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// runDir 是本机六节点联调环境（配置、数据库与密钥都在这里）。
const runDir = "/tmp/xt-run"

// masterListen / masterRPCListen 是本次联调用的一次性 master 监听地址。
//
// 刻意避开操作员控制台（:8080/:7900）与依赖它的联调节点，测试进程也不与
// 正在使用的 master 共用库文件。
const (
	masterListen    = "127.0.0.1:18081"
	masterRPCListen = "127.0.0.1:17901"
)

// workerSpec 描述一个联调节点的配置位置。
type workerSpec struct {
	Kind string // http / pty / file / nc / proxy
	File string // 相对 /tmp/xt-run 的配置路径
}

var workerSpecs = []workerSpec{
	{Kind: "http", File: "http/http_bind_worker.json"},
	{Kind: "pty", File: "pty/pty_worker.json"},
	{Kind: "file", File: "file/fileworker.json"},
	{Kind: "nc", File: "nc/nc_worker.json"},
	{Kind: "proxy", File: "proxy/proxy_worker.json"},
}

// workerConfig 只取联调所需的字段（接入密钥仅驻留内存，绝不打印）。
type workerConfig struct {
	Name      string `json:"name"`
	RPCListen string `json:"rpc_listen"`
	Keys      struct {
		AccessKey string `json:"access_key"`
	} `json:"keys"`
}

// liveNode 是添加到一次性 master 台账里的联调节点。
type liveNode struct {
	Kind      string
	Name      string
	RPCListen string
	AccessKey string
}

// grantInfo 是文件对象直传凭据（凭据只在内存里使用，不打印）。
type grantInfo struct {
	Credential string
	APIAddr    string
	ObjectKey  string
}

// taskRecord 是 host.task.get 的归一化结果。
type taskRecord struct {
	TaskID      string
	Type        string
	Action      string
	Summary     string
	TaskContent string
	Result      string
	TaskTime    int64
}

// e2eState 在用例之间传递阶段产物与清理所需的句柄。
type e2eState struct {
	console *consoleClient
	mcp     *mcpClient
	bigHTTP *http.Client
	genHTTP *http.Client

	tmpDir     string
	logPath    string
	cfg        *config.Config
	adminPwd   string
	mcpKey     string
	nodes      map[string]*liveNode // kind -> node
	httpName   string
	fileNode   string
	baseline   map[string]bool // 上线前已存在的主机 id
	syncSeen   map[string]bool // 回传前已存在的 sync 记录 id
	hostID     string
	objectKey  string // 生成的产物对象 key
	artifactID string // 产物元数据记录 id（删除用）
	genSha256  string
	genFile    string

	fileRecordID string // file 桶上传记录 id（清理用）
	syncRecordID string // sync 桶回传记录 id（清理用）

	// 敏感信息扫描用：直传 token 只驻留内存用于比对，绝不打印。
	marker      string
	markerB64   string
	approvalID  string
	grantTokens []string

	beaconCancel context.CancelFunc
	beaconDone   chan struct{}
	masterStop   func()
}

// TestLiveMcpCoreWorkflows 是任务 6.3 的六节点联调用例。
//
// 覆盖：同秒双命令精确取回、上传→登记→投递→回传→grant 下载 SHA-256 一致、
// 菜单→生成→列表→下载→删除闭环、双节点工具在单节点台账下隐藏，
// 以及执行日志留痕与敏感信息零命中。
func TestLiveMcpCoreWorkflows(t *testing.T) {
	if testing.Short() {
		t.Skip("集成用例，-short 下跳过")
	}
	if _, err := os.Stat(runDir); err != nil {
		t.Skipf("本机联调目录不存在（%s），跳过：%v", runDir, err)
	}

	root := repoRoot(t)
	st := &e2eState{
		nodes:    map[string]*liveNode{},
		baseline: map[string]bool{},
		syncSeen: map[string]bool{},
	}
	st.tmpDir = t.TempDir()
	st.bigHTTP = &http.Client{Timeout: 5 * time.Minute}
	st.genHTTP = &http.Client{Timeout: 12 * time.Minute}
	st.mcp = &mcpClient{key: "", client: &http.Client{Timeout: 60 * time.Second}}

	// 一次性 master：临时目录里编译、独立配置与库，绝不触碰操作员在用的 master。
	masterBin := filepath.Join(st.tmpDir, "xuantong-master")
	build := exec.Command("go", "build", "-mod=vendor", "-o", masterBin, "./cmd/master")
	build.Dir = root
	build.Env = os.Environ()
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译 master 失败：%v\n%s", err, out)
	}

	st.cfg = config.Default()
	st.cfg.Master.Listen = masterListen
	st.st.cfg.Master.DB = filepath.Join(st.tmpDir, "master-it.db")
	st.cfg.RPC.CertDir = filepath.Join(st.tmpDir, "certs")
	cfgPath := filepath.Join(st.tmpDir, "master.json")
	if err := st.cfg.Save(cfgPath); err != nil {
		t.Fatalf("写一次性 master 配置失败：%v", err)
	}
	st.adminPwd = "it-" + util.RandomKey(12)

	logFile, err := os.Create(filepath.Join(st.tmpDir, "master.log"))
	if err != nil {
		t.Fatalf("创建 master 日志失败：%v", err)
	}
	st.logPath = logFile.Name()
	masterCmd := exec.Command(masterBin, "--config", cfgPath, "--admin-password", st.adminPwd)
	masterCmd.Dir = st.tmpDir
	masterCmd.Stdout = logFile
	masterCmd.Stderr = logFile
	if err := masterCmd.Start(); err != nil {
		t.Fatalf("启动一次性 master 失败：%v", err)
	}
	masterDone := make(chan struct{})
	go func() { _ = masterCmd.Wait(); close(masterDone) }()
	st.masterStop = func() {
		_ = masterCmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-masterDone:
		case <-time.After(10 * time.Second):
			_ = masterCmd.Process.Kill()
			<-masterDone
		}
		_ = logFile.Close()
	}
	// 统一清理：顺序固定为「停后门 → 移除联调主机 → 删除联调文件 → 停 master」。
	t.Cleanup(func() { st.cleanup(t) })

	waitPort(t, masterListen, 30*time.Second)
	st.console = &consoleClient{base: "http://" + masterListen, client: &http.Client{Timeout: 30 * time.Second}}

	// 登录一次性 master。
	login := st.console.mustPost(t, "/api/v1/login", map[string]any{
		"username": "admin", "password": st.adminPwd, "ip": "127.0.0.1",
	})
	st.console.token = asString(asMap(login["data"])["token"])
	if st.console.token == "" {
		t.Fatalf("登录一次性 master 未取得会话令牌")
	}

	// 通过控制台 API 添加正在运行的五类节点（与操作员添加节点同一条链路）。
	for _, spec := range workerSpecs {
		raw, err := os.ReadFile(filepath.Join(runDir, spec.File))
		if err != nil {
			t.Fatalf("读取 %s 节点配置失败：%v", spec.Kind, err)
		}
		var wc workerConfig
		if err := json.Unmarshal(raw, &wc); err != nil {
			t.Fatalf("解析 %s 节点配置失败：%v", spec.Kind, err)
		}
		host, port, err := net.SplitHostPort(wc.RPCListen)
		if err != nil || port == "" {
			t.Fatalf("%s 节点 rpc_listen 非法：%q", spec.Kind, wc.RPCListen)
		}
		dialHost := host
		if dialHost == "" || dialHost == "0.0.0.0" || dialHost == "::" {
			dialHost = "127.0.0.1"
		}
		node := &liveNode{Kind: spec.Kind, Name: wc.Name, RPCListen: wc.RPCListen, AccessKey: wc.Keys.AccessKey}
		st.console.mustAddWorker(t, dialHost, port, node.AccessKey)
		st.nodes[spec.Kind] = node
	}
	if st.nodes["http"] == nil || st.nodes["file"] == nil {
		t.Fatalf("联调环境缺少 http 或 file 节点配置")
	}
	st.httpName = st.nodes["http"].Name
	st.fileNode = st.nodes["file"].Name

	// 测试专用 MCP key 与服务开关直接落一次性库：这是测试夹具，
	// 不是操作员控制台上的 key 管理动作，也不会出现在联调环境之外的任何库里。
	if _, err := model.Connect(st.cfg.Master.DB, false); err != nil {
		t.Fatalf("打开一次性 master 库失败：%v", err)
	}
	if err := model.SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("开启一次性 master 的 MCP 服务失败：%v", err)
	}
	st.mcpKey = "Mcp" + util.RandomKey(13)
	if err := model.CreateMcpKey(&model.McpKey{
		Id: util.CreateUUID(), KeyCipher: crypto.AESEncrypt(st.mcpKey, st.cfg.Keys.SecureKey),
		BoundUsername: "admin", Remark: "mcp-e2e", CreatedBy: "admin",
		CreatedAt: time.Now().Unix(), Enabled: true,
	}); err != nil {
		t.Fatalf("写入测试 MCP key 失败：%v", err)
	}
	st.mcp.base = "http://" + masterListen + "/mcp"
	st.mcp.key = st.mcpKey

	t.Run("工具目录与生成菜单", func(t *testing.T) { st.testCatalogAndMenu(t) })
	t.Run("同秒双命令精确取回", func(t *testing.T) { st.testSameSecondCommands(t) })
	t.Run("文件上传投递回传与直传下载", func(t *testing.T) { st.testFileCycle(t) })
	t.Run("产物列表下载与删除审批闭环", func(t *testing.T) { st.testArtifactLifecycle(t) })
	t.Run("单节点台账隐藏双节点工具", func(t *testing.T) { st.testKindDependency(t) })
	t.Run("审计留痕与敏感信息扫描", func(t *testing.T) { st.testAuditAndSecrets(t) })
}

// ---------- 子场景 ----------

// testCatalogAndMenu 验证 tools/list 的双节点工具可见，且菜单五段齐备、
// 菜单键可直接驱动生成（生成产物同时是后续主机上线的载荷）。
func (st *e2eState) testCatalogAndMenu(t *testing.T) {
	names := st.mcp.toolNames(t)
	for _, want := range []string{
		"host.cmd", "host.task.get", "host.file.upload", "host.file.download",
		"file.store.upload", "file.store.register", "file.object.grant", "host.file.dispatch",
		"file.curlkey.create", "file.curlkey.list", "file.curlkey.revoke",
		"implant.menu", "implant.generate", "implant.artifact.list", "implant.artifact.delete",
		"mcp.approval.status",
	} {
		if !names[want] {
			t.Fatalf("工具 %s 未出现在 tools/list 中（当前 %d 个）", want, len(names))
		}
	}
	t.Logf("tools/list 可见工具 %d 个，双节点工具齐备", len(names))

	menu := st.mcp.callJSON(t, "implant.menu", map[string]any{
		"listener": st.httpName, "os": "linux", "arch": "amd64",
	})
	data := asMap(menu["data"])
	menuBody := asMap(data["menu"])
	for _, section := range []string{"target_os", "target_arch", "compile_options", "payload_generation", "special_params"} {
		if asMap(menuBody[section]) == nil {
			t.Fatalf("生成菜单缺少段 %s", section)
		}
	}
	if enabled, found := menuOptionEnabled(menuBody, "payload_generation", "trojan"); !found || !enabled {
		t.Fatalf("linux/amd64 菜单未启用 trojan 载荷")
	}
	if enabled, found := menuOptionEnabled(menuBody, "compile_options", "nocgo"); !found || !enabled {
		t.Fatalf("linux/amd64 菜单未启用 nocgo 编译选项")
	}

	gen := st.mcp.callJSONWith(t, st.genHTTP, "implant.generate", map[string]any{
		"listener": st.httpName, "file_node": st.fileNode,
		"os": "linux", "arch": "amd64", "payload": "trojan", "compile": "nocgo",
	})
	genData := asMap(gen["data"])
	st.objectKey = asString(genData["object_key"])
	st.genSha256 = asString(genData["sha256"])
	st.genFile = asString(genData["filename"])
	if st.objectKey == "" || st.genSha256 == "" {
		t.Fatalf("生成响应缺少对象 key 或摘要：%v", genData)
	}
	t.Logf("生成产物 filename=%s object_key=%s sha256=%s size=%v",
		st.genFile, st.objectKey, st.genSha256, genData["size_bytes"])
}

// testSameSecondCommands 在同一秒内对同一主机下发两条命令，
// 用各自 task_id 精确取回，断言结果不串写且任务时间同秒。
func (st *e2eState) testSameSecondCommands(t *testing.T) {
	st.launchBeaconAndWaitOnline(t)

	marker := util.RandomKey(6)
	sameSecond := false
	var first, second taskRecord
	for attempt := 1; attempt <= 5 && !sameSecond; attempt++ {
		// 回显里是 echo 的输出，不含命令前缀，断言用输出标记而非整条命令。
		outA := fmt.Sprintf("E2E_A_%s_%d", marker, attempt)
		outB := fmt.Sprintf("E2E_B_%s_%d", marker, attempt)
		cmdA := "echo " + outA
		cmdB := "echo " + outB
		ra := st.mcp.callJSON(t, "host.cmd", map[string]any{"host_id": st.hostID, "command": cmdA})
		rb := st.mcp.callJSON(t, "host.cmd", map[string]any{"host_id": st.hostID, "command": cmdB})
		idA := asString(ra["task_id"])
		idB := asString(rb["task_id"])
		if idA == "" || idB == "" {
			t.Fatalf("任务标识缺失：A=%q B=%q", idA, idB)
		}
		if idA == idB {
			t.Fatalf("两条命令分配到同一任务标识：%s", idA)
		}

		first = st.waitTask(t, idA)
		second = st.waitTask(t, idB)

		if first.TaskTime == second.TaskTime {
			sameSecond = true
			if !strings.Contains(first.Result, outA) || strings.Contains(first.Result, outB) {
				t.Fatalf("任务 A 结果串写：%q", first.Result)
			}
			if !strings.Contains(second.Result, outB) || strings.Contains(second.Result, outA) {
				t.Fatalf("任务 B 结果串写：%q", second.Result)
			}
		} else {
			t.Logf("第 %d 次未落在同一秒（A=%d B=%d），重试", attempt, first.TaskTime, second.TaskTime)
		}
	}
	if !sameSecond {
		t.Fatalf("连续 5 次都未能把两条命令排进同一秒，无法验证同秒精确取回")
	}
	t.Logf("同秒双命令：task_time=%d，task_id A=%s B=%s 各自取回且互不串写",
		first.TaskTime, first.TaskID, second.TaskID)
}

// testFileCycle 覆盖上传→登记→投递→主机落地→回传→授权下载的 SHA-256 闭环。
func (st *e2eState) testFileCycle(t *testing.T) {
	if st.objectKey == "" {
		t.Skip("前置生成未完成，跳过文件闭环")
	}
	if st.hostID == "" {
		st.launchBeaconAndWaitOnline(t)
	}
	marker := "E2E_SECRET_MARKER_" + util.RandomKey(6)

	// 内容里嵌入可检索标记（偏移与长度都对齐 3 字节，保证其 Base64 在整串中连续出现）。
	content := make([]byte, (1<<20)+(32<<10))
	if _, err := cryptorand.Read(content); err != nil {
		t.Fatalf("生成测试内容失败：%v", err)
	}
	const markerOffset = 4098 // 4098 % 3 == 0
	copy(content[markerOffset:], marker)
	b64 := base64.StdEncoding.EncodeToString(content)
	b64Marker := base64.StdEncoding.EncodeToString([]byte(marker))

	up := st.mcp.callJSONWith(t, st.bigHTTP, "file.store.upload", map[string]any{
		"file_node": st.fileNode, "filename": "e2e_payload.bin", "content_base64": b64,
	})
	// file.store.upload 的执行器直接返回结果对象（不套 data 字段）。
	objectKey := asString(up["object_key"])
	if objectKey == "" {
		t.Fatalf("上传响应缺少对象 key：%v", up)
	}

	// 登记的元数据在 file 桶可见。
	storeList := st.mcp.callJSON(t, "file.store.list", map[string]any{"file_node": st.fileNode})
	rec := findRecord(asList(storeList["data"]), func(item map[string]any) bool {
		return asString(item["path"]) == objectKey || asString(item["id"]) == objectKey
	})
	if rec == nil {
		t.Fatalf("上传后 file 桶未找到对象 %s", objectKey)
	}
	st.fileRecordID = asString(rec["id"])

	// 投递到主机：后门凭 0xA5 直连文件节点取件。
	dropDir := filepath.Join(st.tmpDir, "drop")
	if err := os.MkdirAll(dropDir, 0o755); err != nil {
		t.Fatalf("创建落地目录失败：%v", err)
	}
	disp := st.mcp.callJSON(t, "host.file.dispatch", map[string]any{
		"file_node": st.fileNode, "object_key": objectKey,
		"host_id": st.hostID, "target_dir": dropDir, "filename": "e2e_payload.bin",
	})
	dispTask := asString(disp["task_id"])
	if dispTask == "" {
		t.Fatalf("投递响应缺少任务标识：%v", disp)
	}
	dispRec := st.waitTask(t, dispTask)
	if !strings.Contains(dispRec.Result, "上传成功") {
		t.Fatalf("投递任务未成功：%q", dispRec.Result)
	}
	localPath := filepath.Join(dropDir, "e2e_payload.bin")
	local, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("主机落地文件不可读：%v", err)
	}
	wantSum := sha256Hex(content)
	if got := sha256Hex(local); got != wantSum {
		t.Fatalf("投递后落地文件摘要不一致：want %s got %s", wantSum, got)
	}
	t.Logf("投递落地：%s sha256=%s", localPath, wantSum)

	// 从主机回传：0xA6 把文件推到 sync 桶。
	down := st.mcp.callJSON(t, "host.file.download", map[string]any{
		"host_id": st.hostID, "file_node": st.fileNode, "path": localPath,
	})
	downTask := asString(down["task_id"])
	downRec := st.waitTask(t, downTask)
	if !strings.Contains(downRec.Result, "下载成功") {
		t.Fatalf("回传任务未成功：%q", downRec.Result)
	}

	// sync 桶里找到本次回传的记录（按 id 排除测试前已存在的记录）。
	var syncRec map[string]any
	waitFor(t, 60*time.Second, 2*time.Second, "回传记录出现在 sync 桶", func() (bool, string) {
		list := st.mcp.callJSON(t, "file.sync.list", map[string]any{"file_node": st.fileNode})
		for _, item := range asList(list["data"]) {
			m := asMap(item)
			id := asString(m["id"])
			if st.syncSeen[id] || asString(m["filename"]) != "e2e_payload.bin" {
				continue
			}
			syncRec = m
			return true, ""
		}
		return false, "尚未出现"
	})
	st.syncRecordID = asString(syncRec["id"])
	syncKey := asString(syncRec["path"])
	if syncKey == "" {
		t.Fatalf("回传记录缺少对象 key：%v", syncRec)
	}

	// 申请 sync 桶下载凭证并直连文件节点取回字节。
	grant := st.mcp.grant(t, "sync", "pull", syncKey)
	st.grantTokens = append(st.grantTokens, grant.Credential)
	back := st.download(t, grant)
	if got := sha256Hex(back); got != wantSum {
		t.Fatalf("直传下载摘要不一致：want %s got %s", wantSum, got)
	}
	t.Logf("回传→grant 下载 SHA-256 一致：%s（对象 %s）", wantSum, syncKey)

	// 记录标记，供敏感信息扫描使用。
	st.marker = marker
	st.markerB64 = b64Marker
}

// testArtifactLifecycle 覆盖 列表→授权下载→删除（危险审批）闭环。
func (st *e2eState) testArtifactLifecycle(t *testing.T) {
	if st.objectKey == "" {
		t.Skip("前置生成未完成，跳过产物闭环")
	}

	// 列表同时给出删除用记录 id 与下载用对象 key。
	list := st.mcp.callJSON(t, "implant.artifact.list", map[string]any{"file_node": st.fileNode})
	rec := findRecord(asList(list["data"]), func(item map[string]any) bool {
		return asString(item["object_key"]) == st.objectKey
	})
	if rec == nil {
		t.Fatalf("产物列表未找到对象 %s", st.objectKey)
	}
	// 删除按记录 id、下载按对象 key，两者由列表分别给出（值允许相同：
	// 文件节点的 trojan 记录以对象 key 作主键，但调用方不得混用字段）。
	st.artifactID = asString(rec["id"])
	grantKey := asString(rec["object_key"])
	if st.artifactID == "" || grantKey == "" {
		t.Fatalf("产物列表缺少删除标识或下载标识：%v", rec)
	}

	// 按列表给出的对象 key 授权下载，摘要与生成响应一致。
	grant := st.mcp.grant(t, "trojan", "pull", grantKey)
	st.grantTokens = append(st.grantTokens, grant.Credential)
	artifact := st.download(t, grant)
	if got := sha256Hex(artifact); got != st.genSha256 {
		t.Fatalf("产物下载摘要与生成响应不一致：want %s got %s", st.genSha256, got)
	}
	t.Logf("产物下载 SHA-256 与生成响应一致：%s", st.genSha256)

	// 删除是危险操作：先被拦截，再由一次性 master 的控制台审批执行。
	text, isErr := st.mcp.callText(t, st.mcp.client, "implant.artifact.delete", map[string]any{
		"file_node": st.fileNode, "id": st.artifactID,
	})
	if isErr {
		t.Fatalf("删除调用应被拦截而不是执行失败：%s", text)
	}
	approvalID := approvalIDOf(text)
	if approvalID == "" {
		t.Fatalf("拦截响应未返回 approval_id：%s", text)
	}

	st.console.mustPost(t, "/api/v1/mcp/approval/decide", map[string]any{
		"id": approvalID, "decision": "approve", "message": "integration e2e",
	})
	var status string
	waitFor(t, 30*time.Second, 1*time.Second, "审批状态变为 approved", func() (bool, string) {
		view := st.mcp.callJSON(t, "mcp.approval.status", map[string]any{"approval_id": approvalID})
		status = asString(view["status"])
		if status == model.McpApprovalApproved {
			if _, ok := view["result"]; !ok {
				t.Fatalf("批准的审批记录缺少执行结果：%v", view)
			}
			return true, ""
		}
		return false, status
	})

	// 删除生效：列表里不再有该记录。
	list = st.mcp.callJSON(t, "implant.artifact.list", map[string]any{"file_node": st.fileNode})
	if hit := findRecord(asList(list["data"]), func(item map[string]any) bool {
		return asString(item["id"]) == st.artifactID
	}); hit != nil {
		t.Fatalf("审批执行后产物记录仍在：%v", hit)
	}
	t.Logf("产物删除闭环完成：approval_id=%s status=%s", approvalID, status)
	st.approvalID = approvalID
}

// testKindDependency 验证台账缺少 file 节点时，依赖双节点的工具整组隐藏；
// 重新添加后恢复可见。
func (st *e2eState) testKindDependency(t *testing.T) {
	fileNode := st.nodes["file"]
	st.console.mustPost(t, "/api/v1/c2/worker/remove", map[string]any{
		"kind": "file", "name": fileNode.Name,
	})
	// 无论断言是否失败，都在本子场景结束时把节点加回去（后续清理要用）。
	t.Cleanup(func() { st.addNode(t, fileNode) })

	hidden := []string{
		"implant.generate", "implant.artifact.list", "implant.artifact.delete",
		"host.file.upload", "host.file.download", "host.file.dispatch",
		"file.store.list", "file.store.upload", "file.object.grant",
		"file.curlkey.create", "file.curlkey.list", "file.curlkey.revoke",
	}
	names := st.mcp.toolNames(t)
	for _, id := range hidden {
		if names[id] {
			t.Fatalf("file 节点已移除，双节点工具 %s 仍可见", id)
		}
	}
	for _, id := range []string{"host.cmd", "implant.menu", "platform.worker.list"} {
		if !names[id] {
			t.Fatalf("仅依赖监听器节点的工具 %s 不应被隐藏", id)
		}
	}

	st.addNode(t, fileNode)
	names = st.mcp.toolNames(t)
	for _, id := range hidden {
		if !names[id] {
			t.Fatalf("file 节点重新添加后工具 %s 仍未恢复", id)
		}
	}
	t.Logf("单 file 节点台账冲突验证：移除 file 节点后 %d 个双节点工具隐藏，重新添加后恢复可见", len(hidden))
}

// testAuditAndSecrets 校验执行日志留痕符合预期，并做敏感信息扫描。
func (st *e2eState) testAuditAndSecrets(t *testing.T) {
	// ① 留痕：命令以完整参数入执行日志；危险操作拦截与批准各一条。
	var logs []map[string]any
	if err := model.DB.Table("user_opt_log").Find(&logs).Error; err != nil {
		t.Fatalf("读取执行日志失败：%v", err)
	}
	hasCmd, hasIntercept, hasApprove := false, false, false
	for _, row := range logs {
		action := asString(row["action"])
		content := asString(row["content"])
		switch action {
		case model.AuditActionMcpToolCall:
			if strings.Contains(content, "E2E_A_") && strings.Contains(content, "host.cmd") {
				hasCmd = true
			}
		case model.AuditActionMcpIntercept:
			if st.approvalID != "" && strings.Contains(content, "approval_id="+st.approvalID) {
				hasIntercept = true
			}
		case model.AuditActionMcpApprove:
			if st.approvalID != "" && strings.Contains(asString(row["target_id"]), st.approvalID) {
				hasApprove = true
			}
		}
	}
	if !hasCmd {
		t.Fatalf("执行日志缺少 host.cmd 的完整参数留痕")
	}
	if st.approvalID != "" && (!hasIntercept || !hasApprove) {
		t.Fatalf("执行日志缺少拦截/批准留痕：intercept=%v approve=%v", hasIntercept, hasApprove)
	}

	// ② 计数口径：删除只记拦截，批准执行不重复计数。
	if st.approvalID != "" {
		var stats []model.McpCallStat
		if err := model.DB.Table("mcp_call_stat").Find(&stats).Error; err != nil {
			t.Fatalf("读取调用统计失败：%v", err)
		}
		var found *model.McpCallStat
		for i := range stats {
			if stats[i].OpId == "implant.artifact.delete" {
				found = &stats[i]
			}
		}
		if found == nil || found.Intercept < 1 || found.Success != 0 {
			t.Fatalf("危险操作计数口径不符（应只有拦截、成功为 0）：%+v", found)
		}
	}

	// ③ 敏感信息扫描：access_key / 一次性 token / 上送内容 Base64 / key 与口令。
	secrets := map[string]string{
		"manage 口令":      st.adminPwd,
		"MCP key":        st.mcpKey,
		"上传内容标记":         st.marker,
		"上传内容 Base64 片段": st.markerB64,
	}
	for kind, node := range st.nodes {
		secrets["接入密钥 "+kind] = node.AccessKey
	}
	for i, token := range st.grantTokens {
		secrets[fmt.Sprintf("直传 token %d", i)] = token
	}

	tables := []string{
		"user_opt_log", "system_log", "user_login_log", "mcp_approval",
		"mcp_call_stat", "mcp_key", "worker", "userinfo", "userrole", "task_stat",
	}
	for _, table := range tables {
		dump := dumpTable(t, table)
		assertNoSecrets(t, "master 库表 "+table, dump, secrets)
	}
	masterLog, err := os.ReadFile(st.logPath)
	if err != nil {
		t.Fatalf("读取一次性 master 日志失败：%v", err)
	}
	assertNoSecrets(t, "一次性 master 运行日志", string(masterLog), secrets)

	// 审批记录里的参数摘要也应只有非敏感标识。
	if st.approvalID != "" {
		var approvals []model.McpApproval
		if err := model.DB.Table("mcp_approval").Find(&approvals).Error; err != nil {
			t.Fatalf("读取审批记录失败：%v", err)
		}
		for _, a := range approvals {
			if a.Id != st.approvalID {
				continue
			}
			if strings.Contains(a.ArgsJSON, "token") || strings.Contains(a.ArgsJSON, "access_key") {
				t.Fatalf("审批参数摘要包含凭证类字段：%s", a.ArgsJSON)
			}
		}
	}
	t.Logf("审计留痕与敏感信息扫描通过：%d 张 master 库表 + 运行日志，凭证类信息零命中", len(tables))
}

// ---------- 后门与清理 ----------

// launchBeaconAndWaitOnline 下载已生成的产物、本机执行并等待主机上线。
func (st *e2eState) launchBeaconAndWaitOnline(t *testing.T) {
	if st.hostID != "" {
		return
	}
	if st.objectKey == "" {
		t.Skip("前置生成未完成，无法启动后门")
	}

	// 记录启动前已存在的 hosts 与 sync 记录，后续据此挑出本次联调产生的数据。
	pre := st.mcp.callJSON(t, "host.list", map[string]any{"worker": st.httpName})
	for _, item := range asList(pre["data"]) {
		st.baseline[asString(asMap(item)["id"])] = true
	}
	syncs := st.mcp.callJSON(t, "file.sync.list", map[string]any{"file_node": st.fileNode})
	for _, item := range asList(syncs["data"]) {
		st.syncSeen[asString(asMap(item)["id"])] = true
	}

	// 产物以 trojan 桶的 PULL 凭证下载并落地执行。
	grant := st.mcp.grant(t, "trojan", "pull", st.objectKey)
	st.grantTokens = append(st.grantTokens, grant.Credential)
	binary := st.download(t, grant)
	if got := sha256Hex(binary); got != st.genSha256 {
		t.Fatalf("上线载荷摘要与生成响应不一致：want %s got %s", st.genSha256, got)
	}
	beaconPath := filepath.Join(st.tmpDir, "beacon")
	if err := os.WriteFile(beaconPath, binary, 0o755); err != nil {
		t.Fatalf("写入上线载荷失败：%v", err)
	}

	beaconLog, err := os.Create(filepath.Join(st.tmpDir, "beacon.log"))
	if err != nil {
		t.Fatalf("创建后门日志失败：%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, beaconPath)
	cmd.Dir = st.tmpDir
	cmd.Stdout = beaconLog
	cmd.Stderr = beaconLog
	if err := cmd.Start(); err != nil {
		cancel()
		_ = beaconLog.Close()
		t.Fatalf("启动上线载荷失败：%v", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	st.beaconCancel, st.beaconDone = cancel, done

	waitFor(t, 180*time.Second, 3*time.Second, "新主机上线", func() (bool, string) {
		list := st.mcp.callJSON(t, "host.list", map[string]any{"worker": st.httpName})
		for _, item := range asList(list["data"]) {
			m := asMap(item)
			id := asString(m["id"])
			if st.baseline[id] {
				continue
			}
			if asBool(m["online"]) {
				st.hostID = id
				return true, ""
			}
		}
		return false, fmt.Sprintf("当前主机数 %d", len(asList(list["data"])))
	})
	t.Logf("后门上线：host_id=%s", st.hostID)
}

// cleanup 按固定顺序回收联调产生的现场：停后门、移除主机、删除联调文件、停 master。
func (st *e2eState) cleanup(t *testing.T) {
	t.Helper()
	if st.beaconCancel != nil {
		st.beaconCancel()
		select {
		case <-st.beaconDone:
		case <-time.After(10 * time.Second):
		}
	}
	if st.hostID != "" && st.console != nil && st.console.token != "" {
		if _, err := postJSON(t, st.console.client, st.console.base+"/api/v1/c2/hostremove",
			map[string]string{"Authorization": st.console.token},
			map[string]any{"id": st.hostID}); err != nil {
			t.Logf("清理：移除联调主机失败（%v），主机将在会话存活期到期后离线", err)
		}
	}
	if st.fileRecordID != "" && st.console != nil && st.console.token != "" {
		if _, err := postJSON(t, st.console.client,
			st.console.base+"/api/v1/c2/filedel?fileworker="+url.QueryEscape(st.fileNode),
			map[string]string{"Authorization": st.console.token},
			map[string]any{"id": st.fileRecordID}); err != nil {
			t.Logf("清理：删除 file 桶联调文件失败（%v）", err)
		}
	}
	if st.syncRecordID != "" && st.console != nil && st.console.token != "" {
		if _, err := postJSON(t, st.console.client,
			st.console.base+"/api/v1/c2/syncfiledel?fileworker="+url.QueryEscape(st.fileNode),
			map[string]string{"Authorization": st.console.token},
			map[string]any{"id": st.syncRecordID}); err != nil {
			t.Logf("清理：删除 sync 桶联调文件失败（%v）", err)
		}
	}
	if st.masterStop != nil {
		st.masterStop()
	}
}

// addNode 通过控制台 API 添加一个联调节点。
func (st *e2eState) addNode(t *testing.T, node *liveNode) {
	t.Helper()
	host, port, err := net.SplitHostPort(node.RPCListen)
	if err != nil || port == "" {
		t.Fatalf("%s 节点 rpc_listen 非法：%q", node.Kind, node.RPCListen)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	st.console.mustAddWorker(t, host, port, node.AccessKey)
}

// ---------- MCP / 控制台客户端 ----------

type consoleClient struct {
	base   string
	token  string
	client *http.Client
}

func (c *consoleClient) mustPost(t *testing.T, path string, body any) map[string]any {
	t.Helper()
	out, err := postJSON(t, c.client, c.base+path, map[string]string{"Authorization": c.token}, body)
	if err != nil {
		t.Fatalf("控制台请求 %s 失败：%v", path, err)
	}
	if code := int(asInt64(out["code"])); code != 200 {
		t.Fatalf("控制台 %s 返回 code=%d message=%v", path, code, out["message"])
	}
	return out
}

// mustAddWorker 添加节点；失败信息来自 Discover，不含接入密钥明文。
func (c *consoleClient) mustAddWorker(t *testing.T, ip, port, accessKey string) {
	t.Helper()
	c.mustPost(t, "/api/v1/c2/worker/add", map[string]any{
		"ip": ip, "port": atoi(t, port), "key": accessKey, "remark": "mcp-e2e",
	})
}

type mcpClient struct {
	base   string
	key    string
	client *http.Client

	mu  sync.Mutex
	seq int
}

func (m *mcpClient) rawCall(t *testing.T, client *http.Client, method string, params any) map[string]any {
	t.Helper()
	m.mu.Lock()
	m.seq++
	id := m.seq
	m.mu.Unlock()
	body := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		body["params"] = params
	}
	out, err := postJSON(t, client, m.base, map[string]string{"Authorization": "Bearer " + m.key}, body)
	if err != nil {
		t.Fatalf("MCP %s 请求失败：%v", method, err)
	}
	if errObj, ok := out["error"]; ok {
		e := asMap(errObj)
		t.Fatalf("MCP %s 返回错误：%v（%v）", method, e["message"], e["data"])
	}
	return out
}

// callText 调用工具并返回 content 文本（可能因敏感字段不宜打印）。
func (m *mcpClient) callText(t *testing.T, client *http.Client, name string, args map[string]any) (string, bool) {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res := m.rawCall(t, client, "tools/call", map[string]any{"name": name, "arguments": args})
	result := asMap(res["result"])
	content := asList(result["content"])
	if len(content) == 0 {
		t.Fatalf("工具 %s 响应缺少 content", name)
	}
	return asString(asMap(content[0])["text"]), asBool(result["isError"])
}

// callJSON 用于响应不含凭证的工具；失败时回显文本便于定位。
func (m *mcpClient) callJSON(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	return m.callJSONWith(t, m.client, name, args)
}

func (m *mcpClient) callJSONWith(t *testing.T, client *http.Client, name string, args map[string]any) map[string]any {
	t.Helper()
	text, isErr := m.callText(t, client, name, args)
	if isErr {
		t.Fatalf("工具 %s 执行失败：%s", name, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("工具 %s 返回不是 JSON：%.200s", name, text)
	}
	return out
}

// grant 申请短时直传凭证；响应含 token，解析失败时不回显原文。
func (m *mcpClient) grant(t *testing.T, bucket, direction, objectKey string) grantInfo {
	t.Helper()
	text, isErr := m.callText(t, m.client, "file.object.grant", map[string]any{
		"file_node": "", "bucket": bucket, "direction": direction, "object_key": objectKey,
	})
	if isErr {
		t.Fatalf("申请 %s/%s 直传凭证失败（响应含敏感字段，已隐藏）", bucket, direction)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("直传凭证响应不可解析（%d 字节，含敏感字段，已隐藏）", len(text))
	}
	data := asMap(out["data"])
	info := grantInfo{
		Credential: asString(data["credential"]), APIAddr: asString(data["api_addr"]),
		ObjectKey: asString(data["object_key"]),
	}
	if info.Credential == "" || info.APIAddr == "" {
		t.Fatalf("直传凭证缺少 token 或地址（%d 字节响应）", len(text))
	}
	return info
}

func (m *mcpClient) toolNames(t *testing.T) map[string]bool {
	t.Helper()
	res := m.rawCall(t, m.client, "tools/list", map[string]any{})
	result := asMap(res["result"])
	names := map[string]bool{}
	for _, item := range asList(result["tools"]) {
		names[asString(asMap(item)["name"])] = true
	}
	return names
}

// ---------- 等待与下载 ----------

// waitTask 轮询 host.task.get，直到该任务的 result 非空。
func (st *e2eState) waitTask(t *testing.T, taskID string) taskRecord {
	t.Helper()
	var rec taskRecord
	waitFor(t, 180*time.Second, 2*time.Second, "任务 "+taskID+" 返回结果", func() (bool, string) {
		out := st.mcp.callJSON(t, "host.task.get", map[string]any{
			"host_id": st.hostID, "task_id": taskID,
		})
		rec = taskRecord{
			TaskID: asString(out["task_id"]), Type: asString(out["type"]),
			Action: asString(out["action"]), Summary: asString(out["summary"]),
			TaskContent: asString(out["task_content"]), Result: asString(out["result"]),
			TaskTime: asInt64(out["task_time"]),
		}
		if rec.TaskID != taskID {
			return false, "任务标识不匹配：" + rec.TaskID
		}
		return rec.Result != "", fmt.Sprintf("结果 %d 字符", len(rec.Result))
	})
	return rec
}

// download 凭直传凭证从文件节点数据面取回字节流。
func (st *e2eState) download(t *testing.T, g grantInfo) []byte {
	t.Helper()
	base := strings.TrimRight(g.APIAddr, "/")
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	endpoint := base + "/api/v1/object"
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		t.Fatalf("创建下载请求失败：%v", err)
	}
	// 凭据只走请求头，不进 URL 查询串。
	req.Header.Set("X-VB-Cred", g.Credential)
	resp, err := (&http.Client{Timeout: 3 * time.Minute}).Do(req)
	if err != nil {
		t.Fatalf("直连文件节点下载失败：%s", redactSecret(err.Error(), g.Credential))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("直连文件节点下载返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		t.Fatalf("读取下载内容失败：%v", err)
	}
	return data
}

// ---------- 基础助手 ----------

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("获取工作目录失败：%v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("未找到仓库根目录（go.mod）")
		}
		dir = parent
	}
}

func waitPort(t *testing.T, addr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 %s 监听超时：%v", addr, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// postJSON 发送 JSON 请求；错误信息只含状态码，不回显响应体（可能含凭证）。
func postJSON(t *testing.T, client *http.Client, endpoint string, headers map[string]string, body any) (map[string]any, error) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("响应不是 JSON")
	}
	return out, nil
}

// waitFor 按间隔轮询直到 fn 返回 true；超时失败时带上最后一次状态。
func waitFor(t *testing.T, timeout, interval time.Duration, what string, fn func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		done, state := fn()
		if done {
			return
		}
		last = state
		if time.Now().After(deadline) {
			t.Fatalf("等待「%s」超时（%s）：%s", what, timeout, last)
		}
		time.Sleep(interval)
	}
}

// findRecord 在接口返回的 records 里找第一条满足条件的记录。
func findRecord(items []any, match func(map[string]any) bool) map[string]any {
	for _, item := range items {
		m := asMap(item)
		if m != nil && match(m) {
			return m
		}
	}
	return nil
}

// menuOptionEnabled 在菜单某一节里查找指定键的启用状态。
func menuOptionEnabled(menu map[string]any, section, value string) (bool, bool) {
	sec := asMap(menu[section])
	if sec == nil {
		return false, false
	}
	for _, item := range asList(sec["options"]) {
		opt := asMap(item)
		if asString(opt["value"]) == value {
			return asBool(opt["enabled"]), true
		}
	}
	return false, false
}

// approvalIDOf 从拦截响应文本里取出 approval_id。
func approvalIDOf(text string) string {
	m := regexp.MustCompile(`approval_id=([0-9a-fA-F-]{36})`).FindStringSubmatch(text)
	if len(m) != 2 {
		return ""
	}
	return m[1]
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// redactSecret 从错误文本里抹掉一次性凭证（url.Error 会带上完整请求 URL）。
func redactSecret(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "<已脱敏>")
}

// dumpTable 把一张表的所有行序列化成 JSON 文本（用于敏感信息扫描）。
func dumpTable(t *testing.T, table string) string {
	t.Helper()
	var rows []map[string]any
	if err := model.DB.Table(table).Find(&rows).Error; err != nil {
		t.Fatalf("读取库表 %s 失败：%v", table, err)
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return fmt.Sprint(rows)
	}
	return string(raw)
}

// assertNoSecrets 断言 dump 中不含任何敏感值（只报告名称，不回显值）。
func assertNoSecrets(t *testing.T, where, dump string, secrets map[string]string) {
	t.Helper()
	for name, value := range secrets {
		if value == "" {
			continue
		}
		if strings.Contains(dump, value) {
			t.Errorf("%s 出现敏感信息：%s", where, name)
		}
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			t.Fatalf("端口不是数字：%q", s)
		}
		n = n*10 + int(r-'0')
	}
	if n <= 0 || n > 65535 {
		t.Fatalf("端口越界：%d", n)
	}
	return n
}

// ---------- JSON 取值助手 ----------

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	case string:
		var i int64
		_, _ = fmt.Sscanf(n, "%d", &i)
		return i
	}
	return 0
}
