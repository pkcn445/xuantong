# process-browser Specification

## Purpose

定义 http 族后门的进程浏览器能力：进程快照 v2 的采集与字段、worker 缓存与刷新完成判定、控制台全宽浏览界面，以及从进程上下文发起注入与终止进程的能力门禁与降级。本能力只覆盖进程浏览与进程级操作；0xB4 注入编排属于 process-injection，任务内容格式属于 beacon-protocol，控制台入口属于 console-webui。

## Requirements

### Requirement: 进程快照 v2 的字段与平台差异

具备 `proc_list_v2` 能力的后门 MUST 在收到内容为空的 `0xA2` 时，先经控制面 `API[2]` 回报任务结果，再经 `API[3]` 回报版本为 2 的 JSON 快照。快照 MUST 包含 `version`、`generated_at`、`total`、`truncated`、`error` 与 `entries`；每条 entry MUST 包含 `pid`、`ppid`、`name`、`user`、`arch`、`session`、`path`。`ppid` 或 `session` 未知时 MUST 使用 `-1`，字符串字段未知时 MUST 为空串。entries MUST 按 `pid` 升序。Windows 后门 MUST 采集完整字段；Linux 后门 MUST 采集 `pid/ppid/name/user/path`，`arch` 留空、`session` 为 `-1`。

#### Scenario: Windows 后门返回完整字段

- **WHEN** 具备 `proc_list_v2` 的 Windows 后门收到内容为空的 0xA2
- **THEN** MUST 经 `API[3]` 回报含 PID/PPID/名称/用户/架构/会话/路径的 v2 JSON
- **AND** 架构 MUST 为 `x64`/`x86`/`arm64` 之一或空串，会话未知时 MUST 为 `-1`

#### Scenario: Linux 后门返回部分字段

- **WHEN** 具备 `proc_list_v2` 的 Linux 后门收到内容为空的 0xA2
- **THEN** MUST 回报 `pid/ppid/name/user/path`
- **AND** `arch` MUST 为空串，`session` MUST 为 `-1`

### Requirement: 进程快照 v2 的上限与失败回报

v2 快照 entries MUST 最多 2048 条、序列化后最多 512 KiB；超限时后门 MUST 截断并置 `truncated=true`，`total` MUST 保留截断前的数量。采集失败时后门 MUST 回报 `version=2`、非空 `error` 与空 entries。旧后门未上报 `proc_list_v2` 时 MUST 继续使用旧的 `"pid,name "` 格式，worker 与 master MUST NOT 因格式不同而拒绝该回报。

#### Scenario: 快照超过上限

- **WHEN** 进程数超过 2048 或序列化后超过 512 KiB
- **THEN** 后门 MUST 截断 entries 并置 `truncated=true`
- **AND** `total` MUST 保持截断前的进程总数

#### Scenario: 采集失败

- **WHEN** 后门无法枚举进程
- **THEN** 它 MUST 回报 `version=2`、非空 `error` 与空 entries
- **AND** MUST NOT 静默不回报

#### Scenario: 旧后门继续旧格式

- **WHEN** 未上报 `proc_list_v2` 的旧后门收到 0xA2
- **THEN** 它 MUST 继续经 `API[3]` 回报 `"pid,name "` 旧格式
- **AND** worker 与 master MUST NOT 因格式不同而拒绝该回报

### Requirement: 进程快照的缓存与字段透出

http_bind_worker MUST 在 `c2_hostinfo` 同时保存旧格式 `process`、v2 原文 `process_json` 与 worker 接收时间 `process_at`（Unix 毫秒）。v2 回报时 `process` MUST 由 worker 从快照派生为旧格式，`process_json` MUST 保存原文；旧格式回报时 `process` MUST 原样保存、`process_json` MUST 清空。`GetHostInfo` MUST 透出 `process_json` 与 `process_at`；`ListHosts` MAY 不返回进程缓存。master 的 `/c2/getproc` MUST 返回 `format`（`v2`/`legacy`）、`process_json` 与 `process_at`，并 MUST 继续在 `data` 返回旧格式字符串。旧 worker 未返回 `process_json` 时，master MUST 检测 `process` 是否以 `{` 开头并按 v2 解析。

#### Scenario: v2 回报入库

- **WHEN** worker 收到合法 v2 快照
- **THEN** `process` MUST 为派生旧格式，`process_json` MUST 为原文，`process_at` MUST 为非零毫秒时间戳
- **AND** `GetHostInfo` MUST 返回全部三个字段

