# Spec Delta

## ADDED Requirements

### Requirement: WorkerStatus 增加节点能力清单字段

`WorkerStatus` MUST 增加 additive 字段 `capability_json`（字段 10），承载节点自述的 `xt-caps/v1` 能力清单 JSON 文本。五个内置 worker MUST 在 `GetStatus` 中填充该字段；旧 worker 未填充时 MUST 返回空串，调用方 MUST 视为「使用内置缺省清单」。新增字段 MUST NOT 改变既有字段编号、服务名、方法或调用语义；`capability_json` MUST NOT 包含任何密钥材料。

#### Scenario: 新 worker 返回能力清单

- **WHEN** master 对升级后的 http_bind_worker 调用 `GetStatus`
- **THEN** 应答包含非空的 `capability_json`，其 `schema` 为 `xt-caps/v1` 且 `worker.kind` 与该节点类型一致

#### Scenario: 旧 worker 兼容

- **WHEN** master 对未升级的 worker 调用 `GetStatus`
- **THEN** 调用成功，`capability_json` 为空串，master 回落内置缺省清单
- **AND** 其他字段与既有行为不变

#### Scenario: 能力清单不含密钥

- **WHEN** 检查任一 worker 上报的 `capability_json`
- **THEN** 内容只含操作 id、标题、描述、参数 schema 与风险档，不含接入密钥、beacon salt、token 或任何会话凭证
