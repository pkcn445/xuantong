# Spec Delta

## MODIFIED Requirements

### Requirement: 工具目录由 master 注册表与节点能力清单共同组装

master MUST 内置工具注册表（操作 id、所需权限点集合、风险档、参数 schema、执行器）。节点级工具 MUST 在台账中对其声明的**每一种**所需类型都存在至少一个节点、且每种类型至少一个节点的**有效能力清单**声明了该操作 id 时，才出现在 `tools/list`；任一类型缺失即整组隐藏。有效能力清单 MUST 按下列规则确定：节点自述清单校验通过、且其规范标识与该类型的内置缺省清单一致时，取自述与内置缺缺的并集（旧二进制节点的自述落后于 master 时不丢操作，自述多出的操作照样生效）；自述为空或校验不通过时回落该类型的内置缺省清单；自述的规范标识与内置缺省不一致（自定义节点）时以自述为准，其未声明的操作视为不支持。master 新增依赖新 worker RPC 的内置操作时 MUST 同时提升该类型的规范标识，否则旧节点会被并集规则视为已支持该操作。能力清单声明了 master 未注册执行器的操作 MUST 不作为工具暴露；`tools/call` 未知名 MUST 返回明确错误且 MUST NOT 执行任何动作（fail-closed）。工具参数 MUST 按注册表声明的 schema 校验，缺参或类型不符 MUST 拒绝执行。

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

#### Scenario: 参数校验失败

- **WHEN** `tools/call` 缺少必填参数或参数类型不符
- **THEN** master 返回参数错误，不创建任务、不写审批记录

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

## ADDED Requirements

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

### Requirement: MCP 暴露生成菜单与产物列表

master MUST 提供 `implant.menu` 工具，返回监听器节点的五段式生成参数菜单（含禁用原因与默认值）；MUST 提供 `implant.artifact.list` 工具返回后门产物元数据列表。产物删除工具 MUST 使用元数据记录 ID，下载凭证 MUST 使用对象 key，两者 MUST NOT 混用；两个标识 MUST 能从同一列表结果获得。

#### Scenario: 菜单驱动生成

- **WHEN** AI 先调用 `implant.menu` 再用菜单键调用生成工具
- **THEN** 生成参数与菜单键一一对应，无需猜测参数名

#### Scenario: 产物列表闭环

- **WHEN** 生成完成后调用 `implant.artifact.list`
- **THEN** 列表同时给出删除用记录 ID 与下载用对象 key，下载凭证与删除互不混用
