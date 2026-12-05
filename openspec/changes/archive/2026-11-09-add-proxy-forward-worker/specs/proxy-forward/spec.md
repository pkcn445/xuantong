# Spec Delta

## Purpose

定义端口转发代理节点如何统一管理多条固定目标转发：操作员手工指定监听端口与目标地址，master 编排代理节点铸发 16 位转发凭证并下发 0xB5，后门主动建立控制隧道，外部客户端流量经加密数据通道到达目标；转发可断线重连、重新下发、关闭与删除。

## ADDED Requirements

### Requirement: proxy_worker 以代理节点类型接入且统一管理多条转发

proxy_worker MUST 以 worker 类型 `proxy`、规范标识 `proxy/v1` 暴露 gRPC 控制面与 HTTP/WS 数据面，并遵循统一连接模型：启动不注册、无周期心跳、由操作员按 IP、gRPC 端口与 16 位接入密钥添加。节点 MUST 在 `GetStatus` 中返回 `meta_json`，至少包含 `public_addr`、`route_path`、`forward_bind`、`forward_public_host`、`port_min` 与 `port_max`。

代理节点 MUST 支持在同一进程内管理多条转发；每条转发 MUST 绑定独立的 TCP 监听端口，并 MUST NOT 与节点的 gRPC 端口、数据面端口或其他 active 转发重复。节点 MUST 在 `proxy_worker.db` 中持久化转发记录，进程重启后 MUST 逐条重新绑定监听端口。

#### Scenario: 添加代理节点

- **WHEN** 操作员在节点管理中添加一个运行中的 proxy_worker
- **THEN** master 自动发现类型 `proxy`、规范标识 `proxy/v1`，并保存其数据面地址、隧道路由、绑定地址与端口区间
- **AND** 节点详情可展示这些信息，且不回显接入密钥

#### Scenario: 同一节点管理多条转发

- **WHEN** 操作员在同一代理节点上先后创建两条监听端口不同的转发
- **THEN** 两条转发各自绑定端口并出现在该节点的转发列表中
- **AND** 关闭其中一条不影响另一条的监听与隧道

### Requirement: 创建转发由操作员指定端口与固定目标

`CreateForward` MUST 接受由 master 生成的 `forward_id`、监听端口、固定目标 `host:port`、关联主机与操作员身份。代理节点 MUST 校验：`forward_id` 非空且幂等；端口在 `port_min`–`port_max` 内；目标可被 `net.SplitHostPort` 解析、host 非空、端口 1–65535 且不含 `|`；端口不与节点自身端口或 active 转发冲突。校验通过后节点 MUST 绑定监听端口并生成 16 位随机访问 key；任一步失败 MUST 返回 `ok=false` 且 MUST NOT 留下转发记录或半绑定端口。

同一 `forward_id` 重复创建且参数一致时，节点 MUST 返回已存在记录与同一 access key（幂等）；参数不一致时 MUST 返回冲突错误，MUST NOT 覆盖原记录。

#### Scenario: 创建转发成功

- **WHEN** master 以端口 `30080`、目标 `127.0.0.1:3389` 调用 CreateForward
- **THEN** 代理节点绑定 `forward_bind:30080`，生成 16 位 key，持久化 active 记录
- **AND** 应答包含 `forward_id`、控制 WS 地址、key、监听端口与状态，且 key 只在该应答中出现

#### Scenario: 端口冲突或越界

- **WHEN** 操作员指定的端口已被其他 active 转发占用、等于节点自身端口，或不在配置区间内
- **THEN** 代理节点返回可读失败原因
- **AND** 不创建记录、不改变现有监听器

#### Scenario: 幂等重试

- **WHEN** master 因响应丢失用同一 `forward_id` 与相同参数重试 CreateForward
- **THEN** 代理节点返回同一记录与同一 access key
- **AND** 不重复绑定端口或生成新 key

#### Scenario: 目标格式非法

- **WHEN** target 为空、缺少端口、端口为 0 或包含 `|`
- **THEN** master 在调用前拒绝，代理节点也会在收到非法 target 时返回失败
- **AND** 不产生任何转发

### Requirement: 控制隧道使用 16 位 key 鉴权并支持重连

