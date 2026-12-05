# Spec Delta

## MODIFIED Requirements

### Requirement: 端口转发任务 0xB5

0xB5 MUST 为端口转发任务。任务内容 MUST 由 master 拼装为六段：

```
<代理节点控制ws地址>|<16位转发key>|<目标地址或 ->|<转发ID>|<mode:port|socks5>|<transport:direct|lateral>
```

第 5 段 MUST 为 `port`（固定目标，兼容存量）或 `socks5`（RFC1928 动态目标）；第 6 段 MUST 为 `direct`（后门直拨，缺省）或 `lateral`（控制/数据 WS 经横向链路中转）。`mode=socks5` 时第 3 段 MUST 为 `-`，动态目标由 `open` 控制帧按 CONNECT 下发。`http_bind_worker` MUST 只负责排队，不解析、不改写。master MUST 拒绝包含 `|` 的目标地址，并 MUST 用 `net.SplitHostPort` 校验第 3 段为合法 `host:port`（`socks5` 的 `-` 除外）。

master MUST 按主机 `caps` 门控下发：`mode=socks5` 只下发给 `caps` 含 `proxy_socks_v1` 的后门，`transport=lateral` 只下发给 `caps` 含 `proxy_relay_v1` 且自身是内网叶子的主机；未声明对应能力的旧后门 MUST NOT 收到 `socks5`/`lateral` 的转发。后门 MUST 在主机信息 `caps` 中如实声明 `proxy_socks_v1`（能解析动态目标 `open` 帧并按第 4 段拨号）与 `proxy_relay_v1`（能用横向链路 `OPEN(connect)` 承载代理协议），未实现 MUST NOT 声明。

植入端 MUST 解析并校验 ws 地址、16 位 key 与目标格式；MUST 在独立 goroutine 中运行，不得阻塞心跳循环。植入端 MUST 主动出站连接第 1 段控制 WebSocket 并携带 `?type=t&key=<key>`，首帧 MUST 为精确的 `hello|proxyv1`（MUST NOT 追加版本段，旧代理节点要求精确匹配），收到 `ready|<forward_id>|<listen_port>` 后才可回报「转发已建立」。密文格式能力协商 MUST 走控制隧道：代理节点 MAY 在 `ready` 第 4 段追加自身支持的密文格式版本（`3` = v3）；植入端收到 ≥3 的声明后 MUST 回发 `cipher|<自身最高版本>` 帧，双方均声明 v3 后该连接才使用 v3 格式，否则 MUST 按旧格式互通。植入端 MUST 以 `forward_id` 在进程内去重，重复任务 MUST 回报「转发任务已在运行」并返回，MUST NOT 建立第二条控制连接。旧后门兼容性 MUST 保留：四段内容（第 5/6 段缺省）MUST 按 `port`/`direct` 语义处理；新后门解析六段时第 5/6 段缺失 MUST 按缺省归一；旧后门以 `SplitN(...,4)` 解析六段内容时第 4 段为 `转发ID|mode|transport`，仅用于进程内去重，MUST NOT 影响连接行为。

`transport=lateral` 时，植入端 MUST 自身是内网叶子后门（编译期已写入横向链路配置），并 MUST 用横向链路的 `OPEN(connect, <控制ws地址的 host:port>)` 获得字节流代替 `net.Dial`，控制 WS 与数据 WS MUST 各开一条流；WebSocket 拨号 MUST 通过 `gorilla.Dialer.NetDial` 使用该流建立，`wss://` 地址 MUST 直接回报不支持。流打开失败 MUST 视为该隧道不可用并按既有重连策略处理（经链路的控制重连间隔为 5 秒，永久错误 MUST 退出），MUST NOT 静默改直连。直连后门（未配置横向链路）收到 `transport=lateral` 的任务 MUST 回报「不支持该功能：当前后门未配置横向链路」并继续运行。

控制隧道断开后，植入端 MUST 在 5 秒加抖动后使用同一 key 重试；握手 HTTP 401/404、关闭码 4001/4002/4003 或非 503 的握手失败 MUST 永久退出并回报原因；503、网络错误与关闭码 1001 MUST 重试。植入端 MUST 为控制与数据 WebSocket 设置读超时与 pong handler，MUST NOT 因半开连接永久阻塞。

