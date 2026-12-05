# Tasks

## 1. 后门模板：真实注入与进程克隆（两棵 Windows 树）

- [x] 1.1 `internal/httpworker/builder/beacons/http/Windows/core/process.go`：把 `injectShellcode(handle, shellcode)` 改造成本函数——检查 `CreateRemoteThread`（k0039）返回值，失败返回 Win32 错误码；成功后 `CloseHandle`（k0040）远程线程句柄；远程内存保持不释放（避免与远程线程取码竞态）。验证：树内单测覆盖「远程线程创建失败 → 返回错误码」。
- [x] 1.2 同文件新增 `injectIntoProcess(pid uint32, shellcode []byte) error`：`windows.OpenProcess(PROCESS_CREATE_THREAD|PROCESS_QUERY_INFORMATION|PROCESS_VM_OPERATION|PROCESS_VM_WRITE|PROCESS_VM_READ, false, pid)` → 调 1.1 的 `injectShellcode` → `windows.CloseHandle`；`OpenProcess` 失败时返回具体错误码。验证：`OpenProcess` 失败路径单测。
- [x] 1.3 同文件新增 `targetImagePath(pid uint32) (string, error)`：`OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` + `windows.QueryFullProcessImageName` 取完整路径；取不到时返回错误由调用方回落基名。验证：单测覆盖缓冲区不足时的长度重取。
- [x] 1.4 同文件：`getParentProcessPath` 改名 `targetImageName`（只取基名，函数名去掉误导）；`injectRemote` 改名 `cloneProcess`，改用 `targetImagePath` 的完整路径调用 `CreateProcessW`，取不到完整路径时回落基名。验证：代码走查确认 `cloneProcess` 不再把裸基名直接交给 `CreateProcessW`（除非回落分支）。
- [x] 1.5 同文件：`InjectShellcode`（0xB4）改为拉取校验后调 `injectIntoProcess`；新增 `CloneProcess`（0xA3）解析五段内容 → `HttpPullToMemory` → sha256 校验 → `cloneProcess`；删除旧 `FakeProcess` 与 `GetRemoteShellCode`（WS 常驻 key 路径）。失败回报只描述原因，不含 token/路由/sha256。验证：树内单测覆盖五段解析错误与摘要不匹配。
- [x] 1.6 `internal/httpworker/builder/beacons/http/Windows/core/send.go`：`caps` 串改为 `proc_inject_v1,proc_clone_v1,proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1`；`0xA3` 分支改调 `go CloneProcess(newkey, task_time, task_content)`，`0xB4` 分支保持 `go InjectShellcode(...)`。验证：树内单测断言 caps 串与分支分派。
- [x] 1.7 把 1.1–1.6 的改动逐字节同步到 `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/`（`process.go`、`send.go` 逐字节一致）。验证：`beacon_parity_test.go` 的 `TestProcInjectTemplatesStayInSync` 通过。
- [x] 1.8 两棵 Linux 树：`0xA3` 与 `0xB4` 继续回报「Linux暂不支持该功能！」，行为不变。验证：Linux 树 `core/send.go` diff 为空；树内单测断言两条分支的降级文案。
- [x] 1.9 两棵 Windows 树 `GOOS=windows go build -mod=vendor ./...` 通过；树内单测通过。验证：`go test` 输出全绿。

> 实施偏差（1.1–1.9）：Beacons 模板树是独立 module、没有测试基建，1.1–1.5 的「树内单测」改由
> `beacon_parity_test.go` 的逐字节一致性 + 关键符号/错误分支断言 + 两棵 Windows 树交叉编译通过来守护；
> Win32 调用失败路径只能在 Windows 上实测（见第 8 节）。

## 2. 产物构建：shellcode 使用独立 BeaconSalt

