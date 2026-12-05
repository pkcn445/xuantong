# Design

## Context

见 `proposal.md` 的 Why。现有约束：master 与 worker 采用“启动不注册、无周期心跳、按需拨号、用完即关”的连接模型；worker 各自持有本地配置与 `key.txt`；gRPC 双令牌（access_key / rpc_token）；pty_worker 已证明“master 铸发凭证 + 后门出站直连 worker WebSocket + AES 中继”的数据面模式可行。代理转发与 pty 的关键差异是：一条转发对应一个长期存活的监听端口与一条可重连控制隧道，且需要同时承载多个外部客户端。

本变更新增任务类型 0xB5，必须同步 `pkg/proto/*.proto`、`docs/rpc-spec.md` 与四棵 Beacons 模板树；不改控制面 API[6]、数据面 RAPI[7] 与既有任务类型。

## Goals / Non-Goals

**Goals：**

- 一个代理节点统一管理多条固定目标转发；监听端口由操作员手工指定，worker 校验区间与冲突。
- master 只做控制面编排，转发字节流由外部客户端/后门与代理节点直连，不经 master。
- 16 位转发 key 只下发后门；数据帧使用按转发与 stream 派生的 AES-128-CBC 密钥。
- 后门断线自动重连；代理节点重启恢复监听；后门进程重启后可「重新下发」。
- 复用 workersdk、按需拨号、审计、响应式前端与 OpenSpec 流程，不引入新第三方依赖。

**Non-Goals：**

- 不做 SOCKS5、UDP、TLS 终止/证书管理、自动端口池、多目标负载均衡、流量限速。
- 不做外部客户端认证、来源 IP 白名单、连接数配额之外的资源治理。
- 不做 AES 帧的 MAC/AEAD（沿用既有 CBC 模型），不改变 pty/文件面的加密格式。
- 不把转发记录汇总到 master 台账；列表按所选代理节点实时查询。
- 不实现后门本地持久化 0xB5 参数（由「重新下发」覆盖进程重启场景）。

## Decisions

### D1：新增独立 proxy_worker，而不是扩展 pty_worker/fileworker

转发需要独立的多端口监听、逐条记录持久化与长期控制隧道，与 pty 的短 TTL 会话、file 的对象存储语义都不同。独立进程可独立部署/重启/授权，并复用 workersdk 装配模式。一个进程只能自述一个 kind/spec，混入 pty 会让类型发现与暴露面变复杂。

### D2：固定目标 + 操作员手工端口

一条转发 = 一个监听端口 + 一个 `target(host:port)`。固定目标比 SOCKS5 实现简单、权限边界清晰，符合“把某个内网服务暴露到公网端口”的主要场景。端口手工指定便于操作员配合防火墙/端口映射；worker 校验 `port_min/port_max`、与自身 `listen/rpc_listen` 冲突、与现有 active 转发重复。Docker 下必须让端口落在 compose 映射区间内（默认 `30000-30099`），UI 展示区间并在提交前后双重校验。

备选：worker 从端口池自动分配。拒绝原因：操作员无法预放行防火墙，且 Docker 映射仍需区间；备选：系统随机端口。拒绝原因：不可预期，运维不可接受。

### D3：控制 WS + 按客户端数据 WS，而不是自研多路复用

后门启动一条控制 WS（`?type=t&key=...`）维持在线；worker 每接受一个外部 TCP 连接，生成一次性 `stream_token`，经控制 WS 发 `open|<token>`；后门先拨 `target` 成功，再拨数据 WS（`?type=d&key=...&stream=...`），worker 把数据 WS 与外部 TCP 对接。相比在单 WS 上实现 stream 多路复用，本方案复用现有 pty 的“双端配对 + AES 中继”模式，代码量与故障面更小；每条数据 WS 天然单读单写，避免 gorilla 并发写。

备选：单控制 WS 内自定义帧多路复用。拒绝原因：需要自研 OPEN/DATA/CLOSE/FIN 状态机与背压，v1 风险过高。

### D4：控制连接 generation + 一次性 stream token

每次控制 WS 连接分配递增 generation；pending token 与 active stream 都记录所属 generation。控制连接被新连接替换时，旧连接以 4002 关闭并只清理旧 generation 的 pending/stream，绝不清空新连接刚建立的流。token 32 位随机、单次使用、10 秒 TTL；控制重建后旧 token 全部失效。

