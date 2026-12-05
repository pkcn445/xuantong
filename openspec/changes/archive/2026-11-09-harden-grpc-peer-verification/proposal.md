# Proposal

## Why

master 与 worker 之间的 gRPC 连接**只加密、不校验对端证书**：`pkg/rpc/tls.go:187` 构造的客户端凭据是 `credentials.NewTLS(&tls.Config{InsecureSkipVerify: true})`，`pkg/rpcclient/call.go:25` 的每一次内部调用都用它。现有规格把这条写成了显式设计（`openspec/specs/rpc-contract/spec.md`：「内部客户端 MUST 只加密而不校验服务端证书链，对端身份改由 metadata 令牌认证」），理由是"跨机部署无需分发 CA"。

问题在于：**令牌本身就走在这条未认证的通道里**。master 拨号 worker 时，`authorization: Bearer <access_key>` 作为 metadata 明文放在 TLS 隧道内。一个处在 master 与 worker 之间的主动中间人只需：

1. 用任意一张自签证书完成握手（`InsecureSkipVerify` 全部放行）；
2. 从隧道里读到 `access_key`；
3. 用这把 `access_key` 直接向该 worker 发起任意调用。

于是"对端身份由 metadata 令牌认证"这句话在主动攻击面前是空的——**令牌是被攻击者从通道上捡走的，而不是被通道证明的**。拿到某个 worker 的 `access_key` 意味着什么：该 worker 的全部 gRPC 接口（主机列表、任务下发、产物读写、终端会话、节点自述信息）都对攻击者开放；拿到部署级 `rpc_token`（http_bind_worker → fileworker 推产物那条路径用的就是它）更糟——那是**六进程通用的共享令牌**，泄露一个即全网沦陷。

而这条通道恰恰是最需要认证的：它是控制网的骨干，承载着"给哪些主机下发什么命令"的全部内容。

TLS 在这里只提供了"不被旁观者读到"，没有提供"不被中间人替换"。这是典型的"加密但不认证"。

不做的后果：控制网的骨干链路对同网段的主动攻击者完全透明，攻击者可以在**不改一个字节载荷**的情况下取得部署级共享令牌与全部节点接入密钥。对红队平台而言，这等于把整套战果的钥匙挂在机房的网关上。

## What Changes

- **对端证书指纹（SPKI pin）固定与校验**：master 在添加节点时捕获目标 worker 的证书 SPKI 指纹并落台账；此后每一次拨号 MUST 校验该指纹，不一致即拒绝连接并写回可读的离线原因。
- **人工核对通道**：worker 启动时在终端打印自己的证书指纹；添加节点时操作员可填写该指纹，master MUST 校验填写值与实际握手证书一致，不一致即拒绝添加。
- **worker 对等调用同样校验**：http_bind_worker 向 fileworker 推送编译产物时，MUST 校验 fileworker 的证书指纹（指纹随 `meta_json` 由 master 传递）。
- **调试开关不受影响**：`-insecure-rpc`（明文模式）下无 TLS、无指纹，行为不变。
- **不改令牌归属、不改路由、不改任务格式**。

## Capabilities

### New Capabilities

（无。指纹固定与校验落在既有的传输安全与节点台账两个能力内。）

### Modified Capabilities

- `rpc-contract`: 「进程间 RPC 传输使用 TLS 且证书自签」这条 requirement 里"内部客户端 MUST 只加密而不校验服务端证书链"的表述需要推翻，改为"必须固定并校验对端证书指纹"，并保留"跨机部署无需分发 CA"的便利性（指纹由操作员人工核对，而非 CA 分发）。
- `worker-registry`: 新增一条 requirement——节点证书指纹必须落台账、必须在每次拨号时校验、且必须能被操作员看到与人工核对。

## Non-Goals

- **不做 mTLS / CA 分发**：跨机部署时把一份 CA 私钥分发给全部节点，密钥分发本身是新的高价值资产，收益与风险不如指纹固定。本次用"人工核对的指纹"达到同等效果，且不需要分发任何秘密。
- **不改 worker → master 方向**：内置五类 worker 不调用 `MasterService.ValidateToken`（该扩展点只留给自定义 worker 的操作员 HTTP 接口），worker → master 这条路径目前没有实际流量；等它有实际使用者再补。
- **不改代理转发隧道的数据面**：那是 `harden-data-plane-cipher` 覆盖的范围，与本变更正交。
- **不做证书自动轮换**：worker 的证书在 `cert_dir` 内自签一次并长期复用（数据卷持久化），轮换意味着指纹变化、节点需要重新固定。本变更不引入轮换机制，只保证"变了会被发现并说清楚原因"。
- **不改后门协议**：本变更不涉及后门控制面/数据面、`pkg/proto` 的后门侧字段与 Beacons 模板树。

## Impact

- **进程**：master（节点台账、拨号）、五类 worker（打印自己的证书指纹；http_bind_worker 额外校验 fileworker 的指纹）。
- **文件**：
  - `pkg/rpc/tls.go`（带指纹校验的客户端凭据）、`pkg/rpcclient/call.go`（带指纹与指纹捕获的调用变体）
  - `internal/master/registry/registry.go`（添加时捕获指纹、拨号时校验、失败原因写回台账）
  - `pkg/model/worker.go`（台账新增证书指纹列）
  - `pkg/workersdk/meta.go`（`FileMeta` 增加指纹字段，随 `meta_json` 传给 http_bind_worker）
  - 五个 `cmd/*/main.go` 与 worker SDK（启动时打印本机证书指纹）
  - `internal/httpworker/rpcserver/{server,payload}.go`（推送产物时校验 fileworker 指纹）
  - `web-client/src/views/worker/*`（节点列表/详情展示指纹；添加节点表单增加可选的指纹输入）
- **协议面（CLAUDE.md 的"三处同步"规矩）**：
  - `pkg/proto/*.proto`：**无变更**——指纹是传输层的验证材料，不需要在 gRPC 消息里传递（worker 的指纹由 master 在握手时捕获，不依赖 worker 自述）。
  - `docs/rpc-spec.md` §2：MUST 改写传输与鉴权章节，把"只加密不校验"改成"固定并校验对端证书指纹"，并说明人工核对方式。
  - Beacons 后门模板树：**无需同步**——本变更不涉及后门协议的任何字段、路由或任务格式。
- **行为变化（对操作员可见）**：
  - 添加节点时若目标证书指纹与操作员填写的不一致，添加被拒绝；
  - 节点证书发生变化（重装、换证书卷）时，该节点的所有调用被拒绝，节点列表显示"证书指纹不匹配"，需要重新添加/重新固定；
  - 节点列表与详情新增"证书指纹"展示项（可与 worker 启动时的打印值核对）。
- **升级兼容**：既有台账记录没有指纹字段（空值）→ 首次拨号时按"捕获并固定"处理并落库；行为上与现状一致，但从此该节点被固定。
