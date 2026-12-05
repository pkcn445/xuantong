# Tasks

## 1. proto 与生成代码

- [x] 1.1 确认本机 `protoc` 与 `protoc-gen-go` / `protoc-gen-go-grpc` 可用（缺失则先安装）；记录生成命令到 `sdk/proto/README` 或 Makefile 任务——验证：`protoc --version` 有输出且 `go run google.golang.org/protobuf/cmd/protoc-gen-go --version` 可执行
- [x] 1.2 删除 `sdk/proto/master.proto`（`MasterService` / `RegisterWorkerReq` / `ValidateTokenReq` / `ValidateTokenRsp`）并重新生成 `sdk/proto/*.pb.go`——验证：`grep -rn "MasterService\|ValidateToken" sdk/proto/ ` 无结果，`cd sdk && go build ./...` 通过
- [x] 1.3 `sdk/proto/listenerworker.proto`：`GeneratePayloadReq` 新增 `ArtifactPushGrants push_grants = 11`（含 `beacon_addr` / `trojan_credential` / `shellcode_credential`），重新生成——验证：`grep -n "PushGrants" sdk/proto/listenerworker.pb.go` 命中且字段号 11
- [x] 1.4 同步更新 `docs/rpc-spec.md`（§2 令牌模型、§2.1 进程间传输改为明文单令牌、§5 产物推送链路、§7 配置清单、部署约定）——验证：文档中不再出现 `rpc_token` 与「进程间 CA」
- [x] 1.5 同步 `sdk/docs/rpc-spec.md`（分发副本与主仓一致）——验证：`diff` 两份文档的 §2/§5/§7 内容一致

## 2. SDK 底座：鉴权与传输层

- [x] 2.1 `sdk/rpc/auth.go`：`UnaryServerAuth`/`StreamServerAuth` 改单令牌（`checkToken` 只比对一个令牌，空令牌 fail-closed 拒绝全部）；`NewServer`/`Dial` 去 creds 与多令牌，`Dial` 走 insecure——验证：`cd sdk && go build ./...` 通过
- [x] 2.2 `sdk/rpc/tls.go`：删除派生 CA 族（`DeriveCAKey`/`hkdfSHA256`/`CAPool`/`selfSignCA` 的派生用法/`EnsureRPCCerts`/`loadDerivedCA`/`NodeClientCreds`），保留自签族（`EnsureCerts`/`CertFingerprint`/`LocalPin`/`Certs.ServerCreds|ClientCreds`/`ServerCredsOrNil|ClientCredsOrNil`）——验证：`grep -rn "EnsureRPCCerts\|DeriveCAKey\|NodeClientCreds" sdk/ internal/ cmd/ pkg/` 无结果（测试文件一并清理）
- [x] 2.3 `sdk/rpcclient/call.go`：`Call(ctx, addr, token, fn)` 去 seed/insecure，删 `certHint`——验证：`cd sdk && go build ./...` 通过
- [x] 2.4 `sdk/rpcclient/fileworker.go`、`sdk/rpcclient/ptyworker.go`：签名去 seed/insecure 同步——验证：`cd sdk && go build ./...` 通过
- [x] 2.5 删除 `sdk/rpcclient/master.go`（MasterService 已下线）与 `sdk/rpcclient/{fileworker,ptyworker}.go`（产物推送改走数据面后，这些控制面封装无人调用）——验证：`grep -rn "rpcclient.ValidateToken" . --include=*.go` 无结果
- [x] 2.6 `sdk/workersdk/server.go`：`NewWorkerRPCServer(accessKey string)`（明文 + 单令牌）——验证：`cd sdk && go build ./...` 通过
- [x] 2.7 `sdk/internal/node/node.go`：删 `EnsureCerts`/`CertsOpts`，`ServerOpts` 只留 `AccessKey`，`NewServer` 单令牌——验证：`cd sdk && go build ./...` 通过
- [x] 2.8 `sdk/workersdk/config.go`：删除 `DefaultRPCToken` 常量——验证：`grep -rn "DefaultRPCToken" . --include=*.go` 无结果

## 3. SDK 五个节点包

