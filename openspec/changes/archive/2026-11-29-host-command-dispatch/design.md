# Design

## Context

约束来自既有实现与规格，本次沿用：

- **监听器协议中立**：`ListenerWorkerService` 只约定 master 与监听器之间可观测的接口；监听器与后门之间的传输、加密封装、上线握手、任务类型由实现者自行定义（`rpc-contract`、`worker-sdk`）。
- **可选能力以降级探测**：节点回 `UNIMPLEMENTED`，master 走业务提示，且**不写台账离线原因**（`ConsoleExec`、`ListHostsPaged` 的既有模式）。平台开发阶段不为旧监听器保留功能降级路径。
- **任务入队走 `SendCommand`**：先落 `c2_task_log`（凭据脱敏）再入内存队列；节点级 50 条与每主机 16 MiB 上限；结果按 `(host_id, token)` 精确回写（`beacon-protocol`、`listener-task-queue`）。
- **`SendCommand.content` 对节点不透明**：监听器只搬运、不解析、不改写；0xA8 尤其不得消费文件面凭据（`listener-plugin-loading`）。
- **任务类型与路由下标稳定**：`0x001`/`0x002`/`0xA1`–`0xB9`、控制面 6 条路由与数据面 7 条路由是硬契约；新增一种主机操作不应新增任务类型（`beacon-protocol`）。
- **SDK 对使用者只暴露业务接口**：配置、密钥、gRPC 装配、能力清单、help 渲染由 SDK 承担；可选能力用可选接口 + 特征表达（`worker-sdk`）。
- **一条既有规则的例外**：`beacon-protocol` 现在写「任务内容由 master 拼装，http_bind_worker 只负责排队」。本提案必须为「由监听器指令注册表生成任务内容」开一个**窄口子**，否则无法让监听器开发者定义主机指令。
- **与既有 SDK 规格的措辞冲突**：`worker-sdk` 既有 requirement「SDK MUST NOT 改动任何既有协议面」按字面理解会禁止本提案新增 `HostExec`。本提案在 Capabilities 里同步 MODIFIED 该 requirement：硬约束是「不删除、不重命名、不改变既有方法/字段/任务类型/路由/桶权限」，而 additive 可选方法按 `xt-worker-contract/v1` 的版本规则走 OpenSpec 提案。`SendCommand`、路由下标、任务类型与 Beacons 模板均不变——不是绕过约束，而是把既有要求的真实边界写清楚。

## Goals / Non-Goals

### Goals

- 主机操作面变成 Cobalt Strike 式的**指令行**：`shell`、`execute`、`help` + 监听器自定义指令。
- 指令的解析、可用性判断与任务翻译发生在**监听器节点**；master 只透传整行并渲染结果，不解释指令语义。
- `help` 立即返回文本，列出**当前监听器注册的全部指令**并标注当前主机是否可用，不产生任务、不写任务日志。
- 监听器 SDK 提供可复用、可校验、带护栏的指令注册与执行设施；不实现时 HostExec 回 `UNIMPLEMENTED`，master 返回可读错误。
- 不新增任务类型、不改路由下标、不改 Beacons 模板；内置 `http/v1` 的 `shell` 复用 `0xA1`、`execute` 复用 `0xB2`、扩展示例 `sleep` 复用 `0x002`。
- 平台开发阶段不保留旧监听器兼容路径；`host.cmd` 与 `/c2/executefile` 语义保持，`/c2/cmd` 的输入语法是唯一的行为破坏性变更。

### Non-Goals

- **不做流式/交互式主机指令**：实时交互属于超级终端（`pty-terminal`），本提案不引入 stdin/stdout 往返。
- **不做单条指令产生多条任务**：一条指令最多翻译成一条任务；多步动作由监听器实现者组合，或后续另案。
- **不做按指令声明的风险元数据/逐指令审批**：MCP 仍只有「按次 shell 危险模式」这一层；自定义指令的风险由监听器节点（已是受信方）自行负责。
- **不把文件、进程、插件、终端等既有 UI 功能改造成指令**：它们继续走各自的专用路由与结构化参数；本提案只改主机详情的「命令执行」入口。
- **不做后门侧指令注册表**：指令集在监听器节点，后门仍只认识任务类型；这样第三方协议不必改后门就能扩展指令。
- **不做指令历史持久化、别名、宏、管道组合、自动补全**：前端最多做当次会话内存级的历史/快捷指令。
- **不新增任务类型、不改 `0xA1`/`0xB2`/`0x002` 的内容格式、不改控制面/数据面路由、不改 Beacons 模板与 C stager**。
- **不在指令行里承载口令类秘密**：`token make` 这类需要口令的操作继续走专用 UI/MCP 工具；自定义指令作者也应避免把秘密放在命令行（命令行会进审计）。

