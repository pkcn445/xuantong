# Tasks

## 1. 协议面：状态消息增加公开端点

- [x] 1.1 `pkg/proto/common.proto`：`WorkerStatus` 增加 `string meta_json = 9;` 并补注释（类型相关公开端点 JSON，添加节点时由 master 读取）；验证：`grep -n "meta_json" pkg/proto/common.proto` 命中，且字段号为 9
- [x] 1.2 `pkg/proto/master.proto`：把 `RegisterWorker` 方法注释改为“已废弃：master 不再接受注册，调用返回失败说明”，消息定义保留；验证：`grep -n "废弃" pkg/proto/master.proto` 命中，proto 未删除方法
- [x] 1.3 执行 `./pkg/proto/protogen.sh` 重新生成 `pkg/proto/*.pb.go`；验证：`go build ./pkg/proto` 通过，`git diff --stat pkg/proto` 只出现 pb.go 与 proto 的预期改动
- [x] 1.4 `docs/rpc-spec.md` §3.1/§3.2：从 `RegisterWorkerReq` 移出 `meta_json` 说明，改为定义 `WorkerStatus.meta_json` 的 http/file/ws 三种取值，并更新 `GetStatus` 的语义；验证：`grep -n "meta_json" docs/rpc-spec.md` 命中新位置，§3.1 不再把 meta_json 写在注册请求下

## 2. worker 侧：GetStatus 返回自述信息

- [x] 2.1 `internal/httpworker/rpcserver/server.go`：`Server` 增加 `Routes []string` 字段；`GetStatus` 用 `workersdk.MarshalHttpMeta(workersdk.HttpMeta{PublicAddr: s.PublicAddr, Routes: s.Routes})` 动态填充 `MetaJson`（`ModConfig` 改 `PublicAddr` 后即生效）；验证：新增/更新单测断言 `GetStatus().MetaJson` 含 public_addr 与 6 条 routes，`go test ./internal/httpworker/rpcserver` 通过
- [x] 2.2 `internal/httpworker/server.go`：装配 `rpcserver.Server` 时传入 `Routes: cfg.Routes`；验证：`go build ./...` 通过，节点探活返回的 meta_json 含实际路由
- [x] 2.3 `internal/fileworker/rpcserver/server.go`：`Server` 增加 `Routes []string` 字段，`GetStatus` 用 `workersdk.MarshalFileMeta` 填充 `MetaJson`（api_addr / public_addr_api / public_addr_beacon / routes）；验证：单测断言字段齐全，`go test ./internal/fileworker/rpcserver` 通过
- [x] 2.4 `internal/fileworker/server.go`：装配时传入 `Routes: cfg.Routes`；验证：`go build ./...` 通过，探活返回 7 条数据面路由
- [x] 2.5 `internal/wsworker/rpcserver/server.go`：`GetStatus` 的 `MetaJson` 固定为 `{}`；验证：单测断言 `MetaJson == "{}"`，`go test ./internal/wsworker/rpcserver` 通过

## 3. worker 侧：取消注册并输出 16 位密钥

- [x] 3.1 `pkg/workersdk/register.go`：删除 `RegisterLoopAsync`；验证：`grep -rn "RegisterLoopAsync" --include=*.go .` 无输出
- [x] 3.2 `pkg/rpcclient/master.go`：删除 `RegisterWorker`，保留 `ValidateToken`；验证：`grep -rn "RegisterWorker(" --include=*.go pkg/rpcclient internal/httpworker internal/wsworker internal/fileworker` 无注册调用（master 服务端桩除外）
- [x] 3.3 `internal/httpworker/server.go`：删除注册分支与 `standalone` 判断，gRPC 监听改为在 `Run` 内同步 `net.Listen`，监听成功后输出“节点名 / gRPC 地址 / 16 位接入密钥 / 前端添加提示”，再启动 `Serve`；验证：无 master 启动该 worker，日志含密钥且无任何注册/重试日志
- [x] 3.4 `internal/wsworker/server.go`：同 3.3 改造；验证：`go run ./cmd/websocket_bind_worker` 日志含 16 位密钥、无注册日志
- [x] 3.5 `internal/fileworker/server.go`：同 3.3 改造（保留两个 HTTP 服务并行启动）；验证：`go run ./cmd/fileworker` 日志含 16 位密钥、无注册日志
- [x] 3.6 三个 `cmd/*/main.go`：删除 `if keyCreated` 分支的重复打印与“注册时自动上报 master”文案，`-regen-key` 说明改为“重启后用新密钥在前端重新添加节点”；验证：`grep -rn "自动上报 master\|重新注册" cmd pkg internal` 无残留
- [x] 3.7 三个 worker 的 `localcfg` 与 `pkg/workersdk/{config.go,key.go,meta.go}`：把“启动注册/注册时上报”的注释改为“终端输出、前端添加”，`master_rpc` 与 `standalone` 标注废弃（保留字段与参数解析）；验证：`go build ./...` 通过，`grep -rn "向 master 注册" --include=*.go internal pkg cmd` 无残留

## 4. master 侧：节点发现、添加与台账

