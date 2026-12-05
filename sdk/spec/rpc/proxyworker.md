# ProxyWorkerService（代理节点）

代理节点统一管理多条代理转发：操作员指定（或由节点推荐）监听端口，节点绑定监听端口并按转发铸发 per-forward 的 16 位转发 key；master 把控制 WS 地址、key、目标、转发 ID、目标模式与数据面传输方式拼成 `0xB5` 任务下发给后门。**转发字节流经后门与代理节点的数据隧道，不经过 master。**

代理转发有三个正交维度（`CreateForwardReq` 字段 12–15、`ForwardMsg` 字段 21–26）：

| 维度 | 取值 | 语义 |
|---|---|---|
| `mode` | `port`（缺省）/ `socks5` | 目标模式：固定目标 / RFC 1928 动态目标（每个 CONNECT 由 `open` 控制帧下发目标） |
| `exit_mode` | `beacon`（缺省）/ `worker` / `upstream` | 出口：后门拨号 / 代理节点本机拨号 / 经上游代理节点的 SOCKS5 出口（互联通道） |
| `relay_transport` | `direct`（缺省）/ `lateral` | 0xB5 数据面：后门直拨代理节点 / 经横向链路 `OPEN(connect)` 中转（仅内网叶子） |

模式矩阵（`mode` × `exit_mode` × `relay_transport` 的合法组合与语义）：

| `mode` | `exit_mode` | `relay_transport` | 行为 |
|---|---|---|---|
| `port` | `beacon` | `direct` | 存量语义：外部客户端裸 TCP + 源 IP 票据，后门拨固定目标 |
| `port` | `beacon` | `lateral` | 同上，但控制/数据 WebSocket 经横向链路 `OPEN(connect)` 承载（主机须为内网叶子） |
| `port` | `worker` | `direct` | 节点本机拨固定目标（不经后门） |
| `port` | `upstream` | `direct` | 节点经上游互联通道的 SOCKS5 出口拨固定目标 |
| `socks5` | `beacon` | `direct` / `lateral` | SOCKS5 监听口；每个 CONNECT 的目标经 `open` 控制帧下发给后门 |
| `socks5` | `worker` | `direct` | SOCKS5 监听口；节点本机拨每个 CONNECT 的目标 |
| `socks5` | `upstream` | `direct` | SOCKS5 监听口；节点把每个 CONNECT 转给上游 SOCKS5 出口 |

- `mode=port` + `exit_mode=beacon` + `relay_transport=direct` MUST 与存量行为逐字节一致。
- `mode=socks5` 的出口可以是 `beacon` / `worker` / `upstream` 三者之一（校验只要求组合
  合法，不额外限制）；`mode=socks5` 且 `exit_mode=beacon` 时任务目标段写 `-`。
- `relay_transport=lateral` 只允许与 `exit_mode=beacon` 组合（`worker` / `upstream` 时
  忽略该字段——数据面不经后门），且 MUST 同时满足主机是内网叶子
  （`lateral.parent_host_id` 非空）与主机 `caps` 含 `proxy_relay_v1`；否则返回 `ok=false`。
- `exit_mode=worker` / `upstream` 不要求 `host_id` / `listener_worker` 快照。
- 三个维度字段都是 additive：旧调用方不填时按 `port` / `beacon` / `direct` 处理。

## 1. 身份

| 项 | 值 |
|---|---|
| 服务 | `vb.ProxyWorkerService` |
| `kind` | `proxy` |
| `spec` | `proxy/v1`（固定） |
| 必需特征 | `proxy_stream_key_v1`（per-stream 密钥下发） |
| 可选特征 | `socks5_v1`（SOCKS5 动态目标转发）、`upstream_v1`（互联通道与本机/上游出口）、`port_probe_v1`（端口探测） |

可选特征必须与实际实现一致：实现了可选方法却不声明，master 看不到对应入口；声明了却
回 `UNIMPLEMENTED`，master 会按未实现降级（能力声明不实只会让操作员看到失效入口）。

## 2. 方法表

