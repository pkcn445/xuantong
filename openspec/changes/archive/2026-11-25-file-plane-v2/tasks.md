# Tasks

## 1. 共享协议包与加密原语

- [x] 1.1 在 `pkg/crypto/crypto.go` 增加原始字节版 GCM 助手 `SealV3Raw` / `OpenV3Raw`（返回 `nonce12‖ct‖tag16` 原始字节，AAD 参与认证，失败返回错误而非空串），并在 `pkg/crypto/crypto_test.go` 补用例。验证：`go test ./pkg/crypto/` 通过，且用例覆盖篡改被拒与 AAD 不匹配被拒。
- [x] 1.2 新建 `pkg/beacondp/fsproto.go`：帧头结构、帧类型常量、包编解码（长度前缀 + 帧头 JSON + 原始数据）、HTTP/WS 两种块长常量与上限常量、`vb2fs|` AAD 构造；**只用标准库**，加密通过接口注入。验证：文件内不 import `xuantong/pkg/crypto`，`go vet ./pkg/beacondp/` 通过。
- [x] 1.3 新建 `pkg/beacondp/fsproto_test.go`：帧往返、块长上限、AAD 方向/会话隔离、密文长度换算。验证：`go test ./pkg/beacondp/` 通过。
- [x] 1.4 把 `pkg/beacondp/fsproto.go` 逐字节复制到四棵后门树的 `tools/fsproto.go`（仅包名不同），并在 `internal/httpworker/builder/` 的 parity 测试中新增「四棵树与 `pkg/beacondp` 逐字节一致」的断言。验证：`go test ./internal/httpworker/builder/` 通过。

## 2. 文件节点数据面

- [x] 2.1 改写 `internal/fileworker/beaconapi/handshake.go`：握手改为新帧格式（`hello`/`helloack` 以凭据加密、AAD 用 `vb2fs|` 命名空间、会话标识回带），删除文件面的 v1/v2 协商分支。验证：单测覆盖「凭据无效被拒」「命中即消费」「凭据不出现在错误原因里」。
- [x] 2.2 改写 `internal/fileworker/beaconapi/common.go`：删除 `FileSend` / `FileInfo` 双份帧结构与 `ChunkSize`，改用统一帧常量与两种传输的块长/上限常量。验证：`go build ./internal/fileworker/...` 通过。
- [x] 2.3 改写 `internal/fileworker/beaconapi/http.go`：`HttpPull` / `HttpPush` 走新帧（请求体上限 512 KiB、会话标识头、按帧内偏移写入、按偏移幂等重传），删除每片固定 sleep 与旧的 `FileInfo` 解析。验证：新增 HTTP 往返单测（含「超限请求被拒」「同偏移重传幂等」）。
- [x] 2.4 改写 `internal/fileworker/beaconapi/pull.go`：`WSPull` 走新帧（一次 `get` 后连续推片、最后 `end` 并关闭连接、单条消息上限 1 MiB）。验证：新增 WS 拉取往返单测（含「投递完即关连接」「超限消息被断连」）。
- [x] 2.5 改写 `internal/fileworker/beaconapi/push.go`：`WSPush` 与 `PluginDown` 走新帧（收片 + `chunkok` + 按偏移写入）。验证：新增 WS 推送往返单测。
- [x] 2.6 改写 `pkg/beacondp/push.go`：监听器推产物到文件节点的客户端改用新帧（同一套 `hello`/`open`/`chunk`/`end` 流程）。验证：`go build ./...` 通过，产物推送的单测走新帧。
- [x] 2.7 文件节点上报行为特征 `fs_proto_v2`（`internal/fileworker/server.go` 与 `sdk/fileworker/` 的 features 组装处）。验证：节点 `GetStatus` 的 `meta_json.features` 含 `fs_proto_v2`。

## 3. 监听器、编译选项与菜单契约

- [x] 3.1 `sdk/proto/listenerworker.proto` 的 `BuilderOption` 增加 `string exclusive_group = 8;`（additive），重新生成 `sdk/proto/listenerworker.pb.go`，并在 `sdk/CHANGELOG.md` 记录。验证：`cd sdk && make spec` 通过且 `sdk/spec/rpc-manifest.json` 已更新。
- [x] 3.2 `sdk/workersdk/builder_menu.go`：菜单校验放行 `exclusive_group`（同组 value 唯一、组标识长度上限），并新增「同组至多选一项」的校验 helper 供 master 与节点调用。验证：`cd sdk && make check` 通过；helper 有单测覆盖同组多选与跨组多选。
- [x] 3.3 `internal/httpworker/rpcserver/menu.go`：编译选项段新增「文件传输」互斥单选组（`http` / `ws` 两项，含包大小说明，WebSocket 为默认选择）。验证：菜单单测断言该组存在且默认项为 WebSocket。
- [x] 3.4 `internal/httpworker/rpcserver/payload.go`：`compileOptionValues` 映射传输选择为 `builder.Options.FileTransport`；生成请求校验同组互斥（未知项/禁用项/多选均拒绝且不产生产物）。验证：新增用例覆盖同组多选被拒。
- [x] 3.5 `internal/httpworker/builder/builder.go`：`Options` 用 `FileTransport` 取代 `HTTP`，`genConfigHTTP` 写 `var FILE_TRANSPORT=...` 且不再写 `var HTTP=...`。验证：`internal/httpworker/builder` 单测断言生成的 conf.go 包含 `FILE_TRANSPORT` 且不含 `HTTP`。

## 4. 后门模板树（四棵同步）

