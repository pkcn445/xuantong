# Tasks

## 1. `pkg/rpc`：派生 CA 与严格客户端凭据

- [x] 1.1 `pkg/rpc/tls.go`：新增 `DeriveCAKey(seed string) (*ecdsa.PrivateKey, error)`——HKDF-SHA256（stdlib 手写 Extract + 单块 Expand，info 为 `xuantong/rpc-ca/v1`）→ P-256 标量规约；空种子返回错误（验证：单测断言同种子派生结果稳定、不同种子结果不同、空种子报错）
- [x] 1.2 `pkg/rpc/tls.go`：新增 `CAPool(seed string) (*x509.CertPool, error)`——用派生私钥自签一张 CA 根证书（CommonName `xuantong-ca`、`IsCA`、`KeyUsageCertSign`、`BasicConstraintsValid`、有效期 now-1h ~ now+10y）放入信任池（验证：单测断言池内根证书主体为 `CN=xuantong-ca`、两侧独立构造的信任池互相验通）
- [x] 1.3 `pkg/rpc/tls.go`：`NodeClientCreds(seed string, insecure bool) (credentials.TransportCredentials, error)` 改为按种子构造 `tls.Config{RootCAs: pool, ServerName: DefaultServerName}`；`insecure` 为真时返回 `nil`（明文）；**`InsecureSkipVerify` MUST NOT 出现在该路径**（验证：`grep -n "InsecureSkipVerify" pkg/rpc/tls.go` 无命中；单测断言 insecure 模式返回 nil 且不报错）
- [x] 1.4 `pkg/rpc/tls.go`：新增 `EnsureRPCCerts(dir string, hosts []string, seed string) (*Certs, error)`——CA 私钥改由种子派生；存量 `ca.crt` 公钥与派生值不符时**重签** CA 与服务端证书；服务端证书缺失或与 CA 不匹配时重签（验证：单测覆盖「首次生成」「存量随机 CA 被重签」「派生 CA 被复用」「服务端证书丢失被重签」「种子变更后重签」五例）
- [x] 1.5 `pkg/rpc/tls_test.go` 与 `pkg/rpc/rpccerts_test.go`：更新既有用例的 `NodeClientCreds` 调用签名，并补「自签证书无法通过校验」「派生 CA 签发的证书可以通过校验」「服务端名不匹配被拒」「种子不一致被拒」四例（验证：`go test ./pkg/rpc/...` 全绿）

## 2. 调用链透传部署级种子

- [x] 2.1 `pkg/rpcclient/call.go`：`Call` 接收部署级种子并构造客户端凭据；种子为空时返回可读错误，**MUST NOT 回落成不校验证书链**；证书校验失败时补一句可操作说明（六进程令牌须一致）（验证：单测断言空种子调用失败）
- [x] 2.2 `pkg/rpcclient/fileworker.go`：`PutFile` / `PutBytes` / `RegisterMeta` / `GrantTransfer` / `StatObject` / `GetBytes` / `GetFile` 等函数签名补种子参数并透传（验证：`go build ./...` 通过）
- [x] 2.3 `internal/master/registry/registry.go`：`Registry` 持有部署级种子（构造时传入），`callNode` 与 `Discover` 透传给 `rpcclient.Call`（验证：`go build ./...` 通过）
- [x] 2.4 `internal/httpworker/rpcserver/server.go` 与 `payload.go`：向 fileworker 推编译产物时透传 `RPCToken` 作为种子（验证：`go build ./...` 通过）

## 3. 服务端改用派生 CA 签发证书

