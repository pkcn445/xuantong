# Design

## Context

见 `proposal.md` 的 Why。此处只补充约束设计形状的事实：

- **`HttpWorkerService` 的方法集本来就是通用监听器契约**。九个必需方法（主机台账四件套 + `SendCommand`/`GetTaskResults`/`ClearTaskResults` + `GetFileDir` + `ModConfig`）里没有一处与 HTTP 有关——唯一的 HTTP 专属物是塑形配置（`GetProfile`/`SetProfile`）与 `HttpMeta` 里的控制面路由/塑形摘要。协议不在方法集里，而在**节点与后门之间那一段**（回连接听、心跳、加密信封、上线握手），这一段从来就不在 gRPC 控制面里。
- **任务内容由 master 拼好，监听器只排队**（`docs/rpc-spec.md` §4 的任务类型表）。这条既有语义恰好就是「master 只管下发指令」的原型：master 决定「做什么、往哪台主机、内容是什么」，监听器只负责「把内容送达到后门」。它对协议无感知，也不该有感知。
- **master 对节点的全部认知来自一次 `GetStatus`**（`kind`/`spec`/`version`/`meta_json`/`capability_json`/`detail_json`），无注册、无心跳。因此 `GetStatus` 的组装正确性 = 节点能否被正确路由与呈现。
- **能力面是 fail-closed 的**：台账的 `capability_json` 与 `features` 只在添加/探活时刷新；缺失 → MCP 工具面对该节点不出现工具、`features` 缺失 → 前端只给只读摘要。**「声明不出来」等价于「能力不存在」**。
- **能力清单的并集规则对协议差异无能为力**：`registry.EffectiveCapability` 在「自述 spec 与内置缺省 spec 一致」时取并集（防止旧二进制节点丢掉 master 已支持的操作）。这条规则的前提是**同一 spec 内的节点能力集只增不减**——但不同协议的监听器能力集本就不同（tcp 后门可能不支持注入/终端）。spec 自声明化之后，这条规则的适用边界必须收窄到「同一 spec 内」。
- **`worker` 表的 kind 是复合唯一键的一部分**（`index:idx_worker_kind_name,unique`）。kind 改名即台账键改名，需要一次性迁移，且迁移必须幂等（`model.MigrateWorkerKind` 已有先例：`c2` → `http`）。
- **可选 RPC 的降级路径已存在**：`UNIMPLEMENTED` → master 降级且**不污染节点离线原因**。SDK 只要老实回 `UNIMPLEMENTED`，第三方节点自动获得与内置旧节点相同的降级行为。

## Goals / Non-Goals

**Goals:**

- **协议中立**：一份 SDK 支撑任意协议的监听器；协议身份（spec）由开发者声明，master 不预设协议集合。
- **职责边界清晰且可执行**：master 只经通用契约调用监听器（下发指令 / 主机台账 / 结果）；监听器与后门怎么交互是实现者的自由，且这一自由**不要求 master 改任何代码**。
- **协议差异可表达**：不同协议的监听器能声明不同的能力集合，MCP 工具面不暴露实际不可用的操作。
- **改造可控**：台账迁移幂等、存量节点不需要重新添加、不引入新的滚动升级复杂度。

**Non-Goals:**

- **不实现 tcp / dns 监听器本体**。本变更只交付 SDK 与契约；具体监听器由后续开发完成。
- **不改任务类型与内容格式表**（`0xA1`–`0xB6`）、路由下标（`pkg/routes/layout.go`）、token 传输位置、桶权限。任务内容由 master 维护这件事本身就是「master 不关心协议」的实现——它不需要变。
- **不改 Beacons 四棵模板树与 C stager 源码树**。后门不 speak gRPC；本变更不触及后门协议面。
- **不改其余四类节点的 SDK 与 RPC 面**（pty/file/nc/proxy）。它们的类别与协议一一对应，不存在「一类多协议」的诉求。
- **不引入滚动升级过渡期**。不新增并行服务、不做双服务名兼容探测——同批升级 + 明确的错误提示（用户已确认此取舍）。
- **不改 `/c2` 路由路径、权限点、MCP 工具 id**。节点类别改名不外溢到控制面 API 形状。
- **不把内置 http_bind_worker 迁移到新 SDK**。内置节点的 rpcserver 有大量业务专属耦合（编译、塑形下发、任务队列自治），迁移是另一个量级的变更。
- **不改 `pkg/beaconprofile` 的 schema**。塑形字段、默认值、校验规则、后缀池与心跳 GET 化等能力全部保留；本变更只改「谁改 profile」与「改完何时生效」，不改「profile 怎么用」。

