# Design

## Context

节点证书指纹（SPKI pin）机制由已归档的 `2026-11-09-harden-grpc-peer-verification` 引入，横跨六进程，落在四个层面：

1. **传输层**（`pkg/rpc/tls.go`）：`PinnedClientCreds` / `PinVerifier` 在 TLS 握手期用 `VerifyPeerCertificate` 比对 SPKI SHA-256；`NodeClientCreds`（只加密、不校验链）只是它的降级分支。证书**链**从来就不校验——跨机部署不分发 CA 私钥——对端身份只由指纹保证。
2. **客户端层**（`pkg/rpcclient/*`）：`Target` 结构体携带 `CertPin` / `Observe`，因此每个业务函数都有一对 `Xxx(ctx, addr, token, insecure, …)` 与 `XxxTo(ctx, Target, …)` 变体，后者是"按 Target 校验指纹"的入口。
3. **台账层**（`internal/master/registry` + `pkg/model/worker.go`）：`worker` 表多 `cert_pin` / `cert_pin_verified` 两列；`Discover` 在捕获模式下把指纹回写台账，`callNode` 在校验模式下比对。
4. **跨进程契约层**：`fileworker` 把自己的指纹塞进 `meta_json`（`workersdk.FileMeta.CertPin`）经 master 透传给 `http_bind_worker`，后者在向 fileworker 推送后门产物时用它校验对端。

机制的关键约束（决定了实现不能简单"注释掉"）：

- `pkg/rpc` 的 `NodeClientCreds` 与 `PinnedClientCreds` 之外没有第三种客户端凭据路径；`pkg/rpcclient` 是唯一的内部调用出口。
- `pkg/rpcclient` 的 `XxxTo` 变体在**没有**指纹时行为与 `Xxx` 完全一致（`PinnedClientCreds` 在 Expect/Observe 都为空时直接回落到 `NodeClientCreds`），所以两套 API 今天已经是同义重复，只是重复里带着一个"看起来在做校验"的语义。
- `pkg/beaconcrypto` 的指纹原语同时被**三处**消费：节点 pin 校验（本次删除）、后门控制面的 SPKI pinning（`http-beacon-profile`，保留）、控制台 HTTPS 证书指纹（`console-transport`，保留）。三处共用同一个包与同一段 64 位十六进制呈现格式，删除时必须按调用点而不是按包来切。

本设计回答"怎么删干净、且不误伤另外两处指纹"。

## Goals / Non-Goals

**Goals:**

- 进程间 gRPC 仍全程 TLS 加密，节点准入仍由 16 位接入密钥 / 部署级 `rpc_token` 承担并 fail-closed。
- 删除指纹校验的**全部实现**，不留"看起来还在校验"的死代码：不留 `PinnedClientCreds`、不留同义重复的 `XxxTo` 双 API、不留台账列、不留前端输入框与展示列、不留启动打印行。
- 不误伤后门控制面的 SPKI pinning 与控制台证书指纹。
- 变更不触碰 proto、后门模板、路由下标、任务类型、token 位置与桶权限。
- 升级过程不需要操作员重新添加节点、不需要重新生成后门。

**Non-Goals:**

- **不改用明文 gRPC**：`-insecure-rpc` 调试开关维持现状（默认关闭），不作为部署形态。
- **不引入替代的机器身份机制**：不做 mTLS 双向证书、不做 CA 分发、不做节点证书的集中签发。这些是新的架构能力，若需要应单独立项（见 Open Questions）。
- **不改动后门控制面的 SPKI pinning**：`profile.tls.pin_sha256`、`pkg/beaconcrypto` 的 `VerifyPin` / `PinFromCertificate`、四棵 Beacons 模板树里的 pin 校验逻辑全部保持原样。
- **不改动控制台 HTTPS 证书指纹**：`internal/master/console_tls.go` 与 `console-transport` 能力的指纹输出保持原样，只改掉其中"参照节点指纹"的交叉引用。
- **不清理其他历史遗留**：本次不碰 `pkg/rpc` 里已无调用方的 `ClientCreds` / `ClientCredsOrNil`（CA 校验链路径），也不做与指纹无关的旧代码清理。
- **不删台账的遗留列**（见决策 4）。