备选：只用 key 配对、不做 generation。拒绝原因：重连瞬间旧连接清理会误杀新流。

### D5：16 位转发 key 是 bearer 凭证；数据密钥按转发 + stream 派生

worker 为每条转发生成 `util.RandomKey(16)` 的 `access_key`，只在 `CreateForward`/`GetForwardTask` 应答与 0xB5 内容中出现，列表/日志/浏览器永不回显。控制 WS 用它鉴权；数据 WS 同时校验 key 与 stream token。数据帧密钥：

```
derived = SHA-256(deploymentKey || "|" || accessKey || "|" || streamToken)
aesKey  = string(derived[:16])   // 16 个原始字节，不是 16 个 hex 字符
```

`deploymentKey` 为 proxy_worker 的 `keys.key`，必须与 http/pty/file 的 `keys.key` 一致（后门编译期写入的 `config.KEY`）。加入部署级密钥与 stream token 后，任务内容泄露不足以直接解密历史流量，且不同 stream 的密文不共享密钥。

### D6：AES 帧与半关闭

数据 WS 文本帧为 `hex(AES-128-CBC-PKCS7(payload))`，单帧明文上限 32 KiB，`SetReadLimit(1 MiB)`。TCP EOF 时发送明文哨兵 `vbfwd1:fin`，接收方对目标 `CloseWrite()` 并继续接收反向数据；两个方向都 FIN、任一端错误或 WS 关闭时释放 stream。单方向 FIN 后保留 2 分钟兜底超时。解密失败或空明文视为协议错误关闭 stream，不静默丢帧。

备选：忽略半关闭。拒绝原因：部分协议依赖 FIN 传播，会表现为请求成功但响应被截断。

### D7：转发记录持久化在 proxy_worker.db，key 加密落库

`proxy_forward` 表保存 id、listener_worker、主机展示字段、target、listen_port、key_cipher、status、last_error、操作员、时间与备注。`key_cipher = AESEncrypt(access_key, keys.key)`，列表不返回明文；`CreateForward` 幂等返回时才解密。状态：`active`（监听器已绑定）、`bind_error`（重启重绑失败，30 秒退避重试）、`closed`。进程优雅退出不标记 closed，重启后逐条重绑；单条绑定失败不影响其他转发。运行期 `control_connected`、`stream_count`、字节数只在内存，`ListForwards` 时合并。

备选：纯内存。拒绝原因：重启丢端口与 key，后门无法自动恢复；备选：存 master。拒绝原因：转发状态属于代理节点，且 master 重启不应影响数据面。

### D8：鉴权失败返回真正的 HTTP 401，关闭码区分语义

控制/数据 WS 鉴权失败 MUST 用 `401` 拒绝（bind_error 用 `503`），不能沿用 pty 的 `HTTP 200 + {"code":401}`，否则后门无法区分“永久失效”与“网络抖动”。关闭码：`4001` 手动关闭、`4002` 被新控制连接取代、`4003` 协议错误、`1001` worker 优雅停机。后门永久退出条件：握手 401/404/非 503 的失败、关闭码 4001/4002/4003；重试条件：503、网络错误、1001。后门设置读超时 + pong handler，避免半开连接永久阻塞。

### D9：master 生成 forward_id 并幂等创建，失败即删除

master 在调用 `CreateForward` 前生成 `util.CreateUUID()` 作为幂等键；worker 对同 id 同参数返回已存在记录与同一 key，参数不一致报冲突。这样 RPC 响应丢失时 master 仍可重试或回收。编排顺序：校验代理节点 kind/spec → `GetHostInfo` 在线 → `Registry.Locate(host_id)` 与页面所选 listener 一致 → 校验端口/target/remark → CreateForward → 组 0xB5 下发 → 失败 `RemoveForward` 清理。`RemoveForward` 允许 active（关停并删除），供回滚与管理员清理；UI 仅对 closed 展示删除。

### D10：0xB5 格式与握手