- [x] 4.1 四棵树的 `config/conf.go` 增加 `FILE_TRANSPORT`、删除 `HTTP`；`core/send.go` 的 caps 增加 `file_proto_v2`，0xA5 / 0xA6 按 `config.FILE_TRANSPORT` 分派到唯一实现。验证：四棵树文件逐字节一致（parity 测试），Linux 与 Windows 两组各自一致。
- [x] 4.2 合并 `core/credhandshake.go` 为**一份**握手：帧编解码共用，只有「怎么把字节发出去」分 HTTP / WebSocket 两种薄封装。验证：parity 测试断言四棵树的 `credhandshake.go` 逐字节一致；四棵树各自编译通过。
- [x] 4.3 改写 `core/fileopt.go` 的 0xA5 / 0xA6：按编译期传输走单一路径（WS 1 MiB 片 / HTTP 512 KiB 片），删除旧的 WS 版与 HTTP 版重复实现与 `config.HTTP` 分支。验证：四棵树编译通过；`core/fileopt_test.go` 用例覆盖块长与偏移写入。
- [x] 4.4 改写 `core/fileopt.go` 的 `HttpPullToMemory`（0xA3 / 0xB4）走新 HTTP 帧，保持「拉 hex 文本 + sha256 校验」语义不变。验证：单测覆盖 hex 解码与摘要不符被拒。
- [x] 4.5 改写 `core/plugin.go` 与 `core/plugin_bof.go`：插件拉取走新帧（仍用 WS `RAPI[1]`、仍是凭据握手）。验证：四棵树编译通过；parity 测试断言两棵 Windows 树的 `plugin.go` / `plugin_bof.go` 逐字节一致。
- [x] 4.6 扩展 `internal/httpworker/builder/beacon_parity_test.go` 与 `cipher_parity_test.go`：覆盖 `tools/fsproto.go`、`core/credhandshake.go`、`core/fileopt.go` 的跨树一致性，以及 `tools/aestools.go` 新增 GCM 助手与 `pkg/crypto` 的一致性。验证：`go test ./internal/httpworker/builder/` 通过。
- [x] 4.7 四棵树各自编译一次（`go build -mod=vendor`，Windows/Linux × 常规/ShellCode），确认 `FILE_TRANSPORT` 写入正确且产物可构建。验证：四条编译命令全部成功。

## 5. master、SDK 与前端

- [x] 5.1 `sdk/workersdk/meta.go` 增加文件面协议特征常量 `fs_proto_v2`；后端能力标识 `file_proto_v2` 定义在 master 侧常量。验证：`go build ./...` 通过。
- [x] 5.2 `internal/master/api/dataplane.go`：在文件上下传、插件加载、进程注入的编排前校验双方的文件面协议能力，不匹配时给可读错误并不下发任务。验证：新增用例覆盖「主机能力缺失」「文件节点特征缺失」两种拦截。
- [x] 5.3 `internal/master/api/builder.go`：生成请求校验编译选项同组互斥。验证：新增用例覆盖同组多选被拒。
- [x] 5.4 `web-client/src/utils/builderMenu.js`：选项归一化带上互斥组标识，`pickCompileOptions` 在菜单刷新后同组只保留一项。验证：`npm run test` 中新增用例通过。
- [x] 5.5 `web-client/src/components/BuilderMenuForm.vue`：带互斥组标识的编译选项渲染为单选组（其余仍为复选框），选中一项自动取消同组其它项。验证：新增组件测试断言渲染结果；`npm run lint` 通过。

## 6. 文档与规范同步

- [x] 6.1 `docs/rpc-spec.md`：重写 §6.1（文件直传协议）、§6.3（数据面密文格式，标注文件面只用认证加密）、§6.4（凭据握手与帧协议），并补写包大小上限、传输选择与破坏性升级顺序。验证：文中引用的代码路径与常量名与实现一致。
- [x] 6.2 `sdk/docs/rpc-spec.md`：按主仓文档的副本规则同步 §6 的改动。验证：`diff` 主仓与副本的对应章节一致（路径按 SDK 模块根目录改写）。
- [x] 6.3 `CLAUDE.md`：更新「数据面凭据约定」「后门协议契约」与编译选项说明，标注文件面协议 v2 的破坏性变更与升级顺序。验证：文中路由下标、任务内容格式与实现一致。
- [x] 6.4 补 `openspec/specs/` 基线（随 `/opsx:archive` 合并）：`file-transfer` / `data-plane-cipher` / `builder-menu` 三份 delta 随 `/opsx:archive file-plane-v2` 合并回基线。验证：`openspec validate --all` 通过且基线中出现新增要求。

## 7. 集成验证

- [x] 7.1 `internal/fileworker/beaconapi/backend_parity_test.go` 改用新帧模拟被控端与真实文件节点对话，HTTP 与 WebSocket 各一遍（含拉取、推送、握手失败、超限）。验证：`go test ./internal/fileworker/...` 通过。
- [x] 7.2 本机六节点联调：用 HTTP 与 WebSocket 两种编译选项各生成一份后门，分别投递文件（0xA5）与回传文件（0xA6），确认文件管理页出现对应对象且内容摘要一致。验证：两端各跑通一次并留存任务日志。
- [ ] 7.3 回归链路：插件加载（0xA8）与进程注入/克隆（0xA3 / 0xB4）跟随统一帧格式——已由模板层单测与 parity 测试覆盖（插件走 fsclient 拉取、注入走 HTTP 拉取），**本机未做实机回归**（需准备插件包与可注入的 Windows 主机）。验证：联调中各跑通一次。
- [x] 7.4 质量门禁：`cd web-client && npm run lint && npm run test`；`cd sdk && make check`；`go test ./...`。验证：三条命令全部通过。

## Workflow follow-up

- 评审通过后运行 `/opsx:archive file-plane-v2` 合并 delta 到基线。
- 部署顺序：先升级文件节点，再重新编译并部署全部被控端（破坏性切换，不保留双栈）。
