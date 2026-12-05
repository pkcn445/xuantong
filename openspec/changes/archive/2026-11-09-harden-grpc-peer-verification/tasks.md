# Tasks

## 1. `pkg/rpc`：带指纹校验的客户端凭据

- [x] 1.1 `pkg/rpc/tls.go`：新增带指纹的客户端凭据构造（保留既有 `NodeClientCreds` 供明文/历史路径使用）——`InsecureSkipVerify: true` + 自定义 `VerifyPeerCertificate` 回调：取 `rawCerts[0]` 解析为 `x509.Certificate`，用 `pkg/beaconcrypto.PinFromCertificate` 算出指纹；期望指纹非空时用 `beaconcrypto.VerifyPin` 比对，不一致返回带明确文案（"证书指纹不匹配"）的错误；期望指纹为空且提供观测回调时把观测到的指纹交出去。**空证书链必须返回错误，不得放行。**
  - 实施：`PinnedClientCreds(insecure, PinOptions)`；校验逻辑抽成 `PinVerifier(expect, observe)` 单独暴露，捕获与校验共用同一条代码路径（设计决策 3）。
- [x] 1.2 同文件：`pkg/rpc` 需要拿到本机服务端证书的指纹供 worker 打印——新增一个从 `Certs` 读取 `server.crt` 并返回指纹的辅助（复用 `beaconcrypto.PinFromCertFile`）。
  - 实施：`LocalPin(c *Certs) (string, error)`。
- [x] 1.3 新增/扩展 `pkg/rpc` 的测试：指纹匹配的连接成功；指纹不匹配的连接**握手失败**且错误信息含"指纹不匹配"；捕获模式下能取到对端指纹；空证书链被拒。验证：`go test ./pkg/rpc/ -v` 全绿。
  - 实施：新增 `pkg/rpc/tls_test.go`（7 个用例，含真实 TLS 握手）。

## 2. `pkg/rpcclient`：带指纹的调用变体

- [x] 2.1 `pkg/rpcclient/call.go`：新增带指纹的调用变体（期望指纹 + 可选观测回调），既有 `Call` 保留为不带指纹的便捷封装（内部转调新变体）。既有 `fileworker.go`/`ptyworker.go`/`master.go` 里的文件与对象读写函数新增带指纹的变体，或统一改为接受一个可选指纹参数——**签名选择要保持既有调用点可读**，禁止在既有函数上堆叠多个布尔参数。
  - 实施：新增 `rpcclient.Target{Addr, Token, Insecure, CertPin, Observe}` 与 `CallTarget`；`fileworker.go` 的 7 个函数、`ptyworker.go` 的 2 个、`master.go` 的 1 个各加一个 `XxxTo(ctx, Target, ...)` 变体，旧签名保留为薄封装。
- [x] 2.2 同文件：明确注释——metadata 里的令牌**不构成对端身份**，对端身份由 TLS 指纹保证（防止后人误以为令牌能替代证书校验）。
  - 实施：`pkg/rpcclient/call.go` 的 `Target` 注释 + `pkg/rpc/tls.go` 的 `NodeClientCreds` 注释（原先只说"密钥不对，调用会被直接拒绝"，现补上"令牌可被隧道旁观者捡走"）。

## 3. 台账与 registry

- [x] 3.1 `pkg/model/worker.go`：`Worker` 增加指纹列（公开指纹，明文存储即可），并在 `NewWorker` 与查询响应里带上；接入密钥的加密与不回显逻辑 MUST NOT 受影响。
  - 实施：新增 `CertPin string` 与 `CertPinVerified bool` 两列（与 `KeyCipher` 分列、语义独立）。
- [x] 3.2 `internal/master/registry/registry.go`：`Discover`（添加节点时的探测）改为**捕获**模式——同一次添加里的多次探测共用同一个连接参数，捕获到的指纹随 `Discover` 结果返回给调用方；MUST NOT 每次探测各捕获一次。
  - 实施：`Discover` 返回 `*DiscoverResult{Status, Kind, Pin}`；五次探测共用一个 `observe` 闭包（带锁，只记第一次观测）。
- [x] 3.3 同文件：全部 6 处业务调用改为**校验**模式——期望指纹取自台账记录；台账里指纹为空时按"捕获并固定"处理（首次成功握手后写回台账），此后一律校验。
  - 实施：六处入口统一改走 `callNode`（统一构造 `Target` + 校验/捕获分支）；`recordCall` 与 `pinCaptured` 改用**定向 `Updates`**（不再整行 `Save`），避免并发调用把刚刷新的 `meta_json` 或指纹用旧值盖回去。
- [x] 3.4 同文件：指纹不匹配的失败 MUST 走既有失败路径（写回台账 `last_error`），且错误文案可读（如"节点证书指纹不匹配，请重新添加该节点"）；MUST NOT 自动重新捕获并覆盖台账指纹；MUST NOT 因此清除或改写该节点的接入密钥密文。
  - 实施：`pinCaptured` 的 WHERE 条件限定 `cert_pin = '' OR cert_pin IS NULL`——指纹不匹配时绝不改写台账指纹；`recordCall` 只写 `last_error`/`last_seen`，不碰 `key_cipher`。
