# Tasks

## 1. 传输层：删除证书指纹校验原语（pkg/rpc）

- [x] 1.1 `pkg/rpc/tls.go`：删除 `PinnedClientCreds` / `PinVerifier` / `PinOptions` / `ErrPinMismatch` / `IsPinMismatch`；`NodeClientCreds` 成为内部客户端唯一凭据入口；改写其文档注释——去掉"需要真正确认对端身份时改用 `PinnedClientCreds`"的指引，改为"节点准入由 metadata 令牌承担，TLS 通道不提供对端身份保证"。验证：`grep -n "PinnedClientCreds\|PinVerifier\|PinOptions\|ErrPinMismatch\|IsPinMismatch" pkg/rpc/*.go` 无命中；`go build ./pkg/rpc/...` 通过。
- [x] 1.2 `pkg/rpc/tls_test.go`：删除 7 个指纹用例（`TestPinVerifierAcceptsMatchingPin`、`TestPinVerifierRejectsMismatch`、`TestPinVerifierRejectsEmptyChain`、`TestPinVerifierObservesPin`、`TestPinnedDialSucceedsWithMatchingPin`、`TestPinnedDialFailsWithMismatchingPin`、`TestPinnedDialCapturesPin`），保留证书生成与真实 TLS 握手用例。验证：`go test ./pkg/rpc/...` 全绿。
- [x] 1.3 核对**不得误删**的部分：`pkg/rpc` 的 `CertFingerprint` / `LocalPin` 与 `pkg/beaconcrypto` 的指纹原语保持原样（控制台 HTTPS 证书指纹与后门控制面 SPKI pin 仍依赖它们）。验证：`grep -rn "beaconcrypto\." pkg/rpc/ internal/httpworker/profilekey/ internal/master/console_tls.go` 仍有调用；`go test ./pkg/beaconcrypto/... ./internal/httpworker/profilekey/...` 全绿。

## 2. 客户端层：收敛 pkg/rpcclient 的双 API 与全部调用点

- [x] 2.1 `pkg/rpcclient/call.go`：删除 `Target` 结构体与 `CallTarget`；`Call` 直接以 `pbrpc.NodeClientCreds` 建立一次性连接。验证：`go build ./pkg/rpcclient/...` 通过；`grep -rn "rpcclient.Target\|CallTarget" pkg/ internal/ --include="*.go"` 仅剩待改的调用点。
- [x] 2.2 `pkg/rpcclient/fileworker.go`、`pkg/rpcclient/master.go`、`pkg/rpcclient/ptyworker.go`：删除 10 个 `XxxTo` 变体（`GrantTransferTo` / `StatObjectTo` / `PutFileTo` / `PutBytesTo` / `GetBytesTo` / `GetFileTo` / `RegisterMetaTo` / `ValidateTokenTo` / `CreateSessionTo` / `CloseSessionTo`），`Xxx(ctx, addr, token, insecureConn, …)` 成为唯一入口。验证：`grep -rn "func .*To(ctx" pkg/rpcclient/` 无命中；`go build ./pkg/rpcclient/...` 通过。
- [x] 2.3 `internal/master/registry/registry.go`：`Discover` 与 `callNode` 改用 `rpcclient.Call`；同步去掉与指纹耦合的部分——`Target.Observe` 捕获回调、`target.CertPin` 赋值、以及 `callNode` 里"台账有指纹则校验 / 无指纹则捕获并固定"的分支。验证：`go build ./internal/master/...` 通过；该文件不再出现 `CertPin`。
- [x] 2.4 `internal/httpworker/rpcserver/payload.go`：`rpcArtifactSink` 去掉 `certPin` 字段与 `target()` 辅助方法，三个落库调用改用非 `To` 变体（直接传 addr/token/insecure）。验证：`go build ./internal/httpworker/...` 通过；`go build ./...` 全仓通过。

## 3. master 台账与控制台 API

