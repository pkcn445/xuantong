# Design

## Context

见 `proposal.md` 的 Why。此处只补充约束设计形状的事实：

- **`internal/` 是 Go 的编译期边界**：`internal/*/rpcserver` 里的适配层对仓外模块**不可见**。第三方要用只能复制粘贴——复制之后就是第二份真相，随 master 协议演进各自腐化。
- **`pkg/workersdk` 是横切底座而非类型粘合层**：它提供配置读写、key.txt 密钥、双令牌 gRPC 装配、`ControlGin`、meta 结构与内置能力清单，但**不含**「节点类型 → 业务接口 → gRPC 服务端」的映射。缺的是最后这一层。
- **master 侧对节点的全部认知都来自一次 `GetStatus`**：`kind` / `spec` / `version` / `meta_json` / `capability_json` / `detail_json`。没有注册、没有心跳（`worker-registry` 的既有 requirement）。这意味着 `GetStatus` 的组装正确性 = 节点能否被 master 正确路由与呈现。
- **能力面是 fail-closed 的**：台账里的 `capability_json` 与 `features` 只在**添加节点/探活**时刷新（`internal/master/registry` 的 `applyStatus`）。清单缺失 → MCP 工具面对该节点不出现工具；`features` 缺失 → 前端只给只读摘要并提示「节点未升级」。**「声明不出来」等价于「能力不存在」**。
- **可选 RPC 的降级路径已经存在**：master 对 `UNIMPLEMENTED` 的探测按「可选能力探测不污染节点离线原因」处理——不写台账离线原因、不改在线状态。SDK 只要老老实实回 `UNIMPLEMENTED`，就能直接吃到这条既有降级路径。
- **双令牌与派生 CA 是「装错不报错」的**：`workersdk.NewWorkerRPCServer` 把 `access_key`（master 调用）与 `rpc_token`（对等调用）任一匹配即放行；`pkg/rpc.EnsureRPCCerts` 用 `rpc_token` 派生 CA。六进程共用同一 `rpc_token` 时互相签发的叶证书必然验通——**前提是 SDK 装配时确实用了同一份配置里的 token**。装错时表现是 `x509: certificate signed by unknown authority`，排查成本高。
- **五个内置 worker 的装配模式高度同构**（以 `internal/ncworker/server.go:140` 为例）：`localcfg.LoadOrCreate` → `EnsureRPCCerts` → `NewWorkerRPCServer` → `pb.RegisterXxxServer` → `srv.Serve(lis)` → 打印 16 位接入密钥与「到 master 前端添加节点」提示。同构意味着**同构的 SDK 是可行的**，且 SDK 的行为可以直接对照内置实现验证。
- **`fileworker` 的两个方法是流式的**（`PutObject` 是 client-streaming、`GetObject` 是 server-streaming），与其它包的 unary 形态不同——SDK 的接口抽象必须能容纳流式方法。

## Goals / Non-Goals

**Goals:**

- 第三方实现一个节点所需的**最小工作量 = 实现一个 Go 接口**；身份声明、端点声明、能力声明、密钥、证书、鉴权、横幅全部由 SDK 承担。
- SDK 的行为与内置五类 worker **同构**（同一份 `pkg/workersdk` 底座、同一套 key.txt/派生 CA/双令牌语义），使「第三方节点与内置节点行为不一致」成为可排除项。
- 每个类型包自带**契约测试**：把「GetStatus 组装正确」「可选方法降级正确」「双令牌鉴权生效」变成 CI 可执行的断言，而不是文档里的一句话。
- **零协议变更**：`pkg/proto`、`docs/rpc-spec.md`、Beacons 模板树一律不动。

**Non-Goals:**

