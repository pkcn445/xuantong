# Design

## Context

约束来自现有实现，本提案不改：

- **控制面是 6 条固定下标路由**，`API[4]` 为预留槽位（原终端槽位，终端已独立到 pty 节点）不得挂业务；数据面 7 条。路由前缀/条数一变，已编译后门集体失联（`beacon-protocol`）。
- **任务内容由 master 拼装、监听器只排队**；结果按 `(host_id, token)` 回写；worker 在 `SendCommand` 里不解析 `content`（`beacon-protocol` / `rpc-contract`）。
- **监听器节点协议中立**：master 只经 `ListenerWorkerService` 管主机、下发任务、取结果；监听器与后门之间怎么通信由实现者定义（`worker-sdk`）。横向标准因此只能约束「监听器 ↔ 自己的后门」这一段与「master 可观测的语义」，不能要求所有第三方换传输。
- **没有部署级共享密钥**：每个节点只认自己的 access_key；数据面密钥由目标节点按会话/按 stream 铸发；master 不持有数据面密钥材料。
- **主机台账在监听器本地**（`c2_hostinfo`），master 按需经 gRPC 查询；master 不缓存主机、不转发字节流。
- **监听器节点的控制面 HTTP 服务有 120s ReadTimeout / 300s WriteTimeout**（`workersdk.ServeTLS`），长连接端点必须自行清 deadline 并做应用层保活。

## Goals / Non-Goals

**Goals**

- 给「内网后门」一条可被 master 统一编排、可被第三方监听器实现者按标准复现的横向链路：SMB 命名管道与 TCP，bind/reverse，父级中继，host 元数据，链路生命周期。
- 父级后门是**笨管道**：不解析、不解密、不持有叶子密钥；这样多跳、第三方协议、不同传输都不用改父级。
- 每链路一密、失败关闭、不回落明文/直连；master 不持久化链路密钥；任务日志/展示不泄露 `relay_key`。
- 不改变控制面 6 路由、数据面 7 路由、`0xA1`–`0xB5` 内容与 `(host_id, token)` 匹配；叶子仍是「普通后门」，只是传输层换了。
- 第三方按 `listenerworker.LateralProvider` + `sdk/lateral` + `sdk/spec/lateral-movement.md` 就能实现合规的横向能力；不合规时 master 可预期地降级。

**Non-Goals**

- **不做内置 psexec / WMI / WinRM / SSH / schtasks 自动投递**。v1 的 `technique` 只有 `manual`：操作员用既有文件投递/命令/执行能力把叶子载荷送到目标并执行，再点「启动链路」。自动化投递需要凭据使用、远程服务创建、目标侧清理等一整块语义，另立 `lateral-exec` 提案。
- **不做 staged / shellcode 横向载荷**。叶子必须是完整二进制（Windows exe / Linux ELF）；C stager 只认 HTTP 分段路由，无法在管道上跑。
- **不做多跳内置实现**。协议预留 `OPEN(relay)` 与 `stream` 形式的中继；v1 内置叶子只声明 `lateral_leaf_v1`（+ 可选 relay），不声明 `multi_hop`。第三方可实现，master 按 `lateral_multi_hop_v1` 放行。
- **不做 SOCKS / 任意目标代理**。横向链路只承载「这一个叶子的控制面与可选数据面连接」；端口转发仍由 `proxy_worker`（0xB5）承担。数据面中转是目标白名单的窄口，不是通用代理。
- **不做链路持久化到 master 库**。链路台账在监听器节点本地（与 `proxy_forward` 同构）；master 按需聚合。master 不存 `relay_key`/`link_key`/任务内容。
- **不改既有后门任务类型与路由数组**；不把中继端点塞进 `API[]`。
- **不做链路流量统计/图表/全局拓扑大屏**。v1 只做主机详情里的父子链与状态；可视化后续另案。

## Decisions

### D1：链路是「透明字节流 + 端到端 AEAD」，父级只搬字节

CS 的父级与子级共用同一套 Beacon 传输栈，父级负责把子级的 C2 帧封装进自己的通道。玄同的监听器协议是中立且可替换的，若让父级理解帧，每换一种监听器协议/加密就要改父级模板，第三方也无法复用。

采用：

- 叶子在 SMB/TCP 上跑 `xt-lateral/v1` 握手与帧，加密终点是**监听器节点**；父级只看到密文。
- 父级把「叶子传输字节」与「中继通道字节」双向 copy；它不需要 `link_key`，不需要解析 stream，不需要知道控制面是 HTTP 还是别的。
- 监听器节点把 stream 还原成 `net.Conn`，交给既有控制面 handler；叶子控制面请求与直连时完全同构。

