---
id: proxy-tunnel
type: pack
title: 代理隧道、模式矩阵与客户端凭据
---

# 功能包：代理隧道与客户端凭据（0xB5 / 模式矩阵 / 互联通道 / 端口探测）

## 适用项目

`worker-proxy`（节点侧）或 `beacon`（0xB5 客户端侧）。只实现与你项目匹配的一侧。

## 它解决什么

端口转发的数据面与控制面：后门（0xB5）与控制 WS 建立隧道，代理节点在操作员指定端口 accept 外部连接，通知后门为每个连接开数据 WS，字节流经隧道转发。**转发字节流不经 master。**

本包同时覆盖重构后的完整能力矩阵：

- **监听模式**：`mode=port`（固定目标，裸 TCP）/ `mode=socks5`（RFC 1928 CONNECT 动态目标）；
- **出口**：`exit_mode=beacon`（后门拨）/ `worker`（代理节点本机拨）/ `upstream`（经互联通道走上游 SOCKS5 出口）；
- **传输**：`relay_transport=direct`（后门直拨）/ `lateral`（经横向链路 `OPEN(connect)` 承载控制与数据 WS）；
- **可选方法**：`GetClientKey` / `ProbePort` / `ProbeForwardTarget` / 互联通道三方法；
- **外部客户端凭据**：转发端口对公网开放，客户端必须先换票（或 SOCKS5 用户名口令）才能使用。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| RPC 语义（模式矩阵、幂等、密钥不泄漏） | `spec/rpc/proxyworker.md` |
| 数据面协议、客户端凭据、换票 | `docs/rpc-spec.md` §5.5 |
| 密文格式（v3 协商，AAD=`vb3|<方向>|<stream_token>`） | `spec/data-plane-cipher.md` |
| beacon 侧义务 | `spec/beacon-development.md` §8 |
| SDK | `proxyworker.Service` / `ClientKeyProvider` / `PortProber` / `ForwardTargetProber` / `UpstreamLinkProvider`；beacon 侧 `beaconsdk.ParseForward` / `ParseForwardOpen` |
| 门控 | 节点 features：`proxy_stream_key_v1`（必需）+ `socks5_v1`/`upstream_v1`/`port_probe_v1`；主机 caps：`proxy_stream_key_v1` + `proxy_socks_v1`/`proxy_relay_v1` |

## 0. 模式矩阵（`mode` × `exit_mode` × `relay_transport`）

| `mode` | `exit_mode` | `relay_transport` | 行为 |
|---|---|---|---|
| `port` | `beacon` | `direct` | 存量语义：后门直拨代理节点，固定目标 |
| `port` | `beacon` | `lateral` | 同上，但控制/数据 WS 经横向链路 `OPEN(connect)` 承载（主机须为内网叶子） |
| `port` / `socks5` | `worker` | `direct` | 代理节点本机拨目标（不依赖后门，无 0xB5 可下发） |
| `port` / `socks5` | `upstream` | `direct` | 节点经上游互联通道的 SOCKS5 出口拨目标（不依赖后门） |
| `socks5` | `beacon` | `direct` / `lateral` | SOCKS5 监听口；每个 CONNECT 的目标经 `open` 控制帧下发给后门 |

约束：

- `relay_transport=lateral` 只允许与 `exit_mode=beacon` 组合；主机必须是内网叶子且 caps 含 `proxy_relay_v1`。
- `mode=socks5` 时 `0xB5`/`GetForwardTask` 的目标段固定为 `-`；真实目标由 `open` 帧第 4 段下发。
- 非法取值或非法组合 MUST 返回 `ok=false` + 可读原因（业务失败，不是 gRPC 错误码）。

## 1. 节点侧（proxy）

### 1.1 创建与重新下发（控制面）

- `CreateForward` 幂等（同 `forward_id` 同参数返回既有记录、同一把 `access_key` 与 `client_key`）；绑定 `port_min`–`port_max` 内未被占用的端口；校验模式矩阵。
- `GetForwardTask` 只对 **active、`exit_mode=beacon`、控制隧道未连接** 的转发返回**六段**内容：`控制WS地址|16位key|目标地址或 -|转发ID|模式|传输方式`。`exit_mode=worker/upstream` 返回可读的「该转发不依赖后门，无需重新下发」。
- 记录持久化，进程重启后重新绑定 active 转发；单条绑定失败置 `bind_error` 并退避重试。
- 关闭/删除必须让转发 key 与客户端凭据立即失效；控制连接收到关闭码 4001。

### 1.2 控制/数据 WS

- 控制 WS 端点：`ws://<public_addr><route_path>`；后门首帧 `hello|proxyv1[|<密文版本>]`，节点回 `ready|<forward_id>|<listen_port>[|<节点密文版本>]`；鉴权失败 HTTP 401，bind_error 503。
- 每 accept 一个外部连接，节点发 `open` 控制帧：
  - `mode=port`：`open|<stream_token>|<stream_key>`；协商 v3 时第 4 段为密文版本；
  - `mode=socks5`：`open|<stream_token>|<stream_key>|<target>`；协商 v3 时第 5 段为密文版本。
  - 后门拨号失败回 `error|<stream_token>|<reason>`；节点只更新 `last_error`，不改转发状态。