- [x] 2.1 `internal/httpworker/builder/shellcode.go`：`ShellcodeWindows()` 在本次构建生成 16 字节随机 BeaconSalt，写入 `conf.go` 的 `BEACON_SALT`；不再使用监听器级 `b.BeaconSalt`。实现用 builder 值副本（`b2 := *b; b2.BeaconSalt = salt`），不得污染 worker 级配置。验证：`internal/httpworker/localcfg` 的 `EnsureBeaconSalt` 逻辑未改；`b.BeaconSalt` 在生成后保持原值。
- [x] 2.2 新增 `internal/httpworker/builder/shellcode_salt_test.go`：同一 worker 连续两次生成 `windows` 产物 → 两次 BeaconSalt 不同且均非空；产物 `conf.go` 中的 `BEACON_SALT` 等于本次生成值；生成后 worker 级 `BeaconSalt` 未被改写。验证：`go test ./internal/httpworker/builder/ -run Salt` 通过。
- [x] 2.3 确认常规 trojan 产物（`GeneratePayload` 的 `trojan`）仍使用监听器级 BeaconSalt，身份不变。验证：代码走查 `genConfigHTTP` 的调用点；产物台账登记不变。

> 实施偏差（2.1）：`stager` 是 C 加载器（`ShellCode/C/shellcode.c`），**没有后门配置**、不做控制面握手，
> 按常驻 key 拉取 `windows` 载荷；因此它不铸自己的 BeaconSalt，其部署实例的身份**继承自那份
> `windows` 载荷**。`trojan-builder` 的 delta 已按此修订（新增「stager 继承 windows 载荷身份」场景）。

## 3. master 编排：注入、克隆与共用骨架

- [x] 3.1 `internal/master/api/inject.go`：抽出 `resolveShellcodeTransfer(ctx, hostID)` → `(beaconAddr, pullRoute, token, sha256, error)`，完成「定位监听器 → 取最新 `windows` 产物台账 → 解析文件节点 `meta_json` 的 `routes[IdxHTTPPull]` → `GrantTransfer(PULL, shellcode 桶, objectKey)`」；注入与克隆共用。验证：单测覆盖产物缺失、摘要为空、文件节点不可达三种失败。
- [x] 3.2 同文件：`InjectShellcode`（0xB4）改为注入到指定 PID 进程；补齐 PID 校验（正整数、非后门自身 PID、Windows 0/4、最近快照非空时 PID 必须在快照中），与 `internal/master/api/process.go` 的 0xAA 口径一致。验证：单测覆盖每个拒绝分支。
- [x] 3.3 同文件：新增 `CloneProcess` handler（0xA3）：caps 门禁 `proc_clone_v1`；内容格式与 0xB4 同构（五段），第 4 段 PID 为克隆模板来源；PID 校验同 3.2。验证：单测覆盖「旧后门无 `proc_clone_v1` → 明确错误」「无产物 → 明确错误」。
- [x] 3.4 `internal/master/console.go`：新增 `permPost(c2, "/clone", api.PermHostDanger, h, h.CloneProcess)`；`/c2/fakeproc` 保留为兼容别名并转发到克隆编排，权限点由 `PermHostOp` 提为 `PermHostDanger`。验证：`AuditPermRoutes` 启动自检通过；回归测试 `internal/master/console_auth_test.go` 通过。
- [x] 3.5 `internal/master/api/cmd.go`：`redactTaskContent` 新增 0xA3 分支（内容已变为五段含凭证），脱敏为「进程克隆 + PID」；旧 `FakeProcess` handler 改为转发克隆编排。验证：单测断言 0xA3 内容回显不含路由、token、sha256。
- [x] 3.6 `internal/master/api/tasksummary.go`：0xA3 摘要由「伪造进程」改为「进程克隆」，并只带 PID。验证：单测断言摘要文本。
- [x] 3.7 `pkg/model/audit.go` + `internal/master/api/audit.go`：新增 `AuditActionCloneProcess = "clone_process"`（标签「克隆进程」），`/c2/clone` 与 0xA3 只记主机与 PID。验证：单测断言审计记录不含 token/路由/摘要。
- [x] 3.8 `internal/master/api/inject_test.go` 扩展：注入成功、注入 PID 校验各拒绝分支、克隆成功、旧后门缺 `proc_clone_v1`、Linux 主机拒绝、主机离线的用例。验证：`go test ./internal/master/api/ -run Inject` 全绿。

