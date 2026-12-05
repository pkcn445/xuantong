# Tasks

## 1. 模型层：危险模式清单的事务化读-改-写

- [x] 1.1 在 `pkg/model/mcp.go` 新增 `ErrMcpDangerPatternsCorrupt` / `ErrMcpDangerPatternDuplicate` / `ErrMcpDangerPatternNotFound` 三个哨兵错误与 `DangerPatternEntry` 结构（`pattern` / `valid` / `error`）。验证：`go build ./...` 通过。
- [x] 1.2 在 `pkg/model/mcp.go` 新增宽松解析 `parseDangerPatternsLenient` 与 `DangerPatternEntries()`：只要求能解析成 JSON 字符串数组，逐条给出正则编译结论，坏条目不拖垮整份清单。验证：`go test ./pkg/model/ -run TestMcpDangerPattern` 通过。
- [x] 1.3 在 `pkg/model/mcp.go` 新增 `UpdateMcpDangerPatterns(mutate func(current []string) ([]string, error), updatedBy string)`：事务内读 id=1 行 → 解析既有清单 → 交给 mutate → `ValidateDangerPatterns` 校验 → 只更新 `danger_patterns` / `updated_by` / `updated_at` 三列；行尚不存在时按「清单为空」新建该行。验证：`go test ./pkg/model/ -run TestMcpDangerPattern` 通过。
- [x] 1.4 在 `pkg/model/mcp.go` 新增 `ReplaceMcpDangerPatterns(list []string, updatedBy string)`：整表替换，不读既有清单，作为损坏清单的修复通道。验证：`go test ./pkg/model/ -run TestMcpDangerPattern` 通过。
- [x] 1.5 改 `SaveMcpSetting` 签名为 `dangerPatterns *[]string` 并改为按列更新（`nil` = 完全不动清单列）。验证：`go build ./...` 通过。
- [x] 1.6 修 `SaveMcpSetting` 的 12 处调用点（`internal/master/api/mcp.go:95`、`internal/master/api/mcp_execrisk_wiring_test.go:14`、`internal/master/api/mcp_tools_snapshot_test.go:188`、`internal/master/api/mcp_tools_business_test.go:32`、`internal/master/api/mcp_file_test.go:243`、`internal/master/live/mcp_e2e_test.go:247`、`internal/master/mcp/server_test.go:97,238`、`pkg/model/mcp_test.go:36,44`）。验证：`go vet ./... && go build ./...` 通过。

## 2. 模型层测试

- [x] 2.1 在 `pkg/model/mcp_test.go` 补：追加→列出→删除的往返；追加/删除模式不动 `enabled` 与 `approval_ttl_seconds`。验证：`go test ./pkg/model/ -run TestMcpDangerPattern -v` 通过。
- [x] 2.2 在 `pkg/model/mcp_test.go` 补：重复追加返回 `ErrMcpDangerPatternDuplicate`、删除不存在返回 `ErrMcpDangerPatternNotFound`。验证：同上。
- [x] 2.3 在 `pkg/model/mcp_test.go` 补：清单损坏时 `UpdateMcpDangerPatterns` fail-closed，`ReplaceMcpDangerPatterns` 能修复。验证：同上。
- [x] 2.4 在 `pkg/model/mcp_test.go` 补：全新库（id=1 行尚不存在）时追加会建行且不报错。验证：同上。
- [x] 2.5 在 `pkg/model/mcp_test.go` 补：8 个 goroutine 各追加一条不同模式，最终 8 条都在（丢更新的回归测试）。验证：同上。
- [x] 2.6 在 `pkg/model/mcp_test.go` 补：`SaveMcpSetting(..., nil, ...)` 不动清单列。验证：同上。

## 3. 控制台 API：危险模式清单接口

