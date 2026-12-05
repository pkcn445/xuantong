# Proposal

## Why

当前 http_bind_worker 与后门只有一条「进程列表」能力：master 的 `/c2/getproc` 下发 `0xA2`，后门用 gopsutil 枚举进程，以 `"pid,name pid,name "` 字符串经控制面 `API[3]` 回报，worker 缓存在 `c2_hostinfo.process`。前端唯一的进程 UI 是主机详情「注入 Shellcode」弹窗里的 PID/名称两列表格，只服务于注入。

这带来四个问题：进程信息只有 PID 与名称，操作员无法判断目标进程的用户、架构、会话与路径；刷新需要「下发任务 + 再次读取缓存」两步且没有明确的完成判定；注入入口藏在工具栏，与进程上下文割裂；`0xA2` 的回报格式从未写入规格，前后端只能靠代码暗定。若不做此变更，操作员仍只能盲选 PID 注入，既容易选错目标，也无法完成最基本的进程排查与终止操作。

## What Changes

- **后门模板（四棵 Go 树）**：`0xA2` 在具备 `proc_list_v2` 能力的后门上改为经控制面 `API[3]` 回报结构化 JSON 快照（PID/PPID/名称/用户/架构/会话/路径）；Windows 用单次 Toolhelp 快照采集 PID/PPID/名称，再用 gopsutil 与 `x/sys/windows` 补充路径、用户、架构、会话；Linux 采集可用字段，架构/会话留空；旧后门继续回报旧格式。新增任务类型 `0xAA`（终止进程），四棵树增加分发分支与 `proc_kill_v1` 能力。
- **worker（http_bind_worker）**：`c2_hostinfo` 新增 `process_json` 与 `process_at` 两列；进程回报时同时写入旧格式 `process`（供旧 master/前端）与 v2 原文 `process_json`，并标记 worker 接收时间；`GetHostInfo` 透出新增字段；非法/超限回报拒绝且保留旧缓存。
- **RPC 契约**：`HostInfoMsg` 增加 additive 字段 `process_json = 17`、`process_at = 18`；服务名、方法与既有字段语义不变。
- **master**：`/c2/getproc` 响应增加 `format`、`process_json`、`process_at`；新增 `POST /c2/killproc`（仅 admin，能力门禁 + 自身/系统 PID 保护 + 快照成员校验）；`hostView` 透出 `caps`；新增 `0xAA` 任务摘要与 `proc_kill` 审计动作。
- **前端**：新增全宽「进程浏览器」对话框，展示 CS 风格完整列、搜索、排序、快照时间与 Beacon 行高亮；行内提供注入与终止；删除原「注入 Shellcode」按钮与弹窗；旧后门、旧 worker、离线主机与空缓存分别给出明确降级提示。
- **文档与规格**：同步 `docs/rpc-spec.md`、`CLAUDE.md`、`docs/deployment.md`，并落地本变更的 delta。

## Capabilities

### New Capabilities

- `process-browser`: 进程快照 v2 的采集与字段、worker 缓存与刷新完成判定、控制台进程浏览器界面、注入入口并入、终止进程的能力门禁与降级。

### Modified Capabilities

- `beacon-protocol`: 「主机操作类任务的内容格式」增加 `0xAA` 与 0xA2 v2 回报引用；新增「进程列表 v2 回报格式」与「终止进程任务 0xAA」；「植入端任务能力上报」增加 `proc_list_v2` / `proc_kill_v1`。
- `rpc-contract`: `HostInfoMsg` 增加 `process_json` 与 `process_at` 两个 additive 字段，`process` 继续承载旧格式缓存。
- `console-webui`: 移除「主机详情提供 Shellcode 进程注入入口」，新增「主机详情提供进程浏览器」。
- `auth-session`: 「登录与关键操作必须落审计日志」的变更操作清单加入进程终止，并补充对应场景。
- `process-injection`: 注入入口改由进程浏览器承载；0xB4 编排、能力门禁与脱敏要求不变。

## Impact

- **协议面**：控制面 `API[3]` 的进程回报载荷升级为 v2 JSON（由 `proc_list_v2` 能力协商）；新增任务类型 `0xAA`；控制面 `API[6]` 与数据面 `RAPI[7]` 的下标、路由形状、token 传输位置、桶权限均不变。
- **进程与文件**：master（`internal/master/api/{cmd.go,process.go,host.go,tasksummary.go,audit.go}`、`internal/master/console.go`）、http_bind_worker（`internal/httpworker/httplisten/handlers.go`、`internal/httpworker/rpcserver/server.go`、`pkg/model/c2.go`）、四棵后门模板树（`internal/httpworker/builder/beacons/http/{Windows,Linux,ShellCode/Windows,ShellCode/Linux}/core/{process.go,send.go}`）。
- **proto / 文档**：`pkg/proto/httpworker.proto` 与重新生成的 pb、`docs/rpc-spec.md`、`docs/deployment.md`、`CLAUDE.md`。
- **后门模板与 Beacons 源码同步**：四棵树的 `send.go` 必须同时增加 `0xAA` 分支与能力字符串；两棵 Windows 树的 `process.go` 逐字节一致，两棵 Linux 树的 `process.go` 逐字节一致；不修改 `config/conf.go` 的 API/RAPI 数组。
- **数据库**：http_bind_worker 的 `c2_hostinfo` 新增 `process_json`（TEXT）与 `process_at`（INTEGER，Unix 毫秒），AutoMigrate 自动加列，旧行为空/0。
- **兼容性**：非破坏性演进。旧后门继续旧格式；旧 worker 把 v2 JSON 存进 `process` 时新 master 按首字符 `{` 识别；新 worker 始终双写旧格式 `process`，旧 master/前端仍可展示。发布顺序为 http_bind_worker → master + 前端 → 重新生成/部署后门。
- **范围外**：进程迁移、Token 窃取、挂起/恢复、进程树、命令行/环境变量、模块/句柄、服务控制、按名称杀进程、实时推送与自动轮询。