- [x] 3.1 `sdk/listenerworker/{run.go,sdk.go}`：删 `EnsureCerts` 调用与 `Insecure`/`CertDir` 选项——验证：`cd sdk && go build ./...` 通过
- [x] 3.2 `sdk/fileworker/{run.go,sdk.go}`：同上——验证：`cd sdk && go build ./...` 通过
- [x] 3.3 `sdk/ptyworker/{run.go,sdk.go}`：同上——验证：`cd sdk && go build ./...` 通过
- [x] 3.4 `sdk/ncworker/{run.go,sdk.go}`：同上——验证：`cd sdk && go build ./...` 通过
- [x] 3.5 `sdk/proxyworker/{run.go,sdk.go}`：同上——验证：`cd sdk && go build ./...` 通过
- [x] 3.6 `sdk/README.md`：标注 `MasterService` 与 `ValidateToken` 扩展点已下线、进程间改为明文单令牌——验证：文档与实现一致

## 4. 主仓 worker 侧

- [x] 4.1 `internal/httpworker/server.go`：`Options` 删 `Certs`/`Insecure`，`runRPC` 改明文单令牌；控制面 TLS fallback 改为 `pbrpc.EnsureCerts(cfg.CertDir, hosts)` 自签——验证：`go build ./...` 通过且 `profile.tls.enabled=true` 时控制面仍能起 TLS
- [x] 4.2 `internal/ptyworker/server.go`：同上（无控制面 TLS）——验证：`go build ./...` 通过
- [x] 4.3 `internal/fileworker/server.go`：同上——验证：`go build ./...` 通过
- [x] 4.4 `internal/ncworker/server.go`：同上——验证：`go build ./...` 通过
- [x] 4.5 `internal/proxyworker/server.go`：同上——验证：`go build ./...` 通过
- [x] 4.6 `internal/httpworker/localcfg/localcfg.go`：`keys` 删 `rpc_token`，保留 `cert_dir`（beacon RSA + 控制面自签）——验证：`go build ./...` 通过
- [x] 4.7 `internal/ptyworker/localcfg/localcfg.go`：删 `keys.rpc_token` 与 `cert_dir`——验证：`go build ./...` 通过
- [x] 4.8 `internal/fileworker/localcfg/localcfg.go`：删 `keys.rpc_token` 与 `cert_dir`——验证：`go build ./...` 通过
- [x] 4.9 `internal/ncworker/localcfg/localcfg.go`：删 `keys.rpc_token` 与 `cert_dir`——验证：`go build ./...` 通过
- [x] 4.10 `internal/proxyworker/localcfg/localcfg.go`：删 `keys.rpc_token` 与 `cert_dir`——验证：`go build ./...` 通过

## 5. 文件节点数据面：产物推送凭据

- [x] 5.1 新增 `pkg/beacondp`：凭据握手信封结构（`CredHello`/`CredAck`/`FileInfo`/`Text`）与常量从 `internal/fileworker/beaconapi` 提取到此包（beaconapi 改用类型别名，单一来源）——验证：`go build ./...` 通过且 beaconapi 改为引用该包、无第二份副本
- [x] 5.2 `pkg/beacondp`：新增上传客户端（凭据握手 → 取会话密钥 → 分片上传 → 收尾），供监听器节点使用——验证：新增单测用假服务端覆盖「握手成功→上传→服务端收到完整内容」
- [x] 5.3 `internal/fileworker/transfer/transfer.go`：`Grant` 支持 PUSH 绑定分区与固定对象 key、元数据类别——验证：`go test ./internal/fileworker/transfer/` 通过
- [x] 5.4 `internal/fileworker/rpcserver/server.go`：`GrantTransfer` 的 PUSH 分支按请求分区签发（不再硬编码回传分区），并允许绑定固定对象 key——验证：`go test ./internal/fileworker/rpcserver/` 通过
- [x] 5.5 `internal/fileworker/beaconapi/{push.go,http.go,handshake.go,common.go}`：推送方向的分区取自凭据；握手应答回带对象 key（`CredAck.object_key`）；上传信封可带元数据附加字段（`FileInfo.extra` / `FileSend.extra`）——验证：`go test ./internal/fileworker/beaconapi/` 通过
- [x] 5.6 `internal/fileworker/server.go`：`Uploaded` 回调扩成带元数据类别与附加字段，按类别分派 `meta.AddTrojan` / `meta.AddSyncFile`——验证：`go test ./internal/fileworker/` 通过
- [x] 5.7 `internal/httpworker/rpcserver/payload.go`：产物推送改走 `pkg/beacondp` 上传客户端（trojan 分区一把凭据、shellcode 常驻载荷一把），不再调用文件节点对象读写 RPC——验证：`go test ./internal/httpworker/rpcserver/` 通过

