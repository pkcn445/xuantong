# ListenerWorkerService（监听器节点）

监听器节点是**协议中立**的一类节点：master 只经本服务管理主机台账、下发任务、取回结果；监听器与后门之间的传输协议、加密封装、上线握手、心跳机制**完全由实现者定义**，本规范不作要求，master 也不感知。

## 1. 身份

| 项 | 值 |
|---|---|
| 服务 | `vb.ListenerWorkerService` |
| `kind` | `listener`（固定，不能由使用者填写） |
| `spec` | 实现者声明的协议标识，形如 `<协议名>/v<主版本>`（如 `tcp/v1`、`dns/v1`） |
| 内置实现 | `http/v1`（HTTP 控制面 + 后门编译）；第三方可自声明其它协议 |

`spec` 的格式 MUST 匹配 `^[a-z][a-z0-9-]{1,15}/v[0-9]{1,3}$`。`meta_json.protocol` MUST 与 `spec` 相同。同一类别下可并存多种协议的监听器，master 按 `spec` 区分。

## 2. 方法表

| # | 方法 | 请求 → 应答 | 必需 | 说明 |
|---|---|---|---|---|
| 1 | `GetStatus` | `Empty → WorkerStatus` | 是 | 探活与身份发现；由 SDK 组装 |
| 2 | `ListHosts` | `Empty → HostList` | 是 | 本节点全部主机（含离线记录） |
| 3 | `ListHostsPaged` | `ListHostsReq → ListHostsRsp` | **否** | 节点侧分页与统计；未实现回 `UNIMPLEMENTED` |
| 4 | `GetHostInfo` | `HostIdReq → HostInfoMsg` | 是 | 单主机详情 |
| 5 | `RemoveHost` | `HostIdReq → Ack` | 是 | 移除主机记录 |
| 6 | `SetHostRemark` | `SetHostRemarkReq → Ack` | 是 | 修改备注；空备注表示清空 |
| 7 | `SendCommand` | `SendCommandReq → Ack` | 是 | 任务入队；`Ack.task_id` 回传稳定标识 |
| 8 | `GetTaskResults` | `TaskQueryReq → TaskResultList` | 是 | 结果代理；支持可选过滤与分片 |
| 9 | `ClearTaskResults` | `HostIdReq → Ack` | 是 | 清空某主机任务结果 |
| 10 | `GetFileDir` | `HostDirReq → HostDirRsp` | 是 | 目录缓存读取（0xA4 结果） |
| 11 | `GetBuilderMenu` | `BuilderMenuReq → BuilderMenuRsp` | **否** | 标准五段式生成菜单；未实现回 `UNIMPLEMENTED` |
| 12 | `GeneratePayload` | `GeneratePayloadReq → GeneratePayloadRsp` | **否** | 按菜单键生成载荷；未实现回 `UNIMPLEMENTED` |
| 13 | `ModConfig` | `ModConfigReq → Ack` | 是 | 修改后门回连地址，写回本地配置 |
| 14 | `ConsoleExec` | `ConsoleExecReq → ConsoleExecRsp` | **否** | 节点控制台命令执行；未实现回 `UNIMPLEMENTED` |
| 15 | `CreateLateralLink` | `CreateLateralLinkReq → CreateLateralLinkRsp` | **否** | 创建横向链路并编译叶子载荷；未实现回 `UNIMPLEMENTED` |
| 16 | `RevokeLateralLink` | `LateralLinkReq → Ack` | **否** | 撤销/删除横向链路；未实现回 `UNIMPLEMENTED` |
| 17 | `ListLateralLinks` | `ListLateralLinksReq → LateralLinkList` | **否** | 列举链路；未实现回 `UNIMPLEMENTED` |
| 18 | `GetLateralTask` | `LateralLinkReq → LateralTaskRsp` | **否** | 取 0xB6 内容；未实现回 `UNIMPLEMENTED` |
| 19 | `HostExec` | `HostExecReq → HostExecRsp` | **否** | 主机后门指令执行；未实现回 `UNIMPLEMENTED` |

方法总数 19，必需 10，可选 9。可选方法 MUST 在未实现时返回 `codes.Unimplemented`，master 有既定降级路径（分页降级为整表列举 + master 侧分页；生成菜单回五段全禁用菜单；控制台回「节点未升级或未实现控制台」业务提示；主机指令回「节点未实现主机指令」业务错误；横向链路回「节点未升级」且不写节点离线原因）。

