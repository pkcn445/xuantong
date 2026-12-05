# Design

## Context

本次变更同时动三条链路，后门模板（Windows 两棵树）、master 编排与控制台/前端入口。

现状（`internal/httpworker/builder/beacons/http/Windows/core/process.go`）：

- `getParentProcessPath(pid)` 用 `CreateToolhelp32Snapshot` + `Process32First/Next` 遍历，返回 `pe32.ExeFile`，即目标进程的**映像基名**（函数名有误导）。
- `createChildProcess(executablePath)` 用 `CreateProcessW` + `SW_HIDE` + `CREATE_NEW_CONSOLE` 起新进程。
- `injectShellcode(handle, shellcode)` 做 `VirtualAllocEx` → `WriteProcessMemory` → `CreateRemoteThread`，但**不检查** `CreateRemoteThread` 的返回值、**不关闭**远程线程句柄、**不释放**远程内存。
- `injectRemote(pid, shellcode)` = 取基名 → 起同名子进程 → 注入该子进程。0xB4 与 0xA3 都走它。
- 0xA3（`FakeProcess`）经 WebSocket RAPI[0] 以常驻 key `windows` 拉载荷（旧架构：无一次性 token、无摘要校验、无对象级授权）。
- 0xB4（`InjectShellcode`）已经是现行架构：五段内容 → `HttpPullToMemory`（RAPI[3] check/work/end）→ sha256 校验 → `injectRemote`。

master 侧（`internal/master/api/inject.go`）：定位监听器 → `model.LatestPayloadArtifact(owner, "windows")` → 解析文件节点 `meta_json` 的 `routes[IdxHTTPPull]` → `GrantTransfer(PULL, shellcode 桶, objectKey)` → 拼五段内容下发 0xB4。PID 只做 `Atoi`，**没有** 0xAA 那样的自身/系统 PID/快照校验。

后门身份：`beacon_id = SHA256(BeaconSalt|hostname|username|GOOS|GOARCH|MACs)[:16]`，`BeaconSalt` 由 `localcfg.EnsureBeaconSalt()` 写在监听器配置里，编译期写入所有产物 → 同一监听器的所有载荷在同一台机器上算出同一个 `beacon_id`。监听器 `PromoteSession` 在已有活跃会话时拒绝提升 pending → 注入实例永远拿不到任务。

## Goals / Non-Goals

**Goals:**

- 0xB4 真正注入到操作员指定的 PID 进程：打开目标进程句柄、写入远程内存、在目标进程内起线程；失败回报具体 Win32 错误码。
- 旧 0xA3 语义独立成「进程克隆」功能：克隆以目标 PID 的映像为模板的新进程并注入载荷。
- 克隆与注入走**同一套现行架构**：产物台账 → 一次性 PULL token → RAPI[3] 分段拉取 → sha256 校验；不再有常驻 key 旁路。
- 注入/克隆出的实例具备独立 `beacon_id`，能作为独立主机上线并接受任务。
- 能力门禁 fail-closed：克隆要求 `proc_clone_v1`，旧后门明确报错而非收到永久 pending 的任务。
- 凭证不外泄：路由、token、摘要不进任务摘要、执行日志、MCP 审批记录与调用统计。
- 注入的 PID 校验与终止进程（0xAA）口径对齐。

**Non-Goals:**

- 不做进程 hollowing / 映像替换（`NtUnmapViewOfSection` + 重写 PEB），不改变目标进程主映像。
- 不做提权：目标进程受保护、跨会话或更高完整性级别时 `OpenProcess` 会失败，按错误码如实回报，不尝试绕过。
- 不做 Linux 侧注入或克隆；两棵 Linux 树继续回报「不支持该功能」。
- 不做克隆进程的生命周期托管（不记录克隆出的 PID、不提供回收/清理入口）。
- 不做注入后远程线程的退出码回收与结果回传（保持现有「下发即回报」的粗粒度模型）。
- 不调整 `payload_bind` 的 loose/strict 策略语义，不新增绑定表字段。
- 不重排任务类型码空间，不新增 proto 字段，不改控制面 API[6] 与数据面 RAPI[7] 下标。
- 不改两棵 Linux 树与 C stager 模板的行为。
- 不为 0xA3 提供旧内容格式回落路径（回落会绕过一次性 token 与摘要校验）。

## Decisions

### D1 0xB4 用 `OpenProcess` 打开目标 PID 进程

新函数 `injectIntoProcess(pid uint32, shellcode []byte) error`：`windows.OpenProcess(PROCESS_CREATE_THREAD|PROCESS_QUERY_INFORMATION|PROCESS_VM_OPERATION|PROCESS_VM_WRITE|PROCESS_VM_READ, false, pid)` → `injectShellcode(handle, shellcode)` → `windows.CloseHandle(handle)`。`VirtualAllocEx`/`CreateRemoteThread`/`CloseHandle` 走既有 k00XX 动态绑定（k0037/k0039/k0040），`OpenProcess`/`WriteProcessMemory` 走树内已 vendor 的 `golang.org/x/sys/windows`。

