# Spec Delta

## ADDED Requirements

### Requirement: HostInfoMsg 增加进程快照字段

`HostInfoMsg` MUST 增加 additive 字段 `process_json = 17` 与 `process_at = 18`。`process_json` MUST 承载最近一次 `0xA2` v2 快照的原始 JSON；`process_at` MUST 承载 http_bind_worker 收到该回报的 Unix 毫秒时间戳，`0` 表示未知。现有 `process` 字段 MUST 继续承载旧格式进程缓存（v2 回报时由 worker 从快照派生），三个字段 MUST NOT 混用。新增字段 MUST 为非破坏性演进，服务名、服务方法与既有字段语义 MUST NOT 改变。

#### Scenario: 新 worker 返回进程快照字段

- **WHEN** master 调用新 http_bind_worker 的 `GetHostInfo`
- **THEN** 应答 MUST 包含 `process_json` 与 `process_at`
- **AND** `process` MUST 仍为旧格式字符串，供旧调用方解析

#### Scenario: 旧调用方兼容

- **WHEN** 旧调用方按既有字段解析 `HostInfoMsg` 而不读取新字段
- **THEN** 解析结果与变更前一致
- **AND** 服务名、服务方法与既有字段语义 MUST NOT 改变

### Requirement: 进程快照字段的兼容处理

http_bind_worker MUST 在 `GetHostInfo` 应答中填充 `process_json` 与 `process_at`；`ListHosts` MAY 不返回进程缓存。旧 worker 不填新字段时 master MUST 按空串/`0` 处理。旧 worker 把 raw JSON 存入 `process` 且 `process_json` 为空时，master MUST 检测 `process` 是否以 `{` 开头并按 v2 解析；解析失败 MUST 按旧格式降级，MUST NOT 让接口失败。

#### Scenario: 旧 worker 不返回新字段

- **WHEN** master 调用旧 http_bind_worker 的 `GetHostInfo`
- **THEN** `process_json` MUST 为空串，`process_at` MUST 为 `0`
- **AND** master MUST 按 `process` 的内容决定按 v2 或旧格式解析

#### Scenario: 旧 worker 的 raw JSON

- **WHEN** 旧 worker 把新后门的 v2 JSON 原样写入 `process`
- **THEN** master MUST 检测首字符 `{` 并尝试按 v2 解析
- **AND** 解析失败时 MUST 按旧格式降级，MUST NOT 让接口失败
