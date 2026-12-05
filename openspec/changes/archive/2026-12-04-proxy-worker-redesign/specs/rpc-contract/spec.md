# Spec Delta

## MODIFIED Requirements

### Requirement: ProxyWorkerService 承载端口转发代理节点职责

ProxyWorkerService MUST 由 proxy_worker 实现、供 master 调用，只承载端口转发代理域职责：状态查询、端口探测、转发创建/关闭/删除/列表/备注、重新下发任务内容、互联通道管理与经转发探测目标。服务方法总数 MUST 为 13 个：7 个必需方法 `GetStatus`、`CreateForward`、`CloseForward`、`RemoveForward`、`ListForwards`、`SetForwardRemark`、`GetForwardTask`，与 6 个可选方法 `GetClientKey`、`ProbePort`、`ProbeForwardTarget`、`CreateUpstreamLink`、`ListUpstreamLinks`、`RemoveUpstreamLink`。服务 MUST NOT 承载主机任务下发、终端会话、文件对象、nc 反弹主机或横向链路编排职责。

`CreateForwardReq` MUST 保持既有字段号并新增 additive 字段：`mode`（字段 12，`port`/`socks5`）、`exit_mode`（13，`beacon`/`worker`/`upstream`）、`upstream_link_id`（14）、`relay_transport`（15，`direct`/`lateral`）；空串语义 MUST 由 worker 与 master 两侧按缺省 `port`/`beacon`/`direct` 归一。`CreateForwardRsp` MUST 新增 additive 字段 `mode`（11）与 `exit_mode`（12），保持既有字段号 `ok`/`message`/`forward_id`/`control_ws_addr`/`access_key`/`public_addr`/`listen_port`/`target`/`status`/`client_key` 不变。`ForwardMsg` MUST 在既有 20 个字段之后新增 additive 字段：`mode`（21）、`exit_mode`（22）、`upstream_link_id`（23）、`upstream_link_name`（24）、`socks5`（25，是否 SOCKS5 监听）、`relay_transport`（26）。新增字段 MUST 只增不改、不重排既有字段号。

`CreateForward` MUST 接受 master 生成的 `forward_id` 并与 worker 侧记录保持幂等；应答 MUST 返回控制 WebSocket 地址、16 位 access key、监听端口、状态、模式字段与一次性外部客户端凭据。`GetForwardTask` MUST 只对 `exit_mode=beacon`、active 且控制隧道未连接的转发返回六段任务内容，MUST NOT 对 closed/bind_error/已连接转发或 `exit_mode=worker`/`upstream` 的转发返回内容；旧节点 MAY 只返回四段内容，master MUST 原样下发。`ListForwards` MUST NOT 返回 access key、控制 WS 地址或外部客户端凭据。

`GetClientKey` MUST 只返回该转发的外部客户端凭据，MUST NOT 返回控制隧道 key、控制 WebSocket 地址或互联通道口令。6 个可选方法未实现时 MUST 回 `codes.Unimplemented`；master MUST 走可选调用路径，只提示「代理节点未升级」，MUST NOT 把 `UNIMPLEMENTED` 写成节点台账的离线原因、MUST NOT 改变节点在线状态。可选方法与 additive 字段 MUST NOT 提升规范标识——`proxy/v1` 保持不变。

proxy_worker MUST 在 `GetStatus` 的 `meta_json.features` 中声明行为特征：`proxy_stream_key_v1`（既有，按 stream 铸发数据面密钥）、`port_probe_v1`（实现 `ProbePort`）、`socks5_v1`（支持 `mode=socks5`）、`upstream_v1`（实现互联通道三个方法）。声明与实现 MUST 保持一致；master MUST 以台账声明作为可选能力与 SOCKS5/互联通道创建入口的硬门控（fail-closed），未声明时不得调用对应方法或展示对应入口。

#### Scenario: master 创建转发

- **WHEN** master 调用 ProxyWorkerService.CreateForward 并携带 forward_id、端口、目标、模式、出口与主机信息
- **THEN** worker 绑定端口、生成 access key、持久化记录并在应答中一次性返回 key 与 client_key
- **AND** 同一 forward_id 重试返回同一记录与同一 key，且应答含生效的 `mode`/`exit_mode`

#### Scenario: 列表不泄露凭证