备选「用 `CreateToolhelp32Snapshot` 拿不到句柄」不可行（快照只有信息没有句柄）；备选「`NtOpenProcess`」会引入未公开 API 且 vendor 里没有。

`PROCESS_VM_READ` 一并申请：部分目标（如某些沙箱内进程）会拒绝过宽的权限组合，缺失时无法读取也不影响写入，但保持与后续读回/调试扩展一致。

### D2 `injectShellcode` 改造成本函数并检查 `CreateRemoteThread`

原实现忽略 `CreateRemoteThread` 的返回值——注入失败时后门仍回报「注入成功」，这是当前实现最严重的可观测性缺陷。改为：返回 `error`，检查远程线程创建结果，失败时回报 Win32 错误码；成功后 `CloseHandle` 远程线程句柄（否则目标进程里会泄漏句柄）；远程内存暂不释放（立即释放会导致远程线程尚未取到代码就崩溃，是典型的竞态），代价是目标进程残留一段 RWX 内存——在红队场景中可接受，且比崩溃安全。

### D3 进程克隆复用 0xA3 任务类型码，内容格式与 0xB4 同构

不新增任务类型码（0xA3 已被占用且语义正好可以复用），但**内容格式破坏性变更**为五段 `数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`。第 4 段 PID 在克隆语义下表示「取该 PID 的映像作为克隆模板」，在注入语义下表示「注入目标进程」。

不保留旧格式（纯 PID）回落：旧路径绕过一次性 token、对象级授权与 sha256 校验，回落即等于保留一个无授权的载荷投放通道。代价是 master 与后门必须同版本升级——这是可接受的，因为二者本就在同一次发布中更新。

### D4 克隆按现行架构实现，删除旧 WS 常驻 key 路径

`CloneProcess(newkey, task_time, task_content)` 解析五段 → `HttpPullToMemory(server, route, token, wantSha, 64MB)` → sha256 校验 → `cloneProcess(pid, shellcode)`。`cloneProcess` 取目标映像路径 → `CreateProcessW` 起同名新进程 → `injectShellcode` 注入该新进程。

删除 `FakeProcess` 与 `GetRemoteShellCode`（旧 WS RAPI[0] 常驻 key 路径）。`windows` 常驻 key 本身仍由 stager 链路使用（`/api/v1/getcode` 与 RAPI[5] 分段拉取），不受影响。

### D5 shellcode 产物使用构建级独立 BeaconSalt

`ShellcodeWindows()` / `ShellcodeStager()` 在每次构建时生成 16 字节随机 salt，写入 `conf.go` 的 `BEACON_SALT`，不再使用监听器级 `b.BeaconSalt`。实现方式是复制 builder 值（`b2 := *b; b2.BeaconSalt = salt`）后再写配置，避免污染 worker 级配置。

备选「沿用 worker 级 salt + 让 master 端在 payload 绑定表里区分实例」不可行：`beacon_id` 由后端本地算出，master 无法在握手前区分两个同 salt 的实例。

备选「克隆/注入专用 salt 池」比「每次构建随机」复杂且无收益：每次构建随机已经保证产物之间身份互不相同。

监听器级 BeaconSalt 与常规 trojan 产物身份不变（`EnsureBeaconSalt` 逻辑不动）。

**已知副作用**：`beacon_id` 变化 → 用 stager 部署的主机在重新生成 `windows` 产物后以新身份上线（旧会话到期下线，主机列表出现新条目）。这是「注入实例必须能独立上线」这一目标的必然代价。

### D6 新增 `proc_clone_v1` 能力标识，克隆 fail-closed

两棵 Windows 树的 `caps` 串改为 `proc_inject_v1,proc_clone_v1,proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1`。master 只向 `caps` 含 `proc_clone_v1` 的主机下发 0xA3。

不保留无 `proc_clone_v1` 时的旧 0xA3 兼容路径——旧路径既无授权也无摘要校验。

### D7 克隆目标映像用 `QueryFullProcessImageName` 取完整路径

`targetImagePath(pid)`：`OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` + `windows.QueryFullProcessImageName(handle, 0, &buf, &size)` → 完整路径（如 `C:\Program Files\App\foo.exe`）。取不到时回落基名。

这一步消除 binary planting：传完整绝对路径时 `CreateProcessW` 不再走默认搜索顺序，不会命中后门目录或 CWD 中的同名文件。也解决非系统程序解析失败（`C:\Program Files\...` 在默认搜索顺序里根本找不到）。

`PROCESS_QUERY_LIMITED_INFORMATION`（0x1000）是查询类最小权限，Windows Vista 起可用，跨会话可查。

### D8 master 侧注入与克隆共用同一编排骨架

