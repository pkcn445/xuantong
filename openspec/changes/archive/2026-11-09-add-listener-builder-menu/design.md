# Design

## Context

现状与约束见 `proposal.md` 与 `specs/`。实现前需要兼顾以下既有事实：

- 生成参数目前是 `GenerateTrojanReq` / `GenerateShellcodeReq` 的固定字段，master 的 `/c2/createtrojan` 还负责把前端的 `Windows/x64` 标签映射成 `windows/amd64`。新通用路径必须让监听器节点自己定义参数取值，master 不再做监听器相关的值映射。
- `http_bind_worker` 的编译能力已集中在 `internal/httpworker/builder`：`Builder.Beacons(Options)` 编译可执行后门，`ShellcodeWindows/ShellcodeStager/ShellcodeLinux` 生成 shellcode 与加载器；编译由 `buildMu` 串行化，控制面/数据面在每次请求内用 `WithControlPlane` / `WithDataPlane` 临时改写后还原。
- 产物落点由 master 解析后随请求传入（`fileworker` + `file_rpc_addr` + `file_meta_json`）；http_bind_worker 直接拨号 fileworker 写入，字节流不经 master。
- `payload_artifact` 是 0xB4 注入的产物台账，`inject.go` 按监听器取最新 `windows` 记录，并以 `shellcode` 桶 + 记录中的对象 key 申请 PULL 凭证。因此通用生成不能只把 Windows shellcode 写进 `trojan` 桶。
- 旧 HTTP 接口与旧 RPC 仍需可用；旧 worker 可能没有新方法。
- 前端 `#/implant` 目前硬编码 OS/arch/编译选项与三个 shellcode 按钮，生成结果直接从响应里下载。
- 菜单可用性依赖 worker 本机的 Go/garble/UPX/Mangle/mingw 与模板树是否存在；这些状态会随部署变化，不适合固化到 master 或前端的静态配置里。

## Goals / Non-Goals

**Goals:**

- 用 additive RPC 让监听器节点自描述五段式生成菜单，master 与前端不硬编码任何监听器参数。
- 菜单可用性按当前 os/arch 动态求值，UI 能准确置灰不可用项并显示原因。
- 通用生成统一落后门产物桶并登记元数据，响应不带下载凭证；同时保持 0xB4 注入与 stage 拉取。
- 旧接口/旧 worker 有明确、可预期的降级行为。
- 新审计动作不泄漏特殊参数与产物内容。

**Non-Goals:**

- 不新增监听器进程、节点类别或传输协议；本次只覆盖 `http/v1`。
- 不新增存储桶，不改控制面 API[6]、数据面 RAPI[7]、任务类型 0x001–0xB5、token 位置与桶权限矩阵。
- 不修改 Beacons 模板树与 `pkg/routes/layout.go`。
- 不删除旧 RPC / 旧 HTTP 接口，不在新页面为旧 worker 做 legacy 生成回退。
- 不让内置 http 节点执行特殊参数；不把任意文本拼进命令或编译命令。
- 不做菜单持久化/缓存，不做多版本菜单并行服务。
- 不按 fileworker 变化重拉菜单；stager 的 RAPI[5] 可用性在生成时校验。

## Decisions

### 1. 菜单用结构化 proto + 新 RPC，不放进 `meta_json`

`meta_json` 是节点添加/探活时的静态快照，无法按 os/arch 动态求值；把菜单混进端点发现也会让旧 master 误读。新增 `GetBuilderMenu` 方法返回强类型 `BuilderMenu`，五段固定为 `target_os` / `target_arch` / `compile_options` / `payload_generation` / `special_params`，每段带 `help`、`enabled`、`disabled_reason`，每个选项带 `value/label/help/enabled/disabled_reason/default_selected/admin_only`。

备选方案：`meta_json.builder_menu`（静态、会过期）、`menu_json` 字符串（契约弱、错误定位差）均不采用。结构化消息也让自定义监听器在任何语言里都有明确实现目标。

