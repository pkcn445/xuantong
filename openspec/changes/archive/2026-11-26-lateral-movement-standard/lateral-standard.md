# 玄同横向链路标准（xt-lateral/v1）

> 状态：提案草案（OpenSpec change `2026-11-26-lateral-movement-standard` 的附件）。
> 本文件是面向**监听器节点实现者**与**后门作者**的规范性标准；实施阶段正文迁入
> `sdk/spec/lateral-movement.md`，并同步 `sdk/spec/README.md` 的阅读顺序与
> `sdk/CHANGELOG.md`。本文件中的 MUST / MUST NOT / SHOULD / MAY 与 SDK 规范同义。

---

## 0. 一句话

**横向链路把「内网后门的控制面字节流」装进一条加密的、可多路复用的字节管道；
管道的一端是监听器节点，另一端是内网后门，中间的中继后门只做字节搬运，不解析、
不解密、不持有内网后门的密钥。**

---

## 1. 范围与角色

| 角色 | 定义 | 典型进程 |
|---|---|---|
| **出口后门 / 父级（edge）** | 已经有一条直连监听器节点的控制通道，且能访问目标主机的后门。它执行 `0xB6`，把「叶子后门 ↔ 监听器节点」的字节搬运到监听器节点。 | 普通 HTTP 后门（新增 `lateral_parent_v1` 能力） |
| **内网后门 / 叶子（leaf）** | 运行在目标主机、没有（或不应使用）直连监听器节点出口的后门。它通过 SMB 命名管道或 TCP 与父级建立字节流，并把**原控制面协议**跑在这条字节流上。 | 由监听器节点专门编译的横向载荷 |
| **链路（link）** | 一条父级 ↔ 叶子的关联，`link_id` 标识。v1 一条链路承载一个叶子；链路内部用 stream 多路复用承载该叶子的多条控制连接与可选数据面连接。 | — |
| **中继通道（relay）** | 父级 ↔ 监听器节点之间搬运链路字节的通道。v1 内置实现是监听器节点上的一个随机路径 WebSocket。 | — |
| **监听器节点（worker）** | 链路的终点：终止 `xt-lateral/v1`、把 stream 还原成连接、复用既有控制面 handler、维护主机与链路台账。 | `http_bind_worker` 或第三方 listener worker |
| **master** | 只做编排、台账展示、审计与权限；**不转发任何字节、不持久化链路密钥**（`relay_key` 仅在内存中经手一次用于下发）。 | `master` |

**归属规则（硬约束）**

- 一棵横向树（父级 + 全部后代）MUST 只属于**同一个监听器节点**。叶子主机的任务队列、
  会话密钥、离线判定都在这个节点本地完成；跨节点的树 MUST 被 master 拒绝。
- 横向链路是监听器节点的**可选能力**，不是第六类 worker。控制台仍只有五类节点；
  链路信息挂在 host 上，链路台账在监听器节点本地。
- 父级后门 MUST 已经在线（有直连控制通道）且上报 `lateral_parent_v1`；叶子后门
  MUST 上报 `lateral_leaf_v1`。两者都由监听器节点在编译/上线时写入与校验。

---

## 2. 设计原则

1. **字节透明**：链路只提供可靠、有序、双向字节流；叶子跑什么控制协议（HTTP、
   自定义 TCP、DNS over stream…）由监听器节点与叶子约定。监听器节点 MUST NOT
   要求链路层理解控制面 JSON、任务类型或路由。
2. **端到端加密**：链路 AEAD 的密钥只有叶子与监听器节点持有。父级只看到密文，
   MUST NOT 需要、请求或持有 `link_key`。父级被拿下不等于叶子会话明文泄露。
3. **父级是笨管道**：父级只做「叶子传输 ↔ 中继通道」的字节 copy；不解析帧、
   不做流控决策、不持有叶子密钥。这样多跳、第三方协议、不同传输可以复用同一套父级。
4. **每链路一密**：`link_key` 与 `relay_key` 都是 per-link 的 256 位密钥，
   由监听器节点铸造或派生；MUST NOT 存在跨链路、跨节点、编译期写死的部署级共享密钥。
5. **失败关闭**：版本不符、握手失败、MAC/AEAD 失败、能力未声明、地址非法、
   中继鉴权失败，一律拒绝；MUST NOT 回落明文、MUST NOT 回落直连、MUST NOT
   把「不支持」当成成功。
6. **不改变既有控制面形状**：控制面仍是 6 条路由、固定下标；数据面仍是 7 条路由。
   链路中继端点是监听器节点的**独立端点**，不占用 `API[]` / `RAPI[]` 的任何下标。
7. **最小暴露**：命名管道名不可预测、ACL 收紧；TCP 监听默认只绑必要接口；中继端点
   随机路径、必须凭 `relay_key` 升级；数据面中转默认关闭且按目标白名单放行。

---

## 3. 架构

### 3.1 单跳（v1 内置）

```
                 目标内网                                  DMZ / 出口
┌──────────────────────────────┐          ┌──────────────────────────────┐
│  leaf (内网后门)              │          │  edge (出口后门)              │
│  ┌────────────────────────┐  │  SMB/TCP │  ┌────────────────────────┐  │
│  │ 原控制面协议（HTTP）    │  │◀────────▶│  │ 0xB6 relay：            │  │
│  │ + xt-lateral/v1 帧     │  │  字节流   │  │  pipe/socket ⇄ WS 字节  │  │
│  └────────────────────────┘  │          │  └───────────┬────────────┘  │
└──────────────────────────────┘          └──────────────┼───────────────┘
                                                          │ 原有控制通道
                                                          │ + 中继 WebSocket
                                              ┌───────────▼───────────────┐
                                              │ listener worker            │
                                              │  relay endpoint (随机路径)  │
                                              │  xt-lateral/v1 终止        │
                                              │  虚拟连接 → 控制面 handler  │
                                              │  主机/队列/链路台账         │
                                              └───────────────────────────┘
```

