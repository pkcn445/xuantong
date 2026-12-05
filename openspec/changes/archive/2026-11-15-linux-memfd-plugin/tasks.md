# Tasks

## 1. Linux 后门模板：内存拉取与 memfd 执行

- [x] 1.1 新增 `internal/httpworker/builder/beacons/http/Linux/core/memfd_exec.go`：`memfdLoad(name string, data []byte) (*os.File, error)` 用 `unix.MemfdCreate` + 全量写入；`runMemfd(f *os.File, executor, param string) string` 用 `exec.Cmd{Path:"/proc/self/fd/3", ExtraFiles:...}` 执行，`sh`/`bash` 走解释器、默认直接 exec；所有路径关闭 fd。验证：两棵 Linux 树 `CGO_ENABLED=0 go build -mod=vendor ./...` 通过；树内单测通过。
- [x] 1.2 改写 `Linux/core/plugin.go` 的 `DownPlugin` 为 `DownPluginBytes(server, key string) ([]byte, error)`：WS 拨 RAPI[1]、`cipherCapabilityHeader()`、`tools.NewCipherState()`、16 MiB 上限、分片越界校验，全程不落盘；删除 `os.OpenFile/Seek/io.Copy` 与 `os.Remove`。验证：编译通过；`linux_plugin_sync_test.go` 断言无写盘调用。
- [x] 1.3 改写 `Linux/core/plugin.go` 的 `LoadPlugin`：保留五段解析与 `bof` 拒绝分支；非 BOF 走 `DownPluginBytes` → `memfdLoad` → `runMemfd`；失败信息带上 memfd 策略提示；删除 `tempname` 与随机文件路径。验证：E2E 静态/动态插件均返回预期输出。
- [x] 1.4 在 `Linux/core/send.go` 的 `caps` 串追加 `linux_memfd_v1`，保留既有 `proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1`。验证：E2E 主机 `caps` 含五个标识。
- [x] 1.5 将 1.1–1.4 同步到 `ShellCode/Linux/core/`（`memfd_exec.go` 逐字节一致；`plugin.go` 保留既有 `shellcode` 文案差异）。验证：`linux_plugin_sync_test.go` 通过；两树编译与单测通过。

## 2. 文件节点：ELF 加工校验

- [x] 2.1 在 `internal/fileworker/rpcserver/plugin.go` 新增纯函数 `validateELF(data []byte, arch string) error`：校验 ELF magic、`e_type ∈ {ET_EXEC, ET_DYN}`、可选 `arch` 对应 `e_machine`（amd64=62、arm64=183）。验证：`plugin_elf_test.go` 全部用例通过。
- [x] 2.2 在 `ProcessPlugin` 的非 BOF 分支中，`filetype=elf` 时读取二进制并调用 `validateELF`，失败返回中文原因且不写入 plugin 分区、不删除 temp 对象。验证：E2E 坏 ELF 包返回“ELF 插件校验失败：不是 ELF 文件”，temp 对象保留。

## 3. 控制面与前端

- [x] 3.1 更新 `internal/master/api/mcp_tools_plugin.go` 的 `plugin.load` 描述：Linux 新后门为 memfd 内存执行、旧后门仍落盘；`params`/`arguments` 语义不变。验证：MCP 快照测试与 `internal/master/api` 全量测试通过。
- [x] 3.2 修改 `web-client/src/api/normalize.js` 的 `pluginView`：新增 `isElf`（filetype 为 elf，忽略大小写）。验证：`normalize.test.js` 新增 elf/大小写用例通过。
- [x] 3.3 修改 `web-client/src/components/BofLoadDialog.vue` 为平台分派：Windows x64 保持 manifest 表单；Linux 只列出 `isElf` 插件，参数为单字符串输入，提交 `loadPlugin(host.id, pluginId, paramString, workerId)`；对话框标题与提示按平台区分。验证：`npm run build` 通过；无头浏览器 DOM 断言确认 Linux 提示语、ELF 列表与字符串参数框。
- [x] 3.4 修改 `web-client/src/views/host/detail.vue` 的 `openBof()` 与标签 title：在线 Linux 主机放行，Windows 保持 amd64 门禁，离线主机仍提示；0xA8 非 bof 任务结果按命令类完整渲染。验证：DOM 断言入口可点击；E2E 多行结果完整回显。

## 4. 协议与文档同步