抽出 `resolveShellcodeTransfer(ctx, hostID)` → `(beaconAddr, pullRoute, token, sha256, error)`：定位监听器 → 取最新 `windows` 产物台账 → 解析文件节点 `meta_json` 的 `routes[IdxHTTPPull]` → `GrantTransfer(PULL, shellcode 桶, objectKey)`。0xB4 与 0xA3 共用，差别只在目标语义与 caps 门禁。

`GrantTransfer` 仍然逐次铸造（不复用），因此每次注入/克隆都是一次性凭证，符合现行授权模型。

### D9 0xB4 补齐 PID 校验，与 0xAA 对齐

对齐 `internal/master/api/process.go` 的 0xAA 校验：PID 必须为正整数；不等于后门自身 PID；Windows 拒绝 0 与 4；最近快照非空时 PID MUST 存在于快照中（防止操作员对着过期 PID 操作）。

克隆的 PID 同样校验（它决定克隆模板的映像）。克隆不注入到该进程，故不涉及「注入到自身」的危害，但目标不存在同样要早失败。

### D10 权限从 `host:op` 收紧到 `host:danger`，并新增独立路由

`/c2/fakeproc` 保留为兼容别名但转发到克隆编排，权限点提为 `host:danger`；新增 `POST /api/v1/c2/clone` 同样要求 `host:danger`。理由：克隆与注入都会向目标机投放并执行载荷，属危险操作档，与注入（已是 `host:danger`）一致。

存量 `operator` 角色（各模块 view+op）会失去该入口——这是有意为之的权限收紧。

### D11 MCP 工具 `host.proc.fake` 更名为 `host.clone`

工具 ID 变更会让既有 AI 客户端调用失败，但保留旧 ID 会让「伪造进程」这个已被重定义的语义继续暴露给 AI。改名后语义自洽：`host.clone`（标题「克隆主机进程」，风险档 `dangerous`，权限点 `host:danger`）。`host.inject` 描述更新为「注入到指定 PID 进程内」，风险档维持 `dangerous`。

`pkg/workersdk/capability.go` 的五类节点内置缺省清单同步更新，保证 MCP 工具面与节点能力声明一致。

### D12 0xA3 内容脱敏与审计

0xA3 的内容从单段 PID 变为五段（含路由与一次性 token），必须纳入 `redactTaskContent`：0xA3 摘要改为「进程克隆 + PID」，与 0xB4 的「注入 Shellcode + PID」对齐。执行日志新增 `clone_process` 动作，只记主机与 PID。

## Risks / Trade-offs

- [0xA3 破坏性升级] → master 与后门必须同版本发布；不提供旧格式回落，避免绕过一次性 token 与摘要校验。
- [重新生成产物 = 换身份] → 操作员需要重新添加主机或接受主机列表出现新条目；在文档与前端产物历史处提示。
- [注入到受保护进程失败] → `OpenProcess` 返回具体错误码（如 5 拒绝访问、87 参数无效），后端如实回报，不再笼统报成功；这是把隐藏的失败暴露出来，属于预期收益。
- [远程内存不释放] → 目标进程残留 RWX 内存；立即释放会与远程线程取码竞态导致崩溃，权衡后选择保留。
- [克隆产生新进程条目] → 进程列表里会多出一个同名进程，操作员可据此确认克隆生效；界面文案与注入明确区分。
- [克隆目标路径取不到] → 权限不足时回落基名，可能再次触发解析歧义；回落只用于极端受限环境，主路径是完整路径。
- [权限收紧影响存量账号] → `operator` 角色失去克隆入口；若既有流程依赖它，需要管理员在角色管理页勾选 `host:danger`。
- [MCP 工具 ID 变更] → AI 客户端需更新工具名；不保留旧 ID 别名，避免语义混淆。
- [Windows 侧无法本机验证] → 真注入、克隆与注入实例独立上线需在 Windows 环境补验（见 tasks.md 的未执行项）。

## Migration Plan

1. 先升级 http_bind_worker（后门模板 + 独立 BeaconSalt），再升级 master（编排/权限/MCP），最后升级前端；重新生成全部 `windows` 产物并重新部署后门。
2. 旧后门（无 `proc_clone_v1`）在克隆请求时得到明确错误，注入与终止等既有能力不受影响。
3. 旧 master + 新后门：0xA3 会因内容格式不符被新后门判为参数错误并回报失败；0xB4 仍可用。
4. 回滚：本变更无数据库结构变更、无 proto 字段变更；回滚代码即回到旧语义（但已重新生成的产物会带独立 salt，主机身份已变，回滚不会自动改回）。

## Open Questions

- 是否需要在进程浏览器里区分「注入」与「克隆」对进程列表的影响提示（当前只靠文案区分，未做专门提示）。不影响规格与任务拆分。
- 是否需要为克隆出的进程提供单独的备注/标签以便操作员追踪。当前不提供。