- `stream_token` 32 位、单次使用、10 秒 TTL、绑定控制连接代次；`stream_key` 32 位 hex（16 字节），节点按 stream 铸发。
- 数据 WS：客户端帧以 stream_key 加密；v1/v2 为 AES-128-CBC-PKCS7 hex 文本帧；双方声明 v3 时用 AEAD（AAD `vb3|req|rsp|<stream_token>`），声明后拒绝弱格式。
- 半关闭：任一方向 EOF 发 `vbfwd1:fin` 文本帧。
- 关闭码：4001 手动关闭 / 4002 被新连接取代 / 4003 协议错误 / 1001 节点停机。控制断开后保持监听并 **5 秒重试同一 key**；`4001/4002/4003` 或握手 401 **永久退出**（转发已撤销/key 已换）。

### 1.3 监听口与认证

- **`mode=port`**：裸 TCP 透明转发，只把连接转到 `target`；不识别 SOCKS5 报文。
- **`mode=socks5`**：RFC 1928 CONNECT（只支持 `0x01`；`BIND`/`UDP ASSOCIATE` 回 `0x07`），认证支持：
  - RFC 1929 用户名/口令：用户名 = 转发 ID，口令 = `client_key`；
  - 或「已持源 IP 票据」的无认证方式。
- **授权校验必须在发送 `open` 之前完成**：未授权连接不得触发后门向目标拨号。

### 1.4 外部客户端凭据与换票

- `CreateForward` 时节点自行铸发 **128 位随机** `client_key`（与 16 位转发 key 完全分离，加密落库，密钥来自节点本地 `local_key`）。
- `client_key` 只在 `CreateForward` 应答与 `GetClientKey` 应答里出现；转发列表与任何其它接口都不返回。
- 换票端点：`<route_path>/auth?forward_id=<id>`，请求头 `X-VB-Fwd-Key: <client_key>`；返回绑定**来源 IP** 的短期票据（TTL 60 秒、单次使用、内存态）。
- 凭据错误与转发不存在返回**同一个 401**（不区分二者）；票据只能用于同源 IP。
- 存量转发（没有客户端凭据）按未授权处理，**不回落无鉴权**；`GetClientKey` 对它返回可读失败，提示重新创建转发。

### 1.5 端口探测（`ProbePort`，可选）

- `port=0`：在 `port_min–port_max` 内试绑探测并推荐一个空闲端口（跳过节点自身端口与已占用端口）。
- `port>0`：校验该端口是否可用；越界/节点保留/已被转发占用/试绑失败都返回 `ok=true + available=false + reason`。
- 「端口不可用」不是失败；只有参数非法/区间配置错误才 `ok=false`。探测不得长期占用端口。

### 1.6 经转发探测目标（`ProbeForwardTarget`，可选）

- 只对 **active** 转发生效：
  - `mode=socks5`：以 SOCKS5 客户端身份连本机监听口（用户名=转发 ID、口令=`client_key`），CONNECT 到 `target`；
  - `mode=port`：`target` MUST 等于该转发自己的固定目标；节点为自身回连地址签发票据、连本机监听口，以数据通道配对成功（`exit_mode=beacon`）或节点/上游拨号成功（`worker`/`upstream`）为可达。
- 返回 `rtt_ms`；失败用 `ok=false` + 可读原因；探测 MUST NOT 改变转发记录与状态，自签票据只被探测连接消费。

### 1.7 互联通道（`CreateUpstreamLink` / `ListUpstreamLinks` / `RemoveUpstreamLink`，可选）

- `link_id` 由 master 生成并作为幂等键：同 ID 同参数返回既有记录，同 ID 不同参数 `ok=false`。
- `peer_addr` 是上游代理节点 SOCKS5 出口地址；`peer_forward_id` 是上游 `mode=socks5`、`exit_mode=worker` 转发 ID；`username=peer_forward_id`、`password=上游 client_key`。
- `password` MUST 用节点本地秘密加密落库（内置实现为 `keys.local_key`；第三方用等价本地密钥且 MUST NOT 轮换）、MUST NOT 回显；日志/审计/错误/列表都不出现。
- 创建后 MUST 以 `peer_addr` 为目标做一次 SOCKS5 握手 + CONNECT 验证；失败 `ok=false`（master 据此回滚上游转发与本记录）。
- `ListUpstreamLinks` 只返回元数据与运行状态，**不含 password**；`RemoveUpstreamLink` 删除记录并关闭该通道上的全部上游连接，被 active 转发引用时 `ok=false`。
- master 先建上游转发、再建互联通道；本方法只负责「保存 + 验证」，节点不跨节点操作。

