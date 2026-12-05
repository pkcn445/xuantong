# Spec Delta

## ADDED Requirements

### Requirement: 编译选项提供旧系统兼容项

监听器节点的生成参数菜单 MUST 在「编译选项」段提供 `legacy_windows`
（显示名「兼容 Win7/2008R2/2012」），帮助文本 MUST 说明它切换旧版 Go 工具链、
仅对 Windows 可执行后门生效、且与 garble 互斥。

该选项的可用性 MUST 按以下规则计算：目标系统非 Windows → 置灰并说明「仅 Windows
目标需要」；节点未配置 `builder.go_legacy` → 置灰并说明「未配置旧版工具链」。
可用时，若节点配置 `builder.legacy_windows=true`，该选项 MUST 默认选中。

菜单契约本身不变：MUST NOT 新增段位、MUST NOT 改变 `builder-menu/v1` 结构，
未知该选项的旧 master 仍可按菜单键透传或忽略。

#### Scenario: 已配置旧工具链的 Windows 菜单

- **WHEN** 节点配置了 `builder.go_legacy`，请求 Windows 目标的菜单
- **THEN** `legacy_windows` MUST 出现且可用
- **AND** 当 `legacy_windows=true` 时该选项 MUST 默认选中

#### Scenario: 未配置旧工具链

- **WHEN** 节点未配置 `builder.go_legacy`
- **THEN** `legacy_windows` MUST 置灰
- **AND** `disabled_reason` MUST 指明缺少旧版工具链配置

#### Scenario: Linux 目标

- **WHEN** 请求 Linux 目标的菜单
- **THEN** `legacy_windows` MUST 置灰
- **AND** 其余编译选项与载荷可用性 MUST 不受影响
