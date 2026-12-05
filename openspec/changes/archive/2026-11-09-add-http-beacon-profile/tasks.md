# Tasks

## 1. OpenSpec 与协议同步基线

- [x] 1.1 完成 proposal.md / design.md / tasks.md 与 delta specs，`openspec validate add-http-beacon-profile --strict` 通过。
- [x] 1.2 复核 `pkg/proto/*.proto`：确认 HttpWorkerService 无方法/字段变更；若实现中确需字段，按 additive 追加并重新生成 pb。（验证：`git diff pkg/proto` 为空或仅新增字段；`pkg/proto/protogen.sh` 可重复执行）
- [x] 1.3 同步 `docs/rpc-spec.md`：控制面 v2 契约、`meta_json.profile` 摘要、无 gRPC 变更说明。（验证：文档与实现字段逐项对照）
- [x] 1.4 同步四棵 Beacons 模板树与 builder 的配置字段清单；确认 `ShellCode/C` 不在控制面 profile 范围。（验证：parity 测试与跨编译）

## 2. Profile Schema 与 worker 配置

- [x] 2.1 新建 `pkg/beaconprofile/profile.go`：Profile/TLS/Crypto/Scheduler/Transport/Envelope/Response 类型、`Default()`、`Validate()`、`Summary()`（`sleep_time` 同步在 localcfg 完成）。（验证：`go test ./pkg/beaconprofile` 覆盖默认值、校验表、summary 不含密钥）
- [x] 2.2 `internal/httpworker/localcfg/localcfg.go` 增加 `Profile` 字段、默认值、与 `sleep_time` 双向同步、严格校验；保持未知字段忽略与整文件回写行为。（验证：`localcfg_test.go` 用旧 JSON 断言 profile 被回填、sleep 同步、非法配置报错）
- [x] 2.3 正常启动路径生成/加载 `beacon_salt`（32 hex）与 RSA 私钥（默认 `<cert_dir>/beacon_rsa.pem`，0600 PKCS#8）；`--init` 不生成、不监听；RSA 文件损坏直接失败。（验证：新增 localcfg/启动测试；`--init` 后目录无 RSA 文件）
- [x] 2.4 `pkg/workersdk/meta.go` 增加 HttpMeta.Profile 摘要；`rpcserver.GetStatus` 填充。（验证：`rpcserver/server_test.go` 断言 meta_json 含 profile 且无 salt/私钥）

## 3. 主机身份、会话与在线状态

- [x] 3.1 `pkg/model/c2.go` HostInfo 增加 `SessionKey`（`json:"-"`, index）与 `JitterPercent`；AutoMigrate 加列。（验证：旧库启动后 `PRAGMA table_info(c2_hostinfo)` 含新列）
- [x] 3.2 重写 `internal/httpworker/hostmgr/manager.go`：pending/sessions/tasks 三张表、`PutPending/ActivateSession/SessionKey/Touch/Forget`、nonce 缓存（TTL+上限）、pending TTL/上限、`RecoverSessionFn`、按 sleep+jitter 的在线判定。（验证：`manager_test.go` 覆盖 pending 过期、nonce 重放、会话恢复、Forget 清理、在线余量）
- [x] 3.3 `internal/httpworker/rpcserver/server.go`：`GetStatus.HostCount`、`ListHosts/GetHostInfo` 的 Online、`SendCommand` 存活校验统一走新判定；`RemoveHost` 清理会话。（验证：`server_test.go` 覆盖 stale host 拒绝与在线计数）
- [x] 3.4 旧行保留但不自动回填 `session_key`（避免把 host id 误当 32-byte 会话密钥，导致 persist_session=false 无法重握手）；文档说明手工清理。（验证：迁移测试断言旧行 session_key 为空；新载荷不覆盖旧行）
- [x] 3.5 `internal/master/api/host.go` 的 `hostView` 透传 worker 的 `online`；前端 `normalize.hostView` 优先信任布尔值，保留旧 worker 回退。（验证：master/api 与 normalize 测试）

