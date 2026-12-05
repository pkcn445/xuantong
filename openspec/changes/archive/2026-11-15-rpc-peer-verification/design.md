# Design

## 目标

让进程间 gRPC 通道**既加密、又认证对端**：客户端校验服务端证书链与服务端名，链路上的攻击者无法用自签证书冒充节点。

约束：不给部署增加新的共享秘密，不要求分发 CA 私钥，不改任何 wire 格式。

## 关键取舍

### 1. CA 从部署级 `rpc_token` 派生，而不是各自随机自签

现状是每个进程在自己的证书目录里随机签一套 CA，客户端手里没有对端的 CA，于是只能 `InsecureSkipVerify`。要真正校验，必须让客户端**事先就能算出对端的信任根**。

候选方案：

| 方案 | 客户端如何拿到信任根 | 结论 |
|---|---|---|
| A. 各自随机自签 + 首次连接时顺带取回对端 CA（TOFU） | 首次连接不校验，之后按 CA 校验 | master→worker 可行；**worker→worker 不可行**——http_bind_worker 调 fileworker 时手里没有 fileworker 的 CA，除非再补一套 TOFU 机制 |
| B. 每节点一份 CA，CA 私钥由该节点的 access_key 派生 | master 台账里有 access_key，能算出该节点的 CA 公钥 | master→worker 可行且无 TOFU；**worker→worker 仍不可行**——http_bind_worker 不知道 fileworker 的 access_key |
| C. **部署级共享 CA，私钥由 `rpc_token` 派生** | 六进程都已持有 `rpc_token`，谁都能算出 CA 公钥 | **全部调用路径统一可行**，零新增配置 |

选 C。

**为什么用 `rpc_token` 当种子是可接受的**：进程间调用的准入令牌**本来就在每次调用的 metadata 里明文出现**，也就是说攻击者想利用它，必须先能读隧道明文——而那需要先攻破 TLS，逻辑上是循环的。因此从 `rpc_token` 派生长期 CA 私钥**没有引入新的暴露面**：能拿到 `rpc_token` 的人早就能以任意节点身份发起调用了。

**为什么不新增一个专门的 CA 种子字段**：六份配置已经要求 `rpc_token` 一致，再加一个「也必须一致」的秘密会把部署的一致性负担翻倍，且容器部署里每个容器各自生成配置，新增共享秘密还得再走一遍环境变量注入。`rpc_token` 已经在 `XT_RPC_TOKEN` 里全量贯通，没有理由不用。

**已知边界（必须在文档里写明）**：`rpc_token` 仍是内置默认值时，派生出的 CA 也是公开可算的——但这不新增风险，因为内置默认值的 `rpc_token` 本身就能直接调用任何节点。生产部署改 `rpc_token`（既有要求）即同时保护了令牌与通道。

### 2. 派生算法

`HKDF-SHA256(seed = rpc_token, info = "xuantong/rpc-ca/v1")` → 32 字节 → 作为 ECDSA P-256 私钥标量规约到 `[1, n-1]`。

- HKDF 用 stdlib 的 `crypto/hmac` + `crypto/sha256` 手写（Extract + 单块 Expand），**不引入 `golang.org/x/crypto/hkdf`**——本仓库的 vendor 树里没有它，为一个 20 行的原语去动 vendor 不划算。
- 规约后的标量偏差相对 P-256 的阶可忽略（与直接用哈希当标量同量级），且种子的实际熵来自 `rpc_token`。
- 派生是**确定性**的：六进程各自算出**同一把** CA 私钥，因此互相签发的服务端证书都能被对方验证。

### 3. 服务端名固定为 `xuantong`

`EnsureCerts` 生成的叶子证书 SAN 里恒含 `DefaultServerName = "xuantong"`（DNS 名），与节点实际地址无关——这正是为「各机器用 IP 互连」准备的。客户端固定 `ServerName: "xuantong"`，因此节点换 IP、换机器都不影响校验。

### 4. 信任池在内存里构造，客户端不需要 CA 文件

客户端只需要「一把公钥 + 一个能当根的证书」。它从种子派生私钥后，用同一套模板自签一张 CA 证书放进 `x509.CertPool`：

- 根证书是**信任锚**，其自身签名不参与校验，两边各自生成、字节不同**无影响**；
- 影响链路构建的只有三样：根证书的**公钥**、**Subject**（须与叶子证书的 Issuer 一致）、以及 `IsCA` / `BasicConstraintsValid` / `KeyUsage`；
- 两侧用**同一个模板**（CommonName `xuantong-ca`、`IsCA`、`KeyUsageCertSign`、同一段有效期），因此 Subject 的 DER 逐字节一致；
- Go 在签发叶子证书时会把父证书的 `SubjectKeyId` 复制为叶子的 `AuthorityKeyId`，而 `SubjectKeyId` 由公钥派生 → 两侧一致，链构建不会因 KeyId 不匹配而失败。

有效期取 `NotBefore = now-1h`、`NotAfter = now+10y`：根证书的有效期会被校验，因此两边各自取当前时间即可（都在有效期内）。