- 叶子先建立 SMB/TCP 字节流，再在流上做 `xt-lateral/v1` 握手；握手完成后，
  stream 0（以及后续 `OPEN(control)` 的 stream）承载叶子的控制面连接。
- 父级先连中继 WebSocket，再拨/听叶子的 SMB/TCP 地址；两个方向都只 copy 字节。
- 监听器节点把中继 WebSocket 收到的字节喂给链路解析器，把解密后的 stream 还原成
  `net.Conn`，再交给既有控制面协议 handler（内置实现是 `http.Serve` + Gin handler）。
- 主机的 `beacon_id`、任务队列、结果回写、离线判定与直连主机完全一致；额外字段
  只描述「它在树的哪个位置」。

### 3.2 多跳（协议预留，v1 内置不要求）

链路协议从第一版就带 `stream_id` 与 `OPEN(relay)` 语义，因此一个叶子如果同时具备
`lateral_parent_v1` 与 `lateral_multi_hop_v1`，可以再做下一层叶子的父级：

```
leaf C ──SMB/TCP──▶ leaf B ──(stream N)──▶ edge A ──relay WS──▶ worker
```

B 不解析 C 的帧，只把 C 的字节写进自己链路的一个 `relay` stream；worker 在该
stream 上启动第二个链路解析器。每一跳只增加一次字节 copy，密钥仍然是 C↔worker
端到端。v1 内置实现 MUST 至少支持单跳；多跳是**可选能力**，master MUST NOT 向
未声明 `lateral_multi_hop_v1` 的叶子下发「再建下一层」的操作。

### 3.3 与 Cobalt Strike 的对应

| Cobalt Strike | 玄同 `xt-lateral/v1` | 说明 |
|---|---|---|
| SMB Beacon（bind named pipe） | `transport=smb` + `direction=bind` + link | 叶子建管道服务器，父级拨 `\\target\pipe\name` |
| `link <host> [pipe]` | master「启动链路」→ `0xB6` 下发到父级 | 父级连中继并拨管道 |
| `unlink` | master「断开链路」→ `RevokeLateralLink` + `0xB7` | 中继关闭、叶子停止重连 |
| 父/子 Beacon、∞∞ 图标、Pivot Graph | `lateral_link` 台账 + host 的 `parent/depth/root` | 主机详情展示链路链 |
| 子 Beacon 经父级取任务、回结果 | 叶子控制面原样跑在 link stream 上 | worker 仍按主机队列取任务 |
| 父级转发子 Beacon 的加密流量 | 父级只 copy 密文字节 | link AEAD 终止在 worker |
| 445 / named pipe | SMB 绑定 | 需要 445 与管道 ACL 允许父级账户 |
| `connect <host> <port>`（TCP Beacon） | `transport=tcp` + `direction=bind` | 跨平台 |
| `jump psexec/winrm/wmi`、`remote-exec` | v1 为 `technique=manual`；自动化投递另立 `lateral-exec` 提案 | 传输与投递解耦 |
| `spawn` / `inject` | 既有 `0xA3` / `0xB4` | 与链路正交 |
| SOCKS / port forward | 既有 `proxy_worker`（0xB5） | 链路不承担网络代理 |

**关键差异（有意的）**

- CS 的父级与 team server 之间是同一套 Beacon 协议，父级天然按同一套传输栈封装子帧；玄同把父级
  降级为**纯字节泵**，因此第三方监听器协议、不同加密、多跳都不需要改父级代码。
- CS 的 SMB Beacon 一旦成为 peer 就不能再走 HTTP/DNS；玄同同样默认**不回落直连**，
  但允许实现者显式配置 `fallback_direct`（v1 内置不提供，见 §6）。
- CS 的 team server 统一持有全部 Beacon 密钥；玄同的 worker 只持有自己树的密钥，
  master 不持久化任何链路密钥。

---

## 4. 传输绑定

### 4.1 SMB 命名管道（Windows）

| 项 | 要求 |
|---|---|
| 方向 | `bind`（必需）：叶子 `CreateNamedPipe`，父级 `CreateFile` 拨 `\\<target>\pipe\<name>`。`reverse`（可选）：父级建管道服务器，叶子拨 `\\<parent>\pipe\<name>`。 |
| 管道模式 | MUST 使用 **byte 模式**（`PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT`）；MUST NOT 依赖消息边界。 |
| I/O 模式 | MUST 使用 `FILE_FLAG_OVERLAPPED` 创建父级/叶子两端句柄，由 IOCP 驱动并发读写；MUST NOT 使用同步句柄（同步句柄在 link 握手后可能出现 `WriteFile`/`ReadFile` 互相阻塞）。 |
| 实例数 | SHOULD 允许 2–4 个实例以支持断开重连；MUST NOT 无上限。 |
| 名称 | 由监听器节点生成，形如 `\\.\pipe\<8–32 位随机串>`；MUST NOT 使用 `msagent_*`、`postex_*`、`status_*` 等公开工具特征名；MUST 在链路创建时固定、重连复用。 |
| ACL | MUST 使用收紧的 DACL：只允许运行叶子的账户/SYSTEM/Administrators 与父级实际使用的账户（或父级计算机账户）；MUST NOT 授予 `Everyone` / `ANONYMOUS` 完全控制。 |
| 对端 | 父级 MUST 使用当前登录令牌拨管道；v1 MUST NOT 把明文口令写入任务内容或落盘。显式凭据属于后续 `lateral-exec` 能力。 |
| 平台 | 仅 Windows。父级与叶子都必须是 Windows；Linux 叶子/父级 MUST NOT 声明 `lateral_smb_v1`。 |

### 4.2 TCP

| 项 | 要求 |
|---|---|
| 方向 | `bind`（叶子监听）与 `reverse`（叶子拨父级监听）都必需。 |
| 绑定地址 | 叶子 `bind` 默认绑 `0.0.0.0:<port>` 或实现者配置的接口；SHOULD 只绑可达父级的那个接口。父级 `reverse` 默认绑 `0.0.0.0:<port>`；SHOULD 限制来源。 |
| 端口 | 1–65535；由监听器节点在允许区间内分配并记录；MUST NOT 复用已分配端口。 |
| 重连 | 监听端 MUST 在叶子断开后继续接受同一 `link_id` 的重连；MUST 限制并发连接数（建议 4），超出立即关闭。 |
| 平台 | 跨平台；Windows / Linux 都可声明 `lateral_tcp_v1`。 |