| # | 方法 | 请求 → 应答 | 必需 | 说明 |
|---|---|---|---|---|
| 1 | `GetStatus` | `Empty → WorkerStatus` | 是 | 探活与身份发现；由 SDK 组装 |
| 2 | `CreateForward` | `CreateForwardReq → CreateForwardRsp` | 是 | 创建/幂等重试转发，绑定监听端口、铸发转发 key 与客户端凭据 |
| 3 | `CloseForward` | `ForwardIdReq → Ack` | 是 | 关闭监听并清理隧道，记录保留 |
| 4 | `RemoveForward` | `ForwardIdReq → Ack` | 是 | 关停并删除记录（回滚/清理） |
| 5 | `ListForwards` | `ListForwardsReq → ListForwardsRsp` | 是 | 转发列表（不含 key、控制 WS 地址与客户端凭据） |
| 6 | `SetForwardRemark` | `SetForwardRemarkReq → Ack` | 是 | 修改备注；空备注清空 |
| 7 | `GetForwardTask` | `ForwardIdReq → ForwardTaskRsp` | 是 | 重新下发：取回六段任务内容（兼容旧四段） |
| 8 | `GetClientKey` | `ForwardIdReq → ClientKeyRsp` | **否** | 取回外部客户端凭据 |
| 9 | `ProbePort` | `ProbePortReq → ProbePortRsp` | **否** | 推荐空闲端口 / 检查端口可用性 |
| 10 | `ProbeForwardTarget` | `ProbeForwardReq → ProbeForwardRsp` | **否** | 经一条转发探测目标连通性（SOCKS5 动态目标 / 固定目标转发自身目标） |
| 11 | `CreateUpstreamLink` | `CreateUpstreamLinkReq → UpstreamLinkRsp` | **否** | 创建到上游代理节点 SOCKS5 出口的互联通道 |
| 12 | `ListUpstreamLinks` | `Empty → ListUpstreamLinksRsp` | **否** | 列举互联通道（不含凭据） |
| 13 | `RemoveUpstreamLink` | `UpstreamLinkIdReq → Ack` | **否** | 删除互联通道 |

方法总数 13，必需 7，可选 6。未实现任一可选方法时 MUST 返回 `codes.Unimplemented`；
master 明确提示「该节点未升级」，不写台账离线原因、不改节点在线状态。未声明对应
`features` 时 master 隐藏相关入口（fail-closed），旧节点免升级。

## 3. `CreateForward`

请求 `CreateForwardReq`：

| 字段 | 语义 |
|---|---|
| `forward_id` | master 生成的 UUID，**幂等键** |
| `listener_worker` / `host_id` / `host_name` / `host_ip` / `host_os` | 关联主机快照（展示与审计；`exit_mode=worker/upstream` 时可为空） |
| `username` / `role` | 申请操作员与角色（审计） |
| `listen_port` | 操作员指定的监听端口（可先用 `ProbePort` 推荐） |
| `target` | 固定目标 `host:port`；`mode=socks5` 时约定为 `-` |
| `remark` | 备注 |
| `mode` | `port`（缺省）/ `socks5` |
| `exit_mode` | `beacon`（缺省）/ `worker` / `upstream` |
| `upstream_link_id` | `exit_mode=upstream` 时**必填**的互联通道 ID |
| `relay_transport` | `direct`（缺省）/ `lateral` |

应答 `CreateForwardRsp`：

| 字段 | 语义 |
|---|---|
| `ok` / `message` | 业务结果 |
| `forward_id` | 转发标识（等于请求的幂等键） |
| `control_ws_addr` | 控制隧道 WebSocket 地址（不含查询串） |
| `access_key` | 16 位转发 key（写入 `0xB5` 第 2 段） |
| `public_addr` | 外部访问地址 `host:port` |
| `listen_port` / `target` | 实际绑定端口与目标（socks5 时 `target` 为 `-`） |
| `status` | `active` / `bind_error` / `closed` |
| `client_key` | 外部客户端凭据（128 位随机，32 个十六进制字符）；仅在本次应答返回 |
| `mode` / `exit_mode` | 实际生效的模式与出口 |

强制要求：

