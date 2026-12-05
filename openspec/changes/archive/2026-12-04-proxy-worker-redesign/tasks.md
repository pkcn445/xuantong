# Tasks

> 工作流：1（协议，已完成）→ 2/3/4/5 并行实现 → 6 集成构建 → 7 部署联调。
> 每个任务后的「验证」是可独立执行的命令/接口。

## 1. 协议与生成代码（已完成）

- [x] 1.1 `sdk/proto/proxyworker.proto`：新增 5 个可选 RPC（`ProbePort` / `ProbeForwardTarget` / `CreateUpstreamLink` / `ListUpstreamLinks` / `RemoveUpstreamLink`）与消息；`CreateForwardReq` 增 `mode/exit_mode/upstream_link_id/relay_transport`，`ForwardMsg` 增模式字段。验证：protoc 生成成功、字段号只增不改。
- [x] 1.2 `sdk/proto/proxyworker{,_grpc}.pb.go` 用 protoc-gen-go v1.36.12 + protoc-gen-go-grpc v1.6.2 重新生成并同步 `vendor/xuantong/sdk/proto/`。验证：`go build ./...` 通过。
- [x] 1.3 `sdk/conformance/contract.go` proxy 可选方法表补 5 个新方法。验证：`cd sdk && go test ./conformance/`。
- [x] 1.4 新增 `pkg/model/proxy_upstream.go`、`pkg/model/proxy_top.go` 并挂进 `CenterModels`/`ProxyModels`。验证：`go test ./pkg/model/`。

## 2. proxy_worker（req 1/2/4）

- [x] 2.1 `pkg/model/proxy_forward.go`：新增列 `Mode/ExitMode/UpstreamLinkID/RelayTransport`，常量与迁移缺省（port/beacon//direct）。验证：`go test ./pkg/model/`。
- [x] 2.2 `internal/proxyworker/forward/probe.go`：`ProbePort`（推荐/检查）、`ProbeForwardTarget`（经 SOCKS5 转发探测目标）。验证：新增单测覆盖空闲/占用/越界/保留端口/未实现转发。
- [x] 2.3 SOCKS5 监听口（`forward/socks5.go`）：RFC1928 CONNECT、RFC1929 用户口令（转发 ID + client key）与票据无认证回退、IPv4/域名/IPv6、BIND/UDP 拒绝、错误 REP 映射、10s 待配对超时。验证：单测用本地 TCP echo 目标 + 假后门。
- [x] 2.4 控制帧目标下发：`open|<token>|<stream_key>|<target>`；固定转发不带第 4 段；pending 记录目标与模式。验证：假后门单测（有目标/无目标/失败 error 帧）。
- [x] 2.5 出口模式：`worker`（本机拨号）与 `upstream`（经互联通道 SOCKS5 客户端）；固定转发与 SOCKS5 两种目标模式都支持。验证：本地起两个 proxy worker 单测串联。
- [x] 2.6 互联通道 `forward/upstream.go`：Create/List/Remove、密码 AES 加密落库、创建即握手校验、状态与 last_error、列表不含凭据。验证：单测 + 重启恢复。
- [x] 2.7 `rpcserver/server.go`：实现 5 个新方法；`GetStatus` meta 增 `socks5_v1`、`upstream_v1`、`port_probe_v1` 特征；capability 增对应操作。验证：`go test ./internal/proxyworker/...`。
- [x] 2.8 `internal/proxyworker/localcfg`：`port_min/port_max` 缺省 20000/60000；`forward_public_host` 行为；新增 `restore` 兼容旧列。验证：配置单测。
- [x] 2.9 SDK 同步：`sdk/proxyworker/{sdk,server}.go` 新增 `PortProber`/`ForwardTargetProber`/`UpstreamLinkProvider` 可选接口与 UNIMPLEMENTED 适配；`sdk/workersdk/meta.go` 新增特征常量与 ProxyMeta 字段；`sdk/workersdk/capability.go` proxy 清单新增操作。验证：`cd sdk && go build ./... && go test ./proxyworker/`。
- [x] 2.10 `pkg/taskredact`：0xB5 六段口径（第 3-6 段保留；第 1、2 段掩码）与单测。验证：`go test ./pkg/taskredact/`。
- [x] 2.11 `cmd/proxy_worker/main.go` 启动横幅与提示（端口区间、SOCKS5、互联通道）。验证：`go build ./cmd/proxy_worker`。

## 3. 后门模板与 beacon SDK（req 3）

