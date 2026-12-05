# Spec Delta

## REMOVED Requirements

### Requirement: 主机详情提供 Shellcode 进程注入入口

**Reason**: 注入入口从主机详情工具栏的独立弹窗迁移到进程浏览器行内动作；原 requirement 描述的「打开入口后展示 PID/名称两列表格」与新的完整进程浏览器、终止进程能力冲突。

**Migration**: 由新增的「主机详情提供进程浏览器」取代。`/api/v1/c2/inject` 与 0xB4 编排、产物解析、能力门禁与日志脱敏保持不变；管理员改从进程浏览器的进程行发起注入。

## ADDED Requirements

### Requirement: 主机详情提供进程浏览器

主机详情工具栏 MUST 为已登录操作员提供「进程浏览器」入口；入口 MUST 打开全宽对话框并展示主机名、操作系统/架构、在线状态、后门当前 PID、快照时间、进程总数与 `v2`/`legacy` 格式标记。表格 MUST 展示 PID、PPID、名称、用户、架构、会话、路径与操作列，MUST 支持按 PID/名称/用户/路径搜索与按列排序；后门自身 PID 行 MUST 高亮并标记为 Beacon；未知数值 MUST 显示 `-`。刷新 MUST 由操作员手动触发，页面 MUST NOT 自动轮询进程列表；刷新 MUST 在下发 `0xA2` 后以任务日志中新出现的 `0xA2` 结果判定完成，并等待约 1.2 秒后读取缓存。旧后门（`legacy`）MUST 只展示 PID/名称并提示重新生成后门；主机离线时 MUST 展示最近快照并禁用刷新、注入与终止；无快照时 MUST 显示空状态并在在线时自动尝试一次刷新。桌面、平板与移动端 MUST 按断点收起次要列且不得出现表头/单元格错位。

#### Scenario: 展示完整进程列表

- **WHEN** 操作员打开在线 Windows x64 主机的进程浏览器
- **THEN** 页面 MUST 展示 PID/PPID/名称/用户/架构/会话/路径
- **AND** 后门自身 PID 行 MUST 高亮并标记为 Beacon

#### Scenario: 手动刷新

- **WHEN** 操作员点击刷新
- **THEN** 页面 MUST 下发 `0xA2` 并显示刷新中的状态
- **AND** 在任务日志出现新的 `0xA2` 结果后 MUST 读取并渲染最新快照
- **AND** 超时 MUST 保留旧数据并给出提示

#### Scenario: 旧后门降级

- **WHEN** 主机 `format` 为 `legacy`
- **THEN** 页面 MUST 只展示 PID 与名称
- **AND** MUST 提示重新生成后门以获取完整字段并支持终止

#### Scenario: 主机离线

- **WHEN** 主机离线
- **THEN** 页面 MUST 展示最近一次快照并标注离线
- **AND** 刷新、注入与终止 MUST 不可用

#### Scenario: 无快照

- **WHEN** 主机在线且尚无进程快照
- **THEN** 页面 MUST 显示空状态并自动下发一次 `0xA2`
- **AND** 等待期间 MUST 显示刷新中的状态

#### Scenario: 窄视口列收起

- **WHEN** 视口宽度低于平板或移动端断点
- **THEN** 页面 MUST 收起用户/架构/会话/路径等次要列
- **AND** MUST 保持 PID/名称/操作可用且无表头错位

### Requirement: 进程浏览器提供注入与终止入口

进程浏览器的操作列 MUST 为 admin 提供注入与终止动作；普通操作员 MUST 只能查看列表。注入 MUST 仅对在线、Windows、amd64 且 `caps` 含 `proc_inject_v1` 的主机可用，调用 `/api/v1/c2/inject`；终止 MUST 仅对在线且 `caps` 含 `proc_kill_v1` 的主机可用，调用 `/api/v1/c2/killproc`。门禁不满足时 MUST 展示明确原因，MUST NOT 静默失败或误导为任务已下发。终止确认框 MUST 展示 PID、名称与路径，并 MUST 对后门自身 PID、Windows 0/4、Linux 1 禁用；对 csrss/wininit/lsass/services/winlogon/smss 等关键系统进程 MUST 追加不可恢复警告。注入或终止成功下发后 MUST 刷新主机任务日志。

#### Scenario: 管理员注入

- **WHEN** 管理员在在线 Windows x64 且具备 `proc_inject_v1` 的主机进程行选择注入
- **THEN** 页面 MUST 调用 `/c2/inject` 下发 0xB4
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 管理员终止

- **WHEN** 管理员在在线且具备 `proc_kill_v1` 的主机进程行确认终止
- **THEN** 页面 MUST 调用 `/c2/killproc` 下发 0xAA
- **AND** 成功后 MUST 刷新主机任务日志

#### Scenario: 非管理员不可操作

- **WHEN** 普通操作员打开进程浏览器
- **THEN** 页面 MUST NOT 展示注入与终止按钮
- **AND** 仍 MUST 可以查看与刷新进程列表

#### Scenario: 门禁不满足

- **WHEN** 主机离线、非 Windows、非 amd64 或缺少对应能力
- **THEN** 注入或终止动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 调用对应接口
