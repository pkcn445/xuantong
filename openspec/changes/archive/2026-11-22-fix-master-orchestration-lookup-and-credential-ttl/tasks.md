# Tasks

## 1. 任务日志脱敏（pkg/taskredact，master 与 http_bind_worker 共用）

- [x] 1.1 在 `pkg/taskredact/redact.go` 新增参数正文占位符的生成与解析（`bofParamMask` / `parseBOFParamMask`，文案沿用 `<已隐藏 N 字节>`），并让 `BOFParamBytes` 优先解析占位符再回落 base64 解码 —— 验证：新增单测 `TestBOFParamBytesReadsPlaceholder` 通过，`go test ./pkg/taskredact/...` 全绿
- [x] 1.2 让 `StripCredentials` 对 `0xA8` 走专用路径：落库副本掩掉凭据段与参数正文，参数正文只留字节数占位；其余任务类型的段位口径不变 —— 验证：新增单测 `TestStripCredentialsRemovesBOFParamBody` 通过，且输出不含原 base64 片段
- [x] 1.3 让 `ForDisplay` 的 `0xA5`/`0xA6`/`0xA8`/`0xB3`/`0xB5` 分支在段数与预期不符时不再回显原文，改为固定文案（fail-closed） —— 验证：新增单测 `TestForDisplayMalformedDoesNotEchoRaw` 通过，结果不含原文里的凭据串
- [x] 1.4 确认脱敏幂等：`ForDisplay(StripCredentials(x)) == ForDisplay(x)`，且占位符里的字节数可被回读 —— 验证：既有 `TestStripThenDisplayMatchesDirectDisplay` 仍通过，新增 `TestStripThenDisplayKeepsBOFByteCount` 通过
- [x] 1.5 更新 `pkg/taskredact/redact_test.go` 中 `0xA8` 的既有期望值（落库副本从原文参数改为字节数占位） —— 验证：`go test ./pkg/taskredact/...` 全绿
- [x] 1.6 更新监听器侧落库断言 `internal/httpworker/rpcserver/taskcontent_test.go`（落库内容改为含占位符），并保留「队列里仍是原文」这条断言 —— 验证：`go test ./internal/httpworker/rpcserver/...` 全绿

## 2. 主机归属解析（internal/master/registry 及其调用点）

- [x] 2.1 在 `internal/master/registry/registry.go` 把 `Locate` 改签名为 `Locate(ctx context.Context, hostID string)`：缓存未命中时**并发**探测全部监听器节点，每节点独立超时（`locateNodeTimeout` 5s → 2s）且以调用方 ctx 为父 ctx —— 验证：新增 `TestLocateConcurrentlyProbesAllNodes` 通过，断言解析耗时不随不可达节点数量线性增长
- [x] 2.2 新增哨兵错误 `ErrNodesUnreachable`，并按「有节点应答过 / 一台都没应答」区分「节点不可达」与「主机不在任何节点」；父 ctx 已取消时直接返回 `ctx.Err()` —— 验证：新增 `TestLocateAllNodesUnreachable` 与 `TestLocateNodeAnswersNotFound` 通过，两个错误可被 `errors.Is` 区分
- [x] 2.3 更新 `Locate` 的 4 处调用点传入 ctx：`internal/master/api/handler.go` 的 `callHost`、`host.go` 的 `HostByID`（先建 ctx 再解析）、`proxy.go` 的 `ProxyForwardCreate`、`inject.go` 的 `generateInjectPayload` —— 验证：`go build ./...` 通过，`go vet ./...` 无告警
- [x] 2.4 在 `internal/master/api/handler.go` 的 `callHost` 实现自愈：节点以 `codes.NotFound` 应答（明确表示不持有该主机）时清除归属映射、重新解析并重试一次 —— 验证：新增 `TestCallHostRetriesAfterNotFound` 通过
- [x] 2.5 更新 `internal/master/registry` 既有测试中 3 处 `Locate` 调用并补齐新错误语义断言 —— 验证：`go test ./internal/master/registry/...` 全绿，既有「扫描把不可达节点标为离线」用例仍通过

## 3. 文件直传凭据的有效期与铸发顺序（internal/master/api）

- [x] 3.1 在 `internal/master/api/dataplane.go` 新增 `checkFileTaskHost`：一次取回主机信息并校验「主机在线 + 主机支持凭据握手 + 所选文件节点支持凭据握手」，返回主机信息供有效期计算；同时把 `credentialTTL` 从 `inject.go` 迁到该文件 —— 验证：`go build ./...` 通过
- [x] 3.2 改造 `internal/master/api/file.go` 的 `UpFileToHost`（0xA5）：改为「先校验主机 → 再铸发凭据 → 再下发」，并按目标主机心跳间隔与文件节点约定凭据有效期 —— 验证：新增 `TestUpFileToHostGrantsTTLByHeartbeat` 通过（心跳 600 秒 ⇒ 有效期 1800 秒），新增 `TestUpFileToHostDoesNotGrantWhenHostOffline` 通过（主机离线时文件节点未收到任何授权调用）
- [x] 3.3 改造 `internal/master/api/file.go` 的 `DownFileOnHost`（0xA6）为同一顺序与同一有效期口径 —— 验证：新增 `TestDownFileOnHostDoesNotGrantWhenHostOffline` 通过
- [x] 3.4 删除 `ensureFileCredHandshake`；注入链路改用 `checkProcHost` 已取回的主机信息判定能力，插件链路沿用其既有的能力校验 —— 验证：`go build ./...` 通过，`go test ./internal/master/api/...` 全绿

## 4. 集成验证

