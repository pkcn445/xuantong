# Proposal

## Why

master 与五类 worker 之间的进程间通讯目前叠了三层互相咬合的复杂度，而它们换来的安全增益接近于零：

1. **部署级共享令牌 `rpc_token`**——它同时是 worker 服务端的第二个准入令牌（服务端接受「自身 access_key **或** rpc_token」，任一匹配放行）和进程间 CA 的派生种子（六进程用同一个令牌各自算出同一把 CA 私钥，互相签发的叶证书必然验通）。代价是所有节点必须逐字节对齐同一个秘密：改一次令牌要六进程一起重启，跨机部署多一道坑，存量库升级时新旧令牌互不信任。
2. **进程间 TLS**——信任根不靠分发证书文件，而是从上面那个共享令牌派生；`cert_dir` 里的证书缺失或不匹配时进程还要自签自愈。
3. **master 的 gRPC 服务端**——只承载 `MasterService.ValidateToken` 这一个「给自定义 worker 远程校验操作员令牌」的扩展点，内置五类 worker 一律不调用，master 却为此保留一整个监听端口（`:7900`）与一套配置。

而 `rpc_token` 的**缺省值是公开常量** `xuantong-internal-rpc-token`（[sdk/workersdk/config.go:61](../../sdk/workersdk/config.go#L61)）——由它派生出的 CA 也是任何人都能算出来的。也就是说：默认部署下这三层复杂度提供的保护是「公开的」，付出的是「所有节点对齐一个共享秘密」的运维成本。

不做的后果：每加一台跨机节点都要手工对齐令牌；令牌一旦在某台机器上泄露，攻击者拿到的是**所有**节点的准入能力（因为 rpc_token 在每个节点上都有效），而不是单台节点的能力；协议面与配置面继续背着三套互相纠缠的凭据语义（部署级令牌 / 节点接入密钥 / 数据面一次性凭据），后续任何鉴权改动都要在三套语义之间做取舍。

目标是把进程间通讯收敛到**最原始的形态**：全局只剩一种凭据——每个节点自己运行时生成的 16 位接入密钥；master 调 worker 只带它；进程间通讯不加密。

## What Changes

- **删除部署级共享令牌 `rpc_token`**：五类 worker 配置的 `keys.rpc_token`、master 配置的 `keys.rpc_token`、`--rpc-token` 命令行选项、`workersdk.DefaultRPCToken` 常量全部下线；`docs/rpc-spec.md` 的令牌归属模型改写。
- **删除进程间 TLS 与派生 CA**：移除 `sdk/rpc/tls.go` 里的派生族（`DeriveCAKey`/`CAPool`/`EnsureRPCCerts`/`NodeClientCreds`），五类 worker 的 `cert_dir`（pty/file/nc/proxy）与 `--insecure-rpc` 选项下线；进程间 gRPC 改为**明文**。控制台自签证书（`ssl.enabled`）与后门控制面 profile TLS 保留不动——它们与进程间 gRPC 无关。
- **worker gRPC 服务端改单令牌**：只接受本节点自己的 16 位接入密钥（此前是 access_key 与 rpc_token 双令牌任一匹配放行）。空令牌仍 fail-closed 拒绝全部调用。
- **删除 `MasterService`**：proto 消息与服务端实现整体下线，master 不再监听 gRPC（`master.rpc_listen` / `:7900` 移除）。内置五类 worker 本就不调用它；第三方 worker 若依赖该扩展点会中断，`sdk/` 同步删除并在 `sdk/README.md` 标注。
- **产物推送链路凭据化**：删除 `rpc_token` 后监听器节点就没有调用文件节点的凭据了。改为与「后门回传文件」**完全同构**——master 向文件节点申请**一次性推送凭据**（32 位十六进制，绑定目标分区与元数据类别，握手即消费），随生成请求下发给监听器节点；监听器节点凭该凭据走**数据面**把产物推进指定分区，传完凭据即失效。
- **文件节点数据面扩展**：PUSH 一次性凭据可绑定 `trojan`/`shellcode` 分区（原仅 `sync`）；凭据握手应答回带服务端生成的对象 key；上传信封可携带元数据附加字段，供产物元数据登记使用。

**不动**的协议面：后门路由下标、任务类型（0x001–0xB5）、token 传输位置、被控端数据面的既有分区白名单、控制台鉴权与权限模型、MCP 工具面。

## Capabilities

### New Capabilities
（无）

### Modified Capabilities
- `rpc-contract`: 令牌归属模型改写（每节点单一 access_key）、双令牌要求改为单令牌、进程间 TLS 与 CA 派生要求下线、gRPC 服务由六套改为五套（删 MasterService）、产物推送的对象读写语义改走数据面。
- `worker-sdk`: SDK 装配入口去掉进程间证书确保与自愈、去掉双令牌与 `Insecure`/`CertDir` 选项，改为单令牌明文装配；契约测试断言同步改写。
- `deployment-bootstrap`: `--rpc-token` 覆盖项下线；引导输出不再回显部署级令牌长度；master 引导不再写 `rpc_token`。
- `file-transfer`: 新增「产物推送一次性凭据」类别——与被控端直传凭证同表、同形态、握手即消费、绑定分区与元数据类别；「被控端推送固定落回传分区」的要求收窄为「被控端推送落回传分区、产物推送落绑定分区」。

## Impact

- **进程**：master（`pkg/config`、`internal/master/{server,registry,rpcserver,api/builder,deploy}`、`cmd/master`）、五类 worker（`internal/*/server.go`、`internal/*/localcfg`、`cmd/*`）、`sdk/` 全部改动；**前端零改动**。
- **协议面（RPC）**：`sdk/proto/master.proto` 整体删除；`sdk/proto/listenerworker.proto` 的 `GeneratePayloadReq` 新增产物推送凭据字段（additive，字段号 11，不改已有字段语义）；`docs/rpc-spec.md` §2/§2.1/§5/§7 重写。
- **协议面（数据面）**：文件节点凭据握手应答新增对象 key 字段、上传信封新增元数据附加字段——**全部 additive**。后门模板按 `json.Unmarshal` 忽略未知字段处理，旧后门不受影响；后门推送方向仍固定落 `sync` 分区，行为不变。**Beacons 四棵模板树零改动**（`internal/httpworker/builder/beacons/http/*`），故 CLAUDE.md「改协议必须三处同步」的第三处在本变更不适用。
- **配置面**：master 配置删 `master.rpc_listen`、`rpc.cert_dir`、`keys.rpc_token`；五类 worker 删 `keys.rpc_token`，pty/file/nc/proxy 另删 `cert_dir`（http_bind_worker 的 `cert_dir` 保留——它还放后门 RSA 私钥与控制面自签证书）。存量配置文件里的旧字段由 JSON 反序列化忽略，**无需迁移**。
- **构建与部署**：`build/docker/docker-compose.yml`（删 `XT_RPC_TOKEN` 锚点、6 处 `--rpc-token`、master 的 7900 映射）、`build/docker/entrypoint-master.sh`、`build/docker/.env.example`、`build/scripts/install-worker.sh`、`deploy/start.sh`、`build/README.md`。
- **依赖**：不新增依赖；`sdk/` 模块内的 `google.golang.org/grpc` 保留（仍用 gRPC，只是不再用 TLS）。
- **兼容性**：**破坏性**。master 与五类 worker 必须同批升级；存量节点 access_key 不变，台账无需重建，但旧节点因不认新协议而不可用。
- **安全姿态**：进程间 Bearer 令牌以明文过网——抓到一次 gRPC 流量即得该节点接入密钥。缓解：容器编排默认把 gRPC 管理端口只绑 `127.0.0.1`；跨机部署必须走内网/VPN/隧道。此点必须在 `docs/rpc-spec.md` 与控制台节点管理页显式告警。
