# Design

## Context

横向数据已齐备且形态固定：`HostInfoMsg.lateral`（proto 字段 20，监听器 `toProto` 从 `c2_hostinfo.lateral_json` 反序列化填充）与 `ListLateralLinks`（可选方法，`LateralLinkMsg` 含 technique/state/depth/last_error）覆盖图的全部节点与边；进程 v2 快照（`process_json` + `current_process`）覆盖进程树。约束：master 不持任何数据面密钥（本变更不触碰）；协议零改动（不加 proto 方法、不动路由下标/任务类型/桶权限）；SDK 模块不引 gorm/websocket 依赖。已知缺口两处：0xB8 终态只写审计文本（不可机器消费）；master `hostView` 不透出 `lateral`（前端 `normalize.js` 已期待，`LateralDialog` 叶子横幅是死代码）。

## Goals / Non-Goals

**Goals:**

- 拓扑/进程树/投递视图全部由**既有数据**驱动：master 侧聚合，节点侧零改动
- 投递终态结构化：master 本地表，受理与终态两个写入点，与审计双轨
- 第三方监听器实现 LateralProvider 后**自动**出现在拓扑图（契约写进 sdk/spec，零新增 RPC）
- 全仓唯一的链路状态词表与主机横向元数据结构落在 `sdk/lateral`

**Non-Goals:**

- 不做图上编排（建链/投递/关闭仍走既有入口）
- 不做报告导出、平台级凭据库、UAC/票据、多跳编排
- 不把内置监听器的链路台账/中继实现搬进 SDK（用户已选轻量深度）
- 进程树不承载行级操作；不给 SDK 加任何依赖
- 不做实时推送（拓扑为轮询刷新，与既有拉取式心跳模型一致）

## Decisions

### D1: 拓扑在 master 聚合，而非新增节点侧 RPC

新增 `GetTopology` 之类 RPC 能让节点自组图，但节点视角只有本树，跨监听器总图仍要 master 拼；且每加一个可选方法就多一处 conformance/workercheck/降级路径。既有 `ListHosts`（必选）+ `ListLateralLinks`（可选，横向节点已实现）足以在 master 拼出全图。**代价**是聚合要拨号每个监听器——按需拨号、8 秒超时、并发调用各节点，与 `/c2/lateral/list` 同款；节点不可达跳过并注明，不写离线原因（可选能力探测不污染台账）。

### D2: 投递终态用 master 结构化台账，而非解析审计文本

审计 content 是给人读的中文句子（「横向投递 <id>（…）：投递成功」），按子串/正则解析会随后续措辞调整而碎。新表 `lateral_delivery`（link_id 主键）由 `LateralExec`（受理点）与 `runLateralExecPipeline`（三个终态分支）写入，detail 取 `lateralFailureDetail(result)`——即结果中的失败原因行（首条含「失败」的行，缺省回落末行；实机 0xB8 结果首行是投递序言，直接取首行会把「开始：…」当结论），与审计同口径、天然脱敏（0xB8 结果不含凭据）。**备选**是给 `LateralLinkMsg` 加 last_error 复用——被否：last_error 语义是链路/中继故障，投递失败刻意不连坐（链路留 pending 供重试），混用会把「可重试」和「已终态」搅在一起。manual 建链不写台账（它没有投递语义）。

### D3: 子级未接入的链路用目标伪节点，而不是隐藏

投递进行中/失败待重试是操作员最关心的状态，隐藏会让 pending 边凭空消失。伪节点 `kind=target`、id 取 `target:<worker>:<link_id>`（避免不同链路同目标地址时的 id 冲突——同一目标地址允许多次投递），label 显示目标地址。叶子接入后链路边的 target 切到真实子级主机 id，伪节点随之消失（无边的伪节点不输出）。

### D4: 聚合上限与截断语义

监听器上限 20000 台主机，全量聚合在大库上是灾难。上限 500 节点：超出时**不返回半张图**（半图会被误读成真实拓扑），置 `truncated=true` + message 提示按监听器过滤；stats 仍返回全量计数（计数在截断前算）。500 内的部署（当前实际规模）无感。

### D5: 进程树在前端构建，后端不改