- [x] 4.1 后端全量门禁：`go build ./... && go vet ./... && go test ./...` —— 验证：构建通过；`go vet` 仅剩 `pkg/bof` 的 unsafe.Pointer 告警（本次未触碰的既有告警）；`go test ./...` 除 `internal/master/deploy` 的两个 SSH 上传用例外全绿（该失败在干净 HEAD 上同样存在，已用临时 worktree 核对）
- [x] 4.2 前端质量门禁：`cd web-client && npm run lint && npm run test` —— 验证：lint 无输出（干净），Vitest 17 个文件 100 个用例全过
- [x] 4.3 规格校验：`openspec validate --all` —— 验证：33 passed, 0 failed；本变更三份 delta 的需求描述均未触发 500 字告警
- [x] 4.4 实机冒烟（本机 `/tmp/xt-run` 六节点）：跑一次 0xA5 投递与一次 0xA8 BOF 加载 —— 验证：① 0xA5 投递成功，文件落地被控端 `/tmp/smoke.txt`，任务回报「上传成功！」；② 0xA8 的 ELF 插件加载成功，任务日志内容为 `192.168.124.19:27003|***|elf||-c hello`（凭据打码、参数保留），目标回报「hello-plugin: 输出正常」；③ 0xA8 的 BOF 任务在监听器 `c2_task_log` 落库副本为 `192.168.124.19:27003|***|bof|go|<已隐藏 47 字节>`（无 base64 正文），master 展示同一份脱敏内容、摘要仍为「插件（bof/go） 参数 47 字节」，beacon 收到队列原文并回报「当前平台不支持 BOF 插件（仅支持 Windows x64）」；④ 监听器在线时不存在的主机返回 400「主机不存在或已离线」、监听器停机时同一请求返回 500「查询主机信息错误」且台账标记离线并带传输错误原因
- [x] 4.5 Windows 后端补验项登记：BOF 加载与 0xA5 投递在 Windows 后端上的实机验证 —— 验证：已在 Linux 测试机 `192.168.178.155` + Windows 11 实机 `DESKTOP-1AM242Q` 上完成，结果见 §5 与 `docs/verification-2026-11-22-master-orchestration-lookup-and-credential-ttl.md`

## 5. Windows 实机补验（2026-11-22，Linux 测试机 + Windows 11 被控端）

- [x] 5.1 平台部署：按 HEAD 重建 master 与五类 worker 并重启，`beacons/http` 模板树同步 HEAD；Windows 后门由监听器现场编译投放 —— 验证：节点探活 `listener features=builder_v1`、`file features=cred_handshake_v1`，Windows 主机 `6fdae084…` 在线（`caps` 含 `file_cred_v1`）
- [x] 5.2 Windows BOF 加载（worker-sdk delta）：`xtbofprobe` 插件（`args` 一个 `Z` 类型 token）用 `Compress-Archive` 打包后加载 —— 验证：`task_content=192.168.178.155:27003|***|bof|go|<已隐藏 38 字节>`（节点库同值）；BOF 回报 `args_len=38`、打印完整 token，证明入队参数包逐字节完整
- [x] 5.3 Windows 0xA6 回归：`downfileonhost` 回传临时文件 —— 验证：任务回报「下载成功！」，文件节点 `data/sync` 落盘对象 sha256 与源文件一致
- [x] 5.4 Windows 0xA5 投递（file-transfer delta）：心跳调到 900 秒后投递，凭据有效期按 `credentialTTL(900)=2700` 秒铸发 —— 验证：授权后 1005 秒（超过旧实现 600 秒默认有效期）目标在 900 秒心跳唤醒后完成数据面握手并回报「上传成功！」，落地文件 sha256 与源文件一致
- [x] 5.5 多监听器归属解析：台账保留活监听器、连接被拒的 SDK 示例节点与「accept 但不回包」的黑洞夹具（黑洞排扫描顺序最前），master 重启后冷解析在线主机 —— 验证：冷解析 `14ms`（缓存后 `6ms`），主机不存在返回 400「主机不存在或已离线」（`2.01s`），全部监听器停机返回 500「查询主机信息错误」（`2.01s`），活节点在 `NOT_FOUND` 应答后仍保持在线
- [x] 5.6 实机发现并修复：Windows 目录「只读」属性被 POSIX 写位预检误判为不可写，导致 0xA5 投递到 Desktop/Documents 直接失败 —— 验证：两棵 Windows 模板树新增 `targetDirWritable` 与只读属性用例，修复后同目录投递成功
- [x] 5.7 实机发现并修复：0x002 调大心跳后内存会话仍按旧 sleep 计算存活期，主机在两次心跳之间被判离线（后续任务连下发入口都过不去）—— 验证：`SetSessionSleep` 在 `RstTask` 中生效，监听器重部署后调 900 秒心跳，T+150s / T+210s 主机仍在线（旧实现约 120 秒即离线）

## Workflow follow-up

- 评审通过后按 `/opsx:apply` 实施；实施完成后按 `/opsx:archive` 归档，把三份 delta 合并回 `openspec/specs/`。
- 归档摘要需说明：归属解析不再随节点数线性变慢且区分节点不可达；投递/回传凭据有效期跟随心跳间隔；任务日志落库副本不再保留参数正文、展示脱敏 fail-closed。

## 补验结论（原「待补验」三项均已覆盖）

- Windows x64 BOF：入队原文完整（参数正文可正常打包执行），落库副本与控制台展示只有字节数占位 —— 见 §5.2。
- Windows x64 0xA5：心跳 900 秒下凭据按心跳间隔放大后在取件窗口内完成握手 —— 见 §5.4。
- 多监听器归属解析：活节点 + 连接被拒节点 + 黑洞节点并发探测，冷解析耗时 14ms、错误语义可区分、业务应答不污染离线状态 —— 见 §5.5。
