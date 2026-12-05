# Tasks

> 实施顺序按依赖排：共享原语 → 后端节点 → 监听器/master → 协议与文档 → 集成验收。
> 每组自带测试与文档，不把测试集中到最后（早期组的缺陷会在后期组集中爆发）。
>
> 状态：**全部已实施并完成 Windows 实机验收**（2026-11-16，平台部署在
> 192.168.178.155 虚拟机，被控端为本机 Windows 11 amd64）。验收证据见
> `docs/verification-2026-11-16-data-plane-session-key.md`。

## 1. 共享原语与配置

- [x] 1.1 新建 `pkg/beacondp` 包，实现 `DeriveSessionKey(secret []byte, beaconID string) []byte`（`HMAC-SHA256(secret, "vb2-dp|"+beaconID)[:16]`）与十六进制编解码辅助函数，并写单元测试：同一 `(secret, beaconID)` 派生结果恒定、不同 `beaconID` 结果相异、结果长度恒为 16 字节、空 `secret` 或空 `beaconID` 返回错误。验证：`go test ./pkg/beacondp/... -count=1` 通过。**注意不要把该函数加进 `pkg/crypto`**——`pkg/crypto` 与四棵模板树的 `tools/aestools.go` 有逐字节一致性守护，加函数会连带触发模板树改动。
- [x] 1.2 在 `master.json` / `fileworker.json` / `ptyworker.json` 的 `keys` 段新增 `dp_secret`（32 字节随机，十六进制），并给出生成与校验：worker 首启自动生成时写随机值；master 侧 `--init` 生成随机值。**不提供跨进程自动同步**（对齐 `rpc_token` 的既有做法：由部署注入）。验证：三份配置首启后 `keys.dp_secret` 非空且长度合法，`go test ./internal/{master,fileworker,ptyworker}/... -count=1` 通过。
- [x] 1.3 在 `fileworker.json` / `ptyworker.json` 新增 `crypto.require_session_key`（布尔，缺省 false），配置读写与校验走既有 `localcfg` 模式。验证：缺省生成的配置里该字段为 false；置为 true 后进程正常启动。
- [x] 1.4 新增 `util.RandomHex`（32 字节随机 → 64 位十六进制）供三进程生成部署秘密；`master.json` 的 `dp_secret` 缺失时 master 不下发 0xB6（回落共享密钥通道），非法时启动报错。

## 2. 后门侧（四棵模板树）

> 四棵树必须保持跨树逐字节一致（Linux ≡ ShellCode/Linux、Windows ≡ ShellCode/Windows），由既有 parity 测试守护；每改一处必跑 `go test ./internal/httpworker/builder/... -count=1`。

- [x] 2.1 四棵树新增「数据面会话密钥」的进程内状态：接收 0xB6 时保存十六进制文本并解码为 16 字节密钥，提供 `dataPlaneKey()` 取用接口（未持有时返回空表示走存量共享密钥）。同时提供「回落」指令：收到回落内容时清空已持有的密钥。验证：`core/datakey_test.go` 覆盖「持有→取用」「清空→取空」「内容非法→不覆盖原值」。
- [x] 2.2 四棵树 `core/send.go` 增加 **0xB6** 分发：**同步**处理（不进 `runTask` 的 goroutine），解析单段十六进制内容，成功则保存密钥并 `TaskRetInfo` 回执，失败则回报含可读原因的结果；不认识 0xB6 的存量行为保持既有默认分支「不支持该功能」。保存成功后主动补一次 `SendAlive()`，让 `dp_key_ready` 立即上报（心跳不带主机信息）。验证：`TestDataPlaneKeyTemplatesStayInSync` 断言同步路径与 caps；Windows 实机 0xB6 回执 + 就绪状态翻转已验。
- [x] 2.3 四棵树的数据面拨号（`core/fileopt.go` 的 WS 与 HTTP 两条路径、`core/plugin.go` 的插件取件、`core/pty.go` 的终端连接）统一带上两个请求头：`X-VB-Beacon-Id: <当前 beacon_id>` 恒带；持有会话密钥时额外带 `X-VB-DP-Key: 1`。**头名固定为常量**，不取 profile 的可配置身份头（文件/终端节点是独立进程，不持有监听器 profile）。验证：tcpdump 实测抓到 `X-Vb-Beacon-Id` / `X-Vb-Dp-Key: 1`（Go 规范头名大小写）；parity 测试通过。
- [x] 2.4 四棵树的数据面加解密改为**按持有状态选密钥**：持有会话密钥时用会话密钥，否则用 `config.KEY`；密文格式逻辑（`X-VB-Cipher` 协商、随机 IV、`CipherState`）**一字不改**。验证：实机文件投递/回传成功（节点独立按主机标识派生同一把密钥）；`go test ./internal/httpworker/builder/... -count=1` 通过。
- [x] 2.5 四棵树的主机信息上报增加「数据面密钥是否就绪」字段（持有密钥时为 true，进程重启后回到 false），并把能力项 `dp_key_v1` 加进 `caps`。验证：`dp_key_ready` 在实机 false→true 翻转；`caps` 含 `dp_key_v1`。
- [x] 2.6 四棵树 `core/pty.go` 的终端链路按 0xB3 第 2 段会话密钥的**长度**选密钥：32 个十六进制字符 → 解码后作为会话密钥；16 个字符 → 沿用 `config.KEY`；其它长度 → 回报参数错误并终止会话；解密失败不把字节投递给被控端。验证：实机 0xB3 第 2 段为 32 位十六进制、终端命令回显成功；两棵 Windows 树 `pty.go` 逐字节一致。
- [x] 2.7 C stager 源码树（`ShellCode/C`）确认不涉及任何 AES 调用，**明确不改**，并在 `docs/rpc-spec.md` 的数据面密钥小节注明该链路不纳入。验证：`grep -i 'aes\|encrypt' ShellCode/C/shellcode.c` 无命中。