## 4. Builder 编译期渲染

- [x] 4.1 `Builder` 增加 `Profile beaconprofile.Profile`、`RSAPublicKey`、`BeaconSalt`、`TLSEnabled/Pin`；`genConfigHTTP` 渲染 `PROFILE profile.Profile{...}`、`RSA_PUBLIC_KEY`、`BEACON_SALT`；header map 排序；全部字符串 `strconv.Quote`；修复 `goStringArray` 不转义。（验证：新增 `profile_config_test.go` 断言字段/转义/确定性）
- [x] 4.2 `shellcode.go` 的 `writeConf` 复用同一渲染；C stager 不写入 profile；TLS/profile 不改变 stager 数据面路径。（验证：`stager_test.go` 仍通过）
- [x] 4.3 四棵 `config/conf.go` placeholder 同步新字段与默认值；新增/扩展 parity 测试守护四份 placeholder 与 `profile/profile.go`、`tools/beaconcrypto.go`。（验证：`beacon_parity_test.go`）
- [x] 4.4 配置不完整/非法时在编译前中止并返回明确错误；RSA 公钥/Pin/salt 缺失时拒绝生成。（验证：builder 测试覆盖失败路径）

## 5. Beacon 模板树

- [x] 5.1 四棵树新增 `profile/profile.go`（逐字节一致）：URL（scheme/mount prefix/YUN）、HTTP client（timeout/proxy/TLS pin）、headers/UA、编码、jitter/kill date/working hours、beacon_id 派生。（验证：四份逐字节一致测试；模板 module 内 `go test ./profile` 或跨编译）
- [x] 5.2 四棵树新增 `tools/beaconcrypto.go`（逐字节一致）：RSA-OAEP 加密、AES-256-GCM Seal/Open、HMAC proof、编码/解码；错误输入不 panic。（验证：单元向量/篡改测试或跨编译）
- [x] 5.3 四棵树新增 `core/beaconproto.go`（同 OS 两棵一致）：控制面信封/握手/发送/解析/错误分类（会话失效/transient）。（验证：同 OS 逐字节一致；跨编译）
- [x] 5.4 四棵树新增 `core/schedule.go`（同 OS 两棵一致）：统一主循环、jitter/backoff/kill date/working hours/proxy/timeout、0x002 基础 sleep、结果有界重试。（验证：同 OS 逐字节一致；跨编译）
- [x] 5.5 改四棵 `core/send.go`：保留 OS 差异与任务分发；控制面改调 beaconproto；Hostinfo 增加 `beacon_id`/`jitter_percent`/caps；修复 `Do` 失败 nil-deref、Cookie/响应越界、`user.Current`/`net.Dial` 判错。（验证：四棵树 `GOOS=... go build -mod=vendor ./...`）
- [x] 5.6 改四棵 `main.go`：只保留防沙箱/隐藏窗口，主循环调用 `core.MainLoop()`；ShellCode 变体保持原有沙箱差异。（验证：跨编译与 parity）
- [x] 5.7 改四棵 `core/fileopt.go` 及 fileworker WS dial：复用 profile 的 UA/headers/timeout/proxy；路径保持 `/api/v1 + RAPI[i]`；W=SW、L=SL 逐字节一致；`pty.go`/`proxy.go`/C stager 不动。（验证：parity 测试与数据面路径 grep）
- [x] 5.8 四棵树跨编译：`GOOS=linux|windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor ./...`。（验证：命令全部成功）

## 6. 服务端 v2 协议

