# Design

## Context

`http_bind_worker` 的控制面目前由 `internal/httpworker/httplisten` 硬编码：`/api/v1` + 6 条随机路由、`POST`、`PHPSESSION` Cookie、`{username,image}` 信封、共享 `keys.key` 的 AES-128-CBC。Beacon 模板（四棵独立 Go module + 一棵 C stager）各自复制 `core/send.go` 与主循环，`builder` 只写入 `KEY/HTTP/YUN/SERVER/PORT/ROUTE/API/RSERVER/RPORT/RAPI`。

用户已确认本次为**破坏性升级**：不保留旧控制面兼容，旧载荷升级后停止工作。设计因此可以删除双协议分支，集中把 profile、加密、会话、调度做成一条清晰的新链路；数据面与 C stager 不受影响。

## Goals / Non-Goals

**Goals:**

- profile 配置并入现有 `http_bind_worker.json`，有默认值、回填与严格校验。
- profile 驱动控制面线上形态，并支持原生 HTTPS + SPKI pinning。
- 控制面具备服务端认证、载荷完整性、防重放与可靠的会话恢复。
- Beacon 在断网、worker 重启、会话失效后能自动恢复，不再崩溃或永久失联。
- 编译期调度参数可配，四棵模板树的重复逻辑收敛到少量新文件并由 parity 测试守护。
- master/frontend 只读展示 profile 摘要；不新增编辑面。

**Non-Goals:**

- 不兼容旧 `PHPSESSION`/`getlive`/AES-CBC 控制面；不保留双协议分支。
- 不做 Malleable C2 全语法（GET/query 承载、任意 transform 链、服务端响应体伪装模板）。
- 不做多 listener、DNS/SMB/TCP 通道、SOCKS through beacon、任务批量下发、新任务类型。
- 不把 profile 应用到 C stager 或 fileworker/pty/proxy 数据面路径。
- 不改 operator 会话（auth-session）模型，不改任务内容格式与结果匹配令牌。

## Decisions

### D1: v2-only 控制面，直接删除旧路径

**选择**：API[0] 两阶段握手改为 RSA-OAEP 交换 32-byte 会话密钥；后续所有控制面报文用 AES-256-GCM 密封，AAD 绑定路由/操作/方向/beacon_id；时间戳窗口 + 每会话 nonce 缓存防重放。

**替代**：保留 v1/v2 双模式。被否决，因为用户明确不要求旧载荷兼容；双模式会让 dispatcher、响应状态、模板代码与测试复杂度翻倍，且共享密钥路径本身就是本次要消除的风险。

**后果**：升级后旧载荷立即失联；发布说明与 OpenSpec 必须标 BREAKING，并给出“重新生成全部载荷”的迁移步骤。

### D2: 稳定 beacon_id 作为主机 ID

**选择**：`beacon_id = hex(SHA256(beacon_salt | hostname | username | os | arch | 排序后的 MAC 列表))[:32]`。`beacon_salt` 在 worker 正常启动时生成一次并写入 profile，随每次编译嵌入载荷；所有载荷共用同一 salt，主机指纹区分实例。服务端强制 `HostInfo.Id = beacon_id`，并校验载荷中的 beacon_id 与请求头一致。

**替代**：每次进程启动随机生成 ID；或继续用会话密钥作为主机 ID。前者无法去重，后者在每次重启/重握手后产生新主机行。运行时指纹方案的代价是 hostname/用户名/MAC 变化会产生新 ID，文档中明确。

### D3: session_key 落库，worker 重启惰性恢复

**选择**：`c2_hostinfo` 新增 `session_key` 列（`json:"-"`）。`persist_session=true` 时保存 `hex(K)`；worker 重启后按 `id=beacon_id` 读出并恢复内存会话。`persist_session=false` 时只保留内存态，重启后返回 `status_invalid_session`，Beacon 自动重握手。

**替代**：会话密钥只存内存。更安全，但 worker 每次重启都引发全量重握手；在 HTTP 轮询模型下会造成明显的上线抖动。当前系统已经把 v1 会话密钥作为主机 ID 明文落库，本方案未扩大暴露面。

### D4: 共享 profile 包 + builder 生成配置

**选择**：每棵模板树新增 `profile/profile.go`（四棵逐字节一致）承载 profile 类型、URL/client/headers/编码/调度纯函数/beacon_id 派生；新增 `tools/beaconcrypto.go`（四棵逐字节一致）承载 RSA/GCM/HMAC；新增 `core/beaconproto.go`（同 OS 两棵一致）承载控制面收发；新增 `core/schedule.go` 承载统一主循环。`config/conf.go` 由 builder 生成 `PROFILE profile.Profile{...}`、`RSA_PUBLIC_KEY`、`BEACON_SALT`，所有字符串 `strconv.Quote`。

