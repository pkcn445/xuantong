# Spec Delta

## REMOVED Requirements

### Requirement: GenerateShellcode 响应增加大小与摘要字段

删除理由：`GenerateShellcodeRsp` 消息随旧生成方法一并移除，该 requirement 失去载体。「产物必须有摘要、缺摘要不得注入」的语义不丢失——已由通用 `GeneratePayloadRsp` 的 `size_bytes`/`sha256` 字段、`payload_artifact` 台账登记与 `process-injection` 能力的 fail-closed requirement 承接。

## MODIFIED Requirements

### Requirement: HttpWorkerService 增加标准生成菜单与通用生成方法

`HttpWorkerService` MUST 提供 additive 方法 `GetBuilderMenu` 与 `GeneratePayload` 及配套消息，用于监听器节点自述五段式生成参数菜单与按菜单键生成载荷。旧生成方法 `GenerateTrojan`/`GenerateShellcode` 及其配套消息 MUST 从服务定义中移除，载荷生成 MUST 仅经这两个方法进行；移除 MUST NOT 改变服务名、保留方法的字段编号或调用语义。

#### Scenario: 新方法 additive 演进

- **WHEN** 新 master 调用新 worker 的 `GetBuilderMenu` 与 `GeneratePayload`
- **THEN** 调用按新消息正常返回
- **AND** 服务名与保留方法的字段编号与移除前一致
- **AND** 生成只经这两个方法完成，不再有旧生成方法并存

#### Scenario: 旧 worker 缺新方法

- **WHEN** master 调用旧 worker 的 `GetBuilderMenu`
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** master 返回不可用的降级菜单并提示节点版本过旧
- **AND** 该失败不写入节点离线原因

#### Scenario: 旧方法已不存在

- **WHEN** 任何调用方尝试调用 `GenerateTrojan` 或 `GenerateShellcode`
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** 生成只可能经 `GetBuilderMenu` + `GeneratePayload` 完成

## ADDED Requirements

### Requirement: http 节点声明编译能力特征

http 节点 MUST 在 `meta_json.features` 中以 `builder_v1` 声明编译能力，声明条件为 `go` 工具链可用（PATH 可寻址）且 `beacons_dir` 模板树存在；条件不满足时 MUST NOT 携带该标识。`builder_v1` MUST 在 GetStatus 应答时现算，使探活即刷新。garble/UPX/Mangle/mingw 等可选工具的存在性 MUST NOT 进入该声明，仍由生成菜单按选项置灰表达。master MUST 把该声明随台账透出，并 MUST 在生成入口对未声明节点给出可读提示；提示 MUST NOT 阻断菜单拉取与生成调用（`GetBuilderMenu` 仍是编译可用性的权威探测，未声明的旧版本节点可能仍具备工具链）。

#### Scenario: 工具链齐全的节点声明能力

- **WHEN** http 节点的 go 工具链与模板树可用且应答 GetStatus
- **THEN** `meta_json.features` 含 `builder_v1`
- **AND** master 台账随添加/探活记录该声明并在节点列表透出

#### Scenario: 缺工具链的节点不声明

- **WHEN** http 节点缺少 go 工具链或模板树且应答 GetStatus
- **THEN** `meta_json.features` 不含 `builder_v1`
- **AND** 可选混淆工具的缺失不影响已满足的声明条件

#### Scenario: 运行期补装工具链后探活刷新

- **WHEN** 节点在运行期补装 go 工具链后被探活
- **THEN** 刷新后的台账 features 出现 `builder_v1`

#### Scenario: 未声明节点的软提示

- **WHEN** 操作员对台账未声明 `builder_v1` 的节点拉取生成菜单或发起生成
- **THEN** master 响应携带「节点未声明编译能力」的可读提示
- **AND** 菜单拉取与生成调用照常进行，不因提示被拒绝
