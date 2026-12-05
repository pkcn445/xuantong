# Tasks

## 1. 协议与 SDK 契约

- [x] 1.1 `sdk/proto/listenerworker.proto`：新增可选方法 `HostExec(HostExecReq) → HostExecRsp` 与两个 message（字段：`host_id`/`command`/`operator`；`ok`/`message`/`output`/`task_id`/`queued`/`task_type`），注释写明整行指令、至多一条任务、业务失败不用 gRPC 错误码、未实现节点回 `UNIMPLEMENTED`。验证：在 Linux/WSL/构建容器内执行 `cd sdk/proto && ./protogen.sh` 生成成功，`go build ./...` 通过。
- [x] 1.2 `sdk/conformance/contract.go` 的 listener 条目 `optional` 切片加入 `HostExec`；`sdk/conformance/contract_test.go` 的期望可选方法集合同步。验证：`cd sdk && go test ./conformance/` 通过。
- [x] 1.3 `sdk/spec/rpc-manifest.json` 用 `cd sdk && make spec` 重新生成（`specgen` 读取 conformance 的可选方法表，必须在 1.2 之后）；确认 `HostExec` 出现在 listener 服务方法表中且标记为可选。验证：`make spec` 成功，`make check` 的漂移测试通过。
- [x] 1.4 `sdk/spec/rpc/listenerworker.md`：方法表新增 `HostExec`（可选第 19 条），方法总数改为「19，必需 10，可选 9」；新增小节说明请求/应答、固定指令、至多一条任务、业务失败、节点侧 10 秒预算、未实现时回 `UNIMPLEMENTED` 且 master 返回可读错误，并注明实现者应在能力清单声明 `host.command` / `host.command.help`（使用基础清单时自动包含）。验证：`grep -c HostExec sdk/spec/rpc/listenerworker.md` 与人工核对。
- [x] 1.5 `sdk/spec/rpc-contract.md` §1：listener 行方法数由 14 修正为 19、可选方法补 `HostExec`（顺带补齐既有 4 个横向可选方法）；§3 错误语义补「HostExec 业务失败不用错误码」。验证：`grep -n HostExec sdk/spec/rpc-contract.md`。
- [x] 1.6 `sdk/spec/rpc/README.md` 的方法表：listener 行方法数 14→19、可选方法补 `HostExec`；`sdk/spec/README.md` 如有索引同步。验证：`grep -R HostExec sdk/spec/rpc/README.md sdk/spec/README.md`。
- [x] 1.7 `sdk/spec/beacon-development.md` 新增「主机指令与任务映射」小节：标准 beacon 监听器应把 `shell` 映射 `0xA1`、`execute` 映射 `0xB2`，自定义指令可映射自定义任务；并说明 `help` 在监听器侧。验证：人工核对与 `host-command` 规格一致。
- [x] 1.8 `sdk/CHANGELOG.md` `[Unreleased]` 增加 Added 条目：HostExec 可选方法、固定指令集、SDK 指令注册设施与 `host_command_v1` 特征；`sdk/README.md` 的 listenerworker 可选接口列表补 `HostCommandProvider`。验证：人工核对与 proto/SDK 文档一致。
- [x] 1.9 `sdk/docs/rpc-spec.md`：同步 HostExec 方法表、超时、固定指令与「未实现时返回可读错误」说明（与主仓 `docs/rpc-spec.md` 同口径）。验证：`grep -n HostExec sdk/docs/rpc-spec.md`。

## 2. workersdk 主机指令设施

