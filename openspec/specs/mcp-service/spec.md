# mcp-service Specification

## Purpose

定义玄同 master 面向 AI 工具的 MCP（Model Context Protocol）接入面和人工把关机制：AI 凭操作员签发的 16 位 key 发现并调用平台工具，删除与破坏类操作一律拦截、由操作员在控制台审批后执行，全部调用与拦截可审计。

## Requirements

### Requirement: MCP 服务以无状态 HTTP 端点提供 JSON-RPC

master MUST 在同一控制台 HTTP 服务上提供 `POST /mcp` 端点，接受 MCP 的 Streamable HTTP 传输（无状态语义）：MUST NOT 要求会话标识，MUST NOT 下发 `Mcp-Session-Id`。请求体 MUST 为 JSON-RPC 2.0；`notifications/*` MUST 以 HTTP 202 空体应答；`GET /mcp` MUST 以 405 拒绝。端点 MUST NOT 使用控制台的会话令牌鉴权。

#### Scenario: 初始化握手

- **WHEN** 调用方以有效 MCP key 向 `POST /mcp` 发送 `initialize`
- **THEN** master 返回 JSON-RPC 结果，包含协商后的 `protocolVersion`、`capabilities.tools` 与服务端名称/版本
- **AND** 响应不包含任何会话标识，后续请求独立鉴权

#### Scenario: 通知请求

- **WHEN** 调用方发送 `notifications/initialized`
- **THEN** master 返回 HTTP 202 且响应体为空

#### Scenario: 非 POST 方法

- **WHEN** 调用方以 GET 访问 `/mcp`
- **THEN** master 返回 HTTP 405，不进入 JSON-RPC 处理

### Requirement: MCP 调用使用 16 位 key 鉴权

`/mcp` 请求 MUST 在 `Authorization` 头携带 `Bearer <16 位 key>`。master MUST 校验 key 存在、处于启用状态、其绑定操作员账号仍存在；校验 MUST 使用常量时间比较。鉴权失败 MUST 返回 JSON-RPC 错误（不泄露 key 是否存在），并 MUST 记入系统日志。明文 key MUST NOT 出现在任何日志、审计记录或列表响应中。

#### Scenario: 有效 key

- **WHEN** 调用方携带启用中的 16 位 key 调用 `tools/list`
- **THEN** master 正常返回工具列表，并刷新该 key 的最近使用时间

#### Scenario: 缺失或错误 key

- **WHEN** 调用方未携带 Authorization 头，或携带的 key 与任何启用中的 key 不匹配
- **THEN** master 返回 JSON-RPC 鉴权错误，不返回任何工具信息
- **AND** 该次失败写入系统日志，日志中不含 key 明文

#### Scenario: 绑定账号已被删除

- **WHEN** key 绑定账号已被删除后调用方仍使用该 key
- **THEN** master 以鉴权失败应答，且该 key 不会被重新关联到其他账号

### Requirement: 服务开关关闭时拒绝 MCP 调用

MCP 服务 MUST 有全局开关。关闭时 `initialize`、`tools/list` 与 `tools/call` MUST 返回可读的「服务未开启」错误，MUST NOT 执行任何工具；打开后无需重启即恢复。开关变更 MUST 写入执行日志，记录操作人。

#### Scenario: 关闭后调用

- **WHEN** 操作员在控制台关闭 MCP 服务，随后 AI 调用 `tools/list`
- **THEN** master 返回服务未开启的 JSON-RPC 错误，不返回工具列表
- **AND** 执行日志出现一条服务开关变更记录

#### Scenario: 重新开启

- **WHEN** 操作员重新开启 MCP 服务且请求方持有有效 key
- **THEN** 下一次调用立即恢复为正常应答

### Requirement: MCP key 由控制台创建与移除且明文仅回显一次

控制台 MUST 支持为当前操作员创建 MCP key 与移除既有 key。创建时 master MUST 用平台随机密钥生成器生成 16 位 key，把明文仅在创建响应中回显一次，落库 MUST 为 `secure_key` 加密的密文；key MUST 绑定创建时的操作员账号，MUST NOT 允许绑定到其他账号。key 列表 MUST 只展示备注、绑定账号、创建/最近使用时间与启用状态，MUST NOT 回显明文或密文片段。移除 MUST 立即令该 key 失效。绑定账号被删除时，其名下 key MUST 被自动禁用。

#### Scenario: 创建 key

- **WHEN** 具备 `mcp:danger` 权限的操作员在控制台创建 key 并填写备注
- **THEN** 响应一次性返回 16 位明文 key，写入执行日志的记录只含备注与绑定账号
- **AND** 再次查询列表时不出现该明文

#### Scenario: 移除 key

- **WHEN** 操作员移除某个 key
- **THEN** 使用该 key 的后续调用立即鉴权失败

#### Scenario: 绑定账号被删除

- **WHEN** 管理员删除某账号，该账号名下存在 MCP key
- **THEN** 这些 key 被禁用，不能再用于调用

### Requirement: MCP 调用按绑定账号当前权限实时判定

`tools/call` MUST 以 key 绑定的操作员账号为准，实时解析该账号当前角色的权限点后判定；MUST NOT 使用创建 key 时的权限快照。工具声明多个权限点时 MUST 全部成立才算有权，缺任一即按权限不足处理。权限集缺失或不可解析时 MUST 按空集处理（fail-closed）。`tools/list` MUST 只返回该账号当前权限允许的工具。每次调用 MUST 写入执行日志，操作人为绑定账号，并标明来源为 MCP。

#### Scenario: 角色权限变更后即时生效

- **WHEN** 某账号的角色权限被调整，随后其 MCP key 调用工具
- **THEN** 判定使用调整后的权限，无需重建 key 或重新登录

#### Scenario: 权限不足

- **WHEN** 绑定账号不具备某工具所需权限点
- **THEN** `tools/list` 不展示该工具；直接 `tools/call` 该工具返回权限不足错误
- **AND** 执行日志记录该次失败的调用

#### Scenario: 组合权限缺一不可

- **WHEN** 某工具声明需要 `host:op` 与 `file:op` 两个权限点，绑定账号只持有 `host:op`
- **THEN** `tools/list` 不展示该工具，直接调用返回权限不足，且缺哪个权限点在错误信息中可读

#### Scenario: 审计归属

- **WHEN** MCP 成功执行一次主机命令
- **THEN** 执行日志的操作人为 key 绑定账号，动作类型标明为 MCP 工具调用，内容不含 key、token 或会话凭证

### Requirement: 工具目录由 master 注册表与节点能力清单共同组装

master MUST 内置工具注册表（操作 id、所需权限点集合、风险档、参数 schema、执行器）。节点级工具 MUST 在台账中对其声明的**每一种**所需类型都存在至少一个节点、且每种类型至少一个节点的**有效能力清单**声明了该操作 id 时，才出现在 `tools/list`；任一类型缺失即整组隐藏。有效能力清单 MUST 按下列规则确定：节点自述清单校验通过、且其规范标识与该类型的内置缺省清单一致时，取自述与内置缺缺的并集（旧二进制节点的自述落后于 master 时不丢操作，自述多出的操作照样生效）；自述为空或校验不通过时回落该类型的内置缺省清单；自述的规范标识与内置缺省不一致（自定义节点）时以自述为准，其未声明的操作视为不支持。master 新增依赖新 worker RPC 的内置操作时 MUST 同时提升该类型的规范标识，否则旧节点会被并集规则视为已支持该操作。**五类节点的内置缺省清单 MUST 声明本规范要求的全部节点级操作（pty/nc/proxy 不得为空清单）；跨类型操作 MUST 在涉及的所有类型清单中以相同参数集合声明。** 能力清单的参数类型 MUST 支持 `string`、`integer`、`number`、`boolean`、`array` 与 `object`；`object` 仅作自由结构提示，MUST NOT 递归校验。能力清单声明了 master 未注册执行器的操作 MUST 不作为工具暴露；`tools/call` 未知名 MUST 返回明确错误且 MUST NOT 执行任何动作（fail-closed）。工具参数 MUST 按注册表声明的 schema 校验，缺参或类型不符 MUST 拒绝执行。

#### Scenario: 节点能力声明缺失时不可调用

- **WHEN** 某操作只由能力清单声明、master 注册表没有对应执行器
- **THEN** `tools/list` 不包含该工具，直接调用返回不支持错误