## 现状与目标链路

**现状**：

```
浏览器 "whoami" ──POST /c2/cmd──▶ master.ExecCommand
                                  └─ SendCommand{type:"0xA1", content:"whoami"}
                                       ├─ 先写 c2_task_log（脱敏）
                                       ├─ 入节点内存队列（≤50）
                                       └─ 后门心跳取走 → 执行 → 结果按 token 回写
浏览器每 4 秒轮询 /c2/gettasklog → 渲染 0xA1 多行回显
```

**目标**：

```
浏览器 "shell whoami" ──POST /c2/cmd──▶ master.ExecCommand
                                        ├─ Locate(host) → ListenerWorkerService.HostExec
                                        │    node：解析整行
                                        │      help   → SDK 渲染文本（无任务）
                                        │      shell  → HostTask{0xA1, "whoami"}
                                        │      execute→ HostTask{0xB2, "C:\...\x.exe|-a"}
                                        │      sleep  → HostTask{0x002, "30"}
                                        │      自定义 → 实现者决定任务或本地输出
                                        │    HostTask 经节点内 SendCommand 入队（同一套日志/队列/结果）
                                        │    ← {ok, message, output, task_id, queued, task_type}
                                        └─ UNIMPLEMENTED → master 返回「节点未实现主机指令」
浏览器轮询任务日志 → 0xA1/0xB2 完整回显；help 输出直接显示在本地输出面板
```

**不变量**：`SendCommand` 的入队、日志、队列上限、结果匹配全部不变；`HostExec` 只是「指令行 → 至多一条任务」的前置翻译器。任务日志里记录的是翻译后的任务类型与内容（如 `0xA1` + `whoami`），不是操作员输入的整行；整行在 master 审计与节点 `system_log` 里。

## Decisions

### D1：指令分发放在监听器节点，不放在 master

- **采用**：`HostExec` 把整行交给主机所属监听器节点；节点用实现者注册的指令表解析、判断可用性、生成任务。
- **理由**：只有监听器知道自己的后门支持什么任务类型、当前主机是什么平台/能力（`HostInfoMsg.caps`）、协议私有的指令语义；master 若自己维护指令表，就把「协议中立」变成了「master 认识所有协议的指令」，每接一种协议都要改 master。
- **代价**：新增一个可选 RPC；第三方实现者要写几条 `HostCommand`。SDK 负责注册校验、解析、help 与护栏，实际负担很小。
- **否决**：master 侧指令注册表（必须随每种协议发版）；把指令写进后门（需要新任务类型与全部模板改动，且 `help` 要一次心跳往返）。

### D2：新增可选 RPC `HostExec`，不复用 `SendCommand` 也不复用 `ConsoleExec`

- **采用**：`HostExec(HostExecReq) → HostExecRsp`，请求 `{host_id, command, operator}`，应答 `{ok, message, output, task_id, queued, task_type}`。
- **理由**：
  - `SendCommand` 的返回是 `Ack`，表达不了「`help` 的即时文本输出」「这条指令有没有产生任务」「任务类型是什么」；把 `command` 塞进 `SendCommandReq` 会让同一条 RPC 同时承担「已翻译的任务」与「未翻译的指令」两种语义，旧式实现还会把 `command` 当空任务拒绝。
  - `ConsoleExec` 是**节点运维面**（`worker:danger`，操作对象是节点），不是主机操作；复用它会把节点控制台与主机指令的权限、审计、任务语义混在一起。
  - 新增可选方法符合 `xt-worker-contract/v1` 的演进规则：节点未实现回 `UNIMPLEMENTED`，master 返回可读错误，主版本不升。
- **代价**：多一个方法与两个 message；`SendCommand` 仍是唯一入队原语，`HostExec` 内部必须走它（不能另开队列）。
- **否决**：改 `SendCommand` 的返回类型（破坏既有契约）；给 `Ack` 加 `output`（污染通用应答，且语义不清）。

### D3：固定指令由监听器**注册**，SDK 只强制存在与语法，不内置任务映射