## 4. MCP 工具面

- [x] 4.1 `internal/master/api/mcp_tools_host.go`：`host.proc.fake` 更名为 `host.clone`（标题「克隆主机进程」，`RiskDangerous`，`PermHostDanger`，描述为进程克隆语义）；`host.inject` 描述改为「注入到指定 PID 进程内」。验证：MCP 快照测试通过。
- [x] 4.2 `pkg/workersdk/capability.go`：五类节点内置缺省清单中的 `host.proc.fake` 同步更名为 `host.clone` 并对齐风险档/权限点。验证：`internal/master/api` 的 MCP 工具面测试通过；`tools/list` 中不再出现 `host.proc.fake`。
- [x] 4.3 确认 MCP 审批参数摘要与调用统计不含 0xA3 的路由、token 与摘要。验证：单测断言审批记录参数脱敏。

## 5. 前端

- [x] 5.1 `web-client/src/api/hosts.js`：新增 `cloneProcess(id, pid)` → `POST /c2/clone {id, pid: String(pid)}`。验证：`npm run build` 通过。
- [x] 5.2 `web-client/src/components/ProcessBrowserDialog.vue`：操作列新增「克隆」按钮；`canClone` 门禁 = Windows + amd64 + `caps` 含 `proc_clone_v1`；克隆确认文案为「将以 PID x（name）的映像克隆新进程并注入，确认？」，注入确认文案改为「确认向 PID x（name）进程内注入 Shellcode？」；两者的 `gateText` 分别说明各自缺失的原因。验证：无头浏览器 DOM 断言——两个按钮都出现、文案不同、缺 `proc_clone_v1` 时克隆置灰且给出原因。
- [x] 5.3 注入/克隆成功下发后刷新主机任务日志；0xA3 任务摘要显示「进程克隆 + PID」且不含路由/token/摘要。验证：DOM 断言任务日志行文本。

> 实施偏差（5.3）：DOM 断言覆盖的是**组件行为**（三按钮、两套门禁文案、两套确认框文案）；
> 0xA3 任务摘要与 `task_content` 脱敏在 master 侧生成，本机 Linux 环境无法产生真实 0xA3 任务，
> 改由 `internal/master/api` 的 `TestTaskSummaryRedactsSecrets` 与 `TestRedactTaskContent` 断言。

## 6. 文档与规格同步

- [x] 6.1 `docs/rpc-spec.md`：0xA3 段改写为进程克隆（五段格式、RAPI[3] 拉取、sha256 校验、克隆语义）；0xB4 段改写为注入到目标 PID 进程；caps 段补 `proc_clone_v1` 与 0xA3 的门禁；补 shellcode 产物独立 BeaconSalt 说明。验证：与 `openspec/specs/beacon-protocol/spec.md` 逐条对照无冲突。
- [x] 6.2 `CLAUDE.md`：任务类型表 0xA3 行改为「进程克隆」、0xB4 行改为「注入到指定 PID 进程」、caps 说明补 `proc_clone_v1`、产物台账段补独立 BeaconSalt 语义。验证：`grep` 无「伪造进程」等旧描述残留。
- [x] 6.3 `openspec/specs/*` 归档合并：`/opsx:archive` 时把本变更的 delta 合并进 `openspec/specs/`，成为新的事实来源。验证：`openspec validate --all` 通过（既有 spec 的超长 requirement 为历史基线）。**已执行**：Windows 侧 8.1–8.3 补验通过后归档（2026-11-15），`openspec validate --all` 31/31 通过。