- **WHEN** master 调用 ProxyWorkerService.ListForwards
- **THEN** 应答包含状态、端口、目标、主机、连接数、流量、`mode`、`exit_mode`、`upstream_link_id`、`upstream_link_name`、`socks5` 与 `relay_transport`
- **AND** 不包含 access key、控制 WebSocket 地址或外部客户端凭据

#### Scenario: 重新下发任务内容

- **WHEN** master 对一条等待后门接入的 active 固定转发调用 GetForwardTask
- **THEN** worker 返回 `控制WS地址|16位key|目标地址|转发ID|mode|transport` 六段内容
- **AND** 对已连接、closed/bind_error 或 worker/upstream 出口的转发返回失败 Ack

#### Scenario: 取回外部客户端凭据

- **WHEN** master 调用 ProxyWorkerService.GetClientKey 请求某条转发的外部客户端凭据
- **THEN** 应答返回该转发的客户端凭据，不含控制隧道 key、控制 WebSocket 地址或互联通道口令
- **AND** 未实现该方法的旧节点返回 UNIMPLEMENTED，master 提示节点未升级且不改写节点在线状态

#### Scenario: 可选方法集体降级

- **WHEN** master 调用的代理节点未实现 ProbePort/ProbeForwardTarget/UpstreamLink 方法
- **THEN** 节点 MUST 回 `UNIMPLEMENTED`（MUST NOT 用 `ok=false` 伪装业务失败）
- **AND** master MUST 只给出「节点未升级」类可读提示，不写台账离线原因、不改变在线状态

#### Scenario: 特征声明与门控

- **WHEN** 节点 `meta_json.features` 含 `socks5_v1` 与 `upstream_v1`，或缺少其中之一
- **THEN** master MUST 分别放行或拦截 SOCKS5 转发与互联通道创建入口
- **AND** 可选方法与新字段不改变规范标识 `proxy/v1`

## ADDED Requirements

### Requirement: ProxyWorkerService 端口探测与经转发目标探测方法

`ProxyWorkerService` MUST 新增两个可选方法 `ProbePort(ProbePortReq) returns (ProbePortRsp)` 与 `ProbeForwardTarget(ProbeForwardReq) returns (ProbeForwardRsp)`，并 MUST 在节点 `features` 中分别以 `port_probe_v1`（`ProbePort`）声明对应实现；`ProbeForwardTarget` 依赖 SOCKS5 监听能力，只在声明 `socks5_v1` 的节点上有意义。

`ProbePort` 的 `port=0` MUST 表示「推荐」：从节点内单调游标出发，跳过 `port_min..port_max` 中已被 active 转发占用、节点自身端口与试绑失败的端口，返回第一个可绑定端口（游标回绕），应答 `available` MUST 为 true；`port>0` MUST 表示「检查」：越界、节点保留端口、已被 active 转发占用、试绑失败均返回 `available=false` 与可读 `reason`，MUST NOT 因检查而长期占用端口、MUST NOT 改写任何转发记录。应答 MUST 带 `port`、`port_min`、`port_max` 与可选的当前占用端口 `taken_ports`；`port<0` 或节点端口区间配置非法 MUST 返回业务失败（`ok=false` 与可读原因），MUST NOT 用本机错误码拒绝。探测与真实创建之间的竞态 MUST 由创建时的真实绑定结果兜底（创建失败回 `bind_error`）。

`ProbeForwardTarget` MUST 以完整 SOCKS5 客户端身份连接本机一条 `mode=socks5` 且 `active` 的转发监听口（用户名=转发 ID、口令=该转发外部客户端凭据），完成 CONNECT 到 `target` 并测量往返时延；`target` MUST 为合法 `host:port`；`timeout_ms` 未指定或 ≤0 时 MUST 缺省为 10 秒，小于 1 秒时 MUST 收敛为 1 秒。转发不存在、非 SOCKS5、非 active/closed、无客户端凭据或 CONNECT 被拒绝时 MUST 返回 `ok=false` 与可读原因；成功时 MUST 返回非负 `rtt_ms`。该应答 MUST NOT 含客户端凭据、stream 密钥或控制 WS 地址。

#### Scenario: 推荐端口

- **WHEN** master 以 `port=0` 调用 ProbePort
- **THEN** 应答 `ok=true`、`port` 为区间内第一个可绑定端口、`available=true`，并带回 `port_min`/`port_max`
- **AND** 探测结束后该端口 MUST 不被节点继续占用