## 3. 必需方法语义

### 3.1 `ListHosts` / `GetHostInfo`

- `ListHosts` 返回节点上全部主机（在线 + 离线历史）；`HostInfoMsg.id` 是稳定主机标识（如 `beacon_id`），MUST 非空且在节点内唯一。
- `GetHostInfo` 按 `host_id` 返回单主机；不存在时 SHOULD 返回 `nil, nil` 或空消息（由调用方判空），MUST NOT 返回 `codes.NotFound` 以外的节点故障。
- `HostInfoMsg` 的缓存字段：
  - `process`：旧格式进程串（`"pid,name "`）；
  - `process_json`：0xA2 v2 快照原文；
  - `process_at`：收到进程回报的 Unix 毫秒；
  - `current_process`：后门上线/心跳上报的当前 PID；
  - `caps`：后门任务能力（逗号分隔，如 `proc_inject_v1`）；
  - `sleep_time`、`alive_time`、`online`、`remark`；
  - `lateral`：横向链路元数据（直连主机为空）——见 3.1.1。
- 节点 MUST NOT 把 `access_key` 或会话密钥放进任何 `HostInfoMsg` 字段。

#### 3.1.1 `LateralInfo` 与拓扑视图

`HostInfoMsg.lateral`（字段 20，additive）是叶子主机的链路元数据：`link_id` /
`parent_host_id` / `root_host_id` / `depth` / `transport` / `direction` /
`parent_addr` / `state`。master 的控制台拓扑视图按它把主机挂到链路上。

- `parent_host_id` / `root_host_id` / `depth` MUST 由节点按本地链路台账计算，
  MUST NOT 由后门自报。
- `state` MUST 取 `sdk/lateral` 的状态词表（`pending` / `active` / `offline` /
  `closed` / `expired` / `orphaned`）。
- 任一字段 MUST NOT 含 `link_key` / `relay_key` / 凭据。

节点侧无需为此新增任何 RPC——拓扑视图消费的是既有的 `ListHosts` 与
`ListLateralLinks`。完整契约见 `sdk/spec/lateral-movement.md` 第 15 章。

### 3.2 `SendCommand`（核心）

请求：`{host_id, type, content, operator}`。

要求：

- 节点 MUST 校验 `host_id` 存在；不存在返回 `ok=false` + 可读原因，MUST NOT 返回 gRPC 错误。
- 节点 MUST 把 `content` **原样**入本地任务队列，MUST NOT 解析、改写、截断或补全（0xA8 的细则见 [`../listener-plugin-loading.md`](../listener-plugin-loading.md)）。
- 入队成功 MUST 返回 `ok=true` 且 `task_id` 非空；`task_id` MUST 是稳定、可查询的标识（如任务日志 UUID），MUST NOT 每次查询变化。
- 入队失败（主机离线、队列满、通道不可用）MUST 返回 `ok=false`，MUST NOT 用 `Unavailable`/`Internal` 表达。
- 节点 SHOULD 持久化任务日志（类型、内容摘要、操作员、时间、结果）；任务日志中的凭据字段 MUST 脱敏。
- `type` 是字符串形式（如 `"0xA1"`），节点 MUST 按不透明字符串记录与转发，MUST NOT 维护一份会拒收新类型码的白名单。
- `operator` 是审计用的操作员名，节点 SHOULD 写入任务日志。

### 3.3 `GetTaskResults`

请求 `TaskQueryReq`：`host_id`（必填）、`task_id`、`type`、`time_from`、`time_to`、`limit`、`offset` 均可选。

- 空过滤条件 MUST 返回该主机的全部结果；`task_id` 非空时 MUST 精确匹配。
- 排序 MUST 为 `task_time` 倒序、同秒按 `id` 倒序，保证分页不重不漏。
- `limit=0` 表示不限，`offset=0` 表示从头；负数按 0 处理。
- 节点 MAY 在自身侧过滤/分页，但 master MUST 仍能二次过滤；节点返回的结果字段 MUST 足以让 master 做二次过滤（至少 `id`、`type`、`time`）。
- `TaskResult.result` 是任务输出；MUST NOT 包含凭据或密钥。节点 SHOULD 截断超大输出并给出可读说明。

### 3.4 `RemoveHost` / `SetHostRemark` / `ClearTaskResults`