- [x] 3.5 新增 registry 测试：指纹匹配时调用成功；指纹不匹配时调用被拒且 `last_error` 含可读原因；台账无指纹时首次调用成功并写入指纹，第二次调用按该指纹校验。验证：`go test ./internal/master/registry/ -v` 全绿。
  - 实施：新增 6 个用例（含"同一地址换证后调用被拒且台账指纹不变""添加时错指纹被拒且不建台账"）。

## 4. master 接口

- [x] 4.1 `internal/master/api/`（节点添加接口）：接受**可选**的证书指纹输入；填写时 MUST 校验与实际握手证书一致，不一致返回失败且 MUST NOT 建台账记录；未填写时按捕获处理。
  - 实施：`POST /c2/worker/add` 新增可选字段 `cert_pin`；填了就当场校验（`beaconcrypto.ParsePin` 先查格式），不一致直接返回失败且不写台账。
- [x] 4.2 节点查询接口（列表与详情）：响应中带上该节点的证书指纹与"是否人工核对过"的标记（自动捕获的节点要能让操作员看出需要核对）；接入密钥任何时候都不得回显。
  - 实施：`workerList` 增加 `cert_pin` / `cert_pin_verified`；台账列表响应不含 `key_cipher`（该列 `json:"-"`）。

## 5. worker 侧打印指纹

- [x] 5.1 五类 worker 的启动输出（在打印 16 位接入密钥的同一段）新增一行证书指纹，格式与接入密钥一致地便于人工抄录与比对（例如"证书指纹（SHA-256/SPKI）：<64 位十六进制>"）。涉及 `cmd/http_bind_worker`、`cmd/pty_worker`、`cmd/fileworker`、`cmd/nc_worker`、`cmd/proxy_worker` 的 main。
  - 实施：新增 `pkg/workersdk/certpin.go` 的 `CertPinLine` / `CertPinLineFromCerts` / `CertPinOf`；五个 `internal/*/server.go` 的启动输出与五个 `cmd/*/main.go` 的 `--init` 摘要各加一行。
- [x] 5.2 确认 worker 的证书目录是持久化目录（数据卷），重启不换证书；`--init`（只生成配置与密钥后退出）路径下若证书尚未生成，指纹行应明确说明"证书将在首次启动时生成"而不是打印空值。
  - 实施：`--init` 路径读 `cert_dir/server.crt`，读不到就打印"证书将在首次启动时生成"；明文模式（`-insecure-rpc`）打印"未启用（明文模式，不校验对端身份）"。证书目录随 worker 数据卷持久化（`build/docker/docker-compose.yml` 的 `/data` 卷），重启不换证书。

## 6. http_bind_worker → fileworker 的指纹传递与校验

- [x] 6.1 `pkg/workersdk/meta.go`：`FileMeta` 增加指纹字段（JSON 字段名与既有风格一致）；fileworker 的 `GetStatus` 在 `meta_json` 里填入自己的指纹。
  - 实施：`FileMeta.CertPin`（JSON `cert_pin`）；`internal/fileworker/rpcserver/server.go` 的 `GetStatus` 回填 `s.CertPin`（由 `internal/fileworker/server.go` 从 `opts.Certs` 取）。
- [x] 6.2 `internal/httpworker/rpcserver/server.go` 的 `resolveFileTarget`：解析出的 `fileTarget` 带上指纹。
  - 实施：`fileTarget` 本就整包携带 `workersdk.FileMeta`，随 6.1 自动带上指纹，无需额外字段。
- [x] 6.3 `internal/httpworker/rpcserver/{server,payload}.go`：推送产物（`PutFile`/`PutBytes`/`RegisterMeta`）时按目标 fileworker 的指纹校验；目标指纹为空（老 fileworker 或 meta 里没有）时按"不校验"处理并写一条系统日志，**不得因此让推送失败**。
  - 实施：`rpcArtifactSink` 增加 `certPin` 字段并改用 `rpcclient.PutFileTo`/`PutBytesTo`/`RegisterMetaTo`；`artifactSink()` 在指纹为空时记一条系统日志后照常推送。
- [x] 6.4 确认指纹**不会**被写进后门配置（后门只取 `public_addr_beacon` 与 `routes`）。验证：走查 `internal/httpworker/builder` 写后门配置的代码路径，确认只取这两个字段。
  - 实施：走查 `Builder.WithDataPlane(beaconAddr, routes, yun)`（`internal/httpworker/builder/builder.go`）——指纹从未进入 builder；`FileMeta.CertPin` 只用于 gRPC 握手校验。

## 7. 前端

