# Tasks

## 1. proto 契约（协议三同步之一）

- [x] 1.1 `git mv pkg/proto/c2worker.proto pkg/proto/httpworker.proto`：服务 `C2WorkerService`→`HttpWorkerService`，删除 `CreatePtySession` rpc 与 `PtySessionReq`/`PtySessionRsp` 消息；验证：新文件内 `grep -c CreatePtySession` 为 0
- [x] 1.2 `pkg/proto/master.proto`：Kind 枚举 `WORKER_C2`→`WORKER_HTTP`、新增 `WORKER_WS`，字段注释同步（http_bind_worker / websocket_bind_worker）；验证：`grep -n WORKER_ master.proto` 只见 HTTP/WS/FILE 三值
- [x] 1.3 新增 `pkg/proto/wsworker.proto`：`WebSocketWorkerService` 仅含 `GetStatus`（复用既有 WorkerStatus 消息）；验证：文件内 rpc 定义只有 GetStatus 一条
- [x] 1.4 按仓库既有方式重生成 `*_grpc.pb.go`/`*.pb.go` 并删除旧 `c2worker*.pb.go`；验证：`go build ./...` 通过且 `pkg/proto` 下无 c2worker 前缀文件

## 2. websocket_bind_worker 骨架（含 pty 搬迁）

- [x] 2.1 新建 `internal/wsworker/server.go`：最小装配（LoadConfig/EnsureAccessKey/NewWorkerRPCServer/RegisterLoopAsync，Kind=`ws`、Spec=`ws/v1`、实现 `WebSocketWorkerService.GetStatus`），不启动任何后门监听；验证：`go build ./internal/wsworker`
- [x] 2.2 `internal/wsworker/localcfg.go`：`ConfigFile="websocket_bind_worker.json"`，字段取 workersdk 通用项（name/rpc_listen/rpc_addr/master_rpc/db/keys），无 routes/public_addr；验证：首启生成配置文件且字段齐全
- [x] 2.3 新建 `cmd/websocket_bind_worker/main.go`（flag 与 http_bind_worker 同构，默认 `./websocket_bind_worker.json`）；验证：`go run ./cmd/websocket_bind_worker -h` 输出用法
- [x] 2.4 `git mv internal/c2worker/pty internal/wsworker/pty`（不接线、不注册路由）；验证：`go build ./...` 通过且 httpworker 内无 pty 引用

## 3. http_bind_worker 更名与 PTY 摘除

- [x] 3.1 `git mv internal/c2worker internal/httpworker`：根包 `c2worker`→`httpworker`，全仓 import 路径批量更新；验证：`go build ./...` 通过
- [x] 3.2 `git mv cmd/c2worker cmd/http_bind_worker`：main.go 默认配置路径改 `./http_bind_worker.json`；验证：`go run ./cmd/http_bind_worker -h`
- [x] 3.3 `internal/httpworker/localcfg/localcfg.go`：`ConfigFile`→`http_bind_worker.json`、DB 默认→`http_bind_worker.db`，并加一次性迁移——目标文件不存在而旧名文件存在时 `os.Rename`（config 与 db 含 `-wal`/`-shm`），打迁移日志；验证：备好旧名文件启动一次，日志出现迁移、新文件生成、routes 数组原样
- [x] 3.4 `internal/httpworker/httplisten/protocol.go`+`handlers.go`：删除 `IdxPTY` 路由注册、`PTYWS` 处理器与 `PTY` 字段（下标 4 落 NoRoute 伪装页）；验证：启动后用 wscat 连 route 4 路径收到安全狗 HTML
- [x] 3.5 `internal/httpworker/rpcserver/server.go`：删除 `CreatePtySession`、`PTY` 字段、`PtyWSRoute` 与 `ptyRoute()`；验证：`grep -rn -i pty internal/httpworker` 只剩 beacons 模板内引用
- [x] 3.6 `internal/httpworker/server.go` 装配层：`Spec="http/v1"`、注册 Kind 用 `WORKER_HTTP`、logger 路径 `/c2worker/*`→`/httpworker/*`、移除 pty/httplisten 注入；验证：启动日志出现 httpworker 前缀且注册成功
- [x] 3.7 `pkg/workersdk/register.go` kindText 与 `pkg/workersdk/meta.go` C2Meta 注释更名（c2worker→http_bind_worker 等）；验证：`grep -rn c2worker pkg/workersdk` 为 0

## 4. master 与前端

