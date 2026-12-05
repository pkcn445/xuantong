# Design

## Context

见 `proposal.md` 的 Why。设计受以下既有约束：

- master 为 Go 1.20 + vendor 模式，现有依赖只有 gin/gorm/grpc/websocket；主流 MCP Go SDK 要求 Go ≥1.21，且引入后需 `go mod vendor` 与工具链升级。
- 控制台所有权限判定走 `pkg/perm` 目录 + `PermGuard`（实时解析、fail-closed）；审计走 `/api/v1` 组的中间件或显式 `h.audit`。
- worker 的能力自述已有先例：BuilderMenu（版本标识 + master 严格校验 + 旧节点回退），本设计沿用同一形态。
- `WorkerStatus.detail_json` 在 `worker-registry` 规范中被限定为「不透明、不得用于调度决策」，因此能力清单必须走独立字段。
- master.db 的迁移方式是 GORM AutoMigrate（只加列/表，不删列），新表加进 `CenterModels()` 即可。

## Goals / Non-Goals

**Goals:**

- 以最小协议足迹（一个 additive 字段 + 一个 HTTP 端点）把平台能力暴露给 AI 工具。
- 能力清单由 worker 自述、master 校验并兜底，旧 worker 不升级也能被 AI 使用。
- 删除/破坏类操作 100% 经过人工审批，审批与拦截全程可审计、可追溯。
- 权限、审计、审批三层都复用现有机制，不另造一套授权体系。

**Non-Goals:**

- 不实现 MCP 的 stdio 传输、SSE 服务端推送、sampling/roots/prompts 等非 tools 能力。
- 不做同步阻塞审批（tools/call 挂起等待人工）。
- 不做按 key 的独立权限集（权限完全跟随绑定账号）。
- 不修改 worker 本地配置结构，不改路由下标、任务类型、token 传输位置、桶权限矩阵，不触碰 Beacons 模板。
- 不做工具结果的流式返回；长结果只裁剪与提示分页。
- 不提供拦截记录清空接口（只查询）。
- 不做 MCP 专用的速率限制（沿用控制台的 4MiB 请求体上限与 TLS 形态）。

## Decisions

### 1. 手写最小 MCP JSON-RPC 层，不引 SDK

理由：Go 1.20 + vendor 无法平滑引入现 SDK；本变更只需 `initialize` / `ping` / `tools/list` / `tools/call` 四个方法与通知 202 语义，协议面小且稳定。代价是需自行维护协议版本协商与错误码映射。

备选：升级 Go 与工具链引官方 SDK——影响面远大于本需求，且 `build/docker` 与 mise 均绑定 1.20，否决。

### 2. 端点无状态、挂在 `/api/v1` 之外、用 Bearer key 鉴权

`/mcp` 与 `/api/v1` 共用 Gin 引擎（自动继承 TLS/CORS/限流/伪装页），但不挂会话中间件、不进 `AuditPermRoutes` 自检范围；鉴权完全由 16 位 key 承担，审计在工具执行路径显式写入。这样 AI 侧无需先登录换令牌，也不会把 MCP 流量混入会话面。

备选：复用登录令牌——AI 需要处理口令/刷新，且与「key 可随时移除」的最小授权模型冲突。

### 3. 能力清单放 `pkg/workersdk`，五类清单为编译期常量

清单结构与五份内置清单放 workersdk，worker 的 `GetStatus` 与 master 的兜底共用同一份常量，杜绝双写漂移；自定义 worker 可上报自己的清单，master 用同一校验器验收，失败只记录并回落，不拒绝节点（能力面是辅助信息，不应让节点失联）。

备选：清单放各 worker 进程内独立维护——五份重复实现，升级时容易漂移。

### 4. op 注册表以 master 代码为事实，清单只做「声明与描述」

执行器、所需权限、风险档、参数 schema 全部由 master 注册表定义；manifest 决定「该类型节点是否声明支持该 op」以及提供给 AI 的描述文本。manifest 中出现 master 未实现的 op 不会获得执行入口（fail-closed）。这样自定义 worker 无法通过自述清单扩大 master 的执行面。

### 5. 危险操作异步审批，记录落库

拦截时只落一条待审批记录并返回 `approval_id`，AI 轮询；批准用 `WHERE status='pending'` 的 CAS 更新保证只执行一次；过期用读时判定 + 每分钟清理协程（参考 fileworker transfer.Manager 的 janitor 形态，但记录持久化而非内存）。异步避免长连接挂起，也天然适配 MCP 的无状态传输。

### 6. key 绑定账号、密文落库、明文仅回显一次

沿用 worker 台账 `KeyCipher` 模式（`secure_key` AES 加密、`json:"-"`）；生成用全平台统一的 `util.RandomKey(16)`；校验用常量时间比较。绑定账号删除时禁用其 key，避免悬空授权。

### 7. 权限模型：新增 `mcp` 模块三档

`mcp:view` 管页面/记录查询、`mcp:op` 管审批、`mcp:danger` 管服务开关与 key 增删。审批额外要求底层业务权限点，形成「能看到 + 能批 + 有资格做」的三重约束。内置角色按既有规则扩展（operator=view+op、observer=view），admin 通配自动覆盖。

## Risks / Trade-offs

- [命令执行工具仍可执行任意命令（含删除）] → 用户已确认放行；全量审计 + 工具描述明确风险；如需更严可后续把 `host.cmd` 调为 dangerous（仅改注册表一行）。
- [默认明文部署下 key 在链路上可被嗅探] → 与控制台登录令牌同一风险面；TLS 开启即缓解，沿用现有部署指引。
- [key 被爆破] → 54^16 空间、常量时间比较、失败写系统日志；无速率限制属已知取舍。
- [审批人误批] → 参数摘要脱敏展示 + 二次确认 + 审计留痕；批准不改变 AI 原参数，避免审批内容与实际执行不一致。
- [大结果导致内存/带宽压力] → 工具结果统一 64KiB 裁剪并提示分页参数；审批参数同样截断。
- [旧 worker 无清单] → 内置缺省清单兜底，工具可用性与升级前一致。
- [服务开关关闭后 AI 侧缓存工具列表] → 每次 `tools/call` 都校验开关，关闭立即拦截。

## Migration Plan

1. 部署新 master：AutoMigrate 自动建三张 MCP 表、给 `worker` 表加列；旧记录能力清单为空 → 展示为内置缺省。
2. 逐个升级 worker：重启后 `GetStatus` 自动带 `capability_json`，master 下次探活或重新添加时刷新；无需重新添加节点。
3. 升级顺序任意（proto 为 additive，旧 master 忽略字段 10；新 master 对旧 worker 回落）。
4. 回滚：旧 master 忽略新表与字段；已创建的 key/审批记录不受影响，但旧 master 无 `/mcp` 端点。
5. 内置角色权限集在启动时由 `syncBuiltinRoles` 同步，新增的 mcp 权限点自动落到 operator/observer。
