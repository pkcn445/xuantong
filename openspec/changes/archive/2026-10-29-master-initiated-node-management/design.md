# Design

## Context

- 现行台账写入链路：三个 worker 启动时经 `workersdk.RegisterLoopAsync` 调 `MasterService.RegisterWorker`，master 的 `registry.Register` 校验 kind/name/key 后用 `secure_key` 加密密钥、按 `(kind, name)` upsert `worker` 表。
- 现行调用链路：master 每次按需拨号 `worker` 表里的 `Addr`，以该节点 `access_key` 作为 metadata `authorization: Bearer <key>`，TLS 加密但跳过证书链校验；调用结果回写 `last_seen` / `last_error`。
- 16 位接入密钥已存在：`key.txt` 内容即 `access_key`（`workersdk.AccessKeyLen = 16`），worker gRPC 服务端同时接受自身 `access_key` 与部署级 `rpc_token`。
- 三个 worker 均已实现 `GetStatus`，但 `WorkerStatus` 只有 name/kind/spec/version/计数/detail_json，没有 master 编排所需的公开端点 `meta_json`（当前只随注册请求上报）。
- 前端没有节点管理页，节点列表只被主机下拉、文件节点下拉等复用；`/c2/worker/list|probe|remove` 已存在。
- 未归档变更 `add-httpworker-standalone-mode` 给注册流程增加了 standalone 例外；本变更删除注册后该例外失去意义（见 Decisions 第 9 条）。

## Goals / Non-Goals

**Goals:**

- 台账唯一写入路径变为“操作员在前端添加节点”，且添加时用 16 位密钥现场验证身份。
- master 仅凭 IP、端口、密钥即可自动发现节点类型、名称、规范标识、版本与公开端点。
- 三个 worker 启动后不产生任何指向 master 的注册调用，并在 gRPC 监听就绪后输出可录入的 16 位密钥。
- 保持既有调用模型不变：按需拨号、用完即关、列表零 RPC、失败写回台账。

**Non-Goals:**

- 不新增凭据类型，不改变 `key.txt` / `access_key` 的格式与轮换方式。
- 不新增周期心跳、后台轮询探活或自动重连；节点状态仍按需探活。
- 不支持添加离线节点：添加必须现场探测成功（否则无法发现类型与端点）。
- 不做节点信息的手工编辑、批量导入、自动发现局域网节点。
- 不清理 `master_rpc` / `standalone` 配置字段与启动参数，仅标记废弃（清理另开提案）。
- 不改后门控制面/数据面路由下标、任务类型与内容格式、一次性 token 传输位置、桶权限、Beacons 模板。
- 不移除 `MasterService.ValidateToken`，也不改变 worker 双令牌服务端行为。

## Decisions

### 1. 复用 `access_key` 作为“16 位 key”，不引入新凭据

`key.txt` 中的 `access_key` 已经是 16 位随机串，且 worker gRPC 服务端本就接受它作为 master 调用凭据。直接复用可避免新增密钥文件、配置字段与迁移逻辑；master 侧只需把操作员录入的值按既有 `secure_key` 加密后落库。

备选：新增独立的“节点添加密钥”字段 —— 会形成两套凭据，且 worker 仍需暴露 access_key 给 master 调用，收益为零。

### 2. 通过三次 `GetStatus` 探测完成类型发现，并给 `WorkerStatus` 增加 `meta_json`

添加节点只拿到 IP/端口/密钥，master 必须先确定对方是哪类 worker。三套服务的 `GetStatus` 方法名相同但服务不同：按固定顺序（HTTP → WS → File）拨号，鉴权拦截器先用录入密钥验身；错误密钥对三个服务都返回 `Unauthenticated`，正确密钥下只有该节点实现的服务返回成功，其余返回 `Unimplemented`。因此“唯一成功的服务”即可确定 kind。

公开端点不能沿用注册请求，因此给 `WorkerStatus` 增加 `meta_json = 9`（proto3 非破坏性加字段）。worker 侧动态构造：http 用 `public_addr` + 6 条 routes；file 用 `api_addr` / `public_addr_api` / `public_addr_beacon` + 7 条 routes；ws 为空对象。动态构造而非启动时固化，是为了让 `ModConfig` 修改公开地址后，下一次探活/重新添加能拿到新值。

备选 A：新增一个所有 worker 共享的 `NodeInfoService` —— 只需一次调用、语义更直白，但要在四套服务模型之外新增第五套服务并让 SDK 装配，改动面更大；本次先用现有 `GetStatus`，后续如有更多发现字段再考虑抽服务。
备选 B：前端让用户选择节点类型 —— 与“只输入 IP、端口、密钥”的需求冲突，且仍无法避免信任错误选择。

### 3. kind 以应答服务为准，并要求自述类型一致

master 把“实际应答的服务”作为节点类型；若状态应答自述的 kind 非空且与应答服务不一致，直接拒绝添加，避免节点自述错误导致台账落错类型、后续调用全部发错服务。自述 kind 为空时按应答服务补全；名称为空、`meta_json` 无法解析时拒绝。

### 4. 添加节点是“先探测、后落库”的两段式，失败绝不写台账

处理顺序：参数校验（admin、IP 非空、端口 1–65535、密钥恰好 16 位）→ 现场探测（共享一个约 10 秒的上下文，避免前端长时间等待）→ 解析与一致性校验 → upsert。任何一步失败都直接返回可读消息，不触碰台账。