- 三个方法都返回 `Ack`；目标不存在时 SHOULD 幂等地返回 `ok=true`，或返回 `ok=false` + 原因，不得用 gRPC 错误。
- `SetHostRemark` 的 `remark` 为空串表示清空备注。
- `ClearTaskResults` 清空该主机全部任务结果；清空行为 SHOULD 可审计。

### 3.5 `GetFileDir`

请求 `{host_id, path}`；返回 `HostDirRsp{ok, path, content}`，`content` 是 `[][]string` 的 JSON 文本（0xA4 结果缓存）。

- 缓存不存在时 MUST 返回 `ok=false` + 可读原因（如"目录缓存为空，请刷新"），MUST NOT 返回伪造的空目录。
- 节点 MUST NOT 把路径拼接成命令执行；目录读取由后门任务完成，节点只读缓存。

### 3.6 `ModConfig`

请求 `{public_addr}`；节点 MUST 校验地址形状（`host:port`），更新本地配置并让后续编译/下发使用新值；MUST 返回 `ok`。

- 节点 SHOULD 把新地址持久化到本地配置，重启不回退。
- 节点 MUST NOT 把 `public_addr` 与 `access_key` 混用或回显 `access_key`。

## 4. 可选方法

### 4.1 `ListHostsPaged`

请求 `ListHostsReq{limit, offset, keyword, status}`，返回 `ListHostsRsp{hosts, total, all, online, offline}`。

- `limit<=0` 取缺省 20，超过上限 200 按 200 截断；`offset<0` 取 0。
- `keyword` 对本地 IP、出口 IP、主机名、运行账户、备注做大小写不敏感的模糊匹配；`%`/`_` 按字面匹配。
- `status` 取 `online`/`offline`；空或未知值表示不过滤。
- 排序 MUST 与 `ListHosts` 一致（最近心跳倒序）。
- 在线判定 MUST 用节点侧内存会话状态；master 拿不到这份状态，不得在 master 侧重算。
- 统计口径：`all`/`online`/`offline` 是**关键字过滤后**的集合；`total` 是关键字与状态共同命中的条数。
- 未实现时 MUST 返回 `Unimplemented`，不得返回全量结果伪装成分页。

### 4.2 `GetBuilderMenu` / `GeneratePayload`

这两个方法构成 `builder-menu/v1` 载荷生成能力。实现要求见 [`../listener-builder.md`](../listener-builder.md)。要点：

- `GetBuilderMenu` MUST 返回五段式菜单（目标系统、系统架构、编译选项、载荷生成、特殊参数），`menu_version="builder-menu/v1"`，每段 `help` 非空、禁用项有 `disabled_reason`。
- `GeneratePayload` MUST 二次校验 `payload/os/arch/compile_options` 是否在菜单中且可用；非法请求返回 `ok=false` 且不产生产物。
- 产物 MUST 经 `push_grants` 的一次性凭据写入文件节点数据面；MUST NOT 要求监听器持有文件节点 `access_key`，MUST NOT 回退到控制面对象写入。
- 实现 `Builder` 的节点 MUST 在 `meta_json.features` 声明 `builder_v1`；声明/实现不一致时 SDK 拒绝启动。

### 4.3 `ConsoleExec`

节点控制台：master 搬运「一行命令 → 文本输出」，命令集由实现者自定义，`help` 是 SDK 固定保留命令。请求 `ConsoleExecReq{command, operator}`（`operator` 仅用于节点侧日志归属），应答 `ConsoleExecRsp{ok, message, output}`。

- 业务失败（空命令、超长、引号未闭合、未知命令、执行出错、命令超时、命令 panic）MUST 以 `ok=false + message` 表达，MUST NOT 用 gRPC 错误码——错误码会被 master 记为节点故障。
- 命令行长度上限 4096 字节；输出按 64KiB 截断并加尾标；超时路径 `output` 为空。
- 节点 MUST 在自身侧限制单命令执行时长（不晚于调用方 deadline 到期前以业务失败回报超时），MUST 保证单条命令崩溃不影响节点进程。
- `help` 列出全部已注册命令与摘要（含 help 自身），`help <命令名>` 返回单条用法；help 渲染不占执行预算。
- 节点侧系统日志 MUST 只记录命令行与操作员，MUST NOT 记录输出正文（输出由实现者命令决定，无法保证不含敏感材料）。
- 实现 `ConsoleProvider` 的节点 MUST 在 `meta_json.features` 声明 `console_v1`；声明/实现不一致时 SDK 拒绝启动。控制台不映射成能力清单操作（它是节点运维面，不是对主机的业务操作）。