### 4.3 地址形状与校验

| 字段 | 允许形状 | 校验 |
|---|---|---|
| `link_id` | 32 位小写十六进制（16 字节） | 长度/字符集；节点内唯一 |
| `pipe_name` | `[A-Za-z0-9._-]{1,64}` | 不含 `\`、`/`、`..`、`|`、控制字符 |
| `target_host` | IPv4 / IPv6 / DNS 名 | 长度 ≤ 255；不含 `|`、空白、控制字符 |
| `parent_addr`（bind+smb） | `\\<target_host>\pipe\<name>` | 前缀与名称校验 |
| `parent_addr`（reverse+smb） | `\\.\pipe\<name>` | 本机管道路径 |
| `parent_addr`（tcp） | `<host>:<port>` 或 `:<port>` | `net.SplitHostPort` + 端口范围 |
| `leaf_addr`（bind+smb） | `\\.\pipe\<name>` | 同上 |
| `leaf_addr`（reverse+smb） | `\\<parent_host>\pipe\<name>` | 同上 |
| `leaf_addr`（tcp bind） | `:<port>` / `<iface>:<port>` | 同上 |
| `leaf_addr`（tcp reverse） | `<parent_host>:<port>` | 同上 |

`parent_addr` / `leaf_addr` MUST NOT 含 `|`；任务内容以 `|` 分段，含 `|` 的地址
MUST 在 master 与 worker 两侧都被拒绝。

---

## 5. 链路协议 `xt-lateral/v1`

链路协议跑在一条**可靠、有序、双向字节流**上；它不依赖底层消息边界。

### 5.1 握手

握手消息格式（大端）：

```
uint16 body_len | body (body_len 字节) | HMAC-SHA256 (32 字节)
```

`body`（下表为 HELLO；HELLO_ACK 的 body 见下方说明）：

| 偏移 | 长度 | 字段 |
|---|---|---|
| 0 | 1 | version = 1 |
| 1 | 1 | type：1=HELLO，2=HELLO_ACK |
| 2 | 1 | flags = 0（保留） |
| 3 | 1 | beacon_id_len |
| 4 | N | beacon_id（ASCII，≤64） |
| 4+N | 16 | link_id 原始字节 |
| 20+N | 32 | nonce（crypto/rand） |
| 52+N | 8 | timestamp（Unix 秒，大端） |
| 60+N | 2 | caps_len |
| 62+N | M | caps（ASCII，逗号分隔，可为空） |

- `body_len` MUST ≤ 512；超过即协议错误并关闭。
- HELLO 的 HMAC key 是 `link_key`，消息为 `"xtlateral-hello-v1" || body`。
- HELLO_ACK 的 body：`version | type=2 | flags | nonce_s(32) | timestamp(8) | caps_len(2) | caps`；
  HMAC 消息为 `"xtlateral-ack-v1" || nonce_c || ack_body`。
- 双方 MUST 校验：version、HMAC、时间戳与本地时间偏差 ≤ 300 秒、`link_id` 与
  本地预期一致。任一失败 MUST 关闭连接，MUST NOT 发送任何业务字节。
- 叶子 MUST 在 HELLO 中携带稳定 `beacon_id`（与正常上线一致）；监听器节点在
  **首次成功握手**时把 link 绑定到该 `beacon_id`，后续重连 MUST 使用同一个值。
- `caps` 是可选能力协商：`relay`（实现数据面 CONNECT 中转）、`multi_hop`
  （实现 relay stream）、`smb`、`tcp`。未知 token MUST 被忽略；实现 MUST NOT
  因为未知 token 拒绝连接。
- 握手总时限 10 秒；超时关闭。

### 5.2 密钥派生

`link_key` 是 32 字节 per-link PSK，只有叶子与监听器节点持有。派生：

```
salt   = link_id (16 bytes)
prk    = HKDF-Extract(salt, link_key)                  // HMAC-SHA256
k_c2s  = HKDF-Expand(prk, "xt-lateral/v1 c2s" || nonce_c || nonce_s, 32)
k_s2c  = HKDF-Expand(prk, "xt-lateral/v1 s2c" || nonce_c || nonce_s, 32)
```

- `nonce_c` 是叶子（发起方）的 32 字节随机数，`nonce_s` 是监听器节点的 32 字节随机数。
- 两个方向的密钥 MUST 不同；MUST NOT 复用 `link_key` 直接加密。
- 监听器节点 MUST 在链路记录里保存 `link_id` 与状态，但 MUST NOT 落盘 `link_key`
  明文；允许从节点本地秘密派生（见 §8.3）或加密存储。

### 5.3 帧

握手完成后，所有字节都是帧：

```
magic "XTLF"(4) | version(1)=1 | type(1) | flags(2) | stream_id(4) | seq(8) | len(4) | ciphertext(len)
```

- 头部 24 字节；`len` 是密文长度，MUST ≤ 65552（64 KiB 明文 + 16 字节 tag）。
- `AAD` = 头部 24 字节；`nonce` = 4 字节方向（`0x00000001` 叶子→节点，
  `0x00000002` 节点→叶子）|| 8 字节 `seq`（大端）。
- 加密：AES-256-GCM；每个方向 `seq` 从 1 开始严格递增。接收方 MUST 拒绝
  `seq <= 已接收最大值` 的帧；可靠流上出现跳号也 MUST 视为协议错误。
- `flags`：bit0 = `FIN`（发送方不再在该 stream 上发数据）；其余保留，MUST 为 0。
- 未知 `type` MUST 关闭链路（协议错误），MUST NOT 静默丢弃。

| type | 名称 | 方向 | 语义 |
|---|---|---|---|
| 0x10 | `DATA` | 双向 | stream 字节 |
| 0x11 | `OPEN` | 双向 | 打开 stream：`purpose(1) | target_len(2) | target` |
| 0x12 | `OPEN_OK` | 双向 | 打开成功：`code(2) | msg` |
| 0x13 | `OPEN_ERR` | 双向 | 打开失败：`code(2) | msg` |
| 0x14 | `WINDOW` | 双向 | 流控额度：`increment(4)` |
| 0x15 | `PING` | 双向 | 保活，body 8 字节任意 |
| 0x16 | `PONG` | 双向 | 回显 PING body |
| 0x17 | `GOAWAY` | 双向 | 不再接受新 stream：`code(2) | reason` |
| 0x18 | `CLOSE` | 双向 | 中止 stream：`code(2) | reason` |
| 0x19 | `LINK_CLOSE` | 双向 | 关闭链路：`code(2) | reason`；用于撤销/过期/父级消失 |

`OPEN.purpose`：

| 值 | 名称 | target | 语义 |
|---|---|---|---|
| 1 | `control` | 空 | 新开一条控制面连接（同一叶子、同一链路） |
| 2 | `connect` | `host:port` | 请监听器节点拨目标并双向转发（可选能力 `relay`） |
| 3 | `relay` | 16 字节 `link_id` | 把本 stream 作为下一层链路的中继（可选能力 `multi_hop`） |

- stream 0 在握手成功后隐式打开，是第一条控制面连接；双方都可发 `DATA`。
- 后续 stream id：发起方（叶子）用奇数 1,3,5…；监听器节点用偶数 2,4,6…。
  MUST NOT 复用已关闭的 stream id；MUST 限制并发 stream 数（建议 32）。
- `FIN` 表示半关闭；对端可以继续回数据。双方都发 `FIN` 或任一方 `CLOSE` 后释放。
- `CLOSE` 是中止（RST），未读数据丢弃。

### 5.4 流控

- 每个 stream 初始接收窗口 256 KiB；`DATA` 消耗窗口，接收方消费后 MUST 发
  `WINDOW` 归还额度。
- 发送方 MUST NOT 让在途未确认字节超过窗口；窗口为 0 时 MUST 等待 `WINDOW`。
- 每条链路 MUST 有总缓冲上限（建议 1 MiB）；超过上限 MUST 发 `LINK_CLOSE`
  code=7 并关闭，MUST NOT 无界增长内存。
- `WINDOW.increment` MUST > 0；累计不得超过 2^31-1。

### 5.5 保活、超时与重连

- 任一方在 30 秒内没有发送任何帧时 SHOULD 发 `PING`；收到 `PING` MUST 立即回
  `PONG`。90 秒没有任何帧（含 PONG）MUST 关闭链路。
- 叶子在传输断开后 MUST 以 1s、2s、4s…最多 60s 的指数退避 + ±20% 抖动重连，
  直到收到 `LINK_CLOSE` 的不可重试原因（见 §5.6）。
- 监听器节点在链路断开后 MUST 保留主机记录与链路记录，把链路状态置 `offline`；
  叶子重连并重新握手后 MUST 恢复为同一主机（`beacon_id` 相同）与同一链路。
- 监听器节点 MUST 拒绝同一 `link_id` 上出现的第二个不同 `beacon_id`；也 MUST
  拒绝同一 `beacon_id` 同时通过直连与链路两条路径上线（先到者胜，后者失败并审计）。
- 直连回落：v1 内置叶子 MUST NOT 回落直连；实现者如需回落，MUST 由配置显式开启
  并在 `caps` 声明 `fallback_direct`，master 默认不启用。

### 5.6 关闭原因

| code | 名称 | 叶子是否重连 |
|---|---|---|
| 1 | `protocol_error` | 否（记录后退出或休眠） |
| 2 | `auth_failed` | 否 |
| 3 | `revoked` | 否，停止 |
| 4 | `expired` | 否，停止 |
| 5 | `parent_gone` | 否，停止（可休眠等待运维重新投递） |
| 6 | `too_many_streams` | 是（退避） |
| 7 | `flow_control` | 是（退避） |
| 8 | `target_denied` | 否（该 stream 关闭；链路可继续） |
| 9 | `target_unreachable` | 否（该 stream 关闭；链路可继续） |
| 10 | `timeout` | 是（退避） |
| 11 | `internal` | 是（退避） |

`LINK_CLOSE` 的 code 3/4/5 是**不可重试**：叶子收到后 MUST 停止重连，SHOULD
在本地记录原因后退出（或按实现策略休眠）。`GOAWAY` 只表示不再开新 stream，
已有 stream 可继续，最长 30 秒后关闭。

**撤销是尽力而为**：若链路已经断开且中继已停止，叶子收不到 `LINK_CLOSE`，
会按 §5.5 继续退避重试；操作员应尽量在链路在线时撤销，或直接终止叶子进程。
节点 MUST NOT 因为「无法通知叶子」而把撤销当成失败——链路记录仍然置 closed，
后续同 `link_id` 的握手一律拒绝。

### 5.7 限制

| 项 | v1 要求 |
|---|---|
| 单帧明文 | ≤ 64 KiB |
| 握手 body | ≤ 512 字节 |
| 单链路并发 stream | ≤ 32（建议值；实现可更小，但 MUST 在 `caps`/文档声明） |
| 单 stream 窗口 | 256 KiB 初始；实现可调 |
| 单链路缓冲 | ≤ 1 MiB（建议） |
| 单链路同时叶子 | 1（v1） |
| 链路深度 | 默认 ≤ 4；超过 master/worker MUST 拒绝 |

---

## 6. 叶子端行为

### 6.1 启动

1. 读取编译期写入的 `LATERAL` 配置：`link_id`、`link_key`、`transport`、
   `direction`、`address`、重连上限。
2. 按 `direction` 建立传输：
   - `bind` + `smb`：创建命名管道服务器，等待父级连接。
   - `bind` + `tcp`：监听 `address`，等待父级连接。
   - `reverse` + `tcp`：拨 `address`（父级监听地址）。
   - `reverse` + `smb`（可选）：拨父级管道。
3. 在获得的字节流上执行 `xt-lateral/v1` 握手（叶子是发起方）。
4. 握手成功后，把**原控制面客户端**跑在 stream 0 上：内置 HTTP 实现让
   `http.Transport.DialContext` 返回 stream 连接，URL 仍用编译期 `SERVER:PORT`
   与**和直连载荷相同的 scheme**（`http` / `https`），实际不直连。TLS MUST 在
   链路上端到端运行：监听器节点的虚拟监听器用与控制面相同的证书配置终止 TLS，
   叶子按既有证书/pin 校验；MUST NOT 因横向把 `https` 降级为 `http`。链路 AEAD
   与控制面 TLS 同时存在（双层加密）是可接受的，换取横向载荷与直连载荷的控制面
   行为完全一致。上游代理（`profile.transport.proxy`）MUST 强制为 `none`，
   否则 HTTP 客户端会绕过链路 dialer。
5. 控制面客户端需要多条连接时，MUST 通过 `OPEN(control)` 开新 stream，
   MUST NOT 重新握手、MUST NOT 建立第二条链路。

### 6.2 能力上报

叶子 MUST 在上报的 `caps` 中至少包含：

- `lateral_leaf_v1`；
- `lateral_smb_v1`（Windows bind）或 `lateral_tcp_v1`（TCP bind/reverse）；
- 可选：`lateral_relay_v1`（实现 `OPEN(connect)` 数据面中转）、
  `lateral_multi_hop_v1`（实现 `OPEN(relay)` 与父级 0xB6）、
  `lateral_smb_reverse_v1`。

### 6.3 任务与退出

- 叶子收到 `0x001` MUST 结束运行并关闭链路；收到 `0x002` 按既有语义改心跳。
- 链路断开时，叶子 MUST 按 §5.5 退避重连；在重连成功前，控制面任务自然无法
  取走，worker 会把主机判离线（既有 grace 口径）。
- 收到 `LINK_CLOSE` 不可重试原因时 MUST 停止重连；已取走但未回报的任务按既有
  语义在进程退出时丢弃。

### 6.4 数据面（可选）

若叶子声明 `lateral_relay_v1`：

- 文件/插件/终端/代理任务中的数据面地址，叶子 MAY 先尝试短超时直连；直连失败
  或已知不可达时，MUST 通过 `OPEN(connect)` 请监听器节点代拨。
- `OPEN(connect)` 的 target MUST 是任务内容里给出的确切 `host:port`；叶子
  MUST NOT 自行拼接或扫描其它地址。
- 监听器节点拒绝（`OPEN_ERR` code=8）时，叶子 MUST 把该任务回报为失败并附
  可读原因；MUST NOT 改走直连重试到超时。

---

## 7. 父级中继行为（0xB6 / 0xB7）

### 7.1 任务内容

`0xB6`（`LATERAL_LINK`）内容 MUST 为以下两种之一：

```
xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
xtl1|stream|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
```

- `relay_ws_url`：`ws://` 或 `wss://`，由监听器节点按自己的公开地址 + 随机中继
  路径拼出；MUST NOT 含 `|`。