### 2. 菜单按 os/arch 动态求值，master 生成前重新拉取

`GetBuilderMenuReq` 携带当前 `os`/`arch`；worker 返回本次实际采用的值（非法/空值时回落到节点默认），并按工具链/模板/组合计算 `enabled`。前端在监听器、os、arch 变化时重新拉取；请求带单调递增序号与取消机制，只应用最后一次应答。

master 在 `/c2/builder/generate` 前重新拉一次菜单，用同一份菜单做 payload 存在性、可用性、编译选项、特殊参数与 `admin_only` 校验。前端提交的 `enabled` 状态不可信；多一次 8 秒内的 RPC 相对于分钟级编译可忽略。

### 3. 旧 worker：全禁用菜单，不静默回退

`GetBuilderMenu` 遇到 `codes.Unimplemented` 时，master 用 `workersdk.DisabledBuilderMenu` 构造五段齐全但全部禁用的菜单，并返回 `legacy_worker=true`。前端据此展示升级提示并禁用生成。不做 legacy 回退：旧 `GenerateTrojan`/`GenerateShellcode` 的 shellcode 只写 `shellcode` 桶，无法满足"统一落后门产物桶"的新契约，静默回退会造成同一页面两种产物可见性。

master 侧新增 `CallHttpOptional`：仅对 `Unimplemented` 不写台账 `last_error`；连接失败、超时、鉴权失败仍按既有规则写回。这样旧节点不会被能力探测误判离线。

### 4. 通用生成由 worker 按菜单键分派

`GeneratePayloadReq` 只携带菜单语义的 `payload`、`os`、`arch`、`compile_options[]`、`special_params` 与既有落点/操作员字段。内置 http worker 的映射：

| payload | 生成调用 | artifact_role | shellcode 常驻 key |
|---|---|---|---|
| `trojan` | `Builder.Beacons` | 空 | 空 |
| `windows_shellcode` | `Builder.ShellcodeWindows` | `windows` | `windows` |
| `stager` | `Builder.ShellcodeStager` | `stager` | `stager` |
| `linux_loader` | `Builder.ShellcodeLinux` | 空 | 空 |

编译选项映射保持旧语义：`upx`/`garble` 是/否，`nocgo` 选中则 `CGO=0`，`http_set` 选中则 `HTTP="http"`。worker 复用现有 `buildMu` + `WithControlPlane` + `WithDataPlane`，不新增编译路径。worker 侧再做一次 payload/os/arch/选项校验，避免只依赖 master/前端。

### 5. 产物统一写 trojan 桶，Windows/stager 双写 shellcode 常驻 key

所有通用产物先写 `trojan` 桶（随机 UUID key）并 `RegisterFileMeta(FILE_META_TROJAN, ...)`；`artifact_role` 非空时再把同一份字节写 `shellcode` 桶的 `windows`/`stager` 常驻 key。展示文件名带载荷前缀与纳秒时间戳（`windows_shellcode-<nano>.hex` 等），避免历史里出现多条同名 `shellcode.hex`。元数据 `Type` 仍存目标架构，仅用于展示。

这样文件管理「后门产物」能统一看到所有生成物，而 0xB4 仍能从 `shellcode/windows` 取到可注入载荷。任何推送/登记/常驻写入失败都以 `ok=false` 返回，不静默成功；可能残留的孤儿对象留待后续清理，不在本次范围内做补偿删除。

### 6. 0xB4 台账用响应中的 `artifact_role` + `shellcode_object_key`

通用响应返回 `payload/filename/object_key/size/size_bytes/sha256/artifact_role/shellcode_object_key`。master 仅在 `artifact_role` 非空且 `shellcode_object_key`、`sha256` 齐全时写 `payload_artifact`，对象 key 取常驻 key（`windows`/`stager`），而不是 trojan 桶的展示对象 key。缺失/非法时不登记，0xB4 继续 fail-closed 拒绝。

