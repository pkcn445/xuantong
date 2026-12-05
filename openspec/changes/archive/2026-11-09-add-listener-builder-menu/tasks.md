# Tasks

## 1. Proto 契约与共享 SDK

- [x] 1.1 `pkg/proto/httpworker.proto`：为 `HttpWorkerService` 新增 `GetBuilderMenu`、`GeneratePayload` 两个 RPC，以及 `BuilderMenuReq`/`BuilderMenuRsp`/`BuilderMenu`/`BuilderSection`/`BuilderOption`/`GeneratePayloadReq`/`GeneratePayloadRsp` 七个 message；旧 `GenerateTrojan`/`GenerateShellcode` 保留并注释 deprecated。验证：`grep -n "GetBuilderMenu\|GeneratePayload\|BuilderMenu" pkg/proto/httpworker.proto` 命中全部新增定义。
- [x] 1.2 运行 `bash pkg/proto/protogen.sh` 重新生成 pb 代码。验证：`go build ./pkg/proto` 通过，`git diff --stat pkg/proto` 只包含脚本生成的 `.pb.go` 与 `.grpc.pb.go`。
- [x] 1.3 新增 `pkg/workersdk/builder_menu.go`：`BuilderMenuVersion`、`ValidateBuilderMenu`（五段/help/value 唯一/禁用原因/长度与数量上限）、`DisabledBuilderMenu`、`FindPayloadOption`、`FindCompileOption`。验证：`go test ./pkg/workersdk` 通过，并覆盖合法菜单、缺段、重复 value、禁用无原因四类用例。
- [x] 1.4 `docs/rpc-spec.md`：在 `HttpWorkerService` 方法表登记两个新方法、补充菜单五段/选项字段与 `GeneratePayload` 请求响应说明、标注旧方法 deprecated、更新超时表（菜单 8s / 通用生成 10min）。验证：`grep -n "GetBuilderMenu\|GeneratePayload\|builder-menu/v1" docs/rpc-spec.md` 命中，且文档描述与 proto 字段一致。
- [x] 1.5 Beacons 模板同步检查：确认 `internal/httpworker/builder/beacons/**` 与 `pkg/routes/layout.go` 无需改动（不新增任务类型、路由下标、配置字段）。验证：`go test ./internal/httpworker/builder` 通过，且 `git diff --stat internal/httpworker/builder/beacons pkg/routes/layout.go` 为空。

## 2. http_bind_worker 标准菜单

- [x] 2.1 新增 `internal/httpworker/rpcserver/menu.go`：构造五段菜单（目标系统/系统架构/编译选项/载荷生成/特殊参数），按 os/arch 与 Go/garble/UPX/Mangle/mingw/模板可用性计算 `enabled`/`disabled_reason`，内置节点特殊参数段置灰；`Server` 增加可注入的 `ToolLookup`。验证：`go test ./internal/httpworker/rpcserver -run TestBuilderMenu` 通过。
- [x] 2.2 `internal/httpworker/rpcserver/server.go`：注册 `GetBuilderMenu` 方法并接入 `ToolLookup` 默认值。验证：`go build ./...` 通过，`go test ./internal/httpworker/rpcserver -run TestBuilderMenu` 通过。
- [x] 2.3 新增 `internal/httpworker/rpcserver/menu_test.go`：覆盖五段 help 非空、windows/linux 与 amd64/386/arm64/arm 组合矩阵、工具链缺失置灰、无可用载荷时 `available=false`、特殊参数段禁用原因。验证：`go test ./internal/httpworker/rpcserver -run TestBuilderMenu` 全绿。

## 3. http_bind_worker 通用生成与落库

- [x] 3.1 新增 `internal/httpworker/rpcserver/payload.go`：实现 `GeneratePayload` 的 payload 分派（trojan/windows_shellcode/stager/linux_loader）、编译选项映射（upx/garble/nocgo/http_set）、os/arch/选项二次校验、特殊参数长度校验，复用 `buildMu`/`WithControlPlane`/`WithDataPlane`。验证：`go test ./internal/httpworker/rpcserver -run TestGeneratePayload` 覆盖未知 payload 与错误 os/arch 用例。
- [x] 3.2 在 `internal/httpworker/rpcserver/payload.go` 实现存储 helper（可注入 fake sink）：所有产物写 `trojan` 桶并 `RegisterMeta(FILE_META_TROJAN, ..., operator+"|"+arch)`；`artifact_role` 非空时双写 `shellcode` 常驻 key；生成带载荷前缀与纳秒的展示文件名；计算 `sha256`/`size_bytes`；任一失败返回 `ok=false`。验证：`go test ./internal/httpworker/rpcserver -run TestGeneratePayload` 断言 trojan 写入、元数据 extra、双写 key、响应摘要与无 token 字段。
- [x] 3.3 新增 `internal/httpworker/rpcserver/payload_test.go`：用 fake sink 覆盖 trojan、Windows shellcode、stager、Linux 加载器四条路径，以及禁用组合、特殊参数超长、常驻 key/摘要缺失。验证：`go test ./internal/httpworker/rpcserver -run TestGeneratePayload` 全绿。
- [x] 3.4 确认旧 `GenerateTrojan`/`GenerateShellcode` 行为未变（仍只写原分区、旧响应字段不变）。验证：`go test ./internal/httpworker/rpcserver` 通过，`git diff internal/httpworker/rpcserver/server.go` 仅包含新增方法注册与新文件引用。
- [x] 3.5 `docs/rpc-spec.md`：补充通用生成的产物落库契约（trojan 桶 + 元数据、windows/stager 常驻 key、无下载凭证）与内置 payload 键值说明。验证：`grep -n "windows_shellcode\|linux_loader\|shellcode_object_key" docs/rpc-spec.md` 命中且与实现一致。

