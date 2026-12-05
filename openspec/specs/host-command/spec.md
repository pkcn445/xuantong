# host-command Specification

## Purpose
TBD - created by archiving change plugin-lifecycle-control. Update Purpose after archive.

## Requirements

### Requirement: 插件治理主机指令 plugin

内置 http/v1 监听器 MUST 支持 `plugin` 主机指令，整行按空格切分后翻译成至多一条 0xAB 任务：

- `plugin list` MUST 翻译为任务类型 `0xAB`、内容 `list`；
- `plugin kill <id>` MUST 翻译为任务类型 `0xAB`、内容 `kill|<id>`，`<id>` MUST 为正十进制数；
- 缺参数、多余参数或编号非数字 MUST 按业务失败处理（`Ok=false` 与可读原因），MUST NOT 使用 gRPC 错误码；
- 无参数的裸 `plugin` MUST 按业务失败并提示用法（`plugin list` / `plugin kill <id>`）。

该指令 MUST 出现在 `help` 输出中；指令只翻译任务，插件列表结果的读取走任务日志，与控制台路径一致。目标主机 `caps` 不含 `plugin_ctl_v1` 时任务仍可翻译下发（旧后门回报「不支持该功能」属预期，master 操作面经 caps 门控的提示以控制台/MCP 为准）。

#### Scenario: 列出运行中插件

- **WHEN** 操作员在节点控制台执行 `plugin list`
- **THEN** 监听器翻译并下发内容为 `list` 的 0xAB 任务
- **AND** 回报受理结果，插件列表经该任务的结果在任务日志可读

#### Scenario: 终止指定插件

- **WHEN** 操作员执行 `plugin kill 3`
- **THEN** 监听器翻译并下发内容为 `kill|3` 的 0xAB 任务
- **AND** 操作员执行 `plugin kill abc` 或 `plugin` 时 MUST 得到业务失败与用法提示，MUST NOT 下发任务

### Requirement: 主机指令以「指令名 + 参数」的整行形式下发

主机操作 MUST 可以以一条「指令名 + 参数」的整行文本下发。注册的指令名 MUST 为小写 ASCII 标识，操作员输入 MUST 按大小写不敏感匹配；指令名之后可选空白与参数。固定指令 MUST 包含：

- `shell <命令串>`：把命令名之后的**整行余下原文**交给目标系统的 shell 执行；平台 MUST NOT 对余下原文做引号剥除、转义或分词，空命令串 MUST 以业务失败拒绝。
- `execute <路径> [参数...]`：直接执行程序、不经 shell；路径 MUST 按引号感知规则解析（含空格的路径可用引号包裹），其余参数按空白分词；缺路径 MUST 以业务失败拒绝。
- `help [指令名]`：列出当前监听器支持的后门指令，或显示单条指令的摘要与用法。

`help` MUST 是保留名，由节点侧 SDK 统一渲染，MUST NOT 由监听器实现者注册；`shell` 与 `execute` MUST 是固定的必注册指令，实现主机指令的监听器 MUST NOT 缺失。其余指令由监听器实现者自定义，名称 MUST NOT 与固定指令冲突。指令名之后的参数 MUST NOT 由 master 重新解释或改写。

#### Scenario: shell 原文透传

- **WHEN** 操作员下发 `shell echo "a b" && whoami`
- **THEN** 监听器 MUST 把 `echo "a b" && whoami` 作为一条 `0xA1` 任务内容入队
- **AND** 目标 shell MUST 收到保留引号的完整命令串

#### Scenario: execute 解析路径与参数

- **WHEN** 操作员下发 `execute "C:\Program Files\App\app.exe" -silent`
- **THEN** 监听器 MUST 识别路径 `C:\Program Files\App\app.exe` 与参数 `-silent`
- **AND** 内置监听器 MUST 以 `路径|参数` 的内容格式下发 `0xB2`

#### Scenario: 固定指令缺失时拒绝启动

