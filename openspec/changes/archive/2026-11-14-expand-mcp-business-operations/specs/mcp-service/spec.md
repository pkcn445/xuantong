# Spec Delta

## ADDED Requirements

### Requirement: MCP 暴露受控主机与节点生命周期全量操作

master MUST 为主机侧既有控制台能力提供 MCP 工具：`host.exit`、`host.remark`、`host.settime`、`host.proc.fake`、`host.exec`、`host.file.zip`、`host.dir.create`、`host.file.rename`、`host.tasklog.clear`。任务类工具 MUST 返回本次任务标识 `task_id`；拒绝类（remark）与清空类操作 MUST 返回可读结果。master MUST 为节点台账提供 `worker.add`、`worker.remove`、`worker.probe`、`worker.server.get`、`worker.server.set`、`worker.yunfunc.get`、`worker.yunfunc.set` 工具；`platform.worker.list` MUST 支持按 `kind` 过滤，`kind=http` 与 `kind=file` 分别等价于旧 `getendpoints` 与 `getresources` 能力。上述工具的权限点 MUST 与控制台对应路由一致；`host.exit` 与 `host.tasklog.clear` 的风险档 MUST 为 `dangerous`。添加节点工具 MUST 以 `access_key` 参数接收接入密钥，MUST NOT 在工具结果、执行日志或审批记录中回显该密钥。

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

master MUST 提供插件工具 `plugin.list`、`plugin.info`、`plugin.load`；日志工具 `log.system.list`、`log.audit.list`、`log.audit.clear`；用户工具 `user.list`、`user.add`、`user.rename`、`user.role.set`、`user.password.reset`、`user.delete`、`user.loginlog`、`user.role.options`；角色工具 `role.list`、`role.add`、`role.perms.set`、`role.delete`、`role.perm.catalog`。`plugin.load` MUST 同时要求 `host:op` 与对应文件节点的能力声明，BOF 参数 MUST 经插件 manifest 打包，参数正文 MUST NOT 写入执行日志。`user.list` MUST NOT 返回口令密文；`user.add` 与 `user.password.reset` 的一次性口令 MUST 只在本次工具响应中出现。`user.delete`、`role.delete`、`log.audit.clear` 的风险档 MUST 为 `dangerous`。上述工具的权限点 MUST 分别与控制台的 `file:view|op|danger`、`log:view|danger`、`user:manage`、`role:manage` 路由一致。

#### Scenario: 用户列表不含口令密文

- **WHEN** AI 调用 `user.list`
- **THEN** 结果包含用户名、角色与 id，MUST NOT 包含 `password` 字段

#### Scenario: 创建用户回显一次性口令

- **WHEN** AI 调用 `user.add` 且未指定口令
- **THEN** 响应携带随机生成的 `initial_password`
- **AND** 执行日志与审批记录中不出现该口令

#### Scenario: BOF 参数不落日志

- **WHEN** AI 调用 `plugin.load` 并传入 BOF 参数对象
- **THEN** master 按 manifest 打包并下发 0xA8
- **AND** 执行日志只记录主机标识与插件 id，不记录参数正文或 base64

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

## MODIFIED Requirements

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

风险档为 `dangerous` 的操作 MUST NOT 直接执行：`tools/call` MUST 持久化一条待审批记录（含操作、绑定账号、脱敏参数、过期时间），并立即返回包含 `approval_id` 的文本结果，提示调用方通过审批状态工具轮询。审批状态 MUST 为 `pending` / `approved` / `rejected` / `expired` 之一。待审批记录超过 TTL（默认 600 秒）MUST 自动过期且 MUST NOT 再被批准。批准 MUST 原子地只执行一次，执行结果回填后可被轮询读取；拒绝与过期 MUST NOT 执行该操作。**`dangerous` 档 MUST 只用于不可逆或破坏性操作（删除、清空、终止、移除、服务关闭）；创建、改名、改权限、重置口令、创建 key、建立转发等追加型或可逆操作 MUST NOT 被拦截，其权限点仍按控制台路由判定。**

#### Scenario: 危险调用被拦截

- **WHEN** AI 调用删除主机文件的工具
- **THEN** master 不向任何 worker 下发任务，创建 `pending` 审批记录并返回 `approval_id`

#### Scenario: 追加型操作直接执行

- **WHEN** AI 调用 `proxy.forward.create` 或 `user.add`
- **THEN** 操作直接执行并返回结果，不创建审批记录
- **AND** 权限点仍要求控制台对应路由的档位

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
