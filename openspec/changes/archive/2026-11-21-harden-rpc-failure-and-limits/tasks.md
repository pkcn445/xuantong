# Tasks

> 编号沿用审查报告里的缺陷号（P0-1 / P1-2a / P1-2b / P1-3 … / P2-x / P3-x），便于对照。
> 每项任务后跟一句验证方式。任务粒度控制在单个文件或单个函数。

## 1. SDK 共享底座

- [x] 1.1 `sdk/rpc/auth.go` `Dial()`：加 `grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(MaxMessageSize))`，客户端收包上限从 gRPC 默认的 4 MiB 提到与服务端一致的 16 MiB（**P1-2a**）（验证：`sdk/rpc/dial_test.go` 的 `TestDialClientRecvLimitMatchesServer` 用 6.5 MB 应答断言客户端能收下；探针实测修正前报 `ResourceExhausted: received message larger than max (6510000 vs. 4194304)`）
- [x] 1.2 `sdk/internal/node/node.go` `Serve()`：`GracefulStop()` 改为「限时等待 → 超时后 `Stop()`」，避免在途流式 RPC 挂住导致第三方节点关不掉（**P2-13**）（验证：`sdk/internal/node/serve_test.go` 的 `TestStopGracefullyNotBlockedByHangingStream` 断言挂住的流不会拖死停止流程）
- [x] 1.3 主仓根执行 `go mod vendor`，把 `sdk/` 的改动同步到 `vendor/xuantong/sdk/`（验证：`git status` 显示 `vendor/xuantong/sdk/rpc/auth.go` 已同步；`grep -n "MaxCallRecvMsgSize" vendor/xuantong/sdk/rpc/auth.go` 命中）

## 2. master 编排层

- [x] 2.1 `internal/master/registry/registry.go`：把 `isNodeAnswer` 白名单**反转为** `isNodeFault` 显式枚举（只 `Unavailable`/`DeadlineExceeded`/`Canceled`/`Unauthenticated`/`Unknown` 算通信失败），`recordCall` 按它分流（**P1-2b**）（验证：`internal/master/registry/failure_class_test.go` 的 `TestCallFailureClassification` 逐个状态码断言）
- [x] 2.2 `internal/master/registry/registry.go` `Locate()`：逐节点独立超时（`locateNodeTimeout`，5 秒），不再让一段 deadline 覆盖全部监听器节点扫描（**P2-1**）（验证：`TestLocateScanUsesPerNodeTimeout` 用假黑洞节点断言后续节点仍被问到、整体耗时不被吃光）
- [x] 2.3 `internal/master/api/builder.go` `BuilderGenerate`：`GeneratePayload` 的 `CallListener` 改 `CallListenerOptional`（**P2-14**）（验证：随 2.1 的分类反转一并生效——`UNIMPLEMENTED` 落在「已应答」侧）
- [x] 2.4 `internal/master/api/filemgr.go` `FileGrant`：PUSH 方向不再把请求里的 `id` 透传成 `ObjectKey`（纵深防御，真正生效点在 fileworker 侧）（**P1-5**）（验证：`internal/master/api/filemgr_push_test.go` 的 `TestFileGrantPushIgnoresCallerObjectKey`）

## 3. fileworker

