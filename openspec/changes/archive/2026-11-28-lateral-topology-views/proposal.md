# Proposal

## Why

横向链路（0xB6/0xB7）与一键投递（0xB8）的数据与编排已实机跑通，但呈现只剩 `LateralDialog.vue` 里的表格：操作员在多父级、多叶子的横向作业中无法一眼看清「谁经谁上线、投递推进到哪一步、失败在哪」，对 CS 的 Pivot Graph / 进程树 / 投递拓扑差距（差距文档 §12.3、P2-4）一直没有补。同时 0xB8 的终态只写进执行日志的**文本**里，任何视图或 AI 都无法可靠地机器消费；第三方监听器开发者也无从知道自己的链路数据会被控制台如何呈现。不做下去：横向规模一上来链路状态只能人肉拼表格与日志，投递结果无法回溯成结构化资产，SDK 使用者要靠猜。

## What Changes

- **master 新增结构化投递台账**：新表 `lateral_delivery`（`accepted / succeeded / failed / timeout` 四态），`POST /c2/lateral/exec` 受理成功即落 `accepted`，后台投递管线的三个终态分支回写终态与脱敏结论；审计日志照旧双轨。仅覆盖 technique=psexec/ssh 的一键投递，manual 建链不写。
- **master 新增只读拓扑聚合 API**：`POST /c2/topology/graph`（`host:view`）聚合各监听器的 `ListHosts`（含 `lateral` 元数据字段 20）+ `ListLateralLinks`（可选方法，失败节点跳过）+ 本机投递台账，输出 `nodes / edges / stats / truncated`；子级未接入的链路指向目标地址伪节点。
- **控制台主机管理新增第三个 Tab「网络拓扑」**：ECharts 关系图（force 布局、可缩放拖拽），节点按在线/孤儿着色，边按链路状态区分线型（active 实线、pending 虚线、closed/expired/orphaned 点线），投递伪节点虚线呈现，节点点击跳主机详情；带监听器过滤、刷新与统计条。
- **进程浏览器新增树视图**：按 PPID 建树（孤儿 PPID 为根、环保护），高亮后门进程（`current_process`）及其祖先链并自动展开，搜索命中保留祖先；v2 快照可用时默认树视图，旧格式回落列表并说明；注入/克隆/终止等行级操作保留在列表视图。
- **MCP 新增 safe 工具 `host.topology`**（`host:view`，直接执行）：返回节点/边摘要与文本汇总，复用 `/c2/topology/graph` 执行器。
- **修复既有缺口**：master `hostView` 补 `lateral` 字段——前端 `normalize.js` 早已期待 `item.lateral`，`LateralDialog` 的「本机为内网主机」横幅今天是死代码。
- **SDK 契约同步**：`sdk/lateral` 新增链路状态常量与 `HostLateral` 主机元数据助手（全仓唯一一份，内置实现改引 SDK 定义）；`sdk/spec/lateral-movement.md` 新章「拓扑与投递视图」与 `sdk/spec/rpc/listenerworker.md` 注记明确数据契约——**第三方实现 LateralProvider 即自动出现在拓扑图**，无新增 RPC。
- **协议零改动**：无 proto 变更、无路由下标/任务类型/token 位置/桶权限变更、不动后门模板树；不触发「proto + rpc-spec + Beacons 三处同步」。

## Capabilities

### New Capabilities

（无——全部落在既有能力域内）

### Modified Capabilities

- `lateral-movement`: ADDED「master 维护一键投递的结构化投递台账」（受理与终态回写、脱敏边界、与审计双轨）与「拓扑视图的聚合查询与数据契约」（`/c2/topology/graph` 聚合口径、伪节点与截断护栏、SDK 实现者填充 `LateralInfo` 的义务与状态词表）
- `process-browser`: ADDED「进程树视图与后门进程链高亮」（PPID 建树、祖先链高亮、搜索语义、旧格式降级、行级操作留列表视图）
- `console-webui`: ADDED「主机管理提供网络拓扑视图」（第三个 Tab、图渲染与交互、权限沿用 `host:view`）
- `mcp-service`: ADDED「网络拓扑 MCP 工具」（`host.topology`，safe 档、只读、不落审批）

## Impact

- **进程与代码**：master（`pkg/model` 新表 + `internal/master/api` 新 topology handler、lateral_exec 台账写入、hostView 补字段、MCP 注册、`console.go` 路由）、http_bind_worker（仅改引 `sdk/lateral` 常量/类型，无行为变化）、web-client（新 Tab、新组件、进程树）。
- **协议面**：控制台 HTTP 新增一条只读路由；进程间 RPC、控制面、数据面、后门模板全部不变。
- **SDK**：`sdk/lateral` 两个新文件（零新依赖）、`sdk/spec/` 两份文档与 `sdk/CHANGELOG.md`；`rpc-manifest.json` 不变（无 proto 改动）。
- **数据库**：master 库新增 `lateral_delivery` 表（`CenterModels` 迁移，重启自建）。
- **权限与审计**：复用 `host:view`，无新增权限点；拓扑查询只读不入审计；投递终态审计 + 台账双写，台账 detail 与审计同口径脱敏（不含凭据/路由/摘要）。
- **文档**：`docs/mcp-tools.md` 映射表与工具计数、CLAUDE.md（主机管理三 Tab、master 库表清单、MCP 工具数）、`docs/verification-2026-11-28-lateral-topology-views.md` 实机验证 runbook（交外部 AI agent 执行）。