- `relay_key`：64 个十六进制字符（32 字节），per-link；父级 MUST NOT 落盘、MUST NOT
  写日志、MUST NOT 放进任何结果正文。
- `link_id`：32 个十六进制字符（16 字节）。
- `transport`：`smb` / `tcp`。
- `direction`：`bind` / `reverse`。
- `parent_addr`：父级要拨/听的地址（见 §4.3）。
- `connect_timeout` / `retry_interval`：秒；缺省 600 / 5。
- `stream` 形式只用于叶子作为父级（多跳）；父级从自己已有的上行链路开一个
  `OPEN(relay)` stream，把字节写进去，不需要 `relay_key`。

`0xB7`（`LATERAL_UNLINK`）内容 MUST 仅为 `link_id`。

### 7.2 父级流程

1. 解析并校验内容；非法即回报失败，MUST NOT 建立任何连接。
2. 若 `link_id` 已在运行，回报「链路任务已在运行」并返回，MUST NOT 建第二条。
3. `ws`：连 `relay_ws_url`，带 `X-XT-Relay-Key` 与 `X-XT-Edge-Id` 头；
   发送 `hello|xtlateral-relay/v1|<link_id>|<edge_id>`，收到 `ready|<link_id>`
   后才继续。`wss` MUST 校验证书（系统根或编译期 pin），MUST NOT
   `InsecureSkipVerify`；`ws` 只在控制面本身明文且网络受控时使用。握手失败
   401/403/404 或关闭码 4001/4002/4003/4006 MUST 永久退出；
   网络错误/503/4005 MUST 按 `retry_interval` 重试直到 `connect_timeout`。
