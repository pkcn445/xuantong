# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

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