- [x] 6.1 `httplisten/protocol.go`：按 profile.mount_prefix/method 挂载 5 条路由（index 4 不挂载）；prefix 规范化与去重；未匹配路由仍返回 safedog 页。（验证：httptest 路由表）
- [x] 6.2 新建 `httplisten/codec.go`：请求解析（id header、信封字段、编码、padding）、响应封装、状态码/响应头、未知会话/重放/时钟偏移分类；错误不泄露密钥。（验证：httptest 覆盖解析/编码/padding/状态码）
- [x] 6.3 新建 `httplisten/v2.go`：RSA 阶段 1（pending TTL/上限、HMAC proof）、Alive 阶段 2、GCM 密封收发、AAD 绑定、nonce 缓存。（验证：httptest 全流程）
- [x] 6.4 重写 `handlers.go`：Alive/TimeSync/RstTask/ProcessReport/FileDirReport 全部走 v2；强制 HostInfo.Id=beacon_id；upsert 保留备注并写 session_key/jitter_percent；心跳无任务用 status_ok+空密封响应。（验证：handlers_test 覆盖上线/取任务/结果/进程/目录）
- [x] 6.5 会话失效/连续失败返回 `status_invalid_session` + 重握手头；旧格式请求被明确拒绝（不解析 PHPSESSION）。（验证：httptest 负向用例）
- [x] 6.6 数据库写入路径：TaskLog/HostFileManager 使用 beacon_id；任务令牌 `(host_id,token)` 匹配不变。（验证：结果匹配测试）

## 7. HTTPS 与 pinning

- [x] 7.1 `internal/httpworker/server.go`：按 profile.tls 选择 `Run`/`RunTLS`；证书优先级 profile > pbrpc；启动计算 SPKI pin；显式 pin 不匹配时失败。（验证：server/profilekey 测试）
- [x] 7.2 `internal/httpworker/profilekey`（或等价包）：RSA 加载/生成、证书 pin 计算、pin 格式校验。（验证：单元测试）
- [x] 7.3 Beacon `profile.Client`：TLS pin、SNI、Host Header、YUN 例外（https 无 pin）。（验证：profilekey pin 正确/错误用例；四棵树跨编译）
- [x] 7.4 文档与启动日志：显示 scheme/mount prefix/TLS/pin（不显示私钥）。（验证：启动输出与 meta_json 对照）

## 8. Master 与前端只读展示

- [x] 8.1 `internal/master/api/host.go` workerList 透传 profile 摘要；探活刷新 meta_json；不回显 salt/RSA/密钥。（验证：host_test 断言语义与脱敏）
- [x] 8.2 `web-client/src/api/normalize.js` 映射 profile；节点详情 `views/worker/index.vue` 增加只读“后门通讯配置”区块（http 节点）。（验证：normalize 测试 + `npm run build`）
- [x] 8.3 主机列表/详情在线状态使用 worker 透传布尔值；保留旧 worker 回退逻辑。（验证：normalize/host 测试）
- [x] 8.4 前端不出现 profile 编辑入口；不展示 salt、RSA 文件、私钥。（验证：代码检索 + 构建）

## 9. 文档与端到端验证

- [x] 9.1 更新 `docs/deployment.md`：profile 字段表、RSA/salt/证书备份、破坏性升级步骤、旧主机行清理。（验证：与 schema/实现对照）
- [x] 9.2 更新 `CLAUDE.md`：配置段、控制面 v2 契约、四棵树新增文件、破化性说明。（验证：与实现对照）
- [x] 9.3 `go test ./...`、`cd web-client && npm test && npm run build`、`openspec validate --all` 全绿；`openspec validate add-http-beacon-profile --strict` 通过（全仓 `--strict` 仍有既有 add-proxy/beacon-protocol 长文本警告，非本变更引入）。
- [x] 9.4 手工 E2E（已完成：fileworker + http_bind_worker + master 启动、生成 Linux 载荷并上线、命令/结果、worker 重启后会话恢复并继续执行、0x002 刷新 sleep 与在线状态、TLS 监听 + SPKI pin 的新载荷上线并执行命令；kill date/working hours 由模板单元测试覆盖，未单独跑载荷；C stager 未生成）。
- [x] 9.5 旧 DB 启动：AutoMigrate 加列成功；旧主机行保留但离线；新载荷以 beacon_id 建新行；旧格式请求被拒绝。