#### Scenario: 无对应类型节点

- **WHEN** 台账中不存在任何 http 监听器节点
- **THEN** 依赖监听器节点的工具不出现在 `tools/list` 中

#### Scenario: 多类型依赖缺一即隐藏

- **WHEN** 某工具声明依赖 http 与 file 两类节点，台账中只有 http 节点在线且 file 类型无任何节点
- **THEN** 该工具不出现在 `tools/list` 中，直接 `tools/call` 返回节点不可用错误

#### Scenario: 同版本旧节点不丢操作

- **WHEN** file 节点上报的自述清单合法但缺少 master 内置清单已声明的操作（如 `host.file.upload`）
- **THEN** 该操作仍出现在 `tools/list` 中，已部署节点无需先升级

#### Scenario: 五类清单覆盖跨类型操作

- **WHEN** 台账中同时存在 http 与 pty 节点
- **THEN** `host.terminal.open` 出现在 `tools/list` 中，因为两类节点的内置清单都声明了该操作

#### Scenario: 参数校验失败

- **WHEN** `tools/call` 缺少必填参数或参数类型不符
- **THEN** master 返回参数错误，不创建任务、不写审批记录

### Requirement: 危险操作拦截并等待人工审批

有效风险档为 `dangerous` 的调用 MUST NOT 直接执行。有效风险档取静态声明（注册表中操作的风险档）或按次判定的结果。`tools/call` MUST 持久化一条待审批记录（含操作、绑定账号、脱敏参数摘要、完整业务参数、过期时间），并立即返回包含 `approval_id` 的文本结果，提示调用方通过审批状态工具轮询。审批状态 MUST 为 `pending` / `approved` / `rejected` / `expired` 之一。待审批记录超过 TTL（默认 600 秒）MUST 自动过期且 MUST NOT 再被批准。批准 MUST 原子地只执行一次，执行结果回填后可被轮询读取；拒绝与过期 MUST NOT 执行该操作。**`dangerous` 档（静态或按次判定）MUST 只用于不可逆或破坏性操作（删除、清空、终止、移除、服务关闭、破坏性命令）；创建、改名、改权限、重置口令、创建 key、建立转发等追加型或可逆操作 MUST NOT 被拦截，其权限点仍按控制台路由判定。**

#### Scenario: 危险调用被拦截

- **WHEN** AI 调用删除主机文件的工具
- **THEN** master 不向任何 worker 下发任务，创建 `pending` 审批记录并返回 `approval_id`

#### Scenario: 追加型操作直接执行

- **WHEN** AI 调用 `proxy.forward.create` 或 `user.add`
- **THEN** 操作直接执行并返回结果，不创建审批记录
- **AND** 权限点仍要求控制台对应路由的档位

#### Scenario: 按次判定命中被拦截

- **WHEN** AI 调用声明了按次判定的命令工具且该次命令命中危险模式
- **THEN** master 不下发命令，创建 `pending` 审批记录并返回 `approval_id` 与命中原因

#### Scenario: 批准后执行并可轮询

- **WHEN** 操作员在控制台批准该记录，随后 AI 轮询审批状态
- **THEN** 操作按原参数执行一次，轮询结果包含执行结果与最终状态 `approved`

#### Scenario: 拒绝

- **WHEN** 操作员拒绝该记录
- **THEN** 操作不执行，轮询返回 `rejected`

#### Scenario: 超时过期

- **WHEN** 审批在 TTL 内未被处理
- **THEN** 记录状态变为 `expired`，此后批准请求被拒绝

#### Scenario: 并发批准只执行一次

- **WHEN** 两个操作员几乎同时批准同一条待审批记录
- **THEN** 只有一个批准成功，操作只执行一次，另一个请求得到记录已被处理的结果

### Requirement: 审批处理需要审批权限与底层业务权限

处理审批的操作员 MUST 同时具备 `mcp:op` 权限点与该操作所需的业务权限点；缺少任一 MUST 被拒绝且记录保持 `pending`。审批决定、批准后的执行结果与拒绝理由 MUST 写入执行日志。**MCP 面只提供撤回（`reject`）：`mcp.approval.decide` MUST 限定调用方只能处理本 key 发起的记录；批准 MUST 只能经控制台完成。**

#### Scenario: 审批人缺少底层权限

- **WHEN** 只具备 `mcp:op` 但不具备该操作业务权限点的操作员批准记录
- **THEN** 请求被拒绝，记录仍为 `pending`，操作不执行

#### Scenario: 审批留痕

- **WHEN** 具备双重权限的操作员批准记录
- **THEN** 执行日志记录审批人、操作 id、绑定账号与决定结果

#### Scenario: MCP 面不提供批准

- **WHEN** 调用方经 MCP 请求 `mcp.approval.decide` 并传 `decision=approve`
- **THEN** 参数校验拒绝，审批记录状态不变

### Requirement: 拦截与审批记录持久化并可查询

审批/拦截记录 MUST 持久化在 master 数据库，重启后仍可查询。拦截时 MUST 同时持久化完整业务参数（按注册表参数白名单提取，凭证类参数仍掩码，业务参数不截断），与脱敏参数摘要并存。控制台 MUST 提供按状态（待审批/已批准/已拒绝/已过期）与操作 id 筛选的分页查询；记录 MUST 展示发起账号、操作、参数摘要、时间线（请求/决定/过期）与执行结果或拒绝理由，详情 MUST 展示完整业务参数（如命令全文）供审批人决策。参数摘要 MUST 按白名单提取并脱敏，MUST NOT 包含 MCP key、一次性 token、会话密钥或 ws 地址；超长内容 MUST 截断。批准后执行 MUST 优先按完整业务参数忠实重放；存量记录无完整参数时 MUST 回落按摘要参数执行，行为与既有口径一致。

#### Scenario: 重启后记录仍在

- **WHEN** master 进程重启后操作员查询拦截记录
- **THEN** 重启前的待审批与已决记录仍可见，状态不变

#### Scenario: 脱敏展示

- **WHEN** 一条审批记录的参数包含文件路径与主机标识
- **THEN** 列表与详情可读展示这些字段，且不出现任何 key、token 或会话凭证

#### Scenario: 详情展示完整命令

- **WHEN** 操作员打开一条因危险命令被拦截的记录详情
- **THEN** 详情完整展示命令原文，审批人可见将要执行的确切内容

#### Scenario: 存量记录回落

- **WHEN** 一条升级前创建的审批记录（无完整参数）被批准
- **THEN** 执行回落按摘要参数进行，与既有行为一致

### Requirement: 审批轮询工具

MCP MUST 提供只读的审批状态查询工具：按 `approval_id` 返回状态、执行结果或拒绝理由；MUST NOT 返回其他账号或与调用方 key 无关的记录。另 MAY 提供按状态列出本人近期记录的列表工具。

#### Scenario: 轮询本人记录

- **WHEN** 调用方以创建该记录所用的 key 轮询 `approval_id`
- **THEN** 返回该记录的状态与结果

#### Scenario: 轮询他人记录

- **WHEN** 调用方轮询不属于其绑定账号的审批记录
- **THEN** 返回未找到，不泄露记录内容

### Requirement: MCP 调用按口径计数并持久化

master MUST 对每次命中注册表操作 id 的 `tools/call` 计数一次，并把计数持久化到 master 数据库的按日计数表中，重启后仍可查询。计数 MUST 分为三类：执行成功记为**成功**；参数校验失败（含按次判定入参不合法）、绑定账号权限不足、所需节点不可用与执行出错记为**失败**；有效风险档为 `dangerous`（静态声明或按次判定命中）的调用创建审批记录并返回 `approval_id` 时记为**拦截**。被拦截的调用 MUST NOT 计入成功或失败。未命中注册表操作 id 的 `tools/call` MUST NOT 计数。计数写入失败 MUST NOT 影响该次调用的结果。计数 MUST NOT 记录 MCP key、一次性 token、会话密钥或调用参数原文。

#### Scenario: 工具执行成功

- **WHEN** AI 调用一个只读工具且执行器返回成功
- **THEN** 该次调用在计数表中记一条成功，计数按「日期 × 操作 id」自增

#### Scenario: 工具执行失败

