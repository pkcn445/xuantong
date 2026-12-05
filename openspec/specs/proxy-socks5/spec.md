# proxy-socks5 Specification

## Purpose
定义代理节点作为 SOCKS5 服务端（RFC 1928，仅 TCP CONNECT）的动态目标接入面：外部工具（`curl --socks5`、proxychains 等）经一条独立绑定的 SOCKS5 监听口接入，每个 CONNECT 的目标在认证通过后经控制帧下发给后门（或由代理节点本机 / 上游互联通道拨号），字节流继续走既有按 stream 铸发密钥的加密数据通道。本能力只覆盖 SOCKS5 监听口的协议与接入语义；固定目标转发的透明语义、0xB5 内容格式、互联通道出口与 DNS 之外的协议扩展分别在 `proxy-forward`、`proxy-upstream-link` 与既有能力中定义。

## Requirements

### Requirement: 代理节点提供 RFC1928 SOCKS5 CONNECT 监听口

代理节点 MUST 在 `mode=socks5` 的转发上绑定独立的 SOCKS5 监听口（监听地址取 `forward_bind`，端口经 `ProbePort` 推荐或校验），并在 `meta_json.features` 中声明 `socks5_v1`。未声明该特征的旧节点 MUST NOT 提供 SOCKS5 转发，master MUST 在创建入口拒绝并提示节点未升级。

SOCKS5 监听口 MUST 支持 RFC 1928 的方法协商与请求解析：版本 MUST 为 `0x05`，不支持的方法集合 MUST 回 `0xFF` 并关闭；命令 MUST 只支持 `CONNECT`（`0x01`），`BIND`（`0x02`）与 `UDP ASSOCIATE`（`0x03`）MUST 回 `REP=0x07`（Command not supported）后关闭；地址类型 MUST 支持 IPv4（`0x01`）、域名（`0x03`，长度 1–255）与 IPv6（`0x04`），其它地址类型 MUST 回 `REP=0x08`（Address type not supported）后关闭。CONNECT 成功应答 MUST 为 `VER=5、REP=0x00、RSV=0、ATYP=0x01、BND.ADDR=0.0.0.0、BND.PORT=0`（代理节点不感知真实绑定地址）。解析出的目标 MUST 为 `host:port` 且 MUST NOT 含 `|`、CR、LF、NUL 等会污染控制帧段分隔的字符，非法目标 MUST 回可读失败 REP 并关闭。

固定目标转发（`mode=port`）的监听口 MUST 保持裸 TCP 透明，MUST NOT 识别或解析 SOCKS5；对固定转发端口发送 SOCKS5 握手的行为 MUST 不被当作 SOCKS5 服务处理（按透明字节流转发），以避免误伤任意 TCP 协议。

#### Scenario: curl 经 SOCKS5 接入

- **WHEN** 外部工具以 `curl --socks5 <代理节点地址>:<监听端口>` 访问动态目标
- **THEN** 代理节点完成 SOCKS5 方法协商与 CONNECT，并在数据通道就绪后回 `REP=0x00` 成功应答
- **AND** 后续字节经既有加密数据通道到达目标

#### Scenario: 拒绝 BIND 与 UDP ASSOCIATE

- **WHEN** 客户端发送 `BIND` 或 `UDP ASSOCIATE` 请求
- **THEN** 节点 MUST 回 `REP=0x07` 并关闭该连接
- **AND** MUST NOT 建立任何数据通道

#### Scenario: 地址类型与目标校验

- **WHEN** 客户端使用 IPv4、域名或 IPv6 地址类型发起 CONNECT，或使用未知地址类型/含控制字符的目标
- **THEN** 合法地址 MUST 被接受并转换为 `host:port`
- **AND** 未知地址类型 MUST 回 `REP=0x08`，目标含 `|`/控制字符或端口为 0 MUST 回可读失败 REP 且不登记 pending

#### Scenario: 固定转发不识别 SOCKS5

- **WHEN** 客户端向一条 `mode=port` 的转发端口发送 SOCKS5 握手字节
- **THEN** 节点 MUST 按透明 TCP 转发这些字节，MUST NOT 回 SOCKS5 应答
- **AND** 转发行为不受该能力影响

### Requirement: SOCKS5 认证使用转发 ID 与外部客户端凭据

SOCKS5 监听口 MUST 支持 RFC 1929 用户名/口令认证：用户名 MUST 为该转发的 `forward_id`，口令 MUST 为该转发的外部客户端凭据（与固定转发同一把 128 位随机凭据），比较 MUST 使用常量时间算法。存量转发若没有客户端凭据 MUST 按未授权处理，MUST NOT 回落无认证。

