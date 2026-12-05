# Tasks

## 1. 数据模型

- [x] 1.1 新建 `pkg/model/mcp_stat.go`：`McpCallStat`（Date+OpId 复合主键、Success/Failure/Intercept/Updated）与 `TableName()` 返回 `mcp_call_stat`；验证：`go build ./pkg/model/` 通过。
- [x] 1.2 在 `pkg/model/mcp_stat.go` 实现计数与聚合助手：`RecordMcpCallStat(date, opId string, kind)`（幂等自增 upsert）、`McpCallStatTotals()`、`McpCallStatByDates(dates)`、`McpCallStatByOps()`；验证：`go build ./pkg/model/` 通过。
- [x] 1.3 `pkg/model/db.go` 的 `CenterModels()` 加入 `&McpCallStat{}`；验证：远端启动后 `master-debug.db` 中存在 `mcp_call_stat` 表（`PRAGMA table_info` 显示 6 列）。
- [x] 1.4 新增 `pkg/model/mcp_stat_test.go`（内存 SQLite）：重复自增、按天聚合、按操作聚合、缺失日期不出现；验证：`go test ./pkg/model/` 通过（`TestMcpCallStatRecordAndTotals` / `TestMcpCallStatByDatesAndOps` / `TestMcpCallStatEmptyDatabase`）。

## 2. MCP 服务埋点

- [x] 2.1 `internal/master/mcp/server.go` 的 `handleToolsCall`：参数校验失败、权限不足、所需节点不可用、执行失败记失败计数；执行成功记成功计数；危险操作创建审批成功后记拦截计数；写库失败只记进程日志、不影响调用结果；验证：`TestMcpCallStatCountsEachOutcome` 覆盖「成功 +1」「失败 +1」「拦截 +1」与「未知工具不计数」。
- [x] 2.2 计数日期使用服务器本地日期（`YYYY-MM-DD`），与 `task_stat`/`dashboard_daily` 一致；验证：`TestMcpCallStatUsesLocalDate` 断言计数落在当天本地日期。

## 3. 统计查询接口

- [x] 3.1 `internal/master/api/mcp.go` 新增 `McpCallStats` handler：聚合总量/成功/失败/拦截/成功率、当日计数、按天趋势（缺失日补 0）、按操作明细（total 降序），支持 `days` 参数（缺省 7、上限 30、非法回落缺省）；验证：`go build ./internal/master/` 通过。
- [x] 3.2 `internal/master/console.go` 用 `permPost` 注册 `/api/v1/mcp/stats`，权限点 `api.PermMcpView`；验证：远端 master 启动日志出现 `POST /api/v1/mcp/stats` 且「路由权限声明自检通过」。
- [x] 3.3 `internal/master/api/audit.go` 确认 `/api/v1/mcp/stats` 属于只读路由、不写执行日志；验证：远端连续查 3 次统计，`user_opt_log` 条数 13 → 13 不变。
- [x] 3.4 新增接口单测（`internal/master/api/mcp_test.go`）：写入若干计数后查询，返回值与落库一致、趋势按天对齐、明细按 total 降序；验证：`TestMcpCallStatsEndpoint` 通过。

## 4. 前端

- [x] 4.1 `web-client/src/api/mcp.js` 新增 `getMcpCallStats({ days })`；`web-client/src/api/normalize.js` 新增 `mcpCallStatView(data)` 归一化（补齐空字段、计算成功率、趋势补零）；验证：`npm test` 38 项全通过（含 `mcpCallStatView` 两个新用例）。
- [x] 4.2 `web-client/src/views/mcp/index.vue` 新增「调用统计」面板：统计卡（总调用/成功/失败/拦截/成功率）+ `BaseChart` 成功与失败按天堆叠柱状图 + 按工具明细表（移动端改卡片列表）；沿用仪表盘深色配色常量；验证：`npm run build` 通过，产物 `mcp-*.js` 含调用统计文案、`mcp-*.css` 含 `call-stat-grid`。
- [x] 4.3 统计面板纳入页面既有的 5 秒自动刷新（与审批列表同时刷新），并提供趋势窗口选择（7/14/30 天）；验证：远端接口 `days=14` 返回 14 点趋势，`days=100` 裁剪为 30，`days=-1` 回落 7。

## 5. 集成验证与文档

- [x] 5.1 `go build ./...`、`go test ./...`、`go vet ./...` 通过；验证：远端 `root@192.168.178.155` 上三个命令均无错误（`go test` 全包 ok）。
- [x] 5.2 `cd web-client && npm run build` 通过；验证：远端构建产出 `dist/`，`mcp` chunk 31.77 kB。
- [x] 5.3 远端环境（`root@192.168.178.155`）编译与运行验证：`go build`/`npm run build`/`./build.sh release master` 均成功（产出 `APP-master.tar.gz` 16M）；解包后以独立端口（`:18080`/`:17900`）起 master 与一个 http_bind_worker，用 curl/python 依次调用 `initialize`/`tools/list`/`tools/call`（2 次成功、2 次参数失败、1 次危险操作拦截、1 次未知工具），`/mcp/stats` 返回 `total=5 success=2 failure=2 intercept=1 rate=50`，与调用次数逐项吻合；未知工具未计数；再追加 3 次成功调用后为 `total=8 success=5`；master 重启后计数不变。
- [x] 5.4 `openspec validate --all` 通过；验证：`openspec validate add-mcp-call-stats --strict` 输出 `Change 'add-mcp-call-stats' is valid`。
- [x] 5.5 同步 `CLAUDE.md`：Web UI 表格「MCP 服务管理」行补充 `/mcp/stats` 与 `mcp:view`；数据库小节补 `mcp_call_stat` 表；MCP 接入面小节新增「调用统计」口径说明。
