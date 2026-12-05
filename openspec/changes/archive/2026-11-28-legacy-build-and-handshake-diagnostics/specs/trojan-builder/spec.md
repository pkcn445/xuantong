# Spec Delta

## ADDED Requirements

### Requirement: Windows 载荷可选用兼容旧系统的工具链

http_bind_worker MUST 支持为 Windows 载荷选择「兼容旧系统」的编译工具链：节点配置
`builder.go_legacy` 给出旧版 Go（≤1.21）路径，`builder.legacy_windows` 给出默认策略，
生成请求的编译选项 `legacy_windows` 可逐次覆盖。

选择规则 MUST 为：请求显式 `yes` → 用旧工具链；显式 `no` → 用默认工具链；请求未携带
该选项 → 按节点配置 `legacy_windows` 决定。**未勾选 MUST NOT 被解释为关闭**——横向叶子
不带编译选项，必须能继承节点级默认值。

旧工具链 MUST 同时作用于可执行后门与横向链路叶子（二者共用同一 Builder）。
选择旧工具链时 MUST 忽略 garble 选项（garble 绑定当前工具链，混用会产出不可控字节）。
未配置 `builder.go_legacy` 时，该编译选项 MUST 不可选（菜单置灰并给出原因），
节点不得因此拒绝生成。

#### Scenario: 节点默认开启旧系统兼容

- **WHEN** 节点配置 `builder.go_legacy` 非空且 `builder.legacy_windows=true`
- **AND** 生成请求未携带 `legacy_windows` 选项
- **THEN** 编译 MUST 使用 `go_legacy` 指向的工具链
- **AND** 产物的 PE 子系统版本 MUST 不高于 6.1

#### Scenario: 生成页显式勾选

- **WHEN** 节点 `legacy_windows=false`，生成请求携带 `legacy_windows`
- **THEN** 本次编译 MUST 使用旧工具链
- **AND** 同一请求里的 garble 选项 MUST 被忽略

#### Scenario: 横向叶子继承节点默认

- **WHEN** 节点 `legacy_windows=true`，创建横向链路编译叶子载荷
- **THEN** 叶子 MUST 用旧工具链编译（叶子请求不带编译选项）

#### Scenario: 未配置旧工具链

- **WHEN** 节点未配置 `builder.go_legacy`
- **THEN** 菜单里的 `legacy_windows` MUST 置灰并给出「未配置旧版工具链」原因
- **AND** 其余载荷生成 MUST 不受影响

### Requirement: 旧系统产物必须校验 PE 子系统版本

选择旧工具链编译时，http_bind_worker MUST 在编译产物落盘后、UPX 压缩与特征抹除之前
解析 PE 可选头的 `MajorSubsystemVersion`；版本高于 6.1 时 MUST 判定本次生成失败、
删除产物，并返回可读错误提示检查 `builder.go_legacy`。

校验 MUST NOT 修改产物字节。未选择旧工具链时 MUST NOT 做该校验。

#### Scenario: 工具链配错

- **WHEN** `builder.go_legacy` 实际指向 Go ≥1.21 的工具链
- **AND** 本次生成选择旧系统兼容
- **THEN** 生成 MUST 失败，错误信息包含实际子系统版本与 `go_legacy` 提示
- **AND** 不得把该产物推送到文件节点

#### Scenario: 正常旧工具链

- **WHEN** `builder.go_legacy` 指向 Go 1.20
- **AND** 本次生成选择旧系统兼容
- **THEN** 校验通过，产物子系统版本为 6.1
- **AND** 产物按既有流程推送并登记
