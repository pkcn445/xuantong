# Spec Delta

## ADDED Requirements

### Requirement: 插件治理编排 0xAB

master MUST 提供插件治理编排：`POST /api/v1/c2/plugin/list`（权限 `host:view`）与 `POST /api/v1/c2/plugin/kill`（权限 `host:danger`），请求体携带 `id`（主机标识），kill 额外携带 `plugin`（十进制插件编号）。

编排口径与既有任务类接口一致：master MUST 校验目标主机存在且在线、主机 `caps` 含 `plugin_ctl_v1`（fail-closed：缺失即返回「需重新编译部署后门」类可读错误且 MUST NOT 下发），kill 的插件编号 MUST 为正十进制数；通过后经主机归属监听器 `SendCommand` 下发 0xAB（list 内容 `list`，kill 内容 `kill|<编号>`），接口 MUST 以受理语义即回（携带本次任务标识 `task_id`），MUST NOT 阻塞等待后门执行。主机离线 MUST 拒绝并返回可读原因。

结果回流 MUST 复用任务日志通道：0xAB 的任务结果（list 为 JSON、kill 为人读文案）由前端与 MCP 凭任务日志读取，master MUST NOT 为 0xAB 新建带外回报通道或缓存表。任务内容无凭据，摘要与任务日志 MUST 原样回显。

审计：`plugin/list` 为只读语义 MUST NOT 写执行日志（对齐进程列表）；`plugin/kill` MUST 写执行日志，动作 `plugin_kill`，内容至少包含主机标识与插件编号，MUST NOT 包含凭据类字段（0xAB 内容本身无凭据）。MCP 工具与前端面板的暴露归 `mcp-service` 与 `console-webui` 能力。

#### Scenario: 列出运行中插件受理即回

- **WHEN** 持有 `host:view` 的操作员对一台在线且 `caps` 含 `plugin_ctl_v1` 的主机调用 `/c2/plugin/list`
- **THEN** master 下发内容为 `list` 的 0xAB 任务并即回受理与 `task_id`
- **AND** 前端凭任务日志读取到该任务的 JSON 结果

#### Scenario: 无能力的旧后门被拒绝

- **WHEN** 目标主机 `caps` 不含 `plugin_ctl_v1`
- **THEN** master MUST 返回可读错误且 MUST NOT 下发 0xAB
- **AND** 该错误 MUST 提示需重新编译部署后门

#### Scenario: 终止插件留痕

- **WHEN** 持有 `host:danger` 的操作员调用 `/c2/plugin/kill {id, plugin:3}`
- **THEN** master 校验通过后下发内容为 `kill|3` 的 0xAB 任务并即回受理
- **AND** 执行日志 MUST 出现动作 `plugin_kill` 的记录，含主机标识与插件编号 3

#### Scenario: 编号非法被拒绝

- **WHEN** kill 请求的 `plugin` 不是正十进制数（空、负数、含非数字字符）
- **THEN** master MUST 返回可读错误且 MUST NOT 下发任务