> 另同步：`docs/mcp-tools.md` 的工具映射表（`/c2/fakeproc` → `/c2/clone`、`host.proc.fake` → `host.clone`、
> 权限点 `host:op` → `host:danger`、风险档 `normal` → `dangerous`）。

## 7. 回归与守护

- [x] 7.1 更新 `internal/httpworker/builder/beacon_parity_test.go`：断言两棵 Windows 树 `core/process.go` 与 `core/send.go` 逐字节一致，且包含 `injectIntoProcess`、`cloneProcess`、`CloneProcess`、`proc_clone_v1`。验证：`go test ./internal/httpworker/builder/ -run ProcInject` 通过。
- [x] 7.2 全量回归：`go test ./internal/master/... ./internal/httpworker/... ./pkg/...` 全绿；`gofmt -l` 无输出；`cd web-client && npm run build` 通过。验证：命令输出。
- [x] 7.3 Linux 侧可验证项（本机为 Linux）：0xA3/0xB4 的降级回报文案、master 编排的权限/门禁分支、0xA3 脱敏与审计、shellcode 产物 salt 轮换。验证：单测与代码走查覆盖。

## 8. 端到端（Windows 侧验证）

> 2026-11-15 在 Windows x64 测试机（`DESKTOP-1AM242Q`）完成补验：测试机直连监听器
> `192.168.178.155:27001`；master/http/file 节点由本提交（54cefce）重建并部署。
> 测试机杀软先误杀载荷，关闭后重新生成；`windows` 产物与后门均按新版本重出。

- [x] 8.1 Windows E2E：重新生成 `windows` 产物 → 注入到指定 PID 进程 → 目标进程内出现新线程/内存写入。**通过**：`POST /c2/inject` 注入 PID 19280（victim.exe），0xB4 回报「已向 PID 19280 进程内注入 Shellcode」；注入实例以独立 `beacon_id` `6931ca0f…` 上线（`current_process=19280`），`host.cmd` 回显 `XT_INJECT_E2E_48578`；随后 0xA2 快照中 victim.exe 仍只有 1 个，确认注入不新增进程条目。
- [x] 8.2 Windows E2E：进程克隆 → 进程列表新增同名进程 → 克隆出的实例以独立 `beacon_id` 上线并可接受任务。**通过**：第二份 windows shellcode（独立 salt `2380190f…`）克隆 PID 19280；0xA3 回报「进程克隆成功，已向克隆进程注入 Shellcode」；快照出现第二个 victim.exe（PID 11092，PPID 22532，完整映像路径），克隆实例以独立 `beacon_id` `58b6ab…` 上线（`current_process=11092`）并成功执行 `XT_CLONE_E2E_18883`。
- [x] 8.3 Windows E2E：旧后门（无 `proc_clone_v1`）的克隆请求 → 明确错误且不下发 0xA3。**通过**：临时从 `ShellCode/Windows` 模板去掉 `proc_clone_v1` 生成载荷（salt `a879dc…`），注入 PID 1400（oldtarget2.exe）后的实例 caps 不含该位；对其调用 `/c2/clone` 返回业务码 400「该主机后门版本过旧，请重新生成后门」，该主机任务日志无 0xA3 记录，且主机仍在线可执行 `XT_OLDCAPS_E2E_46969`。模板已恢复（`send.go` sha256 `5e58ae…`）。

## Workflow follow-up

- 评审通过后运行 `/opsx:apply "process-inject-vs-clone"` 实施本清单。（已完成）
- 实施完成、tasks 逐项勾选后运行 `/opsx:archive "process-inject-vs-clone"`，把 delta 合并回 `openspec/specs/`。
  **已完成**：Windows 侧 8.1–8.3 补验通过后归档为 `2026-11-15-process-inject-vs-clone`；
  `openspec validate --all` 30/30 通过（既有超长 requirement 仅告警）。