- [x] 3.1 `sdk/beaconsdk/task.go`：`Forward` 解析 6 段（缺省 port/direct）；新增 `ParseForwardOpen` 帮助函数；`sdk/beaconsdk/caps.go` 新增 `proxy_socks_v1`/`proxy_relay_v1`（注册表 + 文档表 + 测试）。验证：`cd sdk && go test ./beaconsdk/`。
- [x] 3.2 四棵模板树 `core/proxy.go`：支持动态目标（open 第 4 段）、`transport=lateral` 时用横向 link `OPEN(connect)` 打开字节流跑 WebSocket（控制+数据）、目标校验兼容 `-`。验证：`go build ./...`（模板树各自 `go vet`）。
- [x] 3.3 四棵模板树 `core/relay.go`：0xB6 支持 `xtl1|stream|...` 形式（用 `ensureLateralLink().OpenStream(PurposeRelay, childLinkID)` 作为中继通道）。验证：模板树单测 + `go build`。
- [x] 3.4 四棵模板树 caps 声明追加 `proxy_socks_v1`/`proxy_relay_v1`。验证：`grep -R proxy_socks_v1 internal/httpworker/builder/beacons | wc -l` = 8（4 树 × 2 处）。
- [x] 3.5 `sdk/examples/beacon-tcp` 同步 0xB5 动态目标示例（如适用）。验证：`cd sdk && go test ./examples/...`。

## 4. 横向中继补齐（req 3 多级）

- [x] 4.1 `sdk/lateral/link.go`：`SetConnectHandler`/`SetRelayHandler` 真正接进 `dispatch(frameOpen)`；`PurposeRelay` 支持；`OPEN_OK` 顺序正确；未设置处理器回 `OPEN_ERR(TargetDenied)`。验证：`cd sdk && go test ./lateral/`。
- [x] 4.2 `internal/httpworker/lateral/relay.go`：`OPEN(connect)` 白名单中继（`relay.allow` 解析 CIDR/host:port/端口区间、并发与字节上限、审计）。验证：新增单测。
- [x] 4.3 `internal/httpworker/lateral/relay.go`：`PurposeRelay` 流分流到 `attachRelayStream`（以 stream 起子链路会话，复用台账/控制面 HTTP）；`streamListener` 只把 control 流交给 HTTP。验证：单测（假链路）。
- [x] 4.4 `internal/httpworker/lateral/manager.go`：`GetTask` 父级为内网叶子时返回 `stream` 形式。验证：单测。
- [x] 4.5 `internal/httpworker/rpcserver`：features 增 `lateral_relay_v1`（配置启用时）。验证：`go test ./internal/httpworker/...`。
- [x] 4.6 master `internal/master/api/lateral.go`：创建 link 时不受影响；leaf 代理创建路径把 relay 能力纳入校验（与任务 5 协调）。验证：`go test ./internal/master/api/`。

## 5. master API 与编排（req 1/4/5/6）

- [x] 5.1 `internal/master/api/proxy.go`：Create 支持 mode/exit/upstream/relay_transport 校验与 0xB5 六段拼装；`ensureProxyCaps(host, mode, transport, worker)` 能力门控；ForwardTask 下发同样拼装；列表透出模式字段。验证：`go test ./internal/master/api/ -run TestProxy`。
- [x] 5.2 新路由：`/c2/proxy/port/recommend`、`/port/check`（proxy:view）、`/link/list|create|remove`（view/danger）。验证：`go test ./internal/master/api/`。
- [x] 5.3 新文件 `internal/master/api/proxytop.go`：`/c2/proxy/top/graph`、`/top/plan/save`、`/top/run`、`/top/status`、`/top/abort`、`/top/restore` 与编排执行状态机（见 design §6）。验证：新增 `proxytop_test.go` 用假 worker 覆盖成功/失败/中止/恢复/锁。
- [x] 5.4 `internal/master/console.go`：注册 9 条新路由与权限点；`docs/mcp-tools.md` 与 MCP 工具同步（`internal/master/api/mcp_tools_proxy.go` 新增只读/执行工具与风险档）。验证：master 启动期 `AuditPermRoutes` 自检通过；`go test ./internal/master/...`。
- [x] 5.5 审计：新增 action 常量与标签（`pkg/model/audit.go` + `internal/master/api/audit.go`）。验证：`go test ./internal/master/api/ -run TestAudit`。
- [x] 5.6 `internal/master/api/testdata/mcp_tools_list.snapshot.json` 更新。验证：快照测试通过。

## 6. 前端（req 1/2/5/6/7）