`process_json` v2 已到前端（`parseProcessSnapshot`），建树是纯视图变换（PPID 映射 + 孤儿根 + 环保护），放后端只会多一条没必要的路由。后门自身 PID 用 `current_process`（hostView 已有）。**取舍**：MCP 不加进程树工具——AI 已可用既有进程列表工具拿到原始快照，树是它的呈现形式。默认视图：v2 可用默认树（对齐 CS 肌肉记忆），旧格式禁用树并提示。

### D6: SDK 同步 = 契约文档 + 零依赖助手，不动示例

- `sdk/lateral/states.go`：状态常量 + `ValidState`——全仓唯一词表，内置 `internal/httpworker/lateral` 改引（消灭魔法字符串；SDK 模块无新依赖）。
- `sdk/lateral/hostmeta.go`：`HostLateral`（现内置实现 manager.go 里的结构搬进 SDK，内置侧 type alias）+ 填充校验助手——第三方实现 LateralProvider 时按同构格式落主机元数据，master 拓扑才能渲染。
- `sdk/spec/lateral-movement.md` 新章「拓扑与投递视图」写清数据契约；`sdk/spec/rpc/listenerworker.md` 补注记。
- **不动** `sdk/examples/listener-tcp`：SDK 启动校验要求 LateralProvider ⇒ Builder，示例无工具链，加了反而起不来。

### D7: UI 挂主机管理第三个 Tab，复用 `BaseChart`

权限沿用 `host:view`（拓扑是主机域数据，不开新权限点；侧栏 10 模块不变）。ECharts 走既有 `BaseChart.vue` 封装（已处理 resize 重建与折叠/断点联动）；`import * as echarts` 全量引入，graph series 可用。边线型映射：active 实线 / pending 虚线 / closed·expired·orphaned dotted + 降透明度；节点色：online 绿 / offline 灰 / orphaned 警示色；target 伪节点圆形虚线边框。

### D8: MCP `host.topology` 走 callInternal 复用执行器

与既有工具同款：`h.callInternal` 调 `/c2/topology/graph` handler，safe 档直接执行。返回精简字段（不回 last_error 之外的自由文本？——last_error 本就是公开元数据，保留）。按项目口径新受保护路由必须有对应工具，`docs/mcp-tools.md` 映射表同步、计数 110→111。

**能力清单的连带约束**：master 内置操作 MUST 在对应类型的内置缺省清单里声明，否则 `tools/list` 不会暴露它——`host.topology` 因此要加进 `sdk/workersdk/capability.go` 的监听器缺省清单（listener 类型）。**审计口径**：MCP 工具调用一律写 `mcp_tool_call` 审计（既有治理面），「只读不入审计」指的是**控制台 HTTP 只读路由**（如 `/c2/lateral/list`），两者不混。

## Risks / Trade-offs

- [聚合拨号放大：N 个监听器 × 2 次 RPC × 30s 自动刷新] → 并发拨号 + 8s 超时 + 跳过失败节点；刷新间隔取 30s，且 Tab 懒加载、离开页面停止轮询。
- [`lateral_delivery` 与审计可能短暂不一致（台账写失败）] → 台账写入失败只记系统日志不改变受理语义；视图以台账为准、审计仍在，可人工比对。
- [ECharts graph 在数百节点下 force 布局卡顿] → 500 节点截断护栏兜底；layout 可退化为按深度分层定位。
- [树视图大快照（数百进程）渲染压力] → el-tree 懒展开（只默认展开后门链），搜索按需过滤。
- [伪节点 id 方案若未来允许多 worker 同目标混淆] → id 绑 worker+link_id，天然唯一。
- [前端构建产物需重新内嵌 master] → 既有 frontend→backend 顺序构建，无额外动作。

## Migration Plan

1. 先升 master（新表自建、新路由、hostView 补字段——全部 additive，旧前端不受影响）；http_bind_worker 与前端随后任意时点升级（改引 SDK 常量无行为变化；新 Tab 随前端内嵌）。
2. 回滚：还原 master 二进制即可——`lateral_delivery` 表留存无害，无协议/数据破坏；前端回滚后 Tab 消失。
3. 老监听器（未实现链路方法或旧版本）：聚合时跳过并注明，无需升级即可让主机节点进图（链路边缺失）。

## Open Questions

（无——聚合口径、伪节点 id、截断阈值、默认视图均已定，剩余为实现细节。）
