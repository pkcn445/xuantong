# Spec Delta

## MODIFIED Requirements

### Requirement: 进程注入入口并入进程浏览器

主机详情 MUST NOT 再提供独立的「注入 Shellcode」入口；注入与进程克隆 MUST 作为进程浏览器操作列的行内动作。注入动作 MUST 仅对 admin、在线、Windows、amd64 且 `caps` 含 `proc_inject_v1` 的主机可用；克隆动作 MUST 仅对 admin、在线、Windows、amd64 且 `caps` 含 `proc_clone_v1` 的主机可用；门禁不满足时 MUST 展示明确原因且 MUST NOT 调用 `/api/v1/c2/inject` 与 `/api/v1/c2/clone`。注入确认文案 MUST 说明载荷进入目标 PID 进程内，克隆确认文案 MUST 说明将以该 PID 的映像克隆新进程并注入；两者 MUST 可区分。注入或克隆成功下发后 MUST 刷新主机任务日志；具体 0xB4 与 0xA3 编排、产物解析、数据面授权与脱敏 MUST 继续遵循 process-injection 能力，不在本能力内改变。

#### Scenario: 管理员从进程行注入

- **WHEN** 管理员在在线 Windows x64 主机且 `caps` 含 `proc_inject_v1` 的进程浏览器中选择一个 PID 执行注入
- **THEN** 页面 MUST 调用 `/api/v1/c2/inject` 下发 0xB4
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 管理员从进程行克隆

- **WHEN** 管理员在在线 Windows x64 主机且 `caps` 含 `proc_clone_v1` 的进程浏览器中选择一个 PID 执行克隆
- **THEN** 页面 MUST 调用 `/api/v1/c2/clone` 下发 0xA3
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 非管理员不可操作

- **WHEN** 普通操作员打开进程浏览器
- **THEN** 页面 MUST NOT 展示注入、克隆与终止按钮
- **AND** 仍 MUST 可以查看进程列表

#### Scenario: 注入门禁不满足

- **WHEN** 主机离线、非 Windows、非 amd64 或 `caps` 不含 `proc_inject_v1`
- **THEN** 注入动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 静默失败或误导为任务已下发

#### Scenario: 克隆门禁不满足

- **WHEN** 主机离线、非 Windows、非 amd64 或 `caps` 不含 `proc_clone_v1`
- **THEN** 克隆动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 静默失败或误导为任务已下发
