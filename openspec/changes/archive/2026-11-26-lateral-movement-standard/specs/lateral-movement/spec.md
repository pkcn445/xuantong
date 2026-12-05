# Spec Delta

## ADDED Requirements

### Requirement: 横向链路的角色、归属与单一出口

横向链路 MUST 区分四类角色：**出口后门（父级）**、**内网后门（叶子）**、**链路**、**监听器节点**。父级 MUST 是已经在某个监听器节点上线、且 `caps` 含 `lateral_parent_v1` 的后门；叶子 MUST 是由该监听器节点编译、`caps` 含 `lateral_leaf_v1` 的后门；链路 MUST 由 32 个十六进制字符（16 字节）的 `link_id` 标识。

一棵横向树（父级与全部后代）MUST 只属于同一个监听器节点。叶子主机的会话、任务队列、结果与离线判定 MUST 在该节点本地完成；master MUST NOT 转发横向链路的任何字节，MUST NOT 跨节点拼装一棵树。master 在创建链路时若发现父级归属节点与叶子载荷生成节点不一致，MUST 拒绝。

横向链路 MUST 是监听器节点的可选能力，MUST NOT 引入第六类 worker；控制台的节点类别 MUST 仍为 `listener`/`nc`/`pty`/`file`/`proxy` 五类，链路信息挂在 host 上。

#### Scenario: 父级与叶子归属同一节点

- **WHEN** 操作员对某个 listener 节点上的在线父级创建横向链路
- **THEN** 叶子的主机记录、任务队列与链路记录 MUST 全部落在该 listener 节点
- **AND** master MUST NOT 保存或转发链路的字节流

#### Scenario: 跨节点父级被拒绝

- **WHEN** 创建请求里的父级不属于目标 listener 节点
- **THEN** master MUST 返回可读失败
- **AND** MUST NOT 编译载荷、MUST NOT 落链路记录

#### Scenario: 不新增第六类节点

- **WHEN** 支持横向链路的 listener 节点被添加到 master
- **THEN** 台账 `kind` MUST 仍为 `listener`，规范标识 MUST 仍由其协议声明（内置 `http/v1`）
- **AND** 节点列表 MUST NOT 出现新的节点类别

### Requirement: 横向链路支持 SMB 与 TCP 传输绑定

支持横向的 Windows 节点 MUST 支持 `smb` + `bind` 与 `tcp` + `bind`/`reverse`；非 Windows 节点 MUST 支持 `tcp` + `bind`/`reverse`。`smb` + `bind` 时叶子创建管道服务器、父级拨 `\\<target>\pipe\<name>`；`tcp` + `bind` 时叶子监听、父级拨 `<target_host>:<port>`；`tcp` + `reverse` 时父级监听、叶子拨 `<parent_host>:<port>`。`smb` + `reverse` MAY 实现；未实现时节点 MUST NOT 在能力中声明 `lateral_smb_reverse_v1`。`smb` 只允许 Windows 父级与 Windows 目标；任一不是 Windows 时 master 与 worker MUST 拒绝。SMB 传输 MUST 使用 `PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT`，MUST NOT 依赖消息边界。管道名 MUST 不可预测（至少 8 位随机串），MUST NOT 使用 `msagent_*`、`postex_*`、`status_*` 等公开特征名，MUST 在链路存续期内固定并在重连时复用。管道 DACL MUST 收紧到运行叶子的账户、SYSTEM/Administrators 与父级实际使用的账户或计算机账户，MUST NOT 授予 `Everyone`/`ANONYMOUS` 完全控制。

TCP 监听端 MUST 限制并发连接数（建议 ≤ 4），MUST 在链路存续期内复用同一端口，MUST NOT 把同一端口分配给另一条链路。地址 MUST 按标准校验形状：管道名为 `[A-Za-z0-9._-]{1,64}`、TCP 为 `host:port`（端口 1–65535）、`link_id` 为 32 个十六进制字符；含 `|`、空白、控制字符或非法端口的值 MUST 在 master 与 worker 两侧都被拒绝。

#### Scenario: SMB bind 链路

- **WHEN** 操作员选择 Windows 父级、`transport=smb`、`direction=bind` 与合法管道名创建链路
- **THEN** 叶子载荷 MUST 在目标上创建 byte 模式命名管道服务器
- **AND** 父级 MUST 拨 `\\<target>\pipe\<name>` 并在成功后开始字节中转
- **AND** 链路两端 MUST 在管道上完成 `xt-lateral/v1` 握手后才承载控制面字节