4. `stream`：在自己上行链路上 `OPEN(relay, link_id)`，等待 `OPEN_OK`。
5. 建立叶子传输：
   - `bind` + `smb`：`CreateFile(\\target\pipe\name)`，使用当前令牌。
   - `bind` + `tcp`：`net.Dial("tcp", parent_addr)`。
   - `reverse` + `tcp`：`net.Listen("tcp", parent_addr)`，接受一条连接。
   - `reverse` + `smb`：创建管道服务器，等待叶子连接。
6. 双向 copy：叶子传输 ⇄ 中继通道。**父级 MUST NOT 解析 `xt-lateral/v1` 帧、
   MUST NOT 做 AEAD、MUST NOT 读取 `link_key`。**
7. 传输断开：若任务未超时且未收到 `0xB7`，按 `retry_interval` 重拨/重听；
   中继通道断开同样重连。收到 4001/4002/4003 永久退出。
8. 收到 `0xB7` 或进程退出：关闭中继与叶子传输，清理本地映射；重复 `0xB7`
   MUST 幂等成功。

### 7.3 能力与降级

- 父级 MUST 在 `caps` 中声明 `lateral_parent_v1`；Windows 父级声明
  `lateral_smb_v1`，所有平台声明 `lateral_tcp_v1`。未声明的父级收到 0xB6
  MUST 回报「不支持该功能」并继续心跳；master MUST NOT 向未声明的主机下发。