- [x] 2.1 新建 `sdk/workersdk/hostcmd.go`：定义 `HostCmdShell`/`HostCmdExecute`/`HostCmdHelp` 常量、`HostCommandMaxBytes=64KiB`、`HostCommandMaxOutputBytes=64KiB`、`HostCommandMaxExecTime=10s`、`HostView`、`HostCommand`、`HostCommandRequest`、`HostCommandResult`、`HostTask`、`TaskQueuer`、`HostExecResult`。验证：`cd sdk && go build ./...`。
- [x] 2.2 实现 `HostCommandRegistry` 与 `NewHostCommandRegistry`：名称形状、保留名 `help`、重名、摘要非空/单行/≤120 字、`Run` 非 nil、必须含 `shell`/`execute`、`shell.RawArgs==true`、`execute.RawArgs==false`；名称字典序排序。验证：新增 `sdk/workersdk/hostcmd_test.go` 覆盖每类非法注册，`go test ./workersdk/ -run TestHostCommandRegistry`。
- [x] 2.3 把 `sdk/workersdk/console.go` 的 `parseConsoleLine` 导出为 `ParseCommandLine`（保留控制台行为不变），供主机指令执行器复用。验证：`go test ./workersdk/` 既有控制台用例全绿。
- [x] 2.4 实现 `HostCommandExecutor.Exec`：64 KiB 与空指令校验、首词小写匹配、`RawArgs` 分支、固定指令必填参数校验（shell 非空 / execute 有路径）、`Available` 标注（help 列出全部并标不可用，分发时拒绝）、固定 `help` 渲染（无参数列表 + 单指令用法）、10 秒/剩余 deadline 预算、panic recover、64 KiB 截断、`Task` 与 `Output` 互斥校验、任务类型非空校验、`TaskQueuer` 入队与错误转业务失败、日志只记操作员+命令行。验证：`sdk/workersdk/hostcmd_test.go` 覆盖 help/未知/不可用/超时/panic/截断/入队失败/输出不落日志。
- [x] 2.5 `sdk/workersdk/meta.go` 增加 `FeatureHostCommandV1 = "host_command_v1"` 常量与注释（仅作启动期一致性与节点自述，不作入口硬门控）。验证：`go build ./...`，`grep FeatureHostCommandV1`。
- [x] 2.6 `cd sdk && make check` 全绿（fmt、vet、test、契约漂移）。验证：命令输出无 error。

## 3. listenerworker SDK 可选能力

- [x] 3.1 `sdk/listenerworker/sdk.go`：新增可选接口 `HostCommandProvider { HostCommands() []workersdk.HostCommand }` 与包文档说明（固定指令、help、RawArgs、业务失败、未实现回 `UNIMPLEMENTED`）。验证：`go doc ./listenerworker HostCommandProvider` 可读。
- [x] 3.2 `sdk/listenerworker/run.go`：实现 `HostCommandProvider` 时构建 `HostCommandRegistry`/`HostCommandExecutor` 并注入 server；`featureBindings` 增加 `host_command_v1` 双向一致性校验；`Options.Features` 文档补该特征。验证：新增/改动 `server_test.go` 断言「实现未声明」与「声明未实现」均启动失败。
- [x] 3.3 `sdk/listenerworker/server.go`：新增 `HostExec` 转发——未实现 provider 回 `UNIMPLEMENTED`；实现时 `GetHostInfo` 构造 `HostView`（空主机返回业务失败「主机不存在」；OS/Arch/Caps/Online），`TaskQueuer` 调用 `s.svc.SendCommand`，把 `HostExecResult` 映射到 `HostExecRsp`。验证：单测断言最小 Service 调 HostExec 得 `UNIMPLEMENTED`，实现 provider 后 shell 得到 `queued=true` 与任务标识。
- [x] 3.4 `sdk/listenerworker/server_test.go`：新增 HostExec 用例（help 输出、shell 入队类型/内容、execute 引号路径、未知指令、入队失败透传、特征绑定）。验证：`cd sdk && go test ./listenerworker/`。
- [x] 3.5 `cd sdk && make check` 全绿。验证：命令输出无 error。

## 4. SDK 示例

- [x] 4.1 `sdk/examples/listener-tcp/main.go`：实现 `HostCommandProvider`，注册 `shell`（`RawArgs=true`，入队 `0xA1`）与 `execute`（解析参数，入队 `0xB2`），在 `Features` 声明 `host_command_v1`，并在示例自述能力清单中声明 `host.command` / `host.command.help`。验证：`go build ./examples/listener-tcp`。
- [x] 4.2 `sdk/examples/beacon-tcp/main.go`：补 `0xB2`（路径|参数）执行分支，使示例链路的 `execute` 可端到端跑通；更新 `main_test.go` 覆盖 `0xB2`。验证：`cd sdk && go test ./examples/...`。
- [x] 4.3 `sdk/examples/listener-tcp` 的 ingress/e2e 测试补 HostExec 路径（help 不入队、shell 入队、execute 入队），断言任务标识与类型。验证：`cd sdk && go test ./examples/listener-tcp/`。

## 5. 内置 http_bind_worker

