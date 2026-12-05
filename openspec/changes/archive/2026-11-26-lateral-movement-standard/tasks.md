# Tasks

> 本变更只做规划，不改代码。实施时按阶段推进；每项都要能独立验证。

> **实施状态**：协议/SDK、监听器链路终止/中继、父级 0xB6/0xB7、master API、
> 叶子载荷编译（Builder + `push_grants`）、主机详情弹窗、MCP 工具、级联、
> **本机 Windows TCP + SMB 全链路** 均已跑通，前端 e2e 24 项通过。
> 剩余仅为 OpenSpec 归档与发布打包。

## 1. 协议与 SDK 契约

- [ ] 1.1 `sdk/proto/listenerworker.proto`：新增 `CreateLateralLink` / `RevokeLateralLink` / `ListLateralLinks` / `GetLateralTask` 四个可选方法与 `CreateLateralLinkReq/Rsp`、`LateralLinkReq`（含 `purge`）、`ListLateralLinksReq`、`LateralLinkMsg`、`LateralLinkList`、`LateralTaskRsp` 消息；`CreateLateralLinkReq` 含 `fileworker`/`file_rpc_addr`/`file_meta_json`/`push_grants`/`compile_options` 等与 `GeneratePayload` 同构的字段；`HostInfoMsg` 增加 `LateralInfo lateral = 20`。验证：`cd sdk && go build ./...` 与 `protoc` 生成无冲突。
- [ ] 1.2 同步 `docs/rpc-spec.md`：新增「横向链路」章节（方法表、请求/应答语义、可选降级、超时、密钥边界）；`sdk/docs/rpc-spec.md` 副本同步。验证：人工比对 proto 字段号与文档一致。
- [ ] 1.3 `sdk/spec/rpc/listenerworker.md`：方法表加入 4 个可选方法（总数 18，必需 10，可选 8）与语义；`sdk/spec/README.md` 阅读顺序加入 `lateral-movement.md`。验证：`cd sdk && make spec` 后 `rpc-manifest.json` 包含四个方法且 `optional: true`。
- [ ] 1.4 `sdk/spec/lateral-movement.md`：把本变更 `lateral-standard.md` 正文迁入并去掉「提案草案」标记；`sdk/CHANGELOG.md` 记录新增能力。验证：`cd sdk && make check`（含契约漂移检查）。
- [ ] 1.5 `sdk/workersdk/meta.go`：新增 `FeatureLateralV1 = "lateral_v1"`、`FeatureLateralRelayV1 = "lateral_relay_v1"` 及注释。验证：`go test ./sdk/workersdk/`。
- [ ] 1.6 `sdk/listenerworker/sdk.go` + `server.go` + `run.go`：新增 `LateralProvider` 接口、`featureBindings` 一致性校验（`lateral_v1` ↔ 四方法）、未实现时 `UNIMPLEMENTED` 转发。验证：`go test ./sdk/listenerworker/ -run 'TestOptional|TestFeature'`。
- [ ] 1.7 `sdk/conformance` 与 `sdk/cmd/workercheck`：四个方法列为可选；声明 `lateral_v1` 的节点必须方法齐全，`ListLateralLinks` 可调。验证：`cd sdk && go test ./conformance/...` 与对本地示例节点跑 `workercheck`。

## 2. 链路协议实现（sdk/lateral）