- [x] 4.1 `internal/master/registry/registry.go`：新增 `Discover(ctx, addr, accessKey) (*pb.WorkerStatus, string, error)`，按 HTTP → WS → File 顺序拨号 `GetStatus`，按应答服务返回 kind，聚合 `Unauthenticated` / 不可达 / 类型不一致的错误语义；验证：新增 `registry_test.go`，用本地 gRPC 假服务覆盖 http 命中、密钥错误、不可达三类用例，`go test ./internal/master/registry` 通过
- [x] 4.2 `internal/master/registry/registry.go`：把 `Register(req)` 重构为 `AddNode(kind, name, addr, accessKey, metaJSON, version, spec)`，已存在记录时更新地址/密钥密文/meta/版本/spec/last_seen/last_error，保留 `Id`/`WorkerTime`/`Remark`；验证：单测断言重复添加不新增记录、WorkerTime 与 Remark 不变
- [x] 4.3 `internal/master/registry/registry.go`：`ProbeHttp/ProbeWs/ProbeFile` 成功后把 `version`/`spec`/`meta_json` 写回台账，失败只写 `last_error`；验证：单测断言探活成功刷新 meta、失败不覆盖 meta
- [x] 4.4 `internal/master/api/host.go`：新增 `WorkerAdd`，校验 admin、IP、端口 1–65535、密钥长度 16，调用 `Discover` + `AddNode`，返回发现到的节点信息；验证：用错误密钥与不可达地址各调用一次，响应为可读失败且 `worker` 表无新记录
- [x] 4.5 `internal/master/console.go`：注册 `POST /api/v1/c2/worker/add`；验证：`curl` 携带 admin 令牌调用返回 200/400 业务码而非 404
- [x] 4.6 `internal/master/rpcserver/server.go`：`RegisterWorker` 改为废弃拒绝桩，返回“注册已停用，请在前端添加节点”，不调用 `Registry`；验证：用旧 worker 请求注册，收到失败 message 且台账不变
- [x] 4.7 `internal/master/server.go` 与 `internal/master/api/handler.go`：更新注释与台账写入路径说明（添加 + 探活）；验证：`go build ./...` 通过，`grep -rn "注册即落库\|注册表" internal/master` 无残留

## 5. 前端：节点管理页面

- [x] 5.1 `web-client/src/api/c2.js`：新增 `addWorker({ip, port, key})` 调 `/c2/worker/add`；验证：`npm run build`（或 `npm run lint`）通过
- [x] 5.2 新增 `web-client/src/views/C2/NodeManager.vue`：节点表格（名称/类型/地址/规范/版本/在线/最近在线/离线原因/备注），添加对话框（IP、端口、16 位密钥），复用 `/c2/worker/list`、`/c2/worker/probe`、`/c2/worker/remove`，添加/删除仅 admin 可见；验证：页面可列出三类节点、添加成功后列表出现新节点
- [x] 5.3 `web-client/src/router/index.js`：在 RAT 管理下新增 `nodes` 子路由指向 `NodeManager.vue`，标题“节点管理”；验证：侧边栏出现入口，点击可打开页面

## 6. 文档与部署同步

- [x] 6.1 `docs/rpc-spec.md` §1/§2/§7/§8：删除注册箭头与注册令牌说明，改为“master 主动添加节点、worker 不产生启动 RPC”，补充添加节点探测流程与错误语义；验证：`grep -n "RegisterWorker\|注册" docs/rpc-spec.md` 仅剩废弃说明与 ValidateToken
- [x] 6.2 `CLAUDE.md`：更新连接模型、master-worker 架构、配置说明、调试查询与启动参数中的注册描述；验证：`grep -n "注册一次\|自动重试注册\|自动重新注册" CLAUDE.md` 无残留
- [x] 6.3 `openspec/config.yaml` 的 `context`：更新“连接模型（硬约束）”与“构建”中的注册描述为 master 主动纳管；验证：`grep -n "注册一次\|自动重试注册" openspec/config.yaml` 无残留，`openspec validate --all` 通过
- [x] 6.4 `deploy/start.sh`、`deploy/Monitor.sh`、`build/scripts/package.sh`：更新“master 先起/worker 自动重试注册/注册时上报”的注释与提示；验证：`grep -rn "自动重试注册\|注册时自动上报" deploy build` 无残留
- [x] 6.5 Beacons 模板零改动核查：`git diff --stat internal/httpworker/builder/beacons` 为空，`pkg/routes/layout.go` 未改；验证：两条命令均无输出，并在交付说明中写明本次不涉及后门协议

## 7. 集成验证

- [x] 7.1 `go build ./... && go vet ./...` 通过；验证：命令输出无错误
- [x] 7.2 单机冒烟：先启动三个 worker（不启动 master），确认各自终端输出 16 位密钥且无注册/重试日志；再启动 master，用前端“节点管理”分别添加 http/ws/file 节点；验证：三个节点均出现在台账，类型与规范标识正确
- [x] 7.3 失败路径冒烟：用错误密钥添加、用不可达地址添加、用普通用户令牌添加，确认均失败且 `worker` 表无残留；验证：接口响应与 `sqlite3 master.db "select * from worker"` 对比
- [x] 7.4 生命周期冒烟：探活节点、删除节点、重启对端 worker，确认节点不会自动回册；用同一密钥重新添加后恢复；验证：节点列表与探活结果
- [x] 7.5 回归验证：命令下发、主机列表、文件直传、木马生成在添加后的节点上各跑一次；验证：功能与本变更前一致
- [x] 7.6 `mise run openspec-validate` 通过；验证：命令输出

## Workflow follow-up

- 实施完成并逐项勾选后，按项目流程运行 `/opsx:archive master-initiated-node-management`。
- 在归档前确认 `add-httpworker-standalone-mode` 已归档或已放弃；若其先归档，需按其最终需求标题/场景重基本变更的 delta。
