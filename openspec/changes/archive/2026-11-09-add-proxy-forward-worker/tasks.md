# Tasks

## 1. 协议与共享层

- [x] 1.0 创建 OpenSpec 变更工件（proposal / design / specs delta / tasks）并通过校验。验证：`openspec validate --all` 通过
  - 结果：工件齐备，`openspec validate --all` 全过（0 失败）。
- [x] 1.1 `pkg/proto/proxyworker.proto`：新增 `ProxyWorkerService`（GetStatus / CreateForward / CloseForward / RemoveForward / ListForwards / SetForwardRemark / GetForwardTask）及消息。验证：`protoc` 生成后 `go build ./pkg/proto/...` 通过
- [x] 1.2 `pkg/proto/common.proto`：`WorkerKind` 增加 `WORKER_PROXY = 6`，更新服务数量与 `WorkerStatus.meta_json` 注释；`protogen.sh` 加入 `proxyworker.proto` 并重新生成。验证：生成 `proxyworker.pb.go` / `proxyworker_grpc.pb.go`，`go build ./...` 通过
- [x] 1.3 `pkg/workersdk/meta.go`：新增 `ProxyMeta{PublicAddr, RoutePath, ForwardBind, ForwardPublicHost, PortMin, PortMax}` 与 Marshal/Parse。验证：`go test ./pkg/workersdk/...` 通过
- [x] 1.4 `pkg/crypto/crypto.go`：新增 `DeriveKey(material ...string) string`（SHA-256 前 16 原始字节）。验证：单测固定向量、长度 16、不同输入不同输出
- [x] 1.5 `pkg/model/proxy_forward.go` + `pkg/model/db.go`：`ProxyForward` 模型、`TableName()="proxy_forward"`、CRUD 与 `ProxyModels()`。验证：`go test ./pkg/model/...` 通过
- [x] 1.6 `pkg/model/audit.go`：新增 `proxy_forward_create/close/remove/remark/redispatch` 常量与中文标签。验证：`go build ./pkg/model/...` 通过

## 2. proxy_worker 进程

- [x] 2.1 `internal/proxyworker/localcfg`：配置结构、默认值、`key.txt`、`--init`/`--regen-key`、route_path 复用、`Validate`（keys.key 16 位、端口区间、监听地址）。验证：单测覆盖首启、二次加载、非法配置
- [x] 2.2 `internal/proxyworker/forward/manager.go`：转发状态机、端口绑定/恢复、幂等 Create、Close/Remove/List/SetRemark、bind_error 30s 重试、资源上限。验证：单测覆盖创建/重复端口/越界/幂等/close 释放/重启恢复
- [x] 2.3 `internal/proxyworker/forward/control.go`：控制 WS、generation、单写协程、hello/ready、open、error、替换旧连接 4002、断开清理。验证：单测覆盖重连、旧 generation 清理、并发写 `-race`
- [x] 2.4 `internal/proxyworker/forward/data.go` + `crypt.go`：stream token、AES 派生与帧、双向泵、FIN 半关闭、解密失败处理。验证：集成测试本地 echo 目标 + 假后门，断言密文往返与半关闭
- [x] 2.5 `internal/proxyworker/rpcserver`：七方法实现；GetStatus kind/spec/meta/计数；仅 CreateForward/GetForwardTask 返回 key/任务内容。验证：真实 gRPC 测试覆盖 GetStatus/Create/List/Close/Remove/GetForwardTask
- [x] 2.6 `internal/proxyworker/server.go` + `cmd/proxy_worker/main.go`：装配 DB/Manager/gRPC/数据面；先绑定端口再打印密钥；CLI 覆盖项。验证：`go run ./cmd/proxy_worker --init` 生成配置与 key.txt；进程级联调监听成功

## 3. master

- [x] 3.1 `internal/master/registry/registry.go`：`KindProxy`、`KindOf`、`normalizeKind`、`AddNode` 白名单、Discover Proxy 探针、FindByName、`CallProxy/ProbeProxy/ProxyMetaOf`。验证：registry 单测覆盖 Discover proxy 与既有类型不回归
- [x] 3.2 `internal/master/api/proxy.go` + `console.go`：六个 `/c2/proxy/*` 路由；创建编排（节点/主机/listener 校验、UUID、CreateForward、0xB5、失败 RemoveForward）；close/remove/remark/redispatch；响应与审计不含 key/ws 地址。验证：`proxy_test.go` 成功/回滚/参数非法/脱敏
- [x] 3.3 `internal/master/api/host.go` + `dashboard.go`：workerList 透出 proxy meta、WorkerProbe 支持 proxy、仪表盘 byKind 增加 proxy。验证：`go test ./internal/master/api/...` 通过
- [x] 3.4 `internal/master/api/tasksummary.go` + `cmd.go`：0xB5 摘要与 `redactTaskContent` 脱敏（隐藏 ws 地址与 key）。验证：tasksummary/redact 单测覆盖 0xB5
- [x] 3.5 `internal/master/api/audit.go` + `pkg/model/audit.go`：创建/关闭/删除/备注/重新下发落执行日志且不含敏感字段。验证：handler 测试检查审计内容