## Decisions

### 决策 1：保留 TLS 加密，去掉的是"身份保证"而不是"加密"

**选择**：内部客户端统一使用 `NodeClientCreds`（TLS + `InsecureSkipVerify`），不再有任何对端证书的比对或固定。

**理由**：用户明确要求"保留 TLS 加密，只去掉指纹校验"。TLS 在这条链路上提供的是机密性与完整性——metadata 里的接入密钥与业务载荷不会明文过网。

**备选与否决**：整条链路改明文（否决：接入密钥与 rpc_token 每次调用都在隧道内明文出现，泄密面从"网络被动嗅探"扩大到"任何能连上端口的人"）。

### 决策 2：删除 `PinnedClientCreds` 及其配套，而不是保留成"未使用的可选项"

**选择**：`pkg/rpc/tls.go` 移除 `PinnedClientCreds` / `PinVerifier` / `PinOptions` / `ErrPinMismatch` / `IsPinMismatch`，`NodeClientCreds` 成为唯一的内部客户端凭据入口。

**理由**：`ErrPinMismatch` 用**固定文案锚点**（而不是 `errors.Is`）做识别，因为 gRPC 会把握手失败包装成 `Unavailable` 状态错误、原始错误被塞进 message 里。这套机制的存在本身就是一个信号：仓库里留着"能识别指纹不匹配"的工具，会让后续维护者以为指纹校验还在生效，也会让 `registry` 里那段"指纹不匹配"的错误分支看起来像是可达代码。

**备选与否决**：保留 API 但不再调用（否决：留下两套握手路径，其中一套永远不被走；后续有人误用 `PinnedClientCreds` 会重新引入一条没有测试覆盖的信任路径）。

**连带影响**：`NodeClientCreds` 的注释里"需要真正确认对端身份时，改用 `PinnedClientCreds`"这句必须改写——改完之后再没有"确认对端身份"的路径，注释不能继续承诺一个不存在的能力。

### 决策 3：`pkg/rpcclient` 的 `Target` 与 `XxxTo` 双 API 收敛为单一形态

**选择**：删除 `Target` 结构体与 `CallTarget`，删除全部 `XxxTo` 变体（`GrantTransferTo` / `StatObjectTo` / `PutFileTo` / `PutBytesTo` / `GetBytesTo` / `GetFileTo` / `RegisterMetaTo` / `ValidateTokenTo` / `CreateSessionTo` / `CloseSessionTo`），保留 `Xxx(ctx, addr, token, insecureConn, …)` 作为唯一入口；`Call` 直接实现拨号逻辑。

**理由**：`Target` 结构体存在的**唯一**理由是"让是否校验对端证书指纹在调用点上一眼可见"（其注释原文如此）；`XxxTo` 存在的唯一理由是"按 Target 校验指纹"。指纹去掉后，两者都退化为 `Xxx` 的同义重复——今天它们在无指纹时行为已经完全一致（`PinnedClientCreds` 在 Expect/Observe 都为空时回落到 `NodeClientCreds`）。留着就是两套等价 API，后续必然有人选错。

**备选与否决**：
- *保留 `Target` 但删掉 `CertPin` / `Observe` 字段*（否决：`Target{Addr, Token, Insecure}` 与 `Xxx` 的三个散装参数完全等价，结构体只剩形式价值；同时 `XxxTo` 变体名里的 "To" 会失去语义，变成纯粹的噪音）。
- *保留双 API，把 `XxxTo` 全部重命名为 `Xxx`、原 `Xxx` 删掉*（否决：会同时改动十处业务函数的形参列表，diff 面变大且无收益；保留原 `Xxx` 的签名可以做到调用点零改动）。