## Decisions

### D1. kind 统一为 `listener`，协议身份放 spec

**选择**：台账 kind 统一迁移为 `listener`；内置 http_bind_worker 仍上报 `spec=http/v1`，第三方监听器自声明 `tcp/v1` 等。

**为什么不是「双 kind 并存」**（保留 `http` 给内置、新 kind 给 SDK）：两类 kind 指向同一族节点，master 侧每处判断都要带家族逻辑（`isListenerKind(kind)`），长期背两套。迁移只有一次性成本（幂等 SQL 迁移），换来的是「一个 kind = 一类节点」的一致模型。

**为什么不是「kind 沿用 http 不动」**：那等于让 tcp 节点在台账里顶着 http 的名字，与「节点管理」展示的类别自相矛盾，也违背「节点类别按功能归属」既有 requirement 的精神。

**为什么协议身份放 spec 而不是新增字段**：spec 的既有语义就是「规范标识，master 据此路由与判定能力集」，且 `EffectiveCapability` 已按 spec 区分能力清单版本——协议标识正是它该承载的东西。不新增 proto 字段（少一处迁移面）。

**代价**：master 与全部监听器节点同批升级；台账 kind 需一次性迁移；前端 7 处引用与 MCP 工具的 `RequiredKinds` 需同步。

### D2. gRPC 服务直接改名 `ListenerWorkerService`

**选择**：`service HttpWorkerService` → `service ListenerWorkerService`；proto 文件同步改名；消息名与字段不变。

**为什么直接改名而不新增并行服务**：并行服务（`ListenerWorkerService` 新旧并存）意味着 master 要记录「该节点应答的是哪个服务」并择一拨号，探测逻辑要双路，台账要多存一个服务字段，探测顺序要从「谁先应答」退化为「两个都试」。这是长期负担，而本次协议面本身**没有消息级变更**——改名不带来任何兼容性收益上的取舍，只是让服务名与契约语义对齐。

**为什么消息名不变**：`HostInfoMsg`/`SendCommandReq`/`TaskResultList` 等本来就是通用名，保留它们让「改名是纯改名」这件事在 review 时一目了然，也让本变更的 diff 面收敛在服务名与注释上。

**代价（明确承担）**：master 与全部监听器节点同批升级；旧监听器被新 master 探测时得到「无法识别节点类型」。因此 `Discover` 的错误文案必须点明「可能是旧版监听器，需与 master 同批升级」——**错误信息是本次改名唯一的兼容手段**。

### D3. 监听器契约的表述重构：master 不关心后门交互

**选择**：proto 与 `docs/rpc-spec.md` 中该服务的描述从「HTTP 传输的 bind worker 规范」改为「通用监听器契约」：master 拼好任务内容、经本服务下发与取果；**监听器与后门之间的协议、传输、加密与上线握手由实现者自行定义，本契约不约束**。

**为什么必须改表述**：服务改名后若注释仍写「HTTP 传输」，第三方开发者读到 proto 会以为 tcp 监听器不该实现这个服务——契约的可发现性直接决定 SDK 的可用性。表述是契约的一部分，不是注释。

**协议专属方法的处置**：`GetProfile`/`SetProfile` 描述的是 HTTP 控制面的流量塑形，不属于协议中立契约。早期方案是「保留在服务上、标注可选且 HTTP 专属、非 HTTP 监听器回 `UNIMPLEMENTED`」——那是为了避免第二次破坏性改名而做的妥协，实测代价是：每个第三方监听器实现者都要面对两个永远回未实现的方法，master 侧还要维护一整套围绕它们的降级逻辑（提示「节点未升级」、不污染离线原因）。既然本次已经是一次破坏性协议演进（服务改名），就把这两个方法一并从契约里拿掉，塑形配置回归监听器自己的本地配置。

