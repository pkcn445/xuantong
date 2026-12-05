# Design

## Context

控制台的 worker 台账 `kind` 仍为 `http` / `pty` / `file` / `nc`，`spec` 为 `http/v1` / `pty/v1` / `file/v1` / `nc/v1`。`kind` 同时承担路由与能力选择职责：master 按 kind 拨号对应 gRPC 服务，后门生成器只选 http 节点编译，NC 反弹主机视图只选 nc 节点，文件页只选 file 节点。因此本次只在**展示层**收敛分类，不动 `kind` 与后端接口。详见 `proposal.md`。

## Goals / Non-Goals

**Goals:**

- 用一份前端类别映射把 `http` 与 `nc` 统一归入“监听器节点”，`pty` / `file` 保持“终端节点” / “文件节点”。
- 节点管理、仪表盘的统计、筛选、类型标签和饼图按三类呈现，nc 计入监听器。
- 协议差异保留在规范标识（`http/v1`、`nc/v1`）与 nc 专属详情/视图中，而不是独立类型。
- 类别映射集中在一处，页面不再各自硬编码四类。

**Non-Goals:**

- 不修改 worker 台账的 `kind` / `spec` 字段、master 的 `byKind` 响应结构、registry 的 kind 常量与任何 gRPC 服务。
- 不合并能力：后门编译仍只选 http 节点，NC 反弹主机视图与终端仍只选 nc 节点。
- 不删除 nc_worker、NC 反弹主机 Tab、`shell_ports` 详情或一次性终端凭证流程。
- 不新增节点 kind、不改路由下标/任务类型/token 位置/桶权限与 Beacons 模板。

## Decisions

### 1. 展示类别与协议 kind 分离

在 `web-client/src/utils/format.js` 增加类别映射（如 `WORKER_CATEGORY`），以 `listener` / `terminal` / `file` 为展示类别，每个类别声明其包含的 kind。`WORKER_TYPE` 保留 kind 到显示元数据的映射，其中 `nc` 的 label/short/color 与 `http` 一致（监听器节点）。

- 理由：`kind` 是 RPC 路由与能力边界，合并它会破坏 master 拨号、后门编译与 NC 视图的数据源。
- 备选：把 nc_worker 的身份改成 `http`。否决——`HttpWorkerService` 与 `NcWorkerService` 是两套服务，`spec` 也不同。

### 2. 统计数据在前端归并

仪表盘与节点管理的“监听器”数量 = `byKind.http + byKind.nc`；终端与文件分别取 `pty` / `file`。master 的 `/c2/dashboard/overview` 仍按 4 个 kind 返回，保持接口向后兼容与既有测试不变。

- 理由：改动面最小，统计口径由单一前端映射保证；未来若需要服务端类别，可再增量加字段。
- 备选：后端新增 `byCategory`。暂不做，避免为一个纯展示需求扩大 RPC 契约。

### 3. 筛选按类别匹配 kind 集合

节点管理的类型筛选值改为类别（`listener` / `terminal` / `file`），`listener` 同时匹配 `http` 与 `nc`。`NodeSelect` 的 `kind` 入参仍是协议 kind（`http` / `pty` / `file` / `nc`），供能力场景精确选择。

- 理由：筛选是分类行为，选择器是能力行为，两者不能共用同一个值域，否则后门生成器或 NC 视图会误选到不支持的节点。

### 4. NC 专属场景使用协议限定而非独立类别

NC 反弹主机 Tab、终端弹窗与节点详情仍保留，文案用“监听器节点（nc）”或“nc 监听器”这类协议限定表述；节点表格的类型列通过 `监听器节点 · nc/v1` 区分 http 与 nc。

- 理由：既满足“nc 也是监听器”的分类语义，又不丢失操作员在 NC 场景下对节点的辨识度。

## Risks / Trade-offs

- [http 与 nc 在列表中标签相同，操作员可能误判节点用途] → 类型单元格同时展示规范标识 `http/v1` / `nc/v1`；NC 专属视图使用协议限定文案。
- [统计归并漏算或多算] → 只允许通过 `WORKER_CATEGORY` 映射求和；验收时对比三类之和与节点总数。
- [筛选值改名导致旧值失效] → 筛选仅在前端本地状态使用，无持久化；同步修改模板与 `filtered` 计算属性。
- [文档仍出现“四类节点”口径] → 在任务中列出 `CLAUDE.md`、`README.md`、`docs/deployment.md`、`build/README.md` 的同步项，并以 grep 复核。

## Migration Plan

纯前端展示调整，无数据迁移、无接口版本切换。发布后刷新控制台即可生效；回滚只需回退前端改动，台账与 worker 不受影响。

## Open Questions

无。