- [x] 7.1 `web-client/src/views/worker/`：节点列表新增"证书指纹"列（截断显示 + 悬浮显示完整值），并对"自动捕获、未人工核对"的节点给出可见标记；详情面板展示完整指纹以便与 worker 启动输出比对。
  - 实施：列表新增"证书指纹"列（`shortPin` 截断 + tooltip 全文 + "未核对/已核对"标签）；详情抽屉新增"证书指纹""指纹核对"两行。
- [x] 7.2 添加节点弹窗：新增可选的"证书指纹"输入框，附一句提示"填写后添加时将校验节点证书是否一致（可选，强烈建议填写）"；填写不一致时把后端返回的原因展示出来。
  - 实施：弹窗新增输入框与 64 位十六进制格式校验；失败原因由请求层统一弹出（后端返回的文案含"节点证书指纹不匹配…"）。
- [x] 7.3 前端 MUST NOT 展示或回显接入密钥（既有约束不变）。
  - 实施：台账接口本就不返回密钥；本变更新增的字段只有指纹。

## 8. 文档

- [x] 8.1 `docs/rpc-spec.md` §2（传输与鉴权）：改写"只加密不校验证书链"的表述——链仍不校验（跨机无需分发 CA），但对端身份由 SPKI 指纹保证；补充指纹的获取方式（节点启动输出）、固定方式（添加节点时填写或自动捕获）、不匹配时的表现。验证：文档检索到"指纹"相关说明，且与 `pkg/rpc` 的实现语义一致。
  - 实施：§2 改写为"证书链不校验 + SPKI 指纹保证对端身份"，并写明获取/固定/不匹配表现与令牌不构成身份；补 http_bind_worker → fileworker 的同规则。
- [x] 8.2 `CLAUDE.md`：在部署与排障段落补两条——节点证书变化会导致该节点离线（原因显示"证书指纹不匹配"）及其处理方式（重新添加节点）；worker 启动输出新增证书指纹一行。
  - 实施：单机调试段落补"终端输出 16 位接入密钥与一行证书指纹"；排障段落补"节点证书指纹"条目。
- [x] 8.3 `openspec/specs/rpc-contract/spec.md` 与 `openspec/specs/worker-registry/spec.md` 的 delta 在归档时合并（本变更实施完成后执行 `/opsx:archive`）。
  - 实施：归档前先把本变更的 `rpc-contract` delta 进程枚举补上 `proxy_worker`（与 `add-proxy-forward-worker` 的同名 requirement 保持一致，并保留其场景里的"进程间通讯全程加密"一行），确保两个变更先后归档时不互相覆盖。

## 9. 集成验证

- [x] 9.1 `go build ./...` 与 `go test ./...` 全绿。验证：两条命令输出中无 FAIL / 编译错误。
  - 结果：`go build ./...` 通过；`go test ./...` 全绿（无 FAIL）。
- [x] 9.2 端到端冒烟：起 master + 至少两类 worker，添加节点（带指纹填写与不填写两种）→ 节点在线、心跳与任务下发正常。验证：记录冒烟结果。
  - 结果（本地四进程冒烟脚本，master + fileworker + pty_worker）：
    - 带**正确**指纹添加 file 节点 → `添加成功！`，`cert_pin_verified=true`；
    - **不带**指纹添加 pty 节点 → `添加成功！`，自动捕获指纹，`cert_pin_verified=false`；
    - 带**错误**指纹添加 → 拒绝，文案"节点证书指纹不匹配，请核对节点启动输出里的证书指纹后重试：…证书指纹不匹配：期望 …，实际 …"；
    - 两个节点探活均返回"节点在线"；台账响应不含接入密钥。
- [x] 9.3 负向验证：把 worker 的 `cert_dir` 换掉（重新生成证书）后，master 对该节点的调用被拒且 `last_error` 含"证书指纹不匹配"；重新添加节点后恢复。验证：记录拒绝与恢复的过程。
  - 结果：删掉 fileworker 的 `certs/` 目录并重启 → 探活失败，节点离线原因写明
    `…authentication handshake failed: 证书指纹不匹配：期望 5397b0…，实际 7e7cfd…`；
    台账里的 `cert_pin` **未被自动改写**（仍为旧值）；
    用新指纹重新添加该节点后探活恢复为"节点在线"。
- [x] 9.4 确认本次改动不涉及 `pkg/proto/*.proto` 与 Beacons 模板树。验证：`git diff --stat pkg/proto internal/httpworker/builder/beacons` 输出为空。
  - 结果：本变更触及的文件里没有 `pkg/proto/**` 与 `internal/httpworker/builder/beacons/**`
    （这两处的未提交改动来自已归档的 B3 数据面密文变更，与本变更无关）。

## Workflow follow-up

- 人工评审通过后执行 `/opsx:apply harden-grpc-peer-verification` 实施本变更。
- 实施完成、tasks 逐项勾选后执行 `/opsx:archive harden-grpc-peer-verification`。
- 遗留（不在本变更内，建议单开）：节点接入密钥改为每节点一次性挑战应答，令牌不再随请求出现；批量重新固定指纹的应急操作入口。