- **WHEN** AI 调用工具时缺少必填参数、绑定账号缺少该工具所需权限点，或执行器返回错误
- **THEN** 该次调用记一条失败，且失败原因不出现在计数数据中

#### Scenario: 危险操作被拦截

- **WHEN** AI 调用有效风险档为 `dangerous` 的工具（静态或按次判定命中）
- **THEN** 该次调用记一条拦截，既不记成功也不记失败
- **AND** 批准后该操作的实际执行结果出现在审批记录中，MUST NOT 再次计入调用计数

#### Scenario: 未知工具不计数

- **WHEN** AI 调用一个未在 master 注册表中的工具名
- **THEN** 返回明确的错误，且计数表不新增任何行

#### Scenario: 重启后计数仍在

- **WHEN** master 进程重启后查询调用统计
- **THEN** 重启前的累计计数与按天趋势保持不变

### Requirement: 控制台可查询 MCP 调用统计

master MUST 提供只读统计接口，按 `mcp:view` 权限点开放，接口 MUST NOT 写执行日志。响应 MUST 包含：全量累计的总调用数、成功数、失败数、拦截数与成功率（成功数除以成功数与失败数之和，无已执行调用时为 0）；当日同口径计数；按天的成功、失败与拦截三条趋势序列，缺失日期 MUST 以 0 补齐；以及按操作 id 聚合的明细（含总调用数、成功数、失败数、拦截数与成功率）。趋势窗口 MUST 可由请求指定，缺省为 7 天，上限 30 天，非法取值 MUST 回落缺省。响应 MUST NOT 包含 MCP key、一次性 token、会话凭证或调用参数原文。

#### Scenario: 查询统计

- **WHEN** 具备 `mcp:view` 的操作员查询调用统计
- **THEN** 返回累计计数、当日计数、按天趋势与按操作明细，各项数值与计数表一致

#### Scenario: 缺少权限点

- **WHEN** 不具备 `mcp:view` 的操作员查询调用统计
- **THEN** 请求被权限中间件拒绝，不返回统计数据

#### Scenario: 统计查询不入日志

- **WHEN** 操作员查询调用统计
- **THEN** 执行日志不新增记录

#### Scenario: 趋势窗口裁剪

- **WHEN** 请求指定 30 天窗口
- **THEN** 趋势最多返回 30 个自然日；指定非法天数时回落到缺省窗口

### Requirement: 任务下发返回稳定任务标识并支持精确查询

主机任务类 MCP 工具的响应 MUST 携带本次任务的稳定任务标识 `task_id`（即任务日志的 UUID），MUST NOT 暴露内部纳秒回写令牌。master MUST 提供 `host.task.get(host_id, task_id)` 工具：按 `(host_id, task_id)` 精确返回该任务的状态、类型与结果，结果文本支持分片；跨主机或未知 `task_id` MUST 返回未找到，MUST NOT 回退为「最新一条」。worker 未返回 `task_id` 时（旧节点）工具响应 MUST 明示降级，由调用方沿用任务日志查询。

#### Scenario: 精确取回同秒多任务

- **WHEN** 同一秒内对同一主机下发两条命令任务，随后分别以各自 `task_id` 调用 `host.task.get`
- **THEN** 两条任务各自返回自己的结果，互不串写

#### Scenario: 跨主机查询被拒绝

- **WHEN** 以主机 A 的 `host_id` 查询主机 B 的 `task_id`
- **THEN** 返回未找到，不返回主机 B 的任何任务内容

#### Scenario: 旧 worker 降级

- **WHEN** 主机所属监听器为不返回 `task_id` 的旧节点，任务类工具执行成功
- **THEN** 响应标明任务标识不可用并指引使用 `host.tasklog`，不虚构标识

### Requirement: 工具结果按白名单透传并支持分页

MCP 执行器复用控制台接口时，透传到工具结果的顶层字段 MUST 按工具逐个声明的白名单选取，MUST NOT 整包透传控制台响应。进程列表工具 MUST 额外透传 `format`、`process_json`、`process_at` 三个 v2 字段。任务结果与长列表类工具 MUST 支持 `offset`/`limit` 分片并在响应中回带 `next_offset` 与 `truncated`；未传分页参数时保持既有响应形状。分片 MUST NOT 在多字节 UTF-8 字符中间截断。

#### Scenario: 进程 v2 字段完整透传

- **WHEN** 调用进程列表工具且主机回报了 v2 进程快照
- **THEN** 结果包含 `format`、`process_json`、`process_at`，且不包含白名单外的控制台顶层字段

#### Scenario: 大结果分页

- **WHEN** 任务结果超过单次返回上限，调用方带 `offset`/`limit` 翻页
- **THEN** 每页返回 `next_offset` 与 `truncated`，拼回的完整文本与原始结果一致且无乱码字符

#### Scenario: 兼容默认形状

- **WHEN** 调用列表类工具且未传分页参数
- **THEN** 响应字段与既有形状一致，既有调用方解析不被破坏

### Requirement: MCP 工具调用记录业务参数审计

normal 及以上风险档的工具调用 MUST 在执行日志中记录业务必要参数（命令串、PID、路径、对象 key、节点名等），密钥类参数（`content_base64`、直传凭证、会话凭证、WS 地址）MUST 以掩码或省略形式呈现。危险操作批准后的真实执行成功/失败 MUST 写执行日志，MUST NOT 再次计入调用统计。只读工具失败（权限不足、参数错误）仍按既有口径记录。

#### Scenario: 命令参数入审计

- **WHEN** AI 通过 MCP 对主机下发命令
- **THEN** 执行日志的 MCP 记录包含命令原文、主机标识与操作人，不含任何凭证

#### Scenario: 上传内容不入审计

- **WHEN** AI 调用文件上传工具并携带 `content_base64`
- **THEN** 执行日志只记录文件名、目标桶/目录与大小摘要，不出现 base64 内容

#### Scenario: 批准执行不重复计数

- **WHEN** 危险操作被批准并真实执行
- **THEN** 执行日志新增一条执行结果记录，调用统计不再新增成功或失败计数

### Requirement: MCP 面可申请文件对象直传凭证

master MUST 提供 `file.object.grant` 工具：按桶与对象 key 申请短 TTL 直传凭证，下载方向支持 sync/file/plugin/trojan/shellcode 桶，上传方向支持策略允许的 file/temp/plugin 桶；桶与方向的权限 MUST 同时经过 master 预过滤与文件节点独立复核，MUST NOT 改变既有桶权限矩阵。响应 MUST 只包含直连地址、对象 key、方向与凭证材料；凭证 MUST NOT 写入执行日志、审批参数摘要或调用统计。

#### Scenario: 申请产物下载凭证

- **WHEN** 持有 `implant:danger` 的账号经 MCP 对 trojan 桶对象申请下载凭证
- **THEN** 响应携带短 TTL 直连信息，浏览器或客户端可凭它直连文件节点取回对象

#### Scenario: 越权申请被拒

- **WHEN** 只持有 `file:view` 的账号申请 shellcode 桶下载凭证
- **THEN** master 预过滤即拒绝；即使伪造请求到达文件节点，节点侧复核仍拒绝

#### Scenario: 凭证不入留痕

- **WHEN** `file.object.grant` 执行成功后检索执行日志与审批记录
- **THEN** 只见桶、对象 key 与操作人，不见任何凭证材料

### Requirement: MCP 上传文件桶对象必须登记元数据

MCP 工具把内容写入 file 桶后 MUST 登记文件存储元数据，使对象在文件管理页可见、可按对象 key 重复投递。master MUST 提供 `file.store.upload`（小文件便捷入口）、`file.store.register`（登记已直传对象）与 `host.file.dispatch`（把 file 桶既有对象投递到主机）；登记失败 MUST 尝试删除已传对象作为补偿，任务下发失败 MUST 保留文件记录并在响应中回带对象 key。

#### Scenario: 上传后可见可复用

- **WHEN** AI 经 `file.store.upload` 上传文件后查询文件存储列表
- **THEN** 该对象出现在列表中，且可再经 `host.file.dispatch` 重复投递而无需重传

#### Scenario: 登记失败补偿

- **WHEN** 对象上传成功但元数据登记失败
- **THEN** master 删除该已传对象并返回失败，不留孤儿对象

#### Scenario: 任务失败不丢文件

- **WHEN** `host.file.dispatch` 编排时任务下发失败
- **THEN** 响应明确失败原因并保留文件记录与对象 key，可重新投递

