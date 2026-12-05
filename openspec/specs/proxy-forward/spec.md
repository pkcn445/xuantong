# proxy-forward Specification

## Purpose

定义端口转发代理节点如何统一管理多条固定目标转发：操作员手工指定监听端口与目标地址，master 编排代理节点铸发 16 位转发凭证并下发 0xB5，后门主动建立控制隧道，外部客户端流量经加密数据通道到达目标；转发可断线重连、重新下发、关闭与删除。

## Requirements

### Requirement: proxy_worker 以代理节点类型接入且统一管理多条转发

proxy_worker MUST 以 worker 类型 `proxy`、规范标识 `proxy/v1` 暴露 gRPC 控制面与 HTTP/WS 数据面，并遵循统一连接模型：启动不注册、无周期心跳、由操作员按 IP、gRPC 端口与 16 位接入密钥添加。节点 MUST 在 `GetStatus` 的 `meta_json` 中返回 `public_addr`、`route_path`、`forward_bind`、`forward_public_host`、`port_min` 与 `port_max`。

`port_min`/`port_max` MUST 共同界定允许绑定的监听端口区间，缺省 MUST 为 `20000`/`60000`；配置显式给出时 MUST 沿用（存量部署的窄区间照旧生效，需要更大区间时由部署方在配置里放宽）。`forward_bind` 缺省 MUST 为 `0.0.0.0`。部署方 MUST NOT 再需要为每条转发预留固定端口。

节点 MUST 在 `meta_json.features` 中如实声明自身能力特征，声明与实现不一致 MUST 视为规范漂移：`proxy_stream_key_v1`（按 stream 铸发数据面密钥，既有能力）、`port_probe_v1`（实现端口探测方法）、`socks5_v1`（支持 `mode=socks5` 监听）、`upstream_v1`（实现互联通道三个方法）。未实现对应能力时 MUST NOT 声明；master MUST 以台账中的声明作为创建入口的硬门控（fail-closed），未声明时给出「节点未升级」一类的可读错误，MUST NOT 发起必然失败的调用。

代理节点 MUST 支持在同一进程内管理多条转发。每条转发 MUST 声明目标模式 `mode`：`port`（固定目标，兼容存量）或 `socks5`（RFC1928 动态目标）；并 MUST 声明出口模式 `exit_mode`：`beacon`（由后门拨目标，缺省）、`worker`（由代理节点本机拨目标）或 `upstream`（经互联通道由上游代理节点出口）。每条转发 MUST 绑定独立的 TCP 监听端口，MUST NOT 与节点的 gRPC 端口、数据面端口、节点保留端口或其它 active 转发重复；同一节点 MUST 允许固定转发与 SOCKS5 转发并存。

节点 MUST 在 `proxy_worker.db` 持久化转发记录与互联通道记录：`proxy_forward` MUST 新增 `mode`、`exit_mode`、`upstream_link_id`、`relay_transport` 列（缺省归一为 `port`/`beacon`/空/`direct`，存量记录迁移时补齐），并 MUST 新增 `proxy_upstream` 表保存互联通道（口令 MUST 为节点本地密钥加密的密文）。进程重启后，active 转发 MUST 逐条重新绑定监听端口；互联通道 MUST 从库中恢复（口令解密失败时 MUST 置 `error` 并记录可读原因，MUST NOT 回落任何默认口令）。

#### Scenario: 添加代理节点

- **WHEN** 操作员在节点管理中添加一个运行中的新版本 proxy_worker
- **THEN** master 自动发现类型 `proxy`、规范标识 `proxy/v1`，保存数据面地址、隧道路由、绑定地址、端口区间与 `features`
- **AND** 节点详情展示端口区间与能力特征，且不回显接入密钥

#### Scenario: 同一节点管理多条转发

- **WHEN** 操作员在同一代理节点上先后创建一条固定目标转发与一条 SOCKS5 转发
- **THEN** 两条转发各自绑定独立监听端口并出现在该节点转发列表中
- **AND** 关闭其中一条不影响另一条的监听与隧道

#### Scenario: 端口区间缺省填充

- **WHEN** 部署配置未显式给出 `port_min`/`port_max` 的 proxy_worker 启动
- **THEN** 节点 MUST 以 `20000`/`60000` 作为允许绑定区间并写入配置/启动输出
- **AND** 创建转发时端口越出该区间 MUST 被拒绝并给出区间提示

#### Scenario: 旧节点未声明新特征

- **WHEN** 台账中的代理节点 `features` 不含 `socks5_v1`、`upstream_v1` 或 `port_probe_v1`
- **THEN** master MUST 在对应入口（创建 SOCKS5 转发、创建互联通道、端口推荐/校验）给出「节点未升级」类可读错误
- **AND** MUST NOT 调用该节点未声明的方法，也不得把该情况写成节点离线原因

### Requirement: 创建转发由操作员指定端口与固定目标

`CreateForward` MUST 接受 master 生成的 `forward_id`（幂等键）、监听端口、目标模式 `mode`、出口模式 `exit_mode`、可选 `upstream_link_id`、传输方式 `relay_transport`、目标、关联主机与监听器信息、操作员身份与备注。空串 MUST 按缺省归一：`mode=port`、`exit_mode=beacon`、`relay_transport=direct`。`mode=port` 时目标 MUST 为可被 `net.SplitHostPort` 解析的 `host:port`（host 非空、端口 1–65535、不含 `|`）；`mode=socks5` 时目标 MUST 为 `-`（空串或 `-` 均归一为 `-`，其它值 MUST 拒绝），动态目标由每个 CONNECT 决定，后门不使用固定目标。