- 父级 MUST NOT 把 `relay_key` 或 `parent_addr` 写进任务结果；结果只回报
  「链路中继已启动/已停止/失败原因」。
- 父级进程重启会丢失中继；master 通过 `GetLateralTask` + 再次下发 0xB6 恢复
  （与 0xB5 重新下发同构）。

---

## 8. 监听器节点行为

### 8.1 中继端点

- 监听器节点 MUST 在控制面同一 HTTP(S) 服务上挂载一个**随机路径**的 GET 端点
  （`lateral.route`，形如 `/<随机前缀>/<uuid>`），MUST NOT 占用 `API[]` 的 6 个
  下标，MUST NOT 改变 6 条控制面路由。
- 请求 MUST 带 `X-XT-Relay-Key` 与 `X-XT-Edge-Id`；节点 MUST 以常数时间比较
  `relay_key`，并校验：link 存在、状态允许、`parent_host_id == edge_id`、
  该 link 没有已连接的活跃中继（有则关闭旧连接，4006 superseded）。
- 鉴权失败 MUST 返回与未匹配路由相同的伪装响应（或 404），MUST NOT 暴露
  「路径存在但密钥错误」。
- 升级 WebSocket 后 MUST 清除 HTTP Server 继承的读写 deadline，改用链路层
  PING/PONG 与 90 秒空闲超时；MUST 限制单帧 ≤ 64 KiB、单链路缓冲 ≤ 1 MiB。
- 关闭码：4001 revoked、4002 expired、4003 mismatch、4004 protocol/backpressure、
  4005 shutting_down（可重试）、4006 superseded（同一 link 有更新的中继接管，旧连接永久退出）。

### 8.2 链路会话与虚拟连接

- 节点为每个 link 维护一个链路会话：握手、AEAD、stream 表、窗口、状态机。
- stream 0 与每个 `OPEN(control)` stream MUST 被还原成一个 `net.Conn`，交给
  既有控制面协议 handler；该连接 MUST 实现 Read/Write/Close/SetDeadline
  （deadline 可映射为链路空闲超时）。内置 HTTP 实现用 `http.Serve` +
  `ConnContext` 把 `link_id` 注入请求上下文，`alive` handler 据此写入 host 的
  链路元数据。
- 节点 MUST 在 `alive` 首次成功时把 host 绑定到 link；后续心跳/结果/进程/目录
  回报沿用同一绑定。绑定不一致（同 host 出现在另一 link）MUST 拒绝并审计。
- 虚拟连接的 `RemoteAddr` MUST 可区分（父级出口地址或 `lateral:<link_id>`），
  MUST NOT 让所有叶子共享 `127.0.0.1`；按 IP 的握手限速 MUST 使用该地址，
  或对链路连接单独限速/豁免。
- 节点 MUST 把链路状态变化写入本地 `lateral_link` 表，并让 `HostInfoMsg.lateral`
  反映当前状态；MUST NOT 把 `link_key` / `relay_key` 写进任何表、应答或日志。
- 节点 MUST 在 host 移除、父级移除、链路撤销时级联处理：关闭子链路、把后代
  host 标记为 `orphaned`/离线，MUST NOT 静默删除后代 host 行。

### 8.3 密钥

- `link_key` 与 `relay_key` MUST 是 per-link 256 位密钥，由节点铸造或从节点
  本地秘密派生（`link_id` 取原始 16 字节）：
  ```
  link_key  = HMAC-SHA256(node_secret, "xt-lateral/v1/link-key"  || link_id)
  relay_key = HMAC-SHA256(node_secret, "xt-lateral/v1/relay-key" || link_id)
  ```
- `node_secret` MUST 是节点本地、32 字节、不离开节点的秘密（内置实现复用
  `keys.payload_secret`）。节点 MAY 改为随机生成 + 用节点本地密钥加密落盘。
  无论哪种：父级与 master MUST NOT 拿到 `link_key`；`relay_key` 只给父级与
  master（master 仅内存经手）；叶子 MUST NOT 拿到 `relay_key`。
- 轮换 `node_secret` 会使未撤销的 link 失效；节点 MUST 在文档中声明这一后果。

### 8.4 限制与配置

`config.json` 的 `lateral` 段（additive）：

```json
{
  "enabled": true,
  "route": "/<随机前缀>/<uuid>",
  "max_links": 64,
  "max_depth": 4,
  "max_streams": 32,
  "pending_ttl_seconds": 3600,
  "offline_ttl_seconds": 86400,
  "relay": {
    "enabled": false,
    "allow": ["10.0.0.0/8:27003"],
    "max_streams": 16,
    "max_bytes_per_stream": 1073741824
  }
}
```

- `route` 首启生成并落盘；后续启动 MUST 复用；变更会使未撤销链路的中继地址失效。
- `relay.allow` 是 `CIDR:port` 或 `host:port` 白名单；为空表示**拒绝全部**。
  IPv6 目标用 `[addr]:port`，IPv6 CIDR 用 `[cidr]:port`。
- 超过 `max_links` / `max_depth` / `max_streams` MUST 以业务失败拒绝，MUST NOT
  驱逐已有链路。
- `pending_ttl_seconds` 到期未上线的 link MUST 置 `expired`；`offline_ttl_seconds`
  到期仍无心跳的 active link MAY 置 `expired`（默认只标 offline，不自动删）。

---

## 9. master 编排契约

### 9.1 RPC（ListenerWorkerService 可选方法）

| 方法 | 语义 |
|---|---|
| `CreateLateralLink` | 校验父级/参数 → 接收 `link_id` 并派生密钥 → 编译叶子载荷 → 经 `push_grants` 推文件节点 → 落 link（pending）→ 返回产物元数据与地址。请求 MUST 携带所选文件节点的 `fileworker`/`file_rpc_addr`/`file_meta_json`（与 `GeneratePayload` 同构）与 `push_grants`。 |
| `RevokeLateralLink` | 关闭中继与链路会话；link 置 closed；幂等。`purge=true` 且已 closed/expired 时删除记录；对 active/pending 拒绝 purge。 |
| `ListLateralLinks` | 按父级/状态列举；MUST NOT 返回任何密钥。 |
| `GetLateralTask` | 对 pending/offline 的 link 返回 0xB6 内容（含 relay_key）；对已连接/closed/expired 返回业务失败。 |