- [x] 3.1 `pkg/model/worker.go`：删除 `CertPin` / `CertPinVerified` 两个字段与 `NewWorker` 的对应入参（SQLite 遗留列不写迁移脚本，代码不再读写）。验证：`go build ./pkg/model/...` 通过；`grep -n "CertPin" pkg/model/worker.go` 无命中。
- [x] 3.2 `internal/master/registry/registry.go`：删除 `PinInfo` 类型、`DiscoverResult.Pin`、`Discover` 的 `expectPin` 入参、`AddNode` 的 `pin PinInfo` 入参、`pinCaptured` 函数，以及"证书指纹不匹配"的错误分支；`Discover` 改为 3 参、`AddNode` 去掉 pin 实参。验证：`go build ./internal/master/...` 通过；`grep -n "PinInfo\|CertPin\|pinCaptured" internal/master/registry/registry.go` 无命中。
- [x] 3.3 `internal/master/api/host.go`：`WorkerAdd` 去掉 `cert_pin` 入参、`beaconcrypto.ParsePin` 格式校验与 `registry.PinInfo` 实参，响应中删除 `cert_pin` / `cert_pin_verified`；`workerList` 不再返回这两个字段；移除不再使用的 `beaconcrypto` import。验证：`go build ./internal/master/...` 通过；`grep -n "cert_pin\|CertPin\|beaconcrypto" internal/master/api/host.go` 无命中。
- [x] 3.4 测试同步：`internal/master/registry/registry_test.go` 删除 5 个指纹用例（`TestCallHttpSucceedsWithMatchingPin`、`TestCallHttpRejectsPinMismatch`、`TestCallHttpCapturesThenEnforcesPin`、`TestDiscoverRejectsPinMismatch`、`TestDiscoverAcceptsMatchingPin`），把 10 处 `Discover(ctx, addr, key, "")` 改为 3 参、11 处 `AddNode(..., PinInfo{…})` 去掉 pin 实参；`internal/master/api/` 下 8 个测试文件（builder / filemgr / host / inject / plugin / pty / shellcode / proxy）里的 15 处 `registry.PinInfo{}` 实参一并去掉。验证：`go test ./internal/master/...` 全绿。
- [x] 3.5 文档：`CLAUDE.md` 第 344 行"节点证书指纹"排障条目删除（节点换证书不再导致离线，失败原因不再出现"证书指纹不匹配"）。验证：`grep -n "节点证书指纹" CLAUDE.md` 无命中。

## 4. worker 侧与跨进程 meta

- [x] 4.1 `pkg/workersdk/meta.go`：删除 `FileMeta.CertPin` 字段与其注释行。验证：`go build ./pkg/workersdk/...` 通过。
- [x] 4.2 `internal/fileworker/rpcserver/server.go`：删除 `Server.CertPin` 字段与 `GetStatus` 里 `FileMeta{CertPin: …}` 的填值。验证：`go build ./internal/fileworker/...` 通过；`grep -n "CertPin" internal/fileworker/rpcserver/server.go` 无命中。
- [x] 4.3 `internal/fileworker/server.go`：删除 `rpcSrv.CertPin = workersdk.CertPinOf(opts.Certs.CertFile)`。验证：`go build ./internal/fileworker/...` 通过。
- [x] 4.4 `internal/httpworker/rpcserver/payload.go`：删除 `artifactSink` 里"目标 fileworker 未提供证书指纹 → 按不校验处理"的降级分支与那条系统日志（推送路径已无指纹校验可言，fileworker 也不再下发该字段）。验证：`grep -n "证书指纹" internal/httpworker/rpcserver/payload.go` 无命中；`go build ./internal/httpworker/...` 通过。
- [x] 4.5 `pkg/workersdk/certpin.go`：整文件删除（其 5 个导出函数只服务于 worker 启动打印与 fileworker 的 meta 透传；`CertPinFileName` 与 `pkg/rpc` 里 `EnsureCerts` 写死的 `server.crt` 是同名字符串而非同一常量，删除不影响证书生成路径）。验证：`go build ./pkg/workersdk/...` 通过；`grep -rn "CertPinLine\|CertPinOf\|CertPinFileIn\|CertPinFileName" --include="*.go" .` 无命中。
- [x] 4.6 五类 worker 的启动输出删除指纹行：`cmd/{http_bind_worker,pty_worker,fileworker,nc_worker,proxy_worker}/main.go` 与 `internal/{httpworker,ptyworker,fileworker,ncworker,proxyworker}/server.go` 共 10 处 `CertPinLine` / `CertPinLineFromCerts` 打印。验证：`go build ./cmd/... ./internal/...` 通过；`grep -rn "CertPinLine" --include="*.go" .` 无命中。
- [x] 4.7 测试同步：确认 `internal/fileworker/rpcserver/server_test.go` 与 `internal/httpworker/rpcserver/payload_test.go` 不再依赖 `cert_pin` 字段（必要时调整断言）。验证：`go test ./internal/fileworker/... ./internal/httpworker/...` 全绿。
- [x] 4.8 文档：`CLAUDE.md` 第 203 行 worker 启动输出描述去掉"与一行**证书指纹**"的表述（启动输出只剩 16 位接入密钥与地址提示）。验证：`grep -n "一行\*\*证书指纹\*\*" CLAUDE.md` 无命中。

