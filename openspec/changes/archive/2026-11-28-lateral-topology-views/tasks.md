# Tasks

## 1. SDK 契约与状态词表（先行，master 侧要引用）

- [x] 1.1 `sdk/lateral/states.go`：链路状态常量（pending/active/offline/closed/expired/orphaned）+ `ValidState`；`internal/httpworker/lateral/manager.go` 改引常量替换本地字符串。验证：`cd sdk && make check` + 主仓 `go test ./internal/httpworker/...`
- [x] 1.2 `sdk/lateral/hostmeta.go`：`HostLateral` 结构（自 manager.go 迁入，含 JSON 标签）+ 填充/校验助手；内置侧改 `type HostLateral = sdklateral.HostLateral` 别名并清理重复定义。验证：`go build ./...` + `sdk` 单测（结构 JSON 往返与内置 lateral_json 兼容）
- [x] 1.3 `sdk/spec/lateral-movement.md` 新章「15. 拓扑与投递视图」：数据源（ListHosts 的 lateral 字段 + ListLateralLinks，无新增 RPC）、实现者义务（叶子主机 MUST 填 LateralInfo、状态词表引 sdk/lateral 常量、depth/root 口径）、边渲染语义、投递终态来自 master 台账。验证：文档评审 + 与 `sdk/lateral` 定义逐字段比对
- [x] 1.4 `sdk/spec/rpc/listenerworker.md`：LateralInfo 与 ListLateralLinks 段补「拓扑视图消费」注记；`sdk/CHANGELOG.md` 记一条。验证：`cd sdk && make check`（rpc-manifest 无 diff）

## 2. master 投递台账

- [x] 2.1 `pkg/model/lateral.go` 新增 `LateralDelivery`（link_id 主键，Worker/ParentHostID/Target/Technique/Operator/State/Detail/AutoStart/AcceptedAt/FinishedAt），`db.go` 的 `CenterModels` 注册。验证：master 启动自建表，`go test ./pkg/model/...`
- [x] 2.2 `internal/master/api/lateral_exec.go`：`LateralExec` 受理成功后 upsert `accepted`（失败仅系统日志）；`runLateralExecPipeline` 三个终态分支回写 `succeeded/failed/timeout`（detail=失败原因行 `lateralFailureDetail(result)`，独立短超时上下文防编译超时连带）。验证：`go test ./internal/master/api/ -run LateralExec`（新增用例：受理落 accepted、三终态回写、detail 无凭据；实机补验后 detail 从「结果首行」改为「失败原因行」——0xB8 首行是投递序言）
- [x] 2.3 台账查询助手（按 link_id 批量取，供拓扑聚合用）。验证：单测覆盖空表/多行

## 3. master 拓扑聚合 API 与 hostView 修复

- [x] 3.1 `internal/master/api/topology.go` 新 handler `TopologyGraph`：并发聚合各监听器 `ListHosts` + `ListLateralLinks`（`CallListenerOptional`，失败/UNIMPLEMENTED 跳过并记名），关联投递台账，输出 nodes/edges/stats/truncated；伪节点 id=`target:<worker>:<link_id>`；节点 >500 截断；应答无任何密钥字段。验证：`go test ./internal/master/api/ -run Topology`（空图、正常图、伪节点、跳过节点、截断五个用例）
- [x] 3.2 `internal/master/console.go` 注册 `permPost(c2, "/topology/graph", api.PermHostView, h, h.TopologyGraph)`。验证：启动期 `AuditPermRoutes` 自检通过 + hostpage 风格路由测试
- [x] 3.3 `internal/master/api/host.go`：`hostView` 加 `Lateral` 字段（`json:"lateral,omitempty"`），`toHostView` 填充。验证：`go test ./internal/master/api/ -run HostPage` 补断言叶子主机 lateral 透出
- [x] 3.4 MCP 工具 `host.topology`（`mcp_tools_lateral.go`，safe/host:view，`callInternal` 复用 handler，返回精简 nodes/edges/stats + 文本摘要）；**连带**：内置操作必须进 `sdk/workersdk/capability.go` 的监听器缺省清单，否则 tools/list 不暴露。验证：`go test ./internal/master/api/ -run Mcp`（工具出现在 tools/list、调用返回拓扑、按既有口径写 `mcp_tool_call` 审计、统计计数）

## 4. 前端：拓扑 Tab

- [x] 4.1 `src/api/topology.js`：`fetchTopologyGraph(worker)`。验证：lint + 单测 mock
- [x] 4.2 `src/components/TopologyGraph.vue`：监听器下拉 + 刷新 + 30s 自动刷新（Tab 激活时）+ 统计条 + 图例 + 空态；`BaseChart` 渲染 graph series（节点色/边线型/伪节点样式/tooltip 详情/节点点击跳 `/host/:id`）；响应式适配。验证：`TopologyGraph.spec.js`（数据变换 + 骨架 DOM 断言，jsdom 不渲染 canvas）
- [x] 4.3 `src/views/host/index.vue` 第三个 `<el-tab-pane label="网络拓扑" name="topology" lazy>`。验证：组件测试 + `npm run test:e2e`（page.route 拦截 `/c2/topology/graph` 断言 Tab 出现、请求发出、节点标签渲染）

## 5. 前端：进程树

- [x] 5.1 `src/api/normalize.js` 加 `buildProcessTree(rows)`（PPID 建树、孤儿根、按 PID 排序、环保护）与祖先链计算纯函数。验证：Vitest 单测（普通树、孤儿根、PPID 环、空快照）
- [x] 5.2 `src/components/ProcessBrowserDialog.vue`：列表/树切换（v2 默认树、旧格式禁用并提示）、后门进程链高亮与自动展开、树模式搜索保留祖先、树视图无行级操作并提示。验证：更新 `ProcessBrowserDialog.spec.js`（树渲染、高亮链、旧格式降级、搜索祖先）
- [x] 5.3 后门 PID 透出：master `hostView.current_process` → 前端 `hostView.pid` → 进程浏览器 `host.pid`（既有链路，无需改 prop），树视图据此高亮后门进程链。验证：组件测试断言 `beaconChain` 含后门 PID 与其祖先

## 6. 文档与门禁

- [x] 6.1 `docs/mcp-tools.md` 加 `host.topology` 映射行，工具计数 110→111、路由 109→110；CLAUDE.md 同步（主机管理三 Tab、master 库 `lateral_delivery`、MCP 计数、拓扑/进程树一句能力描述）。验证：与 `internal/master/console.go` 路由数、`mcp` 注册数 grep 比对一致
- [x] 6.2 全量门禁：`go build ./... && go test ./...`（主仓）；`cd web-client && npm run lint && npm run test && npm run test:e2e`；`cd sdk && make check`；`openspec validate --all`。验证：全部通过
- [x] 6.3 `docs/verification-2026-11-28-lateral-topology-views.md` 验证 runbook（本机 Linux 段 + Windows 实机全量段，含环境准备、逐步命令、预期 API JSON/UI 断言、失败排查），交外部 AI agent 执行并回填。验证：文档评审（步骤可独立复现）

## Workflow follow-up

- 实机验证回填后 `/opsx:archive 2026-11-28-lateral-topology-views`（合并 delta 回基线规格）
- 归档后按 memory 惯例 grep 基线旧标识，确认四个 delta 的 requirement 落位
