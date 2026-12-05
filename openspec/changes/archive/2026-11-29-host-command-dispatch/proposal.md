# Proposal

## Why

当前主机详情的「命令执行」只有一条通路：操作员在输入框里写任意文本，master 直接把它拼成 `0xA1`（shell 命令串）交给 `SendCommand` 入队。这条通路把「对主机的操作」等同于「一条 shell 命令」，带来三个结构性问题：

- **主机的指令面被 shell 锁死。** 要直接执行程序只有 `0xB2`（界面没有入口，只有 MCP 的 `host.exec`）；看进程、列目录、注入、终端、插件各有独立路由与固定任务类型。每增加一种主机操作，都要 master、前端与 SDK 三处一起发版。
- **监听器开发者无法扩展主机指令。** 监听器 SDK 的定位是「协议中立，后门怎么交互由实现者决定」，但主机侧没有任何由实现者注册的指令面。第三方后门即使有原生命令（协议私有的会话治理、取证动作、状态查询），也只能靠新增 RPC + master 路由才能被操作员触达；SDK 的「只实现业务接口」承诺在主机操作上不成立。
- **操作员心智与 Cobalt Strike 不一致。** CS 的操作面是 `shell <命令>`、`execute <程序> [参数]`、`help`，其余指令由 beacon/监听器扩展；玄同当前把「裸命令」当成唯一输入，既不能表达「直接执行程序」，也无法让操作员发现「这台主机的后门到底支持什么」。

不做的后果：主机操作面继续是平台预定义任务的集合；第三方监听器的私有后门能力永远进不了操作员的输入框；每增加一种操作都要走一次平台发版，监听器 SDK 的协议中立只停留在台账与结果层面。

## What Changes

- **新增可选 RPC** `ListenerWorkerService.HostExec`（additive）：请求 `{host_id, command, operator}`，`command` 是操作员输入的整行后门指令；应答 `{ok, message, output, task_id, queued, task_type}`。未实现节点回 `UNIMPLEMENTED`，master 返回可读错误、不写台账离线原因；`http/v1` 等规范标识不变。
- **固定指令集**：`shell <命令>`（目标系统 shell，命令名之后的余下原文透传）、`execute <路径> [参数...]`（直接执行程序，不经 shell）、`help [指令名]`（列出当前监听器支持的后门指令）。`shell` 与 `execute` MUST 是每个实现主机指令的监听器都必须注册的固定指令；`help` 由 SDK 固定渲染、不可注册；其余指令完全由监听器实现者自定义。
- **SDK 同步**：`sdk/workersdk` 新增 `HostCommand` / `HostCommandRegistry` / `HostCommandExecutor` / `HostView` 等类型与统一护栏（名称与保留名校验、shell/execute 必填、RawArgs 规则、引号感知解析、help 渲染、主机可用性标注、10 秒执行预算、panic 恢复、64 KiB 输出截断、只记命令行不记输出）；`sdk/listenerworker` 新增可选接口 `HostCommandProvider` 与特征 `host_command_v1`，HostExec 由 SDK 适配层用 `GetHostInfo` + `SendCommand` 完成，业务失败一律 `ok=false + message`，不用 gRPC 错误码。
- **内置 http 监听器**：实现主机指令集（复用 `workersdk` 执行器），`shell` → `0xA1`、`execute` → `0xB2`、扩展示例 `sleep <秒>` → `0x002`；`help` 列出固定指令与扩展指令；`GetStatus` 的 `meta_json.features` 声明 `host_command_v1`；节点 `system_log` 只记操作员与命令行。
- **master**：`POST /api/v1/c2/cmd` 改为只调 `HostExec`，把整行交给主机所属监听器；节点未实现时返回可读错误，**不回落为 shell 任务、不写离线原因**。响应新增 `output` / `queued` / `task_id`；审计 action `cmd` 记录完整命令行，不记输出正文。
- **前端**：主机详情「命令执行」改为「指令执行」控制台——`help` 一键获取可用指令、`shell`/`execute` 占位提示、按主机平台给出快捷指令、本地输出面板展示 help、任务日志把 `0xA1` 与 `0xB2` 都视为命令类完整回显。
- **MCP**：`host.cmd` 保持 shell 语义（内部拼 `shell <command>`），新增 `host.command`（通用指令）与 `host.command.help`（只读帮助）；`host.command` 的按次危险判定只作用于 `shell` / `execute` 的载荷，自定义指令不套 shell 正则（监听器节点本身已是完全受信方，文档明示）。
- **同步文档与规范**：`docs/rpc-spec.md`、`docs/mcp-tools.md`、`sdk/spec/**`（含从 proto 生成的 `rpc-manifest.json`）、`sdk/CHANGELOG.md`、`sdk/docs/rpc-spec.md`、`CLAUDE.md`；`beacon-protocol` 规格明确「HostExec 由监听器生成任务内容」是「任务内容由 master 拼装」的唯一例外，任务类型码、路由下标与后门模板零改动。