- [ ] 2.1 新增 `sdk/lateral/config.go`：`Config`、传输/方向枚举、地址与 `link_id`/`link_key` 校验（拒绝 `|`、空白、非法端口、非 32 hex）。验证：`go test ./sdk/lateral/ -run TestConfig`。
- [ ] 2.2 新增 `sdk/lateral/handshake.go`：HELLO/HELLO_ACK 编解码、HMAC 校验、nonce/timestamp、HKDF 派生 `k_c2s`/`k_s2c`；超时 10s。验证：`go test ./sdk/lateral/ -run TestHandshake`（正确 key 通过、错 key/过期/重放失败）。
- [ ] 2.3 新增 `sdk/lateral/frame.go`：24 字节帧头、AES-256-GCM、方向 nonce、严格 seq、64 KiB 上限、未知类型拒绝。验证：`go test ./sdk/lateral/ -run TestFrame`（篡改/重放/超大帧失败）。
- [ ] 2.4 新增 `sdk/lateral/stream.go`：stream 0、`OPEN(control/connect)`、奇偶 stream id、`FIN`/`CLOSE`、256 KiB 窗口与 `WINDOW`、总缓冲上限。验证：`go test ./sdk/lateral/ -run TestStream`（双向大块传输、半关闭、窗口阻塞）。
- [ ] 2.5 新增 `sdk/lateral/link.go`：`Dial`、`Link.OpenStream`、`Close`、`State`、PING/PONG 与 90s 空闲、指数退避重连；返回的 stream 实现 `net.Conn`。验证：`go test ./sdk/lateral/ -run TestLink`（TCP loopback、断线重连、多 stream）。
- [ ] 2.6 新增 `sdk/lateral/transport.go` + `transport/tcp`：`Transport` 接口、TCP bind/reverse；SMB 用 `//go:build windows` 的占位接口，不引入 Linux 依赖。验证：`GOOS=linux go build ./sdk/lateral/...` 与 `GOOS=windows go build ./sdk/lateral/...`。
- [ ] 2.7 新增 `sdk/lateral/task`：0xB6/0xB7 内容编解码与校验（仅工具/测试用，包注释写明不得进入转发路径）。验证：`go test ./sdk/lateral/task/`。

## 3. 监听器节点集成

- [ ] 3.1 新增 `pkg/model/lateral.go`：`LateralLink` 表（link_id 主键、parent/child host、transport/direction、parent_addr/leaf_addr、technique、state、depth、object_key/filename/sha256/size_bytes、created/updated、last_error、remark、operator；无密钥列）；加入 `EndpointModels()`。验证：`go test ./pkg/model/` + 启动 AutoMigrate 后 `sqlite3` 看到表。
- [ ] 3.2 `pkg/model/c2.go` 的 `HostInfo` 增加 `LateralJSON string` 列（可空）；`HostInfoProc` 同步；`db.AutoMigrate` 不破坏旧行。验证：`go test ./pkg/model/` 与旧库升级测试。
- [ ] 3.3 新增 `internal/httpworker/lateral/manager.go`：链路铸造/派生密钥、`lateral_link` 落库、状态机、`max_links`/`max_depth`/TTL、级联撤销、`GetLateralTask` 内容拼装。验证：`go test ./internal/httpworker/lateral/ -run TestManager`。
- [ ] 3.4 新增 `internal/httpworker/lateral/session.go`：复用 `sdk/lateral` 做节点侧握手、stream 还原 `net.Conn`、按控制面 TLS 配置包 `tls.Server`（保留 link 元数据）、`ConnContext` 注入 `link_id`、可区分 `RemoteAddr`（父级地址/`lateral:<link_id>`）、PING/PONG、关闭码。验证：`go test ./internal/httpworker/lateral/ -run TestSession`（真实 TCP + 自签叶子，含 https 与非 https 两条路径）。
- [ ] 3.5 新增 `internal/httpworker/lateral/relay.go`：随机路径 WebSocket 端点、`X-XT-Relay-Key`/`X-XT-Edge-Id` 常数时间校验、`hello`/`ready`、清 deadline、字节泵、关闭码、限流。验证：`go test ./internal/httpworker/lateral/ -run TestRelay`（错 key/错 edge/重连/超限）。
- [ ] 3.6 `internal/httpworker/httplisten`：在控制面引擎上挂载中继路由；`alive` 从 context 读取 `link_id` 并写 host `lateral_json`；`ListHosts`/`GetHostInfo` 填充 `HostInfoMsg.lateral`；虚拟监听器按 `Profile.TLS` 包装 TLS，scheme 与直连一致。验证：`go test ./internal/httpworker/httplisten/ -run TestLateral`。
- [ ] 3.7 `internal/httpworker/hostmgr`：host 移除/父级移除时级联关闭子链路并标记 orphaned；`Forget` 清理链路映射。验证：`go test ./internal/httpworker/hostmgr/ -run TestLateralCascade`。
- [ ] 3.8 `internal/httpworker/rpcserver`：实现四个 RPC（业务失败 `ok=false`，未实现/禁用 `UNIMPLEMENTED` 或业务失败按标准）、`CreateLateralLink` 调 builder、`List/Get/Revoke`（含 purge）走 manager。验证：`go test ./internal/httpworker/rpcserver/ -run TestLateral`。
- [ ] 3.9 `internal/httpworker/localcfg`：新增 `lateral` 配置段与 `--init` 默认值/随机 `route`；旧配置补默认并原子写回；校验 `max_*`/TTL/白名单。验证：`go test ./internal/httpworker/localcfg/` 与旧配置升级测试。
- [ ] 3.10 `internal/httpworker/server.go`：装配 lateral manager/relay 路由，注入 httplisten 与 rpcserver；`GetStatus` 的 `meta_json.features` 加入 `lateral_v1`（及 relay）。验证：`go test ./internal/httpworker/` 与启动日志。