后门 MUST 以 `?type=t&key=<access_key>` 出站连接控制 WS。代理节点 MUST 在 key 未知、转发已关闭或客户端类型非法时返回 HTTP `401`，在转发处于 `bind_error` 时返回 `503`；MUST NOT 以 `200` 加业务错误码伪装鉴权失败。控制连接建立后，后门 MUST 发送 `hello|proxyv1`，代理节点 MUST 回复 `ready|<forward_id>|<listen_port>`；握手超时或格式错误 MUST 以 `4003` 关闭。

代理节点 MUST 为每条控制连接分配递增 generation；同一转发已有控制连接时，新连接 MUST 接管并把旧连接以 `4002` 关闭，且 MUST 只清理旧 generation 的 pending 与 stream。控制连接 MUST 配置唯一写协程（或有界写队列），MUST NOT 由多个 goroutine 并发调用 gorilla 的写方法。双方 MUST 以 25 秒 ping / 60 秒 pong 超时检测半开连接。

#### Scenario: 后门首次接入

- **WHEN** 后门携带有效 key 连接控制 WS 并发送 `hello|proxyv1`
- **THEN** 代理节点回复 `ready`，该转发状态变为「转发中」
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

### Requirement: 外部连接通过一次性 stream token 配对数据通道

代理节点 MUST 在控制连接缺失时立即关闭新接入的外部 TCP 连接（最多允许短暂等待），MUST NOT 长时间挂起公开端口上的连接。控制连接存在时，节点 MUST 先登记一次性 `stream_token`（随机 32 位、绑定当前 generation、10 秒 TTL），再经控制 WS 发送 `open|<token>`；token 被消费或过期后 MUST 不可复用。

后门收到 `open` 后 MUST 先拨号目标 `host:port`（超时不超过 10 秒），成功后再以 `?type=d&key=<key>&stream=<token>` 连接数据 WS；目标拨号失败 MUST 通过控制 WS 发送 `error|<token>|<可读原因>`，代理节点 MUST 关闭对应外部连接并记录最近错误，MUST NOT 建立数据通道。

代理节点 MUST 限制每条转发的并发 stream（默认 128）与 pending（默认 64）；超限时 MUST 关闭新连接而不是阻塞 accept 循环。外部客户端在等待数据 WS 期间断开时，节点 MUST 删除 pending token 并释放资源。

#### Scenario: 外部客户端接入

- **WHEN** 外部客户端连接某 active 转发的监听端口且控制隧道在线
- **THEN** 节点登记 token 并经控制 WS 发送 `open`
- **AND** 后门拨通目标后建立数据 WS，节点把该 WS 与外部 TCP 对接

#### Scenario: 目标不可达

- **WHEN** 后门收到 `open` 但目标端口拒绝连接或超时
- **THEN** 后门发送 `error` 并放弃该 stream
- **AND** 节点关闭外部连接并记录失败原因，其他 stream 不受影响

#### Scenario: 无控制连接

- **WHEN** 外部客户端在转发尚未被后门接入时连接监听端口
- **THEN** 节点关闭该连接
- **AND** 不创建 pending token，不积累等待资源

#### Scenario: token 复用或过期

- **WHEN** 数据 WS 使用已消费或超过 10 秒的 token
- **THEN** 节点返回 HTTP 401 并拒绝配对
- **AND** 已配对的其他 stream 不受影响

### Requirement: 转发数据使用按转发与 stream 派生的 AES 密钥加密

数据 WebSocket MUST 承载 AES-128-CBC-PKCS7 加密的文本帧，帧内容为 hex 密文；MUST NOT 传输明文业务数据。加密密钥 MUST 为：

`SHA-256(部署级 keys.key + "|" + access_key + "|" + stream_token)` 的前 16 个原始字节。

代理节点 MUST 使用自身 `keys.key`，后门 MUST 使用编译期 `config.KEY`；部署 MUST 保证两者一致。单帧明文上限 MUST 为 32 KiB，读取上限 MUST 为 1 MiB。解密失败、密文为空或不是合法块长度时 MUST 视为协议错误并关闭该 stream，MUST NOT 静默丢帧。

TCP 半关闭 MUST 通过数据 WS 上的明文哨兵 `vbfwd1:fin` 传播：一端读到 EOF 时发送 FIN，接收方对目标 `CloseWrite()` 并继续接收反向数据；两个方向都结束、任一端报错或 WS 关闭时才释放 stream。单方向 FIN 后 MUST 设置兜底超时，避免半开流永久占用。