#### Scenario: 非 Windows 使用 SMB 被拒绝

- **WHEN** 父级或目标任一不是 Windows，操作员仍提交 `transport=smb`
- **THEN** master MUST 拒绝并且不下发任何任务
- **AND** 即使请求绕过 master 到达 worker，worker MUST 以业务失败拒绝

#### Scenario: TCP reverse 链路

- **WHEN** 操作员选择 `transport=tcp`、`direction=reverse` 与合法父级监听端口
- **THEN** 父级 MUST 监听该端口并接受叶子的出站连接
- **AND** 叶子 MUST 在连接上作为握手发起方
- **AND** 多余并发连接 MUST 被拒绝且不影响已建立的链路

#### Scenario: 非法地址被拒绝

- **WHEN** 创建请求中的管道名含 `\`、`/`、`..`、`|`，或 TCP 地址缺端口/端口越界
- **THEN** master MUST 拒绝并且不下发任何任务
- **AND** 即使请求绕过 master 到达 worker，worker MUST 以业务失败拒绝

### Requirement: 链路使用端到端加密的 xt-lateral/v1 协议

链路 MUST 在可靠、有序、双向字节流上运行 `xt-lateral/v1`：先握手，再发送带 AEAD 的帧。握手 MUST 使用 `link_key` 做 HMAC-SHA256 双向认证，并交换 32 字节随机 nonce 与时间戳；双方 MUST 校验 MAC、版本与时间戳偏差 ≤ 300 秒，失败即关闭连接，MUST NOT 发送任何业务字节。握手完成后 MUST 用 HKDF-SHA256 从 `link_key`、`link_id` 与双方 nonce 派生两个方向不同的 32 字节密钥，使用 AES-256-GCM 加密每一帧。

帧 MUST 使用 24 字节头部（magic `XTLF`、版本、类型、flags、`stream_id`、`seq`、长度），头部作为 AAD；`seq` MUST 每个方向从 1 严格递增，接收方 MUST 拒绝重复或跳号的 `seq`。单帧明文 MUST ≤ 64 KiB；未知版本、未知帧类型、未协商的能力使用 MUST 关闭链路，MUST NOT 静默丢弃。

链路 MUST 支持 stream 多路复用：stream 0 为第一条控制面连接，双方可经 `OPEN(control)` 新开控制连接；后续 stream id 按发起方奇偶分配，MUST NOT 复用已关闭的 id。每条 stream MUST 被还原成实现 `net.Conn` 语义的连接（含 Read/Write/Close/SetDeadline；deadline 可映射为链路空闲超时），以便直接交给既有控制面 handler。每个 stream MUST 有 256 KiB 初始窗口与 `WINDOW` 额度归还；链路总缓冲 MUST 有上限（建议 1 MiB），超限 MUST 以 `LINK_CLOSE` code=7 关闭。任一方 30 秒无帧 SHOULD 发 `PING`，90 秒无任何帧 MUST 关闭链路。

叶子控制面 MUST 沿用与直连载荷相同的 scheme（`http`/`https`）；TLS MUST 在链路内端到端终止（监听器节点用与控制面相同的证书配置），MUST NOT 因横向把 `https` 降级为 `http`。链路 AEAD 与控制面 TLS 同时存在（双层加密）是可接受的。
#### Scenario: 握手认证失败

- **WHEN** 叶子使用错误的 `link_key` 发起 HELLO，或 HELLO 的 MAC/时间戳不合法
- **THEN** 监听器节点 MUST 关闭连接并且不创建 host 记录
- **AND** MUST NOT 发送任何控制面响应

#### Scenario: 帧被篡改或重放

- **WHEN** 链路上的密文被修改，或同一 `seq` 的帧被重复提交
- **THEN** 接收方 MUST 以 AEAD 失败/序号错误关闭链路
- **AND** MUST NOT 把明文交给控制面 handler

#### Scenario: 多路复用控制连接

- **WHEN** 叶子的 HTTP 客户端并发打开多条控制连接
- **THEN** 叶子 MUST 在既有链路上用 `OPEN(control)` 开新 stream
- **AND** MUST NOT 重新握手或建立第二条链路
- **AND** 每条 stream MUST 被还原成独立连接交给同一控制面 handler

#### Scenario: 超限关闭

- **WHEN** 对端发送超过 64 KiB 的单帧，或链路缓冲超过实现上限
- **THEN** 接收方 MUST 关闭链路并给出协议/流控错误
- **AND** MUST NOT 无界分配内存

### Requirement: 监听器节点提供随机路径的中继端点

监听器节点 MUST 在控制面同一 HTTP(S) 服务上挂载一个随机路径的 GET 中继端点（配置项 `lateral.route`），MUST NOT 占用 `API[]` 的 6 个下标，MUST NOT 改变控制面 6 条路由。端点 MUST 要求 `X-XT-Relay-Key` 与 `X-XT-Edge-Id` 请求头；节点 MUST 以常数时间比较 `relay_key`，并校验 link 存在、状态允许、`edge_id` 等于 link 的父级、该 link 没有已连接的活跃中继。同一 link 出现新中继时，节点 MUST 以关闭码 4006 关闭旧连接并接受新连接（审计）。

鉴权失败 MUST 返回与未匹配路由相同的伪装响应（或 404），MUST NOT 暴露「路径存在但密钥错误」。WebSocket 升级后 MUST 发送 `ready|<link_id>` 文本帧（客户端先发 `hello|xtlateral-relay/v1|<link_id>|<edge_id>`），随后二进制帧只承载链路字节。节点 MUST 清除 HTTP Server 继承的读写 deadline，改用应用层 PING/PONG；MUST 限制单帧 ≤ 64 KiB、单链路缓冲 ≤ 1 MiB，超限 MUST 以 4004 关闭。关闭码 MUST 区分 4001 revoked、4002 expired、4003 mismatch、4004 protocol/backpressure、4005 shutting_down（可重试）、4006 superseded。

#### Scenario: 中继建立

- **WHEN** 父级带正确的 `relay_key`/`edge_id` 连接中继端点并发送 `hello`
- **THEN** 节点 MUST 完成 WebSocket 升级并回复 `ready|<link_id>`
- **AND** 后续二进制帧 MUST 被喂给该 link 的链路会话

#### Scenario: 错误密钥或错误父级

- **WHEN** 请求的 `relay_key` 错误，或 `edge_id` 不是该 link 的父级
- **THEN** 节点 MUST 拒绝升级并返回伪装响应/404
- **AND** MUST NOT 创建链路会话或改变 link 状态

#### Scenario: 新中继接管

- **WHEN** 同一 link 已有活跃中继，父级进程重启后又用同一 key 建立新中继
- **THEN** 节点 MUST 以 4006 关闭旧连接
- **AND** 接受新连接并把后续字节交给同一链路会话

#### Scenario: 长连接不被 HTTP 超时杀

- **WHEN** 中继建立后 120 秒内没有业务字节
- **THEN** 端点 MUST NOT 因 HTTP Server 的 ReadTimeout 关闭连接
- **AND** 必须由链路层 PING/PONG 或 90 秒空闲超时决定是否关闭

### Requirement: 链路身份绑定与主机元数据

监听器节点 MUST 在首次成功握手时把 `link_id` 绑定到叶子上报的稳定 `beacon_id`；后续重连 MUST 使用同一 `beacon_id`，不同值 MUST 被拒绝并审计。同一 `beacon_id` MUST NOT 同时通过直连与链路两条路径上线；先到者胜，后者 MUST 被拒绝并记录原因。同一 `link_id` 上出现第二个不同 `beacon_id` 时 MUST 拒绝。

链路主机 MUST 在 `HostInfoMsg` 的 additive `lateral` 字段中暴露：`link_id`、`parent_host_id`、`root_host_id`、`depth`（根为 0，直接子级为 1）、`transport`、`direction`、`parent_addr`、`state`。直连主机的 `lateral` MUST 为空。master MUST 在主机列表与详情展示这些字段，并对 `parent_host_id` 非空的主机显示「内网」标识。内网主机的 `remote_ip` MUST 使用父级出口地址或链路标识（如 `lateral:<link_id>`），MUST NOT 把虚拟连接的 `127.0.0.1` 当成目标出口地址展示。节点 MUST 为虚拟连接设置可区分的 `RemoteAddr`（父级出口地址或 `lateral:<link_id>`），MUST NOT 让全部叶子共享 `127.0.0.1`；按 IP 的握手限速 MUST 以该地址为准，或对链路连接单独限速/豁免。

#### Scenario: 首次握手绑定主机

- **WHEN** 叶子首次经链路完成握手并发送 alive
- **THEN** 节点 MUST 创建/更新对应 `beacon_id` 的 host，并写入 `lateral.link_id`、父级、根、深度、传输与方向
- **AND** master 主机列表 MUST 显示该主机为内网主机，父级指向出口后门

#### Scenario: 重连保持同一主机

- **WHEN** 链路断开后同一叶子以同一 `beacon_id` 重新握手
- **THEN** 节点 MUST 复用原 host 记录与任务队列
- **AND** MUST NOT 生成第二条 host 或第二个 link

#### Scenario: 不同 beacon_id 抢占链路

- **WHEN** 一个已绑定的 `link_id` 收到另一个 `beacon_id` 的 HELLO
- **THEN** 节点 MUST 拒绝该连接并记录审计
- **AND** 原 host 与原链路 MUST 保持不变

#### Scenario: 直连与链路冲突

- **WHEN** 同一 `beacon_id` 已通过直连在线，又经链路发起 alive
- **THEN** 节点 MUST 拒绝链路 alive 并给出可读原因
- **AND** MUST NOT 把原 host 改成内网主机

### Requirement: 链路生命周期、重连与级联

链路 MUST 有明确状态：`pending`（载荷已生成、未上线）、`active`（中继与叶子会话在线）、`offline`（中继断开或心跳超时）、`closed`（操作员撤销）、`expired`（pending/offline 超过 TTL）、`orphaned`（父级被移除或不可恢复）。状态 MUST 由监听器节点维护并经 `ListLateralLinks`/`HostInfoMsg.lateral` 透出。

叶子在传输断开后 MUST 以指数退避（1s、2s、4s…最多 60s，±20% 抖动）重连，直到收到 `LINK_CLOSE` 的不可重试原因（revoked/expired/parent_gone）。节点 MUST 在链路断开后保留 host 与 link 记录并把状态置 `offline`；重连成功后 MUST 恢复 `active`。`pending` 超过 `lateral.pending_ttl_seconds` MUST 置 `expired`。

父级 host 被移除、父级链路被撤销或父级进程退出超过 TTL 时，节点 MUST 关闭其全部子链路，并把后代 host 标记为 `orphaned`/离线；MUST NOT 静默删除后代 host 行。操作员删除带活跃子链路的 host 时，master MUST 要求先确认级联，并逐条撤销子链路。

#### Scenario: 断线重连

- **WHEN** SMB 管道或 TCP 连接因网络抖动断开，叶子进程仍在运行
- **THEN** 叶子 MUST 按退避重连并在成功后恢复同一 link/host
- **AND** 节点 MUST 在断开期间把链路置 `offline`，主机按既有 grace 判离线
- **AND** MUST NOT 要求操作员重新创建链路

#### Scenario: 撤销后停止重连

- **WHEN** 操作员撤销链路，节点关闭中继并在链路上发送 `LINK_CLOSE` code=3
- **THEN** 叶子 MUST 停止重连
- **AND** 后续同 `link_id` 的握手 MUST 被拒绝

#### Scenario: 父级移除级联

- **WHEN** 操作员移除一个带活跃子链路的父级 host
- **THEN** 节点 MUST 关闭全部子链路
- **AND** 后代 host MUST 变为 `orphaned`/离线且仍可在列表看到
- **AND** MUST NOT 把后代 host 行静默删除

#### Scenario: pending 超时

- **WHEN** 链路创建后超过 `pending_ttl_seconds` 仍无叶子上线
- **THEN** 链路 MUST 置 `expired`
- **AND** 后续 `GetLateralTask` MUST 拒绝返回任务内容

### Requirement: 监听器横向配置、上限与失败关闭

监听器 `config.json` MUST 新增 additive `lateral` 段，至少包含：`enabled`、`route`、`max_links`、`max_depth`、`max_streams`、`pending_ttl_seconds`、`offline_ttl_seconds`、`relay.{enabled,allow,max_streams,max_bytes_per_stream}`。`route` MUST 在首启由随机前缀与随机标识生成并落盘，后续启动 MUST 复用；旧配置缺少该段时 MUST 补默认值并原子写回，MUST NOT 覆盖运维的其它手工修改。

`lateral.enabled=false` 时 `CreateLateralLink` MUST 以业务失败拒绝（或方法回 `UNIMPLEMENTED`，二者取一致行为），`ListLateralLinks` MUST 返回空；节点 MUST NOT 监听中继端点。超过 `max_links`/`max_depth`/`max_streams` MUST 以业务失败拒绝，MUST NOT 驱逐已有链路。`relay.enabled` 默认 false、`relay.allow` 默认空，二者共同构成数据面中转的默认拒绝。

#### Scenario: 首启生成并复用 route

- **WHEN** 监听器节点首次以新版本启动且配置无 `lateral` 段
- **THEN** 节点 MUST 生成随机 `lateral.route` 并写回配置
- **AND** 重启后 MUST 复用同一 route
- **AND** 运维手工修改的其它字段 MUST 保留

#### Scenario: 关闭横向能力

- **WHEN** `lateral.enabled=false`
- **THEN** 创建链路 MUST 以业务失败拒绝
- **AND** 中继端点 MUST NOT 提供服务
- **AND** 既有主机与任务 MUST 不受影响

#### Scenario: 超过上限

- **WHEN** 节点活跃链路数已达 `max_links`
- **THEN** 新的 `CreateLateralLink` MUST 以业务失败拒绝
- **AND** MUST NOT 关闭或驱逐已有链路

#### Scenario: 默认拒绝数据面中转

- **WHEN** `lateral.relay.enabled=false` 或 `allow=[]`
- **THEN** 所有 `OPEN(connect)` MUST 被拒绝
- **AND** 叶子仍可跑纯控制面任务

### Requirement: 父级通过 0xB6/0xB7 执行字节中继

`0xB6`（`LATERAL_LINK`）内容 MUST 为以下两种之一：

```
xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
xtl1|stream|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
```

`0xB7`（`LATERAL_UNLINK`）内容 MUST 仅为 `link_id`。父级 MUST 解析并校验全部字段；非法内容 MUST 回报失败且不建立任何连接。父级 MUST 以 `link_id` 在进程内去重；重复任务 MUST 回报「链路任务已在运行」且不建第二条。

父级 `ws` 形式 MUST 先连中继 WebSocket（`X-XT-Relay-Key`、`X-XT-Edge-Id` 头，`hello`/`ready` 文本帧），再拨/听叶子传输；`stream` 形式 MUST 在自己上行链路上 `OPEN(relay, link_id)` 并等待 `OPEN_OK`。父级 MUST 只做「叶子传输 ⇄ 中继通道」的字节 copy，MUST NOT 解析 `xt-lateral/v1` 帧、MUST NOT 做 AEAD、MUST NOT 读取或持有 `link_key`。中继 MUST 在独立 goroutine 中运行，MUST NOT 阻塞心跳循环；`0xB6` 的任务结果在启动/失败时回报，后续状态由链路台账体现。传输或中继断开且任务未超时、未收到 `0xB7` 时 MUST 按 `retry_interval` 重连；收到 401/403/404 或关闭码 4001/4002/4003/4006 MUST 永久退出。

父级 MUST NOT 在任务结果、日志或任何落盘位置写入 `relay_key`；结果只回报「中继已启动/已停止/失败原因」。未声明 `lateral_parent_v1` 的旧后门收到 0xB6 MUST 回报「不支持该功能」并继续心跳。

#### Scenario: 启动 SMB 中继

- **WHEN** Windows 父级收到内容为 `xtl1|ws|ws://…|…|…|smb|bind|\\\\10.0.0.9\\pipe\\x1|600|5` 的 0xB6
- **THEN** 父级 MUST 先连中继并收到 `ready`，再拨 `\\10.0.0.9\pipe\x1`
- **AND** 拨通后 MUST 双向 copy 字节直到 0xB7、中继关闭或超时
- **AND** 任务结果 MUST NOT 含 `relay_key`

