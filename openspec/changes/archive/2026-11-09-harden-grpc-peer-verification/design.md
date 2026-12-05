# Design

## Context

实现层面必须知道的事实：

- 未校验证书链的根源在 `pkg/rpc/tls.go:183-188`：`NodeClientCreds(insecure bool)` 返回 `credentials.NewTLS(&tls.Config{InsecureSkipVerify: true})`；`pkg/rpcclient/call.go:25` 的**每一次**内部调用都用它拨号。`docs/rpc-spec.md` §2 与 `openspec/specs/rpc-contract/spec.md` 都把这条写成了显式设计。
- 内部调用的三类令牌归属（`openspec/specs/rpc-contract/spec.md`）：master → worker 用该 worker 的 `access_key`；worker 对等调用（http_bind_worker → fileworker 推产物）与 worker → master 用部署级 `rpc_token`。**两类令牌都以 `Bearer` 形式放在 metadata 里**，即在 TLS 隧道内明文出现。
- master 的拨号点：`internal/master/registry/registry.go` 的 `Discover`（添加节点时按 http→pty→file→nc→proxy 顺序探测，同一地址最多连 5 次）与 6 处业务调用（`GetHosts`/`GetHostInfo`/`SendCommand`/`GetTaskResults`/…）。全部经 `rpcclient.Call`。
- 台账模型 `pkg/model/worker.go` 的 `Worker`：已有 `Addr`、`KeyCipher`、`MetaJSON`、`DetailJSON` 等列；接入密钥以 `secure_key` 加密落库（`registry.go:211`），调用时解密（`registry.go:328`）。
- 指纹原语已经存在：`pkg/beaconcrypto/pin.go` 提供 `PinFromCertificate`（叶证书 `RawSubjectPublicKeyInfo` 的 SHA-256 十六进制）、`PinFromCertFile`、`ParsePin`、`VerifyPin`（定长比较）。`pkg/beaconcrypto` 只依赖标准库，`pkg/rpc` 引入它不会形成循环依赖。
- 证书由 `pkg/rpc.EnsureCerts(dir, hosts)` 生成：`ca.crt` / `server.crt` / `server.key`，10 年有效期，SAN 含 `xuantong`/`localhost`/`127.0.0.1` 与本机地址。**每个进程一套自签 CA**，master 不持有 worker 的 CA——这正是"无法校验证书链"的根因。
- worker 的证书目录是数据卷里的持久目录（`cert_dir`），重启复用；删卷即换证书。
- 五个 worker 的启动输出里已经打印 16 位接入密钥（`cmd/http_bind_worker/main.go:137`、`cmd/nc_worker/main.go:128` 等），操作员据此在 master 前端添加节点——打印证书指纹可以沿用同一个人工核对流程。
- http_bind_worker → fileworker 的目标信息由 master 在生成请求里下发：`file_rpc_addr` + `file_meta_json`（`internal/master/api/trojan.go:77`、`shellcode.go:57`、`builder.go:184`），内容就是台账里的 `fw.MetaJSON`，由 `workersdk.ParseFileMeta` 解析成 `pkg/workersdk/meta.go` 的 `FileMeta` 结构体。后门配置只取其中的 `public_addr_beacon` 与 `routes` 写入 `RSERVER/RPORT/RAPI`——**`FileMeta` 增加字段不会泄漏进后门载荷**。

## Goals / Non-Goals

**Goals:**

- 内部 gRPC 连接的**对端身份**由证书指纹保证，而不是由"通道里恰好带了令牌"保证。
- master 对节点的每一次拨号都校验指纹；不匹配即拒绝并给出可读原因。
- 操作员能在**带外**核对指纹（节点进程启动时打印 → 添加节点时填写或事后比对）。
- 保留"跨机部署无需分发 CA 私钥"的部署便利性。
- 对等调用（http_bind_worker → fileworker）同样受保护——这条路径上流转的是部署级共享令牌。

**Non-Goals:**