### 4.4 `HostExec`

主机后门指令：master 把操作员输入的整行指令透传给监听器，节点解析并翻译成至多一条任务或立即文本输出。请求 `HostExecReq{host_id, command, operator}`（`command` 上限 64KiB；`operator` 仅用于节点侧日志归属），应答 `HostExecRsp{ok, message, output, task_id, queued, task_type}`。

- 固定指令 MUST 含 `shell <命令>`（命令名之后余下原文透传）、`execute <路径> [参数...]`（直接执行程序，引号感知分词）与 `help`（SDK 固定渲染）；其余指令由实现者自定义。
- `shell` MUST 以 `RawArgs=true` 注册，`execute` MUST 以 `RawArgs=false` 注册；缺少固定指令、注册 `help`、摘要非法或 `Run` 为空时 SDK MUST 在启动期失败。
- 任务类指令 MUST 经既有 `SendCommand` 语义入队与落任务日志（先落日志、再入队、受队列/体积上限约束、结果按 `(host_id, token)` 回写）；执行器 MUST NOT 自行建队列。
- 业务失败（空指令、超长、未知指令、参数不合法、主机离线、队列满、执行超时、panic）MUST 以 `ok=false + message` 表达，MUST NOT 用 gRPC 错误码；节点侧执行预算不超过 10 秒，输出按 64KiB 截断。
- `help`/本地输出 MUST NOT 写任务日志；节点系统日志 MUST 只记录操作员与命令行，MUST NOT 记录输出正文。
- 实现 `HostCommandProvider` 的节点 MUST 在 `meta_json.features` 声明 `host_command_v1`；声明/实现不一致时 SDK 拒绝启动。能力清单 SHOULD 声明 `host.command` / `host.command.help`。

### 4.5 横向链路与拓扑视图（`CreateLateralLink` / `RevokeLateralLink` / `ListLateralLinks` / `GetLateralTask`）

四个横向链路方法的完整语义见 [`../lateral-movement.md`](../lateral-movement.md)。与拓扑视图相关的约定：

- `ListLateralLinks` 是 master 控制台「网络拓扑」视图的边数据源；其 `LateralLinkMsg.state` MUST 取 `sdk/lateral` 的状态词表（`pending` / `active` / `offline` / `closed` / `expired` / `orphaned`）。
- `LateralLinkMsg` 的 `parent_host_id` / `child_host_id` 为主机标识；`child_host_id` 为空表示叶子尚未接入（投递中或待重试），master 在拓扑图上以目标地址伪节点呈现该边。
- 链路 `depth` 为根 0、直接子级 1。
- `ListLateralLinks` MUST NOT 返回 `link_key` / `relay_key` / 凭据。

### 4.6 横向凭据本已迁至文件节点

凭据本（平台级凭据资产）的持有方已唯一化为**文件节点**：四个方法
（`PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential`）
现在属于 `FileWorkerService`，见 [`fileworker.md`](fileworker.md) 的 4.5 节。

监听器节点不再提供凭据本方法，MUST NOT 在 `meta_json.features` 声明
`lateral_cred_v1`。凭据因此不再绑定监听器——任何监听器的父级都能引用同一条
凭据做横向投递。

## 5. `GetStatus` 与能力声明

- `kind` MUST 为 `listener`；`spec` 为声明的协议标识；`meta_json` MUST 至少含 `public_addr`、`protocol`，可选 `features` 与 `extra`。
- `meta_json.extra` 放协议专属公开信息（如监听端口、域名池），master 只展示、不解析；MUST NOT 放密钥。
- `capability_json` MUST 是合法 `xt-caps/v1`，`worker.kind=listener`、`worker.spec` 等于 `spec`。
- 能力清单是**整体采用**语义：节点给什么就是什么，master 不补内置操作。节点 MUST 只声明自身通道真正支持的操作；后门不支持注入/进程克隆时 MUST NOT 声明 `host.inject` 等操作。
- 使用 SDK 且不提供清单时，SDK 的缺省清单只含核心 `Service` 操作与已实现可选接口对应的操作，不自动声明 `host.inject`、`host.clone`、`host.proc.kill`、`host.terminal.*`、`proxy.forward.create`、`host.file.*`、`plugin.load`；这些操作必须由实现者显式提供完整清单。
- 声明了 `plugin.load` 的节点 MUST 能把 `0xA8` 原样送达后门（见 [`../listener-plugin-loading.md`](../listener-plugin-loading.md)）。
- 未实现 `Builder` 时 MUST NOT 声明 `implant.menu`/`implant.generate`；未实现 `PagedLister` 不影响能力清单（分页不是业务操作）。

