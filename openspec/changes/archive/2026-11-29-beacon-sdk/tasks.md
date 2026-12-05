# Tasks

> 本变更**不改任何协议面**（proto、路由下标、任务类型、令牌位置、桶权限均不动），
> 因此不含「同步 proto / 同步 docs/rpc-spec 正文 / 同步 Beacons 模板」类子任务；
> 对 `docs/rpc-spec.md` 只加两处指向收敛版的交叉引用。

## 1. 契约层包 `sdk/beaconsdk`

- [x] 1.1 新建 `sdk/beaconsdk/beaconsdk.go` 包文档（定位、能力边界、与规范文档的关系、最小用法示例）与 `task.go` 的任务类型常量（`0x001`/`0x002` 与 `0xA1`–`0xB9`）+ `Task` 结构（字段与树内 `TaskHost` 的 JSON 形状一致）。验证：`cd sdk && go vet ./beaconsdk/` 通过，常量单测逐个断言字面量。
- [x] 1.2 在 `task.go`（或同包拆分文件）实现逐类型内容解析：多段式 0xA3/0xA5/0xA6/0xA8/0xA9/0xB0/0xB2/0xB3/0xB4/0xB5/0xB6/0xB8/0xB9 解析为具名字段结构体，单值任务 0x002/0xAA/0xB7 提供校验入口，原样内容 0xA1/0xA4/0xA7/0xB1 由调用方直接使用；0xA8 按前缀段数切分、第 5 段保留 `|`；段数不足返回含类型与期望段数的错误。验证：`task_test.go` 覆盖四段 0xA5、三段 0xA6、0xA8 参数段含 `|`、各类型段数不足报错、`go test ./beaconsdk/` 通过。
- [x] 1.3 实现 `caps.go`：全部 caps 常量（对照树内 `core/send.go` 与 master 编排 handler 实际检查的串）+ `Caps(...string) string` 逗号拼装。验证：单测断言常量全集与树内 Linux 树 caps 串的每个逗号项一一对应、拼装结果无重复。
- [x] 1.4 实现 `result.go`（`Result` 模型含 `Sleep` 附加字段、`LostResultNotice` 常量）、`hostinfo.go`（上报模型，JSON 字段与树内 `Hostinfo` 一致）、`process.go`（进程列表 v2 JSON schema 类型）。验证：单测读树内 `beaconproto.go` 源文件比对丢失回执文案逐字一致；process v2 字段与 `docs/rpc-spec.md` §7.5 的 v2 JSON 描述逐项一致。
- [x] 1.5 落 `fsproto.go` / `aesv3.go` SDK 副本（源 `pkg/beacondp/fsproto.go` 与 `pkg/crypto` 的密文实现，仅改包名与 import 前缀）。验证：本地 `diff` 除包名行外零差异；副本自带的原有用例同步拷贝并 `go test ./beaconsdk/` 通过。
- [x] 1.6 实现 `fsclient.go` 最小文件面客户端：一次性凭据加密握手首帧、会话密钥消费、HTTP 拉取（check/work/end + `X-VB-Session`）与回传、按「上限−1 KiB」分片与偏移幂等；全部参数由调用方传入。验证：`fsclient_test.go` 用 `httptest` 假节点做帧级一致性测试（握手、分片、结束帧序列与规范一致），并断言请求 URL / 头 / 错误信息中不出现凭据。
- [x] 1.7 确认 SDK 模块零新增依赖。验证：`cd sdk && git diff --stat go.mod go.sum` 无变化，`go build ./... && go test ./...` 全绿。

## 2. parity 守护接入主仓

- [x] 2.1 扩展 `internal/httpworker/builder` 下的既有 parity 测试：fsproto 与 aesv3 升级为三方比对（`pkg/` 单一来源 ↔ `sdk/beaconsdk` 副本 ↔ 四棵模板树副本，除包名与 import 前缀外逐字节一致），并新增丢失回执文案与 caps 常量与树内源文件的比对用例。验证：`go test ./internal/httpworker/builder/ -run 'Parity|Sync|Cipher'` 通过；临时篡改 SDK 副本一字节复跑变红、还原后复绿。
- [x] 2.2 确认主仓不 import `xuantong/sdk/beaconsdk`、vendor 目录零变化。验证：`grep -r 'sdk/beaconsdk' --include='*.go' .`（主仓非 openspec 路径）仅命中测试的文件路径字符串；`git status vendor/` 无改动。

## 3. 规范文档 `sdk/spec/beacon-development.md`

