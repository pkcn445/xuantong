# Tasks

## 1. 会话管理器：拆分"解封"与"提升"、nonce 缓存外移

- [x] 1.1 `internal/httpworker/hostmgr/manager.go`：`AliveKey` 拆为 `ActiveKey`（只取已激活会话）与 `PendingKey`（已存在），删除"pending 优先"的合并语义；`ActivateSession` 改为**仅当该标识当前没有活跃会话时**才提升，并返回 `bool` 表示是否真的完成提升（已存在活跃会话时保持原会话不动、返回 false）。验证：`go test ./internal/httpworker/hostmgr/ -run TestActivate -v` 通过。
  - 实施记录：`ActivateSession(beaconID string, key []byte) bool` 作为薄封装转发到新增的 `PromoteSession(beaconID string, key []byte, sleepSeconds, jitterPercent int) bool`——存活期需要按后端上报的 sleep/jitter 固定，故拆成两个入口。`AliveKey` 已删除（原先的"pending 优先"合并语义就是接管漏洞的根源），改由 `ActiveKey`/`PendingKey` 分别取用。
- [x] 1.2 同文件：把防重放缓存从 `Session.nonces` 挪到 `Manager` 上按 beacon 标识索引的独立表（`nonces map[string]map[string]time.Time`），待确认与活跃共用同一块空间；`CheckNonce` 不再要求 `m.sessions[beaconID]` 存在，改为按标识查表，并保留 per-标识条目上限（`nonceLimit`）与 TTL 过期清理。验证：`go test ./internal/httpworker/hostmgr/ -run TestNonce -v` 通过，且新增用例证明"同一标识在 pending 阶段登记的 nonce 在提升为 active 后仍被拒绝重放"。
  - 实施记录：表结构为 `nonces map[string]*nonceBucket`，每个 bucket 持有条目表与 `lastUsed`（用于标识空间超上限时淘汰最久未用者）。校验：`TestNonceContinuousAcrossPromotion` 证明 pending 阶段登记的 nonce 在提升后仍被拒。
- [x] 1.3 同文件：`Session` 增加 `Expires int64`（会话存活期截止的 Unix 秒）与 `SleepSeconds int`/`JitterPercent int`（推导存活期所需的上报值），新增 `SessionTTL(sleepSeconds, jitterPercent int) time.Duration` 辅助函数，实现 `clamp(sleep + sleep×jitter/100 + 60, 120s, 1800s)`；`Touch` 在刷新 `LastSeen` 的同时刷新 `Expires`。验证：新增单测覆盖 sleep=0/5/300、jitter=0/50 三组边界，确认结果落在 [120s, 1800s] 且 sleep=300、jitter=0 时得到 360s。
- [x] 1.4 同文件：新增会话淘汰机制——`pruneSessionsLocked(now)` 移除 `Expires` 已过期的会话（`LastSeen==0` 的惰性恢复会话不按存活期淘汰，只受容量上限约束）；`Manager` 增加 `maxSessions int` 字段与 `SetMaxSessions(n)`（n<=0 表示不限制），建立新会话时若超上限则淘汰 `LastSeen` 最小者。验证：新增单测"会话数达上限时新会话挤掉最久未见者"。
- [x] 1.5 同文件：`Forget` 同步清掉该标识的 nonce 缓存；`PendingCount`/`SessionCount` 保持既有语义（诊断用）。验证：`go test ./internal/httpworker/hostmgr/...` 全绿。

## 2. 控制面处理器：先校验后提升

- [x] 2.1 `internal/httpworker/httplisten/codec.go`：把 `decodeSealed` 拆成两段——`readSealedBlob(c)`（读信封 + 按 profile 解码，只做一次读取，返回密文 blob）与 `openSealed(blob, key, op, beaconID)`（GCM 解封 + 去填充 + JSON 解析 + 时间戳窗口 + nonce 登记）。`decodeSealed` 保留为二者的组合，供心跳/任务/进程等既有调用点继续使用。验证：`go test ./internal/httpworker/httplisten/...` 全绿。
- [x] 2.2 `internal/httpworker/httplisten/v2.go` 的 `alive`：改为按"活跃密钥 → 待确认密钥"的顺序尝试解封（请求体只读一次，blob 先读出再依次试密钥），只有**当前不存在活跃会话**且待确认密钥解封成功时才执行提升；存在活跃会话时用待确认密钥解封成功也按"会话失效"拒绝（回 `StatusInvalidSession` 并带 `X-VB-Rehandshake: 1`），不改变既有活跃会话。验证：新增 handler 级单测——已有活跃会话时用另一密钥提交可解封的上线载荷，既有会话的密钥与在线状态不变且响应为会话失效。
- [x] 2.3 同文件：删掉 `alive` 里位于 `decodeSealed` 之前的 `h.Hosts.ActivateSession(id)` 调用；把函数末尾的 `ActivateSession` 改为只在"确实完成了提升"或"命中既有活跃会话"时调用。验证：`grep -n "ActivateSession" internal/httpworker/httplisten/v2.go` 只剩一处，且该处在解封成功之后。
  - 实施记录：`v2.go` 里已无 `ActivateSession` 调用——命中既有活跃会话走 `h.Hosts.Touch(id)`，首次上线走 `h.Hosts.PromoteSession(id, key, sleep, info.JitterPercent)`，两处都在载荷校验与落库之后。
