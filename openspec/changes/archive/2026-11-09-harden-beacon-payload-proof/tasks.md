# Tasks

## 1. 监听器秘密与证明模式（`internal/httpworker/localcfg`）

- [x] 1.1 `internal/httpworker/localcfg/localcfg.go`：新增 `keys.payload_secret`（32 字节随机，hex 存储）字段，首启自动生成并持久化；**绝不轮换**（提供 `--regen-payload-secret` 之类显式重置手段时必须连带提示"会使全部载荷失效"）。
  - 实施说明：**刻意不提供** `--regen-payload-secret`——这个秘密没有安全的轮换语义（轮换=全部存量载荷当场失效）。生成时机与 `beacon_salt` 一致（正常启动时生成并落盘，`--init` 不生成）；`EnsurePayloadSecret` 已有值时原样返回，绝不改写。守护用例：`internal/httpworker/localcfg/localcfg_test.go` 的 `TestEnsurePayloadSecret` / `TestPayloadSecretBytes`。
- [x] 1.2 同文件：新增 `crypto.payload_proof` 配置项，取值 `required`（默认）/ `optional`；`--init` 路径只补齐缺失字段，不重置已有值（与既有配置语义一致）。
- [x] 1.3 同文件：新增绑定策略配置项 `crypto.payload_bind`，取值 `loose`（默认）/ `strict`；并在生成配置文件时写明两者的含义（供操作员阅读）。
  - 实施说明：两个取值放在 profile 段（`profile.crypto.payload_proof` / `profile.crypto.payload_bind`），与 `beaconprofile` 的缺省语义同源；配置文件是 JSON 容不下注释，因此含义写在**启动摘要**（`cmd/http_bind_worker/main.go` 的「载荷身份校验：proof=… bind=…」一行）与 `docs/deployment.md` §8.2。守护用例：`TestLoadOrCreateBackfillsProofMode`。
- [x] 1.4 确认 `payload_secret` **不进** `GetStatus` 的 `meta_json`、**不进** 后门配置、**不进** 日志；只有监听器进程自己读取。验证：走查 `internal/httpworker/rpcserver` 与 `internal/httpworker/builder` 的配置传递路径，确认该字段不会被带出去。

## 2. 编译期派生载荷密钥（`internal/httpworker/builder`）

- [x] 2.1 `internal/httpworker/builder/builder.go`：每次编译生成随机 `payload_salt`（16 字节 hex 32 字符），并用监听器秘密派生 `payload_key = HMAC-SHA256(payload_secret, payload_salt)`（32 字节 hex）；两者都写进模板的 `config/conf.go`（新增 `PAYLOAD_SALT` / `PAYLOAD_KEY` 两个常量）。
- [x] 2.2 同文件：`payload_salt` **每次编译都不同**（不得复用、不得从内容派生），保证两份产物密钥不同。
- [x] 2.3 同文件：编译产物的生成响应里带上 `payload_salt`（可只给 hex 前 16 位供展示），供 master 登记进"后门产物"元数据；该字段为**增量字段**，不改变既有字段语义（旧 master/前端忽略即可）。
  - 实施说明：与任务 7.3 的"不改 proto"冲突，按**proto 不变**取舍：载荷标识随产物元数据登记（trojan 桶 `extra` = `operator|arch|payload_salt`），master 用一次 `ListFileMeta(TROJAN)` RPC 取回，写进 `payload_artifact.payload_salt` 并在控制台 JSON 响应里回 `payload_salt`（`internal/master/api/builder.go` 的 `fetchPayloadSalt`）。`GeneratePayloadRsp` 结构未动。
- [x] 2.4 同文件：确认 `payload_secret` 绝不进入产物字节（只有派生的 `payload_key` 进入）。验证：对生成产物做字节检索，确认不含监听器秘密。

## 3. 四棵模板树：握手携带证明