- **幂等**：同 `forward_id` 同参数重试 MUST 返回既有记录与同一把 `access_key` / `client_key`，MUST NOT 重复绑定端口或铸发新凭据。同 `forward_id` 不同参数 MUST 返回 `ok=false`（冲突），MUST NOT 静默改绑。
- **端口** MUST 在节点配置的 `port_min`–`port_max` 区间内且未占用（不得与节点自身 gRPC / 数据面端口重叠）；不满足时返回 `ok=false` + 可读原因（`status=bind_error`），MUST NOT 用 gRPC 错误。
- **模式矩阵校验**：`mode` / `exit_mode` / `relay_transport` 取值非法或组合不合法（如 `relay_transport=lateral` 搭配非 `beacon` 出口）时 MUST 返回 `ok=false` + 可读原因；主机 `caps` 与代理节点 `features` 的门控在 master 侧前置完成（见 §8）。
- `access_key` MUST 为 16 位、由节点密码学随机源铸发、仅绑定这一条转发；MUST 只在 `CreateForward` 与 `GetForwardTask` 应答中出现。
- `client_key` MUST 由节点密码学随机源铸发（128 位随机）、绑定这一条转发；MUST 只在 `CreateForward` 与 `GetClientKey` 应答里出现。
- 节点 MUST NOT 把 `access_key` / `client_key` 写入列表、日志、`meta_json` 或错误信息。
- 节点自身的 gRPC `access_key` MUST NOT 用于转发，也 MUST NOT 下发给后门。
- `mode=port` 的监听端口 MUST 只转发到 `target`，MUST NOT 允许调用方在连接期改目标（`ProbeForwardTarget` 探测 `mode=port` 的转发时也只用它自己的 `target`）；`mode=socks5` 的目标只允许来自合法 SOCKS5 CONNECT（或 `ProbeForwardTarget` 探测）。
- `exit_mode=upstream` 时 MUST 先确认 `upstream_link_id` 存在且状态可用，否则 `ok=false`（不建立半成品转发）。

## 4. `CloseForward` / `RemoveForward`

- `CloseForward{forward_id}`：停止监听、关闭控制/数据隧道、状态置 `closed`，**记录保留**。重复关闭 SHOULD 幂等。
- `RemoveForward{forward_id}`：停止并删除记录（用于创建失败回滚或清理）；记录不存在时 SHOULD 幂等返回 `ok=true`。
- 两个方法的目标不存在/状态冲突用 `ok=false`，不得用 gRPC 错误。
- 关闭/删除 MUST 让对应转发 key 与客户端凭据立即失效；`exit_mode=upstream` 的转发关闭时 MUST 关闭它经互联通道建立的全部上游连接。

## 5. `ListForwards` / `SetForwardRemark`

- `ListForwards{alive_only}`：`true` 不返回 `closed` 记录；`false` 返回全部。
- `ForwardMsg` 含 `id`、主机快照、`target`、`listen_port`、`public_addr`、`status`、`control_connected`、`active_conns`、`bytes_in/out`、`created_at/connected_at/disconnected_at`、`created_by`、`remark`、`last_error`，以及模式字段 `mode` / `exit_mode` / `upstream_link_id` / `upstream_link_name` / `socks5` / `relay_transport`。
- **MUST NOT** 返回 `access_key`、`control_ws_addr` 或 `client_key`。
- `SetForwardRemark{forward_id, remark}`：空备注清空；目标不存在返回 `ok=false`。

## 6. `GetForwardTask`

请求 `{forward_id}`；返回 `ForwardTaskRsp{ok, message, content}`。

- `content` MUST 为**六段**：`控制WS地址|16位转发key|目标地址或 -|转发ID|模式|传输方式`，与 `0xB5` 的内容格式逐字一致；模式取 `port`/`socks5`、传输方式取 `direct`/`lateral`。
- 兼容旧节点：旧 proxy_worker 仍可能只返回四段 `控制WS地址|16位转发key|目标地址|转发ID`，master 原样下发、后门按旧语义执行。新节点 MUST 返回六段。
- 只对 **`active`、`exit_mode=beacon` 且控制隧道尚未连接** 的转发返回；`exit_mode=worker` / `upstream` 的转发不依赖后门，MUST 返回 `ok=false` + 「该转发不依赖后门，无需重新下发」的可读原因；已连接、已关闭或不存在同理。
- `content` 是敏感内容：MUST NOT 写入日志、审计、列表或浏览器响应；调用方 master 只把它放进 `0xB5` 任务。
- `GetForwardTask` MUST NOT 因重复调用而改变 key、端口或模式。

## 7. 可选方法

### 7.1 `GetClientKey`

请求 `{forward_id}`，应答 `{ok, message, forward_id, client_key}`。