- **采用**：`HostCommandProvider` 返回 `[]workersdk.HostCommand`；SDK 在启动期校验：
  - 必含 `shell` 与 `execute`；不得注册 `help`（SDK 保留）；名称 `^[a-z0-9_-]{1,32}$`、重名、空或含换行的摘要、nil `Run` 一并拒绝。
  - `shell` 必须 `RawArgs = true`（余下原文透传，不剥引号）；`execute` 必须 `RawArgs = false`（引号感知分词，第一个参数是路径）。
  - `Available(host)` 可为 nil（所有主机可用）；非 nil 时在 `help` 中标注「当前主机不可用」，并在分发时拒绝不可用指令。
- **理由**：`shell`/`execute` 的**语义**是固定的，但**任务类型**是协议相关的：内置 `http/v1` 用 `0xA1`/`0xB2`，第三方 `tcp/v1` 可能用自己协议的任务码。SDK 若硬编码 `0xA1`/`0xB2`，就把「协议中立」打破了；让实现者注册一行 `HostCommand`，既表达语义又不绑定传输。
- **代价**：第三方实现者要写两段转换函数（通常各 5–10 行）。示例与内置实现会给出模板。
- **否决**：SDK 内置 `shell`/`execute` 默认实现（只能对标准 beacon 任务码成立，第三方协议被迫接受 0xA1/0xB2）。

### D4：`help` 是**即时本地输出**，不是任务

- **采用**：`help` 由 SDK 执行器直接渲染，`ok=true + output`，`queued=false`；不写 `c2_task_log`，不进任务队列。
- **理由**：CS 的 `help` 是本地命令；作为任务要等一个心跳周期，且会在主机执行日志里制造无意义的行。可用性需要 `HostInfoMsg`（平台 + caps），监听器在 `HostExec` 里已经能拿到主机详情，天然支持「按主机标注可用性」。
- **代价**：`help` 输出需要一条不落任务日志的展示路径（前端本地输出面板、MCP 工具结果）。输出正文**不写任何日志**，避免自定义指令的帮助文本泄露敏感路径/参数。
- **否决**：`help` 作为任务（延迟、日志噪音、结果被当成主机回显）；master 侧静态帮助（不知道自定义指令与主机能力）。

### D5：未实现 HostExec 的节点明确报错，不做本地降级

- **采用**：`HostExec` 回 `UNIMPLEMENTED` 时，master 返回「节点未实现主机指令」业务错误，不写离线原因、不改在线状态；**不回落为 shell 任务**。
- **理由**：平台开发阶段所有监听器随本次变更重建；保留本地降级等于长期维护第二套解析器与第二条语义路径，且会让「未升级节点」悄悄绕过指令表。明确报错让装配问题立刻暴露。
- **代价**：直接调 `/c2/cmd` 的旧脚本必须改成 `shell <命令>`；这是有意的破坏性变更，发版说明必须写明。
- **否决**：裸文本兜底成 shell（把「删除/误拼」类风险带回来，且掩盖指令表的存在）；master 侧保留三指令降级（重复解析、双语义、与「指令集只在监听器」冲突）。

### D6：MCP 保留 `host.cmd` 的 shell 语义，另加通用指令工具

- **采用**：
  - `host.cmd` 描述改为「下发 shell 命令」，内部拼 `shell <command>` 调 `/c2/cmd`；参数、权限、风险判定与返回 `task_id` 不变。
  - 新增 `host.command`（通用指令，`normal`，`host:op`）与 `host.command.help`（只读，`safe`，`host:view`）。
  - `host.command` 的按次危险判定：首词为 `shell` 或 `execute` 时，把余下部分交给既有 `commandRiskCheck`；首词为 `help` 或自定义指令时不套 shell 正则（节点是受信方，自定义指令的语义只有实现者知道）。
- **理由**：`host.cmd` 是既有 AI 客户端的稳定入口，改语义会破坏所有「传裸命令」的调用；新增工具给 AI 一条访问扩展指令与 `help` 的路径。
- **代价**：多两个工具与能力清单条目；自定义指令绕过 shell 正则，需在工具描述与文档里明示「只对 shell/execute 载荷做逐次判定」。

### D7：不新增任务类型，内置实现复用既有类型

