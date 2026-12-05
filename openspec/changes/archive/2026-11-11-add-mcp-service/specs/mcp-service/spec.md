# Spec Delta

## Purpose

定义玄同 master 面向 AI 工具的 MCP（Model Context Protocol）接入面和人工把关机制：AI 凭操作员签发的 16 位 key 发现并调用平台工具，删除与破坏类操作一律拦截、由操作员在控制台审批后执行，全部调用与拦截可审计。

## ADDED Requirements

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

`tools/call` MUST 以 key 绑定的操作员账号为准，实时解析该账号当前角色的权限点后判定；MUST NOT 使用创建 key 时的权限快照。权限集缺失或不可解析时 MUST 按空集处理（fail-closed）。`tools/list` MUST 只返回该账号当前权限允许的工具。每次调用 MUST 写入执行日志，操作人为绑定账号，并标明来源为 MCP。

#### Scenario: 角色权限变更后即时生效

- **WHEN** 某账号的角色权限被调整，随后其 MCP key 调用工具
- **THEN** 判定使用调整后的权限，无需重建 key 或重新登录

#### Scenario: 权限不足

- **WHEN** 绑定账号不具备某工具所需权限点
- **THEN** `tools/list` 不展示该工具；直接 `tools/call` 该工具返回权限不足错误
- **AND** 执行日志记录该次失败的调用

#### Scenario: 审计归属

- **WHEN** MCP 成功执行一次主机命令
- **THEN** 执行日志的操作人为 key 绑定账号，动作类型标明为 MCP 工具调用，内容不含 key、token 或会话凭证

### Requirement: 工具目录由 master 注册表与节点能力清单共同组装

master MUST 内置工具注册表（操作 id、所需权限点、风险档、参数 schema、执行器）。节点级工具 MUST 在台账中存在其所需类型的节点、且该节点能力清单（或旧节点回落的内置清单）声明了该操作 id 时才出现在 `tools/list`。能力清单声明了 master 未注册执行器的操作 MUST 不作为工具暴露；`tools/call` 未知名 MUST 返回明确错误且 MUST NOT 执行任何动作（fail-closed）。工具参数 MUST 按注册表声明的 schema 校验，缺参或类型不符 MUST 拒绝执行。

#### Scenario: 节点能力声明缺失时不可调用

- **WHEN** 某操作只由能力清单声明、master 注册表没有对应执行器
- **THEN** `tools/list` 不包含该工具，直接调用返回不支持错误

#### Scenario: 无对应类型节点

- **WHEN** 台账中不存在任何 http 监听器节点
- **THEN** 依赖监听器节点的工具不出现在 `tools/list` 中

#### Scenario: 参数校验失败

- **WHEN** `tools/call` 缺少必填参数或参数类型不符
- **THEN** master 返回参数错误，不创建任务、不写审批记录

### Requirement: 危险操作拦截并等待人工审批

风险档为 `dangerous` 的操作 MUST NOT 直接执行：`tools/call` MUST 持久化一条待审批记录（含操作、绑定账号、脱敏参数、过期时间），并立即返回包含 `approval_id` 的文本结果，提示调用方通过审批状态工具轮询。审批状态 MUST 为 `pending` / `approved` / `rejected` / `expired` 之一。待审批记录超过 TTL（默认 600 秒）MUST 自动过期且 MUST NOT 再被批准。批准 MUST 原子地只执行一次，执行结果回填后可被轮询读取；拒绝与过期 MUST NOT 执行该操作。

#### Scenario: 危险调用被拦截

- **WHEN** AI 调用删除主机文件的工具
- **THEN** master 不向任何 worker 下发任务，创建 `pending` 审批记录并返回 `approval_id`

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

处理审批的操作员 MUST 同时具备 `mcp:op` 权限点与该操作所需的业务权限点；缺少任一 MUST 被拒绝且记录保持 `pending`。审批决定、批准后的执行结果与拒绝理由 MUST 写入执行日志。

#### Scenario: 审批人缺少底层权限

- **WHEN** 只具备 `mcp:op` 但不具备该操作业务权限点的操作员批准记录
- **THEN** 请求被拒绝，记录仍为 `pending`，操作不执行

#### Scenario: 审批留痕

- **WHEN** 具备双重权限的操作员批准记录
- **THEN** 执行日志记录审批人、操作 id、绑定账号与决定结果

### Requirement: 拦截与审批记录持久化并可查询

审批/拦截记录 MUST 持久化在 master 数据库，重启后仍可查询。控制台 MUST 提供按状态（待审批/已批准/已拒绝/已过期）与操作 id 筛选的分页查询；记录 MUST 展示发起账号、操作、参数摘要、时间线（请求/决定/过期）与执行结果或拒绝理由。参数摘要 MUST 按白名单提取并脱敏，MUST NOT 包含 MCP key、一次性 token、会话密钥或 ws 地址；超长内容 MUST 截断。

#### Scenario: 重启后记录仍在

- **WHEN** master 进程重启后操作员查询拦截记录
- **THEN** 重启前的待审批与已决记录仍可见，状态不变

#### Scenario: 脱敏展示

- **WHEN** 一条审批记录的参数包含文件路径与主机标识
- **THEN** 列表与详情可读展示这些字段，且不出现任何 key、token 或会话凭证

### Requirement: 审批轮询工具

MCP MUST 提供只读的审批状态查询工具：按 `approval_id` 返回状态、执行结果或拒绝理由；MUST NOT 返回其他账号或与调用方 key 无关的记录。另 MAY 提供按状态列出本人近期记录的列表工具。

#### Scenario: 轮询本人记录

- **WHEN** 调用方以创建该记录所用的 key 轮询 `approval_id`
- **THEN** 返回该记录的状态与结果

#### Scenario: 轮询他人记录

- **WHEN** 调用方轮询不属于其绑定账号的审批记录
- **THEN** 返回未找到，不泄露记录内容
