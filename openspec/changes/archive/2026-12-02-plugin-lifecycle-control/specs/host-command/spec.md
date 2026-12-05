# Spec Delta

## ADDED Requirements

### Requirement: 插件治理主机指令 plugin

内置 http/v1 监听器 MUST 支持 `plugin` 主机指令，整行按空格切分后翻译成至多一条 0xAB 任务：

- `plugin list` MUST 翻译为任务类型 `0xAB`、内容 `list`；
- `plugin kill <id>` MUST 翻译为任务类型 `0xAB`、内容 `kill|<id>`，`<id>` MUST 为正十进制数；
- 缺参数、多余参数或编号非数字 MUST 按业务失败处理（`Ok=false` 与可读原因），MUST NOT 使用 gRPC 错误码；
- 无参数的裸 `plugin` MUST 按业务失败并提示用法（`plugin list` / `plugin kill <id>`）。

该指令 MUST 出现在 `help` 输出中；指令只翻译任务，插件列表结果的读取走任务日志，与控制台路径一致。目标主机 `caps` 不含 `plugin_ctl_v1` 时任务仍可翻译下发（旧后门回报「不支持该功能」属预期，master 操作面经 caps 门控的提示以控制台/MCP 为准）。

#### Scenario: 列出运行中插件

- **WHEN** 操作员在节点控制台执行 `plugin list`
- **THEN** 监听器翻译并下发内容为 `list` 的 0xAB 任务
- **AND** 回报受理结果，插件列表经该任务的结果在任务日志可读

#### Scenario: 终止指定插件

- **WHEN** 操作员执行 `plugin kill 3`
- **THEN** 监听器翻译并下发内容为 `kill|3` 的 0xAB 任务
- **AND** 操作员执行 `plugin kill abc` 或 `plugin` 时 MUST 得到业务失败与用法提示，MUST NOT 下发任务