## 4. master 接口、台账与审计

- [x] 4.1 `internal/master/registry/registry.go`：新增 `CallHttpOptional`，仅 `codes.Unimplemented` 不写台账 `last_error`，其他错误照旧写回。验证：`go test ./internal/master/registry` 新增用例覆盖 UNIMPLEMENTED 与超时两种结果。
- [x] 4.2 新增 `internal/master/api/builder.go` 的 `BuilderMenu` 处理器：解析 `?worker=` 与 body `{os,arch}`，8 秒超时调 `GetBuilderMenu`，UNIMPLEMENTED 返回 `workersdk.DisabledBuilderMenu` + `legacy_worker=true`，校验菜单后返回五段视图。验证：`go test ./internal/master/api -run TestBuilderMenu` 覆盖成功、旧 worker、非法菜单。
- [x] 4.3 同文件实现 `BuilderGenerate`：重新拉菜单校验 payload/选项/特殊参数、执行 admin 门禁（`admin_only` + 内置敏感 payload 基线）、10 分钟超时调 `GeneratePayload`、按 `artifact_role` + `shellcode_object_key` + `sha256` 写 `payload_artifact`、响应不含 token/api_addr/expires。验证：`go test ./internal/master/api -run TestBuilderGenerate` 覆盖成功、禁用 payload、非管理员、摘要缺失。
- [x] 4.4 `internal/master/console.go`：注册 `POST /c2/builder/menu` 与 `POST /c2/builder/generate`。验证：`go build ./...` 通过；启动 master 后 `curl -X POST '/api/v1/c2/builder/menu?worker=<listener>'` 返回五段菜单或 `legacy_worker`。
- [x] 4.5 `internal/master/api/audit.go` 新增 `builder/generate` 规则，`pkg/model/audit.go` 新增 `AuditActionPayloadGenerate="payload_generate"` 与标签「生成载荷」；详情记录 payload/os/arch/选中选项，不记录 `special_params`。验证：`go test ./internal/master/api -run TestAudit` 通过并断言日志不含特殊参数原文。
- [x] 4.6 `internal/master/api/inject_test.go` 增加通用 Windows shellcode 产物场景，确认 0xB4 从 `payload_artifact` 取到 `shellcode/windows`。验证：`go test ./internal/master/api -run TestInject` 全绿。
- [x] 4.7 `CLAUDE.md`：更新 `HttpWorkerService` 方法列表、`#/implant` 数据来源（`/c2/builder/menu`、`/c2/builder/generate`）、产物台账来源与五段菜单契约。验证：`grep -n "builder/menu\|GeneratePayload\|builder-menu" CLAUDE.md` 命中且描述与实现一致。

## 5. 前端菜单驱动改造

- [x] 5.1 新增 `web-client/src/api/implant.js`：`builderMenu(listener, {os, arch})` 与 `generatePayload(form, listener, fileworker)`，复用 `/c2/builder/*` 与既有 query 拼装。验证：`cd web-client && npm run build` 通过。
- [x] 5.2 新增 `web-client/src/utils/builderMenu.js`：菜单归一化、默认编译选项、生成请求体组装、默认 os/arch 选择。验证：新增纯函数单测 `npm test` 通过。
- [x] 5.3 新增 `web-client/src/components/BuilderMenuForm.vue`：按菜单渲染两个 `el-select`、编译选项 `el-checkbox-group`、载荷 `el-button`、特殊参数 `el-input type="textarea"`；不可用项置灰并展示原因；菜单文本只用插值。验证：`npm run build` 通过，手工冒烟五段控件齐全。
- [x] 5.4 新增 `web-client/src/components/BuilderHelpPanel.vue`：独立参数说明面板，展示五段段帮助与每个选项的 label/help/disabled_reason，窄屏可堆叠/滚动。验证：`npm run build` 通过，手工冒烟帮助文案来自菜单。
- [x] 5.5 重写 `web-client/src/views/implant/index.vue`：监听器/os/arch 变化重拉菜单（序号 + 取消，只应用最后一次应答）、生成期间禁用控件、成功后只刷新历史、删除 `ARCH_LIST`/`createTrojan`/`shellcode`/`downloadGrant` 调用、保留历史下载/删除。验证：`npm run build` 通过，手工冒烟切换与生成不串台、无内联下载。
- [x] 5.6 响应式检查：`<992px` 表单与帮助面板堆叠、载荷按钮换行、历史表次要列裁剪。验证：浏览器窄屏冒烟无横向溢出，关键字段与操作仍可用。

## 6. 集成验证

- [x] 6.1 全量后端：`go build ./...`、`go test ./...` 全绿。
- [x] 6.2 前端：`cd web-client && npm test && npm run build` 全绿。
- [x] 6.3 `openspec validate --all` 通过，`openspec validate add-listener-builder-menu --strict` 无本变更新增长文本错误。
- [x] 6.4 手工 E2E：启动 master / http_bind_worker / fileworker / 前端，添加节点，打开 `#/implant`；切换 listener/os/arch 验证菜单重拉、置灰原因、帮助面板；生成 trojan、Windows shellcode、stager、Linux 加载器；确认响应无 token、文件管理「后门产物」出现记录、`shellcode/windows` 与 `shellcode/stager` 存在。
- [x] 6.5 兼容冒烟：用 fake worker 返回 `UNIMPLEMENTED` 确认菜单全禁用且台账 `last_error` 未写；旧 `/c2/createtrojan`、`/c2/shellcode` 调用行为不变。

## Workflow follow-up

- 评审通过后再进入实现；实现完成后按项目规范归档本变更。