### Requirement: MCP 面可申请临时上传凭证

master MUST 提供 `file.curlkey.create`、`file.curlkey.list`、`file.curlkey.revoke` 三个工具，用于把文件节点的临时上传凭证签发给 AI 并交由目标机用 curl 直传文件。三个工具 MUST 依赖文件管理节点类型，并 MUST 只在台账中存在声明了对应操作的文件节点时出现在 `tools/list` 中。

`file.curlkey.create` 与 `file.curlkey.revoke` MUST 为常规风险档并直接执行，MUST NOT 走危险操作审批流程；`file.curlkey.list` MUST 为只读风险档。申请工具 MUST 复用控制台的权限点判定与文件节点选择口径。

凭证本体 MUST 只出现在申请工具的本次响应中，MUST NOT 写入审批记录、调用统计、执行日志或任何持久化载体；工具入参 MUST NOT 使用承载凭证本体的参数名，撤销工具 MUST 只接受非秘密的凭证标识。工具 MUST NOT 把携带凭证的完整上传地址写入执行日志。

#### Scenario: AI 申请临时上传凭证

- **WHEN** AI 以绑定账号持文件管理操作权限点的 MCP key 调用 `file.curlkey.create`
- **THEN** master 按权限点预过滤后向文件节点申请，响应携带凭证本体、凭证标识、数据面上传地址与过期时间
- **AND** 该调用不产生任何危险操作审批记录

#### Scenario: 列举凭证

- **WHEN** AI 调用 `file.curlkey.list`
- **THEN** 返回结果包含凭证标识、申请人、创建时间、过期时间与状态
- **AND** 返回结果 MUST NOT 包含凭证本体

#### Scenario: 按标识撤销凭证

- **WHEN** AI 以凭证标识调用 `file.curlkey.revoke`
- **THEN** 该凭证立即不可用，响应明确表示撤销结果
- **AND** 该调用不产生任何危险操作审批记录

#### Scenario: 节点未声明该操作时工具不出现

- **WHEN** 台账中的文件节点均未声明临时上传凭证相关操作
- **THEN** 三个工具不出现在 `tools/list` 中，直接调用返回不支持错误

### Requirement: MCP 暴露生成菜单与产物列表

master MUST 提供 `implant.menu` 工具，返回监听器节点的五段式生成参数菜单（含禁用原因与默认值）；MUST 提供 `implant.artifact.list` 工具返回后门产物元数据列表。产物删除工具 MUST 使用元数据记录 ID，下载凭证 MUST 使用对象 key，两者 MUST NOT 混用；两个标识 MUST 能从同一列表结果获得。

#### Scenario: 菜单驱动生成

- **WHEN** AI 先调用 `implant.menu` 再用菜单键调用生成工具
- **THEN** 生成参数与菜单键一一对应，无需猜测参数名

#### Scenario: 产物列表闭环

- **WHEN** 生成完成后调用 `implant.artifact.list`
- **THEN** 列表同时给出删除用记录 ID 与下载用对象 key，下载凭证与删除互不混用

### Requirement: MCP 暴露受控主机与节点生命周期全量操作

master MUST 为主机侧既有控制台能力提供 MCP 工具：`host.exit`、`host.remark`、`host.settime`、`host.clone`、`host.exec`、`host.file.zip`、`host.dir.create`、`host.file.rename`、`host.tasklog.clear`。任务类工具 MUST 返回本次任务标识 `task_id`；拒绝类（remark）与清空类操作 MUST 返回可读结果。master MUST 为节点台账提供 `worker.add`、`worker.remove`、`worker.probe`、`worker.server.get`、`worker.server.set`、`worker.yunfunc.get`、`worker.yunfunc.set` 工具；`platform.worker.list` MUST 支持按 `kind` 过滤，`kind=listener` 与 `kind=file` 分别等价于旧 `getendpoints` 与 `getresources` 能力。上述工具的权限点 MUST 与控制台对应路由一致；`host.exit` 与 `host.tasklog.clear` 的风险档 MUST 为 `dangerous`。添加节点工具 MUST 以 `access_key` 参数接收接入密钥，MUST NOT 在工具结果、执行日志或审批记录中回显该密钥。

`host.inject` 与 `host.clone` MUST 额外要求 `fileworker` 参数（文件管理节点名，即本次产物的落点）；缺参 MUST 返回可读错误且 MUST NOT 执行任何动作。参数值 MUST NOT 出现在工具结果、执行日志或审批记录之外的任何位置。

#### Scenario: 主机文件操作下发任务

- **WHEN** AI 调用 `host.dir.create` 传入主机标识、父目录与目录名
- **THEN** master 下发 0xB1 任务，任务内容为按目标系统拼接后的完整路径，响应携带 `task_id`

#### Scenario: 建目录路径语义

- **WHEN** AI 以父目录 `/tmp` 与目录名 `d` 调用 `host.dir.create`（目标系统 Linux）
- **THEN** 下发内容为 `0xB1|/tmp/d`，MUST NOT 把目录建到 `/tmp` 的上一级

#### Scenario: 节点接入密钥不入留痕

- **WHEN** AI 调用 `worker.add` 添加节点
- **THEN** 台账写入节点，工具结果只含名称/类型/地址/规范/版本/meta
- **AND** 执行日志与系统日志中不出现该 16 位接入密钥

#### Scenario: 节点类型过滤替代旧路径

- **WHEN** AI 调用 `platform.worker.list` 并指定 `kind=file`
- **THEN** 只返回文件管理节点，不再需要单独的 `getresources` 工具

#### Scenario: 注入工具缺少文件节点参数

- **WHEN** AI 调用 `host.inject` 未提供 `fileworker`
- **THEN** master 返回可读错误
- **AND** MUST NOT 下发任何注入任务

### Requirement: MCP 暴露 NC、端口转发与超级终端编排

master MUST 提供 NC 反弹主机工具 `nc.host.list`、`nc.host.remark`、`nc.host.close`、`nc.host.remove`、`nc.host.session`；端口转发工具 `proxy.forward.list`、`proxy.forward.create`、`proxy.forward.close`、`proxy.forward.remove`、`proxy.forward.remark`、`proxy.forward.redispatch`；以及超级终端工具 `host.terminal.open`。NC 工具 MUST 依赖 `nc` 节点，转发列表/关闭/删除/备注/重新下发 MUST 依赖 `proxy` 节点，转发创建 MUST 同时依赖 `proxy` 与 `http`，超级终端 MUST 同时依赖 `http` 与 `pty`。列表类工具 MUST 支持 `offset`/`limit` 分页。NC 终端与超级终端返回的 ws 地址、操作员 token、后门会话密钥，以及转发创建返回的 16 位转发 key 与控制 WS 地址 MUST NOT 回显在列表、执行日志或审批记录中；转发 key 与控制地址 MUST NOT 出现在创建/重新下发的工具结果中。`nc.host.remove` 与 `proxy.forward.remove` 的风险档 MUST 为 `dangerous`。

#### Scenario: 创建转发

- **WHEN** AI 调用 `proxy.forward.create` 传入代理节点、在线主机、监听端口与固定目标
- **THEN** master 校验端口区间与主机归属，创建转发并经监听器节点下发 0xB5
- **AND** 工具结果不含转发 key 与控制 WS 地址

#### Scenario: 终端凭证只回给调用方

- **WHEN** AI 调用 `nc.host.session` 或 `host.terminal.open`
- **THEN** 工具结果包含一次性终端地址与操作员凭证
- **AND** 执行日志与审批记录中检索不到这些凭证

#### Scenario: 无对应节点时整组隐藏

- **WHEN** 台账中没有任何 NC 节点
- **THEN** `nc.host.*` 工具不出现在 `tools/list` 中，直接调用返回节点不可用错误

### Requirement: MCP 暴露插件、日志、用户与角色管理