- **不迁移五个内置 worker 到新 SDK**。它们的 `rpcserver` 有大量业务专属耦合（http 节点的编译与塑形下发、file 节点的六桶存储与直传策略、pty/nc 的会话中继与占用、proxy 的转发状态机），迁移的 diff 与回归面远大于本变更的收益，且会威胁既有节点的稳定性。适配层短期内会有两份实现——这是有意识的取舍：**SDK 面服务新接入者，内置面保持稳定**。迁移若要做，应单独立项并逐包进行。
- **不抽象数据面**。终端 WebSocket 端点协议、nc 裸 TCP 反弹接管、文件直传 `/api/v1/object`、代理控制/数据隧道都在 RPC 控制面之外，且各自有独立的协议文档与后端交互约定。SDK 只覆盖 master RPC 控制面；数据面按 `docs/rpc-spec.md` 各节由实现者自理（可复用 `pkg/workersdk.ControlGin`、`pkg/crypto` 等 pkg 级原语，但 SDK 不替他们决定数据面设计）。
- **不改 `pkg/proto`**。SDK 是既有 proto 的**消费者**，不是它的生产者。未来 proto 若演进（additive 字段、新可选方法），SDK 按「新增可选方法 → 新增可选接口」的规律跟进即可。
- **不拆独立 go module**。SDK 位于主仓 `sdk/` 目录，消费方用 `replace` 或 `go.work` 引入。拆 module 会引入版本化发布与兼容矩阵的成本，而当前阶段只有本仓消费者。
- **不提供 master 侧的反向 SDK**（第三方做自定义 master）。`MasterService` 只有 `RegisterWorker`（已废弃的拒绝桩）与 `ValidateToken`（留给自定义 worker 操作员 HTTP 接口的远程校验扩展点），不足以支撑「第三方 master」这一形态，本变更不做。
- **不做节点自动注册/心跳**。worker 不注册、master 按需拨号的模型不变（`worker-registry` 既有 requirement）。

## Decisions

### D1. `Service` 接口直接用 pb 类型，不做本地类型映射

**选择**：`CreateSession(context.Context, *pb.CreateSessionReq) (*pb.CreateSessionRsp, error)` —— 与 proto 一一对应。

**为什么不定义 SDK 自己的 Req/Rsp**：映射层是纯负担且会**漂移**。proto 的字段号是跨版本契约（`HostInfoMsg.process_json` 等 additive 演进已经在发生），映射层要么漏掉新字段（第三方节点拿不到新信息），要么跟着 proto 每次改动而改（SDK 变成第二个 proto）。直用 pb 类型让 SDK 与规范**同源**。

**代价**：实现者要 import `xuantong/pkg/proto` 并读 proto 定义。这是可接受的——它就是规范本身，而且 `pkg/proto` 是公开包。

**推论**：接口方法名与 proto 方法名保持一致，签名逐字对应；这样「SDK 接口 ↔ rpc-spec 方法表」可以一眼比对。

### D2. `GetStatus` 不进业务接口，由 SDK 组装

**选择**：`Service` 接口**不含** `GetStatus`。SDK 适配层自己实现它。

**为什么**：`GetStatus` 的内容里，**除业务计数外全部是 SDK 该管的**：
- `kind` / `spec` —— 类型包的常量（`http/v1`、`pty/v1`、`file/v2`、`nc/v1`、`proxy/v1`）。写错 = master 按规范标识路由时找不到对应服务，且**不报错**（表现是该节点的所有 master 调用失败）。
- `uptime_seconds` —— 从 SDK 启动时刻算。
- `detail_json` —— `sysinfo.DetailJSON()`，平台资源采样。
- `meta_json` —— 按类型拼装公开端点（`HttpMeta`/`FileMeta`/`PtyMeta`/`NcMeta`/`ProxyMeta`）。
- `capability_json` —— 内置能力清单 ⊕ 用户追加项。

把它放进业务接口，等于让每个第三方开发者手抄一遍最容易抄错的部分。**能力声明的主体是「你实现了哪些接口」**——这由接口集表达，不是由 `GetStatus` 表达。

**唯一留给业务的是计数**：`host_count` / `task_count`。通过 `Options.Stats func() Stats` 注入（`Stats{HostCount, TaskCount}`），不实现则为 0。

### D3. 可选能力用可选接口表达，未实现回 `codes.Unimplemented`

**选择**：每个类型包定义一组**可选接口**（如 `httpworker.PagedLister`、`httpworker.ProfileService`、`httpworker.Builder`、`ncworker.SessionReleaser`、`fileworker.CurlUploadGranter`）。SDK 适配层在对应 RPC 上做类型断言：实现了就转发，没实现就返回 `status.Error(codes.Unimplemented, ...)`。

