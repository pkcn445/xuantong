# Tasks

- [x] 1. SDK 分类目录：`sdk/pluginsdk/category.go` 定义六个规范 ID、中文/英文名、MITRE、说明、顺序、别名归一化与 `Categories` / `CategoryByID` / `CategoryLabel` / `NormalizeCategory` / `CategoryID`；补 `category_test.go`（规范值、大小写/分隔符/中文别名、未知值、顺序）。验证：`cd sdk && go test ./pluginsdk/ -run TestCategory -v`
- [x] 2. SDK 配置与严格校验：`Config` 增加 `category`；`ParseConfig` 归一化已知别名、保留未知原值；`Validate` 要求作者声明合法分类并列出六个 ID；更新 `config_test.go` / `validate_test.go` / `pe_test.go` / `package_test.go` 的合法样例。验证：`cd sdk && go test ./pluginsdk/`
- [x] 3. SDK 文档与示例：`sdk/spec/plugin-development.md` 增加分类表、字段规则、严格校验说明与示例；三个 `sdk/examples/*/config.json` 补 `category`；`sdk/CHANGELOG.md` 记录作者侧变更。验证：`cd sdk && go run ./cmd/pluginbuild build -src ./examples/plugin-elf/hostinfo -out <tmp>/x.zip`
- [x] 4. 文件节点：`model.Plugin` 加 `Category` 列；`meta.AddPlugin` 写入；`ProcessPlugin` 传 `cfg.CategoryID()`；`ListFileMeta` 的 plugin `extra` 追加第 8 段。补加工测试（分类落库、未知/缺省归 `other`、extra 段位）。验证：`go test ./internal/fileworker/... -run Plugin`
- [x] 5. master 插件列表：解析 `extra` 第 7/8 段，返回 `arch` / `category` / `category_label`；兼容少于 8 段的旧记录；补 handler 测试。验证：`go test ./internal/master/api/ -run Plugin`
- [x] 6. master 分类目录接口：新增 `POST /c2/plugin/categories`（`file:view`），返回 `pluginsdk.Categories()`；注册路由并补 handler 测试。验证：`go test ./internal/master/api/ -run Category`
- [x] 7. MCP：`plugin.list` 描述补充分类，新增可选 `category` 参数（规范 ID/别名），过滤后再分页；非法分类返回可读错误；补 MCP 测试并更新 tools/list 快照。验证：`UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot`，再跑 `go test ./internal/master/api/ -run TestMcpPluginTools`
- [x] 8. 前端数据层：`normalize.pluginView` 补 `category` / `categoryLabel`；`api/files.js` 增加 `listPluginCategories`；新增 `pluginCategory` 工具（兜底目录、归类、分组、计数）与单测。验证：`cd web-client && npm run test -- src/api/__tests__/normalize.test.js`
- [x] 9. 前端文件页：插件分区新增分类列与分类筛选下拉，筛选与关键字叠加；节点切换/刷新时重置。补组件测试。验证：`cd web-client && npm run test -- src/views/file/__tests__/FileManage.spec.js`
- [x] 10. 前端选择器：`BofLoadDialog` 改为「分类栏 + 搜索 + 分组清单 + 选中详情 + 参数表单」，保留平台过滤、参数校验与提交逻辑；空分类、无插件、接口失败兜底；补组件/纯函数测试。验证：`cd web-client && npm run lint && npm run test && npm run build`
- [x] 11. 文档与契约：`docs/plugin.md` 补分类与 extra 第 8 段；`docs/mcp-tools.md` 补 `plugin.list` 分类参数与路由计数；`CLAUDE.md` 的插件 SDK、文件页、加载插件段同步。验证：grep 确认 `extra` 段位与分类描述一致
- [x] 12. 质量门禁：`cd sdk && make check`；主仓 `go build ./...`、`go test ./...`；前端 `npm run lint && npm run test`。验证：全部退出码 0
- [x] 13. 部署验证：构建 master/fileworker 部署到测试平台，上传一个声明 `category=credential_access` 的插件包，确认文件页分类列、分类筛选、加载弹窗分类栏与 `plugin.list` MCP 过滤均生效；验证：控制台截图/接口响应与执行日志

## 验证备注

- Windows 上 `pkg/model` 的既有用例 `TestCheckpointTruncatesWAL` 因临时 SQLite 文件被占用而在清理阶段失败，与本次改动无关；跳过该用例后 `go test ./pkg/model/ -skip TestCheckpointTruncatesWAL` 通过。
- 部署机必须用 `CGO_ENABLED=1` 构建（项目使用 `mattn/go-sqlite3`）；详细步骤与端到端结果见 `verification.md`。