### 5. 存量证书目录的自愈

节点启动时读 `cert_dir/ca.crt`：

- 文件存在且**公钥与派生值一致** → 复用（升级不换证书，避免无谓的连接抖动）；
- 不存在或公钥不一致（旧版随机 CA、或 `rpc_token` 变更过）→ **重签** CA 与服务端证书并覆盖写回。

服务端证书本身（`server.crt` / `server.key`）若缺失或与 CA 不匹配，同样重签。

### 6. 明文调试模式

`-insecure-rpc` 保持不变：服务端不加载 TLS 凭据、客户端走明文。明文连接 MUST NOT 被视为已校验对端身份——这条既有约束原样保留。

### 7. `NodeClientCreds` 的签名变化

原签名 `NodeClientCreds(insecure bool)` 不带任何信任材料，无法校验。改为 `NodeClientCreds(seed string, insecure bool) (credentials.TransportCredentials, error)`：

- `insecure` 为真 → 返回 `nil`（调用方走明文），不报错；
- 否则 → 用种子派生信任池并构造 `tls.Config{RootCAs: pool, ServerName: "xuantong"}`，**`InsecureSkipVerify` 保持 Go 的零值 false**。

返回 error 是因为派生可能失败（空种子 / 曲线异常）。空种子直接报错——**没有种子就没有信任根，宁可失败也不回落成不校验**。

### 8. 种子在调用链上的传递

`rpcclient.Call` 需要种子。六条调用路径的种子来源：

| 调用方 | 被调方 | 令牌 | 种子来源 |
|---|---|---|---|
| master | 任意 worker | 该 worker 的 access_key | master 配置 `keys.rpc_token` |
| http_bind_worker | fileworker | 部署级 rpc_token | 同上（同一个值） |

也就是说**种子与令牌在 master→worker 这条路径上是两个不同的值**：令牌是 per-node 的 access_key，种子是部署级的。两者各自的作用不变（令牌=准入，种子=通道信任根）。

### 9. 缺省 `rpc_token` 的对齐（实施期发现）

派生 CA 落地后立刻暴露一个**既有不一致**：master 的缺省 `rpc_token` 是
`pkg/config.Default()` 里的 `util.RandomKey(32)`（每次生成都不同），
而五类 worker 的缺省值是公开常量 `workersdk.DefaultRPCToken`。
按 §8 的表格，master 调 worker 的种子取自 master 自己的配置——
两端种子不同，**缺省部署下 master 连不上任何节点**（`x509: certificate
signed by unknown authority`）。

这不是本次改动引入的缺陷，但它在"严格校验"下从隐性变成显性：
改前不校验证书链，种子不一致也不影响连通；改后必须一致。

处置：

- `pkg/config.Default()` 的 `RPCToken` 改为 `workersdk.DefaultRPCToken`——
  **与 worker 侧同一份缺省常量**，六进程开箱即用且互相认得；
- 仓库里的 `Config/master.json`（裸机发版包用）同步为同一值；
- 容器部署本来就是一致的：`docker-compose.yml` 用 `XT_RPC_TOKEN` 给六进程
  注入同一个值，master 的入口脚本把它交给 `--init`；
- **存量裸机部署**的 `master.json` 里是旧的随机令牌，与 worker 不一致：
  升级后必须把六份配置的 `rpc_token` 同步成同一个值（六进程一起重启）。
  这条写进 `docs/rpc-spec.md` §8 与 `CLAUDE.md` 的部署约定。

**缺省值的代价（必须在文档里写明）**：缺省 `rpc_token` 是公开常量，
派生出的 CA 因此公开可算——缺省部署的对端身份保证等同于"没有"，
与升级前一致，不构成回退。生产部署把 `rpc_token` 换成随机值
（容器编排用 `XT_RPC_TOKEN` 注入），此时才真正获得对端身份保证。

## Non-Goals

- **不改任何 RPC 方法签名与 wire 格式**：本变更只在传输层，proto 一行不动。
- **不改令牌归属**：master 调 worker 仍用该节点的 access_key，worker 之间仍用部署级 rpc_token。
- **不做证书吊销（CRL/OCSP）**：进程间通道的信任根是部署级派生的，轮换靠改 `rpc_token` 并重启六进程；不引入吊销机制。
- **不做双向证书认证（mTLS）**：当前只需要客户端认证服务端；服务端不需要认证客户端（准入由 metadata 令牌承担，既有约束不变）。
- **不改控制台（浏览器侧）TLS**：`ssl.cert_dir` 的自签证书与 `public_host` SAN 语义不变，仍与进程间 CA 无关。
- **不改后门协议**：Beacons 模板树与 `pkg/routes` 一律不动。
- **不改 `-insecure-rpc` 调试开关的语义**。
- **不改 `rpc_token` 的语义与归属**：它仍是部署级共享的调用令牌，本次只是
  让它多担一件事（派生 CA 的种子）。缺省值改成与 worker 一致的公开常量
  （见 §9），部署改随机值的既有要求不变。