- **不引入 mTLS 与 CA 分发**（理由见 proposal.md）。
- **不改令牌归属与令牌格式**：令牌仍在 metadata 里；本变更是让"通道"能证明对端身份，从而让"令牌只被对端看到"这句话成立。
- **不改证书的生成方式与有效期**：仍然自签、仍然 10 年。
- **不引入证书轮换机制**：只保证"变了会被发现"。
- **不动后门协议**：与 `pkg/proto` 的后门侧字段、Beacons 模板树无关。
- **不改 worker → master 方向**：该方向目前无实际流量（内置 worker 不调用 `ValidateToken`）。

## Decisions

### 决策 1：指纹取叶证书 SPKI 的 SHA-256，而不是整张证书的指纹

- 理由：证书指纹（对整个 DER 哈希）在任何续签、换序列号、换 SAN 时都会变；SPKI 只在**换密钥**时变。运维重新签发证书时不该被误判为"节点被替换"。
- 复用：`pkg/beaconcrypto.PinFromCertificate` / `VerifyPin` 已经是这个定义，后门侧 profile 的 pin 校验也用同一套原语——全项目一个口径。

### 决策 2：链不校验、指纹必须校验

客户端凭据保持 `InsecureSkipVerify: true`（跨机无需分发 CA），但**必须**实现 `VerifyPeerCertificate` 回调，在回调里取出对端叶证书并比对 SPKI 指纹。

- 理由：`InsecureSkipVerify: true` 时 Go 仍会把对端证书原样交给 `VerifyPeerCertificate`（不校验链、不校验主机名），回调返回错误即握手失败——这正好实现"不校验链但校验指纹"。
- 为什么不用 `VerifyConnection`：`VerifyPeerCertificate` 拿到的就是叶证书 DER，不需要再解析链，代码更短、行为更直白。
- 关键约束：指纹不匹配时**必须让握手失败**，MUST NOT 退化成"记个警告继续用"——否则整个机制形同虚设。

### 决策 3：捕获与校验两种模式，同一个函数

`pkg/rpc` 提供带指纹的客户端凭据构造，语义是：

- 期望指纹非空 → 握手时比对，不一致即失败；
- 期望指纹为空且提供"观测回调" → 握手成功后把观测到的指纹交出去（首次固定用）；
- 两者都空 → 等价于现状（仅明文调试与历史兼容路径使用）。

- 理由：捕获与校验的差别只在"比对"这一步，共用同一段取证书与算 pin 的代码，避免两处实现漂移。
- 指纹不匹配的报错文案 MUST 点明"证书指纹不匹配"（前端要能据此给出可操作提示），且 MUST NOT 回显接入密钥等敏感信息。

### 决策 4：首次接触无法用带内机制抵御中间人，人工核对是主防线

这是本设计里必须讲清楚的一点：**在第一次接触一个节点时，任何带内机制都无法抵御处在中间的主机**——中间人既能终结 TLS 读到 metadata 里的令牌，也就同样能伪造整个响应。所以：

- worker 在启动输出里打印自己的证书指纹（紧邻 16 位接入密钥）；
- 添加节点时，操作员可填写该指纹；master 校验填写值与实际握手证书一致，不一致即拒绝添加；
- 未填写时 master 捕获实际指纹固定，并在节点列表里标注"自动捕获，请人工核对"。

- 理由：把信任锚放在**带外的人工核对**上（等价于 SSH 的主机指纹核对），而不是指望带内自证。
- 代价：多了一步人工操作；换来的是"中间人拿不到部署级令牌"（因为他无法让操作员核对通过，且后续每次连接的指纹都必须是那个被核对的证书）。

### 决策 5：既有台账在升级后走一次"捕获并固定"

台账新增的指纹列在存量记录上为空。升级后的第一次拨号按"捕获并固定"处理并落库，此后一律校验。

- 理由：升级不能要求操作员把全部节点重新添加一遍（那会打断正在进行的任务）。
- 风险与缓解：若升级瞬间恰好有中间人，第一次捕获会固定错误的指纹 → 缓解是前端标注"自动捕获"并提示核对；另外 http_bind_worker → fileworker 那条路径的指纹来自 master 台账，若 master 侧被固定了错误指纹，推送产物会因指纹不匹配而失败——**故障会显式暴露而不是静默恶化**。

### 决策 6：指纹不匹配表现为"节点离线 + 可读原因"