节点 MUST 同时接受「无认证」（方法 `0x00`），但仅当来源 IP 已通过既有 `/<route_path>/auth` 换票接口持有该转发有效票据时放行（与固定转发同一套票据机制，票据绑定来源 IP 与转发 ID）；票据 MUST 在放行时消费，重复使用 MUST 被拒绝。方法选择 MUST 优先用户名/口令（客户端同时提供 `0x02` 与 `0x00` 时 MUST 选择 `0x02`，MUST NOT 白白消费票据）；只有客户端未提供 `0x02` 时才考虑票据路径；两种方式任一通过 MUST 放行，均不通过 MUST 在方法协商阶段回 `0xFF` 并关闭；用户名/口令子协商失败 MUST 回 RFC 1929 失败状态（`0x01 0x01`）后关闭。

认证与授权 MUST 发生在登记 pending、发送 `open` 控制帧与向后端拨号之前；未通过认证的连接 MUST NOT 触发任何目标拨号、MUST NOT 登记 pending。节点 MUST NOT 在日志、错误信息或任何应答中回显客户端凭据或票据。

#### Scenario: 用户名口令认证通过

- **WHEN** 客户端以 username=`forward_id`、password=该转发的客户端凭据发起 SOCKS5 会话
- **THEN** 节点 MUST 选择用户名/口令方式并回认证成功（`0x01 0x00`）
- **AND** 继续处理 CONNECT 请求

#### Scenario: 认证失败不触发拨号

- **WHEN** 客户端提供错误用户名或口令，且来源 IP 没有有效票据
- **THEN** 节点 MUST 在方法协商阶段回 `0xFF`（或口令方式已选中时回 RFC 1929 失败状态）并关闭连接
- **AND** MUST NOT 登记 pending、MUST NOT 向后端发送 `open`、MUST NOT 拨号任何目标

#### Scenario: 票据回退无认证

- **WHEN** 客户端只提供无认证方式，且来源 IP 持有该转发的有效票据
- **THEN** 节点 MUST 选择无认证方式、消费票据并继续处理 CONNECT
- **AND** 同一票据再次使用 MUST 被拒绝

#### Scenario: 不消费票据的场景

- **WHEN** 客户端同时提供用户名/口令与无认证两种方法
- **THEN** 节点 MUST 选择用户名/口令方式，MUST NOT 消费该来源的票据
- **AND** 票据仍可用于后续无认证连接

### Requirement: CONNECT 目标经控制帧下发给后门

`exit_mode=beacon` 的 SOCKS5 转发在 CONNECT 受理后 MUST 先登记含目标串的 pending（携带 stream token、一次性帧密钥与 generation），再经控制 WS 发送 `open|<token>|<stream_key>|<target>`（协商 cipher v3 时第 5 段追加 `<cipherVer>`）。目标 MUST 恒为第 4 段、cipherVer MUST 可选为第 5 段；后门 MUST 按 0xB5 第 5 段 `mode=socks5` 解释第 4 段为动态目标。等待数据通道配对的上限 MUST 为 10 秒。

数据通道配对成功后，节点 MUST 先向客户端回 `REP=0x00` 成功应答，再开始双向转发——目标数据 MUST NOT 抢在成功应答之前写入客户端连接。后门通过 `error|<token>|<可读原因>` 回报目标拨号失败时，节点 MUST 向客户端回 `REP=0x05`（Connection refused）并关闭连接；等待配对超时 MUST 回 `REP=0x06`（TTL expired）并关闭连接；控制连接缺失或 pending/stream 超过上限时 MUST 回 `REP=0x05` 并关闭，MUST NOT 挂起。客户端在等待期间断开时，节点 MUST 删除 pending 并释放资源。

#### Scenario: 目标经控制帧下发

- **WHEN** SOCKS5 客户端对 `10.1.2.3:445` 发起 CONNECT 且控制隧道在线
- **THEN** 节点 MUST 登记 pending 并发送含第 4 段目标 `10.1.2.3:445` 的 `open` 控制帧
- **AND** 后门按动态目标拨号，配对成功后节点回 `REP=0x00` 并开始泵数据

#### Scenario: 后门拨号失败

- **WHEN** 后门对 CONNECT 目标拨号被拒并发送 `error` 控制帧
- **THEN** 节点 MUST 向客户端回 `REP=0x05` 并关闭连接
- **AND** 控制隧道保持在线，后续 CONNECT 仍可重试

#### Scenario: 等待配对超时

- **WHEN** `open` 发出后 10 秒内数据通道未配对
- **THEN** 节点 MUST 删除 pending、回 `REP=0x06` 并关闭连接
- **AND** 不积累等待资源

