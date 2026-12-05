# Tasks

## 1. 共享解析与数据模型

- [x] 1.1 新增 `pkg/processlist/processlist.go`：`Entry`/`Snapshot` 类型、`Parse(raw)`（校验 `version==2`、条数 ≤2048、原始长度 ≤1 MiB）、`IsJSON`、`LegacyString(snap)`、`PIDs(raw)`（v2 与旧格式取 PID 集合）。验证：`go test ./pkg/processlist/...` 覆盖合法 v2、非法 JSON、错误 version、超限、截断标记、旧格式与空输入。
- [x] 1.2 `pkg/model/c2.go`：`HostInfoProc` 增加 `ProcessJSON string` 与 `ProcessAt int64`；保持 `HostInfo`/`HostInfoProc` 分开 AutoMigrate。验证：`go test ./pkg/model/...`，启动 http_bind_worker 后 `c2_hostinfo` 出现 `process_json`/`process_at` 列。
- [x] 1.3 `internal/httpworker/migration_test.go`：增加旧 `c2_hostinfo` 迁移后存在 `process_json`/`process_at` 列、旧行为空/0 的断言。验证：`go test ./internal/httpworker -run TestEndpointMigration`。

## 2. proto 与 RPC 契约

- [x] 2.1 `pkg/proto/httpworker.proto`：`HostInfoMsg` 增加 `string process_json = 17;` 与 `int64 process_at = 18;`，注释说明语义。验证：`PATH="$HOME/.local/bin:$PATH" sh pkg/proto/protogen.sh` 后 `go build ./...` 通过，`httpworker.pb.go` 含 `ProcessJson`/`ProcessAt`。
- [x] 2.2 `internal/httpworker/rpcserver/server.go`：`GetHostInfo` 从 `HostInfoProc` 填充 `ProcessJson`/`ProcessAt`；`ListHosts` 保持不查进程缓存。验证：`go test ./internal/httpworker/rpcserver/...`，新增用例断言三字段透出且列表不带大字段。

## 3. worker（http_bind_worker）

- [x] 3.1 `internal/httpworker/httplisten/handlers.go` `ProcessReport`：超过 1 MiB、JSON 非法、`version!=2`、`entries>2048` 拒绝并保留旧缓存；合法 v2 双写 `process`/`process_json`/`process_at`（毫秒）；旧格式写 `process`、清空 `process_json`、更新 `process_at`。验证：新增/扩展 `handlers_test.go` 或 `process_test.go`，覆盖四类回报与缓存保留。
- [x] 3.2 `internal/httpworker/httplisten` 增加 v2 快照解析辅助（建议 `process.go`），供 `ProcessReport` 复用 `pkg/processlist`。验证：`go test ./internal/httpworker/httplisten/...` 全绿。
- [ ] 3.3 手工验证 worker 升级不破坏旧前端：旧格式回报后 `/c2/getproc` 仍返回原字符串；v2 回报后返回旧格式 `data` 且任务日志正常。验证：本机起 worker，用测试客户端分别发送两种回报并查询数据库。

## 4. master

