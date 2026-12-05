# Tasks

## 1. 协议与能力清单（proto + workersdk + worker）

- [x] 1.1 `pkg/proto/common.proto` 的 `WorkerStatus` 增加 `string capability_json = 10;`（注释：旧 worker 为空，master 回落内置缺省），运行 `pkg/proto/protogen.sh` 重新生成 pb.go；验证：`go build ./...` 通过且 `common.pb.go` 含 `CapabilityJson` 字段。
- [x] 1.2 新建 `pkg/workersdk/capability.go`：定义 `xt-caps/v1` 结构（Manifest/Worker/Operation/ParamSchema）、五类内置清单常量、`MarshalCapability`、`ParseCapabilityManifest`、`ValidateCapabilityManifest`（schema/kind/spec/op id 格式/risk 枚举/参数 schema 子集/64 ops 与 64KiB 上限）、`BuiltinCapabilityJSON(kind)`；验证：新增 `pkg/workersdk/capability_test.go` 覆盖合法清单、非法 schema、非法 op id、超限与五类内置清单自校验，`go test ./pkg/workersdk/` 通过。
- [x] 1.3 五个 worker 的 `GetStatus` 填充 `CapabilityJson: workersdk.BuiltinCapabilityJSON(kind)`：`internal/{httpworker,ptyworker,fileworker,ncworker,proxyworker}/rpcserver/server.go`；验证：`go build ./...` 通过，启动任一 worker 后 `GetStatus` 应答 `capability_json` 非空。
- [x] 1.4 `docs/rpc-spec.md` §3 补充 `WorkerStatus.capability_json` 字段说明与 `xt-caps/v1` 格式；同步在 §3 各服务小节注明「GetStatus 填充能力清单」；验证：文档中可检索到 `capability_json` 与 `xt-caps/v1`，并与 proto 字段号一致。
- [x] 1.5 确认本变更不涉及 Beacons 模板：检查 `internal/httpworker/builder/beacons/http/*/config/conf.go` 无需改动（无路由下标/任务类型/token 位置变化）；验证：`git diff --stat` 中 Beacons 目录无改动，并在交付说明中写明。

## 2. master 数据模型与台账

- [x] 2.1 新建 `pkg/model/mcp.go`：`McpKey`（KeyCipher json:"-"、BoundUsername、Remark、CreatedBy、CreatedAt、LastUsedAt、Enabled）、`McpApproval`（Id/KeyId/BoundUsername/OpId/ArgsJSON/Status/RequestedAt/ExpiresAt/DecidedBy/DecidedAt/ResultJSON/Message）、`McpSetting`（单行 Enabled/ApprovalTtlSeconds/UpdatedBy/UpdatedAt）及 `TableName()`；验证：`go build ./pkg/model/` 通过。
- [x] 2.2 `pkg/model/db.go` 的 `CenterModels()` 加入三张新表；实现 `McpKey`/`McpApproval`/`McpSetting` 的 CRUD 助手（Create/List/Delete/DisableByUsername、CreateApproval/CAS 状态更新/List/按 id 取、GetSetting/UpsertSetting）与过期清理 `ExpireApprovals(now)`；`pkg/model/worker.go` 增加 `CapabilityJSON` 列并更新 `NewWorker` 签名与调用点；验证：新增 `pkg/model/mcp_test.go`（内存 SQLite）覆盖 CAS 只成功一次、过期清理、禁用账号 key，`go test ./pkg/model/` 通过。
- [x] 2.3 `internal/master/registry/registry.go`：`Discover`/`AddNode` 传递并落库 `capability_json`（校验失败记日志并留空），`applyStatus` 探活刷新；新增 `CapabilityOf(kind, name)` 返回校验后的清单或内置缺省；验证：新增 registry 单测或复用现有测试桩，验证空清单回落与非法清单不落库、节点仍登记。

## 3. master MCP 服务