- [x] 3.1 `internal/fileworker/rpcserver/server.go` `GrantOperatorAccess`：PUSH 分支**忽略** `req.ObjectKey`，一律 `util.CreateUUID()` 服务端生成（**P1-5**）（验证：`internal/fileworker/rpcserver/hardening_test.go` 的 `TestGrantOperatorAccessPushIgnoresCallerKey`）
- [x] 3.2 `internal/fileworker/api/object.go` `ObjectPost`：收尾按本次上传已写入的最大结束偏移 `Truncate`（写句柄无 `O_TRUNC`，短内容覆盖长内容会留旧尾巴）（**P1-5**）（验证：`internal/fileworker/api/object_test.go` 的 `TestObjectPostTruncatesOverwrittenObject`：先写 4096 字节再写 5 字节，断言对象长度为 5）
- [x] 3.3 `internal/fileworker/api/object.go` `ObjectPost`：`index` 设硬上限（`maxUploadChunks` = 1024），杜绝 `index=1e9` 写出 1 TiB 稀疏文件（**P2-7**）（验证：`TestObjectPostRejectsOversizedIndex`）
- [x] 3.4 `internal/fileworker/server.go` 操作员面：挂 `pkg/httplimit` 的请求体上限（`api.MaxUploadBytes` = 64 MiB，参照 curl 面 `httplimit.MaxBytes` 的用法）（**P2-7**）（验证：随 `httplimit` 包的既有用例覆盖；控制台侧的上传体积超限时返回 413）
- [x] 3.5 `internal/fileworker/rpcserver/server.go` `RegisterFileMeta`：TROJAN 分支与 FILE 分支对齐，先 `Storage.Stat` 校验对象存在，杜绝「幽灵产物」（**P2-11**）（验证：`TestRegisterFileMetaTrojanRequiresObject`）
- [x] 3.6 `internal/fileworker/rpcserver/server.go` `PutObject`：① 读到 `chunk.Last` 即收尾（proto 字段 5 从未被读取）；② 中途失败删除半截对象，不留「Stat 得到存在」的残缺文件（**P2-12**）（验证：`TestPutObjectStopsOnLastFlag`）
- [x] 3.7 `internal/fileworker/transfer/transfer.go`：新增 `PeekOperator`（校验 `Class == ClassOperator`），操作员面改用它——curl 凭据与产物推送凭据的方向同样是 PUSH，只比对方向会让它们被操作员面接受（**P2-10**）（验证：`TestOperatorPlaneRejectsNonOperatorCredentials`；`Peek` 保留为通用只读查询，既有单测不受影响）
- [x] 3.8 `internal/fileworker/beaconapi/handshake.go` `sessionRegistry.put`：1024 条时整体清空 → 改为先逐条淘汰过期会话、再按到期时间淘汰最旧的（**P2-6**）（验证：`internal/fileworker/beaconapi/session_test.go` 的两个用例）
- [x] 3.9 `internal/fileworker/transfer/transfer.go` `mint()`：凭据与其语义字段（Direction/Bucket/ObjectKey）改为**同一把锁**内置入（`mint` 收一个 fill 回调），消除两次加锁之间被 `Claim`/`Peek` 读到的半初始化窗口（**P3**）（验证：`internal/fileworker/transfer` 既有单测全绿；`Claim` 的方向校验不再可能读到零值方向）

## 4. http_bind_worker

- [x] 4.1 `internal/httpworker/rpcserver/server.go` `SendCommand`：**先落库成功再 `Queue`**（落库失败时任务照样被后门取走执行，操作员却看到「下达失败」、结果无处回写）（**P1-3**）（验证：`internal/httpworker/rpcserver/hardening_test.go` 的 `TestSendCommandDoesNotQueueWhenLogWriteFails`）
- [x] 4.2 `internal/httpworker/rpcserver/payload.go` `GeneratePayload`：`s.buildMu.Lock()` 改 `defer` 释放，`restore()` / `restoreControl()` 也用 defer 组合（一次 panic 永久锁死该节点的生成能力，且 builder 状态停在失败请求的目标值上）（**P1-4**）（验证：`TestGeneratePayloadSurvivesPanickingGenerator`）
- [x] 4.3 `internal/httpworker/rpcserver/payload.go`：`target.meta.Routes[routes.IdxHTTPPush]` 裸下标 → 编译前校验数据面路由条数（不足即返回可读错误）（**P1-4 的伴随修复**）（验证：`TestGeneratePayloadRejectsShortDataPlaneRoutes`）
- [x] 4.4 `internal/httpworker/hostmgr/manager.go` `Queue`：单主机任务队列加条数与字节上限（内置常量 `MaxHostQueueTasks`=512 / `MaxHostQueueBytes`=16 MiB），超限时返回错误且不入队（**P2-2**）（验证：`internal/httpworker/hostmgr/queue_test.go` 与 `TestSendCommandRejectsWhenQueueFull`）
- [x] 4.5 `internal/httpworker/hostmgr/manager.go` `SessionKey`：修复恢复竞态——恢复后以**内存会话**的密钥为准，而不是无条件返回 DB 里的旧密钥（**P2-4**）（验证：`TestSessionKeyPrefersLiveSessionOverStaleRecovery`）

