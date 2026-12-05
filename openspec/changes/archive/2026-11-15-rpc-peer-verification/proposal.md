# Proposal

## Why

进程间 gRPC 的 TLS 通道**只提供加密，不提供对端身份**：`pkg/rpc/tls.go` 的 `NodeClientCreds` 直接 `InsecureSkipVerify: true`，客户端对服务端证书不做任何校验。既有规格 `rpc-contract` 把这一点写成了明确要求（「内部客户端 MUST NOT 校验对端证书链，也 MUST NOT 固定或比对对端证书的 SPKI 指纹」），但它留下的实际后果是：

**处在 master 与 worker 之间的主动攻击者可以完整接管进程间通道。** 客户端不校验证书链意味着攻击者可以自己签一张证书冒充任何节点，TLS 握手照样成功；随后 master 发出的 `Bearer <access_key>` 就落在攻击者手里——而 access_key 正是节点的**准入凭据**：拿到它就能以该节点的身份调用 `ListHosts`、`SendCommand`、`GrantTransfer` 等全部接口。攻击者不需要破解任何加密算法，只需要站在链路上换一张证书。

更糟的是这条通道承载的是控制面：**下发到受控主机的命令、铸发的一次性文件直传 token、超级终端会话的坐标**，全都在这条「不校验对端」的隧道里明文经过（metadata 里的令牌在隧道内始终可见）。

节点准入靠 access_key，**没有任何一层验证「对面确实是我添加的那个节点」**。规格里「TLS 通道只提供机密性与完整性，MUST NOT 被当作对端身份保证」这句话，诚实描述了现状，但现状本身不该被固化——它把一个可以修掉的问题写成了永久约束。

不做的后果：只要部署横跨不可信网络（跨机、多人共用网段、云内网），节点密钥与全部控制面令牌都对链路上的旁观者透明。

## What Changes

- **进程间 CA 由部署级种子派生**：六个进程各自签发的 CA 不再是随机生成，而是从**部署级共享的 `rpc_token`** 确定性派生（HKDF-SHA256 → ECDSA P-256 私钥）。`rpc_token` 已经是六进程必须一致的共享秘密，因此**不需要新增任何配置项、不需要分发 CA 私钥**。
- **客户端严格校验对端证书链**：内部客户端改用「以派生 CA 为信任根 + 固定服务端名 `xuantong`」的 TLS 配置，`InsecureSkipVerify` 从进程间 RPC 路径上**彻底移除**。攻击者自签的证书不再能通过握手。
- **服务端证书可自由重签**：CA 私钥是派生的，节点换机器、删证书目录重启后自签的新服务端证书仍链回同一个 CA，master 照常连接；只有**部署级种子（`rpc_token`）变更**才会让旧证书失效——而 `rpc_token` 变更本来就要求六进程一起重启（它同时是调用令牌）。
- **既有规格冲突显式修正**：`rpc-contract` 的「进程间 RPC 传输使用 TLS 且不对端证书做身份校验」这一条 REQUIREMENT 与本次改动**直接冲突**，本次按 `## MODIFIED Requirements` 重写它（改为「使用 TLS 且校验对端证书链」），并同步修正「对端证书变化后仍可连接」这一 Scenario 的适用边界。**这条冲突在此显式点出，不做默默替换。**
- **调试开关语义不变**：`-insecure-rpc` 仍然关闭 TLS 走明文，且明文连接 MUST NOT 被视为已校验对端身份。

## Capabilities

### New Capabilities

（无——本变更不引入新的能力边界，只在既有 `rpc-contract` 能力内重写传输安全这一条。）

### Modified Capabilities

- `rpc-contract`: 「进程间 RPC 传输使用 TLS 且不对端证书做身份校验」重写为「进程间 RPC 传输使用 TLS 且校验对端证书链」——CA 由部署级种子派生、客户端 MUST 校验证书链与服务端名、`InsecureSkipVerify` MUST NOT 出现在进程间 RPC 路径上；同时保留「跨机部署 MUST NOT 以分发 CA 私钥为前提」与「准入仍由 metadata 令牌承担」两条既有约束。

## Impact

- **协议面**：**不变**。`pkg/proto/*.proto` 与六套 RPC 服务定义均不改动；改动只发生在传输层（TLS 凭据的构造方式），不改 wire 格式、不改方法签名、不改令牌归属。
- **后门控制面 / 数据面：不变**。路由下标、`API[6]` / `RAPI[7]`、任务类型 `0xA1–0xB5`、token 传输位置与桶权限均不涉及；**Beacons 四棵模板树与 C stager 源码树不需要改动**。
- **进程与文件**：
  - `pkg/rpc/tls.go`：新增 CA 派生与信任池构造；`NodeClientCreds` 改为按种子构造严格校验的凭据；
  - `pkg/rpcclient/*`：调用链透传部署级种子；
  - `internal/master/registry`：持有并透传种子；
  - `internal/httpworker/rpcserver`：向 fileworker 推产物时透传种子；
  - 六个 `cmd/*/main.go`：服务端证书改用派生 CA 签发。
- **兼容与发布**：
  - **不需要新增配置项**：六进程已必须共享 `rpc_token`，派生 CA 随之一致；
  - **升级即自愈**：存量节点证书目录里是旧版随机 CA，节点启动时检测到公钥与派生值不符即自动重签，master 侧照常校验；
  - **缺省 `rpc_token` 对齐**：master 的缺省令牌原为随机生成、与 worker 缺省不一致——严格校验下这会让缺省部署连不上任何节点。本次把 master 的缺省改为与 worker 同一份公开常量（`workersdk.DefaultRPCToken`），并同步仓库里的 `Config/master.json`。**存量裸机部署必须把六份配置的 `rpc_token` 同步成同一个值**（容器部署由 `XT_RPC_TOKEN` 统一注入，本就一致）；
  - **缺省值的代价**：缺省令牌公开 ⇒ 派生出的 CA 公开可算 ⇒ 缺省部署的对端身份保证等同于「无」，与升级前一致、不构成回退；生产部署改随机值即真正获得对端身份保证；
  - **`rpc_token` 变更时**：六进程必须一起重启（既有约定不变），证书随之全部重签；
  - **`-insecure-rpc` 调试模式**：行为不变，仍走明文。
- **文档**：`docs/rpc-spec.md` 的传输安全章节（§2 与新增 §2.1）；`CLAUDE.md` 的鉴权一段（现有「通道只加密、不校验对端证书」的表述需要改写）与配置段的部署约定。