- **采用**：内置 `http/v1` 的映射：
  | 指令 | 任务类型 | 内容 |
  |---|---|---|
  | `shell <命令>` | `0xA1` | 命令名之后的余下原文 |
  | `execute <路径> [参数...]` | `0xB2` | `路径\|参数`（参数按空白连接） |
  | `sleep <秒>` | `0x002` | 十进制秒数（≥1） |
  | `help` | 无 | SDK 文本输出 |
- **理由**：`0xA1`/`0xB2`/`0x002` 的内容格式、后门实现与结果匹配都已存在；新增类型要同步四棵模板树、C stager、`beaconsdk` 与全部已部署后门，收益只是「类型名更语义化」。
- **代价**：任务日志里看到的是 `0xA1`/`0xB2`，不是 `shell`/`execute`；master 审计记录整行，两者互补。

### D8：「任务内容由 master 拼装」规则的窄例外

- **采用**：`beacon-protocol` 的既有 requirement 改为：任务内容由 master 拼装（常规操作），**或**由监听器节点的指令注册表在 HostExec 路径上生成（`shell`/`execute`/自定义指令）；无论来源，`SendCommand` 仍把 `content` 当不透明字节串，节点只负责入队与落日志。
- **理由**：监听器是唯一知道「这条指令对应什么任务码」的一方；不承认这个例外，规格与实现就会长期打架。
- **边界**：只有 `HostExec` 能生成任务内容；`SendCommand` 的直接调用方（master 的文件/进程/终端/插件编排、独立模式客户端）语义不变；凭据类任务仍由 master 铸发与拼装，指令注册表不得消费凭据段。
- **否决**：把 `SendCommand` 改成也接受原始指令（语义混杂）；让后门生成任务（需要新任务类型与全量后门升级）。

### D9：护栏与错误语义

| 项 | 取值 | 理由 |
|---|---|---|
| 指令行长度 | 64 KiB | 比控制台的 4096 字节宽，容纳 PowerShell/长 shell 一行；仍远低于 gRPC 收包上限 |
| `help`/本地输出 | 64 KiB 截断并加尾标 | 与节点控制台一致，防止自定义指令输出撑爆响应 |
| 单指令执行预算 | 10 秒（节点侧，先于调用方 deadline） | 覆盖 `GetHostInfo` + 入队；超时以业务失败回报，避免 master 侧 `DeadlineExceeded` 被记为节点故障 |
| master 调用超时 | `master.rpc_timeout_seconds`（缺省 30 秒） | 与节点控制台/主机列表一致；不硬编码 10 秒 |
| 业务失败 | `ok=false + message` | 不用 gRPC 错误码，不污染台账离线原因 |
| panic | 执行器 recover，返回业务失败 | 单条指令/单个 `Available` 崩溃不带走节点 |
| 日志 | 节点只记操作员 + 命令行；master 审计只记命令行与结果摘要 | 输出可能含敏感材料（自定义指令无法保证） |
| 任务标识 | `task_id` 可为空 | 旧/简化实现可能不回传；`queued` 才是「是否产生任务」的判据 |

## 指令语法

```
<指令名> [参数...]
```

- 指令名大小写不敏感（内部统一小写匹配）。
- 引号规则复用节点控制台的引号感知解析：单/双引号包裹含空格参数，双引号内支持 `\"` 与 `\\`；未闭合报错。**`shell` 例外**：命令名之后的整行原文不解析、不剥引号，直接交给目标 shell。
- 示例：

| 输入 | 行为 |
|---|---|
| `shell whoami` | 目标 shell 执行 `whoami` |
| `shell echo "a b"` | 目标 shell 收到 `echo "a b"`（引号保留） |
| `execute C:\Windows\System32\cmd.exe /c whoami` | 直接拉起 `cmd.exe`，参数 `/c whoami` |
| `execute "C:\Program Files\App\app.exe" -silent` | 引号只用于路径分词；`-silent` 作为参数 |
| `help` | 列出全部指令并标注当前主机是否可用 |
| `help execute` | 显示 `execute` 的摘要与用法 |
| `sleep 30` | 内置扩展指令：下发 `0x002` |

> `execute` 的参数由 `0xB2` 后门按空白拆分（既有内容格式限制），带空格的**参数**无法保留为一整段；需要复杂引号/管道时用 `shell` 交给系统 shell。路径含空格用引号包裹即可；内置 `execute` 应拒绝含 `|` 的路径（`0xB2` 以 `|` 分隔路径与参数，避免歧义）。