master MUST 提供插件工具 `plugin.list`、`plugin.info`、`plugin.load`，以及主机侧插件治理工具 `host.plugin.list` 与 `host.plugin.kill`；日志工具 `log.system.list`、`log.audit.list`、`log.audit.clear`；用户工具 `user.list`、`user.add`、`user.rename`、`user.role.set`、`user.password.reset`、`user.delete`、`user.loginlog`、`user.role.options`；角色工具 `role.list`、`role.add`、`role.perms.set`、`role.delete`、`role.perm.catalog`。`plugin.load` MUST 同时要求 `host:op` 与对应文件节点的能力声明，MUST 要求 `file_node` 参数指定插件取件来源节点，BOF 参数 MUST 经插件 manifest 打包，参数正文 MUST NOT 写入执行日志。`host.plugin.list` 的权限点 MUST 为 `host:view`、风险档 MUST 为 `safe`，返回本次任务标识 `task_id`，工具描述 MUST 说明插件列表结果经任务日志查询工具读取；`host.plugin.kill` 的权限点 MUST 为 `host:danger`、风险档 MUST 为 `dangerous`（经审批队列执行），参数为主机标识与十进制插件编号。两个工具对 `caps` 不含 `plugin_ctl_v1` 的主机 MUST 返回可读错误。`user.list` MUST NOT 返回口令密文；`user.add` 与 `user.password.reset` 的一次性口令 MUST 只在本次工具响应中出现。`user.delete`、`role.delete`、`log.audit.clear`、`host.plugin.kill` 的风险档 MUST 为 `dangerous`。上述工具的权限点 MUST 分别与控制台的 `file:view|op|danger`、`host:view|danger`、`log:view|danger`、`user:manage`、`role:manage` 路由一致。

`plugin.list` MUST 在每条插件记录中返回 `category` 与 `category_label`；MUST 接受可选参数 `category`（规范 ID 或 SDK 认可的别名），传入合法分类时 MUST 先过滤再分页，并保持 `total` / `truncated` / `next_offset` 的分页语义；传入无法识别的分类时 MUST 返回可读错误并列出合法分类，MUST NOT 静默返回未过滤列表。`category` 过滤 MUST NOT 改变插件记录中的 `manifest`、`filetype` 或其它既有字段。

`plugin.load` 缺 `file_node` 时 MUST 返回可读错误且 MUST NOT 执行任何动作；工具请求 MUST 把该节点名放进加载请求体，由 master 按 plugin-load 能力完成校验、对象确认与凭据铸发。执行日志 MUST 记录插件标识与所选文件节点，MUST NOT 记录凭据、插件对象 key 或参数正文。

#### Scenario: 用户列表不含口令密文

- **WHEN** AI 调用 `user.list`
- **THEN** 结果包含用户名、角色与 id，MUST NOT 包含 `password` 字段

#### Scenario: 创建用户回显一次性口令

- **WHEN** AI 调用 `user.add` 且未指定口令
- **THEN** 响应携带随机生成的 `initial_password`
- **AND** 执行日志与审批记录中不出现该口令

#### Scenario: BOF 参数不落日志

- **WHEN** AI 调用 `plugin.load` 并传入 BOF 参数对象与 `file_node`
- **THEN** master 按 manifest 打包并下发 0xA8
- **AND** 执行日志只记录主机标识、插件 id 与文件节点，不记录参数正文或 base64

#### Scenario: 缺少文件节点参数

- **WHEN** AI 调用 `plugin.load` 未提供 `file_node`
- **THEN** master 返回可读错误
- **AND** MUST NOT 下发任何加载任务，MUST NOT 铸发凭据

#### Scenario: 按分类过滤插件列表

- **WHEN** AI 调用 `plugin.list` 并传入 `category=credential_access`
- **THEN** 结果 MUST 只包含 `category=credential_access` 的插件
- **AND** 每条记录 MUST 带 `category` 与 `category_label`

#### Scenario: 非法分类被拒绝

- **WHEN** AI 调用 `plugin.list` 并传入目录之外的 `category`
- **THEN** 工具 MUST 返回可读错误并列出合法分类
- **AND** MUST NOT 返回未过滤的插件列表

#### Scenario: 插件治理列表工具

- **WHEN** AI 对一台 `caps` 含 `plugin_ctl_v1` 的在线主机调用 `host.plugin.list`
- **THEN** master 下发内容为 `list` 的 0xAB 任务并返回 `task_id`
- **AND** AI 凭任务日志查询取回 JSON 结果

#### Scenario: 插件终止走审批

- **WHEN** AI 调用 `host.plugin.kill` 传入主机标识与插件编号
- **THEN** 该调用 MUST 以 `dangerous` 风险档进入审批队列并返回 `approval_id`
- **AND** 批准后 master 才下发 `kill|<编号>` 的 0xAB 任务

### Requirement: MCP 暴露自身治理工具且审批只能撤回

master MUST 提供 `mcp.status`、`mcp.stats`、`mcp.setting`、`mcp.key.list`、`mcp.key.add`、`mcp.key.del` 与 `mcp.approval.decide` 工具。`mcp.setting` 与 `mcp.key.del` 的风险档 MUST 为 `dangerous`。`mcp.key.add` MUST 把明文 key 只在本次响应回显一次，落库为密文。`mcp.approval.decide` MUST 只接受 `reject`，MUST 校验记录属于调用方 key 与绑定账号，MUST NOT 提供批准入口；批准 MUST 只能由操作员在控制台完成。

#### Scenario: AI 不能自批危险操作

- **WHEN** AI 先调用一个危险工具拿到 `approval_id`，再调用 `mcp.approval.decide` 传 `decision=approve`
- **THEN** 参数校验拒绝该调用，审批记录仍为 `pending`

#### Scenario: 撤回本人的待审批操作

- **WHEN** AI 以创建记录所用的 key 调用 `mcp.approval.decide` 传 `decision=reject`
- **THEN** 记录状态变为 `rejected`，对应操作不执行

#### Scenario: 不能处理他人记录

- **WHEN** 另一把 key 尝试撤回不属于它的审批记录
- **THEN** 返回未找到，不泄露记录内容，状态不变

### Requirement: MCP 工具结果与审计的凭证脱敏

MCP 工具 MUST 复用控制台的参数白名单与脱敏口径：口令类、`access_key` 类、token/会话凭证/WS 地址类参数 MUST 以掩码或省略形式写入执行日志与审批参数摘要；`content_base64` 与 BOF 参数正文 MUST 只记录大小或占位符。凭证类结果（初始口令、MCP key 明文、终端凭证、文件直传凭证） MUST 只出现在当次工具响应中，MUST NOT 进入执行日志、系统日志、审批参数摘要或调用统计。`mcp.key.add`、`user.add`、`user.password.reset` 等返回凭证的工具按 `normal` 风险档直接执行，不创建审批记录，避免凭证被持久化到审批结果。

#### Scenario: 一次性口令不入统计

- **WHEN** AI 调用 `user.password.reset` 成功
- **THEN** 调用统计只新增操作 id 计数，不包含口令或用户 id

#### Scenario: 审批参数脱敏

- **WHEN** 一条 `worker.add` 审批记录被创建
- **THEN** 记录中的 `access_key` 参数为掩码，明文不可见

### Requirement: 危险命令按调用参数动态判定

master 的工具注册表 MUST 支持按次风险判定：工具声明判定函数，`tools/call` 在参数校验通过后、执行前调用。判定为危险的调用 MUST 走既有危险操作拦截路径，拦截响应 MUST 说明命中原因；判定函数入参不合法 MUST 以参数错误拒绝且不创建审批记录；批准后执行 MUST NOT 重新判定，MUST 按存储的完整参数原样执行一次。

#### Scenario: 破坏性命令被拦截

- **WHEN** AI 调用 `host.cmd` 传入匹配内置模式的命令（如整盘删除）
- **THEN** 该次调用不执行，落待审批记录并返回 `approval_id` 与命中原因

#### Scenario: 常规命令直接执行

- **WHEN** AI 调用 `host.cmd` 传入侦察类命令
- **THEN** 命令直接下发并返回任务标识，不创建审批记录

#### Scenario: 批准后按完整命令执行

- **WHEN** 一条被拦截的命令获操作员批准
- **THEN** master 按拦截时的完整命令原文执行一次，不重新判定、不截断

### Requirement: 危险命令判定规则由内置与追加模式清单构成