创建前的模式矩阵 MUST 由 master 与代理节点双侧校验（fail-closed）：`mode` MUST 为 `port`/`socks5`；`exit_mode` MUST 为 `beacon`/`worker`/`upstream`；`relay_transport` MUST 为 `direct`/`lateral`。`exit_mode=upstream` 时 `upstream_link_id` MUST 非空（链路是否存在且 `active` 由 master 创建前校验）；`exit_mode=worker`/`upstream` MUST NOT 要求 `host_id`/`listener_worker`（用于跨 worker 接力与 TOP 编排的节点出口转发）。`relay_transport=lateral` MUST 只与 `exit_mode=beacon` 组合；`exit_mode=worker`/`upstream` 时该字段 MUST 被忽略并按 `direct` 处理（数据面不经后门）。`exit_mode=beacon` 且 `relay_transport=lateral` 时，主机 MUST 是内网叶子（`lateral.parent_host_id` 非空）并具备 `proxy_relay_v1`，不满足时 MUST 拒绝，MUST NOT 静默改直连。

端口 MUST 经节点 `ProbePort` 探测后确定：`ProbePort(0)` MUST 从节点内单调游标出发，跳过 `port_min..port_max` 中已被 active 转发占用、节点自身端口与试绑失败的端口，返回第一个可绑定端口（游标回绕）；`ProbePort(port>0)` MUST 检查越界、节点保留端口、已被转发占用与试绑结果，返回 `available` 与可读 `reason`，并带回 `port_min`/`port_max` 与当前占用端口。探测 MUST 采用「试绑后立即释放」，MUST NOT 长期占用端口、MUST NOT 为检查而改写转发记录；探测与真实创建之间存在竞态，创建 MUST 仍以真实绑定结果为准（失败回 `bind_error` 可读原因）。

创建时节点 MUST 校验端口在 `port_min`–`port_max` 内、不与节点自身端口或 active 转发冲突；校验通过后 MUST 绑定监听端口（`mode=socks5` 时绑定 SOCKS5 监听口）、生成 16 位随机 access key、铸发该转发独立的外部客户端凭据，并持久化 active 记录。任一校验或绑定失败 MUST 返回 `ok=false` 与可读原因，MUST NOT 留下记录或半绑定端口。同一 `forward_id` 幂等重试且参数一致时 MUST 返回既有记录与同一 access key；参数不一致时 MUST 返回冲突错误，MUST NOT 覆盖原记录。

#### Scenario: 创建转发成功

- **WHEN** 操作员选定代理节点，节点推荐端口 `30080`，操作员以目标 `127.0.0.1:3389` 提交创建
- **THEN** 代理节点绑定 `forward_bind:30080`、生成 16 位 key 并持久化 active 记录
- **AND** 应答包含 `forward_id`、控制 WS 地址、key、监听端口、状态、`mode=port`、`exit_mode=beacon` 与外部客户端凭据，且 key 只在该应答中出现

#### Scenario: 端口探测语义

- **WHEN** master 以 `port=0` 请求推荐端口，再以 `port>0` 请求检查某个已被占用的端口
- **THEN** 推荐 MUST 返回区间内第一个可绑定端口且 `available=true`
- **AND** 检查 MUST 返回 `available=false` 与可读原因（越界/节点保留端口/已被转发占用/试绑失败），且探测结束后端口 MUST 不被节点占用

#### Scenario: 创建 SOCKS5 转发

- **WHEN** 操作员以 `mode=socks5`、目标 `-` 创建转发
- **THEN** 代理节点绑定 SOCKS5 监听口并铸发外部客户端凭据，记录目标为 `-`
- **AND** 后续 0xB5 任务第 5 段为 `socks5`，第 3 段为 `-`（动态目标由 CONNECT 决定）

#### Scenario: 节点出口与互联通道出口转发

- **WHEN** 操作员创建 `exit_mode=worker` 或 `exit_mode=upstream` 的转发
- **THEN** master MUST NOT 要求在线主机，且 MUST NOT 下发 0xB5
- **AND** `exit_mode=upstream` 缺少有效 `upstream_link_id` 时 MUST 在调用 CreateForward 前拒绝

#### Scenario: 非法模式组合被拒绝

- **WHEN** 请求使用未知 `mode`/`exit_mode`/`relay_transport`，或 `mode=socks5` 却给出非 `-` 目标，或 `relay_transport=lateral` 但主机不是内网叶子/缺少 `proxy_relay_v1`
- **THEN** master 与代理节点 MUST 各自以业务失败拒绝并给出可读原因
- **AND** MUST NOT 创建记录、MUST NOT 绑定端口、MUST NOT 静默改直连

#### Scenario: 端口冲突或越界

- **WHEN** 操作员指定的端口已被其他 active 转发占用、等于节点自身端口，或不在配置区间内
- **THEN** 代理节点返回可读失败原因
- **AND** 不创建记录、不改变现有监听器

#### Scenario: 幂等重试