**调用点影响**：`internal/master/registry` 的 `Discover` / `callNode`（`CallTarget` → `Call`）、`internal/httpworker/rpcserver/payload.go`（`PutFileTo` / `PutBytesTo` / `RegisterMetaTo` → 对应的 `Xxx`）。其余调用点本来就用的是非 `To` 变体，签名不变。

### 决策 4：台账列从模型里删除，但不写删列迁移

**选择**：`pkg/model/worker.go` 移除 `CertPin` / `CertPinVerified` 字段与 `NewWorker` 的对应入参；**不**写 `ALTER TABLE worker DROP COLUMN` 的一次性迁移。

**理由**：SQLite 的 `DROP COLUMN` 需要 3.35+，且在 WAL 与旧版 SQLite 环境下有风险；这两列存的是公开指纹（不是私钥材料、不是接入密钥），留着无害。GORM 只按模型声明的字段读写，多余的列不会被写入也不会被读出。

**备选与否决**：写删列迁移（否决：为一个无害的公开值引入一次有风险的 schema 变更；仓库里已有"删掉 .db 文件重启即重新迁移"的既定做法，见 CLAUDE.md）。

### 决策 5：fileworker 的 `meta_json` 去字段，http_bind_worker 的推送去分支

**选择**：`pkg/workersdk/meta.go` 删除 `FileMeta.CertPin`；`internal/fileworker/rpcserver/server.go` 删除 `Server.CertPin` 字段与 `GetStatus` 里的填值；`internal/httpworker/rpcserver/payload.go` 的推送目标去掉指纹字段，`artifactSink` 里"目标未提供证书指纹 → 按不校验处理并记一条系统日志"的降级分支整段删除。

**理由**：这条链路（http_bind_worker 向 fileworker 推送后门产物）真正的授权是 master 侧配置的 `rpc_token` 与对象 key，指纹校验从来不是它的主防线；保留一段"没有指纹就不校验并记日志"的降级逻辑，只是在给一条已经不存在的机制留痕迹。

**备选与否决**：保留 `meta_json` 里的 `cert_pin` 字段但不再用于校验（否决：字段失去用途却仍跨进程传递，且 `meta_json` 是 master 与 worker 之间的准公开契约，保留无用字段会让后续读者误以为它还有语义）。

**兼容性**：`FileMeta.CertPin` 的 JSON tag 是 `cert_pin,omitempty`——新 fileworker 不再下发该字段；旧 master 解析新 fileworker 的 meta 时该字段为空，走它自己的"不校验"降级分支，不会失败。反向（新 master + 旧 fileworker）新 master 根本不读该字段。**新旧版本混跑不会因本次变更失败**，因为证书文件本身没有被改动，指纹值也不会变化。

### 决策 6：worker 启动输出删除指纹行，`pkg/workersdk/certpin.go` 整文件删除

**选择**：删除五类 worker 共 10 处指纹打印（5 个 `cmd/*/main.go` 的启动打印 + 5 个 `internal/*worker/server.go` 的运行时打印）；`pkg/workersdk/certpin.go` 整个文件删除（它的 5 个导出函数只服务于这行输出与 fileworker 的 meta 透传）。

**理由**：`CertPinFileName = "server.crt"` 这个常量与 `pkg/rpc/tls.go` 里 `EnsureCerts` 写死的 `server.crt` 是同名字符串但**不是同一个常量**（`pkg/rpc` 不能反向依赖 `pkg/workersdk`，否则成环），删除 `pkg/workersdk/certpin.go` 不影响证书生成路径。

**保留**：`pkg/rpc` 的 `CertFingerprint`（控制台指纹）与 `LocalPin`（本进程证书指纹计算）——`LocalPin` 在删除 worker 打印行后只剩 `pkg/workersdk` 与控制台两处潜在调用方，删文件时必须确认它的实际引用点，不能顺手删掉 `internal/master/console_tls.go` 依赖的那部分。