- 返回**外部客户端凭据**（32 个十六进制字符）：固定转发的使用者凭它换一张绑定来源 IP 的短期票据；SOCKS5 转发把它用作 SOCKS5 口令。
- 凭据 MUST 只在本方法的应答里出现：转发列表与任何其它接口 MUST NOT 返回它。
- 凭据与后端侧 `access_key` 完全分离，两者面向的受众与暴露面不同。
- 存量转发（没有客户端凭据）MUST 返回可读失败，MUST NOT 回落到无鉴权。
- 系统日志 MUST 只记转发标识与结果，MUST NOT 记凭据本体。

### 7.2 `ProbePort`

请求 `{port, purpose}`；应答 `{ok, message, port, available, reason, port_min, port_max, taken_ports}`。

- `port=0`：从节点内单调游标开始遍历允许区间（游标回绕），跳过 active 转发占用的端口、节点自身端口与试绑失败的端口，返回第一个可绑定端口；此时 `available` 恒为 `true`。
- `port>0`：检查该端口；越界、与节点自身端口冲突、已被转发占用、试绑失败均回 `available=false` + 可读 `reason`（业务成功，可用性由 `available` 表达）。
- **探测即试绑**：在 `forward_bind` 上 `net.Listen` 成功后立即关闭，MUST NOT 为检查而长期占用端口。探测与创建之间存在竞态，创建仍以真实绑定结果为准。
- 应答 MUST 带回 `port_min`/`port_max` 与当前占用的 `taken_ports`（供前端提示）。
- 非法参数（如 `port<0`、区间配置非法）用 `ok=false` + 可读原因，MUST NOT 用 gRPC 错误码。
- 本方法 MUST 只读、可并发调用。
- 未实现时回 `UNIMPLEMENTED`；master 降级为操作员手填端口（创建仍校验区间）。

### 7.3 `ProbeForwardTarget`

请求 `{forward_id, target, timeout_ms}`；应答 `{ok, message, rtt_ms}`。探测一条 **active** 转发的目标可达性并测往返时延：

- `mode=socks5`：以 SOCKS5 客户端身份连本机监听口（用户名=转发 ID、口令=客户端凭据），CONNECT 到 `target`。
- `mode=port`：`target` MUST 等于该转发自己的固定目标；节点为自身回连地址签发一张票据、连本机监听口，以数据通道配对成功为可达（`exit_mode=beacon`），或以代理节点 / 上游拨号成功为可达（`exit_mode=worker` / `upstream`）。探测 MUST NOT 改变转发记录与状态；自签票据 MUST 只被探测连接消费。
- `target` MUST 为 `host:port`；`timeout_ms<=0` 取节点缺省 10 秒、下限 1 秒。
- 失败（转发不存在/已关闭/端口异常/无客户端凭据/目标不可达/目标与转发记录不一致）用 `ok=false` + 可读原因；MUST NOT 用 gRPC 错误码；应答 MUST NOT 含客户端凭据、stream 密钥或控制 WS 地址。
- 未实现时回 `UNIMPLEMENTED`；master 把 TOP 编排的探测边标为不可用，MUST NOT 视为节点故障。

### 7.4 `CreateUpstreamLink`

请求 `{link_id, name, peer_addr, peer_forward_id, username, password, created_by, remark}`；应答 `{ok, message, link}`（`UpstreamLinkMsg`）。

- `link_id` 由 master 生成并作为**幂等键**：同 ID 同参数 MUST 返回既有记录，MUST NOT 重复建链；同 ID 不同参数 MUST 返回 `ok=false`。
- `peer_addr` 是上游代理节点 SOCKS5 出口的 `host:port`；`peer_forward_id` 是上游那条
  `mode=socks5`、`exit_mode=worker` 转发的 ID；`username = peer_forward_id`、
  `password` = 上游转发的 `client_key`（一次性凭据）。
- **凭据卫生**：`password` MUST 用节点本地秘密加密落库（内置实现为配置里的
  `keys.local_key`；第三方实现可用等价的本地加密密钥，MUST NOT 轮换），MUST NOT 回显；
  MUST NOT 出现在日志、审计、错误信息或任何列表应答里。
- 创建后 MUST 以 `peer_addr` 为目标做一次 SOCKS5 握手 + CONNECT 验证；失败返回
  `ok=false`（master 据此回滚：删除上游转发与本记录）。