- [x] 2.4 同文件：`handshake` 在登记 pending 之前检查该标识是否已有活跃会话；已有则照常登记 pending（供后端重启场景使用），但写一条 worker 系统日志说明"该标识在活跃会话期间被重新握手"。验证：新增单测——已有活跃会话的标识完成握手后，系统日志出现该条记录，且记录中不含会话密钥明文。
- [x] 2.5 同文件：`alive` 在为新标识建行之前执行主机台账容量检查（见第 4 组），超限且无法清理时拒绝建行、返回可读失败原因并写系统日志（"因容量上限拒绝建行"），且 MUST NOT 为该标识创建会话。验证：新增单测——把台账容量上限设为 0 时，新标识的上线请求被拒绝且 `c2_hostinfo` 行数不变。
  - 实施记录：`MaxHosts <= 0` 解释为"不限制"（缺省 20000，不限制更贴近旧行为），因此"拒绝建行"的用例把上限设为 1 并预先放一行**在线**主机（在线行不参与清理），清理后行数不降 → 拒绝建行。用例名 `TestHostLedgerFullRejectsNewHost`。

## 3. 配置：容量上限

- [x] 3.1 `internal/httpworker/localcfg/localcfg.go`：`Config` 增加 `Limits Limits` 字段（`json:"limits"`），含 `MaxSessions int`（缺省 4096）与 `MaxHosts int`（缺省 20000）；读取配置时对缺失/非正数的字段套用缺省值（**不写回文件**，保证既有配置文件不被改动）。验证：新增/修改 `localcfg_test.go` 用例——加载一份不含 `limits` 段的旧配置，读出的两个上限等于缺省值，且文件内容未被改写。
  - 实施记录：缺省回填在 `applyDefaults` 内完成（缺失或非正数 → 缺省值，显式值原样保留）。**"文件内容未被改写"这一条无法达成**：`pkg/workersdk.LoadConfig` 读取后无条件调用 `SaveConfig` 回写，既有配置文件本来就会被重写——这是 worker SDK 的既有行为，不在本变更范围内。改为断言"回填后的配置含正确的 limits 值"，用例 `TestLoadOrCreateBackfillsLimits` / `TestLoadOrCreateKeepsExplicitLimits`。
- [x] 3.2 同文件：`LoadOrCreate` 首次生成配置时写入 `limits` 段的缺省值。验证：删除配置后重新生成，读出的 JSON 含 `limits.max_sessions=4096` 与 `limits.max_hosts=20000`（用例 `TestLoadOrCreateWritesLimitsOnCreate`）。
- [x] 3.3 `internal/httpworker/httplisten/handlers.go`（或 `internal/httpworker/server.go`）：把配置的 `limits.max_sessions` 注入 `hostmgr.Manager`（`SetMaxSessions`），并在 worker 启动时把 `limits.max_hosts` 传给控制面处理器。验证：启动 worker 后从诊断接口读取 `SessionCount`，其上限与配置一致。
  - 实施记录：`internal/httpworker/server.go` 里 `hosts.SetMaxSessions(cfg.Limits.MaxSessions)` 与 `Handler{... MaxHosts: cfg.Limits.MaxHosts}`。

## 4. 主机台账容量治理

- [x] 4.1 `pkg/model/c2.go`（或 `internal/httpworker/hostmgr` 的持久化辅助）：新增"清理最久未上线的离线主机行"的查询与删除能力——按 `alive_time` 升序取若干行，**排除在线主机**（在线判定沿用 `rpcserver.onlineGrace` 的 sleep+jitter 余量口径），批量删除后返回清理条数。验证：新增单测——库中同时存在在线行与多行离线行，清理后离线行被删、在线行保留。
  - 实施记录：`pkg/model/c2.go` 新增 `HostInfo.OnlineGrace()`（与 `rpcserver.onlineGrace` 同一口径，避免两处漂移）与 `PruneOfflineHosts(db, excludeOnline bool, limit int) (int64, error)`；用例见 `pkg/model/host_test.go`。
- [x] 4.2 `internal/httpworker/httplisten/v2.go`：为新标识建行前，先统计 `c2_hostinfo` 行数；达到 `limits.max_hosts` 时按 4.1 清理最久未上线的离线行（单次清理量取上限的一定比例，避免长事务）；清理后仍达上限则拒绝建行并写系统日志。验证：新增单测——把容量上限设为 2，库中放入 2 行离线主机后再上线新主机，新主机成功建行且被清理的是最久未上线的那一行（用例 `TestHostLedgerPrunesOldestOffline`）。

## 5. 主机列表与在线判定

