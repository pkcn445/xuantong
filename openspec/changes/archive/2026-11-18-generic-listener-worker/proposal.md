# Proposal

## Why

`sdk/httpworker` 把「监听器节点」与「HTTP 协议」焊成了一体：kind 固定 `http`、spec 固定 `http/v1`、`Options` 里带 HTTP 控制面路由与流量塑形摘要、能力清单固定取 `CapKindHTTP` 的内置清单。这套形状只对 HTTP 协议的监听器成立。

后续要在同一套 SDK 上开发 **tcp、dns 等其它协议的监听器**，于是撞上三个问题：

1. **身份无处安放**。协议身份现在只有 `spec` 一个位置，而 `spec` 被 SDK 写死成 `http/v1`——第三方 tcp 监听器无法声明自己是 tcp 协议；`kind` 又被 SDK 写死成 `http`——台账里一个跑在 tcp 上的节点会顶着「http」的名字，与「节点管理」里展示的类别名自相矛盾。
2. **master 侧把「监听器」等同于 `kind=http`**。`registry` 的 kind 白名单（`normalizeKind` / `AddNode`）、Discover 的服务探测序列、按需拨号（`CallHttp`）全部以 `kind=http` 为键。要让第三方 tcp 监听器真正被 master 纳管（添加、探活、下发指令、取回结果、进入 MCP 工具面），master 必须先认识「监听器」这一类节点，而不是认识「HTTP 节点」。
3. **能力清单模型表达不了协议差异**。现有 SDK 是「内置清单 ⊕ 追加项」的并集模型——只能加不能减。内置监听器清单里含 `host.inject`、`host.terminal.open` 等操作；若 tcp 监听器的后门不支持注入或终端会话，并集模型无法把它们从声明中去掉，MCP 工具面会为该节点暴露实际不可用的工具——**危险操作（注入、进程克隆）被声明成可用是安全问题**。master 侧的并集规则同样如此：节点自述的清单会与内置缺省取并集，把节点不支持的操作补回声明里。

不做的后果：SDK 只能服务于 HTTP 一种协议，第三方监听器开发要么 fork SDK（协议细节与鉴权、证书、能力声明等易错约定重新踩坑），要么绕开 SDK 手写 gRPC 适配层（漏挂双令牌拦截器即节点无鉴权）；同时 master 的节点类别体系停在「HTTP 监听器」，协议每增加一种就要改一遍 master 的 kind 分派。

本变更确立一条架构边界：**master 不关心监听器如何与后门交互**——协议、传输、加密、上线握手、后门编译方式全部由监听器开发者自行定义；master 只经一套通用契约调用监听器：管理主机台账、下发指令、取回结果。

## What Changes

- **proto 服务改名（破坏性）**：`pkg/proto/httpworker.proto` → `pkg/proto/listenerworker.proto`，`service HttpWorkerService` → `service ListenerWorkerService`。**消息名与字段全部不变**（`HostInfoMsg` / `SendCommandReq` / `TaskResultList` 等本就是通用名），方法集不变。
- **台账 kind 统一迁移为 `listener`**：`worker` 表中 `kind='http'` 的存量记录一次性迁移为 `kind='listener'`（`model.MigrateWorkerKind` 幂等迁移，spec 保持 `http/v1` 不变）。协议身份改由 `spec` 承载：内置 http_bind_worker 仍上报 `http/v1`，第三方监听器自声明 `tcp/v1`、`dns/v1` 等。
- **master 侧节点类别分派改造**：`internal/master/registry` 的 kind 白名单、Discover 探测序列、按需拨号入口、meta 解析入口、capability 内置缺省清单全部改按「监听器家族」组织；`internal/master/api` 的调用点与 MCP 工具的 `RequiredKinds` 同步。`/c2` 路由路径、权限点、MCP 工具 id 均不变。
- **内置 http_bind_worker 身份变更**：`GetStatus` 自报 `kind=listener`（spec 仍 `http/v1`），注册改用新服务名。二进制名、包名、监听端口、控制面路由、塑形配置能力全部不变——它仍是 HTTP 协议的监听器。
- **`pkg/workersdk` 增补**：`CapKindHTTP` → `CapKindListener`（kind 值为 `listener`）；新增家族级 `ListenerMeta`（`public_addr` / `protocol` / `features` / 协议专属 `extra`），既有 `HttpMeta` 保留给内置 HTTP 监听器上报协议专属信息（控制面路由与塑形摘要）。
- **SDK 重设计**：`sdk/httpworker` 删除，新增 `sdk/listenerworker`：
  - 协议身份由开发者声明（`Options.Protocol`，如 `tcp/v1`），SDK 校验格式；
  - 能力清单语义从「内置 ⊕ 追加」改为「**整体采用**」：nil 时取基础清单（kind=listener、spec=开发者声明的协议），非 nil 时整份校验通过才上报——协议差异得以表达；master 侧的能力清单判定同步改为**节点自述优先**（未自述才回落内置缺省），使裁剪真正生效；
  - **流量塑形配置整条远程下发面下线**：塑形是 HTTP 控制面的实现细节，回归监听器自己的本地配置（`http_bind_worker.json` 的 `profile` 段），改配置后**重启监听器**生效。`ProfileService`（`GetProfile`/`SetProfile`）既移出 SDK，也从通用 RPC 契约与 master 侧（控制台接口 / MCP 工具 / 审计 / 只读摘要）一并移除；分页列举与载荷编译保留（协议无关）；
  - 包文档与 README 明确边界：SDK 只覆盖 master RPC 控制面，**与后门如何交互完全由实现者定义**。