- [x] 4.1 `internal/master/registry/registry.go`：`KindC2`→`KindHttp` 并新增 `KindWs`，`CallC2`→`CallHttp`（按 Kind 拨 `HttpWorkerService`）、新增 `CallWs`（拨 `WebSocketWorkerService`），`C2MetaOf`/`Locate` 遍历对象改为 http 类型节点；验证：`go build ./...` 且调用侧引用全部更新
- [x] 4.2 master 启动迁移：`model.Init_db` 或 registry 初始化处一次性 `UPDATE worker SET kind='http', spec='http/v1' WHERE kind='c2'`；验证：预置 `kind='c2'` 记录的 master.db 启动后记录变为 http 且无重复行
- [x] 4.3 `internal/master/api/pty.go` `PTYTask`：解析主机归属节点，Kind 非 ws（当前即 http/file）时返回 Ack 失败「该主机所属节点类型暂不支持超级终端」，不发起任何 RPC；验证：`curl -X POST /api/v1/c2/pty`（带 http 主机 id）返回该提示消息
- [x] 4.4 `web-client/src/views/C2/PTY.vue`：处理失败响应——弹出 message 提示且不建立 WebSocket；`console.vue` 终端 tab 保留；验证：`npm run dev` 手测点击超级终端弹出提示
- [x] 4.5 排查前端节点列表对 kind 的展示映射（硬编码 c2 处改透传）；验证：节点列表正确显示 http/ws/file 类型文本

## 5. Beacons 模板同步（协议三同步之二）

- [x] 5.1 四棵树 `core/send.go` 的 0xB3 分支：由 `go PTY(...)` 改为回报「不支持该功能」结果（沿用 TaskRetInfo 通道）并继续运行；验证：四棵树 `grep -A2 '0xB3' core/send.go` 均为回报分支
- [x] 5.2 四棵树删除 `core/pty.go`（Windows/Linux/ShellCode/Windows/ShellCode/Linux）；验证：`find beacons/http -name pty.go` 为空
- [x] 5.3 四棵树 `config/conf.go`：API 数组下标 4 注释统一改为「4 超级终端（ws 控制面挂载，http 控制面不挂载）」；验证：四棵 conf.go 注释逐字一致
- [x] 5.4 联调生成一次 http 木马（GenerateTrojan linux/windows 各一）确认模板编译链路不受影响；验证：生成请求成功且产物推送 fileworker

## 6. 文档与构建部署（协议三同步之三）

- [x] 6.1 `docs/rpc-spec.md`：服务划分四套、Kind/spec 标识表、删除 CreatePtySession 行、0xB3 标注预留、新增 WebSocketWorkerService 说明、超时表删终端类、配置/库文件名更新；验证：`grep -n c2worker docs/rpc-spec.md` 无未加注记的残留
- [x] 6.2 `pkg/routes/layout.go`：`IdxPTY` 注释改为「超级终端（ws 控制面挂载；http 控制面不挂载，保持占位）」；验证：目检
- [x] 6.3 `CLAUDE.md` 与 `openspec/config.yaml` 的 context：三进程表、目录约定、配置/调试段全部更名（c2worker→http_bind_worker，新增 ws 骨架一行）；验证：两文件 `grep -c c2worker` 仅剩刻意的历史注记（目标 0）
- [x] 6.4 `mise.toml`：`backend-c2worker`→`backend-http-bind-worker`、`build-c2worker`→`build-http-bind-worker`，新增 `backend-websocket-bind-worker`；验证：`mise tasks | grep bind`
- [x] 6.5 `build/scripts/backend.sh`+`package.sh`：二进制名 `vermilion-bird-http-bind-worker`/`vermilion-bird-websocket-bind-worker`、配置与模板打包路径、Dockerfile 文件名引用；验证：`./build.sh backend && ./build.sh package` 跑通
- [x] 6.6 `build/docker/`：`git mv Dockerfile.c2worker Dockerfile.http_bind_worker`（内容 CMD/探测路径同步），compose 服务改名并新增 `vb-websocket-bind-worker`（:7930，无工具链小镜像）；验证：`cd build/dist && docker compose config` 解析无误
- [x] 6.7 `deploy/start.sh`+`Monitor.sh`：二进制与日志名更新，加入 websocket_bind_worker 启动项；验证：目检脚本路径与进程名一致

## 7. 端到端联调验证

- [x] 7.1 四进程联调（master + http_bind_worker + fileworker + websocket_bind_worker）：节点列表出现 http（迁移而来）/file/ws 三条，ws 探活 GetStatus 正常；验证：`/api/v1/c2/worker` 列表接口
- [x] 7.2 升级兼容路径：旧 `c2worker.json`/`c2worker.db` 自动迁移后，存量测试木马心跳、取任务、回结果正常；验证：c2_task_log 有新记录且 host 在线
- [x] 7.3 PTY 拒绝端到端：前端点击超级终端弹出「暂不支持」提示、无 WS 连接建立；验证：浏览器 DevTools Network 无 ws 请求
- [x] 7.4 收尾校验：`mise run openspec-validate` 全绿、`go vet ./...` 无新告警；验证：两命令输出

## Workflow follow-up

- 人工评审本提案与 delta 后执行 `/opsx:apply split-bind-worker-by-transport` 实施。
- 归档前把主 spec（worker-registry / rpc-contract / beacon-protocol / trojan-builder）Purpose 与场景标题中残留的 c2worker 字样直接编辑清理（delta 的 MODIFIED 不支持场景标题改名）。
- 实施完成、任务全勾后 `/opsx:archive split-bind-worker-by-transport`。
