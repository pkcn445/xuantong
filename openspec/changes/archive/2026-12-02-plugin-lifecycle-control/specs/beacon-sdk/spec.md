# Spec Delta

## MODIFIED Requirements

### Requirement: 任务契约的编解码契约层

`sdk/beaconsdk` MUST 提供全量任务类型常量（`0x001`/`0x002`、`0xA1`–`0xB9` 与 `0xAB`）与逐类型的内容解析函数：以 `|` 或多段分隔的任务（0xA3/0xA5/0xA6/0xA8/0xA9/0xB0/0xB2/0xB3/0xB4/0xB5/0xB6/0xB8/0xB9）MUST 解析为带名字段的结构体，段语义与事实来源的内容格式逐段一致；子动作风格的任务（0xB9 与 0xAB）MUST 解析出动作与子参数——0xAB MUST 提供 `ParsePluginControl`，把 `list` 解析为列表动作、`kill|<十进制编号>` 解析为终止动作与编号，非法内容（空、未知动作、非正十进制编号）MUST 返回可读错误；单值任务（0x002 心跳秒数、0xAA PID、0xB7 link_id）MUST 提供校验入口；直接承载原始内容的任务（0xA1 命令串、0xA4/0xA7/0xB1 路径）由调用方直接使用内容。所有解析失败 MUST 返回可读错误、MUST NOT panic。0xA8 的第 5 段参数 MUST 允许包含 `|`（按前缀段数切分，末段不再切分）。

#### Scenario: 多段任务解析

- **WHEN** 以 `地址|凭据|落地名|目录` 四段内容解析 0xA5 投递任务
- **THEN** 得到含数据面地址、拉取凭据、落地文件名、目标目录四个具名字段的结构体

#### Scenario: 段数不足报错

- **WHEN** 内容段数少于该类型规定的最少段数（如 0xA6 只有一段）
- **THEN** 解析返回指明类型与期望段数的错误，调用方可据此回报任务失败

#### Scenario: 0xA8 参数段保留管道符

- **WHEN** 0xA8 第 5 段参数内包含 `|` 字符
- **THEN** 解析结果保留完整参数段，不因管道符被截断

#### Scenario: 0xAB 子动作解析

- **WHEN** 以 `list` 与 `kill|3` 解析 0xAB 插件治理任务
- **THEN** 分别得到列表动作，与终止动作及编号 3
- **AND** 以空内容、`stop` 或 `kill|abc` 解析时 MUST 返回可读错误而非 panic