**替代**：共享 Go module 或 `replace`。不可行：模板树是独立 module、编译时被整体拷贝到临时目录并用 `-mod=vendor` 构建，相对 replace 会失效。沿用仓库既有的“逐字节一致 + parity 测试”模式成本最低。

### D5: 单监听器切换 HTTPS

**选择**：`profile.tls.enabled=true` 时同一 `cfg.Listen` 用 `RunTLS`，否则 `Run`。证书优先级 profile 自定义 > `pbrpc.EnsureCerts`；正常启动解析叶证书计算 SPKI SHA-256，profile 显式 pin 不符则启动失败。Beacon 用 `InsecureSkipVerify + VerifyPeerCertificate` 做 pin；`server_name` 控 SNI，`host_header` 控 Host。`YUN` 非空时走 `https://YUN/mount_prefix/route`，不启用 pin（CDN 终止 TLS）。

**替代**：同端口双 listener 或 HTTP+TLS 双端口。没有必要：旧载荷已被明确放弃，双端口只会增加配置与运维复杂度。

### D6: 编译期调度 + 统一主循环

**选择**：sleep/jitter/max retry/backoff/kill date/working hours/proxy/timeout 写入 profile，编译期进入载荷；`core/schedule.go::MainLoop()` 统一四棵模板树的主循环。jitter = base + rand[0, base*jitter/100]；连续 transient 失败达 max_retry 后 backoff 并重握手；成功清零；仅 `0x001` 或 kill date 退出。`0x002` 仍只改基础 sleep。

**替代**：新增调度任务类型运行期下发。被项目硬规矩否决：worker 不解析任务内容，新增任务类型会扩大协议面；编译期配置已覆盖 P0 需求。

### D7: master 只读展示

**选择**：`workersdk.HttpMeta` 增加非敏感 `Profile` 摘要；`GetStatus` 填充；master `workerList` 透传；前端 `workerView` 映射并在节点详情展示只读区块。`hostView` 透传 worker 计算的 `online`，前端优先信任该布尔值。

**替代**：新增 profile 读写 RPC 与前端编辑器。用户明确只要 JSON + 只读展示，避免扩大 RPC/审计/权限面。

### D8: OpenSpec 活跃变更冲突规避

**选择**：不修改 `windows-bof-loader` 已 MODIFIED 的「各平台后门模板树保持一致」；把新 profile 文件的 parity 要求放入 `http-beacon-profile`。`add-proxy-forward-worker` 涉及的 rpc-contract/worker-registry/console-webui 需求块，按该变更合并后的文本为本 delta 的基线。收尾运行 `openspec validate --all`。

## Risks / Trade-offs

- **破坏性升级**：所有旧植入物失联。缓解：发布说明与 proposal 标 BREAKING；提供“重新生成全部载荷 + 手工清理旧主机行”的迁移清单；不做自动数据删除。
- **profile 变更即重新生成**：profile 被烘焙进载荷，监听器使用当前 profile；改 mount prefix/信封/编码/padding/TLS/状态码后旧载荷不再匹配。文档明确“任何 profile 变更后重新生成并替换全部载荷”。
- **密钥/证书持久化**：`beacon_salt`、`beacon_rsa.pem`、TLS 证书丢失会导致 v2 握手或 pin 失败；RSA 文件损坏时启动失败而非静默重生成；salt/证书轮换会产生新主机 ID 或使旧载荷 pin 失败。
- **beacon_id 碰撞**：hostname/username/MAC 变化会产生新 ID；克隆虚机同名同 MAC 可能碰撞。文档提示，不做模糊合并。
- **时钟偏移**：时间戳窗口默认 300s，设备时钟异常会握手失败；窗口可配。
- **RSA 握手 DoS**：未认证 OAEP 是 CPU 工作；pending 上限 256 + TTL 120s，必要时再加限速。
- **四棵树重复**：新增文件由 parity 测试逐字节守护；`send.go`/`fileopt.go` 仍按 OS 成对修改，跨编译验证。

## Migration Plan

1. 备份 `http_bind_worker.json`、`cert_dir`（含 `beacon_rsa.pem`）与 `http_bind_worker.db`。
2. 升级并启动 http_bind_worker；确认 `profile` 被回填、salt/RSA 已生成（`--init` 不会生成）。
3. 通过 master 重新生成全部载荷并重新部署；旧载荷不再上线是预期行为。
4. 在 master 前端删除旧主机行；新载荷以 `beacon_id` 建立新行。
5. 若启用 HTTPS，确认 pin 与证书匹配；证书轮换后重新生成载荷。
6. 回滚：恢复旧二进制与配置/DB；旧载荷可重新上线（协议随旧二进制回退）。

## Open Questions

- 无阻塞问题。GET/query 承载、Malleable 全 transform 链、多 listener 留待后续变更。