### D4. SDK 身份模型：kind 固定、spec 开发者声明

**选择**：`sdk/listenerworker` 固定 `Kind = "listener"`；`Options.Protocol` 必填，形如 `<协议名>/v<主版本>`，SDK 在启动期校验格式（`^[a-z][a-z0-9-]{1,15}/v[0-9]{1,3}$`）。

**为什么 spec 必填而非可选**：spec 是 master 判定「这个节点支持哪些能力」的依据，也是台账里区分协议实现的唯一字段。缺 spec 的节点在 master 侧只能回落内置缺省能力清单——那正是「声明不出来 = 能力不存在」的 fail-closed 陷阱。SDK 在启动期强制它，比让 master 侧回落更早暴露问题。

**为什么 SDK 不内置协议常量表**：内置 `http/v1` 属于内置节点的身份，SDK 面向第三方——协议集合必须可扩展，否则每加一种协议就要改 SDK 并发版。

**契约校验方式**：spec 与节点的 `kind` 一并写入 `GetStatus`；master 的 `Discover` 校验「自述 kind 与应答服务一致」（既有语义延续），spec 只校验非空与格式。

### D5. 能力清单：整体采用而非并集

**选择**：`Options.Capability *workersdk.CapabilityManifest` 语义改为**整体采用**：
- nil → 基础清单（`BuiltinCapability(CapKindListener)`，但 `worker.kind` 改为 `listener`、`worker.spec` 重写为开发者声明的协议）；
- 非 nil → 整份校验：`worker.kind == "listener"`、`worker.spec == Options.Protocol`、`ValidateCapabilityManifest` 通过，**不与内置清单合并**。

**为什么不再用「内置 ⊕ 追加」**：并集模型只能加不能减。tcp 监听器的后门若不支持注入/克隆/终端会话，内置清单里的 `host.inject`、`host.proc.kill`、`host.terminal.open` 必须能从声明中去掉，否则 MCP 工具面会为该节点暴露实际不可用的工具——AI 调用失败还是次要的，**危险操作（注入、克隆）被声明成可用是安全问题**。

**为什么不让开发者手写整份清单（禁止 nil 之外的「只写一半」）**：整份手写有漂移风险（漏声明就等于能力不存在）。所以保留 nil 的「拿基础清单」路径作为默认值，让多数节点零配置；需要裁剪的才显式给全量清单。

**对 master 侧并集规则的影响**：`EffectiveCapability` 的既有规则是「自述 spec 与内置缺省 spec 一致时取并集，否则以自述为准」。这在协议化身份下**不足以**表达裁剪：第三方节点若自声明 `http/v1`，会走并集路径，内置操作被加回自述清单。

因此把语义改为「**节点自述优先**」：节点有合法自述即以自述为准（其未声明的操作视为不支持），内置缺省清单只在节点**未自述**（`capability_json` 为空或解析失败）时作为缺省使用。

**为什么旧二进制节点不会因此丢掉能力**：并集规则原为「同 spec 取并集」，其目的是保护旧二进制节点——它们的自述清单编译于旧版 master，落后于新 master 的内置清单。并集能保护的前提是「节点自述了但内容过时」。改成自述优先后这条路没了，但旧二进制节点其实**不自述**清单（`capability_json` 为空），走「未自述 → 内置缺省」路径，天然拿到 master 的完整内置清单——保护效果不变。

**为什么不让开发者手写整份清单（禁止 nil 之外的「只写一半」）**：整份手写有漂移风险（漏声明就等于能力不存在）。所以保留 nil 的「拿基础清单」路径作为默认值，让多数节点零配置；需要裁剪的才显式给全量清单。

详见 delta：`rpc-contract` 的「WorkerStatus 增加节点能力清单字段」。

### D6. 塑形配置整条远程下发面下线

**选择**：塑形配置（`beaconprofile`）回归**监听器自己的本地配置**——内置 http_bind_worker 把它放在 `http_bind_worker.json` 的顶层 `profile` 段，由部署者自行编辑，**改配置重启监听器后生效**。随之：

