# Proposal

## Why

「MCP 服务管理」页目前只有服务开关与统计、key 管理、拦截与审批记录三个区块：能看到 MCP 服务开没开、有多少待审批、累计拦截了多少次，但看不到 AI 到底调了哪些工具、成功率多少、哪类操作在稳定失败。执行日志里确实有 `mcp_tool_call` 审计行，可那是全平台共用的变更流水，操作员得自己去「执行日志」页按动作筛选再人工归并，才能拼出一张 MCP 调用画像，既拿不到按天/按工具的聚合，也无法一眼看出失败集中在哪。

不做的后果：接入 MCP 的 AI 工具一旦开始失败（参数写错、绑定账号缺权限点、目标节点离线、危险操作被反复拦截），操作员只能在审计流水里逐行翻找，既判断不了整体成功率，也定位不到是哪个工具在报错；这条接入面就长期停在「接上了但看不清」的状态，故障定位成本全压在人工翻日志上。

## What Changes

- **调用计数落库（新增表）**：master.db 新增 `mcp_call_stat` 表，按「日期 × 工具操作 id」累计三类计数：成功、失败、被拦截。计数在 MCP 服务判定出终态的那一刻写入，与执行日志的审计动作彼此独立。
- **MCP 服务侧埋点**：`internal/master/mcp/server.go` 在 `tools/call` 的各终态（执行成功、参数校验失败、权限不足、执行出错、危险操作被拦截待审批）落计数；被拦截计为独立的一类，不混入成功或失败。
- **统计查询接口（新增）**：`POST /api/v1/mcp/stats`（要 `mcp:view`），返回总量/成功/失败/拦截/成功率、按天趋势与按工具明细；趋势窗口可选（默认 7 天，上限 30 天）。
- **控制台调用统计区块（新增）**：MCP 服务管理页新增「调用统计」区块——统计卡（总调用/成功/失败/拦截/成功率）+ 成功与失败按天柱状图 + 按工具明细表；沿用页面已有的 5 秒自动刷新。
- **协议面同步**：**本变更不触碰** `pkg/proto/*.proto`、`docs/rpc-spec.md` 与 Beacons 后门模板树；路由下标、任务类型与内容格式、token 传输位置、桶权限矩阵均不变，也不新增 gRPC 方法或 worker 侧改动。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `mcp-service`: 增加「MCP 调用计数与统计查询」要求——计数口径（什么算一次调用、什么算成功/失败/拦截）、落库位置与持久性、统计查询接口的返回内容与权限点。
- `console-webui`: MCP 服务管理页新增「调用统计」区块（统计卡、调用趋势图、按工具明细），并纳入自动刷新。

## Impact

- **master**：`pkg/model/mcp_stat.go`（新：`McpCallStat` 表与计数/聚合助手）、`pkg/model/db.go`（`CenterModels()` 加入新表）、`internal/master/mcp/server.go`（各终态埋点）、`internal/master/api/mcp.go`（新 `McpCallStats` handler）、`internal/master/console.go`（注册 `/api/v1/mcp/stats`）、`internal/master/api/audit.go`（把统计查询登记为只读、不入执行日志）。
- **worker**：无改动。统计完全在 master 侧由 MCP 服务自身产出，不依赖节点 RPC。
- **协议面**：无。`pkg/proto/*.proto` 与 `docs/rpc-spec.md` 均不改动；**后门模板与 Beacons 源码不需要同步改动**（无路由下标/任务类型/token 位置变化）。
- **前端**：`web-client/src/api/mcp.js`（新增统计接口）、`web-client/src/api/normalize.js`（统计响应归一化）、`web-client/src/views/mcp/index.vue`（新增调用统计区块）。
- **依赖**：不新增 Go 依赖，不新增 npm 依赖（ECharts 已在用）。
- **数据**：master.db 新增 `mcp_call_stat` 一张表，为 AutoMigrate 增量，不删改既有表与列；存量部署升级后从零开始累计（历史调用无法回填，因为执行日志可被清空且不是调用计数的权威来源）。
