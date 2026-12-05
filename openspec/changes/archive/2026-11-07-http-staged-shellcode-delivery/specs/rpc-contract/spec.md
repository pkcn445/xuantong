# Spec Delta

## ADDED Requirements

### Requirement: GenerateShellcode 响应增加大小与摘要字段

`GenerateShellcodeRsp` MUST 增加 additive 字段 `size_bytes`（产物字节数）与 `sha256`（产物内容摘要）。旧 http_bind_worker 不填这两个字段时，master MUST 按空值处理并 MUST NOT 把它当作可注入产物；新增字段 MUST NOT 改变既有字段、服务名或调用语义。

#### Scenario: 新 worker 返回摘要

- **WHEN** 新 http_bind_worker 成功生成 shellcode
- **THEN** 响应 MUST 包含 `size_bytes` 与非空 `sha256`
- **AND** master MUST 把两者写入产物台账

#### Scenario: 旧 worker 不返回摘要

- **WHEN** 旧 http_bind_worker 返回的 `sha256` 为空
- **THEN** master MUST 把该产物标记为缺少摘要
- **AND** 进程注入 MUST 拒绝使用该产物并提示重新生成

### Requirement: 主机信息增加任务能力字段

`HostInfoMsg` MUST 增加 additive 字段 `caps`，用于表示后门支持的任务能力（逗号分隔，至少包含 `proc_inject_v1` 表示支持分段注入）。http_bind_worker MUST 把后门上报的 `caps` 落库并经 `GetHostInfo` 透出；旧后门未上报时 MUST 返回空串，master MUST 视为不具备对应能力。

#### Scenario: 新后门上报能力

- **WHEN** 新 Windows 后门上线并上报 `caps=proc_inject_v1`
- **THEN** worker MUST 把该值写入主机记录
- **AND** `GetHostInfo` MUST 在 `caps` 字段返回该值

#### Scenario: 旧后门无能力字段

- **WHEN** 旧后门上线且主机信息不含 `caps`
- **THEN** `GetHostInfo` MUST 返回空 `caps`
- **AND** master MUST NOT 据此下发分段注入任务