- **WHEN** master 因响应丢失用同一 `forward_id` 与相同参数重试 CreateForward
- **THEN** 代理节点返回同一记录与同一 access key
- **AND** 不重复绑定端口或生成新 key

#### Scenario: 目标格式非法

- **WHEN** `mode=port` 的目标为空、缺少端口、端口为 0 或包含 `|`，或 `mode=socks5` 的目标不是 `-`
- **THEN** master 在调用前拒绝，代理节点也会在收到非法 target 时返回失败
- **AND** 不产生任何转发

### Requirement: 控制隧道使用 16 位 key 鉴权并支持重连

后门 MUST 以 `?type=t&key=<access_key>` 出站连接控制 WS。代理节点 MUST 在 key 未知、转发已关闭或客户端类型非法时返回 HTTP `401`，在转发处于 `bind_error` 时返回 `503`；MUST NOT 以 `200` 加业务错误码伪装鉴权失败。控制连接建立后，后门 MUST 发送精确的 `hello|proxyv1`（MUST NOT 追加版本段，旧节点要求精确匹配；代理节点 MAY 兼容 `hello|proxyv1|<版本>` 作为前向扩展），代理节点 MUST 回复 `ready|<forward_id>|<listen_port>`，并 MAY 在其后追加第 4 段声明自身支持的密文格式版本（`3` = v3）；后门收到 ≥3 的声明后 MUST 回发 `cipher|<自身最高版本>` 帧，代理节点 MUST 据此更新该控制连接的能力版本。双方均声明 v3 后该连接才使用 v3 密文格式，否则 MUST 按旧格式互通；能力声明 MUST 只走 access_key 鉴权的控制隧道。握手超时、`hello` 前缀不符或格式错误 MUST 以 `4003` 关闭。

代理节点 MUST 为每条控制连接分配递增 generation；同一转发已有控制连接时，新连接 MUST 接管并把旧连接以 `4002` 关闭，且 MUST 只清理旧 generation 的 pending 与 stream。控制连接 MUST 配置唯一写协程（或有界写队列），MUST NOT 由多个 goroutine 并发调用 gorilla 的写方法。双方 MUST 以 25 秒 ping / 60 秒 pong 超时检测半开连接。

#### Scenario: 后门首次接入

- **WHEN** 后门携带有效 key 连接控制 WS 并发送 `hello|proxyv1`
- **THEN** 代理节点回复 `ready`（可带第 4 段密文格式能力），该转发状态变为「转发中」
- **AND** 后续外部连接可通过该控制连接触发数据通道

#### Scenario: 无效 key

- **WHEN** 后门使用已关闭转发的 key 或伪造 key 连接控制 WS
- **THEN** 代理节点在 WebSocket 升级前返回 HTTP 401
- **AND** 后门永久退出并回报可读原因，不进入无限重试

#### Scenario: 新连接取代旧连接

- **WHEN** 同一转发的后门在旧控制连接尚未被探测到断开时建立新控制连接
- **THEN** 代理节点接管新连接并以 4002 关闭旧连接
- **AND** 旧 generation 的 pending/stream 被清理，新 generation 的流不受影响

#### Scenario: 后门自动重连

- **WHEN** 控制连接因网络抖动或代理节点 1001 停机而断开
- **THEN** 后门在 5 秒加抖动后使用同一 key 重连
- **AND** 监听端口与转发记录保持，重连成功后恢复转发

#### Scenario: 密文格式能力协商

- **WHEN** 控制隧道建立且双方都支持密文格式 v3
- **THEN** 代理节点在 `ready` 第 4 段声明版本，后门以 `cipher|<版本>` 帧回应
- **AND** 后续 `open` 帧才携带 cipherVer 段，数据帧使用 v3 格式
- **AND** 任一方未声明 v3 时该连接 MUST 按旧格式互通

### Requirement: 外部连接通过一次性 stream token 配对数据通道

代理节点 MUST 在控制连接缺失时立即关闭新接入的外部 TCP 连接（最多允许短暂等待），MUST NOT 长时间挂起公开端口上的连接。控制连接存在时，节点 MUST 先校验外部客户端的接入授权，通过后 MUST 登记一次性 `stream_token`（随机 32 位、绑定当前 generation、10 秒 TTL），再经控制 WS 发送 `open` 控制帧；token 被消费或过期后 MUST 不可复用。

`open` 帧的 cipherVer 段 MUST 按「控制隧道使用 16 位 key 鉴权并支持重连」中的能力协商结果附加：双方均声明 v3 时才带 cipherVer，未协商时 MUST 保持旧段数，存量后端与节点 MUST 按旧格式互通。

固定转发（`mode=port`）的监听口 MUST 保持裸 TCP 透明，MUST NOT 识别或解析 SOCKS5（避免误伤任意 TCP 协议）；其授权 MUST 沿用绑定来源地址的接入票据，后端拨号目标 MUST 来自 0xB5 第 3 段。固定转发的 `open` 帧 MUST 为 `open|<token>|<stream_key>`，与后门协商 cipher v3 时 MUST 追加第 4 段 `<cipherVer>`；未协商时 MUST 保持三段，保证存量后门可解析。