- [x] 3.1 撰写第 1–4 章（范围与角色、caps 注册表、任务契约逐类型表、主机身份与上线）。验证：章节覆盖 delta spec「文档章节齐备」场景列出的全部要素；任务表逐行与 `docs/rpc-spec.md` §7.5 及 `openspec/specs/beacon-protocol/spec.md` 对应 requirement 比对无出入。
- [x] 3.2 撰写第 5–9 章（文件面对接、密文格式引用、终端面、代理面、横向面引用）。验证：RAPI 下标语义与 `sdk/routes/layout.go` 一致；fsproto 帧与包上限描述与 §6.1 一致；`data-plane-cipher.md` / `lateral-movement.md` 引用路径可达。
- [x] 3.3 撰写第 10–14 章（运行时护栏、Go 契约层 API 索引、监听器侧对接义务、开发路径与自检清单、与其它文档的关系）。验证：API 索引与 1.x 实际导出符号一一对应（`go doc` 核对）；护栏条款与 §7.6 一致。
- [x] 3.4 caps 注册表专项核对：在 master `internal/master/api` 里 grep 全部 caps 检查点，逐项核对注册表的门控点描述与检查条件。验证：核对结果以清单形式附在交付说明（缺失/不符项为零）。

## 4. 配套示例

- [x] 4.1 `sdk/examples/listener-tcp/main.go` 补后门回连接入循环：TCP 监听 + 行分隔 JSON 协议（`hello` 上线登记 HostInfoMsg、`poll` 送达一条队列任务、`result` 按 `(host_id, token)` 回写任务行），保持既有 0xA8 不透明中转与控制台演示不变。验证：`go build ./examples/listener-tcp` 通过；文件头含「示例私有协议，不是平台契约」标注。
- [x] 4.2 新建 `sdk/examples/beacon-tcp/main.go`：基于 `beaconsdk` 上报主机信息与最小 caps、处理 0xA1（命令执行）与 0xA5/0xA6（经 `fsclient` 收发）、未知类型回报「不支持该功能」并继续、结果回带令牌、任务体带 recover 兜底。验证：`go build ./examples/beacon-tcp` 通过；双终端联跑下发 0xA1 与一个不支持类型，观察台账登记、结果回写与降级回报。
- [x] 4.3 示例两端文件头与 `beacon-development.md` 开发路径章节互相引用、标注协议私有性。验证：文档中的走读顺序与示例实际代码结构一致。

## 5. 文档同步与质量门禁

- [x] 5.1 `sdk/spec/README.md`：阅读顺序表与「与其它文档的关系」表补 `beacon-development.md` 条目。验证：表中条目链接可达。
- [x] 5.2 `sdk/CHANGELOG.md` Unreleased → Added 记录规范 / 契约层 / 示例三项。验证：条目描述与实际交付物一致。
- [x] 5.3 `docs/rpc-spec.md` §0.3 关系表与 §7 章节开头加「beacon 侧收敛规范见 `sdk/spec/beacon-development.md`」交叉引用。验证：正文语义零改动，仅新增引用行。
- [x] 5.4 `CLAUDE.md` worker SDK 段落补 `sdk/beaconsdk` 一句（定位与入口文档）。验证：措辞与既有 SDK 段落风格一致。
- [x] 5.5 全量门禁：`cd sdk && make check`（含契约漂移）与 `make spec` 后 `git diff spec/rpc-manifest.json` 为空；主仓 `go test ./internal/httpworker/builder/...` 与 `go build ./...` 通过；`openspec validate beacon-sdk` 通过。验证：上述命令全部绿。
- [x] 5.6 示例回归修复：`listener-tcp` 的任务令牌改为严格递增（Windows 粗时钟下连续两次 `SendCommand` 会拿到相同纳秒值，结果按 `(host_id, token)` 回写时先回的结果被后回的结果覆盖）；`beacon-tcp` 的 caps 收敛为实际实现的 `file_cred_v1,file_proto_v2`（不声明未实现的进程 / 终端 / 转发能力）。验证：`go test ./examples/listener-tcp/ ./examples/beacon-tcp/` 通过（新增令牌唯一性与 caps 如实声明用例）。

## Workflow follow-up

- 评审通过后实施；实施完成、tasks 全勾后归档（`openspec archive beacon-sdk`），归档摘要说明「第三方 beacon 开发入口从无到有」的行为变化。
- 可选实机验证（交外部 agent 的 runbook）：起 listener-tcp + beacon-tcp + 真实 fileworker，验证 0xA5/0xA6 经 `fsclient` 走通凭据握手与分片收发、master 侧 caps fail-closed 表现（向未声明 `proc_inject_v1` 的示例主机下发注入被拒）。