- [x] 3.1 新建 `internal/master/api/mcp_danger.go`，实现 `McpDangerPatternList`（`mcp:danger`）：返回逐条清单、内置清单、条数与上限。验证：`go build ./...` 通过。
- [x] 3.2 在同文件实现 `McpDangerBuiltinList`（`mcp:view`）：只返回内置清单（命中原因 + 正则源码）与条数。验证：`go build ./...` 通过。
- [x] 3.3 在同文件实现 `McpDangerPatternAdd`（`mcp:danger`）：trim、空串拒绝、重复拒绝、条数上限拒绝、非法正则拒绝；成功后返回更新后的清单。验证：`go test ./internal/master/api/ -run TestMcpDanger` 通过。
- [x] 3.4 在同文件实现 `McpDangerPatternDel`（`mcp:danger`）：按正则原文删除，删不到返回可读错误。验证：同上。
- [x] 3.5 在同文件实现 `McpDangerPatternSave`（`mcp:danger`）：整表覆盖、去重、逐条报位置；空列表需显式确认标志。验证：同上。
- [x] 3.6 在 `internal/master/api/execrisk.go` 新增内置清单只读导出（`builtinDangerRuleView` + `builtinDangerRuleViews()`，用 `re.String()` 取正则源码）。验证：`go test ./internal/master/api/ -run TestMcpDangerBuiltin` 通过。
- [x] 3.7 改 `internal/master/api/mcp.go` 的 `McpStatus`：移除响应里的 `danger_patterns`，保留 `danger_pattern_count` / `builtin_pattern_count`；清单损坏时状态接口照常 200。验证：`go test ./internal/master/api/ -run TestMcpStatus` 通过。
- [x] 3.8 改 `internal/master/api/mcp.go` 的 `McpSettingUpdate`：去掉 `resolveDangerPatterns` 的读回逻辑，直接把可选的 `danger_patterns` 交给 `SaveMcpSetting`；空数组清空需显式确认标志。验证：`go test ./internal/master/api/ -run TestMcpSetting` 通过。
- [x] 3.9 在 `internal/master/console.go` 注册 5 条路由：`/mcp/danger/list`（`mcp:danger`）、`/mcp/danger/builtin`（`mcp:view`）、`/mcp/danger/add`、`/mcp/danger/del`、`/mcp/danger/save`（均 `mcp:danger`）。验证：`grep -c "permPost(" internal/master/console.go` 计数正确且 `go test ./internal/master/ -run TestAuditPermRoutes` 通过。

## 4. 审计

- [x] 4.1 在 `pkg/model/audit.go` 新增 `AuditActionMcpDangerAdd` / `AuditActionMcpDangerDel` / `AuditActionMcpDangerSave` 三个常量与对应中文标签（标签表不补则执行日志页筛选项缺项）。验证：`go test ./pkg/model/ -run TestAudit` 通过。
- [x] 4.2 在 `internal/master/api/mcp_danger.go` 的三个写接口里写审计（成功与失败都写），记录操作人与所涉模式（按 256 字符截断）。验证：执行日志里能查到对应 action 与模式原文。

## 5. MCP 工具面

- [x] 5.1 在 `internal/master/api/mcp_tools_mcp.go` 新增只读工具 `mcp.danger.list`（Risk safe，PermKey `mcp:danger`），Executor 调 `McpDangerPatternList`。验证：`go build ./...` 通过。
- [x] 5.2 更新 `mcp.status` 与 `mcp.setting` 的描述（`mcp.status` 说明只返回条数、清单用 `mcp.danger.list` 查；`mcp.setting` 说明整表替换前先读现状），并让 `mcp.setting` 在提交空数组时带上清空确认标志。验证：调用 `mcp.setting` 清空清单能成功、不带标志会被拒。
- [x] 5.3 重生成 MCP 工具快照 `internal/master/api/testdata/mcp_tools_list.snapshot.json`，并复核 diff 只多出 `mcp.danger.list`。验证：`UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot` 后再不带该变量跑一次通过。

## 6. 前端接口层

- [x] 6.1 在 `web-client/src/api/mcp.js` 新增 `listMcpDangerPatterns` / `listMcpBuiltinPatterns` / `addMcpDangerPattern` / `deleteMcpDangerPattern` / `saveMcpDangerPatterns` 五个封装（写操作带 `{ silent: true }`，错误由页面内联提示，不重复弹 toast）。验证：`npm run lint` 通过。

## 7. 前端页面改造

- [x] 7.1 在 `web-client/src/views/mcp/index.vue` 把页面改成 5 个标签页（服务概览 / 调用 Key / 审批与拦截 / 危险命令模式 / 接入指南），服务开关与四张统计卡常驻页签之上，非默认页签 `lazy`。验证：`npm run lint` 与 `npm run test` 通过。
- [x] 7.2 在同文件把「调用统计」「MCP 调用 key」「拦截与审批记录」「接入指南」四个面板整体搬进对应标签页，保持原有表格、筛选、分页、详情抽屉与一次性明文回显行为不变。验证：`npm run test` 通过（组件断言面板内容存在）。
- [x] 7.3 在同文件实现「危险命令模式」标签页：清单表格（正则、校验状态、删除）+ 按条新增输入框（就地报非法正则）+ 逐条删除二次确认 + 整表批量编辑弹窗 + 内置模式只读折叠列表；移动端走卡片列表兜底。验证：`npm run test` 通过（组件断言清单行与按钮）。
- [x] 7.4 在同文件处理权限：只具备 `mcp:view` 的操作员进入该标签页只看到内置清单与权限提示，不请求追加清单接口、不显示增删入口。验证：`npm run test` 通过（组件断言无新增输入框）。
- [x] 7.5 在同文件清理旧状态与旧方法：`patternsText` / `patternsDirty` / `patternsError` / `serverPatterns` / `patternCount` / `savePatterns()`；`toggleService()` 改为不带 `danger_patterns` 字段提交（后端语义即「保留清单」）。验证：`grep -n "serverPatterns\|patternsText\|patternsDirty" web-client/src/views/mcp/index.vue` 无命中，且组件用例断言 `updateMcpSetting` 的入参不含 `danger_patterns`。
- [x] 7.6 在同文件改自动刷新：状态（顶部统计卡）始终刷新，其余只刷当前标签页；标签页切换时按需加载。验证：组件用例断言切页签后只请求该页签的数据。
- [x] 7.7 在同文件的「服务概览」标签页补审批 TTL 设置（`mcp:danger` 可改，当前控制台改不了 TTL）。验证：`npm run test` 通过。