- [x] 3.1 新建 `internal/master/mcp/jsonrpc.go`：JSON-RPC 2.0 请求/响应/错误结构、错误码常量（-32700/-32600/-32601/-32602/-32603 + 业务错误）、通知判定；验证：`internal/master/mcp/jsonrpc_test.go` 覆盖解析/序列化/错误码映射。
- [x] 3.2 新建 `internal/master/mcp/catalog.go`：`Op{ID,Title,Description,Category,Risk,PermKey,Params,Executor}`、注册表与 `List(filter)`/`Get(id)`；验证：单测验证重复 id 拒绝、未知 op 返回 not found、按权限与节点类型过滤。
- [x] 3.3 新建 `internal/master/mcp/approval.go`：审批管理器（创建 pending、CAS 批准/拒绝、懒过期、轮询读取、janitor 协程）；验证：单测覆盖并发批准只执行一次（`-race`）、TTL 过期不可批准、轮询越权不可见。
- [x] 3.4 新建 `internal/master/mcp/server.go`：`POST /mcp` Gin handler、Bearer key 鉴权（解密 + 常量时间比较 + 启用 + 绑定账号存在）、服务开关、`initialize`（版本协商 2024-11-05/2025-03-26/2025-06-18）、`ping`、`tools/list`、`tools/call`、通知 202、GET 405、结果 64KiB 裁剪；验证：新增 `internal/master/mcp/server_test.go`（httptest + 内存 master 库）覆盖合法/非法 key、关闭开关、未知方法、initialize 版本协商。
- [x] 3.5 新建 `internal/master/api/mcp_exec.go`：把首期 op 注册进 catalog，执行器复用 Handler 现有编排（`sendTask`/`callHost`/HostList/HostByID/FileList/DelFileOnHost/GetProcess/KillProcess/InjectShellcode/HostRemove/SyncList/FileStoreList/FileDelete/SyncFileDel/TrojanDel/BuilderGenerate/TaskLog/WorkerList/Dashboard），参数从 JSON args 映射；验证：单测覆盖参数缺失/类型错误被拒绝、危险档 op 不直接执行。
- [x] 3.6 新建 `internal/master/api/mcp.go`：Web 管理接口 `POST /api/v1/mcp/status`、`/mcp/setting`、`/mcp/key/list|add|del`、`/mcp/approval/list|decide`（key 明文仅 add 响应回显；decide 校验 `mcp:op` + 底层权限点并二次 CAS）；验证：新增 `internal/master/api/mcp_test.go` 覆盖创建回显一次、列表脱敏、审批双重权限、拒绝不执行。
- [x] 3.7 `pkg/perm/perm.go` 增加 mcp 模块与三档权限点常量（目录 20→23），`internal/master/api/perm.go` 增加别名；验证：`go test ./pkg/perm/` 与 `openspec validate --all` 通过，`/role/perms` 返回 23 点。
- [x] 3.8 `internal/master/console.go` 用 `permPost` 注册 `/api/v1/mcp/*`；`internal/master/api/audit.go` 增加这些路由的审计规则；`pkg/model/audit.go` 增加 `mcp_tool_call`/`mcp_intercept`/`mcp_approve`/`mcp_reject`/`mcp_key_add`/`mcp_key_del`/`mcp_service_toggle` 常量与下拉项；验证：master 启动通过 `AuditPermRoutes` 自检，执行一次 key 创建后执行日志出现对应动作且不含明文 key。
- [x] 3.9 `internal/master/server.go` 装配：构造 mcp 服务并挂 `/mcp`、启动审批 janitor、在 `UserDel` 中禁用该账号的 MCP key；验证：`go build ./...` 通过，删除账号后其 key 调用返回鉴权失败。

## 4. 前端

- [x] 4.1 新建 `web-client/src/api/mcp.js` 与 `api/index.js` 导出：status/setting/key 列表/创建/删除/审批列表/决定；验证：`npm run build` 通过。
- [x] 4.2 `web-client/src/router/index.js` 增加 `#/mcp` 路由（meta.perm=`mcp:view`，侧栏标题「MCP 服务管理」）；验证：登录后侧栏出现该模块，无权限账号不显示且直达被守卫拦截。
- [x] 4.3 新建 `web-client/src/views/mcp/index.vue`：服务开关+统计、key 管理（创建弹窗一次性明文+复制、maskKey 列表、移除确认）、拦截/审批列表（后端分页、状态/操作筛选、loadSeq、自动刷新、批准/拒绝确认、详情 drawer、移动端卡片）；验证：`npm run build` 通过，本机 dev 下三个区块可操作。
- [x] 4.4 `web-client/src/api/normalize.js` 增加审批记录与 key 的视图归一化并补测试；验证：`npm test`（web-client）通过。
- [x] 4.5 同步 `openspec/specs/console-webui/spec.md` 的模块数描述？——不直接改主 spec，由本变更 delta 在归档时合并；验证：delta 已在 `specs/console-webui/spec.md` 中覆盖十模块与 MCP 页。

## 5. 集成验证与文档

- [x] 5.1 本地端到端：`mise run backend-master` + `mise run backend-http-bind-worker`，前端创建 key，用 curl 依次调用 `initialize`/`tools/list`/`tools/call`（safe/normal/dangerous），危险工具得到 `approval_id`，Web 批准后轮询取结果；验证：命令输出与执行日志符合预期。
- [x] 5.2 Claude Code 实连：`claude mcp add --transport http xuantong http://127.0.0.1:8080/mcp --header "Authorization: Bearer <key>"`，确认 `tools/list` 可见并成功调用一个只读工具；验证：Claude Code 中工具可列出与执行。
- [x] 5.3 更新 `CLAUDE.md`：权限模型表加 mcp 模块（23 点/10 模块）、Web UI 表加 `#/mcp`、增补 MCP 接入与审批的简述；验证：文档描述与实现一致。
- [x] 5.4 全量检查：`go build ./...`、`go test ./...`、`go vet ./...`、`cd web-client && npm run build`、`openspec validate --all` 全部通过；验证：命令输出无错误。