## 4. 后门模板（四棵树）

- [x] 4.1 四棵 `core/send.go`：`task_deal` 的 if/else 链新增 0xB5 分支调用 `go Proxy(...)`；存量未知类型仍回「不支持该功能」。验证：四树 `grep 0xB5` 齐全
- [x] 4.2 四棵 `core/proxy.go`（同平台逐字节一致、跨平台仅 module 导入名不同）：四段解析、进程内去重、控制握手/重连/退出码、open 处理、target/数据 WS、AES 帧、FIN 半关闭、读超时 + pong。验证：四树分别 `go build -mod=vendor ./...`
- [x] 4.3 四棵 `tools/aestools.go`：新增 `AESDecryptSafe` 与 `DeriveKey`，`AESDecrypt` 委托安全实现（合法输入行为不变）。验证：畸形 hex/非整块/非法 padding 不 panic
- [x] 4.4 `internal/httpworker/builder/beacon_parity_test.go`：断言四树 0xB5 分支、四份 proxy.go 与 DeriveKey/AESDecryptSafe 一致性。验证：`go test ./internal/httpworker/builder/...` 通过

## 5. 前端

- [x] 5.1 `web-client/src/api/proxy.js`、`normalize.js`（proxyForwardView/workerView/0xB5 脱敏）、`format.js`（WORKER_TYPE/WORKER_CATEGORY proxy）、`store/index.js`（proxyNodes）。验证：`npm test` 通过（新增用例）
- [x] 5.2 `web-client/src/views/proxy/index.vue` + `router/index.js`：代理管理一级模块、节点下拉、筛选/搜索/统计/表格/分页/备注/关闭/删除/重新下发、新建转发弹窗、响应式。验证：`npm run build` 通过；浏览器联调创建与列表
- [x] 5.3 `views/worker/index.vue` + `views/dashboard/index.vue`：四类节点统计/筛选/详情区块；仪表盘类型分布与颜色增加 proxy。验证：`npm run build` 通过，节点管理与仪表盘可见代理节点

## 6. 构建、部署与文档

- [x] 6.1 `build/scripts/common.sh`：节点短名 proxy、别名、二进制、cmd、compose 服务、描述。验证：`./build.sh nodes` 列出 proxy
- [x] 6.2 `build/docker/Dockerfile` + `docker-compose.yml` + `.env.example`：proxy_worker stage、7950/27006、转发端口区间、数据卷。验证：`docker compose config -q` 通过
- [x] 6.3 `mise.toml`、`deploy/start.sh`、`deploy/Monitor.sh`、`.gitignore`、`.dockerignore`：进程/任务/忽略项。验证：grep 六进程齐全
- [x] 6.4 `docs/rpc-spec.md`、`docs/deployment.md`、`build/README.md`、`README.md`、`CLAUDE.md`、`openspec/config.yaml`：六进程/五类 worker/四类展示、ProxyWorkerService、0xB5、配置/库表/端口。验证：无“五进程/三类节点/五套服务”未更新残留（历史归档除外）

## 7. 验证与收尾

- [x] 7.1 根模块 `go build ./...`、`go test -race`（排除既有 `pkg/bof` 的 checkptr 限制）、`go vet`（仅剩既有 pkg/bof unsafe.Pointer 警告）。验证：相关包全部 ok
- [x] 7.2 代理 worker 集成测试：创建转发 → 假后门控制/数据 WS → 外部 TCP echo；并发 32 客户端 `-race`；token 复用 401；CloseForward 后 401 且端口释放；Restore 将端口占用置 bind_error；半关闭。验证：测试 PASS
- [x] 7.3 四棵模板树分别 `go build -mod=vendor ./...`。验证：四棵树编译成功
- [x] 7.4 `cd web-client && npm test && npm run build`。验证：测试通过、`dist/index.html` 生成
- [x] 7.5 `openspec validate --all` 通过；tasks 全部勾选。验证：无失败项
- [ ] 7.6 真实后门 + UI 全链路手工联调：起 master + http_bind_worker + proxy_worker；添加节点；生成并运行真实后门；在代理管理页创建转发并访问；验证断线重连、重新下发、关闭/删除与审计脱敏（本机已完成进程级 --init/监听冒烟与 in-process 隧道集成测试，完整 UI 链路待目标环境验证）