## 4. 后门模板（四棵树）

- [ ] 4.1 `beacons/http/*/config/conf.go`：新增 `LATERAL` 结构（Enabled/LinkID/LinkKey/Transport/Direction/Address/ConnectTimeout/RetryInterval）与注释；`builder.go` 的 `genConfig` 写入横向字段、沿用 worker 的 TLS 配置（不强制关闭）、强制 `ProxyMode=none`。验证：`go test ./internal/httpworker/builder/ -run TestLateralConfig`。
- [ ] 4.2 新增 `core/lateral.go`（四棵树一致）：读取 `config.LATERAL`、建 SMB/TCP、握手、stream 0/`OpenStream`、`DialContext` 返回 stream、退避重连；Linux 与 Windows 逐字节一致（仅 import 差异）。验证：`go test ./internal/httpworker/builder/ -run TestBeaconParity`。
- [ ] 4.3 新增 `core/relay.go`（Linux/Windows 两棵 HTTP 树）：0xB6 解析、WS 中继（gorilla）、SMB/TCP 拨/听、字节泵、0xB7 幂等停止、`link_id` 去重、关闭码处理。验证：单测 + 手工在两台 Linux/Windows 上跑中继。
- [ ] 4.4 `core/send.go`：加入 `0xB6`/`0xB7` 分支（goroutine 运行，不阻塞心跳）；未知任务仍回「不支持该功能」。验证：`go test ./internal/httpworker/builder/ -run TestTaskTypes`。
- [ ] 4.5 `core/lateral.go` 的 HTTP 传输改造：`beaconproto.go`/`fileopt.go`/`plugin.go`/`pty.go`/`proxy.go` 统一走可注入的 dialer；横向模式先试链路、按 `lateral_relay_v1` 回落 `OPEN(connect)`。验证：`go test ./internal/httpworker/builder/` 的模板同步测试。
- [ ] 4.6 四棵树 `caps`：父级模板加 `lateral_parent_v1` + 传输能力；叶子模板按 `LATERAL.Enabled` 加 `lateral_leaf_v1` + 传输能力（+ 可选 relay）。验证：`beacon_parity_test.go` 断言四棵树 caps 一致。

## 5. master 编排

- [ ] 5.1 `internal/master/registry`：新增 `CallListenerLateral` 可选调用封装（`UNIMPLEMENTED` 不写 `last_error`）；`ListenerMetaOf` 透出 `lateral_v1`。验证：`go test ./internal/master/registry/ -run TestLateralOptional`。
- [ ] 5.2 `internal/master/api/lateral.go`：`list/create/start/close/remove` 五个 handler；create 先校验父级归属/在线/caps/平台/地址/深度、选择在线文件节点并向其申请 `GrantTransfer` PUSH，再调 `CreateLateralLink`；start 调 `GetLateralTask` + `SendCommand(0xB6)`；close 调 `RevokeLateralLink` + 尽力 `0xB7`；remove 仅对 closed/expired 调 `RevokeLateralLink(purge=true)`。验证：`go test ./internal/master/api/ -run TestLateral`。
- [ ] 5.3 `internal/master/console.go`：注册五条 `permPost` 路由（list=`host:view`，其余=`host:danger`）；`docs/mcp-tools.md` 路由映射同步。验证：`go test ./internal/master/ -run TestAuditPermRoutes`。
- [ ] 5.4 `internal/master/api/audit.go`：记录 `lateral_create/start/close/remove`，不写密钥/0xB6 正文。验证：`go test ./internal/master/api/ -run TestLateralAudit`。
- [ ] 5.5 `internal/master/api/tasksummary.go` + `pkg/taskredact`：0xB6 摘要与掩码、0xB7 摘要；worker 落库复用同一规则。验证：`go test ./pkg/taskredact/ ./internal/master/api/ -run 'TestRedact|TestTaskSummary'`。
- [ ] 5.6 `internal/master/mcp`：新增 `host.lateral.{list,create,start,close,remove}` 工具、参数 schema、风险档与执行器；create/remove 走危险审批。验证：`go test ./internal/master/mcp/ ./internal/master/api/ -run TestMCPLateral`。
- [ ] 5.7 `internal/master/registry.Locate` / `gethostinfobyid`：透出 `lateral` 字段；主机列表统计不变。验证：`go test ./internal/master/registry/ ./internal/master/api/`。

