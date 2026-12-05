# Proposal

## Why

五类节点目前只落在控制台展示规格里，`worker-registry` 没有固定“节点类型集合”。后续新增 worker 时如果缺少功能归属规则，很容易为单个 worker 新增第六个类别，节点管理、仪表盘、筛选与文档口径会再次漂移，代理、NC、文件传输等下游能力也要跟着改展示。不写这条规范，五类只算一次性 UI 调整，无法约束后续架构演进。

## What Changes

- `worker-registry` 新增 requirement：玄同 1.0 的节点类别固定为五类——监听器节点、NC 节点、终端节点、文件管理节点、代理节点；当前 kind 映射为 `http` / `nc` / `pty` / `file` / `proxy`。
- 后续新增 worker MUST 按功能属性归入五类之一：监听与后门回连归监听器节点，裸 TCP 反弹归 NC 节点，终端会话中继归终端节点，文件/对象存储与传输归文件管理节点，端口转发代理归代理节点。
- 类别内允许扩展 kind 或规范标识，MUST NOT 为单个 worker 新增第六个节点类别；无法归入任一类时 MUST 先通过 OpenSpec 变更扩展类别集合。
- 不修改任何现有 requirement，不涉及代码、RPC、协议、数据库或前端实现；控制台五类展示已由 `nc-listener-independent-type` 落地。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `worker-registry`: 新增「节点类别固定为五类且后续 worker 按功能归属」requirement。

## Impact

- **规格**：`openspec/specs/worker-registry/spec.md` 新增一条 requirement，现有 requirement 不改。
- **代码 / 协议 / 数据**：无改动。
- **后续约束**：新增 worker 的提案必须声明归属类别；无法归属时必须先扩展类别集合，不能直接出现在台账或控制台。