拨号失败（含指纹不匹配）沿用既有失败路径：registry 把错误写回台账 `last_error`，前端按既有逻辑显示离线原因。

- 理由：不新增失败形态，前端改动最小；操作员看到"证书指纹不匹配，请重新添加节点"就知道该做什么。
- 明确不做：指纹不匹配时**不得**自动重新捕获并覆盖台账里的指纹（那等于让中间人反复把自己固定进去）。重新固定只能由操作员显式重新添加节点。

### 决策 7：http_bind_worker → fileworker 的指纹随 `meta_json` 传递

`pkg/workersdk.FileMeta` 增加指纹字段；fileworker 的 `GetStatus` 在 `meta_json` 里带上自己的指纹；master 原样转发 `fw.MetaJSON`；http_bind_worker 在 `resolveFileTarget` 解析出的 `fileTarget` 里拿到指纹，推送产物时校验。

- 理由：这条路径用的是**部署级 `rpc_token`**——一旦被中间人截获，六个进程全部沦陷。保护它的收益最高。
- 为什么 `meta_json` 合适：它本来就是"文件节点的身份与端点信息"的载体，且已经沿 master → http_bind_worker 这条现成的下发路径走；`FileMeta` 是 Go 结构体（不是 proto），加字段不触发 proto 变更。
- 泄露评估：指纹是公开信息（操作员本来就要看），写进 `meta_json` 无害；且后门配置只取 `public_addr_beacon` 与 `routes`，**指纹不会进后门载荷**。

### 决策 8：`-insecure-rpc` 明文模式不声称认证

明文模式没有 TLS，也就没有指纹。该模式下 MUST NOT 出现"已校验对端身份"的表述，节点台账的指纹字段保持为空。

## Risks / Trade-offs

- **[节点证书卷丢失/重装 → 指纹变化 → 节点全面离线]** → 表现为"证书指纹不匹配"，操作员重新添加节点即可恢复。缓解：报错文案直接指向处理方式；证书在数据卷里持久化，正常重启不会变。
- **[既有节点升级后自动捕获指纹，可能捕获到错误值]** → 见决策 5。前端标注"自动捕获"并提示人工核对；节点详情可随时比对 worker 启动时的打印值。
- **[中间人在首次接触时读到 metadata 里的令牌]** → 本变更**不能**消除首次接触的这条泄露（决策 4 已说明），只能保证"此后无法持续冒充"。缓解建议（不在本变更内）：节点接入密钥改为**每节点一次性挑战应答**（挑战由服务端发起，令牌不随请求出现），这需要改协议，留待单独提案。
- **[指纹校验失败导致节点大面积离线（运维事故）]** → 触发条件是证书真的变了。若某次批量重装导致大面积失败，运维需要一条"批量重新固定"的应急路径。本变更只提供单节点重新添加；应急路径列为遗留。
- **[指纹进入台账与前端展示]** → 指纹是公开信息，不构成密钥泄露；但 MUST NOT 与接入密钥混在同一字段或同一列（接入密钥任何时候不回显）。
- **[`VerifyPeerCertificate` 在 `InsecureSkipVerify: true` 下的行为细节]** → 回调收到的 `rawCerts` 的第一个元素即叶证书 DER；必须防御"回调里拿到空链"的极端情况（握手被截断）。实现时对空链返回错误而非放行。
- **[http_bind_worker 侧的指纹缺失（老 fileworker 或 meta 里没有该字段）]** → 按"不校验"处理并记一条系统日志，不得因此让推送失败（老 fileworker 本来就没有指纹可校验）。这是一次性的过渡期宽松。

## Migration Plan

1. **代码上线**：新增指纹列（空值）、新增带指纹的拨号路径；既有台账在首次拨号时自动捕获并固定。
2. **操作员核对**：节点列表新增指纹展示；建议在升级后逐个与 worker 启动输出核对，把"自动捕获"升级为"已核对"。
3. **worker 打印指纹**：五类 worker 的启动输出新增证书指纹行。
4. **回滚**：把拨号路径切回"不校验指纹"即可（保留台账里的指纹值，不影响任何业务数据）；指纹列可以留在库里不删。