- [x] 4.1 `internal/master/api/cmd.go` `GetProcess`：响应增加 `format`、`process_json`、`process_at`；判定顺序为 `process_json` 可解析 → v2，`process` 首字符 `{` 可解析 → v2（旧 worker），否则 legacy；`fresh=true` 时回传下发前基线。验证：新增 `getproc_test.go` 覆盖四种缓存形态与 fresh 分支。
- [x] 4.2 新建 `internal/master/api/process.go`：`POST /c2/killproc`，按 admin、在线、`proc_kill_v1`、`pid>0`、自身 PID、Windows 0/4、Linux 1、快照成员校验后下发 `0xAA`；`hasCap` 用逗号精确匹配。验证：`go test ./internal/master/api -run TestKillProcess` 覆盖成功与各拒绝分支。
- [x] 4.3 `internal/master/console.go` 注册 `c2.POST("/killproc", h.KillProcess)`。验证：启动 master，未登录/非 admin/合法请求分别得到 401、权限错误、任务下发成功。
- [x] 4.4 `internal/master/api/host.go`：`hostView` 增加 `Caps`，`toHostView` 填充 `m.Caps`。验证：`/c2/gethostinfo` 与 `/c2/gethostinfobyid` 响应包含 `caps`。
- [x] 4.5 `internal/master/api/tasksummary.go`：`0xAA` →「终止进程」/「PID n」；`redactTaskContent` 无需新增分支。验证：`go test ./internal/master/api -run TestTaskSummary`。
- [x] 4.6 `pkg/model/audit.go` 增加 `AuditActionProcKill = "proc_kill"` 与「终止进程」筛选项；`internal/master/api/audit.go` 增加 `/api/v1/c2/killproc` 规则，内容 `PID n`；确认 `/c2/getproc` 不入审计。验证：`go test ./internal/master/api`，手工查询执行日志出现 `proc_kill` 且无 `/getproc` 记录。

## 5. 后门模板（四棵树）

- [x] 5.1 Windows `core/process.go`：增加快照结构与 v2 `GetProcessList`；单次 Toolhelp 快照取 PID/PPID/名称；gopsutil `Exe()` 补路径、`Username()` 补用户（8 秒截止）；`IsWow64Process2`/`IsWow64Process` 补架构；`ProcessIdToSessionId` 补会话；按 PID 排序并按 2048/512 KiB/字段上限截断。验证：`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor ./...` 通过。
- [x] 5.2 Windows `core/process.go` 实现 `KillProcess(newkey, task_time, content)`：拒绝自身/0/4，`OpenProcess(PROCESS_TERMINATE)` + `TerminateProcess`；结果带进程名。验证：Windows 测试机终止无害进程成功，终止自身/0/4 返回明确错误。
- [x] 5.3 Windows `core/send.go`：增加 `0xAA` 分发；caps 更新为 `proc_inject_v1,proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1`。验证：模板编译通过，上线主机 `caps` 含新值。
- [x] 5.4 将 5.1–5.3 的 `process.go` 逐字节复制到 `ShellCode/Windows/core/process.go`，同步 `send.go`。验证：`cmp` 一致，ShellCode/Windows 交叉编译通过。
- [x] 5.5 Linux 两棵 `core/process.go`：`Pids()` + `Ppid/Name/Exe/Username` 生成 v2 快照，`arch=""`、`session=-1`；实现 `KillProcess`（拒绝自身/1，`syscall.Kill(SIGKILL)`）。验证：`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor ./...` 通过。
- [x] 5.6 Linux 两棵 `core/send.go`：增加 `0xAA` 分发；caps 更新为 `proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1`；保留 `0xB4` 明确拒绝。验证：两棵树编译通过，Linux 后门收到 0xB4 仍回报不支持。
- [x] 5.7 `internal/httpworker/builder/beacon_parity_test.go`：四棵树含 `"0xAA"`、`go KillProcess(`、`proc_list_v2`、`proc_kill_v1`；Windows 含 `proc_inject_v1`、`CreateToolhelp32Snapshot`、`IsWow64Process2`、`ProcessIdToSessionId`；Windows/Linux 各自 `process.go` 逐字节一致；Linux 仍拒绝 0xB4。验证：`go test ./internal/httpworker/builder/...`。

## 6. 前端