## 8. 前端测试

- [x] 8.1 新建 `web-client/src/views/mcp/__tests__/McpManage.spec.js`（参照 `views/proxy/__tests__/ProxyManage.spec.js`）：5 个标签页渲染、危险清单渲染与增删调用、切页签只加载该页签、`toggleService` 不带 `danger_patterns`、无权限时不请求清单且无增删入口、批量保存提交去空行。验证：`npx vitest run src/views/mcp` 全绿（mock 的 `mockResolvedValue` 必须写在 `beforeEach` 里——本仓 `restoreMocks` 会跨用例清掉实现）。
- [x] 8.2 更新 `web-client/e2e/fixtures/index.js`：`mcpStatus` 去掉 `danger_patterns`、补 `danger_pattern_count` / `builtin_pattern_count`；新增追加清单与内置清单两个夹具。验证：`npx playwright test e2e/mcp.spec.js` 能跑到新用例。
- [x] 8.3 更新 `web-client/e2e/fixtures/mockApi.js`：补 5 条 `/mcp/danger/*` 路由 mock。验证：同上。
- [x] 8.4 改 `web-client/e2e/mcp.spec.js` 既有 4 条用例：先点对应标签页再断言（`.panel` 文本定位在页签化后失效）。验证：`npx playwright test e2e/mcp.spec.js` 全绿。
- [x] 8.5 在 `web-client/e2e/mcp.spec.js` 新增用例：危险模式逐条展示并可删除（请求打到 `/mcp/danger/del`）、可追加（打到 `/mcp/danger/add`）、内置模式只读无修改入口、只读操作员看不到追加清单。验证：`npx playwright test e2e/mcp.spec.js` 全绿。

## 9. 文档

- [x] 9.1 改 `CLAUDE.md` 的 MCP 接入面一节：路由表补 `/mcp/danger/{list,builtin,add,del,save}`；工具总数 114 → 115；受保护路由数 107 → 112；危险命令追加模式的描述改为「清单可逐条增删 + 内置清单只读展示」，并说明 `/mcp/status` 只回条数。验证：`grep -n "mcp/danger\|115 个\|112 条" CLAUDE.md` 命中。
- [x] 9.2 改 `CLAUDE.md` 的审计条目，补三个新审计动作名。验证：`grep -n "mcp_danger" CLAUDE.md` 命中。
- [x] 9.3 改 `docs/mcp-tools.md`：路由 → 工具映射表补 5 条控制台路由与新工具 `mcp.danger.list`；工具数与受保护路由数同步；危险命令模式段落改写。验证：`grep -n "mcp/danger\|115\|112" docs/mcp-tools.md` 命中。

## 10. 收尾验证

- [x] 10.1 跑全量后端检查：`go build ./... && go vet ./... && go test ./...` 全绿。验证：命令输出无 FAIL。
- [x] 10.2 跑前端质量门禁：`cd web-client && npm run lint && npm run test && npm run test:e2e` 全绿。验证：命令输出无失败。
- [x] 10.3 跑 `openspec validate --all` 确认 delta 合法。验证：`Totals: N passed, 0 failed`。
- [x] 10.4 出二进制并实机验证（`./build.sh frontend` → 编译 master，起在临时目录）：危险模式标签页能列出既有规则与内置清单；新增合法正则即时出现、非法正则报错且清单不变；删除需二次确认且执行日志出现 `mcp_danger_add`/`mcp_danger_del` 与模式原文；只读账号看不到追加清单（只有内置清单与权限提示）；开关服务后清单仍在；清空清单未带确认标志会被拒。验证：真机 API 调用 + 无头 Chrome 打开控制台逐个页签截图核对。

  实测记录：`/mcp/status` 不再返回 `danger_patterns`（只回条数）；`/mcp/danger/{list,builtin,add,del,save}` 行为与用例一致；执行日志里 `mcp_danger_add` 记下了操作人与模式原文。**「追加规则命中即拦截」由既有用例 `TestCommandToolsRiskCheckUsesConsolePatterns` 覆盖**（它从库里读控制台追加清单喂给命令类工具的按次判定）；未做实机 MCP 调用是因为本机没有注册监听器节点，`host.cmd` 不会出现在 `tools/list` 里。