未实现时 MUST 回 `UNIMPLEMENTED`；master 用 `CallListenerOptional` 调用，
MUST NOT 把 `UNIMPLEMENTED` 写成节点离线原因。

### 9.2 控制台 API

| 路由 | 权限 | 说明 |
|---|---|---|
| `POST /api/v1/c2/lateral/list` | `host:view` | 聚合各 listener 节点的 link；可按父级/状态过滤 |
| `POST /api/v1/c2/lateral/create` | `host:danger` | 创建 link + 编译叶子载荷（需节点 `lateral_v1` + `builder_v1`） |
| `POST /api/v1/c2/lateral/start` | `host:danger` | 取 `GetLateralTask` 内容并下发 0xB6；首次启动与重新下发共用 |
| `POST /api/v1/c2/lateral/close` | `host:danger` | `RevokeLateralLink` + 尽力下发 0xB7 |
| `POST /api/v1/c2/lateral/remove` | `host:danger` | 仅删除 closed/expired 记录（`RevokeLateralLink` + `purge=true`） |

- 浏览器响应 MUST NOT 含 `relay_key` / 0xB6 正文 / `link_key`。
- 创建接口 MUST 先校验：父级在线、父级 caps、worker feature、transport 与平台、
  地址形状、深度限制、`max_links`、所选文件节点在线、`technique` 为 `manual`。
- 叶子载荷 MUST 由**父级所属的 listener worker**编译（内嵌该节点的 RSA 公钥、
  beacon salt、link_key）；master MUST NOT 自行编译或跨节点拼装。
- 权限是**两段式**：创建/启动/断开要 `host:danger`；下载叶子载荷走既有文件管理
  权限（`trojan` 桶 PULL 要 `implant:danger`）。创建权限不隐含下载权限，UI 必须
  按实际权限展示入口。

### 9.3 host 元数据

`HostInfoMsg` 新增 `LateralInfo lateral`（字段 20，additive）：

| 字段 | 说明 |
|---|---|
| `link_id` | 链路标识；直连主机为空 |
| `parent_host_id` | 父级 host id；直连为空 |
| `root_host_id` | 树根（出口后门）host id |
| `depth` | 根为 0，直接子级为 1 |
| `transport` / `direction` | `smb`/`tcp`、`bind`/`reverse` |
| `parent_addr` | 父级侧地址（展示用，不含密钥） |
| `state` | `pending`/`active`/`offline`/`closed`/`expired`/`orphaned` |

master MUST 在主机列表/详情展示 `lateral`；MUST 对 `lateral.parent_host_id != ""`
的主机显示「内网」标识；MUST 只对声明 `lateral_parent_v1` 且在线的主机显示
「创建链路」入口。

### 9.4 审计与脱敏

- 审计动作：`lateral_create`、`lateral_start`、`lateral_close`、`lateral_remove`；
  记录操作人、link_id、父级/目标、transport/direction；MUST NOT 记录任何密钥。
- 任务类型 `0xB6` 的 `relay_key` 段、`0xB7` 的 link_id（非密钥）按
  `pkg/taskredact` 规则处理：`0xB6` 第 4 段（ws 形式）MUST 掩码为 `***`；
  节点落库与 master 展示共用同一张规则表。
- 叶子载荷（含 `link_key`）按后门产物管理：仅 `implant:danger` 可拉取；
  文件库列表 MUST NOT 回显载荷内嵌密钥。

### 9.5 MCP

| 工具 | 风险档 | 说明 |
|---|---|---|
| `host.lateral.list` | safe | 列举链路 |
| `host.lateral.create` | dangerous | 创建链路 + 生成载荷；走审批 |
| `host.lateral.start` | normal | 下发 0xB6 |
| `host.lateral.close` | normal | 撤销链路 |
| `host.lateral.remove` | dangerous | 删除 closed/expired 记录（purge） |

工具参数与返回 MUST 不含密钥；`create` 的产物只回 object key / sha256。

---

## 10. SDK 契约

### 10.1 监听器 SDK

- 新增可选接口：

  ```go
  type LateralProvider interface {
      CreateLateralLink(ctx context.Context, req *pb.CreateLateralLinkReq) (*pb.CreateLateralLinkRsp, error)
      RevokeLateralLink(ctx context.Context, req *pb.LateralLinkReq) (*pb.Ack, error)
      ListLateralLinks(ctx context.Context, req *pb.ListLateralLinksReq) (*pb.LateralLinkList, error)
      GetLateralTask(ctx context.Context, req *pb.LateralLinkReq) (*pb.LateralTaskRsp, error)
  }
  ```

- 实现它 MUST 在 `Options.Features` 声明 `workersdk.FeatureLateralV1`（`lateral_v1`）；
  声明与实现不一致时 SDK MUST 拒绝启动。
- 未实现时 4 个方法 MUST 回 `UNIMPLEMENTED`；master 的既有可选能力降级路径不变。
- 实现 `lateral_v1` 的节点 MUST 同时实现 `Builder`（叶子载荷由本节点编译）；
  SDK 启动期 SHOULD 校验 `lateral_v1 ⇒ builder_v1`。

### 10.2 链路实现包

`SDK` 新增 `sdk/lateral`（独立于 listenerworker 的协议实现）：

- `Config`：`LinkID`、`LinkKey`、`Transport`、`Direction`、`Address`、超时/重连参数。
- `Dial(ctx, cfg) (*Link, error)`：建立传输 + 握手，返回可 `OpenStream` 的链路。
- `Link.OpenStream(purpose) (net.Conn, error)`：开控制面/数据面 stream。
- `Link.Close()`、`Link.State()`。
- 传输接口 `Transport`，内置 `tcp`；`smb` 由 Windows 构建标签的实现者提供
  （SDK MUST NOT 因 Windows 依赖破坏 Linux 构建）。
