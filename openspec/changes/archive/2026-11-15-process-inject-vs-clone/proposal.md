# Proposal

## Why

当前的 0xB4「注入 Shellcode」并不注入到操作员指定的 PID 进程。

后门侧 `internal/httpworker/builder/beacons/http/Windows/core/process.go` 的 `injectRemote(pid, shellcode)` 从不打开目标进程句柄：它取目标进程在 `Process32First/Next` 快照里的 `ExeFile` **基名**，再用 `CreateProcessW` 起一个**同名子进程**（`SW_HIDE` + `CREATE_NEW_CONSOLE`），把载荷注入这个新起的子进程。操作员在界面上选的 PID 只被当成「取名字的来源」，原进程既没被打开，也没被写入任何内存。

由此产生三个必须解决的问题：

1. **语义与界面不符**。前端确认框写「确认向 PID 1234（foo.exe）注入 Shellcode？」，实际载荷落在一个新起的同名进程里。操作员看到的与发生的不是一回事，无法据此判断注入是否打到了目标。
2. **基名解析不可靠且存在植入风险**。`ProcessEntry32.ExeFile` 只有基名，`CreateProcessW` 传裸名按默认搜索顺序解析（调用方 exe 目录 → System32 → Windows → CWD → PATH）：目标在 `C:\Program Files\App\` 时往往解析不到；反过来若后门 exe 目录或工作目录里存在同名文件，被执行的将是那个文件而不是目标映像。
3. **注入出来的实例是死的**。注入的载荷是平台自己的 Windows 后门，其 `beacon_id = SHA256(BeaconSalt|主机名|用户名|OS/ARCH|MAC)`，而 `BeaconSalt` 是 http_bind_worker 的**配置级**值（`internal/httpworker/localcfg/localcfg.go`），编译进该监听器的**所有**载荷。被注入的实例与运行中的后门算出同一个 `beacon_id`，监听器的 `PromoteSession` 发现已有活跃会话后拒绝提升，pending 永远不被提升——注入实例拿不到任务、不会作为主机上线。

同时，旧的 0xA3「伪造进程」走的是**上一代架构**：经 WebSocket RAPI[0] 以**常驻 key** `windows` 拉取载荷（无一次性 token、无摘要校验、无对象级授权），且注入的是新起的同名进程。它与现行架构（产物台账 + `GrantTransfer` 一次性 token + sha256 校验 + HTTP 分段拉取）已经脱节。

不做此变更，操作员无法把载荷送进指定进程；注入实例无法独立上线成为可操作的主机；0xA3 继续以旧格式与旧授权模型运行。

## What Changes

- **0xB4 注入语义改为「注入到指定 PID 进程」**：后门 MUST 用 `OpenProcess(PROCESS_CREATE_THREAD|PROCESS_QUERY_INFORMATION|PROCESS_VM_OPERATION|PROCESS_VM_WRITE|PROCESS_VM_READ)` 打开第 4 段指定的 PID，在该进程内 `VirtualAllocEx` + `WriteProcessMemory` + `CreateRemoteThread` 执行载荷；`CreateRemoteThread` 的返回值 MUST 被检查，远程线程句柄 MUST 关闭，失败 MUST 回报具体 Win32 错误码而不得笼统报成功。任务内容格式、产物解析、数据面授权与摘要校验保持不变。
- **新增「进程克隆」功能，复用 0xA3 任务类型码**：0xA3 的语义由「伪造进程」改为「以目标 PID 的映像为模板克隆出新进程并向其注入载荷」，内容格式与 0xB4 同构（`数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`）。克隆 MUST 按现行架构实现——经产物台账解析最新 `windows` 产物、`GrantTransfer` 铸发一次性 PULL token、经 RAPI[3] 的 check/work/end 分段拉取并按 sha256 校验——**不再**使用旧的 WebSocket 常驻 key 路径。
- **克隆目标映像用完整路径解析**：后门 MUST 用 `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` + `QueryFullProcessImageName` 取目标映像的**完整路径**后再 `CreateProcessW`，消除 binary planting 与非系统程序解析失败；取不到完整路径时 MAY 回落基名。
- **shellcode 产物使用构建级独立 BeaconSalt**：每次生成 `windows` / `stager` 产物时 MUST 为本次构建生成独立的 16 字节随机 BeaconSalt 写入后门配置，不再复用监听器级 `BeaconSalt`。这样每份 shellcode 产物有独立 `beacon_id`，被注入/克隆出的实例可作为独立主机上线并接受任务。监听器级 BeaconSalt 与常规 trojan 产物的身份不变。
- **后门能力上报新增 `proc_clone_v1`**：两棵 Windows 模板树的 `caps` 串追加 `proc_clone_v1`；master MUST 只向 `caps` 含 `proc_clone_v1` 的主机下发 0xA3，未上报该能力的旧后门 MUST 得到明确错误并提示重新生成后门（fail-closed，不保留旧格式回落路径）。
- **master 侧编排**：注入与克隆共用同一套产物解析与数据面授权骨架（定位监听器 → 取最新 `windows` 产物台账 → 解析文件节点 `meta_json` 的 HTTP 拉取路由 → 申请绑定 `shellcode` 对象的 PULL 凭证）。0xB4 补齐 PID 校验（正整数、非后门自身 PID、Windows 0/4、须在最近进程快照中），与 0xAA 终止进程口径对齐。新增克隆接口 `POST /api/v1/c2/clone`。
- **权限收紧**：`/api/v1/c2/fakeproc` 由 `host:op` 提为 `host:danger` 并转发到克隆编排；新增的 `/api/v1/c2/clone` 同样要求 `host:danger`。理由是该操作会向目标机投放并执行载荷。
- **审计与脱敏**：新增执行日志动作 `clone_process`；0xA3 的任务内容与摘要 MUST 脱敏为「进程克隆 + PID」，数据面地址、HTTP 拉取路由、一次性 token 与载荷摘要 MUST NOT 出现在任务摘要、执行日志与 MCP 审批记录中。
- **MCP 工具面**：工具 `host.proc.fake` 更名为 `host.clone`（标题「克隆主机进程」，风险档 `dangerous`，权限点 `host:danger`）；`host.inject` 的描述改为「注入到指定 PID 进程内」。
- **前端**：进程浏览器操作列新增「克隆」动作（门禁：Windows + amd64 + `caps` 含 `proc_clone_v1`）；注入确认文案改为「注入到 PID x（foo.exe）进程内」，克隆确认文案为「以 PID x 的映像克隆新进程并注入」，两者区分。
- **文档**：更新 `docs/rpc-spec.md` 的 0xA3 段（改写为进程克隆的五段格式与 RAPI[3] 拉取语义）、0xB4 段（改写为注入到目标 PID 进程）、caps 段（补 `proc_clone_v1`）与 shellcode 产物独立 BeaconSalt 说明；更新 `CLAUDE.md` 的任务类型表与产物台账说明。

## Capabilities

### New Capabilities

无。本次变更不引入新的能力规格，只扩展既有能力的契约。

### Modified Capabilities

- `beacon-protocol`: 「主机操作类任务的内容格式」把 0xA3 从「进程 PID（兼容路径）」改为五段克隆格式；「注入任务 0xB4」改为注入到第 4 段指定 PID 进程；「植入端任务能力上报」新增 `proc_clone_v1` 与 0xA3 的能力门禁；新增「进程克隆任务 0xA3」要求（内容格式、拉取与校验、克隆语义、平台降级）。
- `process-injection`: 「进程注入按监听器与产物解析数据面」明确注入与克隆共用同一产物解析与授权骨架；「进程注入的能力门禁与旧后门降级」移除 0xA3 兼容路径并补齐 0xB4 的 PID 校验；「进程注入的执行日志脱敏」扩展到 0xA3；新增「进程克隆的能力门禁与产物解析」。
- `process-browser`: 「进程注入入口并入进程浏览器」扩展为注入与克隆两个行内动作，各自的门禁与接口。
- `console-webui`: 「进程浏览器提供注入与终止入口」新增克隆动作与文案区分；「任务日志隐藏分段投递令牌」把 0xA3 纳入脱敏范围。
- `role-permission`: 「控制台按权限点渲染导航与操作入口」把克隆进程列入按 `host:danger` 隐藏的危险操作入口。
- `mcp-service`: 「MCP 暴露受控主机与节点生命周期全量操作」把 `host.proc.fake` 更名为 `host.clone` 并调整风险档与权限点。
- `trojan-builder`: 新增「shellcode 产物使用构建级独立 BeaconSalt」，并明确该 salt 与监听器级 BeaconSalt 的分工。

## Impact

- **协议面**：`pkg/proto/*.proto` **不变**——任务类型码分配、控制面 API[6]、数据面 RAPI[7] 下标、token 传输位置与桶权限均未改动；`proc_clone_v1` 只是既有 `caps` 字符串中的能力标识，不涉及 proto 字段。0xA3 的**内容格式**为破坏性变更（见下）。
- **后门模板与 Beacons 源码同步**：改动落在两棵 Windows 树（`internal/httpworker/builder/beacons/http/Windows/core/{process.go,send.go}` 与 `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/` 的同名文件），两棵树的 `core/process.go` MUST 保持逐字节一致；`core/fileopt.go` 不改动（复用既有 `HttpPullToMemory`）。两棵 Linux 树与 C stager 模板不改行为（0xA3/0xB4 继续回报「不支持该功能」）。
- **进程**：master（`internal/master/api/inject.go`、`cmd.go`、`tasksummary.go`、`console.go`、`mcp_tools_host.go`、`pkg/model/audit.go`）、http_bind_worker（`internal/httpworker/builder/shellcode.go`、`builder.go`）、前端（`web-client/src/api/hosts.js`、`web-client/src/components/ProcessBrowserDialog.vue`）、`pkg/workersdk/capability.go`（MCP 工具目录）。
- **兼容性（破坏性）**：0xA3 内容格式由单段 PID 变为五段。旧 master 下发的纯 PID 会被新后门判为参数错误并回报失败；要求 master 与后门同版本升级。**不保留旧格式回落**——回落会绕过一次性 token 与 sha256 校验，破坏现行授权与完整性模型。
- **兼容性（身份）**：shellcode 产物每次生成使用新 BeaconSalt，`beacon_id` 随之变化。用 stager 部署的主机在重新生成 `windows` 产物后会以新身份上线（旧会话到期下线，主机列表出现新条目）。
- **兼容性（绑定）**：同一产物注入到第二台机器时，`payload_bind=strict` 会因 payload_salt 已绑定别的 `beacon_id` 而拒绝；默认 `loose` 不受影响。
- **权限收紧**：`/c2/fakeproc` 由 `host:op` 提到 `host:danger`，存量 `operator` 账号失去该入口。
- **MCP 工具 ID 变更**：`host.proc.fake` → `host.clone`，AI 客户端需同步更新工具名。
- **可观测性差异**：注入不新增进程条目（载荷在目标 PID 进程内运行），克隆会新增一个同名进程条目；两者在进程列表上的表现不同，界面文案必须区分。
- **范围外**：见 design.md 的 Non-Goals（Linux 注入/克隆、进程 hollowing、提权、克隆进程托管、payload_bind 策略调整、任务类型码重排）。