#### Scenario: 重复 0xB6 被去重

- **WHEN** 同一 `link_id` 的中继已经在运行，父级又收到一条 0xB6
- **THEN** 父级 MUST 回报「链路任务已在运行」
- **AND** MUST NOT 建立第二条中继或第二条管道连接

#### Scenario: 撤销后停止

- **WHEN** 父级收到内容为 `link_id` 的 0xB7
- **THEN** 父级 MUST 关闭中继与叶子传输并清理本地映射
- **AND** 重复 0xB7 MUST 幂等成功

#### Scenario: 旧后门降级

- **WHEN** 未声明 `lateral_parent_v1` 的旧后门收到 0xB6
- **THEN** 它 MUST 回报「不支持该功能」并继续按心跳运行
- **AND** master MUST 在任务日志中如实展示该回报

### Requirement: master 通过可选 RPC 编排链路与载荷

`ListenerWorkerService` MUST 增加四个可选方法：`CreateLateralLink`、`RevokeLateralLink`、`ListLateralLinks`、`GetLateralTask`。未实现时 MUST 回 `UNIMPLEMENTED`；master MUST 用可选调用路径，MUST NOT 把 `UNIMPLEMENTED` 写成节点离线原因。

`CreateLateralLink` MUST 由父级所属的 listener 节点执行：校验父级在线与 `lateral_parent_v1`、校验传输/方向/地址/平台/深度/`max_links`、校验 master 生成的 `link_id` 未被占用，派生 per-link 密钥，编译带 `lateral` 配置的叶子载荷，经 `push_grants` 推送到文件节点，落 `lateral_link`（pending），返回产物 object key/sha256 与父级/叶子地址。master MUST NOT 自行编译叶子载荷，MUST NOT 跨节点拼装。

