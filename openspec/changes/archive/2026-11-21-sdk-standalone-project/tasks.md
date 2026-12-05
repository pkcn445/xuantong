# Tasks

## 1. 项目骨架与版本

- [x] 1.1 新增 `sdk/VERSION`（`1.0.0`）与 `sdk/CHANGELOG.md`（记录本次项目化变更）——验证：两文件存在，CHANGELOG 首条与 VERSION 一致
- [x] 1.2 新增 `sdk/Makefile`：`fmt` / `vet` / `test` / `check` / `spec` / `build` / `dist` 目标——验证：`cd sdk && make test` 通过
- [x] 1.3 新增 `sdk/.gitignore`：节点运行时配置、`key.txt`、证书目录、`dist/`、本地数据库——验证：`git status` 不出现运行时产物
- [x] 1.4 重写 `sdk/README.md`：独立项目定位、五类包与规范入口、三步接入、验证命令、分发与版本——验证：README 内不再出现 `rpc_token` / 进程间 TLS / 双令牌
- [x] 1.5 新增 `sdk/examples/README.md` 并把 `listenerworker/demo_tcp` 迁到 `sdk/examples/listener-tcp`——验证：`cd sdk && go run ./examples/listener-tcp` 可启动并打印接入密钥

## 2. 规范标准 `sdk/spec/`

- [x] 2.1 新增 `sdk/spec/README.md`：规范版本 `xt-worker-contract/v1`、术语（MUST/MUST NOT/SHOULD/MAY）、阅读顺序、与 proto/主仓规范的关系——验证：文档含版本、术语表与目录索引
- [x] 2.2 新增 `sdk/spec/rpc-contract.md`：固定服务名、方法集、鉴权与 fail-closed、业务失败与节点故障边界、GetStatus 身份字段、能力声明、禁止事项、版本演进——验证：五类服务的服务名与方法总数与 proto 一致
- [x] 2.3 新增 `sdk/spec/rpc/listenerworker.md`：13 个方法（含 2 个可选）的请求/应答语义、可选方法降级、任务中转与结果关联、meta/capability——验证：方法表逐项与 `sdk/proto/listenerworker.proto` 对齐
- [x] 2.4 新增 `sdk/spec/rpc/ptyworker.md`：3 个方法、会话凭证语义、`dp_key_v1` 特征——验证：方法表逐项与 `ptyworker.proto` 对齐
- [x] 2.5 新增 `sdk/spec/rpc/fileworker.md`：16 个方法（含 3 个可选 curl 方法）、六桶与凭据语义、流式分片、`cred_handshake_v1`——验证：方法表逐项与 `fileworker.proto` 对齐
- [x] 2.6 新增 `sdk/spec/rpc/ncworker.md`：6 个方法（含可选 `ReleaseOperatorSession`）、单占用与凭证释放语义——验证：方法表逐项与 `ncworker.proto` 对齐
- [x] 2.7 新增 `sdk/spec/rpc/proxyworker.md`：7 个方法、16 位转发 key、幂等与重下发语义——验证：方法表逐项与 `proxyworker.proto` 对齐
- [x] 2.8 新增 `sdk/spec/listener-plugin-loading.md`：0xA8 五段格式、监听器不透明中转义务、任务标识与结果关联、凭据卫生、`plugin.load` 能力声明、测试向量与反例——验证：文档覆盖 BOF/非 BOF/Linux memfd 三种分支
- [x] 2.9 新增 `sdk/spec/listener-builder.md`：`builder-menu/v1` 五段菜单、`GeneratePayload` 二次校验、`push_grants` 数据面落库、错误语义与降级——验证：文档与 `workersdk.ValidateBuilderMenu` 约束一致
- [x] 2.10 新增 `sdk/spec/conformance.md`：L0–L4 合规等级、检查清单、`workercheck` 用法与退出码——验证：五个等级都有可执行判定项

## 3. 机读契约与校验