- 应答的 `UpstreamLinkMsg` 不含 `password`；`username` / `peer_forward_id` 可展示。
- 与上游转发（`mode=socks5`、`exit_mode=worker`）的创建由 master 编排：上游转发先建，
  再建互联通道；本方法只负责「保存 + 验证」。
- 未实现时回 `UNIMPLEMENTED`；master 提示该节点未升级，`exit_mode=upstream` 不可编排。

### 7.5 `ListUpstreamLinks`

请求 `Empty`，应答 `{links: [UpstreamLinkMsg]}`。

- `UpstreamLinkMsg` 只含元数据与运行状态：`id` / `name` / `peer_addr` / `peer_forward_id` /
  `status`（`active`/`error`）/ `last_error` / `created_at` / `created_by` / `remark` /
  `bytes_in` / `bytes_out` / `active_conns` / `last_ok_at`。
- **MUST NOT** 返回 `password` 或任何凭据明文。
- 未实现时回 `UNIMPLEMENTED`。

### 7.6 `RemoveUpstreamLink`

请求 `{link_id}`，应答 `Ack`。

- 删除互联通道记录并关闭该通道上的全部上游连接；记录不存在时 SHOULD 幂等返回 `ok=true`；
  **仍被 active 转发引用时 MUST 返回 `ok=false`**（先关闭/删除那些转发）。
- 只删本节点的链路记录；上游代理节点上的转发由 master 编排删除（节点不跨节点操作）。
- 未实现时回 `UNIMPLEMENTED`。

## 8. `GetStatus` 与能力声明

- `kind=proxy`、`spec=proxy/v1`。
- `meta_json` MUST 含：
  - `public_addr` / `route_path`：控制/数据隧道地址与路径；
  - `forward_bind`：转发监听绑定地址（如 `0.0.0.0`）；
  - `forward_public_host`：操作员访问转发端口时使用的对外主机；
  - `port_min` / `port_max`：允许创建的监听端口区间（缺省 20000–60000）；
  - `features`：MUST 含 `proxy_stream_key_v1`；实现可选能力时追加 `socks5_v1` / `upstream_v1` / `port_probe_v1`。
- `capability_json` MUST 合法，`worker.kind=proxy`、`worker.spec=proxy/v1`；至少声明 `proxy.forward.*` 操作（内置清单已含 `proxy.forward.list/create/close/remove/remark/redispatch`），并按实际实现声明可选操作：
  - `ProbePort` → `proxy.port.recommend`（safe）、`proxy.port.check`（safe）；
  - `ProbeForwardTarget` → `proxy.forward.probe`（safe）；
  - 互联通道 → `proxy.link.list`（safe）、`proxy.link.create`（normal）、`proxy.link.remove`（dangerous，删除型）。
  未实现的可选接口对应操作 MUST NOT 声明（SDK 会按实际接口裁剪）。
- 未声明 `proxy_stream_key_v1` 时 master MUST fail-closed，不编排端口转发。
- 可选能力声明与实现不一致会被 master 按声明判定（fail-closed），属于不合规实现。

## 9. 数据面边界

- 控制隧道（`hello|proxyv1` → `ready|<id>|<port>`、`open` / `error` 控制帧）、数据
  WebSocket、per-stream 帧密钥、AES-128-CBC / v3 认证加密帧、`vbfwd1:fin` 半关闭、
  重试与永久退出码属于数据面，不在本服务内；按 `docs/rpc-spec.md` §5.5 实现。
- **控制帧 `open` 的段位随模式变化**：
  - `mode=port`：`open|<stream_token>|<stream_key>`；协商 v3 时追加第 4 段密文版本；
  - `mode=socks5`：`open|<stream_token>|<stream_key>|<target>`，target 恒为第 4 段
    （空值表示回落 `0xB5` 第 3 段），协商 v3 时第 5 段追加密文版本。
  - 后门拨号失败回 `error|<stream_token>|<reason>`，节点只更新 `last_error`、不改状态。
- `mode=socks5` 的监听口按 RFC 1928 实现 CONNECT（仅 `0x01`，`BIND`/`UDP ASSOCIATE`
  回 `0x07`），认证支持 RFC 1929 用户名/口令（用户名=转发 ID、口令=`client_key`），
  也接受「已持源 IP 票据」的无认证方式；授权校验 MUST 在发送 `open` 之前完成。