- `GetProfile`/`SetProfile` 从 `sdk/listenerworker` 移除，也从 `ListenerWorkerService` 契约移除；
- master 侧的控制台接口（`/c2/worker/profile/{get,set}`）、MCP 工具（`worker.profile.*`）、审计动作（`worker_profile_set`）、前端编辑器与 `meta_json` 里的塑形摘要一并下线；
- `profile_push` 特征不再存在（`features` 只剩 `builder_v1` / `dp_key_v1`）。

**为什么**：`profile_push` 特征与 `beaconprofile` schema 都是 HTTP 控制面专属（挂载前缀、method、信封字段、padding、TLS）。把它留在通用 SDK 与通用契约里，等于告诉第三方「你也要实现一套 HTTP 塑形配置」——与协议中立直接冲突。更进一步：塑形是**节点与后门之间那一段**的形态，而这一段从头到尾不在 gRPC 控制面里；master 远程改写它，等于让 master 介入了监听器的协议实现细节。

**代价**：操作员要改塑形必须登机（或用配置管理手段）改文件并重启监听器，控制台不再有可视化编辑器。这与「http_bind_worker 是一个完整独立的 C2」定位一致——它本来就既不读 master 的配置、也不依赖 master 存活。

**保留 `Builder`（载荷编译）**：编译能力与协议无关——tcp 监听器也可以带工具链编译自己的载荷。保留它对第三方有实际价值，且它只依赖 `pkg/workersdk` 的菜单校验原语，不依赖 HTTP。

### D7. meta 分两层：家族级 `ListenerMeta` + 协议专属

**选择**：新增 `workersdk.ListenerMeta{PublicAddr, Protocol, Features, Extra}`（家族级，字段名与 `HttpMeta` 的 `public_addr`/`features` 同名，便于统一解析）；`HttpMeta` 保留（内置 HTTP 监听器继续上报控制面路由与塑形摘要）。

**master 侧的家族级消费点只有两处**：`ServerAddr`（读回连公网地址）、`supportsProfilePush`（读 `features`）。两处都只依赖 `public_addr` 与 `features` 两个同名字段 → 解析 `ListenerMeta` 时容忍未知字段即可同时吃下两种形态。

**为什么不全用 `Extra` 承载协议信息**：`public_addr` 是 master 家族级逻辑的真实依赖（生成后门时写回连地址），必须是一等字段而非 `extra` 里的某项。

### D8. 内置 http_bind_worker 保留 HTTP 身份

**选择**：内置节点的 `GetStatus` 报 `kind=listener` / `spec=http/v1`；包名 `internal/httpworker`、二进制名 `http_bind_worker`、配置名 `http_bind_worker.json`、控制面路由与塑形配置能力全部不变。

**为什么**：kind 是「节点类别」，spec 是「协议实现」。内置节点就是 HTTP 协议的监听器——类别改成 listener 后它的名字仍然准确（它监听 HTTP）。反过来，若连包名与二进制名一起改成 listener，运维手册、部署脚本、compose 服务名全部要改，收益仅是名次对齐。

### D9. 启动时比对上次生效的 profile，替代 confirm_break

**选择**：节点在启动时把当前 `profile` 与本地配置里的 `profile_applied` 快照比对，命中 `wire_break` 分类时在系统日志里列出变更字段并点明「存量载荷会失联，需重新生成并部署载荷」；随后把快照更新为本次生效值并落盘。

**为什么需要**：远程下发时代，`confirm_break` 是操作员按下确认键的那道闸——对称字段变更时节点拒绝执行，逼人先想清楚。改成本地配置后这道闸没了：改完文件重启，存量载荷直接失联，而操作员可能根本没意识到自己改的是对称字段。启动时告警把「会失联」这件事从「按下确认键时的一瞬」变成「节点启动时必然经过的一步」，无论谁改的配置、无论从哪台机器改的。

**为什么复用 `DiffClassify`**：分类判定是 `pkg/beaconprofile` 的单一来源（master 与 worker 共用同一份实现）。远程下发面下线后，这套分类的唯一消费者变成节点自身——但口径不变：同一个字段，远程下发时代归 `wire_break`，本地配置时代也归 `wire_break`。不新写第二套分类，避免两端口径漂移。

