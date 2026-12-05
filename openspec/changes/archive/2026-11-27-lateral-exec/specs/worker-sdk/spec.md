# Spec Delta

## ADDED Requirements

### Requirement: LateralCredentialProvider 可选接口与特征

`sdk/listenerworker` MUST 新增独立可选接口 `LateralCredentialProvider`（承载四个凭据方法），MUST NOT 向既有 `LateralProvider` 追加方法（避免破坏第三方既有实现）。`sdk/workersdk` MUST 新增 `FeatureLateralCredV1 = "lateral_cred_v1"`；声明该特征而未实现接口（或反之）时 SDK MUST 拒绝启动。未实现时四方法 MUST 回 `UNIMPLEMENTED`。`sdk/conformance` MUST 把四方法列为可选并校验声明一致性；`sdk/cmd/workercheck` MUST 对声明 `lateral_cred_v1` 的节点调用 `ListLateralCredentials`（空列表也算通过）。

#### Scenario: 声明与实现不一致拒绝启动

- **WHEN** 第三方节点声明 `lateral_cred_v1` 但未实现 `LateralCredentialProvider`
- **THEN** SDK MUST 在启动期失败并给出明确错误
- **AND** MUST NOT 以降级方式继续运行

#### Scenario: workercheck 覆盖

- **WHEN** 对声明 `lateral_cred_v1` 的节点运行 workercheck
- **THEN** 检查 MUST 包含 `ListLateralCredentials` 可调用性
- **AND** 方法缺失 MUST 判不合规

### Requirement: 规范文档与清单同步

`sdk/spec/lateral-movement.md` MUST 新增「投递自动化」章节（technique 矩阵、0xB8 内容格式、清理语义、temp 桶二次推送、失败回滚）；`sdk/spec/` MUST 同步凭据本契约（并入 lateral 章节或独立文档）；`cd sdk && make spec` 重生成 `rpc-manifest.json`；`sdk/CHANGELOG.md` 记录新增能力；`cd sdk && make check` MUST 保持通过。

#### Scenario: 契约漂移检查

- **WHEN** 运行 `cd sdk && make check`
- **THEN** 契约漂移检查 MUST 通过（manifest 与 proto 一致）
- **AND** 单测与 vet MUST 全绿