SOCKS5 转发（`mode=socks5`）在 CONNECT 受理后 MUST 登记含目标串的 pending，控制帧 MUST 为 `open|<token>|<stream_key>|<target>`，协商 v3 时 MUST 在第 5 段追加 `<cipherVer>`。target MUST 恒为第 4 段、cipherVer MUST 可选为第 5 段；后门 MUST 按 0xB5 第 5 段 `mode` 解释第 4 段（`socks5` 时按动态目标拨号），第 4 段为空时 MUST 回落到 0xB5 第 3 段。SOCKS5 的认证方式、CONNECT 应答与错误 REP 映射见 `proxy-socks5` 能力。

后门收到 `open` 后 MUST 先拨号目标（固定转发用 0xB5 第 3 段，SOCKS5 用第 4 段，超时不超过 10 秒），成功后再以 `?type=d&key=<key>&stream=<token>` 连接数据 WebSocket；`transport=lateral` 时 MUST 以横向链路的 `OPEN(connect)` 字节流代替直拨（每个控制/数据 WS 各开一条流）。目标拨号失败 MUST 通过控制 WS 发送 `error|<token>|<可读原因>`，代理节点 MUST 关闭对应外部连接并记录最近错误，MUST NOT 建立数据通道。

代理节点 MUST 限制每条转发的并发 stream（缺省 128）与 pending（缺省 64）；超限时 MUST 关闭新连接而不是阻塞 accept 循环。SOCKS5 转发等待数据通道配对的上限 MUST 为 10 秒，超时 MUST 关闭连接（并按 `proxy-socks5` 的错误应答语义回复）。外部客户端在等待数据 WS 期间断开时，节点 MUST 删除 pending token 并释放资源。固定转发的接入票据校验 MUST 发生在登记 token 与发送 `open` 之前——未经授权的连接 MUST NOT 触发任何后端拨号、MUST NOT 登记 token、MUST NOT 发控制帧。

#### Scenario: 外部客户端接入

- **WHEN** 持有该转发有效票据的外部客户端连接 active 固定转发的监听端口且控制隧道在线
- **THEN** 节点登记 token 并经控制 WS 发送三段（或协商 v3 时四段）`open` 控制帧
- **AND** 后门拨通 0xB5 目标后建立数据 WS，节点把该 WS 与外部 TCP 对接

#### Scenario: SOCKS5 CONNECT 下发带目标的 open 帧

- **WHEN** 外部 SOCKS5 客户端完成认证并对 `10.1.2.3:445` 发起 CONNECT
- **THEN** 节点登记 pending 并发送 `open|<token>|<stream_key>|10.1.2.3:445`
- **AND** 后门按 0xB5 第 5 段 `socks5` 把第 4 段作为动态目标拨号

#### Scenario: cipherVer 段位

- **WHEN** 节点在 `ready` 帧第 4 段声明密文格式版本 3，后门回发 `cipher|3` 完成协商
- **THEN** 固定转发的 `open` 帧 MUST 为四段（第 4 段为 cipherVer）
- **AND** SOCKS5 转发的 `open` 帧 MUST 为五段（第 4 段 target、第 5 段 cipherVer）
- **AND** 未协商 v3 时固定转发 MUST 保持三段、SOCKS5 转发 MUST 保持四段

#### Scenario: 动态目标为空时回落

- **WHEN** SOCKS5 转发的 `open` 帧第 4 段为空
- **THEN** 后门 MUST 回落使用 0xB5 第 3 段作为目标
- **AND** 第 3 段不是合法 `host:port` 时 MUST 通过 `error` 控制帧回报可读原因

#### Scenario: 目标不可达

- **WHEN** 后端收到 `open` 但目标端口拒绝连接或超时
- **THEN** 后端发送 `error` 并放弃该 stream
- **AND** 节点关闭外部连接并记录失败原因，其他 stream 不受影响

#### Scenario: 无控制连接

- **WHEN** 外部客户端在转发尚未被后门接入时连接监听端口
- **THEN** 节点关闭该连接
- **AND** 不创建 pending token，不积累等待资源

#### Scenario: token 复用或过期

- **WHEN** 数据 WS 使用已消费或超过 10 秒的 token
- **THEN** 节点返回 HTTP 401 并拒绝配对
- **AND** 已配对的其他 stream 不受影响

#### Scenario: 无票据的客户端不被转发

- **WHEN** 一个未持有该固定转发有效票据的客户端连接监听端口
- **THEN** 节点关闭该连接，不登记 stream token，也不向后端发送 `open`
- **AND** 后端不会因该连接发起对目标的拨号

#### Scenario: 票据不能用于其它转发

- **WHEN** 某条转发的票据被用于连接另一条转发（固定转发或 SOCKS5 转发）的监听端口
- **THEN** 节点关闭该连接或按未授权处理
- **AND** 两条转发互不影响

#### Scenario: SOCKS5 等待配对超时

- **WHEN** SOCKS5 转发已发出 `open` 但 10 秒内数据通道未配对
- **THEN** 节点 MUST 删除 pending 并向客户端回 SOCKS5 失败应答后关闭连接
- **AND** 后续 CONNECT 不受影响

### Requirement: 转发数据使用按转发与 stream 派生的 AES 密钥加密