- [x] 3.1 六个 `cmd/{master,http_bind_worker,pty_worker,fileworker,nc_worker,proxy_worker}/main.go`：`EnsureCerts` 改为 `EnsureRPCCerts(cfg.<CertDir>, hosts, cfg.Keys.RPCToken)`（验证：`grep -rn "EnsureRPCCerts" cmd/` 命中六处）
- [x] 3.2 核对控制台证书未受影响：`internal/master/console_tls.go` 仍用 `EnsureCerts(cfg.SSL.CertDir, hosts)`（随机 CA + `public_host` SAN），不被派生 CA 波及（验证：`grep -n "EnsureCerts" internal/master/console_tls.go` 仍命中）
- [x] 3.3 核对后门协议面未受影响：确认 `pkg/routes/layout.go`、四棵 Beacons 模板树与 C stager 源码树本次**无需改动**（验证：`git diff --stat` 显示 Beacons 模板树与 `pkg/routes` 无改动）

## 4. 缺省 `rpc_token` 对齐（实施期发现，见 design.md §9）

- [x] 4.1 `pkg/config/config.go`：`Default()` 的 `RPCToken` 由 `util.RandomKey(32)` 改为 `workersdk.DefaultRPCToken`，与五类 worker 的缺省一致（验证：`pkg/config` 单测断言缺省值等于该常量）
- [x] 4.2 `Config/master.json`（裸机发版包用）的 `rpc_token` 同步为同一常量（验证：与 worker 缺省一致）
- [x] 4.3 存量裸机部署的升级说明写进 `docs/rpc-spec.md` §8 与 `CLAUDE.md` 部署约定（验证：两处都写明「六份配置必须同步同一值并一起重启」）

## 5. 文档

- [x] 5.1 `docs/rpc-spec.md`：改写传输安全章节（§2）并新增 §2.1「进程间 CA」——CA 由部署级 `rpc_token` 派生、客户端校验证书链与服务端名 `xuantong`、节点重签证书仍可连接、`rpc_token` 变更需六进程同启、调试明文模式不声称已认证对端、缺省令牌公开的代价（验证：`grep -n "InsecureSkipVerify\|不校验对端证书" docs/rpc-spec.md` 无残留旧表述）
- [x] 5.2 `CLAUDE.md`：改写鉴权一段里「通道只加密不认证对端」的表述，补上派生 CA 与严格校验；配置段补「`rpc_token` 同时是进程间 CA 的派生种子」与缺省公开的代价（验证：通读改动段落，与 `docs/rpc-spec.md` 表述一致）

## 6. 集成验证

- [x] 6.1 `go build ./...`、`gofmt -l internal pkg cmd`、`go test ./internal/... ./pkg/...` 全绿；`openspec validate --all` 不得新增失败（验证：各命令输出）
- [x] 6.2 真机验证（`/tmp/xt-run` 六节点）：master 能正常添加并调用六类节点；删掉某节点的 `cert_dir` 重启后 master 仍能连上（证书自愈）；把某节点的 `rpc_token` 改成与 master 不同后，master 调该节点**失败且原因可读**（验证：六节点以严格 TLS 模式（不开 `-insecure-rpc`）拉起——五类 worker 全部添加成功且探活/主机列表正常；http_bind_worker 删掉 `cert_dir` 重启后 master 照常连接（证书自愈）；pty_worker 改成不同 `rpc_token` 后 master 握手被拒，台账 `last_error` 记录 `x509: certificate signed by unknown authority` 并附「六进程必须使用同一个 rpc_token」的可操作说明；改回后重新探活即恢复）
- [x] 6.3 攻击面验证：用一张自签证书冒充节点，确认握手被拒（不再出现「不校验证书链即通过」）；另验证 worker 对等调用路径同样受保护（验证：`pkg/rpc` 单测覆盖自签 / 异种子 / 服务端名不符三例 + `internal/master/registry` 单测覆盖「异种子节点被拒并写离线原因」；真机上 http_bind_worker 向 fileworker 推送编译产物（24.73 MB linux_loader）成功落库——对等调用路径同样走派生 CA 校验）

## Workflow follow-up

- 人工评审通过后按 `/opsx:archive rpc-peer-verification` 归档：delta 合并回 `openspec/specs/rpc-contract/`。