## 3. 文件节点侧（fileworker）

- [x] 3.1 `internal/fileworker/beaconapi` 的数据面入口（WS 拉取/推送、HTTP 拉取/推送）统一解析两个请求头并按 design D4 的三行规则选密钥：声明且可解析 → 用会话密钥；声明但不可解析 → **拒绝并回报可读原因**（原因中不得含密钥材料或主机标识）；未声明 → 用部署级通讯密钥。密钥由 `X-VB-Beacon-Id` 经 `pkg/beacondp` 现算，节点**不存任何 per-host 状态**。验证：`TestDataPlaneKeySelection` / `TestWSDPSessionKey` / `TestWSDPSessionKeyRejected` 覆盖各分支。
- [x] 3.2 实现 `require_session_key` 开关：开启时未声明会话密钥的请求一律拒绝并回报可读原因；关闭时保持存量行为。验证：实机开启后旧格式请求回 HTTP 400「节点要求数据面会话密钥，但请求未声明密钥来源」，关闭后旧格式请求恢复成功；单测覆盖两态。
- [x] 3.3 文件节点应答时回带 `X-VB-DP-Key: 1`（仅当本次确实用了会话密钥），作为「服务端确实按会话密钥解的密」的可观测凭据。验证：tcpdump 抓到文件节点 `101 Switching Protocols` 响应头带 `X-Vb-Dp-Key: 1`。
- [x] 3.4 文件节点在 `GetStatus` 的 `meta_json.features` 声明 `dp_key_v1`（`pkg/workersdk/capability.go` 的内置能力清单），旧节点不带该标识。验证：`go test ./pkg/workersdk/... ./internal/fileworker/... -count=1` 通过；实机节点探活后台账 features 含 `dp_key_v1`。

## 4. 终端节点侧（ptyworker）

- [x] 4.1 `CreateSessionReq` 增加 `data_key_mode`（additive 字段）：`session` 模式铸发 32 位十六进制的后门侧密钥，缺省/`shared` 模式铸发 16 字符密钥；**模式由节点侧决定并自描述**（长度即模式），保证后端永远镜像服务端。验证：`TestCreateSessionKeyMode` 覆盖两种模式与不同会话互不相同。
- [x] 4.2 `serveTrojan` 的后门侧帧加解密按会话模式选密钥（会话密钥或 `m.commKey`）；浏览器侧行为**完全不变**（明文输入、二进制明文输出）。解密失败 MUST NOT 把字节当作终端输入投递给被控端。验证：`TestCreateSessionKeyMode` + 实机终端命令 `whoami` 回显 `desktop-1am242q\15277`。
- [x] 4.3 终端节点在 `GetStatus` 的 `meta_json.features` 声明 `dp_key_v1`。验证：`go test ./pkg/workersdk/... ./internal/ptyworker/... -count=1` 通过；实机台账 features 含 `dp_key_v1`。

## 5. 监听器与 master

- [x] 5.1 http_bind_worker：`c2_hostinfo` 增加「数据面密钥就绪」列，上线/心跳上报时落库；`HostInfoMsg` 增加 additive 字段并在 `GetHostInfo` / `ListHostsPaged` 透出（旧后门无该字段时返回 false）。验证：`TestToProtoDpKeyReady`；实机主机详情 `dp_key_ready` 翻转。
- [x] 5.2 master：编排 0xA5 / 0xA6 / 0xA8 / 0xA3 / 0xB4 前，检查目标主机的 `caps` 是否含 `dp_key_v1`、目标文件节点是否声明 `dp_key_v1`、主机是否已就绪；三者满足且未就绪时，**先下发 0xB6 再下发数据面任务**（依赖任务队列保序，不等待回执）。老主机（caps 无 `dp_key_v1`）直接走存量路径，**不额外下发 0xB6**。验证：`TestEnsureDataPlaneKeyRules` / `TestInjectSendsDataPlaneKeyBeforeTask`；实机 0xB6 先于 0xA5、且内容与 HMAC 派生一致。
- [x] 5.3 master：收到「不支持该功能」的 0xB6 回执时，把该主机标记为不具备会话密钥能力并回落共享密钥通道，**不得因此拒绝其数据面任务**；该回执在任务日志中如实呈现。验证：单测覆盖回落路径仍能编排数据面任务；已就绪主机不再重复下发（实机 4 秒窗口内 0 条新 0xB6）。
- [x] 5.4 master：编排 0xB3 超级终端时，按目标主机的 `caps` 与目标 pty 节点的能力声明决定 `data_key_mode`（会话密钥模式 / 存量共享密钥模式），并在 `CreateSession` 请求中携带。验证：实机 0xB3 第 2 段为 32 位十六进制（会话密钥模式）。
- [x] 5.5 master：为 0xB6 的任务内容提供可读的任务摘要（不包含密钥本体——摘要只写「设置数据面密钥」），并确保任务日志接口的 `task_content` 也脱敏。验证：`TestTaskSummaryRedactsSecrets` / `TestRedactTaskContentHidesDataPlaneKey`；实机接口回显「设置数据面密钥（内容已隐藏）」。
- [x] 5.6 master 节点列表为 file/pty 节点透出 `features`（`dp_key_v1` 可观测），供控制台与 MCP 判定节点能力。

