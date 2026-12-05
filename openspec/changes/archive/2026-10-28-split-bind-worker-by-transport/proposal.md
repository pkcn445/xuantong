# Proposal

## Why

当前唯一的后门回连 worker（c2worker）以 HTTP 轮询为唯一传输，却捆绑着「超级终端」PTY 中继：HTTP 轮询没有实时长连接，终端交互只能靠被控端额外回连 WebSocket 通道（控制面下标 4）勉力支撑，能力边界与传输能力错配。不拆分的后果：后续引入 WebSocket 传输的植入端时，PTY 等实时能力会被迫继续寄生在 HTTP worker 上，每新增一种传输都要改动同一个进程，职责持续劣化。本次按传输类型拆分 bind worker：c2worker 更名为 http_bind_worker 并摘除 PTY，新建 websocket_bind_worker 骨架承载实时通道（PTY 后续迁入），为多传输并行铺路。

## What Changes

- **BREAKING** c2worker 更名 http_bind_worker：`cmd/c2worker`→`cmd/http_bind_worker`、`internal/c2worker`→`internal/httpworker`；proto 服务 `C2WorkerService`→`HttpWorkerService`（`pkg/proto/c2worker.proto`→`httpworker.proto`）；worker 类型 Kind `c2`→`http`；spec 标识 `c2/v1`→`http/v1`；配置文件 `c2worker.json`→`http_bind_worker.json`、库文件 `c2worker.db`→`http_bind_worker.db`（首启检测旧名文件自动迁移，路由复用不断、存量木马不失联）；**表名 `c2_hostinfo` / `c2_hostfile` / `c2_task_log` 保持不变**（升级部署主机与任务历史不丢）。
- **BREAKING** PTY（超级终端）从 http_bind_worker 摘除：`HttpWorkerService` 删除 `CreatePtySession` 与 `PtySessionReq`/`PtySessionRsp`；httplisten 不再挂载控制面下标 4（未挂载路由回落安全狗伪装页，与数据面预留下标行为一致）；`internal/c2worker/pty` 包整体迁移至 websocket_bind_worker 名下保留（不接线，待后续开发）。
- 控制面路由条数与下标语义**不变**：仍 6 条，下标 4 语义保留为「超级终端」（占位，待 websocket 控制面挂载），存量已生成木马回连不受影响。
- master 侧终端入口保留：操作员对 http 类型节点的主机发起超级终端时，master MUST 以可读提示拒绝（不再向 worker 发起调用）；前端终端入口保留并展示该提示。
- 后门模板（Beacons 四棵树）：收到 0xB3 任务 MUST 回报「不支持该功能」结果并继续运行（对齐 0xA3 在不支持平台的既有模式），不再回连 API[4]；删除 `core/pty.go` 终端客户端实现；`conf.go` 的 API[4] 槽位保留、四棵树下标注释保持一致。
- 新增 websocket_bind_worker 最小骨架：`cmd/websocket_bind_worker` + `internal/wsworker`，复用 workersdk 注册（Kind `ws`、spec `ws/v1`、新 proto 服务 `WebSocketWorkerService` 仅含 `GetStatus`）、配置 `websocket_bind_worker.json` 首启自动生成；无后门监听、无业务面。
- master 台账一次性迁移：启动时把存量 `kind='c2'` 的 worker 记录改写为 `http`（spec 同步 `c2/v1`→`http/v1`），避免新旧两条记录并存。
- 构建与部署同步更名：`mise.toml`、`build/scripts/{backend,package}.sh`、`build/docker/*`（Dockerfile 与 compose，新增 vb-websocket-bind-worker 服务）、`deploy/{start,Monitor}.sh`、`docs/rpc-spec.md`、`CLAUDE.md`、`openspec/config.yaml` 上下文。

## Capabilities

### New Capabilities

（无——WebSocket 控制面协议与 PTY 会话能力属后续提案，本次只落骨架注册。）

### Modified Capabilities

- `worker-registry`: worker 类型集合 `c2`/`file` 扩为 `http`/`ws`/`file`；规范标识示例更新为 `http/v1`、`ws/v1`、`file/v1`；master 按 Kind 路由到 `HttpWorkerService`/`WebSocketWorkerService`/`FileWorkerService`；新增「ws 骨架注册即入册、可探活、无业务面」的要求；主机归属解析的遍历对象由 c2worker 更名为 http 类型节点。
- `rpc-contract`: gRPC 服务划分由三套改四套（`HttpWorkerService` 去 `CreatePtySession`、新增 `WebSocketWorkerService{GetStatus}`）；master 对 http 类型节点的终端会话请求 MUST 以 Ack 失败返回可读提示；超时类别表移除「终端会话创建类」。
- `beacon-protocol`: 控制面下标 4 保留「超级终端」语义，但 http 控制面 MUST NOT 挂载该下标（未匹配返回伪装页）；0xB3 任务内容格式保留为预留码位，http 族植入端收到 MUST 回报不支持。
- `trojan-builder`: 行为主体 `c2worker` 全部更名为 `http_bind_worker`（行为不变，纯主体改名）。

## Impact

- **进程与代码**：`cmd/c2worker`、`internal/c2worker` 全部子包（transport/httplisten/hostmgr/pty/builder/localcfg/rpcserver）、`internal/master/{api,registry,rpcserver}`（PTYTask 改为按节点类型拒绝提示、台账迁移）、`pkg/proto`（`master.proto` Kind 枚举、`c2worker.proto` 更名去 PTY、新增 `wsworker.proto`、全部生成代码重生成）、`pkg/workersdk`（kindText、meta 注释）、`pkg/routes/layout.go`（IdxPTY 注释）、`web-client/src/views/C2/PTY.vue`（失败提示处理）。
- **协议面三处同步（硬规矩）**：`pkg/proto/*.proto` + `docs/rpc-spec.md` + Beacons 模板 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}/`——`core/send.go` 的 0xB3 分发改为回报不支持、删除 `core/pty.go`、`config/conf.go` 注释更新，四棵树保持一致。
- **数据与配置**：`c2worker.json`→`http_bind_worker.json`、`c2worker.db`→`http_bind_worker.db`（含 `-wal`/`-shm`）首启自动迁移；master 库 `worker` 表 kind 一次性改写；表名与前缀不动；master 控制台 API 前缀 `/api/v1/c2` 不动（前端除 PTY 提示外零改动）。
- **构建与部署**：`mise.toml`（backend/build 任务）、`build/scripts/{backend,package}.sh`、`build/docker/`（`Dockerfile.c2worker`→`Dockerfile.http_bind_worker`、compose 服务改名并新增 vb-websocket-bind-worker `:7930`）、`deploy/{start,Monitor}.sh`、`build/README.md`。
- **兼容性**：存量木马回连不受影响（路由条数、下标、端口、密钥均不变；升级前生成的木马体内残留的 PTY 客户端代码永不触发——master 不再下发 0xB3）。proto 服务名与 Kind 变更属破坏性演进，升级部署 MUST 三进程同版本一起替换，新旧混跑不互通（本项目按整体发版管理，无并存期需求）。
