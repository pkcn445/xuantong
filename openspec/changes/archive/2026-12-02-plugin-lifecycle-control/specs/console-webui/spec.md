# Spec Delta

## ADDED Requirements

### Requirement: 主机详情提供运行中插件面板

主机详情 MUST 在“加载插件”入口旁提供“运行中插件”面板（弹窗形态，风格对齐进程浏览器）：

- 入口门控：主机在线且 `caps` 含 `plugin_ctl_v1` 时 MUST 可用；缺少 `plugin_ctl_v1` MUST 禁用并提示需重新编译部署后门；离线 MUST 禁用并提示原因；
- 打开与刷新 MUST 调用 `/c2/plugin/list`，受理后 MUST 轮询任务日志等待新的 0xAB 结果出现（与进程浏览器刷新完成的判定方式一致），解析 `{"running":[...]}` 渲染表格：编号、类型、入口符号或执行方式、启动时间、阶段（入口执行中/异步回调/运行中）、已收输出字节数；
- 列表为空 MUST 显示「没有运行中的插件」；轮询超时 MUST 提示按主机心跳节奏稍后查看任务日志，MUST NOT 假造空列表；
- 行内 MUST 为持有 `host:danger` 的操作员提供「终止」按钮（带确认框，展示插件编号与类型），调用 `/c2/plugin/kill` 后提示结果去看主机执行日志与任务日志；无 `host:danger` 时按钮 MUST 不可见或禁用并说明原因；
- 面板 MUST NOT 展示或请求任何凭据（0xAB 内容与结果本身无凭据）。

#### Scenario: 列出运行中插件

- **WHEN** 操作员打开一台在线且具备 `plugin_ctl_v1` 的主机详情的“运行中插件”面板
- **THEN** 面板下发 list 任务并在 0xAB 结果到达后渲染运行中插件表格
- **AND** 表格含编号、类型、启动时间、阶段与已收输出

#### Scenario: 旧后门入口禁用

- **WHEN** 主机 `caps` 不含 `plugin_ctl_v1`
- **THEN** “运行中插件”入口 MUST 禁用并提示需重新编译部署后门
- **AND** MUST NOT 发起 `/c2/plugin/list` 请求

#### Scenario: 终止需权限与确认

- **WHEN** 持有 `host:danger` 的操作员在某运行中插件行点击「终止」
- **THEN** 页面 MUST 弹出含插件编号与类型的确认框，确认后调用 `/c2/plugin/kill`
- **AND** 无 `host:danger` 的操作员 MUST 看不到可用终止按钮

#### Scenario: 终止结果经任务日志呈现

- **WHEN** kill 请求受理成功
- **THEN** 面板 MUST 提示结果去看主机执行日志与任务日志（含原 0xA8 任务的终止回执）
- **AND** MUST NOT 在面板内声称插件已终止（终止是发信号，终态在任务日志）