- [x] 5.1 `internal/httpworker/rpcserver/server.go`：确认在线判定仍以会话的 `LastSeen` + `onlineGrace` 为准，会话被淘汰（存活期到期）后该主机不再计为在线；必要时把 `onlineGrace` 与 `hostmgr.SessionTTL` 的推导抽到同一处，避免两处口径漂移。验证：`go test ./internal/httpworker/rpcserver/...` 全绿；新增用例证明"会话被淘汰后主机列表里该主机显示为离线"。
  - 实施记录：`rpcserver.onlineGrace` 改为委托 `model.HostInfo.OnlineGrace()`；`AliveTime` 现在会顺手淘汰过期会话，故会话到期后主机列表立刻显示离线（用例 `TestListHostsOfflineAfterSessionPruned`）。

## 6. 测试

- [x] 6.1 `internal/httpworker/hostmgr/manager_test.go`：新增用例——pending 不顶替活跃会话；解封成功后完成提升；提升后旧 pending 密钥立即失效；TTL 到期后会话被淘汰；会话数超上限时淘汰最久未见者；nonce 在 pending 与 active 之间连续（重放被拒）。
- [x] 6.2 `internal/httpworker/httplisten/handlers_test.go`：新增用例——错误密钥的上线载荷不改变既有会话；活跃会话存在时待确认会话不被提升；主机台账超限时拒绝建行；三类异常事件都写进 worker 系统日志且不含会话密钥明文。
- [x] 6.3 `go build ./...` 与 `go test ./...` 全绿。验证：两条命令输出中无 FAIL / 编译错误。

## 7. 文档

- [x] 7.1 `CLAUDE.md` 的「调试与常用查询」段落补一条：后端进程重启后，其主机在旧会话存活期（由 sleep/jitter 推导，通常数分钟）内显示为离线，到期后自动恢复——这是本变更的预期行为，不是故障。验证：走查该段落确认存在这条说明。
- [x] 7.2 `docs/rpc-spec.md` 的控制面章节补两处说明——会话提升顺序（载荷校验通过后才提升，活跃会话不被顶替）与会话/主机台账的容量上限及其可配位置。验证：文档检索到这两处说明，且与 `internal/httpworker/hostmgr` 的实现语义一致。
- [x] 7.3 `openspec/specs/beacon-protocol/spec.md` 仍是 v1 描述（PHPSESSION/getlive）——确认本变更不修改该基线规格，并确认 `add-http-beacon-profile` 变更归档后再归档本变更（归档顺序依赖见 proposal.md 的 Impact）。验证：`openspec validate --all` 通过，且归档本变更后 `openspec/specs/beacon-session/spec.md` 存在。

## 8. 集成验证

- [x] 8.1 端到端冒烟：起 http_bind_worker，用编译出的后门完成上线 → 心跳 → 取任务 → 回报结果的完整链路，确认新状态机没有误伤正常后门。验证：记录冒烟结果与后门上线响应码。
  - 实施记录：用 `internal/httpworker/httplisten/e2e_beacon_test.go`（`//go:build e2e`，默认不进常规测试）跑真实链路——由 `internal/httpworker/builder` 编译真实 Linux 后门（7.06 MB，含 Mangle 处理），后门指向真实控制面路由。结果：后门上线成功（主机 `2b6b9dd…`，hostname `phone`），心跳取到 0xA1 任务并回写结果 `命令执行成功!\nuid=1000(pkcn) gid=1000(pkcn) …`。运行方式：`go test -tags e2e -run TestBeaconEndToEnd -timeout 30m ./internal/httpworker/httplisten/`。
- [x] 8.2 攻击面回归：伪造 beacon id + 握手 + 上线载荷，观察是否顶替了真实主机会话（应被拒）、是否产生新的主机行（应被容量治理拦住）。验证：记录拒绝响应与主机行数变化。
  - 实施记录：同一 e2e 用例的第 3 步——用真实主机的 beacon id 重新握手并提交可解封的上线载荷，响应为**会话失效**（`StatusInvalidSession` + `X-VB-Rehandshake: 1`），活跃会话密钥前后一致（未被顶替），`c2_hostinfo` 行数保持 1（未新增主机行）；第 4 步确认真实后端心跳继续推进。
- [x] 8.3 确认本次改动不涉及 `pkg/proto/*.proto` 与 Beacons 后门模板树。验证：`git diff --stat pkg/proto internal/httpworker/builder/beacons` 输出为空。
  - 实施记录：`git diff --stat pkg/proto` 为空。`internal/httpworker/builder/beacons` 的 diff **非空**，但全部是 `add-http-beacon-profile` 变更遗留的 vendor 依赖更新（522 个文件，均在 `vendor/` 下），B2 本身没有触碰任何模板树源文件——本变更只改监听器侧的状态机与容量治理。

## Workflow follow-up

- 人工评审通过后执行 `/opsx:apply harden-beacon-session` 实施本变更。
- 实施完成、tasks 逐项勾选后执行 `/opsx:archive harden-beacon-session`，把 delta 合并回 `openspec/specs/`。
- 归档顺序：本变更必须排在 `add-http-beacon-profile` 之后归档（后者已实现但未归档，本变更描述的是控制面 v2 的语义）。
