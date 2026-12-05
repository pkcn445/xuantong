# Spec Delta

## REMOVED Requirements

### Requirement: MCP 暴露监听器塑形配置工具

**Reason**: 塑形配置回归监听器本地配置，由部署者自行编辑并重启监听器生效；AI 代管一份节点收不到的配置没有意义，且下发通道（审批、confirm_break、影响分类回显）整套复杂度都服务于一个已取消的能力。

**Migration**: `worker.profile.get` / `worker.profile.set` 两个工具从 MCP 目录移除，工具总数相应减少。AI 若需了解节点形态，读节点自述的能力清单与公开端点信息；塑形本身属监听器实现细节，不经 MCP 暴露。

## MODIFIED

### Requirement: MCP 暴露受控主机与节点生命周期全量操作

master MUST 为主机侧既有控制台能力提供 MCP 工具：`host.exit`、`host.remark`、`host.settime`、`host.clone`、`host.exec`、`host.file.zip`、`host.dir.create`、`host.file.rename`、`host.tasklog.clear`。任务类工具 MUST 返回本次任务标识 `task_id`；拒绝类（remark）与清空类操作 MUST 返回可读结果。master MUST 为节点台账提供 `worker.add`、`worker.remove`、`worker.probe`、`worker.server.get`、`worker.server.set`、`worker.yunfunc.get`、`worker.yunfunc.set` 工具；`platform.worker.list` MUST 支持按 `kind` 过滤，`kind=listener` 与 `kind=file` 分别等价于旧 `getendpoints` 与 `getresources` 能力。上述工具的权限点 MUST 与控制台对应路由一致；`host.exit` 与 `host.tasklog.clear` 的风险档 MUST 为 `dangerous`。添加节点工具 MUST 以 `access_key` 参数接收接入密钥，MUST NOT 在工具结果、执行日志或审批记录中回显该密钥。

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
