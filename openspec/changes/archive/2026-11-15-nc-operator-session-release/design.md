# Design

## Context

参见 `proposal.md` 的 Why。此处只记录约束设计的事实：

- nc_worker 的占用模型在 `internal/ncworker/hub/hub.go`：`CreateOperatorSession` 铸发 32 位 token 时同时把一条 `lease` 放进 `Manager.leases`（按 token 索引）并挂到 `session.pending` 上；`session.attached` 非空表示终端已挂载。
- 释放预占现有三条路径：① 凭证过期（janitor 扫 `leases`）；② WS 升级失败（`HandleWS` 里归还）；③ WS 挂载成功（`pending` 转 `attached`，lease 删除）。**没有第四条**：master 根本没连到节点时，节点侧无从得知，只能等 ①。
- 节点侧的「占用」是纯内存态（`nc_host.occupied_by` 是查询时的派生值），所以释放预占不需要任何数据库迁移。
- master→worker 的调用模型是「按需拨号、用完即关」，失败会把 `last_error` 写回台账；`rpc-contract` 已有「可选能力探测不污染节点离线原因」的要求（`UNIMPLEMENTED` 不写台账）。
- `rpc-contract` 已有「非破坏性演进 MUST 直接新增方法或字段」的约定；nc 节点自述标识 `nc/v1` 不含版本化路由语义。

## Goals / Non-Goals

**Goals:**

- 挂载失败后，占用**立即**释放（不等 `operator_ttl_seconds`）。
- 释放能力对旧 nc_worker **完全无害**：未实现时降级，不报错、不改台账、不改调用链语义。
- 凭证边界不被削弱：只有凭证持有者能释放自己的预占，且释放接口不能踢掉已挂载的终端。

**Non-Goals:**

- 不改浏览器路径（`POST /api/v1/c2/nc/session`）的语义：浏览器拿到凭证后是否接入、何时接入，节点无从得知，仍按凭证 TTL 兜底。
- 不缩短 `operator_ttl_seconds`、不改预占 TTL 策略：TTL 是「人工接入慢」的兜底窗口，调它会影响正常路径。
- 不给 nc 节点提规范标识（`nc/v1` 不变），不动能力清单 `capability_json`：释放是 master↔worker 的内部控制面调用，不是 AI 可见的业务操作。
- 不动后门控制面/数据面、路由下标、任务类型、token 位置、桶权限。
- 不做「master 崩溃后回收占用」：master 崩溃时本进程内的中转全部失效，但节点侧的预占仍等 TTL，属本次范围外。

## Decisions

### D1：释放按凭证（token）而非按主机 id

`ReleaseOperatorSession` 的入参是 `host_id` + `operator_token`，节点按 token 查 `leases`，并校验该 lease 的 host 与请求的 host 一致。

- 备选：只按 `host_id` 释放。**否决**——那样任何一次 master 调用都能踢掉另一个操作员的待接入预占，占用语义从「单占用」退化成「先到先得但可被抢」；而且无法区分「释放我自己的」与「释放别人的」。
- 代价：token 要在 master↔node 的 RPC 里回传一次。它本来就是在同一通道上返回给 master 的（`CreateNcSessionRsp.operator_token`），不引入新的信任边界；节点系统日志与 master 审计都只记主机标识与结果，不记 token。

### D2：只释放「待接入」，不碰「已挂载」

节点侧释放时要求该 lease 仍是 `session.pending`（`session.attached == nil`）。已挂载的终端占用随连接断开自然释放（`detach`），不走本路径。

- 备选：释放时把已挂载的终端也断开。**否决**——挂载成功意味着 master 的中转已经在跑，断开它会杀掉一次成功的会话；而且中转的关闭路径（close / 空闲回收）已经通过关闭 WS 释放占用，不缺这条路径。
- 代价：master 侧若在「挂载成功但连接随即异常」的场景误调释放，会拿到一条可读的「已挂载」失败——可接受，且不会造成副作用。

### D3：不提升 nc 规范标识，用 `UNIMPLEMENTED` 探测能力