#### Scenario: 校验端口不可用

- **WHEN** master 以 `port>0` 检查一个越界、节点自身端口或已被 active 转发占用的端口
- **THEN** 应答 `ok=true`、`available=false` 与可读 `reason`
- **AND** MUST NOT 留下占用的监听器或改变既有转发

#### Scenario: 经 SOCKS5 转发探测目标

- **WHEN** master 以某条 SOCKS5 转发的 `forward_id` 与目标 `host:port` 调用 ProbeForwardTarget
- **THEN** 节点通过本机 SOCKS5 监听口完成认证与 CONNECT，成功时返回 `ok=true` 与 `rtt_ms`
- **AND** 失败时返回可读原因，不泄露客户端凭据

#### Scenario: 非 SOCKS5 转发被拒绝

- **WHEN** master 对固定转发或已关闭转发调用 ProbeForwardTarget
- **THEN** 应答 MUST `ok=false` 并说明该转发不是 SOCKS5 转发或状态不可探测
- **AND** MUST NOT 触发任何目标拨号

### Requirement: ProxyWorkerService 互联通道方法组

`ProxyWorkerService` MUST 新增三个可选方法 `CreateUpstreamLink(CreateUpstreamLinkReq) returns (UpstreamLinkRsp)`、`ListUpstreamLinks(Empty) returns (ListUpstreamLinksRsp)`、`RemoveUpstreamLink(UpstreamLinkIdReq) returns (Ack)`，实现节点在 `features` 中声明 `upstream_v1`。

`CreateUpstreamLinkReq` MUST 为：`link_id`（master 生成的幂等键）、`name`、`peer_addr`（上游代理节点 SOCKS5 出口 `host:port`）、`peer_forward_id`、`username`（等于上游转发 ID）、`password`（等于上游转发的客户端凭据）、`created_by`、`remark`。节点 MUST 校验参数、以一次真实 SOCKS5 握手 + CONNECT 验证通道可用、以节点本地密钥加密 `password` 后落库；验证失败 MUST 返回 `ok=false` 且不落记录。同一 `link_id` 同参数 MUST 幂等返回既有记录，参数或口令不一致 MUST 返回冲突错误。

`UpstreamLinkMsg` MUST 含 `id`、`name`、`peer_addr`、`peer_forward_id`、`status`（`active`/`error`）、`last_error`、`created_at`、`created_by`、`remark`、运行期 `bytes_in`/`bytes_out`/`active_conns` 与 `last_ok_at`；`password` MUST NOT 出现在任何应答中（`username` MAY 展示，即 `peer_forward_id`）。`ListUpstreamLinks` MUST 返回全部通道元数据与状态；`RemoveUpstreamLink` MUST 拒绝删除仍被非 closed 转发引用的通道并返回可读原因，删除不存在的通道 MAY 幂等成功。

三个方法未实现时 MUST 回 `codes.Unimplemented`；master MUST 走可选调用路径并只提示节点未升级，MUST NOT 写台账离线原因、MUST NOT 改变在线状态；方法 MUST NOT 提升规范标识（保持 `proxy/v1`）。`CreateUpstreamLink` 请求中的 `password` MUST NOT 写入节点系统日志、任务日志、审计或任何应答；master 侧记录审计时 MUST 只记两端节点与 `link_id`。

#### Scenario: 创建互联通道

- **WHEN** master 以 `link_id`、上游地址、`peer_forward_id`、用户名与口令调用 CreateUpstreamLink
- **THEN** 节点完成 SOCKS5 验证、加密落库并返回 `ok=true` 与不含口令的链路元数据
- **AND** 同一 `link_id` 重试返回既有记录，不重复握手

#### Scenario: 删除被引用的通道

- **WHEN** 调用 RemoveUpstreamLink 删除一条仍被 active 转发引用的通道
- **THEN** 节点 MUST 返回 `ok=false` 并提示先删除引用它的转发
- **AND** 链路记录与既有转发 MUST 保持不变

#### Scenario: 列表不含口令

- **WHEN** 调用 ListUpstreamLinks
- **THEN** 返回全部通道的元数据、状态与运行期计数
- **AND** MUST NOT 含 `password`、`password_cipher` 或上游转发 key

#### Scenario: 旧节点降级

- **WHEN** 目标节点未实现三个互联通道方法
- **THEN** 调用 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示节点未升级，不写离线原因、不改变在线状态
