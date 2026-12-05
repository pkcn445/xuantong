# Design

## Context

控制台已在 `console-webui` 规格中定义五类节点的展示、筛选与统计，但 `worker-registry` 只描述如何纳管现有 kind，没有规定节点类别集合本身。新增 worker 时，类别归属目前依赖提案作者自觉，缺少可引用的硬约束。

## Goals / Non-Goals

**Goals:**

- 把「玄同 1.0 固定五类节点」写成 `worker-registry` 的平台级约束。
- 明确后续新增 worker 的功能归属规则，禁止为单个 worker 新增第六个类别。
- 区分“节点类别”和“kind / 规范标识”：类别固定，类别内的实现标识可以扩展。

**Non-Goals:**

- 不新增、不修改任何 worker 实现，也不调整 master 的 kind 白名单。
- 不修改 RPC、proto、任务类型、数据库或前端代码。
- 不改变现有五类节点的能力边界；NC、代理、文件管理等能力仍由各自规格定义。
- 不为“未来可能的第六类”预留抽象或空类别。

## Decisions

### 决策 1：约束放在 `worker-registry`，展示细节留在 `console-webui`

类别集合是节点纳管与架构约束，属于 `worker-registry`；`console-webui` 已定义五类的展示行为，无需重复。两边通过 kind 映射衔接：`http → 监听器节点`、`nc → NC 节点`、`pty → 终端节点`、`file → 文件管理节点`、`proxy → 代理节点`。

备选方案是把规则只写进 `console-webui`；但那样只约束前端展示，新增 worker 仍可在台账层绕过，约束不完整。

### 决策 2：固定“类别”，不固定“kind 集合”

五类是稳定的功能分类；同一类别内允许增加新的 kind 或规范标识（例如监听器类别未来增加另一种监听协议），但不得因此新增展示类别。这样既保持架构稳定，又给协议演进留出空间。

备选方案是把 kind 集合也写死为 `http/nc/pty/file/proxy`；这会阻止同类新协议接入，和现有“按 spec 标识路由、破坏性演进新增并行服务”的版本策略冲突。

### 决策 3：无法归类时先改规范，不在运行时兜底

master 现有 kind 白名单会拒绝未知类型；本约束要求提案阶段就判定归属，无法归属时先通过 OpenSpec 扩展类别集合。备选方案是允许未知 kind 落到“其他”类别；这会重新制造第六类，明确不采用。

## Risks / Trade-offs

- [约束依赖提案评审执行] → 在 `worker-registry` 中写成 MUST，并在后续 worker 提案的 Capabilities/Impact 中要求声明归属类别。
- [类别与 kind 的边界被误读] → requirement 与 design 都明确“类别固定、kind/spec 可扩展”；实现层仍由 master 白名单与前端 `WORKER_CATEGORY` 映射共同保证。
- [与进行中的 proxy 变更重叠] → 本变更只新增 requirement，不修改现有 kind 白名单；`add-proxy-forward-worker` 归档时按其既有 delta 增加 `proxy` kind，不与本要求冲突。
