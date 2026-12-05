# Spec Delta

## ADDED Requirements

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