**为什么不用「一个接口里全是方法 + 嵌入 `Unimplemented*` 结构体」**：proto 生成的 `UnimplementedXxxServiceServer` 本来就有这个语义，但**接口实现方嵌入它就会得到「方法存在但返回 Unimplemented」**——这要求第三方在结构体里嵌入 proto 的未实现类型，把 pb 类型泄漏进他们的类型定义。做成可选接口则：业务类型干净（只有自己写的方法），SDK 负责探测。

**为什么 `UNIMPLEMENTED` 是对的**：master 侧对可选方法的既有处理就是「回 `UNIMPLEMENTED` → 降级 → 不污染节点离线原因」（`rpc-contract` 的既有 requirement）。SDK 只要复用这条路径，第三方节点**自动获得**与内置旧节点相同的降级行为，无需 master 侧任何改动。

**能力声明的映射关系**（重要）：实现了 `PagedLister` ⇒ 节点支持分页列举；实现了 `ProfileService` ⇒ 支持塑形配置远程下发；实现了 `Builder` ⇒ 支持载荷编译。这些**必须同时体现在 `meta_json.features` 里**（`profile_push` / `builder_v1`），否则 master 前端不会显示对应入口（fail-closed）。因此 SDK 提供 `Options.Features`，并在适配层**校验一致性**：声明了 `PagedLister` 却没写 `profile_push` 之类的错配 → 启动期报错，而不是让使用者在前端里困惑于「接口实现了但按钮不出现」。

### D4. 能力清单：内置清单 ⊕ 追加项，且必须校验后才上报

**选择**：`Options.ExtraCapability *workersdk.CapabilityManifest` 用 `workersdk.MergeCapability` 并入该类型的内置清单，产出 `capability_json`。

**为什么要有追加机制**：内置清单描述的是**该类型的标准业务操作**。第三方节点若实现了额外操作（自己的管理接口、对接自有平台的动作），需要向 AI 侧声明——否则 MCP 工具面里看不到这些能力。

**为什么必须校验**：`workersdk.ValidateCapabilityManifest` 约束了 schema 版本、kind 可识别、操作数量上限（64）、文本长度上限、id 格式与唯一性、风险档取值、参数 schema 子集。master 侧对不合规清单的处置是**只记日志、不拒绝节点**——这意味着一个拼错的清单会**静默失效**（该节点没有 MCP 工具，但节点本身看着正常）。SDK 在**启动期**就校验并报错，把静默失效变成启动失败。

**合并语义**：`MergeCapability(base, extra)` 按操作 id 合并，**base 优先**——同 id 时保留 base 的声明、丢弃 extra 的同 id 项（这是 `pkg/workersdk` 的既定语义，master 侧组装工具目录时也是以内置清单为基准再并集节点自述清单）。

后果：第三方**不能用同名 id 覆盖内置操作的描述**——它的声明会被整条丢弃，能力静默失效。因此 SDK 在启动期显式检出这种冲突并报错（`checkCapabilityCollision`），要求换一个操作 id。允许它静默通过，正是本 SDK 要消灭的那类问题。

### D5. 脚手架分 `Run` 与 `New` 两层

**选择**：
- `Run(ctx, svc, opts) error` —— 一把梭：装载/生成配置 → 确保 key.txt 接入密钥 → `EnsureRPCCerts` 派生 CA → 装配双令牌 gRPC server → 监听 → 打印启动横幅（含 16 位接入密钥与「到 master 前端添加节点」提示）→ 等待 ctx 取消或信号 → 优雅退出。
- `New(svc, opts) (*grpc.Server, error)` —— 只装配 gRPC server（含服务注册），不监听、不管配置与密钥。给自管进程生命周期、或需要把 gRPC 挂进既有 http.Server/gateway 的使用者。

**为什么需要两层**：`Run` 覆盖 90% 的使用者（一行拉起合规节点，零协议知识）；但把「配置 + 密钥 + 证书 + 监听」全塞进 `Run` 会让另 10% 的使用者无从下手——他们要复用既有配置体系、要加自己的 HTTP 数据面、要嵌进现有进程。`New` 保留这个口子。

**`Run` 的配置语义**：每类包一份自己的小配置（`<kind>_sdk.json`），字段 `name` / `rpc_listen` / `rpc_addr` / `cert_dir` / `public_addr` / `route_path` / `keys.rpc_token`。复用 `workersdk.LoadConfig`（不存在则生成、0600 回写、缺省补齐）与 `workersdk.EnsureAccessKey`（key.txt，与配置同目录，文件是唯一事实来源）。`rpc_token` 缺省 `workersdk.DefaultRPCToken`。