- [x] 5.1 新建 `internal/httpworker/rpcserver/hostcmd.go`：`hostCommands()` 注册 `shell`（`0xA1`、原文）、`execute`（`0xB2`、`路径|参数`，路径含 `|` 拒绝）、`sleep`（`0x002`、秒数≥1）；`HostCommands()` 返回该集合；`HostExec` 方法构造 `HostView`（`GetHostInfo`/DB，空主机返回业务失败）、执行器 + `SendCommand` 回调、节点日志。验证：`go test ./internal/httpworker/rpcserver/ -run TestHostExec`。
- [x] 5.2 `internal/httpworker/rpcserver/server.go`：加 `hostcmdOnce`/`hostcmd` 字段与懒构建；`GetStatus` 的 features 追加 `workersdk.FeatureHostCommandV1`。验证：`go test ./internal/httpworker/rpcserver/ -run TestGetStatus`。
- [x] 5.3 新增 `internal/httpworker/rpcserver/hostcmd_test.go`：help 列出四条；shell 任务类型/内容；execute 引号路径与参数、路径含 `|` 拒绝；sleep 非法值拒绝；未知指令；主机离线；队列满透传；`GetHostInfo` 失败不产生任务。验证：`go test ./internal/httpworker/rpcserver/`。
- [x] 5.4 `features_test.go` 断言 features 含 `host_command_v1`。验证：`go test ./internal/httpworker/rpcserver/ -run TestGetStatus`。

## 6. master 下发

- [x] 6.1 `internal/master/api/handler.go`：新增 `callHostOptional`（与 `callHost` 同样的归属重试，但走 `Registry.CallListenerOptional`，`UNIMPLEMENTED` 不写离线原因）。验证：新增单测断言 UNIMPLEMENTED 不写 `last_error`、NOT_FOUND 仍可重定位。
- [x] 6.2 `internal/master/api/cmd.go`：`ExecCommand` 改为「校验 → `HostExec`（30s 超时）→ 业务失败透传 / `output` / `task_id` 响应」；`UNIMPLEMENTED` 返回可读错误「节点未实现主机指令」，不回落 shell；`queued` 时记任务统计。验证：`go test ./internal/master/api/ -run TestExecCommand`。
- [x] 6.3 新增 master 单测：节点 shell/execute/help/自定义/未知；`UNIMPLEMENTED` 返回可读错误且不写离线原因；`host_id` 空/指令空/超长；任务统计只记 `queued`；审计内容为整行不含 help 输出。验证：`go test ./internal/master/api/`。
- [x] 6.4 `pkg/model/audit.go` 的 `AuditActionCmd` 标签由「执行命令」改为「后门指令」（key 不变）；`internal/master/api/audit.go` 规则保持记录 `cmd` 字段。验证：`go test ./internal/master/api/ -run TestAudit`。
- [x] 6.5 确认 `internal/master/console.go` 路由不变（`/c2/cmd` 仍 `host:op`），无新路由。验证：`go test ./internal/master/ -run TestAuditPermRoutes`（启动期路由自检）。

## 7. MCP

- [x] 7.1 `sdk/workersdk/capability.go` 内置 listener 清单新增 `host.command`（normal）与 `host.command.help`（safe）两个操作，参数 schema 与工具一致，并把 `host.cmd` 描述改为 shell 语义。验证：`go test ./...` 中能力清单校验用例通过。
- [x] 7.2 `internal/master/api/mcp_tools_host.go`：`host.cmd` 改为拼 `shell ` 前缀；新增 `host.command`（normal、`host:op`、按次判定只作用于 shell/execute 载荷）与 `host.command.help`（safe、`host:view`、返回 output）。验证：`go test ./internal/master/api/ -run TestHostMcpTools`。
- [x] 7.3 更新 `internal/master/api/testdata/mcp_tools_list.snapshot.json`（`UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot`）。验证：不带 `UPDATE_SNAPSHOT` 再跑一次快照测试通过。
- [x] 7.4 单测：`host.cmd` 旧调用仍下发 `shell`；`host.command` shell 载荷命中危险模式进审批；自定义指令不进 shell 正则；`host.command.help` 不产生任务。验证：`go test ./internal/master/api/`。
- [x] 7.5 `docs/mcp-tools.md` 更新：`/c2/cmd` 对应 `host.cmd`（shell）、`host.command`、`host.command.help` 三行；受控主机小节计数与全文工具计数同步；危险模式说明补 `host.command`。验证：人工核对与工具注册表一致。

## 8. 前端

- [x] 8.1 `web-client/src/views/host/detail.vue`：命令 Tab 改为「指令执行」；输入占位提示 `shell`/`execute`/`help`；新增「可用指令」按钮（发 `help`）与本地输出面板；任务类响应清空输入，`help` 响应保留输入并展示输出。验证：`npm run lint` 与组件/单测。
- [x] 8.2 快捷指令按平台生成（Windows：`shell whoami`、`shell ipconfig /all`、`shell tasklist` 等；Linux：`shell id`、`shell uname -a`、`shell ps aux` 等），并保留 `help`。验证：Vitest 断言平台切换后标签变化。
- [x] 8.3 命令类任务口径：`COMMAND_TASK_TYPES = ['0xA1','0xB2']` 用于筛选、计数与完整多行回显；`0xB2` 不再落入「其他」。验证：Vitest 对 `taskLogs` 过滤函数或 e2e 断言。
- [x] 8.4 `cd web-client && npm run lint && npm run test` 全绿；涉及路由/表单交互补 `npm run test:e2e`；同步 `web-client/README.md` 的主机详情「命令执行」描述为「指令执行」。验证：门禁命令输出无 error。