## 6. master 侧

- [x] 6.1 `pkg/config/config.go`：删 `MasterConfig.RPCListen`、`RPCConfig`、`Keys.RPCToken`，`Validate` 去掉对应必填校验；`Default()` 不再写 `rpc_token`——验证：`go test ./pkg/config/` 通过
- [x] 6.2 `Config/master.json.example`：同步删除 `rpc_listen` / `rpc.cert_dir` / `keys.rpc_token`——验证：模板字段与 `pkg/config` 结构体一致
- [x] 6.3 `internal/master/registry/registry.go`：删 `seed`/`insecure` 字段与构造参数，`New(secKey)`——验证：`go build ./...` 通过
- [x] 6.4 `internal/master/server.go`：删 `runRPC`/`serverCreds`，`registry.New(secKey)`，不再装配 master 的 gRPC 监听——验证：`go build ./cmd/master` 通过且启动日志无 gRPC 监听行
- [x] 6.5 删除 `internal/master/rpcserver/` 整包——验证：`go build ./...` 通过
- [x] 6.6 `internal/master/api/builder.go`：生成载荷前向文件节点申请推送凭据（trojan 分区必发、shellcode 常驻载荷按需再发一把并绑定固定 key），随 `GeneratePayloadReq.push_grants` 下发——验证：`go test ./internal/master/api/ -run TestBuilder` 通过
- [x] 6.7 `internal/master/deploy/{manager,runner,validator,result}.go`：删 `rpcToken` 字段与安装命令的 `--rpc-token` 下发，脱敏项同步——验证：`go test ./internal/master/deploy/` 通过
- [x] 6.8 `cmd/master/main.go`：删 `--rpc-token`、`--insecure-rpc` 标志与相关分支——验证：`go build ./cmd/master` 通过

## 7. 命令行与配置

- [x] 7.1 `cmd/http_bind_worker/main.go`：删 `--rpc-token`、`--insecure-rpc`——验证：`go build ./cmd/http_bind_worker` 通过
- [x] 7.2 `cmd/pty_worker/main.go`：同上——验证：`go build ./cmd/pty_worker` 通过
- [x] 7.3 `cmd/fileworker/main.go`：同上——验证：`go build ./cmd/fileworker` 通过
- [x] 7.4 `cmd/nc_worker/main.go`：同上——验证：`go build ./cmd/nc_worker` 通过
- [x] 7.5 `cmd/proxy_worker/main.go`：同上——验证：`go build ./cmd/proxy_worker` 通过
- [x] 7.6 六类进程 `--init` 不再写 `keys.rpc_token`，且传入 `--rpc-token` 时以非 0 退出并说明该选项已移除——验证：空目录执行 `--init` 后配置里无 `rpc_token` 字段

## 8. 构建与部署脚本

- [x] 8.1 `build/docker/docker-compose.yml`：删 `XT_RPC_TOKEN` 锚点、6 处 `--rpc-token`、master 的 `127.0.0.1:7900:7900` 映射——验证：`docker compose config` 通过
- [x] 8.2 `build/docker/entrypoint-master.sh`：删 `--rpc-token` 分支——验证：`bash -n` 语法检查通过
- [x] 8.3 `build/docker/.env.example`：删 `XT_RPC_TOKEN`——验证：文件内无该变量
- [x] 8.4 `build/scripts/install-worker.sh`：删 `XT_RPC_TOKEN` 与 `--rpc-token` 下发——验证：`bash -n` 语法检查通过
- [x] 8.5 `deploy/start.sh`：删 `XT_RPC_TOKEN` 分支——验证：`bash -n` 语法检查通过
- [x] 8.6 `build/README.md`：更新令牌与端口说明（无部署级令牌、master 不再监听 gRPC）——验证：文档与实现一致

## 9. 测试