## Capabilities

### New Capabilities

- `host-command`：主机后门指令的语法、固定命令、监听器侧解析与任务翻译、help 语义、审计与执行护栏。

### Modified Capabilities

- `beacon-protocol`：MODIFIED「任务内容由 master 拼装、http_bind_worker 只负责排队」——新增 HostExec 路径由监听器指令注册表生成任务内容的例外；既有任务类型与队列语义不变。
- `rpc-contract`：ADDED「ListenerWorkerService 提供主机后门指令执行方法」——可选方法、消息字段、业务失败语义、未实现处理与节点侧限时。
- `worker-sdk`：ADDED「SDK 提供主机后门指令注册、固定命令与 help 渲染」——注册校验、执行护栏、HostCommandProvider 可选接口与特征绑定；MODIFIED「SDK 只覆盖 master RPC 控制面」——把「MUST NOT 改动既有协议面」收敛为「不删除/不改变既有方法与字段；新增可选方法按契约版本规则走提案」。
- `console-webui`：MODIFIED「主机详情提供命令执行与任务日志」——改为指令控制台，help 本地输出，命令类任务包含 `0xB2`。
- `mcp-service`：ADDED「MCP 提供主机后门指令执行与帮助工具」——新工具复用既有「内置 + 追加」危险命令模式（`host.command` 只对 `shell`/`execute` 载荷判定），不改写原 requirement。

## Impact

**受影响的进程**：master、http_bind_worker、SDK 模块与 web-client。pty_worker、fileworker、nc_worker、proxy_worker 不改。

**协议面**：`sdk/proto/listenerworker.proto` 新增 1 个可选方法与 2 个 message（additive，非破坏）；`sdk/spec/rpc-manifest.json` 重新生成；`xt-worker-contract/v1` 主版本不变。不改控制面/数据面路由下标，不改任务类型码与内容格式，不改 token 传输位置，不改桶权限。**四棵 Beacons 模板树与 C stager 源码零改动**：没有新任务类型，`shell` 复用 `0xA1`、`execute` 复用 `0xB2`、`sleep` 复用 `0x002`。

**代码/文件**：
- SDK：`sdk/workersdk/hostcmd.go`（新增）、`sdk/workersdk/console.go`（复用行解析）、`sdk/workersdk/meta.go`（特征常量）、`sdk/listenerworker/{sdk,server,run}.go`、`sdk/examples/listener-tcp/main.go`、`sdk/examples/beacon-tcp/main.go`（示例侧 `0xB2` 支持）、`sdk/conformance/contract.go`、`sdk/spec/**`、`sdk/CHANGELOG.md`、`sdk/docs/rpc-spec.md`。
- 内置监听器：`internal/httpworker/rpcserver/hostcmd.go`（新增）、`server.go`（HostExec 方法、features）、`features_test.go`、新增 `hostcmd_test.go`。
- master：`internal/master/api/cmd.go`（HostExec + 降级）、`handler.go`（可选调用辅助）、`mcp_tools_host.go`、`audit.go`、`pkg/model/audit.go`（标签）、`internal/master/api/testdata/mcp_tools_list.snapshot.json`。
- 前端：`web-client/src/views/host/detail.vue`、`web-client/src/api/hosts.js`（如需新增帮助请求）、相关单测。
- 主仓依赖：`vendor/xuantong/sdk` 随 SDK 改动重新 vendor。
- 文档：`docs/rpc-spec.md`、`docs/architecture.md`、`docs/mcp-tools.md`、`CLAUDE.md`、`web-client/README.md`、`openspec/specs/host-command/spec.md`（归档后的事实来源）。

**兼容性（平台开发阶段）**：本变更**不保留旧监听器兼容路径**——master 只走 `HostExec`，节点未实现时返回可读错误（不回落 shell、不写离线原因），全部节点随本次变更重建；`SendCommand` 本身不变。`host.cmd` 保持 shell 语义，旧 MCP 客户端不受影响；`/c2/executefile` 路由与语义不变。**直接调 `/c2/cmd` 的脚本是唯一的行为破坏性变更**：必须使用 `shell <命令>`；前端内嵌在 master 中同批发版。**无数据迁移、无配置项、无桶权限变化；旧任务日志行不受影响。**

**范围外（详见设计文档的 Non-Goals）**：流式/交互式指令、单条指令产生多条任务、按指令声明的风险元数据、把文件/进程/终端/插件功能改造成指令、后门侧指令注册表、指令历史持久化、别名/宏。

**验证环境**：使用用户提供的 `root@192.168.178.155` 部署 master 与 http 监听器；两台后门测试机 `admin@192.168.124.45`（Windows 7）与 `admin@192.168.124.47`（Server 2012）用于端到端验证 `help` / `shell` / `execute` / `sleep` / 未知指令 / 离线主机。具体步骤见 `tasks.md` 与 `design.md` 的 Test Plan。