**为什么不复用内置 worker 的 `internal/*/localcfg`**：那五份配置结构各不相同（各有业务专属字段），且在 `internal/` 里外部不可用。SDK 用自己的最小配置，业务自有配置由实现者自管——SDK 不替他们决定状态存哪儿。

### D6. `sdk/internal/node` 作为共享脚手架

**选择**：五个包共用的进程级逻辑（配置装载、密钥、证书、gRPC 启停、横幅、信号）放在 `sdk/internal/node`，只有 `sdk/` 内可 import。

**为什么不是放在 `pkg/workersdk`**：`pkg/workersdk` 是**给 worker 实现者用的底座**（已被内置 worker 依赖），往里加 SDK 专属的「节点进程脚手架」会把两层混在一起，且 `pkg/` 是公共 API 面，变动成本更高。`sdk/internal/node` 既是共享又不外泄。

**为什么不直接放在五个包里各写一份**：五份重复的配置/密钥/证书/横幅逻辑，漂移起来是五倍成本——而且 `sdk/` 是给第三方看的东西，重复代码会直接被复制到别人的项目里。

**边界**：`sdk/internal/node` 只做**进程级**的事，不含任何类型专属逻辑（类型专属的 meta 拼装、接口集、能力清单仍在各自的包里）。

### D7. 契约测试用 bufconn + insecure

**选择**：每个类型包的 `server_test.go` 用 `google.golang.org/grpc/test/bufconn` 起服务，`insecure=true`（免证书），用 `pkg/rpc` 的客户端拨号并携带 `authorization` metadata。

**为什么用 bufconn 而不是真端口**：不需要占用端口、不需要证书文件、测试可并行、无端口冲突。

**断言三件事**：
1. `GetStatus` 的 `kind` / `spec` 正确、`meta_json` 能被对应 `Parse*Meta` 解析出预期字段、`capability_json` 通过 `workersdk.ValidateCapabilityManifest` 且 `worker.kind` 与包类型一致；
2. 未实现的可选方法 → `codes.Unimplemented`；已实现的业务方法正确委托到 fake service；
3. 错误令牌 → `codes.Unauthenticated`；正确令牌（access_key 或 rpc_token 任一）→ 放行。

**为什么第 3 条必须测**：双令牌装配漏挂或令牌传错是**静默**的——节点能起来、能被添加、但所有调用都失败，或者更糟：无鉴权可被任意调用。契约测试是唯一的自动防线。

## Risks / Trade-offs

| 风险 | 缓解 |
|---|---|
| SDK 与内置 worker 的适配层行为漂移 | 契约测试断言的是**协议事实**（kind/spec/meta 结构/能力清单合法/鉴权生效），这些与内置实现共用 `pkg/workersdk` 与 `pkg/proto` 同一真相源；SDK 的 `GetStatus` 组装逻辑与内置 `rpcserver` 逐字段对齐，review 时对照 |
| 第三方实现了可选接口却漏声明 `features` → 前端不显示入口 | SDK 适配层启动期校验「实现了的可选接口 ⇔ 声明的 features」一致性，不一致直接启动失败 |
| 第三方能力清单拼错 → master 侧静默失效 | SDK 启动期跑 `ValidateCapabilityManifest`，不合规直接启动失败 |
| `sdk/internal/node` 与 `pkg/workersdk` 双份配置逻辑漂移 | `sdk/internal/node` **只调用** `pkg/workersdk` 的既有函数（`LoadConfig`/`SaveConfig`/`EnsureAccessKey`/`RegenAccessKey`/`NewWorkerRPCServer`），不重写任何一份 |
| SDK 面与内置面两份适配层长期并存 | 有意识接受（Non-Goals 已说明）。SDK 面只增不改既有进程，不构成对内置节点的稳定性威胁 |
| 第三方误以为 SDK 覆盖数据面 | README 与每个包文档明确划界：SDK 只管 master RPC 控制面；数据面按 `docs/rpc-spec.md` 各节自理 |

## Migration Plan

不适用——本次不迁移任何既有节点，既有六进程零改动。新目录对既有部署零影响。

## Open Questions

无——三项关键取舍（接口用 pb 类型、脚手架深度、内置 worker 是否迁移）已在提案前与需求方确认。