## SDK API（对外契约摘要）

```go
// sdk/workersdk
const (
    HostCmdShell   = "shell"
    HostCmdExecute = "execute"
    HostCmdHelp    = "help"

    HostCommandMaxBytes       = 64 << 10
    HostCommandMaxOutputBytes = 64 << 10
    HostCommandMaxExecTime    = 10 * time.Second
)

type HostView struct {
    ID, Hostname, OS, Arch string
    Caps                   []string
    Online                 bool
}

type HostCommand struct {
    Name      string
    Summary   string
    Usage     string
    RawArgs   bool
    Available func(HostView) bool
    Run       func(context.Context, HostCommandRequest) (HostCommandResult, error)
}

type HostCommandRequest struct {
    Host     HostView
    Args     []string
    Raw      string
    Operator string
}

type HostCommandResult struct {
    Output string
    Task   *HostTask
}

type HostTask struct{ Type, Content string }

type HostExecRequest struct {
    Host     HostView
    Line     string
    Operator string
}

type HostExecResult struct {
    OK       bool
    Message  string
    Output   string
    TaskID   string
    Queued   bool
    TaskType string
}

type TaskQueuer func(ctx context.Context, taskType, content string) (taskID string, err error)

type HostCommandRegistry struct{ /* 启动期校验后不可变 */ }
func NewHostCommandRegistry(cmds ...HostCommand) (*HostCommandRegistry, error)

type HostCommandExecutor struct{ /* 并发安全；help + 分发 + 护栏 */ }
func NewHostCommandExecutor(reg *HostCommandRegistry, logf func(string, ...any)) *HostCommandExecutor
func (e *HostCommandExecutor) Exec(ctx context.Context, req HostExecRequest, queue TaskQueuer) HostExecResult

// sdk/listenerworker
type HostCommandProvider interface {
    HostCommands() []workersdk.HostCommand
}
```

- **SDK 适配层**：`HostExec` 先 `GetHostInfo(host_id)` 构造 `HostView`，再调执行器；执行器的 `queue` 回调就是 `Service.SendCommand`，因此任务日志、队列上限、结果匹配全部复用。没有 `HostCommandProvider` 时回 `UNIMPLEMENTED`。
- **启动期一致性**：实现 `HostCommandProvider` 必须声明 `workersdk.FeatureHostCommandV1`（`host_command_v1`），反之启动失败；`shell`/`execute` 缺失、`help` 被注册、RawArgs 不符均在启动期失败。
- **内置 http 监听器**：不经过 `listenerworker` 包（它直接实现 gRPC server），但复用同一个 `workersdk.HostCommandRegistry`/`HostCommandExecutor`，并把 `host_command_v1` 写进 `HttpMeta.Features`。

## 未实现 HostExec 的处理

`HostExec` 回 `UNIMPLEMENTED` 时，master 只返回业务错误「节点未实现主机指令」：

- 走 `Registry.CallListenerOptional`，不写节点离线原因、不改节点在线状态；
- 不解析、不回落 `0xA1`/`0xB2`，也不在 master 本地渲染 help；
- 平台开发阶段所有监听器随本次变更重建，该路径只作为装配错误提示，不是功能降级。

## 兼容性与迁移

- **平台开发阶段不保留旧监听器兼容路径**：master 只走 `HostExec`；未实现节点报错，不做本地降级。
- **无数据迁移、无配置项、无桶权限变化。**
- **`host_command_v1` 仅用于 SDK 启动期一致性与节点自述**；入口不按 feature 硬门控。
- **MCP**：`host.cmd` 语义保持；新增工具在能力清单出现后可见（内置监听器清单同步更新）。
- **直接 API 客户端**：`/c2/cmd` 的输入语法是唯一破坏性变更；`/c2/executefile`、`SendCommand`、任务日志接口不变。

## Risks / Trade-offs