- [x] 9.1 删除 `sdk/rpc/rpccerts_test.go`（整文件，测的是派生 CA）——验证：`cd sdk && go test ./...` 通过
- [x] 9.2 `sdk/rpc/tls_test.go`：只保留自签证书相关用例——验证：`cd sdk && go test ./rpc/` 通过
- [x] 9.3 `sdk/internal/node/node_test.go`：改单令牌装配断言——验证：`cd sdk && go test ./internal/node/` 通过
- [x] 9.4 `sdk/{ptyworker,fileworker,ncworker,proxyworker,listenerworker}/server_test.go`：双令牌断言改单令牌断言——验证：`cd sdk && go test ./...` 通过
- [x] 9.5 `internal/master/registry/registry_test.go`：`New` 去掉 seed 参数——验证：`go test ./internal/master/registry/` 通过
- [x] 9.6 `internal/master/deploy/runner_test.go`：删 rpc_token 相关断言——验证：`go test ./internal/master/deploy/` 通过
- [x] 9.7 `pkg/config/config_test.go`：删 rpc_token 断言、确认老配置仍可加载——验证：`go test ./pkg/config/` 通过
- [x] 9.8 `internal/httpworker/standalone_test.go`：按新的单令牌装配调整——验证：`go test ./internal/httpworker/` 通过
- [x] 9.9 新增用例：文件节点「PUSH 凭据绑产物分区 + 握手即消费 + 元数据按类别登记 + 不可重放」——验证：`go test ./internal/fileworker/... -run TestPush` 通过
- [x] 9.10 新增用例：监听器节点「凭一次性凭据把产物经数据面推上 trojan 分区」——验证：`go test ./internal/httpworker/... -run TestArtifact` 通过

## 10. 文档收尾

- [x] 10.1 更新 `CLAUDE.md`：鉴权段、技术栈段的进程间 TLS 段、配置段（master 与五类 worker）、部署段、RPC 规范清单、调试查询段——验证：全文 `grep -n "rpc_token"` 无结果（除历史变更记录外）
- [x] 10.2 `docs/rpc-spec.md` 增补明文部署的告警段（抓包即可得接入密钥、跨机部署须走内网或隧道）——验证：告警段存在且位置醒目
- [x] 10.3 `openspec validate --all` 通过，tasks 逐项勾选——验证：校验输出无 error

## 11. 端到端验证

- [x] 11.1 后端全量门禁：`go build ./... && go vet ./... && go test ./...`（主仓与 `sdk/` 模块各跑一遍）——验证：主仓与 sdk 全绿；仅 `internal/master/deploy` 的两个 SSH 上传用例失败（`TestUploadWritesAndVerifies` / `TestUploadDetectsChecksumMismatch`），**改动前在干净树上同样失败**，与本变更无关
- [x] 11.2 本机联调（`/tmp/xt-run` 六进程）：master + 五类 worker 用**各自 16 位接入密钥**添加节点，不经任何部署级令牌 → 台账 `kind=file` / `kind=listener` 均在线，探活正常——验证：`/c2/worker/list` 返回两个节点且 `spec` 正确
- [x] 11.3 本机联调：生成后门产物（trojan）→ 产物经**数据面一次性凭据**落到文件节点 trojan 分区、对象 key 由文件节点生成、元数据自动登记（`admin|amd64|payload_salt`）——验证：`data/trojan/` 出现 7.72 MB 产物；文件节点库 `trojan` 表出现对应行；控制台「后门产物」列表可见
- [x] 11.4 本机联调：生成 windows shellcode → 常驻 key `windows` 写入 shellcode 分区、master 台账 `payload_artifact` 记录同 key——验证：`data/shellcode/windows` 存在（15.42 MB）；`payload_artifact.object_key='windows'`
- [x] 11.5 回归：文件节点数据面既有链路未被破坏——验证：`internal/fileworker/beaconapi` 全部用例（含凭据握手、密文兼容、WS/HTTP 拉取与回传）通过
- [x] 11.6 回归：控制台 `ssl.enabled=true` 时 https 仍可用——验证：`pkg/config` 的 SSL 用例与 `internal/master` 的控制台 TLS 用例通过
- [x] 11.7 前端门禁：`cd web-client && npm run lint && npm run test`——验证：lint 通过、15 个测试文件 89 个用例全绿（本变更不改前端，仅作回归）
- [x] 11.8 已移除选项的行为：`--rpc-token` 传入即以非 0 退出并提示「已移除」（worker exit=1）；`--insecure-rpc` 传入被 flag 解析拒绝（exit=2）——验证：手工执行两个二进制确认退出码
