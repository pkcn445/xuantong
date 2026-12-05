# Spec Delta

## MODIFIED Requirements

### Requirement: 监听器横向配置、上限与失败关闭

监听器 `config.json` MUST 新增 additive `lateral` 段，至少包含：`enabled`、`route`、`max_links`、`max_depth`、`max_streams`、`pending_ttl_seconds`、`offline_ttl_seconds`、`relay.{enabled,allow,max_streams,max_bytes_per_stream}`。`route` MUST 在首启由随机前缀与随机标识生成并落盘，后续启动 MUST 复用；旧配置缺少该段时 MUST 补默认值并原子写回，MUST NOT 覆盖运维的其它手工修改。缺省值 MUST 为 `max_links=64`、`max_depth=4`、`max_streams=32`、`pending_ttl_seconds=3600`、`offline_ttl_seconds=86400`、`relay.max_streams=16`、`relay.max_bytes_per_stream=1073741824`（1 GiB），`relay.enabled` 缺省 false、`relay.allow` 缺省空数组。

`lateral.enabled=false` 时 `CreateLateralLink` MUST 以业务失败拒绝（或方法回 `UNIMPLEMENTED`，二者取一致行为），`ListLateralLinks` MUST 返回空，节点 MUST NOT 监听中继端点。超过 `max_links`/`max_depth`/`max_streams` MUST 以业务失败拒绝，MUST NOT 驱逐已有链路。`relay.enabled` 与 `relay.allow` 共同构成数据面中转的默认拒绝：`enabled=false` 时所有 `OPEN(connect)` MUST 被拒绝；`enabled=true` 但 `allow` 为空时同样 MUST 拒绝全部目标。

`relay.allow` MUST 为字符串数组，条目 MUST 支持以下写法并 MUST 在节点启动期整体解析校验（fail-closed）：裸 CIDR（`10.0.0.0/8`，匹配任意端口的该网段）；`CIDR:port` 与 `CIDR:portStart-portEnd`（网段 + 单端口/端口区间）；`host:port` 与 `host:portStart-portEnd`（IP 或域名 + 单端口/端口区间，域名只做大小写不敏感的字面匹配、匹配阶段不解析 DNS）；`*:port`（任意主机 + 指定端口）；IPv6 地址与 CIDR MUST 用 `[addr]:port`/`[cidr]:port` 形式。裸 host 不带端口（非 CIDR）MUST 被拒绝——任意端口只允许用裸 CIDR 表达，避免误写放大放行范围。任一条目非法（空、含空白、CIDR/端口/端口段非法、主机名含 `*[]|` 等）MUST 使节点启动失败并指出条目，MUST NOT 运行时静默忽略或跳过该条。

#### Scenario: 首启生成并复用 route

- **WHEN** 监听器节点首次以新版本启动且配置无 `lateral` 段
- **THEN** 节点 MUST 生成随机 `lateral.route` 并写入配置，其余字段补上述缺省值
- **AND** 重启后 MUST 复用同一 route，运维手工修改的其它字段 MUST 保留

#### Scenario: 关闭横向能力

- **WHEN** `lateral.enabled=false`
- **THEN** 创建链路 MUST 以业务失败拒绝
- **AND** 中继端点 MUST NOT 提供服务，既有主机与任务 MUST 不受影响

#### Scenario: 超过上限

- **WHEN** 节点活跃链路数已达 `max_links`，或中转流数/单流字节数达到 `relay.max_streams`/`relay.max_bytes_per_stream`
- **THEN** 新的建链或 `OPEN(connect)` MUST 以业务失败/`OPEN_ERR` 拒绝
- **AND** MUST NOT 关闭或驱逐已有链路与中转流

#### Scenario: 默认拒绝数据面中转

- **WHEN** `lateral.relay.enabled=false` 或 `relay.allow=[]`
- **THEN** 所有 `OPEN(connect)` MUST 被拒绝
- **AND** 叶子仍可跑纯控制面任务

#### Scenario: 白名单条目格式

- **WHEN** 运维配置 `relay.allow` 为 `["10.0.0.0/8", "192.168.1.5:27003", "192.168.1.5:27003-27010", "*:445", "[::1]:22"]`
- **THEN** 节点 MUST 全部解析成功并按「网段/端口区间/通配端口」语义匹配 `host:port` 目标
- **AND** 域名条目 MUST 仅按字面（大小写不敏感）匹配，MUST NOT 在匹配时解析 DNS