数据 WebSocket MUST 承载带版本标记的加密文本帧，帧内容为 hex 密文；MUST NOT 传输明文业务数据。加密密钥 MUST 由代理节点在控制帧中随 stream 一次性下发，仅对该 stream 有效，MUST NOT 取自任何部署级共享秘密，MUST NOT 与其它 stream 重复。代理节点 MUST 为每个 stream 独立生成该密钥并经控制帧下发给后端，后端 MUST 用它加解密该 stream 的双向数据帧。单帧明文上限 MUST 为 32 KiB，读取上限 MUST 为 1 MiB。解密失败、密文为空、不是合法块长度或认证校验不通过时 MUST 视为协议错误并关闭该 stream，MUST NOT 静默丢帧。

帧的密文格式 MUST 遵循 `data-plane-cipher` 能力的版本化与能力通告规则：接收端 MUST 能按版本标记自动判别格式；声明支持认证加密格式的一端 MUST NOT 回落到更弱的格式；存量后端未声明该能力时 MUST 仍能以旧格式与节点互通。

TCP 半关闭 MUST 通过数据 WS 上的明文哨兵 `vbfwd1:fin` 传播：一端读到 EOF 时发送 FIN，接收方对目标 `CloseWrite()` 并继续接收反向数据；两个方向都结束、任一端报错或 WS 关闭时才释放 stream。单方向 FIN 后 MUST 设置兜底超时，避免半开流永久占用。

#### Scenario: 明文不出现在数据通道

- **WHEN** 外部客户端通过转发发送业务字节
- **THEN** 代理节点与后门之间的数据 WS 帧为 hex 密文
- **AND** 只有持有该 stream 密钥的一方能解密

#### Scenario: 半关闭传播

- **WHEN** 外部客户端发送完请求后关闭写方向
- **THEN** 代理节点发送 `vbfwd1:fin`，后门对目标执行 CloseWrite
- **AND** 目标仍可通过反向通道返回响应，响应完整到达外部客户端后 stream 释放

#### Scenario: 畸形密文

- **WHEN** 数据 WS 收到非法 hex、非块长度整数倍、非法 padding 或认证校验不通过的帧
- **THEN** 节点关闭该 stream 与对应外部连接
- **AND** 不把空明文写入 TCP，不影响其他 stream

#### Scenario: 每个 stream 独立密钥

- **WHEN** 同一转发上先后接入两个外部客户端产生两个 stream
- **THEN** 代理节点 MUST 为两个 stream 分别下发不同的密钥
- **AND** 一个 stream 的密钥 MUST NOT 能解密另一个 stream 的数据帧

#### Scenario: 存量后端与节点互通

- **WHEN** 一个未声明认证加密格式能力的后端连接新版代理节点的转发隧道
- **THEN** 双方 MUST 以旧格式密文互通
- **AND** 转发功能 MUST NOT 因新格式的存在而失效

### Requirement: 转发生命周期、关闭与删除语义

转发持久状态 MUST 为 `active`、`bind_error` 或 `closed`；运行状态 MUST 额外区分控制隧道是否在线与当前 stream 数。`CloseForward` MUST 关闭监听器、以 `4001` 关闭控制连接、关闭该转发全部 pending/stream，并把记录置为 `closed`；重复关闭 MUST 幂等。`RemoveForward` MUST 关停并删除记录，允许 active 记录（供 master 回滚与管理员清理）；前端 MUST 只对 closed 记录展示删除。

代理节点优雅退出 MUST 关闭监听器并以 `1001` 关闭控制连接，但 MUST NOT 把 active 记录标记为 closed；重启后 MUST 重新绑定。恢复时某条转发端口被占用 MUST 把该条置为 `bind_error` 并记录原因，MUST NOT 导致进程启动失败；`bind_error` 转发 MUST 每 30 秒退避重试并拒绝控制 WS（503），恢复后转回 active。

#### Scenario: 手动关闭转发

- **WHEN** 操作员关闭一条 forwarding 状态的转发
- **THEN** 节点关闭监听端口与全部 stream，控制 WS 收到 4001
- **AND** 后门永久退出该转发，不再重试；记录状态为 closed

#### Scenario: 代理节点重启

- **WHEN** proxy_worker 重启且库中存在 active 转发
- **THEN** 节点逐条重新绑定端口，记录保持 active 但控制隧道显示未连接
- **AND** 后门在重试窗口内重连后转发恢复

#### Scenario: 重启时端口被占用

- **WHEN** 某条 active 转发的端口在重启时被其他进程占用
- **THEN** 该条记录变为 bind_error 并显示 last_error
- **AND** 其他转发正常绑定，30 秒后自动重试该端口

#### Scenario: 删除转发记录

- **WHEN** 管理员删除一条 closed 记录，或 master 在 0xB5 下发失败后调用 RemoveForward
- **THEN** 记录从库中删除、端口已释放
- **AND** 该 key 后续控制握手返回 401

### Requirement: 后门进程重启后可通过重新下发恢复转发

代理节点 MUST 提供 `GetForwardTask`：对 `exit_mode=beacon`、`active` 且当前控制隧道未连接的转发，返回可重新下发的六段内容 `控制WS地址|16位转发key|目标地址或-|转发ID|mode|transport`。`mode` MUST 为 `port`/`socks5`，`transport` MUST 为 `direct`/`lateral`，取值 MUST 与转发记录一致（空值按缺省归一后填充）；`mode=socks5` 时第 3 段 MUST 为 `-`。对 `closed`、`bind_error`、已连接或 `exit_mode=worker`/`upstream`（不依赖后门，无需重新下发）的转发 MUST 返回失败与可读原因。

