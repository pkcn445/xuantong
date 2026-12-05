# Spec Delta

## MODIFIED Requirements

### Requirement: MCP 暴露插件、日志、用户与角色管理

master MUST 提供插件工具 `plugin.list`、`plugin.info`、`plugin.load`，以及主机侧插件治理工具 `host.plugin.list` 与 `host.plugin.kill`；日志工具 `log.system.list`、`log.audit.list`、`log.audit.clear`；用户工具 `user.list`、`user.add`、`user.rename`、`user.role.set`、`user.password.reset`、`user.delete`、`user.loginlog`、`user.role.options`；角色工具 `role.list`、`role.add`、`role.perms.set`、`role.delete`、`role.perm.catalog`。`plugin.load` MUST 同时要求 `host:op` 与对应文件节点的能力声明，MUST 要求 `file_node` 参数指定插件取件来源节点，BOF 参数 MUST 经插件 manifest 打包，参数正文 MUST NOT 写入执行日志。`host.plugin.list` 的权限点 MUST 为 `host:view`、风险档 MUST 为 `safe`，返回本次任务标识 `task_id`，工具描述 MUST 说明插件列表结果经任务日志查询工具读取；`host.plugin.kill` 的权限点 MUST 为 `host:danger`、风险档 MUST 为 `dangerous`（经审批队列执行），参数为主机标识与十进制插件编号。两个工具对 `caps` 不含 `plugin_ctl_v1` 的主机 MUST 返回可读错误。`user.list` MUST NOT 返回口令密文；`user.add` 与 `user.password.reset` 的一次性口令 MUST 只在本次工具响应中出现。`user.delete`、`role.delete`、`log.audit.clear`、`host.plugin.kill` 的风险档 MUST 为 `dangerous`。上述工具的权限点 MUST 分别与控制台的 `file:view|op|danger`、`host:view|danger`、`log:view|danger`、`user:manage`、`role:manage` 路由一致。

`plugin.list` MUST 在每条插件记录中返回 `category` 与 `category_label`；MUST 接受可选参数 `category`（规范 ID 或 SDK 认可的别名），传入合法分类时 MUST 先过滤再分页，并保持 `total` / `truncated` / `next_offset` 的分页语义；传入无法识别的分类时 MUST 返回可读错误并列出合法分类，MUST NOT 静默返回未过滤列表。`category` 过滤 MUST NOT 改变插件记录中的 `manifest`、`filetype` 或其它既有字段。

`plugin.load` 缺 `file_node` 时 MUST 返回可读错误且 MUST NOT 执行任何动作；工具请求 MUST 把该节点名放进加载请求体，由 master 按 plugin-load 能力完成校验、对象确认与凭据铸发。执行日志 MUST 记录插件标识与所选文件节点，MUST NOT 记录凭据、插件对象 key 或参数正文。

#### Scenario: 用户列表不含口令密文

- **WHEN** AI 调用 `user.list`
- **THEN** 结果包含用户名、角色与 id，MUST NOT 包含 `password` 字段

#### Scenario: 创建用户回显一次性口令

- **WHEN** AI 调用 `user.add` 且未指定口令
- **THEN** 响应携带随机生成的 `initial_password`
- **AND** 执行日志与审批记录中不出现该口令

#### Scenario: BOF 参数不落日志

- **WHEN** AI 调用 `plugin.load` 并传入 BOF 参数对象与 `file_node`
- **THEN** master 按 manifest 打包并下发 0xA8
- **AND** 执行日志只记录主机标识、插件 id 与文件节点，不记录参数正文或 base64

#### Scenario: 缺少文件节点参数

- **WHEN** AI 调用 `plugin.load` 未提供 `file_node`
- **THEN** master 返回可读错误
- **AND** MUST NOT 下发任何加载任务，MUST NOT 铸发凭据

#### Scenario: 按分类过滤插件列表

- **WHEN** AI 调用 `plugin.list` 并传入 `category=credential_access`
- **THEN** 结果 MUST 只包含 `category=credential_access` 的插件
- **AND** 每条记录 MUST 带 `category` 与 `category_label`

#### Scenario: 非法分类被拒绝

- **WHEN** AI 调用 `plugin.list` 并传入目录之外的 `category`
- **THEN** 工具 MUST 返回可读错误并列出合法分类
- **AND** MUST NOT 返回未过滤的插件列表

#### Scenario: 插件治理列表工具

- **WHEN** AI 对一台 `caps` 含 `plugin_ctl_v1` 的在线主机调用 `host.plugin.list`
- **THEN** master 下发内容为 `list` 的 0xAB 任务并返回 `task_id`
- **AND** AI 凭任务日志查询取回 JSON 结果

#### Scenario: 插件终止走审批

- **WHEN** AI 调用 `host.plugin.kill` 传入主机标识与插件编号
- **THEN** 该调用 MUST 以 `dangerous` 风险档进入审批队列并返回 `approval_id`
- **AND** 批准后 master 才下发 `kill|<编号>` 的 0xAB 任务