- `mode=port` 的监听口保持裸 TCP 透明 + 源 IP 票据，不识别 SOCKS5。
- `relay_transport=lateral` 时，后门分别用横向链路 `OPEN(connect, 代理节点 host:port)`
  承载控制 WS 与每条数据 WS 的字节流；监听器按 `lateral.relay` 白名单中继。该传输只
  适用于编译期带横向链路配置的内网叶子后门（直连后门回报「不支持该功能」），控制地址
  只能是 `ws://`（链路已提供端到端 AEAD，`wss://` 回报不支持）。
- 本服务 MUST NOT 承载转发字节流；`bytes_in/out` 只读。
- 节点 MUST NOT 在 `meta_json`/`capability_json`/日志中放转发 key、客户端凭据或 stream key。

## 10. SDK 对应物

| SDK 符号 | 说明 |
|---|---|
| `proxyworker.Service` | 7 个必需方法 |
| `proxyworker.ClientKeyProvider` | 可选：`GetClientKey` |
| `proxyworker.PortProber` | 可选：`ProbePort` |
| `proxyworker.ForwardTargetProber` | 可选：`ProbeForwardTarget` |
| `proxyworker.UpstreamLinkProvider` | 可选：`CreateUpstreamLink` / `ListUpstreamLinks` / `RemoveUpstreamLink` |
| `proxyworker.Options.PublicAddr` / `RoutePath` | 控制/数据隧道地址 |
| `proxyworker.Options.ForwardBind` / `ForwardPublicHost` / `PortMin` / `PortMax` | 转发绑定与端口区间 |
| `proxyworker.Options.Features` | 必须含 `workersdk.FeatureProxyStreamKeyV1`；可选能力特征按实现追加 |
| `proxyworker.Options.ExtraCapability` | 追加能力操作 |
| `proxyworker.Kind` / `proxyworker.Spec` | 固定 `proxy` / `proxy/v1` |

## 11. 合规检查要点

1. 鉴权 fail-closed；
2. `GetStatus.kind=proxy`、`spec=proxy/v1`、`meta_json` 含隧道地址、转发绑定、端口区间，`features` 含 `proxy_stream_key_v1`，可选能力特征与实现一致；
3. 7 个必需方法可调用；
4. `CreateForward` 同 ID 同参数幂等、返回 16 位 `access_key` 与 `client_key`，越界/占用端口回 `ok=false`；
5. `ListForwards` 不含 `access_key` / `control_ws_addr` / `client_key`；
6. `GetForwardTask` 返回六段内容（或按旧兼容四段），且只对 active、`exit_mode=beacon`、未连接隧道开放；`exit_mode=worker/upstream` 返回可读的「无需重新下发」；
7. `GetClientKey` 返回业务结果或 `UNIMPLEMENTED`；`ListUpstreamLinks` 不含 password；
8. `ProbePort` 的 `port=0` 推荐与 `port>0` 检查语义正确、不长期占用端口；
9. `ProbeForwardTarget` 只对 active 转发生效（`mode=socks5` 探测动态目标、`mode=port` 探测自身目标），失败回 `ok=false`；
10. `CreateUpstreamLink` 落库加密、创建即握手验证、失败可回滚，`ListUpstreamLinks` 不含凭据；
11. `CreateForward` 的模式矩阵与 `relay_transport=lateral` 前置条件校验生效。

## 12. 反例

- 同 `forward_id` 重试时重新绑定端口或换 key / 换 client_key。
- `ListForwards` 回显 `access_key`、`control_ws_addr` 或 `client_key`。
- `GetForwardTask` 对已连接/已关闭的转发仍返回内容。
- `CreateForward` 允许区间外端口或已被占用的端口。
- 未声明 `proxy_stream_key_v1` 却实现 per-stream 密钥。
- 外部客户端无需换票即可使用固定转发端口；SOCKS5 监听口在发 `open` 前未完成认证。
- `mode=port` 的监听口把任意 SOCKS5 报文当作业务数据转发，或反过来把固定转发当 SOCKS5 处理。
- `CreateUpstreamLink` 明文保存 password、回显 password 或跳过握手验证。
- `ProbePort` 为「检查可用」而长期占用端口，导致随后的创建失败。
- `relay_transport=lateral` 在主机不是内网叶子或缺失 `proxy_relay_v1` 时仍被接受。