`GetLateralTask` MUST 只对 `pending`/`offline` 且中继未连接的 link 返回 0xB6 内容；对 `active`、`closed`、`expired` MUST 返回业务失败。`RevokeLateralLink` MUST 关闭中继与链路会话、置 `closed`，并幂等；请求带 `purge=true` 时，若 link 已 `closed`/`expired`，节点 MUST 删除记录，对 `active`/`pending` MUST 拒绝 purge。`ListLateralLinks` MUST NOT 返回 `link_key`/`relay_key`。

master 控制台 API MUST 提供 `list/create/start/close/remove` 五条路由：`list` 要 `host:view`，其余要 `host:danger`。`start` MUST 取 `GetLateralTask` 内容并立即以 `SendCommand` 下发 0xB6，MUST NOT 把含 `relay_key` 的原文返回浏览器或写入任何持久化位置（任务日志只存掩码后的内容）。浏览器响应 MUST NOT 含 `relay_key`、`link_key` 或 0xB6 正文。

#### Scenario: 创建链路并生成载荷

- **WHEN** 操作员对在线父级提交合法创建请求
- **THEN** worker MUST 编译叶子载荷并推到文件节点
- **AND** master MUST 落一条 pending 链路并展示可下载产物
- **AND** 响应 MUST NOT 含任何密钥