**代价**：父级无法对叶子流量做任何内容级复用/压缩/缓存；每条叶子链路是一层 AEAD 与一次 copy。**收益**：协议中立、多跳可行、父级被拿下不泄露叶子明文、第三方实现成本低。

### D2：`link_key` 由监听器节点派生，`relay_key` 与它分离

- `link_key` 只有叶子与监听器节点持有：编译叶子载荷时写进产物；节点侧由 `node_secret + link_id` 派生（`HMAC-SHA256`，域分离），不落盘明文。这样节点重启后未撤销链路仍可恢复，不需要额外密钥库。
- `relay_key` 是父级 ↔ 节点的中继凭据，同样派生、per-link；它出现在 `0xB6` 内容里，父级只在内存持有、用完即弃。
- 父级**不持有** `link_key`；即使父级被样本分析，也只能拿到 `relay_key`（可被节点按 `edge_id` 约束、可撤销），不能解密叶子会话。
- 不用「全局链路密钥」：一台机器失守不会导致整树失守；`node_secret` 轮换会使未撤销链路失效，这是可接受的运维代价（文档写明）。

**备选（未采用）**：每链路随机生成后加密落库。可行，但需要节点本地密钥管理；派生方案复用既有 `keys.payload_secret`，零新增密钥库。标准允许实现者二选一，只要求「每链路、256 位、不共享、不落明文」。

### D3：中继走监听器节点的独立 WebSocket 端点，不挤进 6 条控制面路由

三种可选载体：

1. **独立 WebSocket 端点（采用）**：监听器节点在控制面同一 HTTP(S) 服务上挂一个随机路径，父级用 `relay_key` 升级，之后只传二进制字节。优点：低延迟、与父级心跳解耦、可承载长连接/大文件；实现与 `proxy_worker` 的控制/数据 WS 同构。
2. **心跳捎带**：把中继字节塞进心跳任务/结果。优点：不新增连接、最像 CS；缺点：受父级 sleep 限制（每条叶子任务延迟叠加）、要改控制面 JSON 与所有后门、任务内容大小受限。**未采用**，但标准把「载体」留为实现细节，第三方未来可加 `poll` 载体。
3. **占用 `API[4]` 或新增控制面路由**：直接违反 6 路由/下标 4 预留契约，已编译后门会错位。**拒绝**。

中继端点的安全边界：随机路径、`relay_key` 常数时间比较、`edge_id` 必须等于 link 的父级、无 key/错 key 返回与未匹配路由相同的伪装响应；升级后清 HTTP deadline、用链路层 PING/PONG；关闭码区分 revoked/expired/mismatch/backpressure。

### D4：链路台账在监听器节点，master 只聚合

- 链路是节点本地资源（和 `proxy_forward` 一样）：谁编译的叶子、谁持有会话、谁判离线，谁维护 `lateral_link`。
- master 不建 `lateral_link` 表：主机列表/详情已经带 `HostInfoMsg.lateral`；全局链路列表按需遍历 listener 节点调 `ListLateralLinks`。这样不会出现「master 表说 active、节点实际已经断了」的双写漂移。
- 代价：节点离线时链路列表不可查（主机列表同样不可查）；这是既有运维模型，不是新增缺陷。
- 级联：父级 host 被移除/链路撤销时，节点关闭子链路并把后代 host 标 `orphaned`/离线；master 不静默删后代行，操作员可见后清理。

### D5：v1 只做链路，投递与执行分离

CS 的 `jump psexec` / `remote-exec wmi` 是「投递并执行」的原语，与 SMB Beacon 的 bind/link 是两层。玄同 v1 明确只做第二层：

- `CreateLateralLink` 产出叶子载荷（可下载）+ 链路记录；`technique=manual`。
- 操作员用既有 0xA5/0xB2/0xA1 或自己的 tradecraft 把载荷送到目标并执行；再点「启动链路」下发 0xB6。
- `technique` 字段与 `lateral-exec/v1` 任务内容格式在标准里预留，后续提案实现自动化；master 只展示 payload 与链路，不假装会 psexec。

**理由**：自动投递需要处理凭据、远程服务创建、目标侧清理、失败回滚、EDR 对抗，是一整块独立能力；把它塞进本提案会让链路协议评审被投递细节淹没。

### D6：数据面中转默认关闭、白名单放行

叶子在受限内网通常也到不了 fileworker / pty_worker / proxy_worker。若不提供中转，叶子只能跑命令/进程/目录，文件与终端全废。

