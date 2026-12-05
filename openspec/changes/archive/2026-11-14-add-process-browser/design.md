# Design

## Context

现状与约束见 `proposal.md` 与 `openspec/specs/process-injection/spec.md`、`openspec/specs/beacon-protocol/spec.md`、`openspec/specs/rpc-contract/spec.md`。关键事实：

- `0xA2` 的语义是「空内容请求进程列表」，后门先经 `API[2]` 回报任务结果，再经 `API[3]` 回报列表；worker 只把 `API[3]` 的字符串写入 `c2_hostinfo.process`，不解析内容。
- 四棵后门模板树是独立 Go module，各自 vendor；两棵 Windows 树的 `process.go`、两棵 Linux 树的 `process.go` 由 parity 测试要求逐字节一致。
- Windows 模板已 vendor `github.com/shirou/gopsutil v3.21.11`、`github.com/lxn/win` 与 `golang.org/x/sys/windows v0.19.0`；`x/sys/windows` 已提供 `CreateToolhelp32Snapshot`、`Process32First/Next`、`IsWow64Process2`、`ProcessIdToSessionId`、`OpenProcess`、`TerminateProcess`。
- gopsutil 的 Windows `Name()`/`Ppid()` 每次调用都会新建一次完整的 Toolhelp 快照；逐进程调用两者会退化为 O(n²)。
- 现有任务类型没有集中常量，四棵 `send.go`、master 摘要/脱敏/审计、文档与 spec 各自维护；`0xAA` 当前未被占用。
- 当前工作树包含未提交的 http beacon profile v2 改造（`core/beaconproto.go`、`core/schedule.go`、`profile/` 等），本变更沿用 v2 密封控制面，不回退、不修改 v2 语义。

## Goals / Non-Goals

**Goals:**

- 为 http 族后门提供 CS 风格的进程浏览能力：完整字段、搜索排序、快照时间、Beacon 行高亮。
- 把注入入口并入进程浏览器，并从进程上下文提供终止进程。
- 通过 `caps` 与双写缓存对旧后门、旧 worker、旧 master 保持兼容。
- 刷新有明确的完成判定，不依赖浏览器、master、worker 与后门之间的时钟一致。
- 终止进程有 master + 后门双层保护与审计，避免误杀后门自身与系统关键 PID。

**Non-Goals:**

- 不做进程迁移、Token 窃取、挂起/恢复、进程树、命令行/环境变量、模块/句柄、服务控制、按名称杀进程。
- 不做进程历史快照表、实时推送或自动轮询；仅手动刷新 + 一次等待。
- 不采集 Linux 逐进程架构/会话；留空并由前端显示 `-`。
- 不新增 worker 类型，不修改控制面/数据面路由下标、token 传输位置、桶权限与 0xB4 注入编排。
- 不删除旧 `/c2/getproc`、`/c2/fakeproc` 兼容接口，不改 0xA3 语义。

## Decisions

### D1 复用 0xA2 + `proc_list_v2` 能力协商，而不是新增列表任务类型

`0xA2` 的语义已经是「请求进程列表」，所有存量后门都实现它。新增列表任务类型会让旧后门直接回报「不支持该功能」，失去降级能力，并扩大任务类型契约。方案是保留 `0xA2`，由新后门通过 `caps=proc_list_v2` 声明可发 v2 快照；旧后门不声明、继续发旧格式。`proc_list_v2` 只用于选择解析与展示方式，MUST NOT 用于拒绝 `0xA2`。

### D2 worker 双写 `process` 与 `process_json`，而不是只存 raw JSON 或改写 JSON

- 只存 raw JSON 会破坏旧 master/旧前端：它们把 `process` 当旧格式字符串解析。
- 让 worker 把接收时间写进 JSON 会让 worker 成为第二个 schema owner，且破坏原文可调试性。
- 因此 `process` 继续存旧格式（v2 时由 worker 从快照派生 `pid,名称首个空白 token `；旧后门时原样存），`process_json` 存 v2 原文，`process_at` 单独存 worker 接收的 Unix 毫秒。旧 master 读 `process` 正常工作；新 master 优先读 `process_json`，旧 worker 场景下按 `process` 首字符 `{` 识别 raw JSON。

### D3 Windows 用单次 Toolhelp 快照采集 PID/PPID/名称，gopsutil 只补路径/用户/终止

gopsutil 的 `Name()` 与 `Ppid()` 在 Windows 上各自调用一次 `getFromSnapProcess`，每次都会 `CreateToolhelp32Snapshot` 全表；对数百个进程调用两者会产生上千次快照。采集必须先做一次 `CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS)` + `Process32First/Next`，一次拿到 PID/PPID/名称。`Exe()` 直接调用 `QueryFullProcessImageNameW`，可按需逐进程调用；`Username()` 需要打开进程令牌并做 SID 解析，可能被域账号拖慢，设置全局 8 秒富集截止时间，超时后其余用户留空。终止使用 `OpenProcess(PROCESS_TERMINATE)` + `TerminateProcess`，避免 `os.FindProcess` 的平台歧义。

