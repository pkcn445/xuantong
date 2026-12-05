# Proposal

## Why

平台已经在 `docs/rpc-spec.md` 里定死了六套 RPC 规范（`HttpWorkerService` / `FileWorkerService` / `PtyWorkerService` / `NcWorkerService` / `ProxyWorkerService` / `MasterService`），内置五类 worker 也都按规范实现了。但**第三方想开发自己的 worker 节点时，没有可复用的合规包**：

- 五类 worker 的 gRPC 适配层全部落在 `internal/*/rpcserver`——Go 的 `internal/` 规则禁止外部模块 import，第三方拿不到；
- `pkg/workersdk` 虽然是公开包，但它是**横切底座**（配置读写、key.txt 密钥、双令牌 gRPC 装配、`ControlGin`、meta 结构、内置能力清单），不含任何「节点类型 → 业务接口 → gRPC 服务端适配」的类型专属粘合层。第三方要自己写 `GetStatus` 组装、meta_json 拼装、能力清单生成、双令牌拦截器挂载、key.txt 生命周期、派生 CA 证书自愈——每一样都是 `docs/rpc-spec.md` 里散落的隐含约定；
- 这些约定的错误后果特别隐蔽：漏挂双令牌拦截器 → 节点无鉴权可被任意调用；`spec` 标识写错 → master 按规范标识路由时找不到对应服务；能力清单不合规 → master 侧 MCP 工具面对该节点**静默 fail-closed**（工具不出现）；`meta_json` 少字段 → 前端节点详情空白。第三方开发者第一次写必然踩其中若干个，且没有任何编译期或启动期信号提示。

不做的后果：每接入一个第三方节点，就要重新踩一遍协议约定的坑；节点行为与内置节点的差异只能靠人工比对 rpc-spec 排查；平台事实上只能支持"自己写的五类节点"，扩展性名存实亡。

## What Changes

- **新增 `sdk/` 目录**，按 RPC 通讯标准为五类节点各出一个 SDK 包：`sdk/httpworker`、`sdk/ptyworker`、`sdk/fileworker`、`sdk/ncworker`、`sdk/proxyworker`。
- **每个包统一四件套**：
  - `sdk.go`：包文档 + `Service` 业务接口（该类型节点必须实现的方法）+ 可选能力接口（分页/塑形配置/编译/临时上传凭证/释放会话等可选 RPC）+ `Options`（节点名、公开端点、features、附加能力清单等）。
  - `server.go`：gRPC 适配层。嵌入 `pb.UnimplementedXxxServiceServer`；`GetStatus` **不进业务接口**，由 SDK 组装（kind/spec 固定、uptime、`detail_json` 取 `sysinfo.DetailJSON()`、`meta_json` 按类型拼装、`capability_json` 取内置清单并入用户追加项）。
  - `run.go`：`Run(ctx, svc, opts)` 一把梭拉起合规节点（配置生成/回写 → key.txt 接入密钥 → `EnsureRPCCerts` 派生 CA → 双令牌 gRPC server → 监听 → 启动横幅 → 退出）；`New(svc, opts)` 只返回装配好的 `*grpc.Server`，供自管进程生命周期者使用。
  - `server_test.go` + `example_test.go`：契约测试（GetStatus 组装正确性、可选方法未实现回 `codes.Unimplemented`、双令牌鉴权生效）与可编译示例。
- **新增 `sdk/internal/node`**：五个包共享的进程脚手架（配置装载、接入密钥、证书、gRPC 启停、横幅、信号处理），只服务于 `sdk/` 内部。
- **新增 `sdk/README.md`**：接入模型总览、五类包的能力对照表、最小示例、部署约定（`rpc_token` 六进程一致、key.txt 语义、TLS 与 `--insecure-rpc`）。
- **能力声明模型**：`Service` 接口的实现与否 = 该节点支持哪些 RPC；`Options.Features` = 节点自述的行为特征（如 `dp_key_v1`、`profile_push`）；`Options.ExtraCapability` = 在内置能力清单上追加的操作声明。三者共同决定 master 侧看到的节点能力，**未声明即 fail-closed**（与既有 `worker-registry`/`rpc-contract` 语义一致）。

## Capabilities

### New Capabilities

- `worker-sdk`: 面向第三方 worker 节点开发者的五类节点 SDK 包——业务接口抽象、能力声明模型、节点进程脚手架与契约测试。

### Modified Capabilities

（无——本变更不改动既有能力的任何 requirement。`pkg/proto`、`docs/rpc-spec.md` 与 Beacons 模板树均不动，见 Impact。）

## Impact

- **协议面：不变**。本变更**不新增、不修改、不删除任何 RPC 方法与消息**——
  - `pkg/proto/*.proto` 与 `pkg/proto/*.pb.go`：**零改动**（SDK 只消费既有生成代码）；
  - `docs/rpc-spec.md`：**零改动**（规范本身不变，SDK 是它的可执行投影）；
  - Beacons 后门模板树（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}` 与 C stager 源码树）：**零改动**（SDK 不触碰后门协议，路由下标 `pkg/routes/layout.go`、控制面 `API[6]`、数据面 `RAPI[7]`、任务类型 `0xA1–0xB5` 均不涉及）；
  - 规范标识 `http/v1` / `pty/v1` / `file/v2` / `nc/v1` / `proxy/v1` 全部保持不变。
- **进程**：**不改动任何既有进程**。`cmd/master` 与 `cmd/{http_bind_worker,pty_worker,fileworker,nc_worker,proxy_worker}` 的代码零改动；`internal/*` 目录零改动——五个内置 worker 保持现状，不迁移到新 SDK（迁移是另一个量级的变更，见 design 的 Non-Goals）。
- **新增**：仅 `sdk/` 目录（六个包 + 一个 internal 脚手架 + README）。
- **依赖**：不新增任何外部依赖。`sdk/` 只 import 仓内既有的 `pkg/proto`、`pkg/workersdk`、`pkg/rpc`、`pkg/sysinfo`、`pkg/util` 与 `google.golang.org/grpc`。
- **兼容与发布**：新目录对既有六进程零影响，既有部署不需要任何改动；第三方按 `sdk/README.md` 接入。
