# Proposal

## Why

当前后门生成器的参数写死在 master 与前端：目标系统、架构、UPX/garble/nocgo/http_set 是固定字段，`GenerateTrojan`/`GenerateShellcode` 也只能表达 http_bind_worker 这一种监听器的生成能力。后续要兼容不同监听器、允许第三方定制监听器节点，每接一种节点都要同时改 proto、master 与前端，且无法表达节点自己的参数约束；不做这次改造，生成器会退化成只服务内置 http 节点的专用表单，定制节点无法接入，参数不一致还会造成编译失败或错误配置。

同时，生成器目前把 shellcode/stager 的产物留在 `shellcode` 桶并直接在生成响应里发下载凭证，后门产物历史只在 `trojan` 桶，产物管理与审计分裂。把生成统一为"菜单驱动 + 后门产物桶落库"后，定制监听器也能复用同一套落库、历史与审计语义。

## What Changes

- `pkg/proto/httpworker.proto` 为 `HttpWorkerService` 新增 additive 方法 `GetBuilderMenu` 与 `GeneratePayload`，新增五段式菜单、菜单选项、通用生成请求/响应消息；旧 `GenerateTrojan`/`GenerateShellcode` 保留并标记 deprecated。
- http_bind_worker 实现标准五段菜单（目标系统 / 系统架构 / 编译选项 / 载荷生成 / 特殊参数），按当前 os/arch 与工具链/模板可用性计算选项是否可用并给出置灰原因；实现通用生成分派：`trojan`、`windows_shellcode`、`stager`、`linux_loader`。
- 所有通用生成产物统一写入所选 fileworker 的 `trojan` 桶并登记 `FILE_META_TROJAN`；Windows shellcode 与 stager 额外写 `shellcode` 桶常驻 key（`windows`/`stager`），保持 0xB4 注入与 `/api/v1/getcode` 语义不变。通用生成响应不返回下载凭证。
- master 新增 `POST /api/v1/c2/builder/menu` 与 `POST /api/v1/c2/builder/generate`：拉取并校验菜单、按菜单与角色做生成前校验、按 `artifact_role` 写 `payload_artifact`、记录新的 `payload_generate` 执行日志；旧生成接口全部保留。
- 旧监听器节点返回 `UNIMPLEMENTED` 时，master 返回五段全禁用菜单并提示升级，不静默回退旧 RPC，也不把该错误写入台账离线原因。
- `web-client` 重写 `#/implant`：按监听器 + os/arch 动态拉取菜单，渲染两个下拉、复选框、载荷按钮与特殊参数文本框；不可用项置灰并显示原因；新增独立「参数说明」帮助面板；生成后只刷新历史，不再内联下载。
- `docs/rpc-spec.md` 与 `CLAUDE.md` 同步新方法、菜单契约、超时、产物落库与旧接口弃用说明。
- **非破坏性**：不新增监听器进程/类型，不改控制面 API[6]、数据面 RAPI[7]、任务类型、token 位置与桶权限矩阵；不改 Beacons 模板树与 `pkg/routes/layout.go`。旧 RPC 与旧 HTTP 接口保留过渡期。

## Capabilities

### New Capabilities

- `builder-menu`: 定义监听器节点自描述的五段式标准生成参数菜单、按目标系统/架构动态可用性、旧节点全禁用菜单、菜单驱动的通用载荷生成与特殊参数不可信输入处理。

### Modified Capabilities

- `rpc-contract`: `HttpWorkerService` 增加 `GetBuilderMenu` / `GeneratePayload` 方法与消息；可选能力探测遇 `UNIMPLEMENTED` 不污染节点离线原因；补充菜单与通用生成的超时约定。
- `trojan-builder`: 修改「生成产物推送到文件节点分区且响应只带对象 key」，区分 legacy 与通用生成路径；新增内置载荷按菜单键分派、可注入载荷响应携带摘要与常驻 key 的要求。
- `file-transfer`: 修改「生成类产物随响应返回下载凭证」，限定为 legacy 生成接口；通用 `GeneratePayload` 不得返回或签发下载凭证。
- `console-webui`: 修改后门生成器的参数与历史、stager 依赖提示两个 requirement，改为菜单驱动；新增独立参数帮助面板要求。
- `process-injection`: 新增通用生成路径按 `artifact_role` 登记 `payload_artifact`、缺失摘要/常驻 key 时不写可注入台账的 requirement。
- `auth-session`: 新增 `payload_generate` 审计动作要求，且不得记录特殊参数原文、产物字节、下载凭证与密钥。

## Impact

- 进程：master（新增控制台接口与菜单校验）、http_bind_worker（菜单与通用生成、产物双写）、fileworker（仅作为既有存储/元数据消费方，无行为变更）、web-client（生成器页面重写）。
- 协议面：仅 RPC 面新增方法与消息；控制面 API[6]、数据面 RAPI[7]、0x001–0xB5 任务类型与内容格式、一次性 token 位置、六桶权限矩阵均不变。
- 后门模板：`internal/httpworker/builder/beacons/**` 四个 Go 模板树与 C stager 源码**无改动**；通用生成复用既有 Builder/Shellcode 能力，写入的仍是既有配置字段。Impact 显式声明三处同步点为 proto、`docs/rpc-spec.md`、Beacons 模板，其中模板经一致性测试确认无 diff。
- 关键文件：`pkg/proto/httpworker.proto`、`pkg/workersdk/builder_menu.go`（新增）、`internal/httpworker/rpcserver/menu.go`（新增）、`internal/httpworker/rpcserver/payload.go`（新增）、`internal/master/api/builder.go`（新增）、`internal/master/console.go`、`internal/master/api/audit.go`、`internal/master/registry/registry.go`、`web-client/src/views/implant/index.vue`、`docs/rpc-spec.md`、`CLAUDE.md`。
- 依赖：菜单来源是监听器节点自身；自定义监听器节点需实现同一组 proto 方法与五段菜单格式才能被新生成器使用。
- 兼容性：additive 演进；旧 master/旧前端继续使用旧 RPC 与旧接口；旧 worker 在新页面得到全禁用菜单与升级提示。
- 存储与审计：不新增桶；所有通用生成产物进入 `trojan` 桶并登记后门元数据，`payload_artifact` 继续服务 0xB4；新增 `payload_generate` 执行日志动作。