危险命令判定 MUST 由「内置模式清单 + 追加模式清单」构成正则匹配。内置清单为 master 代码常量、常开，覆盖 Linux 与 Windows 的不可逆命令模式（删除、格式化、磁盘写、关机重启、终止进程、删除用户）。追加清单持久化在 MCP 服务设置中（JSON 字符串数组），保存时 MUST 校验每条为合法正则且数量与长度有上限，非法 MUST 拒绝保存；查看与编辑 MUST 经控制台且要求 `mcp:danger`。该判定 MUST 作用于 `host.cmd`、`host.terminal.relay.exec` 与 `nc.relay.exec`；声明了按次判定的工具，其 `tools/list` 描述 MUST 说明存在按调用参数拦截的可能。

#### Scenario: 追加模式生效

- **WHEN** 操作员在控制台追加一条自定义正则，随后 AI 的命令命中该模式
- **THEN** 该次调用被拦截进审批，命中原因包含该追加模式

#### Scenario: 非法追加被拒绝

- **WHEN** 操作员保存包含非法正则的追加清单
- **THEN** 保存被拒绝并提示具体条目，既有清单不变

#### Scenario: 破坏性命令被拦截

- **WHEN** AI 调用 `host.cmd` 传入匹配内置模式的命令（如整盘删除）
- **THEN** 该次调用不执行，落待审批记录并返回 `approval_id` 与命中原因

#### Scenario: 常规命令直接执行

- **WHEN** AI 调用 `host.cmd` 传入侦察类命令
- **THEN** 命令直接下发并返回任务标识，不创建审批记录

#### Scenario: 追加模式生效

- **WHEN** 操作员在控制台追加一条自定义正则，随后 AI 的命令命中该模式
- **THEN** 该次调用被拦截进审批，命中原因包含该追加模式

#### Scenario: 非法追加被拒绝

- **WHEN** 操作员保存包含非法正则的追加清单
- **THEN** 保存被拒绝并提示具体条目，既有清单不变

#### Scenario: 批准后按完整命令执行

- **WHEN** 一条被拦截的命令获操作员批准
- **THEN** master 按拦截时的完整命令原文执行一次，不重新判定、不截断

### Requirement: MCP 进程克隆工具的语义与风险档

master MUST 提供 `host.clone` 工具表达进程克隆语义：以目标 PID 的映像克隆新进程并向其注入载荷。`host.clone` 的风险档 MUST 为 `dangerous`、权限点 MUST 为 `host:danger`，与控制台 `/api/v1/c2/clone` 路由一致；MUST NOT 继续以 `host.proc.fake` 这一标识暴露同一能力。`host.clone` MUST 要求 `fileworker` 参数指定本次产物的落点文件管理节点。该工具的下发编排、产物解析与凭证脱敏语义见 process-injection 能力。

#### Scenario: 进程克隆工具语义

- **WHEN** AI 调用 `host.clone` 传入主机标识、目标 PID 与文件管理节点名
- **THEN** master 按进程克隆能力校验主机平台与 `proc_clone_v1` 能力后下发 0xA3，响应携带 `task_id`
- **AND** 风险档为 `dangerous` 时 MUST 走危险操作审批流程
- **AND** 工具结果、执行日志与审批记录 MUST NOT 包含数据面地址、HTTP 拉取路由、一次性 token 或载荷摘要

#### Scenario: 旧工具标识不再暴露

- **WHEN** 调用方列出工具或调用 `host.proc.fake`
- **THEN** `tools/list` MUST NOT 出现 `host.proc.fake`
- **AND** 直接调用该旧标识 MUST 返回不支持错误且不执行任何动作

### Requirement: 横向投递与凭据本 MCP 工具

MCP 注册表 MUST 提供工具：`host.lateral.exec`（一键投递，参数含父级、目标、technique、transport、凭据或凭据引用、文件节点、cleanup、auto_start；风险档 **dangerous**，走人工审批）、`file.cred.list`（safe，`RequiredKinds` 为文件节点）、`file.cred.get`（normal，直接执行不进审批队列，需 `host:danger`，一次只回一条凭据明文）、`file.cred.put`（dangerous，走审批）、`file.cred.del`（dangerous，走审批）。凭据本工具的节点参数 MUST 为文件管理节点名，put 的 kind 参数支持 pw / hash / sshkey，get 的凭据参数 MUST 为凭据 id。除 `file.cred.get` 这条显式的按需工具外，工具参数与返回 MUST NOT 含明文口令、哈希、私钥或 PULL 凭据；`exec` 返回只含 link_id 与产物元数据（object key、sha256）；审批记录的 `args_json` 与 `args_exec_json` 中凭据类字段 MUST 为掩码，其真实值 MUST 只保存在 master 进程内存（按 approval_id 索引，拒绝 / 超时 / 执行后立即清除），批准时用它补齐参数后**忠实重放**；master 重启等导致内存值缺失时 MUST fail-closed（不执行、记录可读原因并提示重新发起），MUST NOT 拿掩码占位符顶替执行。`host.lateral.cred.*` 三个旧工具 MUST 移除（凭据本数据源已从监听器切换到文件节点）。

#### Scenario: exec 走审批

- **WHEN** AI 调用 `host.lateral.exec`
- **THEN** master MUST 落 pending 审批记录并返回 approval_id
- **AND** 批准后按内存补齐后的完整参数忠实重放

#### Scenario: 凭证参数审批重放

- **WHEN** AI 调用带凭证类参数的 dangerous 工具（如 `file.cred.put`）并被拦截
- **THEN** 审批记录的 `args_json` / `args_exec_json` 里该字段 MUST 是掩码
- **AND** 批准后 master MUST 用进程内存里的真实值补齐并执行
- **AND** 若内存值已缺失（如 master 重启）MUST 拒绝执行并记录可读原因

#### Scenario: 工具返回无凭据

- **WHEN** `file.cred.put` 创建成功
- **THEN** 返回 MUST 只含凭据 id 与元数据
- **AND** 明文 MUST NOT 出现在结果、日志与审批记录

#### Scenario: 明文按需取回

- **WHEN** AI 调用 `file.cred.get` 并指定凭据 id
- **THEN** 工具结果 MUST 含该条凭据的明文与元数据，且 MUST 只含这一条
- **AND** 明文 MUST NOT 出现在执行日志、审批记录与调用统计中
- **AND** 审计 MUST 记 `mcp_tool_call` 与 `cred_get`，内容只含 id、用户名与节点名

#### Scenario: 明文工具不进审批队列

- **WHEN** AI 调用 `file.cred.get`
- **THEN** master MUST 直接执行，MUST NOT 创建审批记录
- **AND** 工具结果 MUST NOT 被写进任何持久化记录

#### Scenario: 明文工具按权限与能力判定

- **WHEN** key 绑定账号缺少 `host:danger`，或台账中没有声明 `file.cred.get` 的文件节点
- **THEN** master MUST 拒绝调用（缺权限回权限错误，缺能力则该工具不在 `tools/list`）
- **AND** MUST NOT 触达文件节点

#### Scenario: 旧凭据工具不再注册

- **WHEN** `tools/list` 查询工具目录
- **THEN** 目录 MUST 含 `file.cred.{list,get,put,del}` 且 MUST NOT 含 `host.lateral.cred.*`
- **AND** 工具总数口径为按注册 id 去重（替换不增减注册数，本次新增一条 id）

### Requirement: 令牌操纵 MCP 工具

MCP 注册表 MUST 新增工具 `host.token.steal` / `host.token.make` / `host.token.revert` / `host.token.status`（均 normal 档，直接执行）。`make` 的口令参数 MUST 在审批快照与日志中掩码；工具调用写审计动作 `token_steal` / `token_make` / `token_revert`（操作人为 key 绑定账号）。

#### Scenario: make 审计不含口令

- **WHEN** AI 调用 `host.token.make` 成功
- **THEN** 审计 MUST 记录动作与目标用户名
- **AND** 口令 MUST NOT 出现在任何持久化记录

### Requirement: 网络拓扑 MCP 工具

master MUST 提供 `host.topology` 工具：只读查询聚合拓扑（与控制台 `POST /c2/topology/graph` 同一执行口径），风险档 **safe**、权限点 `host:view`、直接执行不落审批。参数支持可选的监听器节点过滤。返回 MUST 含节点摘要（主机标识、主机名、地址、系统、在线、深度、归属节点）、边摘要（源、目标、传输、technique、状态、投递终态）与统计，以及可读的文本汇总；MUST NOT 含 link_key、relay_key、凭据或会话密钥。MCP 工具调用按既有口径写 `mcp_tool_call` 审计（操作人为 key 绑定账号），调用计数按既有口径累计。

