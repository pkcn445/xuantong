# mcp-service Specification（Delta）

## MODIFIED Requirements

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
