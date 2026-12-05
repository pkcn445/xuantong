# Spec Delta

## ADDED Requirements

### Requirement: 危险命令追加模式清单的条目级管理接口

master MUST 提供危险命令追加模式清单的条目级管理接口：`POST /api/v1/mcp/danger/list`（读追加清单，要 `mcp:danger`）、`POST /api/v1/mcp/danger/builtin`（读内置清单，只读，要 `mcp:view`）、`POST /api/v1/mcp/danger/add`（追加一条，要 `mcp:danger`）、`POST /api/v1/mcp/danger/del`（按正则原文删除一条，要 `mcp:danger`）、`POST /api/v1/mcp/danger/save`（整表替换，要 `mcp:danger`）。追加清单 MUST 继续持久化在 MCP 服务设置中（JSON 字符串数组），MUST NOT 引入新的存储位置。

追加与删除 MUST 在服务端事务内完成读-改-写，MUST NOT 由调用方提交整表：两个操作员同时追加不同规则时两条 MUST 都生效，MUST NOT 出现后写覆盖先写的丢更新。追加与删除 MUST NOT 改动服务开关与审批有效期。

每条追加模式 MUST 通过既有校验（合法正则、单条长度上限 256 字符、清单条数上限 32），校验失败 MUST 拒绝并给出可读原因，既有清单 MUST NOT 改变。追加一条已存在的模式 MUST 拒绝；删除一条不存在的模式 MUST 拒绝并给出可读原因；条数已达上限时 MUST 拒绝追加。

`POST /api/v1/mcp/status` MUST NOT 再返回完整追加清单，MUST 只返回追加条数与内置条数计数；只具备 `mcp:view` 的调用方 MUST NOT 能读到追加清单正文。状态接口 MUST NOT 因清单损坏而失败。

清单 MUST 按条返回每条模式的校验结论：已存的一条正则即使已无法编译，也 MUST 照常列出并标出非法与原因，MUST NOT 让整个清单读不出来。

内置清单 MUST 以只读方式暴露（命中原因 + 正则源码），MUST NOT 可被追加、删除或覆盖。

已保存的清单损坏（无法解析为 JSON 数组）时，追加与删除 MUST fail-closed 拒绝并说明原因，`POST /api/v1/mcp/danger/save` MUST 作为修复通道整表覆盖损坏清单。清单损坏 MUST NOT 阻塞服务开关的开关动作。

清空清单（既有清单非空且请求提交空列表）MUST 要求显式确认标志，未带确认时 MUST 拒绝，既有清单 MUST 保持不变。

追加、删除与整表覆盖 MUST 写执行日志，记录操作人与所涉模式；改模式的动作 MUST NOT 记成服务开关。

#### Scenario: 追加一条模式

- **WHEN** 具备 `mcp:danger` 的操作员追加一条合法正则
- **THEN** 该条出现在清单末尾且即时生效，既有模式不变
- **AND** 执行日志出现一条该模式的变更记录

#### Scenario: 删除一条模式

- **WHEN** 具备 `mcp:danger` 的操作员删除一条已存在的模式
- **THEN** 该条从清单移除，命中该模式的命令不再按追加规则拦截
- **AND** 执行日志出现一条该模式的变更记录

#### Scenario: 非法模式被拒绝

- **WHEN** 操作员追加一条不是合法正则的模式
- **THEN** 请求被拒绝并提示具体原因，清单保持不变

#### Scenario: 重复模式被拒绝

- **WHEN** 操作员追加一条清单中已存在的模式
- **THEN** 请求被拒绝并提示该模式已存在，清单条数不变

#### Scenario: 删除不存在的模式

- **WHEN** 操作员删除一条清单中不存在的模式
- **THEN** 请求被拒绝并提示该模式不存在，清单不变

#### Scenario: 并发追加不丢更新

- **WHEN** 两个操作员同时追加不同的模式
- **THEN** 两条模式都出现在最终清单中

#### Scenario: 状态接口不返回清单正文

- **WHEN** 只具备 `mcp:view` 的调用方查询 MCP 服务状态
- **THEN** 响应只含追加模式条数与内置条数，不含任何追加模式的正文

#### Scenario: 内置清单只读

- **WHEN** 操作员查看内置危险模式清单
- **THEN** 每条内置模式展示命中原因与正则源码，且没有任何修改入口

#### Scenario: 损坏清单的修复通道

- **WHEN** 已保存的清单损坏导致追加与删除被拒绝
- **THEN** 整表保存接口接受一份合法清单并覆盖损坏内容

#### Scenario: 清空清单需要显式确认

- **WHEN** 既有清单非空时操作员提交一份空列表但未带确认标志
- **THEN** 请求被拒绝并提示需要显式确认，既有清单保持不变