#### Scenario: 查询返回拓扑

- **WHEN** AI 持有效 key 调用 `host.topology`
- **THEN** 返回当前聚合拓扑的节点与边摘要及统计
- **AND** 任何节点或边数据中不出现密钥或凭据

#### Scenario: 空拓扑语义

- **WHEN** 所选范围内没有任何主机与链路
- **THEN** 返回空节点/空边与零统计，并在文本汇总中说明当前无主机
- **AND** 不视为调用失败

#### Scenario: 审计与统计

- **WHEN** `host.topology` 调用成功
- **THEN** 按既有口径写 `mcp_tool_call` 审计（操作人为 key 绑定账号）
- **AND** 调用统计照常计数
- **AND** 审计内容不含任何密钥或凭据

### Requirement: 危险命令追加模式清单的条目级管理接口

master MUST 提供危险命令追加模式清单的条目级管理接口：`POST /api/v1/mcp/danger/list`（读追加清单，要 `mcp:danger`）、`POST /api/v1/mcp/danger/builtin`（读内置清单，只读，要 `mcp:view`）、`POST /api/v1/mcp/danger/add`（追加一条，要 `mcp:danger`）、`POST /api/v1/mcp/danger/del`（按正则原文删除一条，要 `mcp:danger`）、`POST /api/v1/mcp/danger/save`（整表替换，要 `mcp:danger`）。追加清单 MUST 继续持久化在 MCP 服务设置中（JSON 字符串数组），MUST NOT 引入新的存储位置。

追加与删除 MUST 在服务端事务内完成读-改-写，MUST NOT 由调用方提交整表：两个操作员同时追加不同规则时两条 MUST 都生效，MUST NOT 出现后写覆盖先写的丢更新。追加与删除 MUST NOT 改动服务开关与审批有效期。

每条追加模式 MUST 通过既有校验（合法正则、单条长度上限 256 字符、清单条数上限 32），校验失败 MUST 拒绝并给出可读原因，既有清单 MUST NOT 改变。追加一条已存在的模式 MUST 拒绝；删除一条不存在的模式 MUST 拒绝并给出可读原因；条数已达上限时 MUST 拒绝追加。

`POST /api/v1/mcp/status` MUST NOT 再返回完整追加清单，MUST 只返回追加条数与内置条数计数；只具备 `mcp:view` 的调用方 MUST NOT 能读到追加清单正文。状态接口 MUST NOT 因清单损坏而失败。

清单 MUST 按条返回每条模式的校验结论：已存的一条正则即使已无法编译，也 MUST 照常列出并标出非法与原因，MUST NOT 让整个清单读不出来。

内置清单 MUST 以只读方式暴露（命中原因 + 正则源码），MUST NOT 可被追加、删除或覆盖。

已保存的清单损坏（无法解析为 JSON 数组）时，追加与删除 MUST fail-closed 拒绝并说明原因，`POST /api/v1/mcp/danger/save` MUST 作为修复通道整表覆盖损坏清单。清单损坏 MUST NOT 阻塞服务开关的开关动作。

清空清单（既有清单非空且请求提交空列表）MUST 要求显式确认标志，未带确认时 MUST 拒绝，既有清单 MUST 保持不变。

追加、删除与整表覆盖 MUST 写执行日志，记录操作人与所涉模式；改模式的动作 MUST NOT 记成服务开关。

#### Scenario: 追加一条模式

- **WHEN** 具备 `mcp:danger` 的操作员追加一条合法正则
- **THEN** 该条出现在清单末尾且即时生效，既有模式不变
- **AND** 执行日志出现一条该模式的变更记录

#### Scenario: 删除一条模式

- **WHEN** 具备 `mcp:danger` 的操作员删除一条已存在的模式
- **THEN** 该条从清单移除，命中该模式的命令不再按追加规则拦截
- **AND** 执行日志出现一条该模式的变更记录

#### Scenario: 非法模式被拒绝

- **WHEN** 操作员追加一条不是合法正则的模式
- **THEN** 请求被拒绝并提示具体原因，清单保持不变

#### Scenario: 重复模式被拒绝

- **WHEN** 操作员追加一条清单中已存在的模式
- **THEN** 请求被拒绝并提示该模式已存在，清单条数不变

#### Scenario: 删除不存在的模式

- **WHEN** 操作员删除一条清单中不存在的模式
- **THEN** 请求被拒绝并提示该模式不存在，清单不变

#### Scenario: 并发追加不丢更新

- **WHEN** 两个操作员同时追加不同的模式
- **THEN** 两条模式都出现在最终清单中

#### Scenario: 状态接口不返回清单正文

- **WHEN** 只具备 `mcp:view` 的调用方查询 MCP 服务状态
- **THEN** 响应只含追加模式条数与内置条数，不含任何追加模式的正文

#### Scenario: 内置清单只读

- **WHEN** 操作员查看内置危险模式清单
- **THEN** 每条内置模式展示命中原因与正则源码，且没有任何修改入口

#### Scenario: 损坏清单的修复通道

- **WHEN** 已保存的清单损坏导致追加与删除被拒绝
- **THEN** 整表保存接口接受一份合法清单并覆盖损坏内容

#### Scenario: 清空清单需要显式确认

- **WHEN** 既有清单非空时操作员提交一份空列表但未带确认标志
- **THEN** 请求被拒绝并提示需要显式确认，既有清单保持不变

### Requirement: MCP 提供代理端口探测与 TOP 编排工具

MCP 注册表 MUST 新增代理端口探测与 TOP 编排工具，工具名、权限点与风险档 MUST 为：

| 工具名 | 权限点 | 风险档 | 依赖类型 | 语义 |
|---|---|---|---|---|
| `proxy.port.recommend` | `proxy:view` | safe | `proxy` | 经代理节点推荐空闲监听端口（`ProbePort(port=0)`） |
| `proxy.port.check` | `proxy:view` | safe | `proxy` | 校验指定端口可用性（`ProbePort(port>0)`） |
| `proxy.top.graph` | `proxy:view` | safe | `proxy` | 只读代理 TOP 图数据（与控制台 `top/graph` 同一执行口径） |
| `proxy.top.status` | `proxy:view` | safe | `proxy` | 查询编排任务状态与进度 |
| `proxy.top.plan.save` | `proxy:op` | normal | `proxy` | 保存编排草稿 |
| `proxy.top.run` | `proxy:danger` | normal | `proxy`、`http` | 执行编排任务，立即返回 `running` |
| `proxy.top.abort` | `proxy:danger` | normal | `proxy` | 终止运行中的编排任务并尽力回滚 |
| `proxy.top.restore` | `proxy:danger` | dangerous | `proxy` | 删除本次执行创建的资源并恢复执行前图 |

所需类型 MUST 在台账中至少存在一个节点，且该类型至少一个节点的有效能力清单声明了对应操作 id 时，工具才出现在 `tools/list`；否则整组隐藏（fail-closed）。master 内置 proxy 能力清单 MUST 声明上述操作 id。工具名 MUST 与控制台路由一一对应（`/c2/proxy/port/recommend` → `proxy.port.recommend`，其余同理）；实现期若调整工具名，MUST 在同一变更内同步本节、`docs/mcp-tools.md` 与工具目录快照，MUST NOT 只改代码。只读工具 MUST 直接执行、不创建审批记录；`proxy.top.restore` MUST 以 `dangerous` 档进入审批队列并返回 `approval_id`，批准后 MUST 按既有口径忠实重放，审批人 MUST 同时持有 `mcp:op` 与 `proxy:danger`。

工具参数 MUST 含代理节点参数（`proxy_node`，可空取最早添加的在线代理节点）、`worker`/`plan_id`/`port` 等必要字段；`proxy.top.plan.save` MUST 接收 `worker`、`name` 与 `graph`（`nodes`/`edges`），`graph` 作为自由结构提示并按控制台同口径校验。工具结果 MUST NOT 含转发 key、控制 WS 地址、外部客户端凭据、互联通道口令或任何会话密钥；执行/失败原因 MUST 为可读文案。调用 MUST 按既有口径写 `mcp_tool_call` 审计与调用统计，危险档被拦截时记「被拦截」。

#### Scenario: 推荐端口工具