## 2. 被控端侧（beacon，0xB5）

1. **解析六段（兼容旧四段）**：`控制WS地址|16位转发key|目标地址或 -|转发ID|模式(port|socks5)|传输(direct|lateral)`（`beaconsdk.ParseForward`）。缺省 `mode=port`、`transport=direct`；未知取值报错。
2. 出站连接控制 WS，首帧 `hello|proxyv1`；服务端回 `ready|<forward_id>|<listen_port>[|<密文版本>]`；两端都声明 v3 后该连接才用 v3。
3. 收到 `open` 控制帧（`beaconsdk.ParseForwardOpen`）：
   - `mode=port`：`open|<stream_token>|<stream_key>`（v3 时第 4 段版本）；
   - `mode=socks5`：`open|<stream_token>|<stream_key>|<target>`（v3 时第 5 段版本）；**先拨第 4 段动态目标**（空则回落 0xB5 第 3 段固定目标），再开数据 WS。
4. 数据帧按 stream_key 加解密；v3 用 AAD `vb3|req|rsp|<stream_token>`；声明 v3 后拒收弱格式。
5. 任一方向 EOF 发 `vbfwd1:fin`；控制断开保持监听并 5 秒重试同一 key；`4001/4002/4003` 或握手 401 永久退出。
6. 0xB5 是长驻任务：受理即回执一条结果，后续成败经任务通道补充；结果不回显 key/stream_key/目标以外的敏感材料。
7. 声明 caps：`proxy_stream_key_v1`（必需）；`mode=socks5` 需 `proxy_socks_v1`；`transport=lateral` 需 `proxy_relay_v1`。缺任一对应 caps，master 不会下发该组合。
8. `transport=lateral`：后门必须是编译期带横向链路配置的内网叶子；控制 WS 与每条数据 WS 都用 `link.OpenStream(PurposeConnect, 代理节点host:port)` 的字节流承载（`wss` 直接回报不支持）。直连后门收到 lateral 任务回报「不支持该功能」并继续运行；目标还须命中监听器 `lateral.relay.allow` 白名单。

## 验收

节点侧：

- [ ] `workercheck -kind proxy` 通过；`features` 含 `proxy_stream_key_v1` 及所实现能力的特征；
- [ ] `CreateForward` 幂等、key 16 位随机、模式矩阵校验生效；列表不含 `access_key`/`control_ws_addr`/`client_key`；
- [ ] `GetForwardTask` 六段内容正确，只对 active、`exit_mode=beacon`、未连接开放；`worker/upstream` 返回「无需重新下发」；
- [ ] 控制 WS 握手、`open`/数据 WS、半关闭、重试与永久退出码正确；port 与 socks5 两种监听口各打通一次；
- [ ] 无票据/错 IP/过期票据的外部连接被拒，且不触发后门拨号；SOCKS5 未认证不触发 `open`；
- [ ] `ProbePort` 推荐不占坑、检查返回可读原因；`ProbeForwardTarget` 对 port/socks5 均可用且不改状态；
- [ ] 互联通道 password 加密落库、创建即握手验证、列表/日志无凭据；被引用时删除返回 `ok=false`；
- [ ] `relay_transport=lateral` 只在内网叶子 + `proxy_relay_v1` 时可用。

beacon 侧：

- [ ] 0xB5 六段解析正确（四段兼容）；控制 WS + 数据 WS 打通；`hello|proxyv1` 与 `ready` 交互正确；
- [ ] `mode=socks5` 的 `open` 帧第 4 段动态目标拨号正确；`mode=port` 不多解析目标段；
- [ ] `transport=lateral` 经 `OPEN(connect)` 承载控制/数据 WS（内网叶子）；
- [ ] caps 含 `proxy_stream_key_v1` / `proxy_socks_v1` / `proxy_relay_v1`；key/stream_key 不回显、不日志；
- [ ] 断线重连与永久退出的判定正确。

## 常见错误

- `ListForwards` 回显 `access_key` / `control_ws_addr` / `client_key`。
- 转发端口不校验票据（开放中继），或把验证放在发 `open` 之后、先触发后门拨号。
- 票据不绑定来源 IP / 可重复使用 / TTL 过长；存量转发回落无鉴权。
- `mode=port` 监听口把 SOCKS5 报文当业务数据转发；`mode=socks5` 监听口允许任意目标而未经认证。
- `GetForwardTask` 仍只拼四段，或对 `exit_mode=worker/upstream` 也返回 0xB5 内容。
- 未声明 `socks5_v1`/`upstream_v1` 却实现对应能力（master 看不到入口，节点白做）。
- 互联通道明文保存/回显 password，或跳过创建时的握手验证。
- v3 声明后仍接受弱格式；或把 v1/v2 密文按长度判别。
- 节点 `access_key` 被当作转发 key 使用。
- 控制断开后不重试同一 key，或收到 4001 后继续重连（应永久退出）。
