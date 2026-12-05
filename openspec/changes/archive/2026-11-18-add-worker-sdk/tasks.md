# Tasks

## 1. 共享脚手架 `sdk/internal/node`

- [x] 1.1 新建 `sdk/internal/node/node.go`：定义节点配置结构（`name`/`rpc_listen`/`rpc_addr`/`cert_dir`/`public_addr`/`route_path`/`keys.rpc_token`）+ `LoadConfig`（复用 `workersdk.LoadConfig`，不存在则生成、0600 回写、缺省补齐）+ `EnsureAccessKey`（复用 `workersdk.EnsureAccessKey`，key.txt 与配置同目录）（验证：`go build ./sdk/...` 通过；单测断言首启生成配置与 key.txt、二次启动不回退密钥）
- [x] 1.2 `sdk/internal/node/node.go`：实现 `Certs` 装配（复用 `pkg/rpc.EnsureRPCCerts`，以 `rpc_token` 派生 CA、缺失自签自愈）+ `NewGRPCServer`（复用 `workersdk.NewWorkerRPCServer`，双令牌）+ `Listen`（起 gRPC 监听）（验证：`sdk/internal/node` 单测断言错误令牌被拒、正确令牌放行）
- [x] 1.3 `sdk/internal/node/node.go`：实现启动横幅（节点名、gRPC 监听地址、**16 位接入密钥**、「到 master 前端添加节点」提示——措辞与内置 worker 一致）与退出处理（ctx 取消 / SIGINT / SIGTERM → 优雅关闭）（验证：`sdk/internal/node` 单测断言横幅含接入密钥与提示语）

## 2. `sdk/ptyworker`（终端节点，kind=pty，spec=pty/v1）

- [x] 2.1 `sdk/ptyworker/sdk.go`：定义 `Service` 接口（`CreateSession`、`CloseSession`，签名逐字对应 proto）+ `Options`（`Name`/`Version`/`PublicAddr`/`RoutePath`/`Features`/`ExtraCapability`/`Stats`）+ 可选接口（暂不设）+ 包文档（明示只覆盖 master RPC 控制面、数据面按 rpc-spec §3.4 自理）（验证：`go build ./sdk/ptyworker` 通过；`go doc` 可见接口方法与 proto 对应）
- [x] 2.2 `sdk/ptyworker/server.go`：gRPC 适配层（嵌入 `pb.UnimplementedPtyWorkerServiceServer`）；实现 `GetStatus`（kind=pty、spec=pty/v1、uptime、`detail_json` 取 `sysinfo.DetailJSON()`、`meta_json` 用 `workersdk.MarshalPtyMeta` 拼 `PtyMeta`、`capability_json` 取 `workersdk.BuiltinCapabilityJSON(workersdk.CapKindPty)` ⊕ `ExtraCapability`）；业务方法转发到 `Service`（验证：`sdk/ptyworker` 契约测试断言 kind/spec/meta 解析结果）
- [x] 2.3 `sdk/ptyworker/run.go`：`Run(ctx, svc, opts)` 一把梭（配置 → key.txt → 证书 → 双令牌 server → 注册 → 监听 → 横幅 → 退出）+ `New(svc, opts)` 只装配 gRPC server（验证：`go build ./sdk/ptyworker` 通过；`Run` 在测试里起一个真实监听并能被 `pkg/rpc` 客户端 `GetStatus` 打通）
- [x] 2.4 `sdk/ptyworker/server_test.go` + `example_test.go`：契约测试（GetStatus 组装 / 业务方法转发 / 错误令牌 `Unauthenticated` / 正确令牌放行）+ 可编译示例（验证：`go test ./sdk/ptyworker` 全绿）

## 3. `sdk/proxyworker`（端口转发代理节点，kind=proxy，spec=proxy/v1）

- [x] 3.1 `sdk/proxyworker/sdk.go`：`Service` 接口（`CreateForward`/`CloseForward`/`RemoveForward`/`ListForwards`/`SetForwardRemark`/`GetForwardTask`）+ `Options`（含 `ForwardBind`/`ForwardPublicHost`/`PortMin`/`PortMax`，进 `ProxyMeta`）+ 包文档（验证：`go build ./sdk/proxyworker` 通过）
- [x] 3.2 `sdk/proxyworker/server.go`：适配层 + `GetStatus`（kind=proxy、spec=proxy/v1、`meta_json` 用 `workersdk.MarshalProxyMeta`、能力清单 `CapKindProxy`）（验证：契约测试断言 meta 字段与 `ProxyMeta` 一致）
- [x] 3.3 `sdk/proxyworker/run.go` + `server_test.go` + `example_test.go`：`Run`/`New` + 契约测试 + 示例（验证：`go test ./sdk/proxyworker` 全绿）

## 4. `sdk/ncworker`（nc 监听器节点，kind=nc，spec=nc/v1）

- [x] 4.1 `sdk/ncworker/sdk.go`：`Service` 接口（`ListHosts`/`SetHostRemark`/`CloseHost`/`RemoveHost`/`CreateOperatorSession`）+ **可选**接口 `SessionReleaser`（`ReleaseOperatorSession`，未实现回 `UNIMPLEMENTED`）+ `Options`（含 `ShellPorts`，进 `NcMeta`）+ 包文档（验证：`go build ./sdk/ncworker` 通过；契约测试断言未实现 `SessionReleaser` 时该 RPC 返回 `codes.Unimplemented`）
- [x] 4.2 `sdk/ncworker/server.go`：适配层 + `GetStatus`（kind=nc、spec=nc/v1、`meta_json` 用 `workersdk.MarshalNcMeta`、能力清单 `CapKindNc`）（验证：契约测试断言 meta 的 `shell_ports` 与 `Options` 一致）
- [x] 4.3 `sdk/ncworker/run.go` + `server_test.go` + `example_test.go`：`Run`/`New` + 契约测试 + 示例（验证：`go test ./sdk/ncworker` 全绿）

