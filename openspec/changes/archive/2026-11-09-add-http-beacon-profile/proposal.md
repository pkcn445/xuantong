# Proposal

## Why

http_bind_worker 的控制面目前是硬编码形态：固定 `/api/v1` 前缀、`POST`、`PHPSESSION` Cookie、`{username,image}` 信封、部署级共享密钥 AES-128-CBC；Beacon 侧没有请求超时，网络错误会触发 nil 解引用，会话失效（400）后不会重新上线，在线状态只看内存表是否存在，调度参数只能运行期改 sleep。与 Cobalt Strike 一类 HTTP Listener 相比，缺少可塑形 profile、原生 HTTPS、可靠的重试/重连语义与稳定的主机身份。不做的后果：授权演练中流量特征固定、易被指纹识别；worker 重启或网络抖动后大量植入物永久失联；样本泄露后可被第三方伪装监听器接管。

本次按用户确认的破坏性升级执行：控制面协议整体替换为 profile 驱动的 v2，**不再兼容旧载荷**。升级后所有已编译后门停止工作，必须重新生成并部署；旧主机行保留但不再可用，由操作员手工清理。

## What Changes

- **BREAKING** 删除控制面 `PHPSESSION`/`getlive`/共享密钥 AES-CBC 路径；控制面改为 RSA-OAEP 握手 + AES-256-GCM 载荷 + 时间戳/nonce 防重放；会话密钥由 Beacon 用 `crypto/rand` 生成。
- **BREAKING** 主机 ID 改为稳定的 `beacon_id`（`beacon_salt + 主机指纹` 派生），`session_key` 落库用于 worker 重启恢复；在线状态按最近心跳 + jitter 余量判定。
- `http_bind_worker.json` 新增顶层 `profile`（不新增独立 profile 文件）：mount prefix、method、UA/静态请求头、请求/响应信封字段名、编码、随机 padding、响应状态码/响应头、请求超时、代理、TLS、RSA/salt、调度参数。
- 新增原生 HTTPS：单监听器按 `profile.tls.enabled` 切换 `Run`/`RunTLS`；证书来自 profile 或 `pbrpc.EnsureCerts`；Beacon 侧做 SPKI pinning；可配 Host Header 与 TLS SNI。
- 四棵 Beacons 模板树新增 `profile/profile.go`、`tools/beaconcrypto.go`、`core/beaconproto.go`、`core/schedule.go`，统一控制面与调度逻辑；`builder` 在编译期写入 `PROFILE`、RSA 公钥、`BEACON_SALT` 与 TLS pin，所有字符串用 `strconv.Quote` 转义。
- Beacon 健壮性修复：请求超时、`Do` 失败判错、Cookie/响应越界、重试计数、会话失效自动重握手、结果发送有界重试。
- 编译期调度：sleep/jitter/max retry/backoff/kill date/working hours/proxy/timeout；运行时 `0x002` 仍只改基础 sleep；不新增任务类型，worker 仍不解析任务内容。
- master 与前端只读展示 profile 摘要（name/scheme/mount_prefix/encoding/sleep/jitter/max_retry/tls/pin/UA），不提供编辑入口；主机在线状态由 worker 计算并透传。
- 不改变：`pkg/routes/layout.go` 的 API[6]/RAPI[7] 下标与条数、任务类型与内容格式、fileworker 数据面 `/api/v1 + RAPI[i]`、C stager、pty/proxy 数据面、operator 会话模型。

## Capabilities

### New Capabilities

- `http-beacon-profile`: profile 配置 schema/defaults/validation、profile 驱动的控制面线上形态、原生 HTTPS 与 SPKI pinning、编译期渲染与四棵模板树 parity、`--init` 不生成密钥材料。
- `beacon-scheduling`: 编译期 sleep/jitter/retry/backoff/kill date/working hours/proxy/timeout 语义、Beacon 健壮性与自动重握手、稳定 beacon_id 与会话恢复、在线状态判定。

### Modified Capabilities

- `beacon-protocol`: 替换控制面信封与两阶段握手要求；新增控制面挂载前缀可配置、v2 加密与重放防护、会话恢复要求。
- `trojan-builder`: 编译期写入 profile/握手材料、非法 profile 拒绝生成、字符串安全转义。
- `rpc-contract`: `worker` 状态查询的 `meta_json` 增加 http 节点 profile 摘要（additive）。
- `worker-registry`: 添加/探活节点时保存并透出 profile 摘要，且不回显任何密钥材料。
- `console-webui`: 节点详情只读展示 profile；主机在线状态信任 worker 透传的布尔值（含 jitter 余量）。

## Impact

- 进程：`http_bind_worker`（配置、控制面、主机/会话、编译）、`master`（worker 摘要透传）、`web-client`（节点详情/主机状态）。
- 协议面：控制面 **BREAKING**；数据面（fileworker `/api/v1 + RAPI[i]`、token 位置、桶权限）不变；gRPC `HttpWorkerService` 无方法/字段变更，`WorkerStatus.meta_json` 为字符串，profile 摘要按 JSON additive 扩展。
- 后门模板：四棵 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Linux,ShellCode/Windows}` 同步新增/修改文件；`ShellCode/C` 不参与控制面 profile。
- 配置/数据库：`http_bind_worker.json` 新增 `profile`；`c2_hostinfo` 新增 `session_key`、`jitter_percent` 列（AutoMigrate，旧行保留但不再可用）。
- 代码：`internal/httpworker/{localcfg,httplisten,hostmgr,server}.go`、`internal/httpworker/builder/*`、`pkg/beaconprofile/*`、`pkg/beaconcrypto/*`、`pkg/workersdk/meta.go`、`internal/master/api/host.go`、`web-client/*`。
- 文档：`docs/rpc-spec.md`、`docs/deployment.md`、`CLAUDE.md`。
- 迁移：升级即破坏；必须重新生成并部署全部载荷；`beacon_salt`、`beacon_rsa.pem`、TLS 证书必须随配置备份；旧主机行手工清理。
- 协议三处同步：`pkg/proto/*.proto` 无 gRPC 变更（需在实现中复核）；`docs/rpc-spec.md` 与控制面 v2 契约同步修订；四棵 Beacons 模板树与 builder 同步落地。
- OpenSpec 活跃变更：不修改 `windows-bof-loader` 已 MODIFIED 的「各平台后门模板树保持一致」；`add-proxy-forward-worker` 涉及的 rpc-contract/worker-registry/console-webui MODIFIED 块按合并后文本撰写。