#### Scenario: 启动链路

- **WHEN** 操作员点「启动链路」且链路为 pending/offline
- **THEN** master MUST 取 0xB6 内容并向父级 `SendCommand`
- **AND** MUST NOT 把 0xB6 内容写入审计、任务摘要或浏览器响应

#### Scenario: 已连接时拒绝重新下发

- **WHEN** 链路已 `active` 且中继在线，操作员再次点「启动链路」
- **THEN** `GetLateralTask` MUST 返回业务失败并说明中继已建立
- **AND** master MUST 把失败原样提示，不重试

#### Scenario: 旧节点降级

- **WHEN** 目标 listener 节点未实现四个方法
- **THEN** master MUST 提示「节点未升级，不支持横向链路」
- **AND** MUST NOT 写台账 `last_error`、MUST NOT 改变节点在线状态

#### Scenario: 删除已关闭链路

- **WHEN** 操作员删除一条已 `closed`/`expired` 的链路
- **THEN** master MUST 以 `purge=true` 调 `RevokeLateralLink`
- **AND** 节点 MUST 删除该记录
- **AND** 对 active/pending 记录 MUST 拒绝删除并提示先撤销

### Requirement: 数据面中转默认关闭并按目标白名单放行

叶子声明 `lateral_relay_v1` 时 MAY 在数据面直连失败后经 `OPEN(connect, host:port)` 请求监听器节点代拨。监听器节点 MUST 默认拒绝（`lateral.relay.enabled=false` 或 `allow=[]`），只有目标命中 `lateral.relay.allow` 的 `CIDR:port`/`host:port` 白名单时才放行。放行目标 MUST 是任务内容中给出的确切地址；节点 MUST NOT 提供任意目标 CONNECT API、SOCKS 或 UDP。