master MUST 在创建转发与操作员显式点击「重新下发」时使用六段内容下发 0xB5，MUST NOT 把返回内容写入日志、审计或浏览器响应。为兼容旧代理节点，`GetForwardTask` MAY 只返回四段 `控制WS地址|16位转发key|目标地址|转发ID`；此时 master MUST 原样下发，MUST NOT 自行补段或改写内容。

旧后门 MUST 兼容六段：其按 `SplitN(...,4)` 解析时第 4 段为 `转发ID|mode|transport`，仅用于进程内去重，MUST NOT 影响连接行为。master MUST 按主机 `caps` 门控，MUST NOT 向未声明 `proxy_socks_v1`/`proxy_relay_v1` 的旧后门下发 `socks5`/`lateral` 的转发。

#### Scenario: 后门进程重启后重新下发

- **WHEN** 主机上的后门进程重启，代理节点显示「等待主机接入」且操作员点击重新下发
- **THEN** master 取回六段内容（`…|port|direct`）并经主机所属监听器节点重发 0xB5
- **AND** 后门使用同一 key 重连，转发恢复，监听端口不变

#### Scenario: SOCKS5 与横向传输重新下发

- **WHEN** 操作员对一条 `mode=socks5`、`relay_transport=lateral` 的等待中转发点击重新下发
- **THEN** 任务内容第 3 段为 `-`、第 5 段为 `socks5`、第 6 段为 `lateral`
- **AND** 后门以横向链路 `OPEN(connect)` 建立控制与数据通道，目标由 CONNECT 动态给出

#### Scenario: 旧节点四段内容原样下发

- **WHEN** master 向未实现新字段的旧代理节点调用 `GetForwardTask`，节点只返回四段内容
- **THEN** master MUST 原样下发四段 0xB5，MUST NOT 补写 mode/transport 段
- **AND** 旧后门按原语义使用目标与转发 ID

#### Scenario: 旧后门六段兼容

- **WHEN** master 向未声明 `proxy_socks_v1`/`proxy_relay_v1` 的旧后门下发固定转发的六段 0xB5
- **THEN** 旧后门按 `SplitN(...,4)` 解析，第 4 段为 `转发ID|port|direct`，仅用于进程内去重
- **AND** 连接行为与四段内容一致，且该转发 MUST 始终为 `port`/`direct`

#### Scenario: 隧道在线时拒绝重新下发

- **WHEN** 转发已处于 forwarding 状态时操作员点击重新下发
- **THEN** master 返回失败并提示隧道已建立
- **AND** 不产生重复的 0xB5 任务

### Requirement: master 编排、失败回滚与主机校验

master MUST 在创建前校验：代理节点存在、在线、`kind=proxy` 且声明对应能力特征（`mode=socks5` 需 `socks5_v1`，`exit_mode=upstream` 需 `upstream_v1`，端口推荐/校验需 `port_probe_v1`，所有转发需 `proxy_stream_key_v1`）；`exit_mode=beacon` 时主机 MUST 存在且在线、`Registry.Locate(host_id)` 的结果 MUST 与请求携带的监听器节点一致、`mode=socks5` 时主机 `caps` MUST 含 `proxy_socks_v1`、`relay_transport=lateral` 时主机 `caps` MUST 含 `proxy_relay_v1` 且 MUST 是内网叶子；端口、目标、模式组合与备注 MUST 合法。`exit_mode=worker`/`upstream` MUST NOT 要求在线主机，且 MUST 忽略 `relay_transport`。

校验通过后 master MUST 生成 `forward_id`、调用 CreateForward；`exit_mode=beacon` 时 MUST 按六段格式组 0xB5 内容并经主机所属 http_bind_worker 下发，`exit_mode=worker`/`upstream` 时 MUST NOT 下发 0xB5（没有后门参与）。任一后续步骤失败时 master MUST 调用 RemoveForward 清理已创建的转发并 MUST 向操作员返回可读错误；清理也失败时错误信息 MUST 包含遗留的 `forward_id` 以便人工处理。

`exit_mode=upstream` 的转发 MUST 引用一条已存在且 `active` 的互联通道；master MUST 在创建时校验该前置条件，MUST NOT 因创建/删除转发而隐式删除互联通道。TOP 编排创建的转发 MUST 复用与手动创建相同的校验与回滚路径：计划主机以 `mode=socks5`、`exit_mode=beacon` 创建（内网叶子自动置 `relay_transport=lateral`，平台/能力不满足时该步骤失败），端口 MUST 使用 `ProbePort` 推荐值，任务 MUST 以六段内容下发；本次执行创建的 `forward_id`/`link_id` MUST 写入该 plan 的 progress 供中止与恢复清理。

创建与删除接口 MUST 要求 `proxy:danger` 权限点；关闭与备注 MUST 要求 `proxy:op`；列表 MUST 要求 `proxy:view`。列表 MUST 按所选代理节点实时查询，MUST 返回监听地址、目标、关联主机、监听器节点、状态、连接数、流量、时间、备注、最近错误，以及 `mode`、`exit_mode`、`upstream_link_id`、`upstream_link_name`、`socks5`、`relay_transport`；MUST NOT 返回 access key、控制 WS 地址、外部客户端凭据或互联通道口令。`exit_mode=worker`/`upstream` 的转发没有后门控制隧道，其「已建立」状态 MUST 以监听器就绪为准（控制连接字段 MUST 视作恒在线）。

