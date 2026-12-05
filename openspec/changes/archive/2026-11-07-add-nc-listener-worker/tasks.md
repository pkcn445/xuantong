# Tasks

## 1. 协议与共享层

- [x] 1.0 创建 OpenSpec 变更工件（proposal / design / specs delta / tasks）并通过校验。验证：`openspec validate --all` 通过
- [x] 1.1 `pkg/proto/ncworker.proto`：新增 `NcWorkerService`（GetStatus / ListHosts / SetHostRemark / CloseHost / RemoveHost / CreateOperatorSession）及 NcHostMsg / 请求响应消息。验证：`protoc` 生成后 `go build ./pkg/proto/...` 通过
- [x] 1.2 `pkg/proto/common.proto`：`WorkerKind` 增加 `WORKER_NC = 5`，更新“五套规范”与 `WorkerStatus` 的 kind/meta_json 注释；`protogen.sh` 加入 `ncworker.proto` 并重新生成。验证：`pkg/proto` 下存在 `ncworker.pb.go` / `ncworker_grpc.pb.go`，`go build ./...` 通过
- [x] 1.3 `pkg/model/nc_host.go`：新增 `NcHost` 模型与 `TableName()="nc_host"`；`pkg/model/db.go` 增加 `NcModels()`。验证：`go test ./pkg/model/...` 通过
- [x] 1.4 `pkg/workersdk/meta.go`：新增 `NcMeta{PublicAddr, RoutePath, ShellPorts}` 与 `MarshalNcMeta` / `ParseNcMeta`。验证：`go test ./pkg/workersdk/...` 通过

## 2. nc_worker 进程

- [x] 2.1 `internal/ncworker/localcfg`：`nc_worker.json` 配置（name/listen/public_addr/shell_bind/shell_ports/rpc_listen/rpc_addr/route/route_path/db/cert_dir/operator_ttl_seconds/scrollback_bytes/keys）、首启生成、key.txt、端口校验与去重、route_path 复用。验证：单测覆盖默认值、多端口、重复/冲突端口、二次加载
- [x] 2.2 `internal/ncworker/hub/ring.go`：有界 ring buffer（写入裁剪、快照）。验证：单测覆盖回绕、裁剪顺序、空/超长输入
- [x] 2.3 `internal/ncworker/hub/hub.go`：多端口 accept 循环、连接级 `nc_host` 落库、读循环 drain、离线收尾、TCP keepalive、启动遗留在线清理。验证：单测用 loopback 连接断言记录上线/离线与重启清理
- [x] 2.4 `internal/ncworker/hub`（操作员部分）：token 铸发与预占、单次使用、TTL/clamp、janitor、WS 挂载/释放、单占用错误、ring 回放、背压断开慢浏览器。验证：单测覆盖第二个 token 被拒、复用被拒、升级失败重试、断开释放
- [x] 2.5 `internal/ncworker/rpcserver`：实现 NcWorkerService；GetStatus 返回 kind `nc`、spec `nc/v1`、HostCount/TaskCount、meta_json；ListHosts/SetHostRemark/CloseHost/RemoveHost/CreateOperatorSession 语义。验证：`go test ./internal/ncworker/...` 通过；RPC 集成测试覆盖 GetStatus/ListHosts/CreateOperatorSession/SetHostRemark/CloseHost
- [x] 2.6 `internal/ncworker/server.go` + `cmd/nc_worker/main.go`：装配 DB/RPC/操作员 HTTP 数据面/多端口监听；先绑定 gRPC、反弹端口与 HTTP 端口再打印 16 位密钥；CLI 覆盖开关。验证：进程级联调首启生成配置与密钥并监听配置端口

## 3. master