数据面中转 MUST 复用既有一次性凭据/会话密钥：文件面凭据握手、终端会话密钥、代理 stream key 仍由叶子与目标节点端到端校验，listener 节点只做 TCP 中继、MUST NOT 解密业务。节点 MUST 限制单链路并发中转 stream 数与单 stream 字节数；超限 MUST 返回 `OPEN_ERR` 并审计。拒绝时叶子 MUST 把任务回报失败并附可读原因，MUST NOT 改走直连重试到超时。

#### Scenario: 白名单内代拨

- **WHEN** 叶子对文件面地址发起 `OPEN(connect)` 且目标命中 `relay.allow`
- **THEN** 节点 MUST 拨该目标并双向转发字节
- **AND** 文件面凭据仍由叶子与文件节点端到端校验

#### Scenario: 白名单外拒绝

- **WHEN** 叶子请求的目标不在 `relay.allow`
- **THEN** 节点 MUST 返回 `OPEN_ERR` code=8
- **AND** MUST NOT 尝试任何网络连接
- **AND** 叶子 MUST 把对应任务回报失败

#### Scenario: 默认关闭

- **WHEN** 监听器节点未配置 `lateral.relay` 或 `enabled=false`
- **THEN** 所有 `OPEN(connect)` MUST 被拒绝
- **AND** 叶子仍可跑纯控制面任务