收到控制帧 `open|<stream_token>|<stream_key>` 后，植入端 MUST 按 0xB5 第 5 段解释目标：`port` 模式下固定拨号第 3 段目标；`socks5` 模式下 `open` 帧 MUST 为 `open|<stream_token>|<stream_key>|<target>`，植入端 MUST 以第 4 段为动态目标拨号，第 4 段为空时 MUST 回落第 3 段。与节点协商 cipher v3 时 `open` 帧 MUST 追加 cipherVer 段（固定模式第 4 段、SOCKS5 模式第 5 段），未协商时 MUST 保持旧段数。植入端 MUST NOT 对固定模式的多余段做目标解释。拨号成功后再以 `?type=d&key=<key>&stream=<token>` 连接数据 WebSocket；目标拨号失败 MUST 通过控制帧 `error|<token>|<可读原因>` 回报并放弃该 stream。

数据 WebSocket MUST 承载 AES 密文文本帧，密钥 MUST 为该控制帧下发的 `stream_key`（32 个十六进制字符，解码后 16 字节），MUST NOT 取自任何部署级共享秘密；单帧明文上限 32 KiB。TCP EOF MUST 通过明文哨兵 `vbfwd1:fin` 传播为对端 `CloseWrite`，两个方向都结束或任一端错误时关闭 stream。解密失败或空明文 MUST 关闭该 stream，MUST NOT 静默丢帧。

不识别 0xB5 的存量植入端 MUST 继续按未知任务类型回报「不支持该功能」并继续运行。新模板 MUST 在 Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵树中同时实现 `core/send.go` 的 0xB5 分支、平台无关的 `core/proxy.go`（含动态目标与 `transport=lateral` 分支）与 `core/relay.go` 的 `stream` 形式；同平台两棵树（Linux 与 ShellCode/Linux、Windows 与 ShellCode/Windows）的对应文件 MUST 逐字节一致，跨平台之间 MUST 逻辑一致且仅允许 module 导入名不同。模板 `AESDecrypt` MUST 对畸形 hex、非块长度整数倍与非法 padding 安全失败而不 panic。后门编译配置 MUST NOT 再包含部署级通讯密钥 `config.KEY`。

#### Scenario: 创建转发后建立控制隧道

- **WHEN** master 下发 0xB5 且内容为 `ws地址|16位key|target|forward_id|port|direct`
- **THEN** 后门连接控制 WS、发送 hello 并等待 ready
- **AND** 收到 ready 后回报「转发已建立」，控制隧道保持在线

#### Scenario: 外部连接触发数据通道

- **WHEN** 外部客户端连接代理节点固定转发监听端口
- **THEN** 后门收到 `open|token|stream_key`（协商 v3 时第 4 段为 cipherVer），拨通第 3 段 target 后连接数据 WS
- **AND** 两侧字节经 AES 帧双向转发

#### Scenario: SOCKS5 动态目标

- **WHEN** master 下发 0xB5 且第 3 段为 `-`、第 5 段为 `socks5`，后门随后收到 `open|token|stream_key|<target>`
- **THEN** 后门 MUST 以第 4 段 target 为动态目标拨号
- **AND** 第 4 段为空时 MUST 回落第 3 段；目标缺失或非法时 MUST 通过 error 帧回报

#### Scenario: 经横向链路传输

- **WHEN** 0xB5 第 6 段为 `lateral`
- **THEN** 后门 MUST 先用 `OPEN(connect, 代理节点 host:port)` 打开字节流，再在其上跑控制 WS 与数据 WS
- **AND** 流打开失败 MUST 按重连策略处理并回报可读原因，MUST NOT 改直连

#### Scenario: 断线重连

- **WHEN** 控制 WS 因网络抖动断开
- **THEN** 后门 5 秒加抖动后使用同一 key 重连
- **AND** 重连成功后转发恢复，不重复上报「转发已建立」

#### Scenario: 手动关闭转发

- **WHEN** 代理节点以关闭码 4001 关闭控制 WS
- **THEN** 后门永久退出该转发并回报「转发已关闭」
- **AND** 不再重试；其他 0xB5 转发不受影响

#### Scenario: 存量后门降级

- **WHEN** 不支持 0xB5 的存量后门收到该任务，或六段内容到达未声明新 caps 的旧后门
- **THEN** 不支持的后门回报「不支持该功能」并继续按心跳节奏运行
- **AND** 六段内容到达旧后门时第 4 段为 `转发ID|port|direct`，仅用于去重，行为与四段一致

#### Scenario: 目标不可达

- **WHEN** 后门收到 open 但 target 拒绝连接
- **THEN** 后门发送 error 控制帧并放弃该 stream
- **AND** 控制隧道保持在线，后续外部连接仍可重试