- **前端**：`kind === 'http'` 的 7 处引用改为 `'listener'`；控制台路由摘要按 `spec === 'http/v1'` 收窄，其它协议的监听器节点只展示通用信息；**流量塑形配置编辑器整体删除**（节点详情不再展示或编辑塑形）。
- **文档**：`docs/rpc-spec.md`（服务改名、kind=listener、spec=协议标识、契约表述重构、升级注意）、`CLAUDE.md`、`sdk/README.md` 同步。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `rpc-contract`: 服务名 `HttpWorkerService` → `ListenerWorkerService`；契约表述改为「通用监听器契约——master 不关心监听器与后门的交互方式」；规范标识承载协议身份；**移除塑形配置读写方法**。
- `worker-registry`: 节点类别映射 `http` → `listener`；Discover 按 ListenerWorkerService 探测；存量 `http` 类型记录一次性迁移；监听器家族 kind 白名单；**台账不再保存塑形摘要**。
- `worker-sdk`: SDK 包从 `sdk/httpworker` 改为 `sdk/listenerworker`；身份模型（kind 固定、spec 开发者声明）；能力清单模型（整体采用）；可选接口集合调整；**不含塑形配置能力**。
- `http-beacon-profile`: **移除塑形配置的下发子集、远程读写与热应用**；改为「本地配置 + 重启生效」，并新增启动时的对称字段变更告警。
- `console-webui`: **移除节点管理页的塑形配置编辑入口**；节点详情不再展示塑形摘要。
- `mcp-service`: **移除 `worker.profile.get` / `worker.profile.set` 两个工具**。

## Impact

- **协议面（破坏性，改名部分）**：
  - `pkg/proto/httpworker.proto` → `pkg/proto/listenerworker.proto`，服务名 `HttpWorkerService` → `ListenerWorkerService`；除塑形配置两项外的**消息与方法集零变更**（`GetStatus`/`ListHosts`/`ListHostsPaged`/`GetHostInfo`/`RemoveHost`/`SetHostRemark`/`SendCommand`/`GetTaskResults`/`ClearTaskResults`/`GetFileDir`/`GetBuilderMenu`/`GeneratePayload`/`ModConfig` 全部保留）。
  - **破坏性追加**：`ListenerWorkerService` 移除 `GetProfile` / `SetProfile` 两个方法与 `ProfileReq` / `ProfileRsp` / `SetProfileReq` 三个消息。塑形配置回归监听器本地配置，通用契约不再承载 HTTP 专属概念。旧 master 调新节点这两个方法得 `UNIMPLEMENTED`（走既有降级文案，不写台账离线原因）；新 master 不再调用，对旧节点无感。
  - `pkg/proto/common.proto` 的 `WorkerKind` 枚举项 `WORKER_HTTP` → `WORKER_LISTENER`（**枚举数值不变**，wire 兼容）。
  - `docs/rpc-spec.md`：改协议面必同步（见上）。
  - **Beacons 后门模板树：零改动**。后门不 speak gRPC——路由下标 `pkg/routes/layout.go`、控制面 `API[6]`、数据面 `RAPI[7]`、任务类型 `0xA1–0xB6` 与内容格式、token 传输位置、桶权限全部不变。本变更不涉及「改协议必须三处同步」的触发条件（后门模板侧无改动面）。
- **进程**：
  - `cmd/master` 与 `internal/master/**`：节点类别分派改造（kind 白名单、Discover、拨号入口、meta 解析、能力清单缺省值、MCP 工具 `RequiredKinds`）。
  - `cmd/http_bind_worker` 与 `internal/httpworker/**`：`rpcserver` 的服务注册与 `GetStatus` 自报 kind 变更；删除塑形配置的下发实现（`GetProfile` / `SetProfile` / 落盘与热应用闭包）；`localcfg` 增加上次生效 profile 的快照段，节点启动时比对并对对称字段变更告警。transport / hostmgr / builder / 控制面路由 / 塑形配置 schema 本身零改动。二进制名与配置名不变。
  - `cmd/{pty_worker,fileworker,nc_worker,proxy_worker}` 与对应 `internal/**`：零改动。
  - `sdk/httpworker` → `sdk/listenerworker`（包替换）。
  - `web-client/**`：kind 映射与 HTTP 专属面板的条件收窄；**删除流量塑形配置编辑器**（组件、`profileImpact.js` 口径副本、两个 API 函数与节点详情里的相关区块）。
- **数据**：master 库 `worker` 表存量 `kind='http'` 行一次性迁移为 `kind='listener'`（幂等，spec 不变，无需重新添加节点、无需换密钥）。其余库零改动。
- **依赖**：不新增外部依赖。
- **兼容与发布**：**master 与全部监听器节点必须同批升级**（塑形配置的两个 RPC 方法也在本次移除，与服务改名同一次发布）。旧监听器二进制注册的是 `HttpWorkerService`，新 master 按 `ListenerWorkerService` 探测 → 旧节点探测结果为「无法识别节点类型」，master 给出明确的同批升级提示。台账中的旧 `kind='http'` 记录由 master 启动期迁移自动归位，不需要操作员重新添加节点。