#### Scenario: 非法条目导致启动失败

- **WHEN** `relay.allow` 中出现 `10.0.0.0/8:not-a-port`、缺端口的裸主机名 `10.1.2.3`、或含空白的条目
- **THEN** 节点 MUST 拒绝启动并指出具体非法条目
- **AND** MUST NOT 以「跳过非法条目」的方式静默放行或放宽

### Requirement: 父级通过 0xB6/0xB7 执行字节中继

`0xB6`（`LATERAL_LINK`）内容 MUST 为以下两种之一：

```
xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
xtl1|stream|-|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
```

`0xB7`（`LATERAL_UNLINK`）内容 MUST 仅为 `link_id`。`ws` 形式的 `relay_key` MUST 为 64 位十六进制（32 字节）per-link 密钥；`stream` 形式第 3 段 MUST 为固定占位 `-`（表示不使用中继 WebSocket、不携带 `relay_key`），其余段与 `ws` 形式对齐。`link_id` MUST 为 32 位十六进制；`transport` MUST 为 `smb`/`tcp`；`direction` MUST 为 `bind`/`reverse`；`connect_timeout`/`retry_interval` 为秒，缺省 600/5。父级 MUST 解析并校验全部字段；非法内容 MUST 回报失败且不建立任何连接。父级 MUST 以 `link_id` 在进程内去重；重复任务 MUST 回报「链路任务已在运行」且不建第二条。

父级 `ws` 形式 MUST 先连中继 WebSocket（`X-XT-Relay-Key`、`X-XT-Edge-Id` 头，`hello`/`ready` 文本帧），再拨/听叶子传输。父级 `stream` 形式 MUST 用于「父级自己也是内网叶子」的多级中继：父级 MUST 在自己已有的上行链路上 `OPEN(relay, link_id)` 并等待 `OPEN_OK`，以该字节流作为中继通道，再拨/听叶子传输；MUST NOT 要求 `relay_key`、MUST NOT 新建监听端口、MUST NOT 连接任何中继 WebSocket。两种形式下父级 MUST 只做「叶子传输 ⇄ 中继通道」的字节 copy，MUST NOT 解析 `xt-lateral/v1` 帧、MUST NOT 做 AEAD、MUST NOT 读取或持有 `link_key`。

中继 MUST 在独立 goroutine 中运行，MUST NOT 阻塞心跳循环；`0xB6` 的任务结果在启动/失败时回报，后续状态由链路台账体现。传输或中继断开且任务未超时、未收到 `0xB7` 时 MUST 按 `retry_interval` 重连；收到 401/403/404 或关闭码 4001/4002/4003/4006 MUST 永久退出。父级 MUST NOT 在任务结果、日志或任何落盘位置写入 `relay_key`；结果只回报「中继已启动/已停止/失败原因」。未声明 `lateral_parent_v1` 的旧后门收到 0xB6 MUST 回报「不支持该功能」并继续心跳。

#### Scenario: 下发 ws 形式

- **WHEN** master 向声明 `lateral_parent_v1` 的父级下发 `xtl1|ws|…` 的 0xB6
- **THEN** 父级 MUST 先连中继并收到 `ready`，再拨/听叶子传输并开始字节 copy
- **AND** 任务结果 MUST NOT 含 `relay_key`

#### Scenario: 启动 SMB 中继

- **WHEN** Windows 父级收到内容为 `xtl1|ws|ws://…|…|…|smb|bind|\\10.0.0.9\pipe\x1|600|5` 的 0xB6
- **THEN** 父级 MUST 先连中继并收到 `ready`，再拨 `\\10.0.0.9\pipe\x1`
- **AND** 拨通后 MUST 双向 copy 字节直到 0xB7、中继关闭或超时
- **AND** 任务结果 MUST NOT 含 `relay_key`

#### Scenario: 下发 stream 形式

- **WHEN** 父级本身是内网叶子且声明 `lateral_multi_hop_v1`，master 下发 `xtl1|stream|-|<link_id>|…` 的 0xB6
- **THEN** 父级 MUST 在自己上行链路上 `OPEN(relay, link_id)` 并等待 `OPEN_OK`
- **AND** MUST NOT 要求 `relay_key` 或建立新的监听端口

