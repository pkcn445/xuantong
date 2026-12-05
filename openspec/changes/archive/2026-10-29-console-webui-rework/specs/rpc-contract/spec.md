# Spec Delta

## ADDED Requirements

### Requirement: 主机信息透出当前进程 PID

`HostInfoMsg` MUST 新增 `current_process` 字段用于承载后门上线/心跳上报的当前进程（PID）；http_bind_worker MUST 在 `ListHosts` 与 `GetHostInfo` 应答中填充该字段。现有 `process` 字段 MUST 继续保持“0xA2 进程列表缓存”的语义，两个字段 MUST NOT 混用。新增字段 MUST 为非破坏性演进：旧调用方忽略该字段时，其余字段与服务方法的行为保持不变。

#### Scenario: 主机列表返回当前 PID

- **WHEN** master 调用某 http_bind_worker 的 `ListHosts`
- **THEN** 每条 `HostInfoMsg` 的 `current_process` 为该主机最近一次上线/心跳上报的 PID
- **AND** `process` 字段不被 PID 覆盖，仍只承载进程列表缓存

#### Scenario: 单主机详情返回当前 PID

- **WHEN** master 调用 `GetHostInfo` 查询某台主机
- **THEN** 应答同时包含 `current_process`（PID）与 `process`（若有进程列表缓存）
- **AND** master 的主机视图把 `current_process` 透出给控制台

#### Scenario: 旧调用方兼容

- **WHEN** 旧调用方按既有字段解析 `HostInfoMsg` 而不读取 `current_process`
- **THEN** 解析结果与变更前一致，服务方法与其它字段语义不受影响