内容 `控制WS地址|16位转发key|目标地址|转发ID`，`SplitN(...,4)`；master 拒绝 target 含 `|`，worker/后门用 `net.SplitHostPort` 校验。后门控制 WS 首帧 `hello|proxyv1`，worker 校验后回 `ready|<forward_id>|<listen_port>`；之后 worker 发 `open|<token>`，后门失败时回 `error|<token>|<msg>`。后门进程内用 `forward_id` 去重，重复任务回报「转发任务已在运行」。控制 WS 写操作（hello/error）用互斥或单写协程串行化。

### D11：重新下发而不是后门本地持久化

后门进程重启后 0xB5 已出队。v1 在代理管理页提供「重新下发」：master 调 `GetForwardTask` 取回四段任务内容（仅 active 且未连接时允许），经主机所属 listener 重发 0xB5。key 在 master 内存中短暂存在，不落库、不入日志。备选：后门落盘 0600 参数文件。拒绝原因：把长期 key 写到被控端磁盘，暴露面更大且清理困难。

### D12：节点分类增加第四类「代理节点」

归档变更 `2026-11-08-unify-listener-node-category` 要求 nc 不单列为第四类；本变更新增的是**能力类别**而非监听协议：proxy 不是监听器（不接管反弹），不是终端/文件。因此在 `WORKER_CATEGORY` 增加 `proxy` 第四类，并在 console-webui delta 中说明理由。侧栏菜单由 router children 自动生成，无需改 Sidebar。

## Risks / Trade-offs

- [转发监听端口对公网开放，无外部客户端认证] → 这是“暴露服务”的预期语义；v1 只提供每转发并发上限，操作员自行控制暴露范围；后续可加 CIDR/认证。
- [16 位 key 与 0xB5 内容进入 http_bind_worker 任务日志] → 与 0xB3 的会话 key 同类风险；API 输出强制脱敏，worker 不回显 key；长期 key 的风险在 proposal 中明示。
- [AES-CBC 使用 key 作 IV、无 MAC] → 只防被动嗅探，不防在途篡改；与 pty 现状一致，未擅自升级格式。
- [控制/数据面默认明文 ws，key 在查询串] → 依赖可信网络或 wss 反代；与 pty/nc 现状一致。
- [worker 重启时端口可能被其他进程占用] → 该条目标记 bind_error 并 30 秒退避重试，其他转发继续；列表可见 last_error。
- [Docker 无法发布运行期任意端口] → 默认映射 `30000-30099` 并由 master/UI/worker 三重校验；文档提供 host 网络备选。
- [后门控制连接被伪造 key 抢占] → key 是 bearer secret；v1 不做双向认证，持有 key 者可接管控制隧道，需按接入密钥同等保护。
- [外部客户端无认证 + 并发上限] → 每转发默认 128 个 stream、64 个 pending；超限关新连接，不阻塞 accept。
- [任务日志保留长期 key] → 受控基础设施内的敏感数据；若后续要求更强隔离，可另开提案将 0xB5 任务内容加密存储。

## Migration Plan

1. 部署 `proxy_worker`（首启生成 `proxy_worker.json` 与 `key.txt`，生成随机 `route_path`；配置 `forward_bind`、`forward_public_host`、`port_min/port_max`；`keys.key` 与既有 http/pty/file 对齐）。
2. 升级 master 与前端；台账无需迁移，代理节点由操作员按 IP + gRPC 端口 + 16 位密钥添加，Discover 自动识别 `proxy`。
3. 重新生成/投递使用新模板的后门；存量后门收到 0xB5 会回报「不支持该功能」，不影响既有任务。
4. 在代理管理页创建转发，验证监听、隧道、外部访问、断线重连、关闭与审计。
5. 回滚：停止 proxy_worker 并从台账移除节点；master/前端回退到不含 proxy 的版本即可。`proxy_worker.db` 可保留（旧版本不读），不影响既有能力。

## Open Questions

- 后续是否需要为外部客户端增加来源 CIDR 白名单、连接数/带宽配额与告警。
- 转发面是否需要 wss/TLS 或与代理节点 gRPC 复用证书。
- 是否为 0xB5 任务内容在 http_bind_worker 侧加密存储，降低长期 key 落库风险。
- 是否需要「全部代理节点转发汇总」视图（当前按节点选择，与 NC 面板一致）。
