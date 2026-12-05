# Spec Delta

## ADDED Requirements

### Requirement: 通用载荷生成动作写入执行日志

master MUST 对 `/c2/builder/generate` 的每次调用写入执行日志，动作类型为 `payload_generate`、目标类型为 `payload`，记录载荷菜单键、目标系统/架构、选中编译选项、成功与否与结果消息。日志 MUST NOT 记录特殊参数原文、产物字节、下载凭证、一次性 token 或接入密钥；菜单查询与只读列表 MUST NOT 写入执行日志。

#### Scenario: 通用生成成功

- **WHEN** 操作员通过通用生成接口成功生成一个载荷
- **THEN** 执行日志新增一条 `payload_generate` 记录，含操作人、来源地址、载荷键、目标系统/架构与成功标记

#### Scenario: 通用生成失败

- **WHEN** 通用生成因菜单不可用、参数非法或编译失败而结束
- **THEN** 执行日志记录该次失败及可读结果消息
- **AND** 日志中 MUST NOT 出现特殊参数原文或产物字节

#### Scenario: 菜单查询不写日志

- **WHEN** 操作员或前端调用生成参数菜单接口
- **THEN** 执行日志 MUST NOT 新增记录
