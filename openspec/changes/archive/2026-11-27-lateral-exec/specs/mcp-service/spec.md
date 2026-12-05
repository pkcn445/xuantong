# Spec Delta

## ADDED Requirements

### Requirement: 横向投递与凭据本 MCP 工具

MCP 注册表 MUST 新增工具：`host.lateral.exec`（一键投递，参数含父级、目标、technique、transport、凭据或凭据引用、文件节点、cleanup、auto_start；风险档 **dangerous**，走人工审批）、`host.lateral.cred.list`（safe）、`host.lateral.cred.put`（dangerous，走审批）、`host.lateral.cred.del`（dangerous，走审批）。工具参数与返回 MUST NOT 含明文口令或 PULL 凭据；`exec` 返回只含 link_id 与产物元数据（object key、sha256）；审批记录的 `args_exec_json` 中口令按凭证类掩码。

#### Scenario: exec 走审批

- **WHEN** AI 调用 `host.lateral.exec`
- **THEN** master MUST 落 pending 审批记录并返回 approval_id
- **AND** 批准后按 `args_exec_json` 忠实重放编排

#### Scenario: 工具返回无凭据

- **WHEN** `host.lateral.cred.put` 创建成功
- **THEN** 返回 MUST 只含凭据 id 与元数据
- **AND** 明文 MUST NOT 出现在结果、日志与审批记录

### Requirement: 令牌操纵 MCP 工具

MCP 注册表 MUST 新增工具 `host.token.steal` / `host.token.make` / `host.token.revert` / `host.token.status`（均 normal 档，直接执行）。`make` 的口令参数 MUST 在审批快照与日志中掩码；工具调用写审计动作 `token_steal` / `token_make` / `token_revert`（操作人为 key 绑定账号）。

#### Scenario: make 审计不含口令

- **WHEN** AI 调用 `host.token.make` 成功
- **THEN** 审计 MUST 记录动作与目标用户名
- **AND** 口令 MUST NOT 出现在任何持久化记录