## 5. 控制台前端

- [x] 5.1 `web-client/src/api/workers.js`：`addWorker` 不再提交 `cert_pin` 字段，删除其上的说明注释。验证：`grep -n "cert_pin\|certPin" web-client/src/api/workers.js` 无命中。
- [x] 5.2 `web-client/src/api/normalize.js`：删除 `certPin` / `certPinVerified` 两个映射字段。验证：`grep -n "certPin" web-client/src/api/normalize.js` 无命中。
- [x] 5.3 `web-client/src/views/worker/index.vue`：删除节点列表的"证书指纹"列（含 `.pin-cell` / `.pin-trunc` / `.pin-tag` 样式与 `shortPin()` 辅助）、添加节点表单的"证书指纹"输入框及其 64 位十六进制校验规则、`emptyForm()` 里的 `certPin` 字段、节点详情里的"证书指纹 / 指纹核对"条目与相关类型提示文案。验证：`grep -n "certPin\|cert_pin\|shortPin\|pin-cell\|pin-trunc\|pin-tag" web-client/src/views/worker/index.vue` 无命中。
- [x] 5.4 核对**必须保留**的部分：节点详情里 http 监听器节点 profile 摘要中的 `pin_sha256`（后门控制面的 SPKI pinning，与节点证书指纹无关）与配套的 `.pin-text` 样式仍在。验证：`grep -n "pin_sha256\|pin-text" web-client/src/views/worker/index.vue` 仍有命中。
- [x] 5.5 前端构建：`cd web-client && npm run build` 通过，产物 `web-client/dist/index.html` 正常生成。验证：构建命令退出码为 0。

## 6. 文档与规范同步

- [x] 6.1 `docs/rpc-spec.md` §2「传输与鉴权」：重写为"TLS 只提供加密，不校验对端证书链、不提供对端身份保证；节点准入由 metadata 令牌（`access_key` / `rpc_token`）承担，fail-closed"；删除"证书指纹的获取与固定"整节与"http_bind_worker → fileworker 的对等调用同理"段。验证：`grep -n "指纹" docs/rpc-spec.md` 只剩与后门控制面 SPKI pin 相关的表述。
- [x] 6.2 `docs/deployment.md` §8.6：控制台证书指纹"与节点证书指纹同一口径"的表述改为独立口径（节点证书指纹已不存在）；核对"内部客户端跳过证书链校验、身份由 access_key / rpc_token 认证"与实现一致。验证：`grep -n "节点证书指纹" docs/deployment.md` 无命中。
- [x] 6.3 `docs/security-hardening.md`：在 B4「gRPC 对端证书指纹校验」小节标注该机制已由 `remove-node-cert-auth` 变更移除（对端身份不再由指纹保证）；同步修订第四节遗留风险中"替代 B4 的指纹方案"那条，说明该残余风险当前无缓解措施。验证：`grep -n "remove-node-cert-auth" docs/security-hardening.md` 有命中且上下文表述自洽。
- [x] 6.4 `CLAUDE.md` 第 210 行：控制台证书指纹"与节点证书指纹同口径"的括注改为独立口径。验证：`grep -n "与节点证书指纹同口径" CLAUDE.md` 无命中。
- [x] 6.5 全仓文案扫描：`README.md` / `build/README.md` / `docs/` / `CLAUDE.md` 中不得残留节点证书指纹的表述（控制台指纹与后门主机指纹、SPKI pin 的表述属另一能力，保留）。验证：`grep -rn "节点证书指纹\|证书指纹不匹配\|台账指纹\|未核对" README.md build/README.md docs/ CLAUDE.md` 无命中。
- [x] 6.6 规范校验：delta 与既有 spec 不打架，`openspec validate --all` 通过。验证：命令退出码为 0。

## 7. 集成验证