**为什么快照落在配置文件里**：节点只有一个本地状态源（`http_bind_worker.json` + 本地库）。把快照放进同一个文件，读写路径与「上次生效值」天然一致，也不必给节点库加表。快照缺失（首次启动、外部工具重写配置丢了该字段）时跳过比对，只记一次「首次记录」，不报错、不阻断启动。

**代价**：启动时会多一次配置文件写入（内容与原来相同，只多一个快照段）；首次启动或外部工具重写配置后，比对会失效一次（此后正常）。

## Risks / Trade-offs

| 风险 | 缓解 |
|---|---|
| master 与存量监听器不同批升级 → 存量节点全部失联 | master 探测失败的文案点明「旧版监听器需同批升级」；台账 kind 迁移幂等，升级后不需要重新添加节点；无滚动升级复杂度是用户确认的取舍 |
| kind 改名漏改（后端 / 前端 / 文档 / 测试夹具） | 迁移后全仓 `grep -rn "KindHttp\|kind === 'http'"` 必须零命中；`worker-registry` 与 `rpc-contract` 的 delta 把 kind 集合写成 requirement，前端按 `spec` 收窄专属面板 |
| 能力清单「自述优先」改动影响内置节点 | 内置节点自述清单本就等于内置清单（或其并集），自述优先对内置节点是恒等；旧二进制节点不自述 → 走「未自述 → 内置缺省」，不丢能力。改动点集中在 `EffectiveCapability` 一处，并有针对性测试 |
| SDK 协议必填让第三方接入门槛变高 | 错误信息直接给出格式要求与示例（`tcp/v1`）；`example_test.go` 用 tcp 协议演示 |
| 第三方声明能力清单时漏声明操作 → 工具不出现 | 沿用既有 fail-closed 语义（漏声明 = 不支持），并由 SDK 在启动期做格式校验；不引入「自动补全」——补全会重新引入 D5 要消除的误报 |
| `Extra` 字段被第三方当作万能塞子 | `Extra` 只进 meta_json 展示层，master 不解析其内容做逻辑判断（家族级只读 `public_addr`/`features`） |
| 塑形配置失去控制台编辑器，操作员改配置要登机 | 与「监听器是独立 C2」的定位一致；启动时的对称字段告警补上 confirm_break 缺失的安全网；控制台仍展示节点其它公开端点与能力特征 |

## Migration Plan

1. **台账迁移**（master 启动期，幂等）：`worker` 表 `kind='http'` → `kind='listener'`，`spec` 不变。既有 `MigrateWorkerKind("c2","http",...)` 之后追加一条迁移。无需重新添加节点、无需换密钥。
2. **协议面改名与塑形方法移除**：`pkg/proto` 服务名与文件名改名并重新生成代码；全仓引用同步。同一批里移除 `GetProfile`/`SetProfile` 两个方法与三个 Profile 消息——塑形配置回归监听器本地配置。
3. **同批升级**：master 与全部监听器节点一起发布。升级顺序不限（worker 启动不向 master 发起 RPC，二者启动顺序无关），但**master 升级后必须尽快升级监听器节点**，否则旧节点无法被探测。
4. **降级路径**：若 master 已升级而监听器未升级，操作员添加节点会得到「无法识别节点类型（目标未应答任何已实现的 worker 服务）；若该节点是旧版监听器，请与 master 同批升级」的明确提示。若只有 master 升级而监听器未升级（协议面已改名的旧节点），塑形配置的能力声明 `profile_push` 会随 `meta_json` 一并被忽略——不影响任何其它功能。
5. **塑形配置的迁移**：存量监听器的 `http_bind_worker.json` 里已有 `profile` 段，无需改动；节点首次按新版本启动时写入 `profile_applied` 快照段，之后改 `profile` 并重启即按新形态生效。存量载荷在对称字段未变时照常连通。

## Open Questions

无——五项关键取舍（kind 统一迁移、服务直接改名、塑形配置整条远程下发面下线、改动范围含 master 与前端、能力清单整体采用）已与需求方确认。