- **WHEN** 监听器实现者注册的命令集缺少 `shell` 或 `execute`，或注册了保留名 `help`
- **THEN** SDK MUST 在节点启动期失败并点名缺失/冲突的指令
- **AND** 节点 MUST NOT 以不合规的指令集上线

### Requirement: 主机指令由监听器节点解析并翻译成至多一条任务

master MUST 只把整行指令与操作员透传给主机所属监听器，MUST NOT 解释指令语义。监听器 MUST 解析指令、校验主机存在与指令可用性，并把指令翻译为**至多一条**任务（类型 + 内容）或立即文本输出。

任务 MUST 经既有 `SendCommand` 语义入队与落任务日志：先落 `c2_task_log`（凭据段仍按既有规则脱敏）、再入内存队列、受节点级与每主机级容量上限约束、结果仍按 `(host_id, token)` 精确回写。监听器 MUST NOT 绕过 `SendCommand` 直接入队，MUST NOT 改写 `SendCommand` 既有的内容不透明语义。

业务失败（空指令、指令超长、未知指令、参数不合法、指令在当前主机不可用、主机离线、队列满、执行超时、panic）MUST 以 `ok=false + message` 表达，MUST NOT 使用 gRPC 错误码——错误码会被 master 记为节点故障。监听器 MUST 对单条指令设置执行预算（不超过 10 秒），MUST 在调用方 deadline 到期前以业务失败回报超时，MUST recover 执行期 panic。

#### Scenario: shell 产生标准任务

- **WHEN** 操作员下发 `shell whoami`，主机在线且队列未满
- **THEN** 监听器 MUST 通过 `SendCommand` 入队一条 `0xA1`、内容为 `whoami` 的任务
- **AND** 返回 `ok=true`、`queued=true`、非空 `task_id` 与 `task_type=0xA1`

#### Scenario: 主机离线不入队

- **WHEN** 操作员向一台离线主机下发 `shell whoami`
- **THEN** 监听器 MUST 返回 `ok=false` 与「主机非存活」类可读原因
- **AND** MUST NOT 产生任务日志行、MUST NOT 入队

#### Scenario: 队列满时透传拒绝

- **WHEN** 节点待执行任务已达上限，操作员再下发一条 `shell` 指令
- **THEN** 监听器 MUST 返回 `ok=false` 与既有「任务队列已满」提示
- **AND** 拒绝 MUST 按既有留痕规则写入任务日志行，且该行不会被后门取走执行

#### Scenario: 未知指令不产生任务

- **WHEN** 操作员下发 `nosuchcommand arg`
- **THEN** 监听器 MUST 返回 `ok=false`，message 提示输入 `help` 查看可用指令
- **AND** MUST NOT 入队任何任务、MUST NOT 改写为 shell 命令

#### Scenario: 单条指令崩溃不带走节点

- **WHEN** 某条自定义指令的执行函数发生 panic
- **THEN** 该次调用 MUST 返回 `ok=false` 与「指令 panic」类原因
- **AND** 节点进程、队列与其它指令 MUST 继续正常工作

### Requirement: help 列出当前监听器支持的后门指令

`help` MUST 由节点侧渲染为文本输出，MUST NOT 产生任务、MUST NOT 写任务日志。无参数时输出 MUST 按指令名字典序列出当前监听器注册的**全部**指令（含 `help` 自身）与一行摘要，并说明 `help <指令名>` 可查看单条用法；`help <指令名>` MUST 返回摘要与用法两行，未知指令 MUST 以业务失败回报。

指令可用性 MUST 按主机平台与后门能力标注：`Available(host)` 为假的指令 MUST 在无参数 `help` 中标注「当前主机不可用」，MUST NOT 静默隐藏；`help <指令名>` 对不可用指令 MUST 展示用法并注明当前主机不可用。输出长度 MUST 受 64 KiB 截断并带截断标记。

#### Scenario: help 列出固定与扩展指令

- **WHEN** 操作员在在线 Windows 主机上执行 `help`
- **THEN** 输出 MUST 至少列出 `shell`、`execute`、`help` 与监听器注册的扩展指令
- **AND** 输出 MUST NOT 产生任务日志行

#### Scenario: 按主机能力标注