- [x] 3.1 `internal/master/registry/registry.go`：`KindNc`、`KindOf`、`normalizeKind`、`AddNode` 白名单、`Discover` NC 探针、`FindByName`、`CallNc`、`ProbeNc`、`NcMetaOf`。验证：`TestDiscoverNcNode` 与既有 registry 测试通过
- [x] 3.2 `internal/master/api/nc.go` + `internal/master/console.go`：五个 `/c2/nc/*` 路由、kind 校验、Ack/错误映射、返回视图排序。验证：`go build ./internal/master/...` 通过；进程级联调调用五个接口
- [x] 3.3 `internal/master/api/host.go` + `dashboard.go`：`workerList` 透出 nc 的 `public_addr`/`route_path`/`shell_ports`；`WorkerProbe` 支持 nc；仪表盘 byKind 初始化 nc。验证：`go test ./internal/master/api/...` 与 `go build ./...` 通过
- [x] 3.4 `pkg/model/audit.go` + master 审计：新增 `nc_open` / `nc_remark` / `nc_close` / `nc_remove` 常量与中文标签；handler 显式审计且不写 token/ws。验证：进程级联调执行日志出现四个动作且不含凭证/ws 地址

## 4. 前端

- [x] 4.1 `web-client/src/api/nc.js`、`normalize.js`、`format.js`、`store/index.js`：API 封装、`ncHostView`、`WORKER_TYPE.nc`、`ncNodes` getter；`workerView` 增加 shellPorts。验证：`npm test` 16 项通过（含 nc 用例）
- [x] 4.2 `web-client/src/views/host/NcHostPanel.vue` + `views/host/index.vue`：主机管理双 Tab、nc 节点下拉、列表/筛选/分页/备注/下线/删除、响应式。验证：`npm run build` 通过
- [x] 4.3 `web-client/src/components/NcTerminalDialog.vue`：申请凭证、直连 WS、xterm 输入输出、回车转 LF、重连/关闭仅 detach、错误提示。验证：`npm run build` 通过；进程级 WebSocket 客户端完成回放→输入→回显闭环
- [x] 4.4 `views/worker/index.vue` + `views/dashboard/index.vue`：nc 类型筛选/统计/详情 shell_ports、仪表盘类型分布。验证：`npm run build` 通过，节点列表可显示 NC 监听器

## 5. 构建、部署与文档

- [x] 5.1 `build/scripts/common.sh`、`package.sh`：节点短名/别名/二进制/命令/服务/描述、用法文本；nc 只打二进制。验证：`./build.sh nodes` 列出 nc；`./build.sh backend nc` 产出 28M 二进制
- [x] 5.2 `build/docker/Dockerfile`、`build/docker/docker-compose.yml`：nc_worker 构建 target、端口 4444/27005/7940、数据卷与 `XT_NC_SHELL_PORTS` 参数。验证：`docker compose -f build/docker/docker-compose.yml config -q` 通过（本机 Docker daemon 无权限，未执行镜像构建）
- [x] 5.3 `deploy/start.sh`、`deploy/Monitor.sh`、`mise.toml`、`.gitignore`、`.dockerignore`：加入 nc 进程/任务/配置忽略。验证：grep 五进程名称齐全
- [x] 5.4 `docs/rpc-spec.md`、`CLAUDE.md`、`openspec/config.yaml`、`build/README.md`、`web-client/README.md`：五进程架构、NcWorkerService、nc/v1、meta_json、配置/库表/端口与 UI 说明。验证：相关文档无“四进程/三类 worker”未更新残留（历史归档除外）

## 6. 验证与收尾

- [x] 6.1 `pkg/proto/protogen.sh` 重新生成；`go build ./...`、`go test ./...` 通过；变更包 `go vet` 通过。验证：全量 build/test 退出码 0；`go vet ./...` 仅剩 `pkg/bof` 既有的 unsafe.Pointer 警告（与本变更无关）
- [x] 6.2 `cd web-client && npm test && npm run build` 通过，产物更新。验证：16 项测试通过，`dist/index.html` 生成
- [x] 6.3 本机端到端：Redis 替身 + master + nc_worker；添加节点；loopback 模拟反弹；主机列表、终端回放/收发、第二操作员占用、离线历史、备注、下线、删除、审计脱敏全部通过。验证：`/tmp/nc_e2e/run_e2e.py` 输出 `PASS`，审计动作 `nc_open/nc_remark/nc_close/nc_remove`
- [x] 6.4 `openspec validate --all` 通过；tasks 全部勾选。验证：13 项通过，0 项失败