#### Scenario: 重复 0xB6 被去重

- **WHEN** 同一 `link_id` 的中继已在父级运行，又收到一条 0xB6
- **THEN** 父级 MUST 回报「链路任务已在运行」
- **AND** MUST NOT 建立第二条中继或第二条管道连接

#### Scenario: 撤销后停止

- **WHEN** 父级收到内容为 `link_id` 的 0xB7
- **THEN** 父级 MUST 关闭中继与叶子传输并清理本地映射
- **AND** 重复 0xB7 MUST 幂等成功

#### Scenario: 旧后门降级

- **WHEN** 未声明 `lateral_parent_v1` 的旧后门收到 0xB6 或 0xB7
- **THEN** 它 MUST 回报「不支持该功能」并继续按心跳运行
- **AND** MUST NOT 关闭进程或中断已有任务

### Requirement: 数据面中转默认关闭并按目标白名单放行

叶子声明 `lateral_relay_v1` 时 MAY 在数据面直连失败后经 `OPEN(connect, host:port)` 请求监听器节点代拨。监听器节点 MUST 默认拒绝（`lateral.relay.enabled=false` 或 `allow=[]`），只有 `relay.enabled=true` 且目标命中 `lateral.relay.allow` 白名单时才放行。放行目标 MUST 是任务内容中给出的确切 `host:port`，MUST NOT 接受通配请求、MUST NOT 提供任意目标 CONNECT API、SOCKS 或 UDP 代理。命中判定 MUST 按 `监听器横向配置、上限与失败关闭` 定义的条目语义执行，解析不出 `host:port` 的目标 MUST 按未命中处理（fail-closed）。

数据面中转 MUST 复用既有一次性凭据/会话密钥：文件面凭据握手、终端会话密钥、代理 stream key 仍由叶子与目标节点端到端校验，监听器节点只做 TCP 中继、MUST NOT 解密业务字节、MUST NOT 缓存内容。节点 MUST 限制每条链路并发中转 stream 数与单 stream 字节数（`relay.max_streams`/`relay.max_bytes_per_stream`）；超限 MUST 以 `OPEN_ERR`（`CodeTargetDenied`）拒绝并写审计，审计 MUST NOT 含凭据或业务内容。

拒绝时叶子 MUST 把任务回报失败并附可读原因，MUST NOT 改走直连重试到超时。代理面经横向链路的场景 MUST 一并纳入：监听器创建 `relay_transport=lateral` 的代理转发时，部署 MUST 把代理节点 `public_addr` 的 `host:port` 加入 `relay.allow`，否则后门控制/数据 WS 经链路打开时会被拒绝并回报可读原因。

#### Scenario: 白名单内代拨

- **WHEN** 叶子对文件面地址或代理节点地址发起 `OPEN(connect)` 且目标命中 `relay.allow`
- **THEN** 节点 MUST 拨该目标并双向转发字节
- **AND** 目标节点的凭据/会话密钥仍由叶子与目标节点端到端校验

#### Scenario: 白名单外拒绝

- **WHEN** 叶子请求的目标不在 `relay.allow`（含端口不匹配、目标不可解析）
- **THEN** 节点 MUST 返回 `OPEN_ERR` code=8
- **AND** MUST NOT 尝试任何网络连接，叶子 MUST 把对应任务回报失败

#### Scenario: 默认关闭

- **WHEN** 监听器节点未配置 `lateral.relay` 或 `enabled=false`
- **THEN** 所有 `OPEN(connect)` MUST 被拒绝
- **AND** 叶子仍可跑纯控制面任务

#### Scenario: 中转上限

- **WHEN** 某条链路的中转并发流数达到 `relay.max_streams`，或单流字节数达到 `relay.max_bytes_per_stream`
- **THEN** 节点 MUST 以 `OPEN_ERR` 拒绝新流或终止超限流并写审计
- **AND** 该链路其它流与链路本身 MUST 保持可用

## ADDED Requirements

### Requirement: 链路 stream 的用途分派与多级中继