#### Scenario: 创建成功

- **WHEN** 操作员选择在线主机、代理节点、监听器节点、推荐端口、模式与目标并提交
- **THEN** master 完成 CreateForward 与 0xB5 下发，返回 forward_id、监听地址、模式与状态
- **AND** 响应中不包含 access_key、控制 WS 地址或外部客户端凭据

#### Scenario: 0xB5 下发失败回滚

- **WHEN** CreateForward 成功但主机所属监听器节点下发 0xB5 失败
- **THEN** master 调用 RemoveForward 删除刚创建的转发
- **AND** 返回下发失败原因，不留下监听端口或记录

#### Scenario: 主机离线或监听器不匹配

- **WHEN** 主机不在线，或主机实际归属的监听器节点与页面选择不一致
- **THEN** master 在调用 CreateForward 前拒绝
- **AND** 代理节点不产生任何记录或端口绑定

#### Scenario: 能力门控拒绝

- **WHEN** 目标后门 `caps` 缺 `proxy_socks_v1` 而请求创建 SOCKS5 转发，或目标主机不是内网叶子/缺 `proxy_relay_v1` 而请求 `relay_transport=lateral`
- **THEN** master MUST 在创建前拒绝并提示重新编译部署后门
- **AND** MUST NOT 创建转发、MUST NOT 下发 0xB5

#### Scenario: 节点出口与互联通道出口转发

- **WHEN** 操作员创建 `exit_mode=worker` 的转发或引用 active 互联通道的 `exit_mode=upstream` 转发
- **THEN** master MUST 允许无主机创建，且 MUST NOT 下发 0xB5
- **AND** 列表中的「已建立」状态以监听器就绪判定，不显示「等待主机接入」

#### Scenario: TOP 编排创建的转发

- **WHEN** 编排任务为计划主机创建 SOCKS5 转发且该主机是内网叶子
- **THEN** master MUST 自动置 `relay_transport=lateral` 并按六段内容下发 0xB5，等待控制隧道建立
- **AND** 创建的 `forward_id` 写入该 plan 的 progress 供中止/恢复清理

### Requirement: 代理转发操作落审计且敏感凭证不出现在日志与响应

master MUST 为创建、关闭、删除、备注与重新下发写入执行日志，记录 MUST 包含操作人、来源地址、代理节点、主机标识、监听端口、目标、`mode`/`exit_mode` 以及成功与否；只读的转发列表查询 MUST NOT 写入执行日志。新增动作 MUST 为 `proxy_link_create`、`proxy_link_remove`、`proxy_top_save`、`proxy_top_run`、`proxy_top_abort`、`proxy_top_restore`，记录 MUST 包含代理节点/链路 id/plan id 与结果，MUST NOT 记录任何凭据。

执行日志、系统日志、任务摘要、任务内容脱敏结果与任何面向浏览器的响应 MUST NOT 包含 16 位转发 key、外部客户端凭据、控制 WS 地址、代理节点接入密钥或互联通道口令。0xB5 六段内容 MUST 按「前两段（ws 地址与 key）掩码、第 3–6 段（目标 / 转发 ID / mode / transport）保留」脱敏，因为第 5/6 段是枚举值、目标与转发 ID 是排障必需信息；`pkg/taskredact` MUST 与这一口径一致。代理节点 MUST NOT 记录包含 key 查询串、外部客户端凭据或互联通道口令的请求日志；互联通道创建/删除的系统日志 MUST 只记链路 id 与状态。

外部客户端凭据 MUST 只在创建转发的响应与一次性展示接口中回显；转发列表、重新下发、TOP 编排与任何其它接口 MUST NOT 返回该凭据。`mode=socks5` 时该凭据同时充当 RFC1929 口令，MUST NOT 出现在 0xB5 任务内容、任务摘要、执行日志或节点日志中。一次性展示 MUST 记录展示行为留痕，且 MUST NOT 把凭据本体写入日志；后续重复展示 MUST 仍然可用但每一次 MUST 留痕。

#### Scenario: 创建留痕

- **WHEN** 操作员成功创建一条转发
- **THEN** 执行日志出现代理转发创建动作，含节点、主机、端口、目标与模式/出口
- **AND** 日志中不出现 access key、控制 WS 地址或外部客户端凭据

#### Scenario: 列表查询不留痕

- **WHEN** 操作员刷新代理管理列表
- **THEN** 执行日志不新增记录

#### Scenario: 任务日志脱敏

- **WHEN** 操作员查看含六段 0xB5 的主机任务日志
- **THEN** 内容中的 ws 地址与 key 以掩码展示
- **AND** 目标地址、转发 ID、mode 与 transport 段可正常展示

#### Scenario: 客户端凭据只在创建时回显

- **WHEN** 操作员创建一条固定转发或 SOCKS5 转发
- **THEN** 创建响应包含该转发的外部客户端凭据
- **AND** 转发列表、重新下发与其它查询接口都不返回该凭据

#### Scenario: 一次性展示留痕

- **WHEN** 操作员通过一次性展示接口取回某条转发的客户端凭据
- **THEN** 执行日志记录该展示行为
- **AND** 日志中不出现凭据本体

#### Scenario: 互联通道与编排审计不含凭据