- [x] 7.1 全量构建与测试：`go build ./...` 与 `go test ./...` 全绿（`pkg/rpc`、`pkg/rpcclient`、`internal/master`、`internal/fileworker`、`internal/httpworker`、`pkg/workersdk` 均无回归）。验证：两条命令退出码均为 0。
- [x] 7.2 本地联调（master + http_bind_worker + fileworker + pty_worker）：worker 启动输出只剩 16 位接入密钥与地址提示、无指纹行；前端"节点管理"添加节点只需 IP/端口/16 位密钥即可成功；节点列表无指纹列；后门生成器生成的产物成功落到 fileworker 的 trojan 桶（验证推送链路未被降级分支打断）。验证：按 `docs/deployment.md` 的联调步骤实操并记录结果。
- [x] 7.3 变更完整性核对：`grep -rn "CertPin\|cert_pin\|PinVerifier\|PinnedClientCreds" --include="*.go" --include="*.vue" --include="*.js" .`（排除 `vendor/` 与 `internal/httpworker/builder/beacons/`）无业务命中；后门控制面的 `pkg/beaconcrypto` 与四棵 Beacons 模板树的 pin 逻辑未被改动（`git diff --stat` 中不出现 `pkg/beaconcrypto/` 与 `beacons/`）。
- [x] 7.4 规范状态确认：`openspec status --change remove-node-cert-auth` 显示 proposal / specs / design / tasks 全部 done，`openspec validate --all` 通过。验证：命令输出与退出码。

### 7.2 实操记录（2026-11-10）

本地四进程联调（master + http_bind_worker + fileworker + pty_worker，全部由新代码重建）：

- worker 启动输出：`http_bind_worker` / `fileworker` / `pty_worker` 三份日志里「证书指纹」行数均为 **0**，「16 位接入密钥」行数均为 **1**。
- 添加节点：`POST /c2/worker/add` 只提交 `ip` / `port` / `key`（16 位接入密钥）三字段，三类节点均返回「添加成功！」——不再需要任何指纹输入。
- 节点列表：`POST /c2/worker/list` 返回项中**没有任何 `cert_pin` / `cert_pin_verified` 字段**（逐项按 `cert`/`pin` 关键字扫描，泄漏项为空）。
- 探活：`POST /c2/worker/probe` 对三类节点均返回「节点在线」——通道仍走 TLS，准入只靠接入密钥。
- 产物推送链路（http_bind_worker → fileworker，未被降级分支打断）：`POST /c2/builder/generate` 生成 Linux/amd64 trojan 成功，响应给出 `object_key` 与 `size` / `sha256`；产物落到 fileworker 的 trojan 桶，磁盘文件大小与响应摘要一致（`sha256sum` 逐字符匹配）；`POST /c2/getalltrojan` 元数据条数 +1，最新一条的 `id` 等于该 `object_key`。
- 混合版本兼容：新 master 对仍在运行、**由旧二进制启动**的 nc / proxy 节点探活同样返回「节点在线」——旧节点无需重新编译或重新添加即可被新 master 接纳。
- 前端产物：`web-client/dist` 中 `证书指纹` / `cert_pin` / `certPin` 命中文件数为 **0**。

### 7.3 实操记录（2026-11-10）

- `grep -rn "CertPin\|cert_pin\|PinVerifier\|PinnedClientCreds" --include="*.go" --include="*.vue" --include="*.js" .`（排除 `vendor/` 与 `internal/httpworker/builder/beacons/`）业务命中数 **0**。
- `git diff --stat` 中 `beaconcrypto` 与 `beacons/` 命中行数 **0**——后门控制面的 SPKI pin 与四棵 Beacons 模板树未被本次变更触及。
- 全仓剩余的「指纹」字样均属**另外三个不相干的能力**：`pkg/rpc.CertFingerprint` / `LocalPin`（控制台 HTTPS 证书指纹）、`pkg/beaconcrypto`（后门控制面 SPKI pin）、`pkg/rpcclient/call.go` 注释里的「不校验对端证书链与证书指纹」这一**否定式**表述。

## Workflow follow-up

- 人工评审通过后执行 `/opsx:archive remove-node-cert-auth`，把四份 delta 合并回 `openspec/specs/`（`rpc-contract`、`worker-registry`、`console-webui`、`console-transport`），成为新的事实来源。
- 归档后核对 `openspec/specs/worker-registry/spec.md` 中"节点证书指纹固定在台账并参与拨号校验"整条 requirement 已消失，`rpc-contract` 的 TLS requirement 已改为不提供对端身份保证。