- **WHEN** 某扩展指令声明只对 Windows 主机可用，操作员在 Linux 主机上执行 `help`
- **THEN** 该指令 MUST 仍出现在输出中，并 MUST 标注「当前主机不可用」
- **AND** 直接在 Linux 主机上下发该指令 MUST 以业务失败拒绝

#### Scenario: 单条指令用法

- **WHEN** 操作员执行 `help execute`
- **THEN** 输出 MUST 含 `execute` 的摘要与用法
- **AND** 执行 `help nosuchcommand` MUST 以 `ok=false` 回报未知指令

### Requirement: 指令下发的审计与日志卫生

master MUST 在执行日志记录操作员、主机、完整指令行与结果摘要（成功/失败、任务标识或错误原因）；MUST NOT 记录 `help` 或本地即时输出的正文。监听器 MUST 在节点 `system_log` 记录操作员与完整指令行；MUST NOT 记录输出正文。

任务类指令的执行结果 MUST 仍按既有规则落 `c2_task_log.result` 并在主机执行日志展示；`help` 等本地输出 MUST NOT 写入任务日志、MUST NOT 被当成主机回显。指令行可能包含敏感参数，自定义指令实现 SHOULD NOT 要求把口令、令牌等秘密放在命令行上；需要秘密的操作应继续使用专用凭据/工具体系。

#### Scenario: 审计有命令行无输出

- **WHEN** 操作员执行 `help` 并取得多行输出
- **THEN** 执行日志 MUST 含一条 `cmd` 动作记录，内容为 `help`
- **AND** 该记录 MUST NOT 含 `help` 输出正文

#### Scenario: help 不落任务日志

- **WHEN** 操作员执行 `help`
- **THEN** 主机的任务日志 MUST NOT 新增行
- **AND** 页面 MUST 在本地输出面板展示 help 文本

#### Scenario: 任务结果仍可查

- **WHEN** `shell whoami` 的任务被后门执行并回报
- **THEN** 主机任务日志 MUST 按既有 `0xA1` 规则展示完整多行回显

### Requirement: 内置 http/v1 监听器的主机指令映射

内置 `http/v1` 监听器 MUST 实现 `HostExec` 与固定指令：

- `shell` → `0xA1`，内容为命令名之后的余下原文；
- `execute` → `0xB2`，内容为 `路径|参数`；路径包含 `|` 时 MUST 以业务失败拒绝（0xB2 以 `|` 分隔路径与参数）；
- `help` → 由 SDK 渲染，不产生任务。

内置监听器 MUST 至少提供一条扩展指令作为扩展示例（`sleep <秒>` → `0x002` 为推荐实现），并 MUST 在 `GetStatus` 的 `meta_json.features` 中声明 `host_command_v1`。本能力 MUST NOT 新增任务类型、MUST NOT 改变 `0xA1`/`0xB2`/`0x002` 的内容格式、MUST NOT 要求 Beacons 模板或 C stager 改动。

#### Scenario: 内置监听器的最小指令集

- **WHEN** 操作员对内置监听器节点的主机执行 `help`
- **THEN** 输出 MUST 含 `shell`、`execute`、`sleep` 与 `help`

#### Scenario: sleep 扩展指令

- **WHEN** 操作员执行 `sleep 30`
- **THEN** 内置监听器 MUST 以 `0x002`、内容 `30` 入队
- **AND** 非数字、零或负数 MUST 以业务失败拒绝且不下发任务

#### Scenario: execute 路径含分隔符

- **WHEN** 操作员执行 `execute "C:\a|b.exe"`
- **THEN** 内置监听器 MUST 以业务失败拒绝并说明路径不能包含 `|`
- **AND** MUST NOT 下发 `0xB2` 任务

#### Scenario: 特征声明

- **WHEN** master 探活内置 `http/v1` 监听器
- **THEN** `meta_json.features` MUST 含 `host_command_v1`
- **AND** 该特征 MUST NOT 作为 `HostExec` 入口的硬门控（未实现节点靠 `UNIMPLEMENTED` 识别）