#### Scenario: 明文不出现在数据通道

- **WHEN** 外部客户端通过转发发送业务字节
- **THEN** 代理节点与后门之间的数据 WS 帧为 hex 密文
- **AND** 只有持有部署级 keys.key 与 stream token 的一方能解密

#### Scenario: 半关闭传播

- **WHEN** 外部客户端发送完请求后关闭写方向
- **THEN** 代理节点发送 `vbfwd1:fin`，后门对目标执行 CloseWrite
- **AND** 目标仍可通过反向通道返回响应，响应完整到达外部客户端后 stream 释放

#### Scenario: 畸形密文

- **WHEN** 数据 WS 收到非法 hex、非块长度整数倍或非法 padding 的帧
- **THEN** 节点关闭该 stream 与对应外部连接
- **AND** 不把空明文写入 TCP，不影响其他 stream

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

代理节点 MUST 提供 `GetForwardTask`：对 active 且当前控制隧道未连接的转发，返回可重新下发的四段任务内容 `控制WS地址|16位转发key|目标地址|转发ID`；对 closed、bind_error 或已连接转发 MUST 返回失败与可读原因。master MUST 仅在操作员显式点击「重新下发」时调用，并 MUST NOT 把返回内容写入日志、审计或浏览器响应。

#### Scenario: 后门进程重启后重新下发

- **WHEN** 主机上的后门进程重启，代理节点显示「等待后门」且操作员点击重新下发
- **THEN** master 取回任务内容并经主机所属监听器节点重发 0xB5
- **AND** 后门使用同一 key 重连，转发恢复，监听端口不变

#### Scenario: 隧道在线时拒绝重新下发

- **WHEN** 转发已处于 forwarding 状态时操作员点击重新下发
- **THEN** master 返回失败并提示隧道已建立
- **AND** 不产生重复的 0xB5 任务

### Requirement: master 编排、失败回滚与主机校验

master MUST 在创建前校验：代理节点存在且 kind 为 `proxy`；主机存在且在线；`Registry.Locate(host_id)` 的结果与请求携带的监听器节点一致；端口、target 与备注合法。校验通过后 master MUST 生成 `forward_id`、调用 CreateForward、组 0xB5 内容并经主机所属 http_bind_worker 下发。任一后续步骤失败时 master MUST 调用 RemoveForward 清理已创建的转发，并 MUST 向操作员返回可读错误；清理也失败时错误信息 MUST 包含遗留的 forward_id 以便人工处理。

创建与删除接口 MUST 仅允许 admin；关闭与备注 MAY 允许已登录操作员。列表 MUST 按所选代理节点实时查询，MUST 返回监听地址、目标、关联主机、监听器节点、状态、连接数、流量、时间、备注与 last_error，MUST NOT 返回 access_key 或控制 WS 地址。

#### Scenario: 创建成功

- **WHEN** admin 选择在线主机、代理节点、监听器节点、端口与目标并提交
- **THEN** master 完成 CreateForward 与 0xB5 下发，返回 forward_id、监听地址与状态
- **AND** 响应中不包含 access_key 或控制 WS 地址

#### Scenario: 0xB5 下发失败回滚

- **WHEN** CreateForward 成功但主机所属监听器节点下发 0xB5 失败
- **THEN** master 调用 RemoveForward 删除刚创建的转发
- **AND** 返回下发失败原因，不留下监听端口或记录

#### Scenario: 主机离线或监听器不匹配

- **WHEN** 主机不在线，或主机实际归属的监听器节点与页面选择不一致
- **THEN** master 在调用 CreateForward 前拒绝
- **AND** 代理节点不产生任何记录或端口绑定

### Requirement: 代理转发操作落审计且敏感凭证不出现在日志与响应

master MUST 为创建、关闭、删除、备注与重新下发写入执行日志，记录 MUST 包含操作人、来源地址、代理节点、主机标识、监听端口与目标，以及成功与否；只读的转发列表查询 MUST NOT 写入执行日志。

执行日志、系统日志、任务摘要、任务内容脱敏结果与任何面向浏览器的响应 MUST NOT 包含 16 位转发 key、控制 WS 地址或代理节点接入密钥。0xB5 任务内容的 ws 地址与 key 段 MUST 在执行日志展示时替换为掩码；target 与转发 ID MAY 保留。代理节点 MUST NOT 记录包含 key 查询串的请求日志。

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