#### Scenario: 旧格式回报入库

- **WHEN** worker 收到旧格式 `"pid,name "` 回报
- **THEN** `process` MUST 原样保存，`process_json` MUST 清空，`process_at` MUST 更新

#### Scenario: 旧 worker 的 raw JSON

- **WHEN** master 从旧 worker 读取到 `process_json` 为空且 `process` 以 `{` 开头的字符串
- **THEN** master MUST 尝试按 v2 JSON 解析
- **AND** 解析失败时 MUST 按旧格式降级展示

### Requirement: 进程刷新的完成判定

刷新 MUST 通过下发 `0xA2` 完成。完成判定 MUST 以任务日志中出现新的、有结果的 `0xA2` 任务为准，MUST NOT 依赖浏览器、master、worker 与后门之间的时钟一致；`process_at` 前进 MAY 作为新 worker 的快速判定。前端 MUST 在完成判定后读取 `/c2/getproc` 缓存并渲染；超时 MUST 保留旧数据并给出提示。

#### Scenario: 刷新完成且进程列表未变化

- **WHEN** master 下发 0xA2 且新快照与旧快照内容相同
- **THEN** 前端 MUST 以任务日志中新出现的 0xA2 任务结果判定刷新完成
- **AND** MUST NOT 因列表字符串或 `process_at` 未变化而无限等待

#### Scenario: 刷新超时

- **WHEN** 在约定的轮询次数内任务日志未出现新的 0xA2 结果
- **THEN** 前端 MUST 保留旧快照并提示刷新超时
- **AND** MUST NOT 清空已有列表

### Requirement: 非法进程回报的拒绝

超过 1 MiB、JSON 非法、`version!=2` 或 entries 超过 2048 的进程回报 MUST 被 http_bind_worker 拒绝；拒绝时 MUST NOT 更新 `process`、`process_json` 或 `process_at`，原有缓存 MUST 保持不变。

#### Scenario: 非法回报保留旧缓存

- **WHEN** 回报超过 1 MiB、JSON 非法、version 不是 2 或 entries 超过 2048
- **THEN** worker MUST 拒绝该回报
- **AND** 原有 `process`/`process_json`/`process_at` MUST 保持不变

### Requirement: 进程浏览器界面

主机详情工具栏 MUST 为已登录操作员提供「进程浏览器」入口；入口 MUST 打开全宽对话框并展示主机名、操作系统/架构、在线状态、后门当前 PID、快照时间、进程总数与 `v2`/`legacy` 格式标记。表格 MUST 展示 PID、PPID、名称、用户、架构、会话、路径与操作列，MUST 支持按 PID/名称/用户/路径搜索与按列排序；后门自身 PID 所在行 MUST 高亮并标记为 Beacon；未知数值 MUST 显示 `-`。刷新 MUST 由操作员手动触发；页面 MUST NOT 自动轮询进程列表。旧后门（`legacy`）MUST 只展示 PID/名称并提示重新生成后门；主机离线时 MUST 展示最近快照并禁用刷新、注入与终止；无快照时 MUST 显示空状态并在在线时自动尝试一次刷新。桌面、平板与移动端 MUST 按断点收起次要列，且 MUST NOT 出现表头/单元格错位。

#### Scenario: 展示完整进程列表

- **WHEN** 操作员打开在线 Windows x64 主机的进程浏览器
- **THEN** 页面 MUST 展示 PID/PPID/名称/用户/架构/会话/路径
- **AND** 后门自身 PID 行 MUST 高亮并标记为 Beacon

#### Scenario: 搜索与排序

- **WHEN** 操作员输入 PID、名称、用户或路径关键字或点击列头排序
- **THEN** 表格 MUST 仅展示匹配行并按所选列排序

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
- **THEN** 页面 MUST 显示空状态并自动下发一次 0xA2
- **AND** 等待期间 MUST 显示刷新中的状态

#### Scenario: 窄视口列收起

- **WHEN** 视口宽度低于平板或移动端断点
- **THEN** 页面 MUST 收起用户/架构/会话/路径等次要列
- **AND** MUST 保持 PID/名称/操作可用且无表头错位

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

### Requirement: 终止进程