## 6. 前端

- [ ] 6.1 `web-client/src/views/host/`：主机详情「横向链路」面板（父级/叶子两种视图、状态、启动/重新下发/断开）；`api/` 增加五个接口。验证：`cd web-client && npm run lint && npm run test`。
- [ ] 6.2 创建链路对话框：目标、传输/方向按 caps 与平台过滤、管道/端口、OS/arch、technique=manual、备注、在线文件节点选择；成功展示载荷下载与 sha256。验证：Vitest 组件测试 + Playwright 夹具。
- [ ] 6.3 主机列表「内网」标识与父级提示。验证：组件测试 + `npm run test:e2e`（路由/交互）。
- [ ] 6.4 任务日志/摘要对 0xB6 显示 `***`，0xB7 显示「断开横向链路」。验证：组件测试。

## 7. 文档与规范

- [ ] 7.1 `docs/rpc-spec.md`：监听器章节与 §5.1 主机信息补 `lateral`；新增中继端点/任务/配置说明；`sdk/docs/rpc-spec.md` 同步。
- [ ] 7.2 `docs/mcp-tools.md`：五个 `host.lateral.*` 工具与权限/审批说明。
- [ ] 7.3 `CLAUDE.md`、`docs/architecture.md`、`README.md`：补横向链路能力、配置段、发布/升级步骤。
- [ ] 7.4 `openspec/specs/`：本变更归档前把 delta 合并到对应能力（由 `/opsx:archive` 完成）；`openspec validate --all` 通过。
- [ ] 7.5 `sdk/spec/lateral-movement.md` 的一致性清单与 `workercheck` 输出逐项对齐。

## 8. 验证

- [ ] 8.1 `go build ./...`、`go vet ./...`、`go test ./internal/httpworker/... ./internal/master/... ./pkg/... ./sdk/...` 全绿。验证：命令输出。
- [ ] 8.2 协议单测：握手错 key/过期/重放、帧篡改/重放/超大、stream 半关闭/窗口、重连退避、关闭码语义。验证：`go test ./sdk/lateral/... ./internal/httpworker/lateral/...`。
- [ ] 8.3 本机 TCP 端到端：起一个测试 listener 节点 + 一个测试叶子（`sdk/lateral` 客户端）经 TCP bind 上线，验证 host 出现、命令/结果、断开重连、撤销停止。验证：新增 `internal/httpworker/lateral/e2e_test.go`。
- [ ] 8.4 测试虚拟机 `root@192.168.178.155`：部署更新后的 listener 节点；用 Go 测试程序模拟父级 WS 中继 + TCP bind，运行真实横向叶子二进制，确认主机以「内网」上线、执行 `0xA1`、断开重连、`0xB7` 停止。验证：VM 上的节点日志 + master 主机列表/任务日志。
- [ ] 8.5 Windows SMB：在 Windows 测试机（或 Windows VM）上验证单机管道 bind、跨机 `\\host\pipe`、445/ACL 失败的可读错误。验证：Windows 事件/节点日志；无 Windows 环境时记录为未验证项，不得勾选。
- [ ] 8.6 安全回归：中继错 key/错 edge/无 key；0xB6 落库与展示掩码；列表/详情不含密钥；数据面白名单外拒绝；旧后门 0xB6 降级。验证：单测 + 手工抓取响应。
- [ ] 8.7 `cd sdk && make check`、`go run ./cmd/workercheck -addr <节点> -key <key> -kind listener`（声明 `lateral_v1` 的节点）。验证：输出通过。
- [ ] 8.8 前端 `npm run lint && npm run test && npm run test:e2e`。验证：命令输出。
- [ ] 8.9 `openspec validate --all`。验证：全部通过（仅允许既有长度警告）。