`sdk/lateral` 的 `Link` MUST 提供 `SetConnectHandler(func(target string) (io.ReadWriteCloser, error))` 与 `SetRelayHandler(func(linkID string) (io.ReadWriteCloser, error))` 两个可选处理器，并 MUST 在 `OPEN` 帧分派时按 purpose 路由：`PurposeControl` MUST 走既有 accept 队列；`PurposeConnect` MUST 调用 connect 处理器；`PurposeRelay` MUST 调用 relay 处理器。处理器返回错误或未设置处理器时 MUST 回 `OPEN_ERR`（`CodeTargetDenied` 与可读原因），MUST NOT 回协议错误、MUST NOT 关闭整条链路。`OPEN_OK` MUST 在处理器成功返回后发送；relay 处理器返回字节流后，监听器侧 MUST 在该流上继续运行子链路握手。

监听器节点 MUST 在 `attachRelay`（ws 形态）建立后为链路设置 connect 处理器（白名单 `net.DialTimeout`、双向 copy、执行中转上限与审计），并 MUST 在 stream 监听器中识别 `PurposeRelay`：把该 stream 从 HTTP 控制面剥离，交给 `attachRelayStream(linkID, stream)`，以该 stream 为字节流启动 `sdklateral.NewServer` 子链路会话（状态机、链路台账与 HTTP handler MUST 复用既有实现）。HTTP 控制面 MUST 只接收 `PurposeControl` 流，MUST NOT 把 relay/connect 流交给 HTTP handler。

`GetLateralTask` MUST 在父级主机自身是内网叶子（其台账 `lateral_json.parent_host_id` 非空）时返回 `stream` 形式的 0xB6 内容；否则 MUST 维持 `ws` 形式。由此多级中继 MUST 成立：叶子 L2 的父级 L1 也是叶子时，L1 用自己的上行链路 `OPEN(relay, L2_link_id)`；监听器在 L1 的链路上接受该 relay 流并为 L2 建立子链路会话，L2 的 HTTP 控制面与 `OPEN(connect)` 因此可达监听器，代理隧道经 L2→L1→监听器→代理节点传递，链路上每个父级只搬字节。

master 创建 `relay_transport=lateral` 的代理转发时 MUST 校验主机 `caps` 含 `proxy_socks_v1`（SOCKS5 场景）与 `proxy_relay_v1`（lateral 场景）、且主机为内网叶子；上游中继能力不可判断时 MUST 照常下发、由后门回报可读失败，MUST NOT 静默改直连。

#### Scenario: PurposeConnect 分派到白名单处理器

- **WHEN** 叶子对代理节点地址发起 `OPEN(connect)` 且目标命中白名单
- **THEN** 监听器 MUST 调 connect 处理器拨号，成功后回 `OPEN_OK` 并双向 copy
- **AND** 未设置处理器或处理器失败时 MUST 回 `OPEN_ERR(CodeTargetDenied)`，链路保持可用

#### Scenario: PurposeRelay 起子链路会话

- **WHEN** 内网叶子 L1 在其上行链路上收到 `OPEN(relay, L2_link_id)` 并把流交给监听器
- **THEN** 监听器 MUST 把该 stream 从 HTTP 控制面剥离，并以它启动 L2 的子链路会话
- **AND** L2 的控制面任务与 `OPEN(connect)` 经 L1 中继到达监听器

#### Scenario: 父级为叶子时返回 stream 形式

- **WHEN** master 对「自身也是内网叶子」的父级链路调用 `GetLateralTask`
- **THEN** 返回的 0xB6 内容 MUST 为 `xtl1|stream|-|<link_id>|…` 形式
- **AND** 直连父级（非叶子）MUST 仍返回 `xtl1|ws|…` 形式

#### Scenario: 多级中继链路

- **WHEN** 构建 L2（叶子）→ L1（叶子）→ 监听器 → 代理节点的深度链路
- **THEN** 每一级父级只做字节搬运，MUST NOT 解析 `xt-lateral/v1` 帧或持有下层 `link_key`
- **AND** L2 上的代理转发控制隧道 MUST 建立在监听器侧，字节经多级链路传递

#### Scenario: 横向传输入口能力门控

- **WHEN** 操作员对不是内网叶子或 `caps` 缺 `proxy_relay_v1` 的主机创建 `relay_transport=lateral` 的代理转发
- **THEN** master MUST 在创建前拒绝并提示能力不足
- **AND** MUST NOT 静默改为 `direct` 传输