- [x] 6.1 `web-client/src/api/normalize.js`：`hostView` 增加 `capsList`；新增 `parseProcessSnapshot(res)`（优先 `process_json`，其次首字符 `{` 的 `data`，最后旧格式），返回 `rows/format/processAt/total/truncated/error`。验证：新增 `web-client/src/api/__tests__/process.test.js`，`npm test` 覆盖 v2、旧格式、raw JSON、非法回退、空与 `process_at=0`。
- [x] 6.2 `web-client/src/api/hosts.js`：新增 `getProcessSnapshot(id, fresh, silent)` 与 `killProcess(id, pid)`；保留 `injectShellcode`；确认无引用后移除旧 `getProcessList`/`parseProcessList`。验证：`npm run build` 通过，`grep` 无旧函数引用。
- [x] 6.3 新建 `web-client/src/components/ProcessBrowserDialog.vue`：全宽弹窗、完整列、搜索排序、Beacon 行高亮、快照时间、手动刷新、任务日志基线轮询、旧后门/离线/空缓存提示、响应式列。验证：`npm run build` 通过；手工打开弹窗逐项检查。
- [x] 6.4 在 `ProcessBrowserDialog.vue` 接入行内注入与终止：admin/在线/平台/caps 门禁，终止确认框展示 PID/名称/路径并对关键系统进程追加警告，禁止自身与 0/4/1。验证：手工分别以 admin 与普通操作员验证按钮可见性与确认文案。
- [x] 6.5 `web-client/src/views/host/detail.vue`：删除「注入 Shellcode」按钮、旧弹窗、`inject*`/`process*` 状态与方法及相关 import；新增「进程浏览器」按钮与 `<process-browser-dialog ref="procDialog" :host="host" @success="onProcessAction" />`；`onProcessAction` 800ms 后刷新日志。验证：`npm run build` 通过，页面无旧引用，注入与终止后任务日志自动刷新。
- [ ] 6.6 响应式验证：`< 992px` 与 `< 1280px` 下表格列按断点收起、无表头/单元格错位；移动端弹窗全屏可用。验证：浏览器 devtools 切换视口手工检查。

## 7. 文档与规格

- [x] 7.1 `docs/rpc-spec.md`：任务表增加 `0xAA`；0xA2 v2 快照 schema、caps、旧格式与双写；`HostInfoMsg.process_json/process_at`；`/c2/getproc` 响应扩展；`/c2/killproc` 与门禁；兼容/升级顺序。验证：与 proto、实现逐项对照，无旧描述冲突。
- [x] 7.2 `CLAUDE.md`：任务表、caps、主机详情模块、审计动作、进程浏览器；从「未迁移旧页面」移除「进程管理/伪造」。验证：`grep` 检查旧描述已更新。
- [x] 7.3 `docs/deployment.md`：增加旧后门精简列、终止不可用、刷新超时、离线缓存与发布顺序的排查条目。验证：按文档执行一次升级/回滚演练。
- [x] 7.4 运行 `openspec validate --all`，确认本变更 delta 合法。验证：命令退出码为 0（既有警告除外）。

## 8. 验证与收尾

- [x] 8.1 `go build ./...` 与 `go test ./pkg/processlist/... ./pkg/model/... ./internal/httpworker/... ./internal/master/api/...` 全绿。验证：命令输出无失败。
- [x] 8.2 四棵模板树交叉编译通过（见 5.1/5.4/5.5/5.6）。验证：四条 `go build -mod=vendor` 命令均成功。
- [x] 8.3 `cd web-client && npm test && npm run build` 通过。验证：测试与构建输出无失败。
- [ ] 8.4 手工 E2E：新 Windows 后门上线 → 打开进程浏览器 → 校验完整字段/搜索/排序/刷新 → 注入无害进程 → 终止无害进程 → 检查任务日志与 `proc_kill` 审计。验证：逐项符合预期。
- [ ] 8.5 降级 E2E：旧后门（精简列、无终止）、Linux 后门（架构/会话为 `-`、注入隐藏、终止可用）、离线主机（缓存只读）、旧 worker + 新后门（raw JSON 识别）、新 worker + 旧 master/前端（旧格式仍显示）。验证：逐项符合预期且后门继续心跳。
- [ ] 8.6 实施完成、tasks 全部勾选后按项目流程归档变更。

## Workflow follow-up

- 评审通过后运行 `/opsx:apply "add-process-browser"` 实施本清单。
- 实施完成、tasks 全部勾选并完成手工 E2E 后，按项目流程归档变更。