- [x] 3.1 新增 `sdk/cmd/specgen/main.go`：从 proto 服务描述符生成 `sdk/spec/rpc-manifest.json`（服务、方法、请求/应答、流式、可选标记）——验证：`cd sdk && go run ./cmd/specgen` 生成的文件稳定、二次运行无 diff
- [x] 3.2 新增 `sdk/conformance/contract.go`：内置五份契约（从 proto 描述符读取），暴露 `Contracts()` / `Lookup(service)`——验证：`go test ./conformance/` 通过
- [x] 3.3 新增 `sdk/conformance/server.go`：`CheckServer(*grpc.Server)` 校验已注册服务与方法集，缺失/多余方法均报错——验证：单测用缺方法与多方法的假服务端均失败
- [x] 3.4 新增 `sdk/conformance/client.go`：`CheckNode(ctx, addr, key, kind)` 按方法表拨号探测，区分必需方法失败与可选方法 `UNIMPLEMENTED`——验证：单测用 SDK 装配的节点应全绿，缺方法节点应报错
- [x] 3.5 `sdk/internal/node` 增加 `VerifyContract(srv, service)`，五类 SDK 包在注册后调用——验证：`cd sdk && go test ./...` 通过
- [x] 3.6 新增 `sdk/cmd/workercheck/main.go`：`-addr` / `-key` / `-kind` 参数，输出逐项报告与结论——验证：对 `examples/listener-tcp` 实跑返回 exit 0，错密钥返回非 0
- [x] 3.7 新增 `sdk/conformance/manifest_test.go`：断言签入的 `rpc-manifest.json` 与 proto 描述符一致——验证：手工改清单任一方法名后测试失败

## 4. 监听器插件加载标准代码

- [x] 4.1 新增 `sdk/listenerworker/plugin.go`：任务类型常量（0xA8 及常用类型）、`PluginLoadTask` 结构、`Content()` / `ParsePluginLoadTask()` / `Validate()`——验证：单测覆盖五段含分隔符、BOF 参数、空值
- [x] 4.2 绑定校验明确只用于测试/工具：包文档与函数注释标注「不得用于改写 SendCommand 转发内容」——验证：注释含 MUST NOT 说明
- [x] 4.3 新增 `sdk/listenerworker/plugin_test.go`：合法/非法凭据、缺失段、凭据不得回显——验证：`go test ./listenerworker/` 通过
- [x] 4.4 更新 `sdk/examples/listener-tcp`：任务队列按主机隔离、返回稳定 task_id、声明 `plugin.load` 能力并演示 opaque 排队——验证：示例编译运行，SendCommand 返回非空 task_id

## 5. 文档同步与清理

- [x] 5.1 重写 `sdk/docs/worker-package.md`：删除 `XT_RPC_TOKEN` / `rpc_token` / TLS / `cert_dir`，保留 `xt-package/1` 与部署结果格式——验证：全文检索无 `rpc_token` / `XT_RPC_TOKEN` / 进程间 CA
- [x] 5.2 同步 `sdk/docs/rpc-spec.md`：从主仓 `docs/rpc-spec.md` 复制并做模块内路径改写（`sdk/` 前缀 → SDK 根）——验证：与主仓正文逐段一致，仅路径前缀与副本声明不同
- [x] 5.3 清理五类 SDK 包文档注释中的「进程间证书、双令牌鉴权」——验证：`grep -rn "双令牌\|进程间证书" sdk --include=*.go`（排除 vendor）无结果
- [x] 5.4 更新 `CLAUDE.md` SDK 段与 `docs/architecture.md` 的示例路径/规范入口——验证：文档中的路径真实存在

## 6. 验证

- [x] 6.1 SDK 门禁：`cd sdk && gofmt -l .`（排除 vendor）无输出、`go vet ./...`、`go test ./...`、`go build ./...` 全通过——验证：四条命令退出码均为 0
- [x] 6.2 独立分发包验证：把 `sdk/` 复制到临时目录（不带主仓），离线 `go build ./...` 与 `go test ./...` 通过——验证：临时目录构建成功
- [x] 6.3 端到端合规检查：启动 `examples/listener-tcp`，用 `workercheck` 以正确密钥检查通过、错误密钥被拒——验证：退出码 0 / 非 0 各一次
- [x] 6.4 主仓回归：`go build ./...` 通过；`go test ./internal/master/registry/` 通过——验证：SDK 变更未影响主仓引用
- [x] 6.5 `openspec validate --all` 通过，本变更 tasks 逐项勾选——验证：校验输出无 error