## 6. 任务中转与插件加载

- 任务内容由 master 拼好，节点只排队与送达。节点 MUST NOT 维护"支持的任务类型"白名单来拒收新类型码——协议演进时旧节点应把未知类型原样送达，由后门回报"不支持"。
- `0xA8` 插件加载的五段内容、监听器不透明中转义务、任务标识与结果关联、凭据卫生见 [`../listener-plugin-loading.md`](../listener-plugin-loading.md)。
- 节点 MUST NOT 代替后门拉取插件、解析 BOF/ELF、执行插件或访问文件节点数据面。

## 7. 错误与并发

- 只读方法 MUST 可并发调用；`SendCommand`/`ModConfig` 的写入 SHOULD 串行化或使用并发安全结构。
- 业务失败一律 `ok=false`；可选方法未实现一律 `Unimplemented`；不得用 `Unavailable`/`Internal`/`Unknown` 表达业务失败。
- handler panic MUST 被 recover（SDK 已内置），单个请求崩溃不得终止进程。
- 节点 MUST NOT 因为 master 不可达而停止工作；`SendCommand` 只依赖本地队列。

## 8. SDK 对应物

| SDK 符号 | 说明 |
|---|---|
| `listenerworker.Service` | 10 个必需方法的业务接口 |
| `listenerworker.PagedLister` | 可选：`ListHostsPaged` |
| `listenerworker.Builder` | 可选：`GetBuilderMenu` + `GeneratePayload` |
| `listenerworker.ConsoleProvider` | 可选：`ConsoleExec`（返回 `workersdk.ConsoleCommand` 命令集） |
| `listenerworker.HostCommandProvider` | 可选：`HostExec`（返回 `workersdk.HostCommand` 指令集） |
| `listenerworker.LateralProvider` | 可选：横向链路四方法；实现必须声明 `lateral_v1` |
| `workersdk.ConsoleCommand` / `ConsoleRegistry` / `ConsoleExecutor` | 命令定义、启动期注册校验与统一执行护栏（引号解析、固定 help、超时、panic 恢复、输出截断） |
| `workersdk.HostCommand` / `HostCommandRegistry` / `HostCommandExecutor` / `HostView` | 主机指令定义、启动期注册校验与统一护栏（固定命令必填、RawArgs 规则、help 可用性标注、超时、panic 恢复、输出截断） |
| `listenerworker.Options.Protocol` | 必填协议标识；SDK 校验格式 |
| `listenerworker.Options.Capability` | 完整能力清单；`nil` 用最小缺省清单（核心操作 + 已实现可选接口操作，可选接口对应操作按实现裁剪） |
| `listenerworker.Options.Features` | 行为特征；实现 `Builder` 必须声明 `builder_v1`，实现 `ConsoleProvider` 必须声明 `console_v1`，实现 `HostCommandProvider` 必须声明 `host_command_v1` |
| `listenerworker.Options.ExtraMeta` | 进 `meta_json.extra` 的协议专属元数据 |
| `listenerworker.PluginLoadTask` | `0xA8` 内容编解码（仅测试/工具，不用于转发改写） |

## 9. 合规检查要点

`workercheck -kind listener` 会检查：

1. 错误密钥被拒绝（`UNAUTHENTICATED`），正确密钥放行；
2. `GetStatus` 的 `kind=listener`、`spec` 匹配协议格式、`meta_json.protocol=spec`；
3. `capability_json` 合法，`worker.kind/spec` 与身份一致；
4. 10 个必需方法全部可调用（业务失败也算通过，`UNIMPLEMENTED` 算失败）；
5. 9 个可选方法返回业务结果或 `UNIMPLEMENTED`；
6. 应答与日志中不出现 `access_key`（工具侧扫描可见字段）。

## 10. 反例（会被判不合规）

- `SendCommand` 解析 `0xA8` 内容并"修正"成自己的格式。
- `SendCommand` 未入队就返回 `ok=true`，`task_id` 为空或每次变化。
- `ListHostsPaged` 未实现却返回全量结果（不是 `Unimplemented`）。
- 能力清单声明 `host.inject`，但通道根本不支持 `0xB4`。
- `meta_json` 里放 `access_key` 或 `payload_secret`。
- 用 `codes.Unavailable` 表示"主机离线"。
