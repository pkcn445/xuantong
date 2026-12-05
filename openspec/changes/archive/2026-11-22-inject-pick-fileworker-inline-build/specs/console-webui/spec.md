# Spec Delta

## MODIFIED Requirements

### Requirement: 进程浏览器提供注入与终止入口

进程浏览器的操作列 MUST 为 admin 提供注入、克隆与终止动作；普通操作员 MUST 只能查看列表。注入 MUST 仅对在线、Windows、amd64 且 `caps` 含 `proc_inject_v1` 的主机可用，调用 `/api/v1/c2/inject`；终止 MUST 仅对在线且 `caps` 含 `proc_kill_v1` 的主机可用，调用 `/api/v1/c2/killproc`。门禁不满足时 MUST 展示明确原因，MUST NOT 静默失败或误导为任务已下发。终止确认框 MUST 展示 PID、名称与路径，并 MUST 对后门自身 PID、Windows 0/4、Linux 1 禁用；对 csrss/wininit/lsass/services/winlogon/smss 等关键系统进程 MUST 追加不可恢复警告。

点击注入 MUST 先弹出文件管理节点选择对话框，选定本次产物落点后才发起请求；请求 MUST 携带该节点名。接口返回受理结果后 MUST 提示结果需在主机执行日志 / 主机任务日志查看，MUST NOT 把受理表述为注入已完成。

#### Scenario: 管理员注入

- **WHEN** 管理员在在线 Windows x64 且具备 `proc_inject_v1` 的主机进程行选择注入
- **THEN** 页面 MUST 先让管理员选定文件管理节点，再调用 `/c2/inject` 下发 0xB4
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 管理员终止

- **WHEN** 管理员在在线且具备 `proc_kill_v1` 的主机进程行确认终止
- **THEN** 页面 MUST 调用 `/c2/killproc` 下发 0xAA
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 非管理员不可操作

- **WHEN** 普通操作员打开进程浏览器
- **THEN** 页面 MUST NOT 展示注入、克隆与终止按钮
- **AND** 仍 MUST 可以查看与刷新进程列表

#### Scenario: 门禁不满足

- **WHEN** 主机离线、非 Windows、非 amd64 或缺少对应能力
- **THEN** 注入、克隆或终止动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 调用对应接口

#### Scenario: 注入前选择文件节点

- **WHEN** 管理员点击注入
- **THEN** 页面 MUST 弹出文件管理节点选择对话框并默认选中一个在线文件管理节点
- **AND** 请求 MUST 携带所选节点名
- **AND** 取消选择 MUST NOT 发起请求

### Requirement: 进程浏览器提供进程克隆入口

进程浏览器的操作列 MUST 为 admin 提供「克隆」动作，调用 `/api/v1/c2/clone` 下发 0xA3；该动作 MUST 仅对在线、Windows、amd64 且 `caps` 含 `proc_clone_v1` 的主机可用，门禁不满足时 MUST 展示明确原因且 MUST NOT 发起请求。克隆确认文案 MUST 说明将以该 PID 的映像克隆新进程并注入，且 MUST 与注入确认文案不同。

点击克隆 MUST 先弹出文件管理节点选择对话框，选定本次产物落点后才发起请求；请求 MUST 携带该节点名。接口返回受理结果后 MUST 提示结果需在主机执行日志 / 主机任务日志查看，MUST NOT 把受理表述为克隆已完成。

#### Scenario: 管理员克隆

- **WHEN** 管理员在在线 Windows x64 且具备 `proc_clone_v1` 的主机进程行选择克隆
- **THEN** 页面 MUST 先让管理员选定文件管理节点，再调用 `/c2/clone` 下发 0xA3
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 克隆门禁不满足

- **WHEN** 主机离线、非 Windows、非 amd64 或 `caps` 不含 `proc_clone_v1`
- **THEN** 克隆动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 静默失败或误导为任务已下发

#### Scenario: 克隆前选择文件节点

- **WHEN** 管理员点击克隆
- **THEN** 页面 MUST 弹出文件管理节点选择对话框并默认选中一个在线文件管理节点
- **AND** 请求 MUST 携带所选节点名
- **AND** 取消选择 MUST NOT 发起请求