### Requirement: 链路密钥与安全边界

`link_key` 与 `relay_key` MUST 都是 per-link 的 256 位密钥，MUST NOT 跨链路/跨节点复用，MUST NOT 是编译期写死的部署级共享密钥。`link_key` MUST 只由叶子与监听器节点持有；父级 MUST NOT 持有。`relay_key` MUST 只出现在 0xB6 内容与中继握手头中，MUST NOT 以明文写入任务日志、结果、审计或任何落盘表。

监听器节点 MUST 从节点本地 `node_secret` 派生（`HMAC-SHA256` + 域分离）或随机生成后用节点本地密钥加密落盘；MUST NOT 落盘 `link_key` 明文。`node_secret` MUST 为 32 字节、节点本地、不离开节点；轮换会使未撤销链路失效，节点 MUST 在文档中明示。

中继端点 MUST 使用随机路径，MUST 以常数时间比较 `relay_key`，MUST 校验 `edge_id` 等于 link 的父级，MUST 在无 key/错 key 时返回与未匹配路由相同的伪装响应。升级 WebSocket 后 MUST 清除 HTTP Server 继承的 deadline，MUST 使用应用层 PING/PONG 与 90 秒空闲超时。链路 MUST 失败关闭：版本不符、握手失败、AEAD/序号失败、能力未声明、地址非法、中继鉴权失败一律拒绝，MUST NOT 回落明文或直连。

#### Scenario: 父级不持有 link_key

- **WHEN** 父级执行 0xB6 中继
- **THEN** 父级进程内 MUST NOT 出现 `link_key`
- **AND** 它只能看到叶子链路的密文字节

#### Scenario: relay_key 不落库

- **WHEN** master 下发 0xB6 后查询任务日志、执行日志与链路列表
- **THEN** `relay_key` MUST 显示为 `***` 或完全不存在
- **AND** 任何列表/详情响应 MUST NOT 回显 `relay_key`

#### Scenario: 中继端点错误密钥

- **WHEN** 客户端用错误 `relay_key` 或不存在路径访问中继端点
- **THEN** 节点 MUST 返回伪装响应或 404
- **AND** MUST NOT 暴露「路径存在但密钥错误」

#### Scenario: 不回落直连

- **WHEN** 链路连接失败且叶子配置未显式开启 `fallback_direct`
- **THEN** 叶子 MUST 按退避重连链路
- **AND** MUST NOT 改走直连监听器节点

### Requirement: SDK 提供横向链路可选接口与实现包

监听器 SDK MUST 提供可选接口 `LateralProvider`（四个方法与 RPC 逐字对应）。实现它 MUST 在 `Options.Features` 声明 `workersdk.FeatureLateralV1`（`lateral_v1`）；声明与实现不一致时 SDK MUST 拒绝启动。未实现时四个 RPC MUST 回 `UNIMPLEMENTED`，master 按既有可选能力降级。实现 `lateral_v1` 的节点 MUST 同时实现 `Builder`（叶子载荷由本节点编译）；SDK SHOULD 在启动期校验该蕴含关系。