#### Scenario: 无控制连接时快速失败

- **WHEN** 转发尚无后门控制隧道时客户端发起 CONNECT
- **THEN** 节点 MUST 回 `REP=0x05` 并立即关闭连接
- **AND** MUST NOT 登记 pending 或长时间挂起公开端口连接

### Requirement: SOCKS5 出口模式与错误 REP 映射

SOCKS5 转发的 `exit_mode` MUST 决定目标拨号路径：`beacon` 经后门（见上一条要求）；`worker` 由代理节点本机 `net.Dial` 目标（超时不超过 10 秒）；`upstream` 由代理节点作为 SOCKS5 客户端连到互联通道的上游代理节点，完成认证后以客户端 CONNECT 请求的目标发起上游 CONNECT。三种出口的对外 SOCKS5 语义 MUST 一致。

错误 REP 映射 MUST 稳定：目标不可达、连接被拒、后门 `error`、控制隧道缺失、pending/stream 超限与本地拨号失败 MUST 回 `REP=0x05`；等待数据通道配对超时 MUST 回 `REP=0x06`；`BIND`/`UDP ASSOCIATE` MUST 回 `REP=0x07`；不支持的地址类型 MUST 回 `REP=0x08`；请求内容非法（域名为空、端口为 0、目标含控制字符）MUST 回 `REP=0x01`。`exit_mode=upstream` 时上游返回的非零 REP MUST 原样回给客户端（如 `0x05`），本地无法连到上游或认证失败 MUST 回 `REP=0x05`。任何失败 MUST 关闭对应连接，MUST NOT 影响同一转发上的其它连接。

#### Scenario: worker 出口成功

- **WHEN** `exit_mode=worker` 的 SOCKS5 转发收到 CONNECT 且目标可达
- **THEN** 节点 MUST 本机拨通目标、回 `REP=0x00` 后双向转发
- **AND** 该转发不要求后门在线

#### Scenario: upstream 出口透传上游 REP

- **WHEN** `exit_mode=upstream` 的 SOCKS5 转发收到 CONNECT，上游以 `REP=0x05` 拒绝
- **THEN** 客户端 MUST 收到 `REP=0x05`
- **AND** 节点 MUST 记录链路最近错误，MUST NOT 改用本机直连兜底

#### Scenario: upstream 本地失败

- **WHEN** 互联通道不可用、上游认证失败或上游地址连不上
- **THEN** 节点 MUST 回 `REP=0x05` 并关闭客户端连接
- **AND** MUST NOT 阻塞转发上其它连接

### Requirement: SOCKS5 转发的并发、超时与安全边界

代理节点 MUST 对 SOCKS5 监听口实施与固定转发一致的资源上限：每条转发并发 stream 缺省 128、pending 缺省 64，超限 MUST 回 `REP=0x05` 并关闭而不是阻塞 accept 循环。认证与请求协商（方法协商 + 认证 + CONNECT 读取）总时长 MUST 有上限（缺省 10 秒），超时 MUST 关闭连接；目标拨号与上游连接超时 MUST 不超过 10 秒。活跃 stream 结束 MUST 从统计中移除，客户端断开 MUST 释放对应资源。

SOCKS5 转发承载的业务字节 MUST 继续走既有按 stream 铸发密钥的加密数据通道（`proxy-forward` 的「转发数据使用按转发与 stream 派生的 AES 密钥加密」），MUST NOT 引入明文旁路或部署级共享密钥。代理节点 MUST NOT 在日志、审计或错误信息中记录客户端凭据、票据、stream 密钥或密文内容；失败原因 MUST 只包含目标地址与可读协议层原因。本能力 MUST NOT 提供 UDP 代理、SOCKS4、任意目标 CONNECT API 或 0xB5 之外的隧道形态。

#### Scenario: 并发上限

- **WHEN** 一条 SOCKS5 转发的活跃 stream 数达到上限后又有新 CONNECT
- **THEN** 节点 MUST 回 `REP=0x05` 并关闭新连接
- **AND** 既有连接不受影响、accept 循环不被阻塞

#### Scenario: 协商超时

- **WHEN** 客户端建立 TCP 连接后 10 秒内未完成方法协商、认证或 CONNECT 请求
- **THEN** 节点 MUST 关闭该连接并释放资源
- **AND** 不登记 pending、不触发拨号

#### Scenario: 错误信息不含凭据

- **WHEN** SOCKS5 会话因认证失败、目标不可达或上游拒绝而结束
- **THEN** 节点日志与返回的错误原因 MUST 只包含协议层原因与目标地址
- **AND** MUST NOT 出现客户端凭据、票据、帧密钥或密文
