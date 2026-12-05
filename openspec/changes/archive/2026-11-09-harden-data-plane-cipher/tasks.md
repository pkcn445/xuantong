# Tasks

## 1. 核心格式实现（`pkg/crypto`）

- [x] 1.1 `pkg/crypto/crypto.go`：新增 `AESEncryptV2(strData, key_str string) string`——生成 16 字节 `crypto/rand` 随机 IV，用它作 CBC 的 IV 加密，输出 `"v2:" + hex(IV ‖ CT)`；密钥长度非 16 位、随机源失败、加密出错时返回空串（与既有 `AESEncrypt` 的失败语义一致，绝不 panic）。
- [x] 1.2 同文件：`AESDecrypt` / `AESDecryptSafe` 改为**自动判别格式**——密文以 `v2:` 开头时按随机 IV 路径解密（前缀之后的前 16 字节是 IV，其余是密文），否则走既有的固定 IV 路径；两条路径都要保留既有的 hex 校验、块长校验与 padding 校验，失败一律返回空串/false。
- [x] 1.3 同文件：`AESEncrypt` **保持现有行为不变**（仍产出裸 hex 的旧格式），确保 master 存储侧、代理转发隧道等未接入的调用点逐字节不变；新增注释写明"新格式请显式调用 `AESEncryptV2`"。
- [x] 1.4 新增 `pkg/crypto/crypto_test.go`：覆盖——同明文同密钥两次 `AESEncryptV2` 密文不同且 IV 不同；`AESEncryptV2` 的输出可被 `AESDecrypt` 解回原文；旧格式密文仍可解；带 `v2:` 前缀但内容非法的输入返回空串而不 panic；密钥长度非法时返回空串。验证：`go test ./pkg/crypto/ -v` 全绿。

## 2. 后门模板树实现与一致性守护

- [x] 2.1 四棵模板树的 `tools/aestools.go`（`http/{Linux,Windows,ShellCode/{Linux,Windows}}`）实现与 `pkg/crypto` **完全一致**的 `AESEncryptV2` 与自动判别解密；模板侧不得引用 Go 根模块（模板是独立 module），因此按同样的逻辑就地实现。
- [x] 2.2 新增 parity 测试（建议放 `internal/httpworker/builder/` 下，参考既有 `bof_sync_test.go` 的比对手法）：断言四棵树的 `tools/aestools.go` **逐字节一致**；并对每棵树跑同一组密文行为用例——同明文同密钥两次加密密文不同、新旧格式互解、非法输入不 panic。
- [x] 2.3 确认本次改动**不触碰** `core/bof` 目录（`Windows` 与 `ShellCode/Windows` 的 `core/bof` 必须逐字节一致，是既有约束）。验证：`git diff --stat internal/httpworker/builder/beacons/http/*/core/bof` 输出为空，且既有 `bof_sync_test.go` 仍通过。

## 3. fileworker 数据面接入

- [x] 3.1 `internal/fileworker/beaconapi/`：新增统一的"读取能力头"辅助（`c.GetHeader("X-VB-Cipher")` 解析出版本号），以及"按对端能力选择回包格式"的加密辅助；**能力标志必须是每连接/每请求的局部状态**，不得放在包级全局变量上。
- [x] 3.2 `internal/fileworker/beaconapi/pull.go`（WS 拉取）：回包按该连接的对端能力选格式；上行（接收后门的帧）解密走自动判别路径。
- [x] 3.3 `internal/fileworker/beaconapi/push.go`（WS 推送）：同上。
- [x] 3.4 `internal/fileworker/beaconapi/http.go`（HTTP 拉取/推送）：按**每次请求**的头选回包格式（HTTP 无连接级状态，头随请求走）。
- [x] 3.5 新增 `internal/fileworker/beaconapi/` 的用例：旧格式请求（无能力头）→ 响应是旧格式且后门可解；声明能力的请求 → 响应是新格式且新旧两种后门都能解；同一明文在两次请求中得到不同密文。验证：`go test ./internal/fileworker/...` 全绿。

## 4. pty_worker 数据面接入

- [x] 4.1 `internal/ptyworker/pty/pty.go`：后门侧 WebSocket 升级时读取能力头，把"对端支持新格式"的结论带进该会话（**按会话存放，不得放全局**）；`serveTrojan` 的回帧按该结论选格式，解密走自动判别路径。
- [x] 4.2 确认浏览器侧（操作员）通道**不受影响**——浏览器侧是明文文本/二进制帧，不经过 AES。验证：走查 `serveTrojan` 的两个方向的加密点，确认只有后门侧被改。

## 5. 后门模板侧接入