- **WHEN** AI 调用 `proxy.port.recommend` 并指定代理节点
- **THEN** master 调用该节点 `ProbePort(0)`，工具结果返回推荐端口与端口区间
- **AND** 不创建转发、不写审批记录，结果不含凭据

#### Scenario: 端口不可用

- **WHEN** AI 调用 `proxy.port.check` 检查一个被占用或越界的端口
- **THEN** 工具结果返回 `available=false` 与可读原因
- **AND** MUST NOT 占用端口或改变转发状态

#### Scenario: 查询 TOP 图与状态

- **WHEN** AI 调用 `proxy.top.graph` 或 `proxy.top.status`
- **THEN** 返回与控制台同口径的图数据或执行进度
- **AND** 结果不含任何 key、WS 地址或口令

#### Scenario: 恢复走审批

- **WHEN** AI 调用 `proxy.top.restore`
- **THEN** master MUST 创建 `pending` 审批记录并返回 `approval_id`，MUST NOT 立即删除资源
- **AND** 批准后按完整参数重放，拒绝或超时则资源保持不变

#### Scenario: 无代理节点时整组隐藏

- **WHEN** 台账中没有任何代理节点
- **THEN** 上述工具 MUST 不出现在 `tools/list`
- **AND** 直接调用 MUST 返回节点不可用错误

### Requirement: MCP 提供互联通道工具与转发创建的模式参数

MCP 注册表 MUST 新增互联通道工具：`proxy.link.list`（`proxy:view`，safe）、`proxy.link.create`（`proxy:danger`，normal）、`proxy.link.remove`（`proxy:danger`，dangerous）。`proxy.link.create` 参数 MUST 为下游代理节点、上游代理节点、名称与备注，上游 SOCKS5 出口转发、端口推荐与凭据流转 MUST 全部由 master 编排；工具结果 MUST 只含链路元数据（id、name、`peer_addr`、`peer_forward_id`、状态），MUST NOT 含 `password`、`client_key` 或上游转发 key。`proxy.link.remove` MUST 进入审批队列并返回 `approval_id`，批准后由 master 先删除下游链路再删除上游转发；上游转发删除失败时错误 MUST 给出遗留 `forward_id`。`proxy.link.list` MUST 返回元数据与状态，MUST NOT 回显口令。

既有 `proxy.forward.create` 工具 MUST 保持 `normal` 风险档与既有参数，并 MUST 新增 additive 参数：`mode`（`port`/`socks5`，缺省 `port`）、`exit_mode`（`beacon`/`worker`/`upstream`，缺省 `beacon`）、`upstream_link_id`（`exit_mode=upstream` 时必填）、`relay_transport`（`direct`/`lateral`，缺省 `direct`）。`mode=socks5` 时 `target` MAY 省略或传 `-`；`exit_mode=worker`/`upstream` 时 `host_id`/`listener_worker` MAY 省略。工具 MUST 复用控制台创建路径的全部校验与回滚语义，MUST NOT 为 MCP 单独实现一套编排。

上述工具的参数、结果、执行日志、审批记录的 `args_json`/`args_exec_json` MUST 对 `access_key`、`client_key`、互联通道口令、转发 key 与控制 WS 地址做掩码或省略；凭证类真实值 MUST 只存在于 master 进程内存或节点加密库，MUST NOT 持久化到审批结果。工具可见性 MUST 按代理节点有效能力清单判定（`upstream_v1` 对应互联通道操作），未声明时隐藏；调用 MUST 写 `mcp_tool_call` 审计与调用统计。

#### Scenario: 创建互联通道

- **WHEN** AI 调用 `proxy.link.create` 并指定下游与上游代理节点
- **THEN** master 编排上游 SOCKS5 转发与下游加密链路，工具结果只含链路元数据
- **AND** 执行日志、审批记录与结果中不出现口令或 `client_key`

#### Scenario: 删除互联通道走审批

- **WHEN** AI 调用 `proxy.link.remove`
- **THEN** master MUST 创建 `pending` 审批记录并返回 `approval_id`，MUST NOT 立即删除
- **AND** 批准后先删下游链路再删上游转发，上游删除失败时返回包含 `forward_id` 的可读错误

#### Scenario: 创建 SOCKS5 转发

- **WHEN** AI 调用 `proxy.forward.create` 并传入 `mode=socks5`、`exit_mode=beacon` 与在线主机
- **THEN** master 校验节点特征与主机 `caps`，创建 SOCKS5 转发并下发六段 0xB5
- **AND** 工具结果不含转发 key、控制 WS 地址或客户端凭据

#### Scenario: 参数非法与能力不足

- **WHEN** AI 传入非法 `mode`/`exit_mode` 组合、缺少 `upstream_link_id`，或节点未声明 `socks5_v1`/`upstream_v1`/`port_probe_v1`
- **THEN** master MUST 返回可读错误且 MUST NOT 执行创建
- **AND** 对应工具在能力未声明时 MUST 不从 `tools/list` 出现（fail-closed）

### Requirement: MCP 提供主机后门指令执行与帮助工具

master MUST 提供 `host.command` 与 `host.command.help` 两个工具，并 MUST 保持既有 `host.cmd` 的 shell 语义不变：

- `host.cmd`：参数 `host_id`、`command`（shell 命令串），master MUST 在内部拼成 `shell <command>` 后调用 `/api/v1/c2/cmd`；返回任务标识的既有语义不变。
- `host.command`：参数 `host_id`、`command`（整行后门指令，如 `shell whoami`、`execute ...`、`help`、扩展指令），master MUST 把整行交给 `/api/v1/c2/cmd` 链路（经 `HostExec` 原样透传给监听器）；产生任务时返回 `task_id` 与 `task_type`，`help`/本地输出时返回 `output` 且不产生任务。
- `host.command.help`：参数 `host_id`，只读，master MUST 以 `help` 调用同一链路并返回指令列表文本；该工具 MUST NOT 产生任务、MUST NOT 走危险操作审批。

`host.command` 的风险档 MUST 为 `normal`、权限点 MUST 为 `host:op`；`host.command.help` 的风险档 MUST 为 `safe`、权限点 MUST 为 `host:view`。`host.command` 的按次危险判定 MUST 只作用于首词为 `shell` 或 `execute` 的指令载荷（余下部分交给既有危险命令模式），首词为 `help` 或监听器自定义指令时 MUST NOT 套用 shell 正则——自定义指令的语义只有监听器实现者知道，节点本身已是全权受信方。工具描述 MUST 明示这一点。

两个新工具 MUST 依赖监听器节点类型，并 MUST 只在至少一个监听器节点的有效能力清单声明对应操作 id（`host.command` / `host.command.help`）时出现在 `tools/list`；声明缺失时按既有能力清单规则隐藏并返回不支持错误。工具结果 MUST 只返回任务标识、任务类型、状态或 `help` 文本；MUST NOT 附带节点接入密钥、一次性凭据、文件面会话密钥等内部材料。`host.command` 的指令行按既有 `host.cmd` 口径记录。

#### Scenario: AI 执行 shell 指令

- **WHEN** AI 调用 `host.command` 传入 `shell whoami`
- **THEN** master MUST 把整行透传给监听器节点并返回 `task_id` 与 `task_type=0xA1`
- **AND** MUST NOT 在 master 侧把整行重新拼成另一条命令

#### Scenario: AI 获取指令帮助

- **WHEN** AI 调用 `host.command.help`
- **THEN** master MUST 返回监听器节点渲染的指令列表文本
- **AND** MUST NOT 产生任务、MUST NOT 创建审批记录

#### Scenario: 危险 shell 载荷被拦截

- **WHEN** AI 通过 `host.command` 传入 `shell rm -rf /`
- **THEN** 该次调用 MUST 命中既有危险命令模式并走危险操作审批
- **AND** 审批记录的参数 MUST 为完整指令行（脱敏后）

#### Scenario: 自定义指令不套 shell 正则

- **WHEN** AI 通过 `host.command` 传入监听器自定义指令 `forensics collect`
- **THEN** master MUST NOT 用 shell 危险模式判定该自定义指令
- **AND** 是否产生任务由监听器节点按自己的指令表决定

#### Scenario: 旧 MCP 客户端不受影响

- **WHEN** 既有 AI 客户端继续调用 `host.cmd` 并传入裸 shell 命令
- **THEN** 行为与变更前一致：master 拼 `shell` 前缀后下发，返回 `task_id`