| 风险 | 影响 | 缓解 |
|---|---|---|
| 监听器生成任务内容，削弱「master 拼装」不变量 | 未来可能出现「监听器拼错类型/内容」 | 规格只开 HostExec 一条口子；SDK 校验任务类型非空；内置映射有单测；`SendCommand` 仍不透明 |
| 自定义指令绕过 MCP shell 危险模式 | AI 调用自定义指令不被审批 | 节点已是全权受信方（access_key 可做任何事）；工具描述与文档明示；后续可按指令风险元数据另案增强 |
| 命令行可能含秘密（自定义指令） | 审计/节点日志落秘密 | 固定指令不含秘密；SDK 文档要求自定义指令避免口令参数；高风险操作继续走专用工具 |
| `help` 输出可能较大 | 响应膨胀 | 64 KiB 截断；`help` 只列摘要，单条用法才展开 |
| 前端与 master 版本错配 | `output` 字段不识别、`help` 被当任务 | 前端内嵌 master，同批发版；发版说明禁止混用 |
| 旧脚本调 `/c2/cmd` 传裸命令 | 业务失败 | 明确错误提示 `shell <命令>`；发版说明；`host.cmd` 已代拼 |
| 指令执行预算 10 秒对慢 `GetHostInfo` 偏紧 | 极端情况下误报超时 | 预算覆盖 `GetHostInfo`+入队；SDK 用剩余 deadline 收敛；真超时以业务失败回报，不写离线 |

## Test Plan

**单元/集成（提交前）**：

- SDK：`cd sdk && make check`（格式化、vet、单测、契约漂移）。覆盖注册校验、help 可用性标注、`shell` 原文透传、`execute` 引号分词、未知/不可用指令、panic、超时、输出截断、队列回调失败、日志不含输出。
- 内置监听器：`go test ./internal/httpworker/rpcserver/` 覆盖 `help`、`shell`→`0xA1`、`execute`→`0xB2`、`sleep`→`0x002`、离线/队列满透传、未知指令、feature 声明。
- master：`go test ./internal/master/api/` 覆盖 `HostExec` shell/execute/help/自定义/未知、`UNIMPLEMENTED` 返回可读错误且不写离线、任务统计、审计、MCP 工具与快照。
- 全仓：`go build -mod=vendor ./...`、`go vet`、相关包 `go test`。
- 前端：`cd web-client && npm run lint && npm run test`；涉及路由/表单交互时 `npm run test:e2e`。

**端到端（用户提供的虚拟机）**：

1. 在 `root@192.168.178.155` 部署 master 与 http 监听器（Linux/amd64 二进制或源码构建），前端用内嵌产物；使用独立目录与端口（如 master `:8081`、监听器控制面 `:27011`、gRPC `:7911`）避免影响 VM 上既有部署；在 master 前端添加监听器节点。
2. 用监听器为 `admin@192.168.124.45`（Windows 7）与 `admin@192.168.124.47`（Server 2012）生成后门并运行，确认两台主机上线、互通路由正常。
3. 主机详情依次验证：
   - `help` → 列出 `shell` / `execute` / `sleep` / `help`，无任务日志行；
   - `shell whoami` → 任务日志出现 `0xA1` + 回显；
   - `execute C:\Windows\System32\whoami.exe` → 任务日志出现 `0xB2` + 回显；
   - `execute "C:\Program Files\..." ...` → 引号路径正确；
   - `sleep 30` → `0x002` 任务，主机睡眠倒计时变化；
   - 未知指令 → 业务失败提示 `help`；
   - 离线主机下发 → 可读失败、不产生任务；
   - 审计日志有完整命令行、无 help 输出正文；任务日志有类型/内容与结果、无凭据。
4. `openspec validate --all` 通过；`tasks.md` 全部勾选。

## Migration

无数据/配置迁移。平台开发阶段不保留旧监听器兼容路径：master 与监听器、前端同批部署即可。唯一需要操作员改变的是 `/c2/cmd` 的输入语法：裸命令改成 `shell <命令>`（前端与 MCP `host.cmd` 已代劳）。

## Alternatives Considered

- **master 侧指令表**：实现简单，但每接一种协议/每条自定义指令都要改 master，违背协议中立；`help` 也无法反映节点实际命令集。否决。
- **复用 `ConsoleExec`**：控制台是节点运维面（`worker:danger`）、不产生主机任务；混用会让权限与审计失真。否决。
- **新增任务类型 `0xBA` 承载整行指令**：需要四棵模板树、C stager、`beaconsdk` 与全部在网后门升级；且 `help` 仍要往返。否决。
- **后门侧指令注册表**：最接近 CS，但要求后门协议承载指令表与 help 查询，第三方协议与存量后门全部要改；监听器侧注册已达到「扩展指令」目标。否决。
- **裸命令回落 shell**：兼容性最好，但保留「所有输入都是 shell」的旧心智，并让未知指令静默变 shell。否决。