- [x] 6.1 `web-client/src/api/proxy.js` + `normalize.js`：新接口与视图归一（模式/出口/链路/TOP 图）。验证：`npm run test`。
- [x] 6.2 代理管理页 Tab 化（端口转发 / 代理 TOP）；转发列表新增「模式/出口」列与 SOCKS5 标记。验证：`npm run lint && npm run test`。
- [x] 6.3 新建转发弹窗：选节点自动推荐端口、失焦校验、行内错误、重新推荐、模式/出口选择、SOCKS5 说明。验证：组件测试 + e2e（API 夹具）。
- [x] 6.4 `proxyTopIcons.js`：内联 SVG 等距 3D 图标（worker/host/socks/失败态）与动画常量。验证：单测快照。
- [x] 6.5 `ProxyTopGraph.vue`：画布渲染、节点拖动、拖线建边、删除计划边、缩放/平移、锁定态；边动画与失败红色抖动；IP 信息与徽标。验证：组件单测。
- [x] 6.6 `ProxyTopPanel.vue`：左侧未代理主机列表（搜索/拖入）、工具条（保存/执行/终止/恢复）、进度与结果面板、轮询状态。验证：组件单测 + e2e。
- [x] 6.7 互联通道管理入口（TOP 工具条或转发页签内弹窗）：创建/删除/状态展示。验证：组件单测。

## 7. 文档与规范收尾

- [x] 7.1 `docs/rpc-spec.md`：ProxyWorkerService 方法表（8→13，可选 5）、新消息、0xB5 六段、横向 relay 语义。
- [x] 7.2 `sdk/spec/**`：`rpc/proxyworker.md`、`rpc-contract.md`、`beacon-development.md`、`lateral-movement.md`、`rpc-manifest.json`（`make spec`）、`sdk/CHANGELOG.md`、`sdk/docs/rpc-spec.md`。
- [x] 7.3 `openspec/specs/` 增量：`proxy-forward`（MODIFIED）、`proxy-socks5`/`proxy-upstream-link`/`proxy-top`（ADDED）、`beacon-protocol`/`rpc-contract`/`lateral-movement`/`console-webui`/`mcp-service`（MODIFIED）。`openspec validate --all` 通过。
- [x] 7.4 `docs/mcp-tools.md`、`CLAUDE.md` 表格/说明同步。

## 8. 构建、部署与端到端验证

- [x] 8.1 本地 `go build ./... && go test ./...`（或分包）与前端质量门禁全绿。
- [x] 8.2 上传源码到 192.168.178.155，在 VM 构建 6 个二进制 + 前端，部署替换（备份旧二进制/配置）。
- [x] 8.3 重建 http_bind_worker 的 beacons 模板树；重新生成 Windows 后门并在 192.168.178.162 运行。
- [x] 8.4 验证 req 1：弹窗推荐端口、改端口失焦校验占用。
- [x] 8.5 验证 req 2：SOCKS5 转发 + curl --socks5 经后门访问目标。
- [x] 8.6 验证 req 3：Linux 叶子后门经 Windows 直连后门横向链路，代理转发的 0xB5 用 lateral 传输建立（控制隧道 online），curl 经该转发可用；多级（深度 3）至少完成 relay stream 形式联调。
- [x] 8.7 验证 req 4：两个 proxy worker 互联，A 的转发经 B 的 SOCKS5 出口访问目标。
- [x] 8.8 验证 req 5/6/7：TOP 页面展示、拖拽编排、执行成功与失败动画、终止/恢复、执行期锁定。

## 9. 验证记录（2026-12-04，已在测试环境实测通过）

- [x] 环境：root@192.168.178.155 替换部署六节点 + proxy-b；admin@192.168.178.162 Windows7 后门（新模板）；Linux 叶子后门两级。
- [x] req1 端口推荐/校验 + 弹窗失焦占用提示；req2 SOCKS5 经 Windows 后门 curl 成功、错误凭据被拒。
- [x] req3 一级（叶子经 Windows 父级）与二级（leaf2→leaf1→父级 stream 形式）中继 SOCKS5 均成功。
- [x] req4 代理节点互联通道创建 + 经上游的 port/socks5 转发打通。
- [x] req5/6/7 TOP 图/编排成功与失败/执行期锁定/中止/恢复/3D 图标与动画全部实测（截图见 docs/verification-2026-12-04-proxy-worker-redesign/）。
- [x] 门禁：VM 上 go vet + go test ./... 全绿；SDK go test ./...、sdkguide -check、conformance、openspec validate --all、前端 lint/test/build 全绿。
- [x] 详细证据与已知限制：docs/verification-2026-12-04-proxy-worker-redesign.md。