## 6. 协议与文档

- [x] 6.1 `pkg/proto/httpworker.proto` 增加 `HostInfoMsg.dp_key_ready`（字段 19，additive）；`pkg/proto/ptyworker.proto` 增加 `CreateSessionReq.data_key_mode`（字段 5，additive）；用 `protogen.sh` 重新生成两个 `.pb.go`（protoc 3.21.12 + protoc-gen-go v1.34.2）。验证：`go build ./...` 通过且旧字段编号未变。
- [x] 6.2 `docs/rpc-spec.md` 新增「数据面会话密钥」小节（§4.7）：派生规则与域分隔串、0xB6 任务内容格式、两个请求头的名字与含义、节点侧三行选钥规则与拒绝语义、`require_session_key` 开关、终端会话密钥的长度编码模式、`dp_secret` 的三进程一致约定；任务类型表新增 0xB6 一行。验证：文档中的每个头名/任务类型/字段名与代码实现逐字一致。
- [x] 6.3 `CLAUDE.md` 更新：部署约定中增加 `dp_secret`（master/fileworker/ptyworker 三进程一致）、任务类型表补 0xB6、数据面密文段落说明密钥来源可按主机区分、配置段补新字段。验证：与 `docs/rpc-spec.md` 表述一致。

## 7. 集成验收

- [x] 7.1 单主机三条链路的端到端验收（`required` 模式）：同一台主机上完成 ① 文件投递 ② 文件回传 ③ 插件加载 ④ 超级终端会话，每条链路的服务端应答头都带 `X-VB-DP-Key: 1`（证明服务端确实按会话密钥解密），且抓包可见上行密文与用部署级通讯密钥加密的密文不同。验证：实机完成 ① ② ④（应答头 `X-Vb-Dp-Key: 1` 已抓包确认）；③ 插件加载因本机杀软对 BOF 样本拦截未在实机执行，由单测与既有插件链路覆盖，记入验收报告。
- [x] 7.2 存量行为零变化验收：把 `require_session_key` 置为 false，用**未重编译的存量载荷**完成一次文件投递与一次终端会话，行为与改动前一致（共享密钥通道，响应头**不带** `X-VB-DP-Key`）。验证：用 openssl 手工构造旧格式密文（部署级通讯密钥）请求数据面，节点正常解密回包（status=bad，token 无效），全程无 `X-VB-DP-Key` 声明。
- [x] 7.3 fail-closed 验收：`require_session_key` 置为 true 后，用存量载荷发起数据面请求 → 服务端**拒绝**并回报可读原因（不得静默改用部署级通讯密钥，也不得把解密失败的字节投递给终端）。验证：实机 HTTP 400「节点要求数据面会话密钥，但请求未声明密钥来源」；同时新后门投递仍成功。
- [x] 7.4 跨树一致性验收：`go test ./internal/httpworker/builder/... -count=1`（含四棵树 parity 与密文一致性守护）+ 四棵树各自 `go build` 通过（Windows 树用 `GOOS=windows`，Linux 树用 `GOOS=linux`）。验证：测试与构建输出全绿。
- [x] 7.5 全仓回归：`go test ./... -count=1` 全绿，且 `gofmt -l internal pkg cmd` 无输出。验证：Linux 虚拟机上 CGO_ENABLED=1 全量通过（见验收报告）。

## Workflow follow-up

- 评审通过后按 `/opsx:apply` 实施本变更；实施完成后 `/opsx:archive data-plane-session-key` 把 delta 合并回 `openspec/specs/`。
- 归档时 `data-plane-session-key` 成为新的事实来源，`beacon-protocol` / `data-plane-cipher` / `pty-terminal` / `rpc-contract` 四份基线规格合并各自的 delta。
- 2026-11-16 已在本机安装 OpenSpec CLI 1.15.0（npm 镜像安装），`openspec validate --all` 通过（30 passed / 0 failed），并已执行 `openspec archive data-plane-session-key --yes`：delta 合并进 `beacon-protocol` / `data-plane-cipher` / `pty-terminal` / `rpc-contract`，本变更归档为 `2026-11-16-data-plane-session-key`。归档后再次 `validate --all` 仍全绿。