- `task` 子包：`0xB6` / `0xB7` 内容的编解码与校验，仅供测试、诊断与工具使用，
  MUST NOT 进入「worker 原样转发」路径。
- `sdk/lateral` MUST NOT 包含主机台账、任务队列、master RPC 或任何编排逻辑。

### 10.3 规范与合规

- 新增 `sdk/spec/lateral-movement.md`（本文件正文），更新 `sdk/spec/README.md`
  阅读顺序、`sdk/spec/rpc/listenerworker.md` 方法表、`sdk/spec/rpc-manifest.json`
  （`cd sdk && make spec`）、`sdk/CHANGELOG.md`。
- `sdk/conformance` MUST 把 4 个方法列为可选方法并校验其存在性/降级。
- `sdk/cmd/workercheck` SHOULD 对声明 `lateral_v1` 的节点调用
  `ListLateralLinks`（空列表也算通过）；方法缺失判不合规。
- `sdk/docs/rpc-spec.md`（主仓规范副本）同步新增章节。

---

## 11. 安全模型

| 资产 | 持有者 | 保护 |
|---|---|---|
| `link_key` | 叶子、监听器节点 | 内嵌于叶子载荷；payload 本身按后门产物保护；监听器节点侧不落明文 |
| `relay_key` | 父级（任务内容内）、监听器节点、master（仅内存经手） | 只在 0xB6 内容中出现；节点落库/展示掩码；不写日志/结果 |
| `node_secret` | 监听器节点 | 本地配置 0600；不离开节点 |
| 叶子会话密钥 | 叶子、监听器节点 | 既有控制面 RSA/GCM 机制，链路透明承载 |
| 主机/任务数据 | 监听器节点 | 既有队列与落库；链路只传字节 |

**威胁与对策**

- **父级被拿下**：只暴露密文与 `relay_key`；`relay_key` 可重放连接中继，但节点
  校验 `edge_id` 且链路已被占时替换旧连接并审计；叶子数据仍不可解密。
- **叶子载荷被样本分析**：可获得 `link_key`，等价于获得该叶子执行权；按后门产物
  权限管理，最小化分发。
- **中继端点被扫描**：随机路径；无 key 返回伪装页；错误 key 与不存在路径同形。
- **中继凭据被嗅探**：`relay_key` 是 bearer 凭据；明文 `ws` 下嗅探者可连接中继
  注入/DoS（不能解密链路）。SHOULD 使用 `wss`；明文 `ws` 只用于受控网络，
  与 0xB5 控制 WS 的安全边界相同。
- **SSRF（数据面中转）**：默认关闭；`relay.allow` 白名单；仅允许任务内容给出的
  确切目标；单 stream 字节上限；不提供任意目标 CONNECT API。
- **重放/篡改**：AEAD + 严格递增 seq + 握手 nonce/timestamp；失败关闭。
- **降级**：版本不符/未知帧/能力未声明一律拒绝；不回落明文、不回落直连。

**传输边界说明**：`relay_key` 随 `GetLateralTask` 应答与 `SendCommand` 请求经过
master→worker 的明文 gRPC（与 0xB5 的转发 key 同一边界），链路建立的 `link_key`
则从不经过 master。部署 MUST 把 gRPC 管理端口限制在受信网络（内网/VPN/SSH 隧道）；
若管理网络不可信，应先升级到受保护的传输，而不是在应用层再叠共享密钥。

---

## 12. 兼容与版本

- `xt-lateral/v1` 是链路协议版本；`lateral_v1` 是节点能力特征。两者同时存在：
  节点声明 `lateral_v1` 且 `meta_json.extra.lateral.protocol = "xt-lateral/v1"`。
- 新增可选帧类型/能力 token 可在 v1 内做**协商**（`caps`）：只有双方都声明对应
  能力时才可发送新帧类型；否则 MUST NOT 发送。改变握手、帧头、密钥派生或关闭
  语义必须升 `xt-lateral/v2`。
- 旧 master 不认识新 RPC/字段：additive，忽略即可；旧 worker 回 `UNIMPLEMENTED`，
  master 显示「节点未升级」且不写离线原因。
- 旧后门收到 `0xB6`/`0xB7`：回报「不支持该功能」并继续心跳；master 只在父级
  `caps` 含 `lateral_parent_v1` 时下发。
- 控制面 6 条路由、数据面 7 条路由、任务结果 `(host_id, token)` 匹配、
  `0xA1`–`0xB5` 内容格式全部不变；链路中继端点是 worker 的独立 HTTP 端点。
- `lateral` 配置段是 additive；旧配置加载时补默认值并落盘，旧二进制回滚时忽略
  未知字段。

---

## 13. 一致性检查清单（workercheck / 评审）

- [ ] `GetStatus.meta_json.features` 含 `lateral_v1`，且 `extra.lateral.protocol`
      为 `xt-lateral/v1`。
- [ ] `CreateLateralLink` 对非法 transport/direction/address/平台返回 `ok=false`。
- [ ] `GetLateralTask` 在 link 已连接/closed 时返回业务失败，不泄露内容。
- [ ] `ListLateralLinks` 不含 `link_key`/`relay_key`。
- [ ] 中继端点无 key/错 key 返回伪装响应；正确 key 但 `edge_id` 不符被拒。
- [ ] 叶子载荷包含 `link_id`/`link_key`，且控制面 scheme 与直连一致（`http`/`https`，未降级明文）、直连回落关闭。
- [ ] 父级 0xB6 只做字节泵，结果不含 key/地址以外的敏感材料。
- [ ] host 的 `lateral` 字段在重连后保持不变；父级移除后后代变 `orphaned`。
- [ ] `0xB6` 落库/展示的 `relay_key` 为 `***`。
- [ ] 数据面中转默认拒绝；白名单外目标返回 `OPEN_ERR` code=8。
- [ ] `openspec validate --all`、`cd sdk && make check` 通过。