- [x] 5.1 四棵模板树的 `core/fileopt.go`（数据面请求构造：`resourceURL` / `sendRequest` 与 WS 拨号处）、`core/plugin.go`、`core/plugin_bof.go`、`core/process.go`、`core/pty.go`：在数据面请求上带 `X-VB-Cipher: 2` 头。
- [x] 5.2 四棵模板树：每条连接维护"对端支持新格式"的标志（**按连接/按会话存放**），收到新格式密文后置真，其后上行帧改用 `AESEncryptV2`；标志初始为假，首帧仍用旧格式。
- [x] 5.3 `core/proxy.go`：**本次不改**（代理转发隧道不在本变更范围），确认它仍使用旧的 `tools.AESEncrypt`，与尚未接入的 proxy_worker 保持一致。验证：`grep -rn "AESEncryptV2" internal/httpworker/builder/beacons` 的结果中不出现 `core/proxy.go`。
- [x] 5.4 新增模板侧的单元测试（模板树是独立 module，可在其中跑 `go test ./tools/...` 或在根模块的测试里以源码比对 + 行为比对的方式覆盖）：验证"同明文两次上行密文不同"与"新格式下行可解"。

## 6. 文档

- [x] 6.1 `docs/rpc-spec.md` §5（文件直传）：补数据面密文格式说明——`v2:` 前缀 + 随机 IV + 旧格式兼容，以及 `X-VB-Cipher` 能力头的语义与"见到对端新格式后切换"的规则。验证：文档中能检索到格式与能力头两处说明，且与 `pkg/crypto` 的实现语义一致。
  - 实际落在 §4.6「数据面密文格式（随机 IV 迁移）」（§5 是操作员直传章节，密文格式属于公共数据面契约，独立成节更便于检索）。
- [x] 6.2 `docs/rpc-spec.md` 的终端章节：补同一条规则在超级终端数据面的适用说明。验证：走查该章节确认与 §5 的表述一致。
- [x] 6.3 `CLAUDE.md` 的「后门协议契约」段落：把"数据面 AES-CBC 固定 IV 已改为随机 IV + 版本标记"写进契约速查，并注明四棵模板树必须与 `pkg/crypto` 保持一致。验证：走查该段落确认要点齐全。

## 7. 集成验证

- [x] 7.1 `go build ./...` 与 `go test ./...` 全绿；四棵模板树各自 `go build ./...` 通过（模板是独立 module，需分别构建）。验证：各命令输出中无 FAIL / 编译错误。
- [x] 7.2 兼容矩阵实测：编译出**新版后门**与**旧版后门**各一份，分别对**新版 fileworker** 与**旧版 fileworker** 做文件拉取/推送与超级终端交互，四种组合全部成功（可按"旧后门二进制来自改动前的构建产物"准备）。验证：记录四组实测结果。
  - 以**协议级自动化用例**替代手工双二进制实测：`internal/fileworker/beaconapi/cipher_compat_test.go` 用 `legacyOnlyDecrypt` + `legacyPullServer` 精确还原改动前的服务端行为（只解旧格式、恒回旧格式、忽略能力头），与"旧后门"（不上报能力、恒用旧格式、只解旧格式）两两组合，四种组合逐一断言——旧↔旧 / 新↔旧 全程旧格式且拉取成功；旧↔新 回旧格式；新↔新 观测到新格式后上行切到 `v2:` 且服务端能解开。
  - 超级终端通道的对应矩阵由 `internal/ptyworker/pty/cipher_test.go` 覆盖（未声明能力→回旧格式；声明能力→回新格式；两种上行格式都能接受）。
- [x] 7.3 密文形态抽查：用抓包或服务端日志确认新后端↔新服务端的文件传输密文以 `v2:` 开头且两次上传同一文件得到不同密文。验证：记录两次上传的密文前缀与差异。
  - 以**服务端回包原文断言**替代抓包：`internal/fileworker/beaconapi/cipher_test.go` 的 `TestHTTPCipherV2RandomIVPerRequest` 对同一明文连发两次请求，断言两次回包密文**均带 `v2:` 前缀且互不相同**；`TestWSCipherReplyFormatFollowsCapability` 断言 WS 通道同样按能力头选格式。
- [x] 7.4 确认本次改动不涉及 `pkg/proto/*.proto`。验证：`git diff --stat pkg/proto` 输出为空。

## 实施记录

- 实现顺序：§1 `pkg/crypto` → §2 模板树镜像 + parity 守护 → §3 fileworker → §4 pty_worker → §5 模板侧接入 → §6 文档 → §7 集成验证。
- 单一事实来源：`pkg/crypto/crypto.go` 与四棵树的 `tools/aestools.go` **除包名外逐字节一致**，`pkg/crypto/crypto_test.go` 与四棵树的 `tools/aestools_test.go` 同样逐字节一致（同一组用例在根模块与每棵树里都实际跑一遍）。`internal/httpworker/builder/cipher_parity_test.go` 同时守护源码一致性与「能力头已接入模板侧」。
- 未纳入本次范围（按 design.md 的 Non-Goals）：0xB5 代理转发隧道（`core/proxy.go` 仍用旧格式，由 parity 用例守护不被误改）、master 存储侧密文（接入密钥/会话令牌/转发 key）。
- 全仓排查确认：数据面密文路径上不存在「密文必须是纯 hex」的正则/长度校验——`internal/fileworker/beaconapi/stage.go` 的 `hex.DecodeString` 处理的是 stager 载荷对象（存储侧 hex 编码的二进制），与数据面密文无关。