新增方法是非破坏性演进，旧 nc_worker 调用返回 `UNIMPLEMENTED`。master 按既有「可选能力探测不污染节点离线原因」处理：降级、不写 `last_error`、不改变节点在线状态。

- 备选：把 `nc/v1` 提升为 `nc/v2` 并让 master 按标识路由。**否决**——`rpc-contract` 里 `file/v1 → file/v2` 的先例是「能力清单版本」需要区分，而本调用是 master 单向触发的可选兜底，master 无需在调用前知道节点是否支持；提升标识会让旧节点在台账里显示为「旧规范」，并让「旧节点直接可用」这条中转要求多出条件。
- 代价：master 无法在**调用前**区分「节点旧」与「节点真出错」，只能靠应答区分；因此释放失败不改变 open 的失败原因，只作为附加说明。

### D4：释放是「尽力而为」，不改变 open 的成败判定

master 的 open 流程：铸发凭证 → 挂载 WS → 挂载失败则调释放 → 返回失败。释放调用本身失败（超时、`UNIMPLEMENTED`、节点已下线）**不改变** open 的失败判定，只影响失败原因里那句「占用保留到凭证有效期结束」是否还成立。

- 备选：释放失败就把 open 的错误换成「释放也失败了」。**否决**——调用方真正要解决的是「为什么没挂上」，释放是善后；把善后失败顶到前面会让排障变难。

### D5：释放只发生在 AI 中转路径

master 侧只在 `nc.relay.open`（AI 中转）挂载失败时调释放。浏览器路径（`/api/v1/c2/nc/session`）不调：浏览器拿到凭证后是否接入、何时接入，master 不知道，提前释放会打断正常的人工接入。

### D6：超时与并发

- 释放调用用短超时（5 秒）：节点侧是纯内存操作，不该让 open 的失败路径被拖长。
- 节点侧释放是幂等的：重复释放同一条凭证，第二次返回「已释放或不存在」的可读失败，状态不变（不抛错、不 panic）。
- 释放与「WS 升级失败归还」「凭证过期回收」三条既有路径可能并发：三者都要求「lease 仍是 pending」才动手，节点的 `Manager.mu` + `session.mu` 已经是同一把锁序，天然串行，无需额外状态机。

### D7：协议面范围

只改 `pkg/proto/ncworker.proto`（新增方法 + 一个请求消息）+ `docs/rpc-spec.md` §3.5。**Beacons 四棵模板树与 C stager 源码树不受影响**：本次改的是 master↔nc_worker 的管理面 RPC，后门控制面 `API[6]`、数据面 `RAPI[7]`、任务类型与路由下标均不涉及。

## Risks / Trade-offs

- **[释放接口被用来踢人]** → 释放只认 token，且只释放 pending；master 是唯一持 token 的一方，且通道本身已用 TLS + access_key 鉴权。
- **[节点旧，释放无效]** → 降级路径明确：失败原因说明占用保留到凭证有效期结束；节点在线状态与台账离线原因不受影响。
- **[释放调用本身超时，拖慢 open 失败路径]** → 5 秒短超时 + best-effort 语义，最坏情况 open 的失败返回被拖长 5 秒。
- **[token 在 RPC 里回传被误记进日志]** → 节点侧系统日志只写主机标识与结果；master 侧不落 token 到审计日志（审计只记中转标识、主机与节点）。
- **[释放与挂载竞态：挂载刚成功时释放先到]** → 挂载成功的路径会把 lease 从 `pending` 转 `attached` 并从 `leases` 删除；此后释放按 D2 被拒，不会踢掉已挂载终端。
- **[中转打开失败率上升（AI 反复重试）]** → 释放让重试立刻可用，正是本变更的目标；无放大效应。

## Migration Plan

1. 升级 nc_worker（实现新方法）→ 升级 master（调用方）。顺序不限：master 先升也能跑（旧节点返回 `UNIMPLEMENTED` 走降级）。
2. 无数据迁移、无配置项、无需重新添加节点或探活，`nc/v1` 标识不变。
3. 回滚：master 回滚后不再调用新方法，nc_worker 的新方法无人调用，两端可独立回滚。

## Open Questions

无——协议形状、释放语义、降级口径与文档影响面均已在 proposal 与 specs 中定稿。
