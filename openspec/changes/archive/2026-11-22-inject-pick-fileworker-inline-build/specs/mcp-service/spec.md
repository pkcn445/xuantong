# Spec Delta

## MODIFIED Requirements

### Requirement: MCP 暴露受控主机与节点生命周期全量操作

master MUST 为主机侧既有控制台能力提供 MCP 工具：`host.exit`、`host.remark`、`host.settime`、`host.clone`、`host.exec`、`host.file.zip`、`host.dir.create`、`host.file.rename`、`host.tasklog.clear`。任务类工具 MUST 返回本次任务标识 `task_id`；拒绝类（remark）与清空类操作 MUST 返回可读结果。master MUST 为节点台账提供 `worker.add`、`worker.remove`、`worker.probe`、`worker.server.get`、`worker.server.set`、`worker.yunfunc.get`、`worker.yunfunc.set` 工具；`platform.worker.list` MUST 支持按 `kind` 过滤，`kind=listener` 与 `kind=file` 分别等价于旧 `getendpoints` 与 `getresources` 能力。上述工具的权限点 MUST 与控制台对应路由一致；`host.exit` 与 `host.tasklog.clear` 的风险档 MUST 为 `dangerous`。添加节点工具 MUST 以 `access_key` 参数接收接入密钥，MUST NOT 在工具结果、执行日志或审批记录中回显该密钥。

`host.inject` 与 `host.clone` MUST 额外要求 `fileworker` 参数（文件管理节点名，即本次产物的落点）；缺参 MUST 返回可读错误且 MUST NOT 执行任何动作。参数值 MUST NOT 出现在工具结果、执行日志或审批记录之外的任何位置。

#### Scenario: 主机文件操作下发任务

- **WHEN** AI 调用 `host.dir.create` 传入主机标识、父目录与目录名
- **THEN** master 下发 0xB1 任务，任务内容为按目标系统拼接后的完整路径，响应携带 `task_id`

#### Scenario: 建目录路径语义

- **WHEN** AI 以父目录 `/tmp` 与目录名 `d` 调用 `host.dir.create`（目标系统 Linux）
- **THEN** 下发内容为 `0xB1|/tmp/d`，MUST NOT 把目录建到 `/tmp` 的上一级

#### Scenario: 节点接入密钥不入留痕

- **WHEN** AI 调用 `worker.add` 添加节点
- **THEN** 台账写入节点，工具结果只含名称/类型/地址/规范/版本/meta
- **AND** 执行日志与系统日志中不出现该 16 位接入密钥

#### Scenario: 节点类型过滤替代旧路径

- **WHEN** AI 调用 `platform.worker.list` 并指定 `kind=file`
- **THEN** 只返回文件管理节点，不再需要单独的 `getresources` 工具

#### Scenario: 注入工具缺少文件节点参数

- **WHEN** AI 调用 `host.inject` 未提供 `fileworker`
- **THEN** master 返回可读错误
- **AND** MUST NOT 下发任何注入任务

### Requirement: MCP 进程克隆工具的语义与风险档

master MUST 提供 `host.clone` 工具表达进程克隆语义：以目标 PID 的映像克隆新进程并向其注入载荷。`host.clone` 的风险档 MUST 为 `dangerous`、权限点 MUST 为 `host:danger`，与控制台 `/api/v1/c2/clone` 路由一致；MUST NOT 继续以 `host.proc.fake` 这一标识暴露同一能力。`host.clone` MUST 要求 `fileworker` 参数指定本次产物的落点文件管理节点。该工具的下发编排、产物解析与凭证脱敏语义见 process-injection 能力。

#### Scenario: 进程克隆工具语义

- **WHEN** AI 调用 `host.clone` 传入主机标识、目标 PID 与文件管理节点名
- **THEN** master 按进程克隆能力校验主机平台与 `proc_clone_v1` 能力后下发 0xA3，响应携带 `task_id`
- **AND** 风险档为 `dangerous` 时 MUST 走危险操作审批流程
- **AND** 工具结果、执行日志与审批记录 MUST NOT 包含数据面地址、HTTP 拉取路由、一次性 token 或载荷摘要

#### Scenario: 旧工具标识不再暴露

- **WHEN** 调用方列出工具或调用 `host.proc.fake`
- **THEN** `tools/list` MUST NOT 出现 `host.proc.fake`
- **AND** 直接调用该旧标识 MUST 返回不支持错误且不执行任何动作
