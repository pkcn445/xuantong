# Spec Delta

## MODIFIED Requirements

### Requirement: 外部连接通过一次性 stream token 配对数据通道

代理节点 MUST 在控制连接缺失时立即关闭新接入的外部 TCP 连接（最多允许短暂等待），MUST NOT 长时间挂起公开端口上的连接。控制连接存在时，节点 MUST 先校验外部客户端的接入授权，通过后 MUST 登记一次性 `stream_token`（随机 32 位、绑定当前 generation、10 秒 TTL），再经控制 WS 发送 `open|<token>`；token 被消费或过期后 MUST 不可复用。

后门收到 `open` 后 MUST 先拨号目标 `host:port`（超时不超过 10 秒），成功后再以 `?type=d&key=<key>&stream=<token>` 连接数据 WS；目标拨号失败 MUST 通过控制 WS 发送 `error|<token>|<可读原因>`，代理节点 MUST 关闭对应外部连接并记录最近错误，MUST NOT 建立数据通道。

代理节点 MUST 限制每条转发的并发 stream（默认 128）与 pending（默认 64）；超限时 MUST 关闭新连接而不是阻塞 accept 循环。外部客户端在等待数据 WS 期间断开时，节点 MUST 删除 pending token 并释放资源。

外部客户端 MUST 先取得绑定自身来源地址的接入票据方能使用转发。票据校验 MUST 发生在节点登记 stream token 与向后端发送 `open` 之前——未经授权的连接 MUST NOT 触发任何后端拨号。未持有有效票据的连接 MUST 被关闭，MUST NOT 登记 stream token、MUST NOT 向后端发送控制帧、MUST NOT 积累 pending 资源。

#### Scenario: 外部客户端接入

- **WHEN** 持有该转发有效票据的外部客户端连接某 active 转发的监听端口且控制隧道在线
- **THEN** 节点登记 token 并经控制 WS 发送 `open`
- **AND** 后门拨通目标后建立数据 WS，节点把该 WS 与外部 TCP 对接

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

- **WHEN** 一个未持有该转发有效票据的客户端连接监听端口
- **THEN** 节点关闭该连接，不登记 stream token，也不向后端发送 `open`
- **AND** 后端不会因该连接发起对目标的拨号

#### Scenario: 票据不能用于其它转发

- **WHEN** 某条转发的票据被用于连接另一条转发的监听端口
- **THEN** 节点关闭该连接
- **AND** 两条转发互不影响

### Requirement: 代理转发操作落审计且敏感凭证不出现在日志与响应

master MUST 为创建、关闭、删除、备注与重新下发写入执行日志，记录 MUST 包含操作人、来源地址、代理节点、主机标识、监听端口与目标，以及成功与否；只读的转发列表查询 MUST NOT 写入执行日志。

执行日志、系统日志、任务摘要、任务内容脱敏结果与任何面向浏览器的响应 MUST NOT 包含 16 位转发 key、外部客户端凭据、控制 WS 地址或代理节点接入密钥。0xB5 任务内容的 ws 地址与 key 段 MUST 在执行日志展示时替换为掩码；target 与转发 ID MAY 保留。代理节点 MUST NOT 记录包含 key 查询串的请求日志。

外部客户端凭据 MUST 只在创建转发的响应与一次性展示接口中回显；转发列表查询与任何其它接口 MUST NOT 返回该凭据。一次性展示 MUST 记录展示行为留痕，且 MUST NOT 在后续查询中再次返回凭据本体。

#### Scenario: 创建留痕

- **WHEN** 操作员成功创建一条转发
- **THEN** 执行日志出现代理转发创建动作，含节点、主机、端口与目标
- **AND** 日志中不出现 access key 或控制 WS 地址

#### Scenario: 列表查询不留痕

- **WHEN** 操作员刷新代理管理列表
- **THEN** 执行日志不新增记录

#### Scenario: 任务日志脱敏

- **WHEN** 操作员查看含 0xB5 的主机任务日志
- **THEN** 内容中的 ws 地址与 key 以掩码展示
- **AND** 目标地址与转发 ID 可正常展示

#### Scenario: 客户端凭据只在创建时回显

- **WHEN** 操作员创建一条转发
- **THEN** 创建响应包含该转发的外部客户端凭据
- **AND** 转发列表与其它查询接口都不返回该凭据

#### Scenario: 一次性展示留痕

- **WHEN** 操作员通过一次性展示接口取回某条转发的客户端凭据
- **THEN** 执行日志记录该展示行为
- **AND** 日志中不出现凭据本体

## ADDED Requirements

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