## 9. 文档、vendor 与主仓同步

- [x] 9.1 `docs/rpc-spec.md` §5：listener 类别描述与运维方法表加 `HostExec`（可选），新增「主机后门指令（HostExec）」小节（请求/应答、固定指令、至多一条任务、超时）；§2 超时表补 HostExec 30s，未实现表补「节点未实现 → 可读错误、不写离线」。验证：人工核对与 proto 一致。
- [x] 9.2 `docs/rpc-spec.md` §7.5 任务内容：注明 `shell`/`execute` 由监听器指令注册表生成 `0xA1`/`0xB2`，内容格式不变；`sleep` 复用 `0x002`。验证：人工核对。
- [x] 9.3 **Beacons 模板同步确认**：本变更不新增任务类型、不改内容格式，四棵模板树与 C stager 源码 MUST 无改动。验证：`git diff --stat -- internal/httpworker/builder/beacons` 为空；`grep -R "0xBA" internal/httpworker/builder/beacons` 无结果。
- [x] 9.4 `CLAUDE.md` 同步：ListenerWorkerService 方法列表加 HostExec（可选）、主机详情命令 Tab 改为指令控制台、MCP 工具数 112→114 与新增工具、SDK 主机指令设施、「任务内容由 master 拼装」在 HostExec 路径上的例外；MCP/主机权限描述不变。验证：`grep` 各处表述一致。
- [x] 9.5 `go mod vendor` 重新 vendor SDK（`vendor/xuantong/sdk` 含新增 `workersdk/hostcmd.go` 与 proto 生成物；`listenerworker` 不被主仓导入，不进入 vendor）。验证：`go build -mod=vendor ./...`；`git status vendor/xuantong/sdk` 只含预期文件。
- [x] 9.6 `sdk/docs/rpc-spec.md` 与主仓 `docs/rpc-spec.md` 的 HostExec 段落同口径。验证：`grep -n HostExec` 两文件。
- [x] 9.7 `docs/architecture.md` 的监听器契约段：修正「任务内容由 master 维护这件事不需要变」的绝对表述，注明 HostExec 路径由监听器指令注册表生成任务内容、`SendCommand.content` 仍不透明。验证：人工核对与 `beacon-protocol` delta 一致。

## 10. 验证

- [x] 10.1 `cd sdk && make check` 全绿。验证：fmt/vet/test/契约漂移均通过。
- [x] 10.2 主仓 `go build -mod=vendor ./...`、`go vet ./internal/master/... ./internal/httpworker/... ./pkg/...`、`go test ./internal/master/... ./internal/httpworker/... ./pkg/...` 全绿。验证：命令输出无失败。
- [x] 10.3 前端 `npm run lint && npm run test`（必要时 `npm run test:e2e`）全绿。验证：命令输出无 error。
- [ ] 10.4 虚拟机部署：在 `root@192.168.178.155` 部署 master + http 监听器（Linux/amd64）与 fileworker，添加节点；Linux 后门在线。Windows 7 以**临时关闭反沙箱**的验证构建上线并完成指令验证（验证后模板已恢复）；Server 2012 当前不可达，待环境补齐。验证：Linux/Windows 7 主机在 `/c2/gethostinfo` 在线；限制记入 `verification.md`。
- [x] 10.5 端到端指令验证：Linux 后门覆盖 `help`（无任务行）、`shell id`、`execute /bin/echo hello`、`sleep 15`、未知指令；Windows 7 覆盖 `help`、`shell whoami`、`execute C:\Windows\System32\whoami.exe`、`sleep 15`、未知指令与离线主机；任务类型/内容/回显与审计已核对。验证：命令输出记录到 `verification.md`。
- [x] 10.6 未实现 `HostExec` 的节点返回可读错误、不写 `last_error`、不回落 shell（master 单测桩）。验证：`go test ./internal/master/api/ -run TestExecCommand`。
- [x] 10.7 `openspec validate --all` 通过，`tasks.md` 除 Server 2012 环境受限的 10.4 外全部勾选。验证：CLI 输出无 invalid；本文件仅剩 10.4。