## 5. `sdk/fileworker`（文件管理节点，kind=file，spec=file/v2）

- [x] 5.1 `sdk/fileworker/sdk.go`：`Service` 接口（含**流式** `PutObject(grpc.ClientStreamingServer[pb.PutChunk, pb.ObjectInfoMsg]) error` 与 `GetObject(*pb.GetObjectReq, grpc.ServerStreamingServer[pb.GetChunk]) error`，以及 `StatObject`/`DeleteObject`/`ListObjects`/`GetPluginMeta`/`ListFileMeta`/`DeleteFileMeta`/`RegisterFileMeta`/`GrantTransfer`/`GrantOperatorAccess`/`ProcessPlugin`）+ **可选**接口 `CurlUploadGranter`（`GrantCurlUpload`/`ListCurlUploads`/`RevokeCurlUpload`）+ `Options`（`APIAddr`/`PublicAddrAPI`/`PublicAddrBeacon`/`Routes`，进 `FileMeta`）+ 包文档（验证：`go build ./sdk/fileworker` 通过）
- [x] 5.2 `sdk/fileworker/server.go`：适配层 + `GetStatus`（kind=file、spec=file/v2、`meta_json` 用 `workersdk.MarshalFileMeta`、能力清单 `CapKindFile`）（验证：契约测试断言 meta 的 `api_addr`/`routes` 与 `Options` 一致）
- [x] 5.3 `sdk/fileworker/run.go` + `server_test.go` + `example_test.go`：`Run`/`New` + 契约测试（含流式方法往返一例）+ 示例（验证：`go test ./sdk/fileworker` 全绿）

## 6. `sdk/httpworker`（监听器节点，kind=http，spec=http/v1）

- [x] 6.1 `sdk/httpworker/sdk.go`：`Service` 接口（`ListHosts`/`GetHostInfo`/`RemoveHost`/`SetHostRemark`/`SendCommand`/`GetTaskResults`/`ClearTaskResults`/`GetFileDir`/`ModConfig`）+ **可选**接口 `PagedLister`（`ListHostsPaged`）、`ProfileService`（`GetProfile`/`SetProfile`）、`Builder`（`GetBuilderMenu`/`GeneratePayload`）+ `Options`（`PublicAddr`/`Routes`/`Profile`，进 `HttpMeta`）+ 包文档（验证：`go build ./sdk/httpworker` 通过）
- [x] 6.2 `sdk/httpworker/server.go`：适配层 + `GetStatus`（kind=http、spec=http/v1、`meta_json` 用 `workersdk.MarshalHttpMeta`（含 `Profile` 摘要与 `Features`）、能力清单 `CapKindHTTP`）；**三个可选接口未实现时一律回 `codes.Unimplemented`**（验证：契约测试逐个断言未实现时返回 `UNIMPLEMENTED`、实现后正常转发）
- [x] 6.3 `sdk/httpworker/run.go` + `server_test.go` + `example_test.go`：`Run`/`New` + 契约测试 + 示例（验证：`go test ./sdk/httpworker` 全绿）

## 7. 能力一致性校验与文档

- [x] 7.1 在 `sdk/internal/node` 实现「实现了的可选接口 ⇔ 声明的 features」一致性校验：各类型包把「某 feature ↔ 某可选接口」的映射表交给脚手架，启动时校验，不一致启动失败并指明错配项（验证：单测断言「声明 `profile_push` 但未实现 `ProfileService`」→ 启动失败）
- [x] 7.2 各类型包在装配时对最终能力清单跑 `workersdk.ValidateCapabilityManifest`（不合规 → 启动失败）+ 校验清单 `worker.kind` 与包类型一致（验证：单测断言不合规清单被拒）
- [x] 7.3 新建 `sdk/README.md`：接入模型总览、五类包与 RPC 规范对照表（必选/可选方法一览）、最小示例（pty 完整版）、部署约定（`rpc_token` 六进程一致、key.txt 语义、TLS 与本机调试、节点由操作员在 master 前端添加）（验证：通读 README，示例代码与实际 API 逐字一致，能被 `go vet` 编译）
- [x] 7.4 确认 SDK 五个包不 import 仓内任何 `internal/` 包（验证：`grep -rn "xuantong/internal" sdk/` 无命中）

## 8. 集成验证

- [x] 8.1 `go build ./...`、`go vet ./sdk/...`、`go test ./sdk/...` 全绿；`gofmt -l sdk` 无输出（验证：三条命令的输出）
- [x] 8.2 核对协议面未受影响：`git diff --stat` 显示 `pkg/proto`、`docs/rpc-spec.md`、`internal/httpworker/builder/beacons` 与 `pkg/routes` 均无改动；`cmd/` 与 `internal/` 下的既有 worker 代码零改动（验证：`git diff --stat` 输出）
- [x] 8.3 `openspec validate --all` 通过（既有 5 个 spec 的 strict 基线失败不得新增）（验证：命令输出中无本次新增的失败项）