SDK MUST 提供 `sdk/lateral` 链路实现包：`Config`、`Dial`、`Link.OpenStream`、`Link.Close`、传输接口与内置 TCP 传输；SMB 传输由 Windows 构建标签的实现者提供，MUST NOT 破坏非 Windows 构建。`sdk/lateral` MUST NOT 包含主机台账、任务队列、master RPC 或编排逻辑。`sdk/lateral/task` MAY 提供 0xB6/0xB7 内容编解码，但 MUST NOT 进入 worker 的原样转发路径。

SDK MUST 新增 `sdk/spec/lateral-movement.md` 规范正文，并同步 `sdk/spec/README.md`、`sdk/spec/rpc/listenerworker.md`、`sdk/spec/rpc-manifest.json`、`sdk/CHANGELOG.md`、`sdk/docs/rpc-spec.md`。`sdk/conformance` MUST 把四个方法列为可选方法；`workercheck` SHOULD 对声明 `lateral_v1` 的节点调用 `ListLateralLinks` 并校验方法存在。

#### Scenario: 第三方实现可选接口

- **WHEN** 第三方 listener 实现 `LateralProvider` 并声明 `lateral_v1`
- **THEN** SDK MUST 正常启动并把特征写入 `meta_json.features`
- **AND** master MUST 把该节点纳入可创建链路的节点集合

#### Scenario: 声明但未实现

- **WHEN** 节点声明 `lateral_v1` 但没有实现 `LateralProvider`
- **THEN** SDK MUST 拒绝启动并给出可读原因
- **AND** MUST NOT 以「运行期再报 UNIMPLEMENTED」的方式带病上线

#### Scenario: 未实现时降级

- **WHEN** 旧节点未实现四个方法
- **THEN** 四个 RPC MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 走可选能力降级，不把该错误写成节点离线原因

### Requirement: 控制台、权限、审计与 MCP 面

master 控制台 MUST 在主机详情提供「横向链路」面板：父级显示子链路列表与「创建链路」入口，叶子显示父级/根/深度/传输/方向/状态与「断开」入口；`pending`/`offline` 链路 MUST 提供「启动/重新下发」。主机列表 MUST 对 `lateral.parent_host_id` 非空的主机显示「内网」标识。入口 MUST 只对在线且 `caps` 含 `lateral_parent_v1` 的父级显示；不满足时 MUST 给出可读原因，MUST NOT 静默隐藏全部入口。

权限 MUST 复用 `host:view`（列表）与 `host:danger`（create/start/close/remove）。审计 MUST 记录 `lateral_create`、`lateral_start`、`lateral_close`、`lateral_remove`，含操作人、`link_id`、父级/目标、transport/direction；MUST NOT 记录 `link_key`/`relay_key`/0xB6 正文。`0xB6` 的 `relay_key` 段 MUST 在任务日志落库与 master 展示中掩码为 `***`。

MCP MUST 提供 `host.lateral.list`（safe）、`host.lateral.create`（dangerous，走审批）、`host.lateral.start`（normal）、`host.lateral.close`（normal）、`host.lateral.remove`（dangerous）。工具参数与返回 MUST NOT 含密钥；`create` 只回 object key/sha256。

#### Scenario: 父级入口按能力显示

- **WHEN** 操作员打开一个在线但未声明 `lateral_parent_v1` 的主机
- **THEN** 「创建链路」入口 MUST 置灰或不显示
- **AND** MUST 给出「需重新编译并部署带横向能力的后门」类原因

#### Scenario: 叶子详情展示链路

- **WHEN** 操作员打开一台内网主机
- **THEN** 详情 MUST 显示父级主机、根、深度、传输、方向与链路状态
- **AND** MUST 提供「断开链路」

#### Scenario: 审计不含密钥

- **WHEN** 操作员创建/启动/断开链路
- **THEN** 执行日志 MUST 记录动作、link_id、父级/目标与 transport/direction
- **AND** MUST NOT 出现 `link_key`、`relay_key` 或 0xB6 正文

#### Scenario: MCP 创建走审批

- **WHEN** AI 调用 `host.lateral.create`
- **THEN** master MUST 创建 pending 审批并返回 approval_id
- **AND** 批准前 MUST NOT 编译载荷或落链路记录