- **WHEN** 操作员创建/删除互联通道或执行/中止/恢复编排任务
- **THEN** 执行日志 MUST 记录 `proxy_link_create`/`proxy_link_remove`/`proxy_top_*` 动作及链路 id、plan id、节点与结果
- **AND** MUST NOT 出现互联通道口令、客户端凭据、转发 key 或控制 WS 地址

### Requirement: 外部客户端凭据由代理节点铸发且与后端侧凭据分离

代理节点 MUST 为每条转发铸发一把独立的外部客户端凭据。该凭据 MUST 由代理节点自行生成，MUST NOT 与后端侧的控制隧道 key 相同或可互换，MUST NOT 由 master 生成。凭据 MUST 具备不低于 128 位的随机强度。

后端侧的控制隧道 key MUST 继续只用于后端连接控制隧道与数据 WebSocket，MUST NOT 用于外部客户端的接入授权。外部客户端凭据 MUST NOT 出现在 0xB5 任务内容中，MUST NOT 经控制隧道下发。

代理节点 MUST 在创建转发时把客户端凭据加密落库，MUST 只在创建响应与一次性展示接口中回显其明文。

#### Scenario: 创建转发时铸发客户端凭据

- **WHEN** 操作员创建一条转发
- **THEN** 代理节点返回一把外部客户端凭据，且该凭据与 0xB5 里的控制隧道 key 不同
- **AND** 该凭据被加密落库

#### Scenario: 客户端凭据不进入任务内容

- **WHEN** master 为该转发编排 0xB5 任务
- **THEN** 任务内容里的 key 段是后端侧控制隧道 key
- **AND** 任务内容中不出现外部客户端凭据

### Requirement: 外部客户端凭据可经一次性接口取回且不回显于列表

master MUST 提供一个受权限点保护的接口用于取回某条转发的外部客户端凭据。该接口 MUST 只返回凭据本体与必要的使用说明，MUST NOT 返回控制隧道 key 或控制 WebSocket 地址。

凭据被展示过一次后，MUST 记录该展示行为；后续对同一转发的重复查询 MUST 仍然可以返回凭据（操作员可能丢失了它），但每一次展示 MUST 留痕且 MUST NOT 把凭据写入日志。

#### Scenario: 取回凭据

- **WHEN** 持有所需权限的账号调用凭据展示接口
- **THEN** 接口返回该转发的外部客户端凭据
- **AND** 执行日志记录展示行为但不含凭据本体

#### Scenario: 无权限者不能取回凭据

- **WHEN** 缺少代理管理权限的账号调用凭据展示接口
- **THEN** master 拒绝该请求
- **AND** 不向代理节点发起任何调用

### Requirement: master 提供转发连通性探测接口

master MUST 提供 `POST /api/v1/c2/proxy/probe`（权限点 `proxy:view`），请求含代理节点、转发标识、目标 `host:port` 与可选超时毫秒数，应答含转发标识、目标与往返时延。该接口 MUST 只做只读探测，MUST NOT 写执行日志，MUST NOT 返回任何凭据；转发标识为空或目标非法 MUST 在调用代理节点前拒绝；代理节点未实现探测方法时 MUST 返回「节点未升级」类可读错误，MUST NOT 写入节点台账离线原因。

#### Scenario: 探测成功

- **WHEN** 操作员对一条转发中的 SOCKS5 转发发起探测
- **THEN** master 经代理节点完成 CONNECT 并返回 `rtt_ms`
- **AND** 执行日志不新增记录

#### Scenario: 探测失败

- **WHEN** 目标不可达、转发未就绪或代理节点不可用
- **THEN** master 返回可读失败原因，不含凭据
- **AND** 代理节点不可用时按既有规则写台账离线原因，可选方法未实现时不写

#### Scenario: 参数非法

- **WHEN** 转发标识为空或目标不是合法 `host:port`
- **THEN** master 在调用代理节点前拒绝
- **AND** 不向代理节点发起任何调用

### Requirement: 凭据展示响应携带换票地址

创建转发与一次性展示外部客户端凭据的响应 MUST 额外返回不含凭据本体的换票地址 `client_key_auth_url`，由代理节点自述的 `public_addr` 与 `route_path` 组成（`http://<public_addr>/<route_path>/auth?forward_id=<转发ID>`）。该地址 MUST NOT 含外部客户端凭据、16 位转发 key 或互联通道口令；节点未自述 `public_addr` 或 `route_path` 时 MUST 返回空串，其余字段照常返回。

#### Scenario: 创建响应携带换票地址

- **WHEN** 操作员创建一条转发
- **THEN** 响应含 `client_key`、`client_key_hint` 与 `client_key_auth_url`
- **AND** `client_key_auth_url` 不含 `client_key` 本体，可直接用于拼装换票命令

#### Scenario: 取回凭据时携带换票地址

- **WHEN** 操作员经一次性展示接口取回某条转发的客户端凭据
- **THEN** 响应同样包含该转发的 `client_key_auth_url`
- **AND** 执行日志只记展示行为，不出现凭据本体

#### Scenario: 节点未自述地址

- **WHEN** 台账中代理节点的 `public_addr` 或 `route_path` 缺失
- **THEN** `client_key_auth_url` 为空串
- **AND** 创建与凭据展示照常成功，前端据此降级提示