master MUST 提供 `POST /api/v1/c2/killproc`，仅 admin 可调用。请求 MUST 包含主机 id 与十进制 PID。master MUST 校验主机在线、`caps` 含 `proc_kill_v1`、PID 大于 0、PID 不等于后门当前 PID；Windows 主机 MUST 拒绝 PID 0 与 4，Linux 主机 MUST 拒绝 PID 1；最近快照非空时 PID MUST 存在于快照中。校验通过后 master MUST 下发任务类型 `0xAA`，内容仅为 PID。后门 MUST 再次拒绝自身 PID、Windows 0/4 与 Linux 1，并使用平台终止原语结束目标进程；成功或失败 MUST 回报一条可读结果。终止动作 MUST 写入执行日志，动作类型 `proc_kill`，内容含 PID；进程列表读取与刷新 MUST NOT 写入执行日志。未上报 `proc_kill_v1` 的旧后门 MUST 不收到 0xAA；若收到 MUST 回报「不支持该功能」并继续心跳。

#### Scenario: 成功终止进程

- **WHEN** 管理员在进程浏览器中对在线且具备 `proc_kill_v1` 的主机选择一个普通进程执行终止
- **THEN** master MUST 下发 0xAA 且内容为 PID
- **AND** 后门 MUST 终止该进程并回报成功结果
- **AND** 执行日志 MUST 新增 `proc_kill` 记录

#### Scenario: 非管理员尝试终止

- **WHEN** 普通操作员调用 `/c2/killproc`
- **THEN** master MUST 返回权限错误
- **AND** MUST NOT 下发 0xAA

#### Scenario: 旧后门不具备终止能力

- **WHEN** 主机 `caps` 不含 `proc_kill_v1`
- **THEN** master MUST 返回后门版本过旧的明确错误
- **AND** MUST NOT 下发 0xAA

#### Scenario: 拒绝自身与系统 PID

- **WHEN** 请求的 PID 等于后门当前 PID，或 Windows 0/4、Linux 1
- **THEN** master MUST 拒绝并返回明确错误
- **AND** 后门收到同类请求时 MUST 再次拒绝且不执行终止

#### Scenario: PID 不在最近快照

- **WHEN** 最近一次进程快照非空且请求的 PID 不在其中
- **THEN** master MUST 拒绝并提示先刷新进程列表
- **AND** MUST NOT 下发 0xAA

#### Scenario: 只读查询不写审计

- **WHEN** 操作员打开进程浏览器、读取快照或点击刷新
- **THEN** 执行日志 MUST NOT 新增记录

### Requirement: 进程树视图与后门进程链高亮

进程浏览器 MUST 在列表视图之外提供树视图：以进程快照的 PPID 父子关系建树，父进程不在快照内的条目作为根节点，子节点按 PID 排序；快照存在 PPID 环时 MUST 做环保护，不得因环丢失条目或陷入死循环。主机详情已知后门自身 PID（主机信息的 current_process）时，树视图 MUST 高亮该进程及其全部祖先并默认展开这条链；搜索命中某进程时 MUST 同时保留其祖先链可见。v2 快照可用时树视图为默认视图；旧格式快照（无父进程信息）MUST 禁用树视图并说明原因，保持列表视图可用。注入、克隆、终止等行级操作 MUST 保留在列表视图——树视图是观察视图，不承载操作入口。

#### Scenario: 树构建与孤儿根

- **WHEN** 进程快照中某进程的 PPID 不在快照内
- **THEN** 该进程作为根节点呈现，其余进程按 PPID 挂到对应父节点下
- **AND** 同一父节点的子进程按 PID 升序排列

#### Scenario: PPID 环保护

- **WHEN** 快照中存在互相为父的 PPID 环
- **THEN** 全部条目仍出现在树中（环上节点按孤儿根处理），构建过程不挂起

#### Scenario: 后门进程链高亮

- **WHEN** 打开树视图且主机信息的 current_process 非空并存在于快照
- **THEN** 后门进程节点及其逐级祖先被高亮并自动展开
- **AND** 高亮不改变树的完整性（其余进程照常呈现）

#### Scenario: 搜索保留祖先

- **WHEN** 在树视图搜索某进程名或 PID 并命中
- **THEN** 命中节点与它的祖先链保持可见，无祖先关系的节点收起或隐藏

#### Scenario: 旧格式降级

- **WHEN** 主机快照为旧格式（无 PPID 字段）
- **THEN** 树视图入口禁用并提示「旧格式快照无父进程信息」
- **AND** 列表视图与既有行级操作不受影响
