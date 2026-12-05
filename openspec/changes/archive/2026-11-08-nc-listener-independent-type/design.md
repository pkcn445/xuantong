# Design

## Context

See `proposal.md` 的 Why。当前前端在 `web-client/src/utils/format.js` 中维护两套映射：`WORKER_TYPE` 负责单节点标签，`WORKER_CATEGORY` 负责节点类别与筛选，`nc` 与 `http` 同属 `listener`。节点管理与仪表盘都从这两套映射派生统计、筛选与类型分布；master 的 `/c2/worker/list` 已按 `kind` 返回节点，`/c2/dashboard/overview` 已返回包含 `nc` 的 `byKind`，后端不需要新的类别字段。

进行中的 `add-proxy-forward-worker` 原本也修改了节点管理与仪表盘的类别口径（三类 → 四类）。本变更改为直接以当前主规格的「三类」为基线替换为「五类」，并从 `add-proxy-forward-worker` 的 console-webui delta 移除过时的节点类型/仪表盘改动，避免两个变更归档时互相覆盖。

## Goals / Non-Goals

**Goals:**

- 前端以五个稳定类别键（`listener` / `nc` / `terminal` / `file` / `proxy`）组织节点展示，`listener` 只含 `kind=http`，`nc` 独立成类。
- 节点管理与仪表盘的统计、筛选、类型标签、详情区块使用同一套类别定义，避免两处口径漂移。
- 规格层面删除“MUST NOT 把 nc 单列”的旧约束，替换为 NC 独立类别的可验证场景。

**Non-Goals:**

- 不修改 worker 台账的 `kind` / `spec` 字段、添加/探活/移除流程、master 的 `byKind` 聚合或任何 RPC。
- 不修改控制面 API[6]、数据面 RAPI[7]、任务类型、token 传输位置、桶权限与 Beacons 模板。
- 不改变主机管理的双 Tab 结构；「受控主机」仍只选择 `kind=http`，「NC 反弹主机」仍只选择 `kind=nc`。
- 不新增侧边栏一级模块，也不调整现有七个模块的顺序。
- 不改变 `nc_worker` 的能力边界或节点详情中已有的反弹端口/终端端点展示。

## Decisions

### 决策 1：类别键用 `listener` 表示监听器类型，`kind=http` 归入其中

`WORKER_CATEGORY` 的键定为 `listener`、`nc`、`terminal`、`file`、`proxy`。`listener` 的 `kinds` 目前只含 `http`，后续新增 HTTP 类监听协议可继续纳入；`nc` 独立成类，不再与 http 合并。`workerCategoryKey(kind)` 负责 `http → listener` 的映射与未知 kind 的兜底。

备选方案是把 `http` 直接作为类别键；但用户定义的节点类型是「监听器节点」，http 只是该类型当前的协议实现，直接用 kind 作键会把类型与协议绑定，后续扩展监听协议时又要改键。

### 决策 2：五类节点使用固定名称

`WORKER_TYPE` 与 `WORKER_CATEGORY` 的展示名称固定为：`http` → 「监听器节点」、`nc` → 「NC 节点」、`pty` → 「终端节点」、`file` → 「文件管理节点」、`proxy` → 「代理节点」；短标签分别为「监听器」「NC」「终端」「文件」「代理」，用于下拉框等窄空间。

备选名称「HTTP 监听器节点 / NC 监听器节点」被否决：类型集合已经明确 NC 不属监听器节点，再在监听器节点前冠 HTTP 会让类型名与协议名混淆。

### 决策 3：仪表盘与节点管理同步拆为五类

仪表盘的类型分布饼图、类型列表与统计卡副标题都从 `WORKER_CATEGORY` 派生，因此同步拆为五类，并为 NC 分配独立颜色与图标（监听器绿色、NC 紫色、终端橙色、文件管理蓝色、代理红色）。备选方案是只改节点管理、仪表盘继续合并；这会造成同一批节点在两个页面口径不一致，不采用。

### 决策 4：规格增量使用 REMOVED + ADDED 替换整个 requirement

OpenSpec 的 MODIFIED 以 scenario 名称为身份，无法删除或重命名旧场景；直接 MODIFIED 会把「按三类汇总」「展示四类节点」等旧场景保留下来，与新口径矛盾。因此 delta 删除旧的仪表盘/节点管理 requirement，并新增五类版本的 requirement，保证归档后的主规格只保留一套一致场景。

基线选择：本变更以当前主规格的「节点管理按台账展示三类节点」为 REMOVED 目标，ADDED 落为五类版本，不依赖 `add-proxy-forward-worker` 先归档。后者的 console-webui delta 已移除过时的节点类型与仪表盘改动，后续归档只补充代理管理模块与模块数量，不会再触碰五类口径。

## Risks / Trade-offs

- [与进行中变更的 delta 重叠] → 本变更直接替换当前「三类」requirement；已从 `add-proxy-forward-worker` 的 console-webui delta 移除节点类型/仪表盘改动，归档前需确认该变更仍能通过 `openspec validate --all`。
- [统计结构变化的兼容性] → `views/worker/index.vue` 与 `views/dashboard/index.vue` 内部的统计键统一为 `listener` / `nc` / `terminal` / `file` / `proxy`；两处一起改并跑 `npm run build`，避免遗留旧的 `http` 键或把 NC 合并进 `listener` 导致统计错误。
- [颜色/图标重复] → Element 标签类型只有四种，NC 标签使用默认蓝色（空 type），仪表盘饼图使用独立的紫色；两处不共享颜色常量，需要在任务验收时目视检查。
- [规格归档可能留下旧 requirement] → 归档后检查 `openspec/specs/console-webui/spec.md` 只保留五类版本；若旧版本仍在，说明 REMOVED 未命中，需要先完成顺序依赖。

## Migration Plan

1. 确认当前主规格仍为「节点管理按台账展示三类节点」，本变更直接替换为五类。
2. 按 tasks 修改前端映射、节点管理、仪表盘与文档。
3. 跑 `npm test`、`npm run build`，并手工检查五类筛选与统计。
4. 归档本变更后复查主规格，确认旧三类 requirement 已被五类版本替换，且不存在四类残留。
5. 回滚策略：本变更不涉及数据与协议，回退前端代码并重新构建即可；规格回滚通过 OpenSpec 归档历史恢复。