### D4 worker 接收时间为准，刷新完成用任务日志基线判定

`process_at` 由 worker 在收到回报时打戳（Unix 毫秒，JS 安全整数），避免后门时钟偏移；但旧 worker 没有该列，值为 0。刷新完成判定不能只看 `process_at`，也不能只比较列表字符串：进程列表未变化时字符串与 `process_at` 都可能相同（旧 worker）。采用与现有 0xA4 目录轮询一致的方案：下发前记录该主机已有 `0xA2` 任务基线，轮询任务日志，出现新的、有结果的 `0xA2` 任务即视为完成；再等待约 1.2 秒后读取缓存。`process_at > baseline` 可作为新 worker 的快速路径。

### D5 0xAA 终止进程：PID-only、双层保护、审计

0xAA 内容只放十进制 PID，避免名称/路径解析歧义；结果写入 `c2_task_log.result`。master 与后门都拒绝后门自身 PID；Windows 拒绝 0/4，Linux 拒绝 1；master 额外要求 `proc_kill_v1`、在线、admin，并在最近快照非空时要求 PID 在快照中。终止动作写 `proc_kill` 审计；进程列表读取与刷新属于只读查询，不写审计。备选「按名称杀进程」会引入名称解析与 PID 复用歧义，不做。

### D6 全宽弹窗、所有操作员可看、仅 admin 可操作

CS 的进程浏览器是独立窗口；本控制台用主机详情工具栏打开全宽 `el-dialog`，避免主区 `span-8` 容纳 7 列后拥挤。所有已登录操作员可查看（与现有 `/c2/getproc` 无 admin 门禁一致）；注入与终止按钮仅 admin 可见并受在线/平台/能力门禁。表格用 `tableKey` 在断点变化时重挂载，避免 Element UI 2.x 动态列错位。

### D7 旧后门/旧 worker/离线降级

- 旧后门：`format=legacy`，只显示 PID/名称，隐藏终止，提示重新生成后门；注入仍按 `proc_inject_v1` 门禁。
- 旧 worker + 新后门：`process_json` 为空、`process` 为 raw JSON，master 识别首字符 `{` 后按 v2 解析；`process_at=0` 时刷新仅靠任务日志基线。
- 离线：展示最近快照并禁用刷新/注入/终止，明确标注离线。
- 空缓存：在线时开弹窗自动下发一次 `0xA2`，并显示等待提示。
- 旧 master：响应缺少 `format`/`process_json`/`process_at` 或不是对象时提示升级 master/前端，不静默失败。

## Risks / Trade-offs

- [Windows 用户名解析被域账号拖慢] → 8 秒全局富集截止时间，超时后用户字段留空；快照仍可返回。
- [`IsWow64Process2` 在旧 Windows 不可用] → 回退 `IsWow64Process`；两者都失败时架构留空。
- [进程终止导致主机蓝屏/重启] → master + 后门拒绝自身与 0/4/1；前端确认框对 csrss/wininit/lsass/services/winlogon/smss 等关键进程追加红字警告；不提供按名称杀进程。
- [PID 复用] → master 要求 PID 在最近快照中，降低但仍不能完全消除「列举到终止之间 PID 被复用」的风险；行为与 CS 一致，文档说明。
- [快照体积] → 后门 2048 条/512 KiB 上限，worker 1 MiB 拒收；`GetHostInfo` 轮询会搬运较大字符串，但 gRPC 默认 4 MiB 足够；不提高上限。
- [SQLite WAL 增长] → 每次刷新覆盖同一行的 `process_json`，不保留历史；自动轮询不在范围内，WAL 压力可控。
- [旧后门 + 旧 worker + 新后门组合] → 旧前端会把 raw JSON 当旧格式解析；通过发布顺序（worker → master/前端 → 后门）规避，文档写明。
- [临时目录/编译链] → 四棵模板树各自 vendor，新增 import 必须已在各自 vendor 中；`x/sys/windows` 已在 Windows 树 vendor。

## Migration Plan

1. 先升级 http_bind_worker：新增 `process_json`/`process_at` 列并双写；旧 master/前端仍读旧格式 `process`。
2. 再升级 master + 前端：读取 `process_json`/`process_at`，提供 `/c2/killproc` 与进程浏览器。
3. 最后重新生成并部署后门：新后门上报 `proc_list_v2`/`proc_kill_v1` 并发送 v2 快照。
4. 回滚：旧 worker 忽略新列；新 worker 始终保留旧格式 `process`；旧 master 无终止接口，回滚后终止不可用但列表仍可展示。

## Open Questions

- 旧 worker 的 `GetHostInfo` 不返回 `process_json`/`process_at` 时，新 master 是否需要在响应中显式标记 `format=legacy` 与 `process_at=0`；当前按此实现，前端据此提示。
- Windows 用户字段是否需要默认关闭以缩短刷新时间；当前默认开启并设置 8 秒截止，后续可按实测调整。
