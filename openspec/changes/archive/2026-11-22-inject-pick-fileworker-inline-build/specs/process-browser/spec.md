# Spec Delta

## MODIFIED Requirements

### Requirement: 进程注入入口并入进程浏览器

主机详情 MUST NOT 再提供独立的「注入 Shellcode」入口；注入与进程克隆 MUST 作为进程浏览器操作列的行内动作。注入动作 MUST 仅对 admin、在线、Windows、amd64 且 `caps` 含 `proc_inject_v1` 的主机可用；克隆动作 MUST 仅对 admin、在线、Windows、amd64 且 `caps` 含 `proc_clone_v1` 的主机可用；门禁不满足时 MUST 展示明确原因且 MUST NOT 调用 `/api/v1/c2/inject` 与 `/api/v1/c2/clone`。

点击注入或克隆 MUST 先弹出**文件管理节点选择**对话框，由操作员选定本次产物的落点后再确认；对话框 MUST 列出台账中的文件管理节点并标明在线状态，MUST NOT 允许选择离线节点。确认文案 MUST 说明载荷进入目标 PID 进程内（注入）或将以该 PID 的映像克隆新进程并注入（克隆）；两者 MUST 可区分。受理后 MUST 明确告知结果去向（主机执行日志 / 主机任务日志），MUST NOT 把「已受理」表述为「已注入成功」。

具体 0xB4 与 0xA3 编排、产物解析、数据面授权与脱敏 MUST 继续遵循 process-injection 能力，不在本能力内改变。

#### Scenario: 管理员从进程行注入

- **WHEN** 管理员在在线 Windows x64 主机且 `caps` 含 `proc_inject_v1` 的进程浏览器中选择一个 PID 执行注入
- **THEN** 页面 MUST 先让管理员选定文件管理节点，再调用 `/api/v1/c2/inject` 下发 0xB4
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 管理员从进程行克隆

- **WHEN** 管理员在在线 Windows x64 主机且 `caps` 含 `proc_clone_v1` 的进程浏览器中选择一个 PID 执行克隆
- **THEN** 页面 MUST 先让管理员选定文件管理节点，再调用 `/api/v1/c2/clone` 下发 0xA3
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

#### Scenario: 文件节点选择对话框

- **WHEN** 管理员点击注入或克隆
- **THEN** 页面 MUST 弹出文件管理节点选择对话框，列出台账中的文件管理节点及其在线状态
- **AND** 离线节点 MUST 不可选
- **AND** 取消选择 MUST NOT 发起任何请求

#### Scenario: 未选择节点不下发

- **WHEN** 管理员在文件节点选择对话框中未选定节点即确认
- **THEN** 页面 MUST NOT 发起请求
- **AND** MUST 提示需要先选择文件管理节点

#### Scenario: 受理结果提示

- **WHEN** 注入或克隆请求返回受理结果
- **THEN** 页面 MUST 提示结果需在主机执行日志 / 主机任务日志查看
- **AND** MUST NOT 表述为注入或克隆已完成