### 7. 管理员门禁：菜单声明 + 内置敏感基线

前端按 `option.admin_only && !isAdmin` 置灰；master 在生成前按同一菜单复核，并对内置敏感 payload（`windows_shellcode`/`stager`/`linux_loader`）保留独立的管理员基线，即使自定义菜单漏标也不会放行。`trojan` 与自定义非敏感载荷对登录操作员开放，保持现状。

### 8. 特殊参数：内置置灰，自定义节点自定义语义

内置 http 节点的 `special_params` 段 `enabled=false` 并给出原因，前端仍渲染文本框但禁用。自定义监听器可启用并在自己的帮助里定义格式；master 只做长度上限校验，原样透传；worker 必须按不可信输入处理，不拼 shell/编译命令。审计只记录"是否提供"，不记录原文。

### 9. 前端按菜单渲染并提供独立帮助面板

新增 `BuilderMenuForm.vue` 渲染五段、`BuilderHelpPanel.vue` 展示五段帮助与选项帮助/禁用原因；`views/implant/index.vue` 只负责选节点、拉菜单、组装请求与刷新历史。菜单文本一律文本插值，禁止 `v-html`。生成期间禁用所有参数控件，避免"改了选项但其实不影响正在编译的任务"。生成成功后只刷新历史，不再调用 `downloadGrant`。

### 10. 审计与文档

新增审计动作 `payload_generate`、目标类型 `payload`，详情记录 payload/os/arch/选中选项与结果，不记录 `special_params`、产物字节、凭证或密钥。菜单查询是只读操作，不写执行日志。`docs/rpc-spec.md` 同步新方法、消息、超时与 legacy 弃用说明；`CLAUDE.md` 同步 `#/implant` 接口与 RPC 列表。

## Risks / Trade-offs

- **旧 worker 在新页面不可生成** → 有意的升级门槛；旧接口与旧页面仍可用，节点升级后自动恢复。若后续需要灰度，另立提案做 legacy 木马回退。
- **自定义菜单内容不可信** → master 做结构/长度/数量校验，前端纯文本渲染；master 对内置敏感载荷保留独立管理员基线。
- **元数据登记失败产生孤儿对象** → 本次 fail-closed 返回失败并记日志；后续可加 `DeleteObject` 补偿。
- **历史增长** → 每次生成都在 trojan 桶新增对象（含 Windows/stager 副本），需要运维定期清理；常驻 key 只覆盖 shellcode 桶。
- **stager 的 RAPI[5] 不可预判** → 菜单不接收 fileworker，生成时 `checkDataPlane` 失败并返回明确错误；若未来要提前置灰，给菜单请求增加 fileworker meta 并在 fileworker 变化时重拉。
- **两次菜单 RPC** → 生成前重新拉菜单增加一次拨号；相对于编译耗时可忽略，换来服务端强校验。

## Migration Plan

1. 先升级 http_bind_worker：新 worker 完整实现旧 RPC，旧 master/旧前端不受影响。
2. 再升级 master 与 web-client：新页面只走新接口；旧 worker 显示全禁用菜单并提示升级；旧接口继续供旧前端/外部调用。
3. 回滚：回退 master/web-client 即可；新 worker 的旧 RPC 未变。无数据库 schema 变更；trojan 桶中新增的历史记录可在文件管理删除。
4. 0xB4 / `/getcode` / stage 语义不变：通用路径继续维护 `shellcode/windows` 与 `shellcode/stager` 常驻 key。

## Three Sync Points

1. `pkg/proto/httpworker.proto` 新增消息/方法，运行 `bash pkg/proto/protogen.sh`。
2. `docs/rpc-spec.md` 更新方法表、菜单/通用生成、超时与 legacy 弃用说明。
3. Beacons 模板无改动：不新增任务类型/路由/配置字段，复用既有 Builder/Shellcode 能力；用 builder 一致性测试与 `git diff --stat internal/httpworker/builder/beacons` 验证。