#### Scenario: 能力门控

- **WHEN** master 为缺少 `proxy_socks_v1` 的后门创建 SOCKS5 转发，或为缺少 `proxy_relay_v1` 的主机创建 `lateral` 传输转发
- **THEN** master MUST 在创建前拒绝并提示重新编译部署后门
- **AND** MUST NOT 下发对应 0xB5 任务

#### Scenario: 四棵模板树一致

- **WHEN** 比对四棵后门模板树
- **THEN** 四棵 `core/send.go` 都包含 0xB5 分支且 `core/proxy.go` 都包含动态目标与 lateral 分支
- **AND** 两棵 Linux 树与两棵 Windows 树各自的 `core/proxy.go` 逐字节一致，跨平台仅 module 导入名不同
- **AND** 四棵树的后门配置 MUST NOT 含 `config.KEY`

### Requirement: 横向链路任务 0xB6 与 0xB7

`0xB6`（`LATERAL_LINK`）MUST 由 master 在操作员「启动链路/重新下发」时下发，内容 MUST 为以下两种之一：

```
xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
xtl1|stream|-|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
```

`0xB7`（`LATERAL_UNLINK`）内容 MUST 仅为 `link_id`。`0xB6` 的 `relay_key` MUST 为 64 位十六进制（32 字节）per-link 密钥；`stream` 形式第 3 段 MUST 为固定占位 `-`（不使用中继 WebSocket、不携带 `relay_key`），其余段与 `ws` 形式对齐。`link_id` MUST 为 32 位十六进制；`transport` MUST 为 `smb`/`tcp`；`direction` MUST 为 `bind`/`reverse`；`connect_timeout`/`retry_interval` 为秒，缺省 600/5。`http_bind_worker` MUST 只排队与送达，MUST NOT 解析、改写或消费其中任何字段。

`0xB6`/`0xB7` 的内容由监听器节点在 `GetLateralTask` 中拼装（因为含 per-link `relay_key`），master MUST 原样 `SendCommand`、MUST NOT 解析或改写。父级主机自身是内网叶子时 MUST 由监听器返回 `stream` 形式，否则返回 `ws` 形式。这是既有 `GetForwardTask`（0xB5 重新下发）模式的延续，不改变「0xA1–0xB5 由 master 拼装」的语义。

父级后门收到 0xB6 后 MUST 校验内容、以 `link_id` 去重、先建立中继（`ws` 或 `stream`）再拨/听叶子传输，并只做字节 copy；MUST NOT 解析 `xt-lateral/v1` 帧、MUST NOT 持有 `link_key`。`stream` 形式下父级 MUST 用自身上行链路的 `OPEN(relay, link_id)` 作为中继通道并等待 `OPEN_OK`，MUST NOT 连接中继 WebSocket 或新建监听端口；`ws` 形式语义保持不变。收到 0xB7 MUST 关闭中继与叶子传输并幂等清理。结果 MUST NOT 含 `relay_key`。

未声明 `lateral_parent_v1` 的存量后门收到 0xB6/0xB7 MUST 回报「不支持该功能」并继续按心跳运行；master MUST 只向声明该能力的在线父级下发。

#### Scenario: 下发 ws 形式

- **WHEN** master 向声明 `lateral_parent_v1` 的父级下发 `xtl1|ws|…` 的 0xB6
- **THEN** `http_bind_worker` MUST 原样入队并送达
- **AND** 父级 MUST 先连中继、再拨/听叶子地址、再开始字节 copy

#### Scenario: 下发 stream 形式

- **WHEN** 父级本身是内网叶子且声明 `lateral_multi_hop_v1`，master 下发 `xtl1|stream|-|…` 的 0xB6
- **THEN** 父级 MUST 在自己上行链路上 `OPEN(relay, link_id)` 并等待 `OPEN_OK`
- **AND** MUST NOT 要求 `relay_key` 或建立新的监听端口

#### Scenario: 重复任务去重

- **WHEN** 同一 `link_id` 的中继已在父级运行，又收到一条 0xB6
- **THEN** 父级 MUST 回报「链路任务已在运行」
- **AND** MUST NOT 建立第二条中继

#### Scenario: 旧后门降级

- **WHEN** 未声明 `lateral_parent_v1` 的旧后门收到 0xB6 或 0xB7
- **THEN** 它 MUST 回报「不支持该功能」并继续心跳
- **AND** MUST NOT 关闭进程或中断已有任务