- [x] 3.1 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Linux,Windows}}/config/conf.go`：新增 `PAYLOAD_SALT`、`PAYLOAD_KEY` 两个常量占位（编译期覆盖）。
- [x] 3.2 同四棵树的 `core/beaconproto.go`：`Handshake()` 在现有材料（`[0x02][ts(8)][nonce(16)][key(32)][id(16)]`）末尾追加 `payload_salt`(16 字节原始值) 与 `proof`(32 字节)；`proof = HMAC-SHA256(payload_key, "vb2-payload" ‖ ts(8) ‖ nonce(16) ‖ beacon_id(16) ‖ session_key(32))`。
- [x] 3.3 同四棵树：新增计算证明的辅助函数（放在与既有 `beaconcrypto` 等价的位置，四棵树实现保持一致）；`ShellCode/C` 那棵 C stager **不做 v2 握手**，无需改动。
- [x] 3.4 扩展 `internal/httpworker/builder/beacon_parity_test.go`：新增一条 parity 用例，比对四棵树的握手材料布局、证明计算方式与常量名一致。验证：`go test ./internal/httpworker/builder/ -run Parity -v` 全绿。
  - 实施说明：单独建了 `internal/httpworker/builder/payload_proof_parity_test.go`（不混进既有的 beacon/cipher parity 文件，便于独立定位）。三条约束：四棵树的 `tools/beaconcrypto.go` 逐字节一致；服务端与模板树的 `PayloadProofMaterial`/`PayloadProof` 按 **AST 打印结果**逐函数一致（格式差异不误报、逻辑差异必现）；握手材料布局一致（`id < salt < proof`）。

## 4. 监听器侧校验与绑定

- [x] 4.1 `internal/httpworker/httplisten/v2.go`：`handshake` 在 RSA 解密后按长度判定材料格式——121 字节为新格式（必须带证明），73 字节为老格式（按模式处理）；其它长度直接拒绝。
- [x] 4.2 同文件：新格式时用监听器秘密从收到的 `payload_salt` **重新派生** `payload_key`，用常量时间比较校验 `proof`；不匹配时拒绝握手，且 MUST NOT 建立任何会话或主机条目（不得调用 `PutPending`/`ActivateSession`）。
- [x] 4.3 同文件：老格式（无证明）在 `required` 模式下拒绝握手，在 `optional` 模式下接受并写告警日志，且该主机 MUST NOT 被记为"已通过载荷证明"。
- [x] 4.4 新增绑定存储（`internal/httpworker/hostmgr/` 或独立小包）：持久化 `payload_salt → beacon_id`；`strict` 模式下同一 `payload_salt` 换 `beacon_id` 的握手 MUST 被拒绝且既有绑定 MUST NOT 被改写；`loose` 模式下只记录绑定（首次绑定时写入，后续不改写）。
  - 实施说明：绑定存储放在 `pkg/model/payload_binding.go`（与监听器其它状态同库），监听器侧调用点在 `internal/httpworker/httplisten/v2.go` 的 `checkPayloadBinding`。既有绑定**只刷新 `last_handshake_at`**，`beacon_id` 与 `first_bound_at` 永不改写。守护用例：`pkg/model/payload_binding_test.go`（含"换主机标识后既有绑定不被改写"）。
- [x] 4.5 绑定存储的持久化落到监听器自己的库（新增模型与迁移，见任务 5），监听器重启后绑定依然有效。验证：重启监听器后，同一 `payload_salt` 换 `beacon_id` 仍被拒绝。

## 5. 模型与迁移

- [x] 5.1 `pkg/model/`：新增绑定表模型（`payload_salt` 唯一索引、`beacon_id`、首次绑定时间、最近握手时间），并在 `pkg/model/db.go` 的迁移清单中登记。
- [x] 5.2 绑定表只存 `payload_salt` 与 `beacon_id`（公开值），**不存** `payload_key`、监听器秘密或会话密钥。

## 6. 日志

- [x] 6.1 沿用 `h.log(path, msg)`（`internal/httpworker/httplisten/codec.go`）写 worker `system_log`：证明校验失败、载荷标识绑定冲突、`optional` 模式下发现无证明握手。
- [x] 6.2 日志内容 MUST NOT 出现载荷密钥、监听器秘密、会话密钥明文；只写 `payload_salt`（可截断）与 `beacon_id`。
- [x] 6.3 确认这些日志不会经 master 的执行日志接口泄漏到前端（worker 系统日志与 master 审计是两条链）。验证：走查 master 侧读取 worker `system_log` 的接口。

## 7. 文档

- [x] 7.1 `docs/rpc-spec.md` 控制面章节：补握手的证明字段（`payload_salt` / `proof`）、校验规则（常量时间比较、覆盖范围）、绑定规则与两种模式（`required`/`optional`、绑定策略 `loose`/`strict`），以及"存量载荷必须重新编译"的破坏性提示。
- [x] 7.2 `CLAUDE.md`：在后门协议契约一节补——载荷携带专属密钥、握手需通过证明校验、默认模式会让存量载荷失效需重新编译、两种模式与绑定策略的配置位置与含义。
- [x] 7.3 确认本次**不涉及** `pkg/proto/*.proto` 变更（证明在载荷与监听器之间直接传递，不经 gRPC 消息）。验证：`git diff --stat pkg/proto` 输出为空。

## 8. 集成验证

- [x] 8.1 `go build ./...` 与 `go test ./...` 全绿。验证：两条命令输出中无 FAIL / 编译错误。
- [x] 8.2 正向冒烟：编译一份产物 → 部署到测试机 → 后门上线、主机出现在列表、心跳与任务下发正常。验证：记录冒烟结果。
  - 实施说明：**沙箱禁止执行编译后的后门产物**（项目既定约束），"部署到测试机执行"这一步交由操作员在授权环境完成；本机用两条等效验证覆盖同一链路：
    1. `internal/httpworker/builder/payload_e2e_test.go`：真实编译 Linux 模板树 → 从**产物字节**里取出嵌入的载荷标识与载荷密钥 → 用它们对真实监听器完成 RSA-OAEP 握手 → 监听器接受、主机落库并出现在列表、绑定表落行；
    2. `internal/httpworker/standalone_test.go`：完整 C2 流程（握手 → 上线 → 下发 0xA1 → 心跳取走 → 结果回写 → 目录缓存）。
    另：`internal/httpworker/builder/payload_material_test.go` 对产物做字节检索，确认监听器秘密不在产物里、派生的载荷密钥在。
- [x] 8.3 负向验证：用手工构造的握手材料（证明错误 / 缺失）打监听器 → 握手被拒、主机列表**不出现**新条目、`system_log` 有留痕。验证：记录拒绝与留痕。
- [x] 8.4 兼容性验证：`optional` 模式下存量载荷仍能上线并产生告警日志；切到 `required` 后存量载荷上线失败（预期行为）。验证：记录两种模式下的结果。
- [x] 8.5 绑定验证：`strict` 模式下同一载荷在两台主机上部署 → 只有第一台上线，第二台被拒并留痕；`loose` 模式下两台都能上线。验证：记录结果。

## Workflow follow-up

- 人工评审通过后执行 `/opsx:apply harden-beacon-payload-proof` 实施本变更。
- 实施完成、tasks 逐项勾选后执行 `/opsx:archive harden-beacon-payload-proof`。
- 依赖顺序：本变更与 `harden-beacon-session` 都描述控制面 v2 的语义，而 v2 的规格增量仍在未归档的 `add-http-beacon-profile` 变更里——**该变更必须先归档**，本变更的 delta 才能合并到已描述 v2 的基线规格上。
- 遗留（不在本变更内，建议单开）：载荷密钥的远程吊销与版本管理；把"主机标识"改为由监听器签发而非后端自报（可彻底消除伪造主机标识的需要）。