## 5. pty / nc / proxy worker

- [x] 5.1 `internal/ptyworker/pty/pty.go` `serveTrojan`：解密判据从 `crypto.AESDecrypt`（`""` 既是失败也是合法空明文）改 `crypto.AESDecryptSafe`，用 `ok` 判失败、`plain == ""` 判合法空明文（**P1-7 服务端半边**）（验证：`internal/ptyworker/pty/frame_test.go` 的 `TestEmptyFrameDoesNotKillSession`）
- [x] 5.2 `internal/ptyworker/pty/pty.go` `serveClient`：转发前丢弃零长度文本帧（空帧经加密是合法密文，会让后端判定成立并杀掉子进程、销毁整条会话）（**P1-7**）（验证：`TestEmptyFrameDoesNotKillSession`）
- [x] 5.3 `internal/ptyworker/pty/pty.go`：去掉硬编码的 `"exit"` 魔术字符串——它劫持终端输入通道，粘贴 `exit` 即杀会话；前端全仓没有主动发它的地方，`NcTerminalDialog.vue` 也明确说 nc 侧不解释该字符串（**P2-3**）（验证：`TestExitTextIsNotIntercepted`）
- [x] 5.4 四棵模板树 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Windows,ShellCode/Linux}/core/pty.go`：终端帧解密判据同步改 `tools.AESDecryptSafe`（`ok` 判失败），合法空明文不再触发 `stop()` 杀进程（**P1-7 模板半边**）。**不改 `tools/aestools.go`**——`cipher_parity_test.go` 守护它与 `pkg/crypto` 逐字节一致，所用 helper 已存在（验证：Linux 两棵 `go build -mod=vendor ./...` 通过；Windows 两棵 `GOOS=windows GOARCH=amd64 go build -mod=vendor ./...` 通过；`go test ./internal/httpworker/builder/ -run "Cipher|BeaconParity" 全绿`）
- [x] 5.6 `internal/ncworker/hub/hub.go` + `pkg/model/nc_host.go`：离线主机历史保留上限（内置常量 `maxOfflineHistory` = 2000），超限时淘汰最早上线且已离线的记录；在线记录不淘汰（**P2-8**，按第 0 组的 `nc-listener` delta 落地）（验证：`pkg/model/nc_host_test.go` 的 `TestTrimOfflineHistory`）
- [x] 5.7 `internal/proxyworker/forward/manager.go` `Create`：幂等分支排除 `bind_error`（此前只排除 `closed`；`bind_error` 转发重试创建会返回「成功」+ accessKey，但监听器根本没起来，控制台却显示一切正常）（**P1-6**）（验证：`internal/proxyworker/forward/binderror_test.go` 的 `TestCreateIdempotentRejectsBindError`）
- [x] 5.8 `internal/ncworker/hub/hub.go` + `hub_test.go`：让 `ncworker/hub` 包能在 `-race` 下当门禁——`fakeListener` 的 `calls` 加锁读取；`Manager.Close()` 停止接受新连接（`closed` 标志，与 `connWG.Add` 同一把锁）并等待在途连接读循环收尾，避免读循环在用例换库之后才写库（验证：`go test -race -count=3 ./internal/ncworker/hub/` 无 `DATA RACE`；原先该包在 `-race` 下必失败）

## 6. 共享底座与浏览器直传

- [x] 6.1 `pkg/controlgin/controlgin.go`：CORS 预检的 `Access-Control-Allow-Headers` 补 `X-VB-Cred`（另补 `X-VB-Curl-Key`、`X-VB-Session`）——此前不含这些头，浏览器按 Fetch 规范直接拒绝，控制台的文件上传/下载**在浏览器里根本发不出去**（**P0-1**）（验证：`pkg/controlgin/cors_test.go` 的 `TestCORSPreflightAllowsCredentialHeaders`；修复前探针实测 `allow-headers="Content-Type, Authorization"`）

## 7. 文档与规范回写

- [x] 7.1 `docs/rpc-spec.md`：§5.2 临时上传凭证长度「16 位」→ 32 位十六进制（16 字节）（代码是 `transfer.CredentialBytes = 16` → 32 个 hex 字符，proto 注释是对的）（验证：`grep -n "16 位凭证" docs/rpc-spec.md` 不再命中）
- [x] 7.2 `docs/rpc-spec.md`：§6 补「节点已应答 vs 通信失败」的判定口径与客户端收包上限；§5 补操作员直传面的体积/分片序号上限、服务端生成对象 key 与 CORS 预检要求；§3.3 补终端面的空明文与「终端输入」语义；§3.4 补 nc 离线历史保留上限（验证：`grep -n "节点已应答" docs/rpc-spec.md` 命中）
- [x] 7.3 `CLAUDE.md`：curl 临时上传凭证长度；其余与本次修复相关的表述同步（验证：`grep -n "16 位一次性" CLAUDE.md` 不再命中）
- [x] 7.4 `openspec/config.yaml` 的 `context` 段：清理过时陈述（`rpc_token`、各 worker 的 `keys.key`、"master gRPC :7900"、"worker gRPC 服务端双令牌"、"0xB3 第 2 段 16 位会话密钥"、"文件直传 token 放帧内独立 Token 字段"、"数据帧密钥 = SHA-256(keys.key+…)"、Go 1.20 / Gin 1.10 / GORM 1.25、`file/v2`）。**只删过时陈述与修正版本号，不塞临时内容**（验证：`grep -n "rpc_token\|双令牌\|file/v2" openspec/config.yaml` 不再命中）
- [x] 7.5 交付说明写明：**后端侧 `core/pty.go` 行为变更需重新编译并重新部署载荷才生效**，存量载荷仍按旧逻辑运行

## 8. 验证

- [x] 8.1 `go build ./...` 与 `cd sdk && go build ./... && go test ./...` 全绿（验证：两条命令退出码为 0）
- [x] 8.2 `go test ./internal/... ./pkg/...` 全绿（验证：除 `internal/master/deploy` 的两个既有用例外全绿；该两例在**基线 HEAD 上同样失败**——假 SSH 服务端的既有 flaky，用 `git worktree` 对比确认与本次改动无关）
- [x] 8.3 `go test -race -count=2` 覆盖 ncworker / ptyworker / fileworker / httpworker / proxyworker，无竞态报告（验证：全部 `ok`，无 `DATA RACE`）
- [x] 8.4 四棵模板树各自可编译（验证：Linux 两棵本机编译、Windows 两棵交叉编译，退出码均为 0）
- [x] 8.5 `openspec validate --all` 通过（验证：33 passed, 0 failed）
- [ ] 8.6 浏览器侧真机验证：真机 master + Vite dev，文件管理页走一次上传与一次下载，确认 `X-VB-Cred` 的跨源预检通过（这是 P0-1 唯一的真实检验方式——e2e 用 `page.route` 拦截 `/api/v1/**`，碰不到文件节点）（验证：浏览器 Network 面板里预检响应含 `x-vb-cred`，上传下载均成功）——**待用户在本机环境完成**

## 9. 实施中修正的两处审查结论

- [x] 9.1 **P2-5（nc 升级失败路径的租约清理）复核后判定不成立，不改代码**：`s.pending` 被改掉的每条路径（`finish` / `janitor` / `CreateOperatorSession` 的就地回收 / `ReleaseOperatorSession`）都**同时**把租约从 `m.leases` 删掉，因此 `s.pending != l` 时租约已不在表里，不存在「`used=true` 的孤儿租约占住主机到 TTL 结束」的状态。原改动已撤回。
- [x] 9.2 **P2-9（proxy 幂等键复用）本次不做**：`checkPort` 的错误信息已带上占用该端口的 `forward_id`，且 `proxy-forward` 能力本就要求「清理失败时错误信息 MUST 包含遗留的 forward_id」——现状已满足契约；真要让 master 复用 ID 属流程变更，需单开提案。
