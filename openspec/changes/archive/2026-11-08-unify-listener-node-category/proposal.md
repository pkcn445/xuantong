# Proposal

## Why

控制台目前把 nc_worker 呈现为第四类节点（“NC 监听器节点”），与其真实角色不符：nc_worker 和 http_bind_worker 都是监听器节点，只是监听协议不同（HTTP 后门回连 vs 裸 TCP 反弹）。继续维持独立分类会导致：

- 节点管理与仪表盘把监听器拆成两份，操作员看到的“监听器节点”数量不完整，容量与在线情况判断失真；
- 既有 spec 的 requirement 标题已是“按台账展示三类节点”，正文却列举四类，规格自相矛盾；
- 以后每新增一种监听协议都会多出一个 UI“类型”，节点分类术语持续漂移。

不做此变更，控制台将长期以错误分类展示节点，且规格与实现继续冲突。

## What Changes

- 控制台节点分类从四类收敛为三类：监听器节点（kind=`http` + kind=`nc`）、终端节点（kind=`pty`）、文件节点（kind=`file`）；协议差异用规范标识 `http/v1` / `nc/v1` 区分，不再单列类型。
- 节点管理页：类型筛选的“监听器节点”同时匹配 http 与 nc；概览统计按三类汇总；nc 节点的类型标签显示为“监听器节点”；nc 详情中的反弹监听端口、操作员终端端点等能力保持不变。
- 仪表盘：Worker 节点统计卡、类型分布图与文案按三类汇总，nc 计入监听器节点。
- NC 反弹主机视图保留；相关文案改用协议限定表述（如“监听器节点（nc）”），不新增第四类节点。
- 前端类型映射与文档措辞同步调整（`CLAUDE.md`、`README.md`、`docs/deployment.md`、`build/README.md`）。
- 本变更不触碰协议面：不改控制面/数据面路由、任务类型、token 位置、桶权限，也不同步 Beacons 模板。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `console-webui`: 节点管理与仪表盘的节点分类展示由四类改为三类（监听器含 http/nc），协议以规范标识区分而不是独立类型。

## Impact

- 前端：`web-client/src/utils/format.js`、`web-client/src/views/worker/index.vue`、`web-client/src/views/dashboard/index.vue`、`web-client/src/components/NodeSelect.vue`、`web-client/src/views/host/index.vue`、`web-client/src/views/host/NcHostPanel.vue`。
- 文档：`CLAUDE.md`、`README.md`、`docs/deployment.md`、`build/README.md`。
- 规格：`openspec/specs/console-webui/spec.md`（经本变更 delta 合并）。
- 保持不变的边界：master 的 `byKind` 仍按 kind（http/pty/file/nc）返回，由前端归类展示；worker 台账 `kind`、`spec` 字段、五套 gRPC 服务、路由下标、任务类型、token 位置、桶权限与 Beacons 模板均不改动。
