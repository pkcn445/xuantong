# Proposal

## Why

节点管理目前把 `http` 与 `nc` 合并为「监听器节点」一个类别。两类节点的能力边界差异很大：`http` 承载后门主机与编译，`nc` 只接管裸 TCP 反弹并维护反弹主机历史，但操作员无法在节点页单独筛选、统计 NC 节点，仪表盘的节点类型分布也看不到 NC 的独立保有量与在线数。继续合并会让 NC 节点的容量与在线状态被 http 节点掩盖，排障与扩容只能逐个读取规范标识。不做的后果是节点页与仪表盘长期无法反映 NC 节点的真实规模。

## What Changes

- **节点类别由四类拆为五类，名称固定**：监听器节点（kind=http，目前只含 http 协议）、NC 节点（kind=nc）、终端节点（kind=pty）、文件管理节点（kind=file）、代理节点（kind=proxy）。
  - `web-client/src/utils/format.js`：`WORKER_CATEGORY` 的键改为 `listener` / `nc` / `terminal` / `file` / `proxy`；`listener` 只含 `kind=http`，`nc` 独立成类；五类展示名称分别为「监听器节点」「NC 节点」「终端节点」「文件管理节点」「代理节点」。
  - `web-client/src/views/worker/index.vue`：概览统计、类型筛选、类型标签与详情按五类展示；统计结构由 `{ listener, terminal, file, proxy }`（listener 合并 http+nc）改为 `{ listener, nc, terminal, file, proxy }`（listener 只含 http）。
  - `web-client/src/views/dashboard/index.vue`：节点统计副标题、类型分布饼图与类型列表按五类拆分，并为 NC 分配独立颜色与图标。
  - `web-client/src/store/index.js`、`CLAUDE.md`、`docs/deployment.md`、`README.md`、`build/README.md` 同步类别措辞。
- **后端与协议不变**：worker 台账仍以 `kind=nc`、`spec=nc/v1` 标识节点；master 的 `/c2/worker/list` 已返回 `kind`，`/c2/dashboard/overview` 已返回包含 `nc` 的 `byKind`，无需新增接口或字段。控制面 API[6]、数据面 RAPI[7]、任务类型、token 传输位置、桶权限、RPC 服务与后门模板均不涉及。
- **规格冲突（显式处理）**：当前主规格的 requirement 明确「MUST NOT 把 nc 单列为第四类」，该约束来自已归档的 `2026-11-08-unify-listener-node-category`（该变更把 nc 从独立类别并入监听器）；本变更实质是对该归档决定的反转，需要评审确认。本变更以当前主规格的「三类」为基线，直接 REMOVE 三类 requirement 并 ADD 五类版本，不依赖 `add-proxy-forward-worker` 先归档；同时已从 `add-proxy-forward-worker` 的 console-webui delta 移除过时的节点类型与仪表盘改动，五类口径统一由本变更负责，避免其后续归档时再次改名。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-webui`: 节点管理与仪表盘的节点类别由四类改为五类，名称为监听器节点、NC 节点、终端节点、文件管理节点、代理节点；`nc` 独立为「NC 节点」，`http` 仍归「监听器节点」；移除「不得把 nc 单列」的约束，补充 NC 独立统计与筛选场景。

## Impact

- **前端**：`web-client/src/utils/format.js`、`web-client/src/views/worker/index.vue`、`web-client/src/views/dashboard/index.vue`、`web-client/src/store/index.js`（注释与 getter 语义）；`NodeSelect.vue` 的类型标签随 `WORKER_TYPE` 自动更新，无需改逻辑。
- **文档**：`CLAUDE.md`（节点类型四类 → 五类）、`docs/deployment.md`、`README.md`、`build/README.md`（节点类型表与五类名称）。
- **后端 / 协议**：无改动。master 的 worker 台账与仪表盘聚合已按 kind 区分，前端仅调整归类与展示。
- **验证**：`cd web-client && npm test && npm run build`；手工检查节点管理的统计/筛选/详情与仪表盘类型分布；`openspec validate --all`。
- **风险**：与进行中的 `add-proxy-forward-worker` 存在同一 requirement 的顺序依赖，必须先归档前者；本变更不修改任何持久化数据，回退只需恢复前端代码。