- 叶子声明 `lateral_relay_v1` 后，数据面拨号失败可走 `OPEN(connect, host:port)`；节点按 `lateral.relay.allow` 白名单拨号并双向转发。
- 默认 `enabled=false`、`allow=[]`（拒绝全部）；只允许任务内容里给出的确切目标；单 stream 字节上限；并发 stream 上限；失败返回 `OPEN_ERR` code=8。
- 一次性文件凭据、终端会话密钥仍在端到端协议里校验，节点只是 TCP 中继，不解密业务。
- 这不是通用代理：没有「任意 CONNECT」API，没有 SOCKS，没有 UDP。

### D7：不碰 6 条控制面路由，叶子仍是「普通后门」

叶子载荷的 `API[6]` 与直连载荷完全一样；`RAPI[7]` 也一样。链路只替换 HTTP 客户端的 `DialContext`：

- 叶子用 `http.Transport.DialContext` 返回 link stream；URL 仍是 `http(s)://SERVER:PORT`，只用于 scheme/Host/路径。
- 控制面 scheme 与直连载荷一致（`http` / `https`）：TLS 在链路内端到端跑，worker 的虚拟监听器用同一证书配置终止；链路 AEAD 仍强制，双层加密可接受，避免横向把 `https` 降级成 `http`。
- 多条控制连接通过 `OPEN(control)` 开新 stream，不重新握手。
- 结果仍是 `(host_id, token)`；worker 的 alive/心跳/结果/进程/目录 handler 不改语义。

### D8：能力与降级按既有「可选方法 + 特征」模式

- 节点：`meta_json.features` 增加 `lateral_v1`；实现 `LateralProvider` 才可声明，SDK 启动期一致性校验。
- 后门：`caps` 增加 `lateral_parent_v1` / `lateral_leaf_v1` / 传输与可选能力；master 只向声明的主机下发 0xB6。
- master：`CallListenerOptional` 调 4 个方法；`UNIMPLEMENTED` 只提示「节点未升级」，不写台账 `last_error`。
- 旧后门收到 0xB6/0xB7 按未知任务回报「不支持该功能」并继续心跳；旧 master 忽略 `lateral` 字段。

## Risks / Trade-offs

| 风险 | 影响 | 缓解 |
|---|---|---|
| 父级成为单点 | 父级掉线，整棵子树离线 | 链路状态可见、叶子退避重连、master 可换父级重投递；多跳/多父级不在 v1 |
| 中继 WS 被出口策略拦 | 父级连不上中继，链路建不起来 | 与父级控制面同 host:port，只多一个随机路径；失败结果可读；未来可加 `poll` 载体 |
| SMB 445/ACL 不通 | Windows bind 链路失败 | 任务结果回具体错误；文档给出 445/管道 ACL 要求；TCP bind/reverse 作为跨平台退路 |
| `node_secret` 轮换 | 未撤销链路全部失效 | 文档明示；轮换前先撤销/重投递；不做自动迁移 |
| 数据面中转被当代理 | SSRF / 横向扫描 | 默认关闭、CIDR:port 白名单、只允许任务内确切目标、字节/并发上限、审计 |
| 叶子载荷被样本分析 | `link_key` 泄露，可冒充叶子 | 载荷按后门产物权限（`implant:danger`）管理；链路绑定首见 `beacon_id`；可撤销 |
| 长连接被 HTTP 超时杀 | 中继反复断 | 升级后清 deadline，链路层 30s PING/90s 空闲；节点关闭码区分可重试/不可重试 |
| 多条 HTTP 连接队头阻塞 | 长任务结果阻塞心跳 | `OPEN(control)` 多 stream；叶子 HTTP Transport 允许多连接；单链路 stream 上限内 |
| 旧节点未升级 | 创建入口不可用 | 可选方法降级提示；不写离线原因；主机列表不受影响 |

## Migration

1. 升级 master 与 http_bind_worker；`lateral_link` 表由 AutoMigrate 新增，`c2_hostinfo` 加 `lateral_json` 列（可空，旧行不受影响）。
2. 监听器首次启动补 `lateral` 配置段与随机 `route`，写回 `config.json`（只改自己负责的字段，保留运维手工修改）。
3. 重新编译并投递带 `lateral_parent_v1` 的父级后门；旧父级不出现在可创建列表。
4. 创建链路：节点编译叶子载荷 → 操作员投递/执行 → 「启动链路」下发 0xB6 → 叶子经管道/TCP 握手 → 主机以「内网」出现。
5. 回滚：旧二进制忽略 `lateral` 段与 `lateral_json` 列，旧 master 忽略新 RPC/字段；已投递叶子会因节点不再监听中继而离线，需撤销链路后重投递。中继路径变更会使未撤销链路失效，撤销/重建即可。
