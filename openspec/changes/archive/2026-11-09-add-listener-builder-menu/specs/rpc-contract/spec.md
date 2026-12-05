# Spec Delta

## ADDED Requirements

### Requirement: HttpWorkerService 增加标准生成菜单与通用生成方法

`HttpWorkerService` MUST 增加 additive 方法 `GetBuilderMenu` 与 `GeneratePayload` 及配套消息，用于监听器节点自描述五段式生成参数菜单与按菜单键生成载荷。旧 `GenerateTrojan`/`GenerateShellcode` MUST 保留且行为不变，新增方法 MUST NOT 改变服务名、旧字段或旧调用语义；未实现新方法的旧 worker MUST 继续可用旧方法。

#### Scenario: 新方法 additive 演进

- **WHEN** 新 master 调用新 worker 的 `GetBuilderMenu` 与 `GeneratePayload`
- **THEN** 调用按新消息正常返回
- **AND** 同一 worker 的旧 `GenerateTrojan`/`GenerateShellcode` 仍按原语义工作

#### Scenario: 旧 worker 缺新方法

- **WHEN** master 调用旧 worker 的 `GetBuilderMenu`
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** 旧 RPC 调用路径不受影响

### Requirement: 可选能力探测不污染节点离线原因

master 对可选能力方法（如 `GetBuilderMenu`）收到 `UNIMPLEMENTED` 时 MUST NOT 把该错误写入 worker 台账的离线原因；连接失败、超时与鉴权失败 MUST 仍按既有规则写入。节点在线状态 MUST NOT 因可选能力缺失而被误判为离线。

#### Scenario: 旧节点可选能力未实现

- **WHEN** master 对旧节点发起菜单探测并收到 `UNIMPLEMENTED`
- **THEN** 台账 `last_error` 保持原值或被清空
- **AND** 节点列表仍按既有在线状态展示

#### Scenario: 可选能力调用真实失败

- **WHEN** 菜单探测因超时或鉴权失败结束
- **THEN** 该错误 MUST 写入台账离线原因

### Requirement: 菜单与通用生成的调用超时

master 调用 `GetBuilderMenu` MUST 使用 8 秒超时；调用 `GeneratePayload` MUST 使用 10 分钟超时以容纳本地编译。对象字节流仍 MUST NOT 施加总超时。

#### Scenario: 菜单超时

- **WHEN** 监听器节点在 8 秒内未返回菜单
- **THEN** master 以超时失败并返回可读错误

#### Scenario: 通用生成超时

- **WHEN** 通用生成在 10 分钟内未完成
- **THEN** master 以编译超时失败并提示稍后重试