### 决策 7：前端删除指纹输入与展示，但保留 profile 摘要里的 `pin_sha256`

**选择**：删除节点列表的"证书指纹"列、添加节点表单的"证书指纹"输入框与其 64 位十六进制正则校验、节点详情的"证书指纹 / 指纹核对"条目；`api/workers.js` 不再提交 `cert_pin`；`api/normalize.js` 不再映射 `cert_pin` / `cert_pin_verified`。

**必须保留**：监听器节点详情里 http profile 摘要中的 `pin_sha256` —— 那是**后门控制面**的 SPKI pinning 值（`http-beacon-profile` 能力），与节点证书指纹无关。两者在页面上都叫"pin"，是最容易误删的一处。

**备选与否决**：保留一列只读的节点指纹（否决：值不再被任何逻辑消费，展示会误导操作员以为它还在起作用——这正是本次要消除的"看起来在校验"的假象）。

## Risks / Trade-offs

- **[失去 master↔worker 之间的中间人防护]** → 处在中间的主机可以持有任意自签证书完成 TLS 握手，并从隧道里捡走每次调用都在明文出现的接入密钥 / rpc_token，从而冒用节点。本变更**不引入**补偿控制；这一取舍已写进 `rpc-contract` 的 requirement 文本（"MUST NOT 被当作对端身份保证"）与 proposal 的安全姿态说明，不靠文档注释保密。若后续需要恢复，应走 mTLS 双向证书路线并单独立项，而不是重新引入人工抄指纹。
- **[误删后门控制面或控制台的指纹逻辑]** → `pkg/beaconcrypto` 的三个消费点中只删第一个；tasks 里单列"不得触碰"清单（`pkg/beaconcrypto` 本身、`profile.tls.pin_sha256` 及其校验、四棵 Beacons 模板树、`internal/master/console_tls.go`），并在验证环节用 `pkg/beaconcrypto` 与 profile 校验的既有测试守住。
- **[遗留 `cert_pin` / `cert_pin_verified` 列]** → 代码不再读写；旧值是公开指纹，非敏感；新建的 master.db 不含这两列。
- **[旧 master + 新 worker 混跑时新增节点]** → 旧 master 会要求操作员填指纹，而新 worker 已不打印指纹行，操作员拿不到值。**这是本次唯一需要操作员注意的升级顺序问题**：升级应先换 master 与前端，再逐个换 worker；反序（旧 master + 新 worker）会让"添加节点"这一步暂时无法完成。节点台账里已有的节点不受影响。
- **[回滚]** → 回滚到旧版本时，旧 master 会读到台账里遗留的指纹列并重新启用校验。若期间节点重签过证书，旧 master 会拒绝该节点，需要重新添加节点（与升级前一致的行为，不是新问题）。
- **[删除 `XxxTo` 双 API 造成大 diff]** → 十个函数的形参列表与十处调用点会同时出现在 diff 里，评审时容易与"指纹逻辑变更"混淆。对策：把 `pkg/rpcclient` 的收敛作为独立的一组 task 先落地并单独构建通过，再做语义变更。

## Migration Plan

1. **发布**：替换 master 与五类 worker 的二进制与前端静态资源（`./build.sh release` 或镜像重建）。无配置变更、无数据库迁移脚本、无 proto 变更、无后门重新生成。
2. **升级顺序**：**先 master + 前端，后 worker**。原因见风险项（旧 master 需要指纹值才能添加节点，新 worker 不再打印该值）。已在台账里的节点在任一顺序下都可用。
3. **验证**：master 前端"节点管理"能列出并探活已有节点；新增节点只需 IP / 端口 / 16 位密钥；`http_bind_worker` 向 `fileworker` 推送后门产物仍成功（产物出现在文件管理"后门产物"分区）。
4. **回滚**：还原二进制与前端即可。台账遗留列不影响旧代码读取；回滚后若节点证书在此期间变更过，需按升级前的既有流程重新添加该节点。