错误语义按探测结果聚合：
- 至少一个服务返回 `Unauthenticated` 且无成功 → “接入密钥校验失败”；
- 全部为连接失败/超时 → “节点不可达”；
- 有应答但类型/名称/端点不合法 → 对应的具体校验错误。

### 5. upsert 保留添加时间顺序与备注

已存在 `(kind, name)` 记录时原地更新 `Addr`、`KeyCipher`、`MetaJSON`、`Version`、`Spec`、`LastSeen`、`LastError`，保留 `Id`、`WorkerTime`、`Remark`；新记录才生成时间序。这样“缺省目标 = 最早添加”的既有语义在重复添加后仍稳定。

台账只允许两条写入路径：添加节点（全字段）与探活成功（仅自述信息 + 时间/错误字段）。删除节点后对端重启不会回册，因为没有注册调用。

### 6. 探活刷新 `meta_json` 等自述信息

`Probe*` 成功后把 `version` / `spec` / `meta_json` 一并写回；失败只写 `last_error`，不覆盖已有自述信息。这解决“节点改了公开地址但台账长期过期”的问题，也让操作员可以用“探活”作为轻量刷新手段，而无需删除重加。

### 7. `RegisterWorker` 保留为废弃拒绝桩

proto 方法保留，master 收到调用时返回 `Ack{ok:false, message:"节点注册已停用，请在前端节点管理中按 IP、端口与 16 位密钥添加"}`，不写台账。理由：旧 worker 二进制能拿到明确原因而不是 `Unimplemented`；服务方法不删除，符合项目“破坏性演进保留过渡期”的版本策略。下一轮破坏性变更再移除该方法与 `RegisterWorkerReq`。

### 8. worker 启动输出密钥的时机与稳定性

把 gRPC 监听从 `runRPC` 内部提前到 `Run` 的同步阶段：先 `net.Listen` 成功，再打印“节点名 / gRPC 监听地址 / 16 位接入密钥 / 在前端添加节点”的提示，最后启动 `Serve`。密钥来自既有的 `EnsureAccessKey`，重启不变；`-regen-key` 才轮换，并在输出中明确“需在前端用新密钥重新添加”。

密钥打印到终端属于产品要求，代价是日志泄露面扩大；运维上要求日志目录权限受控，且不随发布包分发运行日志。

### 9. 与 `add-httpworker-standalone-mode` 的关系

该变更的核心是“standalone 时跳过注册”，本变更删除注册后它没有剩余语义。处理原则：本提案基于当前主 spec 编写；若该变更先归档，实施前需按其归档后的需求标题/场景重基本 delta；若未归档，建议先放弃或归档该变更再实施。实施阶段不得同时让两份 delta 修改同一批注册要求。

`standalone` 与 `master_rpc` 字段保留解析、标记废弃，本变更后不再影响任何行为；worker 启动日志不再显示 master 地址。清理这些配置项与 `-master` / `-standalone` 参数不在本次范围。

### 10. 前端放在“节点管理”独立页面

在 RAT 管理菜单下新增页面，而不是把“添加节点”塞进主机列表页：节点是跨类型（http/ws/file）的全局资源，独立页面能同时服务添加、列表、探活与删除。列表复用 `/c2/worker/list`（零 RPC），添加调用新接口，探活/删除复用既有接口。页面不轮询，提供手动刷新。

## Risks / Trade-offs

- [三次探测增加添加耗时] → 共享约 10 秒上下文；正常节点第一跳即命中，失败时才继续尝试；前端显示加载态。
- [错误密钥与不可达的错误不易区分] → 按 gRPC 状态码聚合错误语义，返回“密钥校验失败”或“节点不可达”。
- [旧 worker 持续重试注册，日志噪音] → 废弃桩返回明确升级提示；发布说明要求 master 与 worker 同版本升级。
- [密钥打印到终端/日志] → 产品明确要求；运维要求日志权限受控；`key.txt` 仍为 0600。
- [台账与节点实际配置漂移] → 探活时刷新自述信息；地址/密钥变更仍需重新添加。
- [`meta_json` 由节点自述，可能被伪造] → 节点本身已通过 16 位密钥鉴权，且添加由 admin 发起；不做额外签名。
- [误删节点后无法自动恢复] → 删除仍需 admin，且删除后可用同一密钥重新添加；这是“取消注册”的预期代价。
- [与未归档 standalone 变更的 delta 冲突] → 在实施前先确定其归档/放弃状态，必要时重基本变更的 delta。

## Migration Plan

1. 同版本发布 master 与三个 worker；旧 master + 新 worker 或新 master + 旧 worker 均不保证可用（BREAKING）。
2. master 升级后先启动；存量 `worker` 表记录保留，已存在节点的地址与密钥密文继续有效，通常无需重新添加。
3. 逐个升级 worker：升级后不再注册，终端输出 16 位密钥；未在台账中的节点由 admin 在前端添加一次。
4. 若节点曾用 `-regen-key` 轮换密钥，升级后必须用新密钥重新添加。
5. 回滚：回退到旧版本后 worker 恢复注册；台账中手工添加的记录会被旧 worker 的注册按 `(kind, name)` upsert（若使用同一密钥），无需清库。

## Open Questions

（无。发现顺序、密钥复用、废弃桩与 standalone 变更的处理均已在上述决策中确定；若评审希望改为共享 `NodeInfoService`，需在实施前修订本设计与 `rpc-contract` delta。）