- [x] 4.1 **proto 不变确认**：`pkg/proto/*.proto` 无改动（0xA8 内容格式、任务类型、路由下标、token 位置均不变），未运行 `protogen.sh`。验证：`git status` 中无 `pkg/proto` 改动；全量编译通过。
- [x] 4.2 **Beacons 模板同步**：改动只落在两棵 Linux 树，两棵 Windows 树与 C stager 模板无 diff；`core/memfd_exec.go` 两树逐字节一致。验证：`TestLinuxPluginTemplatesStayInSync` 与 `TestBOFLoaderTemplatesStayInSync` 通过。
- [x] 4.3 修改 `docs/rpc-spec.md`：0xA8 段补充 Linux 非 BOF 插件的内存拉取与 memfd 执行语义、`linux_memfd_v1` 能力标识、失败不回落与旧后门降级。验证：与 `openspec/specs/linux-plugin-loader/spec.md` 逐条对照无冲突。
- [x] 4.4 新增 `docs/linux-plugin.md`：插件包结构、`config.json` 字段、静态编译建议、`vm.memfd_noexec` 与 `/proc` 依赖、`/memfd:` 痕迹说明、参数传递与输出回收。验证：按文档构造的示例包被 `ProcessPlugin` 接受并在 Linux 主机加载成功。
- [x] 4.5 修改 `CLAUDE.md`：0xA8 任务表行补充 Linux memfd 语义；「主机详情提供加载插件入口」段改为按平台描述；caps 说明加入 `linux_memfd_v1`。验证：`grep` 检查无“Linux 不支持加载插件”“仅落盘执行”等旧描述。

## 5. 测试与守护

- [x] 5.1 新增 `internal/httpworker/builder/linux_plugin_sync_test.go`：断言两棵 Linux 树的 `core/memfd_exec.go` 逐字节一致，且两树 `core/plugin.go` 都不含 `os.OpenFile` 写插件、不含 `/tmp/` 临时插件路径。验证：`go test ./internal/httpworker/builder/ -run LinuxPlugin` 通过。
- [x] 5.2 新增两棵树的 `core/memfd_exec_test.go`：覆盖 memfd 全量写入、shebang 脚本默认执行、`sh` 解释器执行与 fd 关闭语义。验证：两树 `go test ./core/ -run Memfd` 通过。
- [x] 5.3 新增 `internal/fileworker/rpcserver/plugin_elf_test.go`：覆盖合法 ET_EXEC/ET_DYN、坏 magic、ET_REL/ET_CORE 拒绝、arch=amd64/arm64 匹配与不匹配、未声明 arch、大端头。验证：`go test ./internal/fileworker/rpcserver/ -run ELF` 通过。
- [x] 5.4 回归测试：`go test ./internal/master/... ./internal/httpworker/builder/... ./internal/fileworker/...` 全绿；`npm --prefix web-client test` 38/38 通过；`gofmt -l` 无输出。

## 6. 端到端与收尾

- [x] 6.1 在 `/tmp/xt-run` 环境启动 master、http_bind_worker、fileworker，生成并运行一个 Linux 测试后门。验证：主机在线且 `caps` 含 `linux_memfd_v1`。
- [x] 6.2 静态插件 E2E：`CGO_ENABLED=0 go build` 生成测试 ELF + `config.json`（`filetype:"elf"`）打 zip，经文件管理上传加工，Linux 主机详情「加载插件」下发。验证：任务日志回显 `xt-memfd-plugin-ok` 与参数；`/tmp` 与 CWD 无新增文件。
- [x] 6.3 动态链接插件 E2E：`gcc` 生成动态链接 ELF 重复 6.2。验证：回显 `exe: /memfd:cache.bin (deleted)` 与 `fd3: /memfd:cache.bin (deleted)`，证明动态 ELF 经 memfd 执行。
- [ ] 6.4 失败路径验证：在启用 `vm.memfd_noexec=2`（或模拟 memfd 失败）的环境下发插件，确认回报可读错误且目标机无临时文件。**未执行**：本机内核参数不可修改；失败信息与不回落逻辑由实现、单测与文档覆盖，待具备条件的环境补验。
- [x] 6.5 兼容矩阵：Windows BOF 路径不变（模板守护测试）、坏 ELF 包被拒并保留 temp 对象、Linux 新后门 `caps` 识别；旧后门落盘逻辑未改动（代码走查）。验证：逐项得到预期行为，后门继续心跳。
- [x] 6.6 运行 `openspec validate --all`。验证：28/28 通过（既有 spec 的超长 requirement 警告为历史基线）。

## Workflow follow-up

- 评审通过后运行 `/opsx:apply "linux-memfd-plugin"` 实施本清单。
- 实施完成、tasks 全部勾选并完成手工 E2E 后，按项目流程归档变更。
