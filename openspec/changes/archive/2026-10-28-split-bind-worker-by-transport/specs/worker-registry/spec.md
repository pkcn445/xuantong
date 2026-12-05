# Spec Delta

## ADDED Requirements

### Requirement: websocket_bind_worker 以最小骨架接入注册

websocket_bind_worker 进程 MUST 以 worker 类型 `ws` 与规范标识 `ws/v1` 向 master 注册；master MUST 接受该类型注册并落入台账。该进程 MUST 通过其 gRPC 服务提供状态查询接口供 master 按需探活，MUST NOT 提供后门回连监听或任何业务面（业务能力由后续提案扩展）。进程未运行时仅表现为该节点探活失败，MUST NOT 影响其他 worker 的注册与调用。

#### Scenario: ws 骨架注册入册并可探活

- **WHEN** websocket_bind_worker 首次启动并完成注册
- **THEN** master 台账出现类型 `ws`、规范标识 `ws/v1` 的节点记录
- **AND** 操作员探活该节点时，master 按需拨号其状态查询接口并返回实时状态

#### Scenario: ws 骨架离线不影响其他节点

- **WHEN** websocket_bind_worker 进程停止运行
- **THEN** 该节点在节点列表中显示离线并携带探活失败原因
- **AND** http 与 file 类型节点的注册、调用与探活不受影响

### Requirement: 存量台账的 c2 类型记录一次性迁移为 http

master 升级启动时 MUST 把台账中既有的 `kind='c2'` 记录一次性改写为 `http`，其规范标识 `c2/v1` 同步改写为 `http/v1`；迁移 MUST NOT 产生同实例名的重复记录，MUST NOT 清空既有接入密钥与备注。

#### Scenario: 升级后旧节点记录并入新类型

- **WHEN** master 从旧版本升级启动，台账中存在 `kind='c2'` 的节点记录
- **THEN** 该记录被改写为 `kind='http'`、规范标识 `http/v1`，实例名与接入密钥保持不变
- **AND** 同实例名的 http_bind_worker 重新注册时按联合键原地更新该记录而非新建第二条

## MODIFIED Requirements

### Requirement: worker 启动时向 master 注册一次并按固定间隔重试

worker 进程启动后 MUST 在后台向 master 发起一次注册调用；注册失败时 MUST 按固定 5 秒间隔重试直至成功，成功后 MUST 停止重试且 MUST NOT 再发起周期性注册（无周期心跳）。单次注册调用 MUST 在 10 秒内超时结束。

#### Scenario: http_bind_worker 启动时 master 尚未运行

- **WHEN** http_bind_worker 启动时向 master 发起注册，而 master 尚未监听或连接失败
- **THEN** http_bind_worker 记录本次失败原因，并在 5 秒后重新发起注册，持续重试直至成功
- **AND** 单次注册调用在 10 秒内超时后即结束该次尝试

#### Scenario: 注册成功后不再重复注册

- **WHEN** 某 worker 的一次注册调用被 master 接受
- **THEN** 该 worker 停止重试，在进程生命周期内不再向 master 发起周期性注册调用

### Requirement: 注册在后台进行且 worker 不依赖 master 存活即可自治

worker MUST 在独立的后台上下文中执行注册流程，注册未完成或持续失败时其控制面监听、gRPC 服务端与本地业务 MUST 照常可用；被控端心跳、取任务、回结果的链路 MUST NOT 产生任何指向 master 的 RPC。

#### Scenario: master 长时间不可达时 http_bind_worker 仍然工作

- **WHEN** master 宕机或尚未启动，而 http_bind_worker 已完成自身监听启动
- **THEN** http_bind_worker 持续接受后门回连、在本地派发任务并回写执行结果，不因注册失败而停止服务
- **AND** master 恢复后该 worker 的下一次重试注册自动成功并出现在 master 的节点台账中

### Requirement: master 按类型与实例名幂等更新 worker 台账

master MUST 以 worker 类型与实例名作为联合键对台账执行 upsert：已存在同键记录时 MUST 原地更新其拨号地址、接入密钥密文、公开端点信息、版本与规范标识并刷新最后成功时间，同时 MUST 清空该记录的历史失败原因；不存在时 MUST 新建记录。台账 MUST 持久化在 master 自身的数据库中，master 重启后 MUST NOT 丢失已注册节点。

#### Scenario: worker 更换监听地址后重启

- **WHEN** 某 http_bind_worker 更换 gRPC 拨号地址后重启并完成注册
- **THEN** master 台账中该类型的同实例名记录被原地更新为新地址，不产生第二条重复记录
- **AND** 该记录上的历史失败原因被清空

#### Scenario: master 重启后节点台账仍在

- **WHEN** master 进程重启
- **THEN** 先前注册的 http_bind_worker 与 fileworker 记录仍可从台账中列出
- **AND** 台账中的接入密钥密文仍可解密并用于后续拨号

### Requirement: worker 上报规范标识作为版本路由依据

worker MUST 在注册时上报自身的规范标识：http_bind_worker 上报 `http/v1`、websocket_bind_worker 上报 `ws/v1`、fileworker 上报 `file/v1`；master MUST 将该标识持久化到台账并在节点列表中透出。master MUST 按 worker 类型选择对应的服务接口发起调用（http 调用 HttpWorkerService、ws 调用 WebSocketWorkerService、file 调用 FileWorkerService），MUST NOT 因规范标识取值不同而改变已注册节点的可调用性；破坏性协议演进 MUST 采用新增并行服务的方式实现，旧规范 MUST 保留过渡期。

#### Scenario: 两类 worker 上报不同规范标识

- **WHEN** http_bind_worker 以 `http/v1`、websocket_bind_worker 以 `ws/v1`、fileworker 以 `file/v1` 完成注册
- **THEN** master 台账分别记录各记录的规范标识，节点列表按节点展示各自的规范标识
- **AND** master 对 http 类型节点调用 HttpWorkerService、对 ws 类型节点调用 WebSocketWorkerService、对 file 类型节点调用文件面服务

#### Scenario: 台账记录缺少规范标识

- **WHEN** 某 worker 注册时未上报规范标识
- **THEN** master 仍然登记该节点，节点列表中该节点的规范标识为空
- **AND** master 仍能按该节点类型正常调用它

### Requirement: master 对 worker 的每次调用按需拨号并用完即关

master MUST 为每一次面向 worker 的业务调用现场建立一条 gRPC 连接，调用结束后 MUST 立即关闭该连接；master MUST NOT 缓存或复用 worker 连接，也 MUST NOT 在没有业务请求时维持到 worker 的长连接。

#### Scenario: 连续两次下发命令

- **WHEN** master 先后两次向同一个 http_bind_worker 下发命令
- **THEN** 两次调用各自建立一条独立连接，并在各自返回后立即关闭
- **AND** master 侧不保留任何到该节点的常驻连接

#### Scenario: 调用过程中 worker 不可达

- **WHEN** master 拨号某 worker 但目标地址无法连通
- **THEN** 本次调用返回失败，连接被关闭且不残留未关闭的连接

### Requirement: 调用结果写回台账用于呈现节点可用性

master MUST 在每次面向 worker 的调用结束后把结果写回该节点台账：成功时 MUST 刷新最后成功时间并清空失败原因，失败时 MUST 记录失败原因原文；节点列表 MUST 依据失败原因是否为空呈现节点在线状态与离线原因。

#### Scenario: 调用失败后节点列表显示离线原因

- **WHEN** master 调用某 http_bind_worker 失败（该节点已下线）
- **THEN** 台账中该节点的失败原因字段被写入本次错误信息
- **AND** 节点列表中该节点显示为离线并携带该失败原因

#### Scenario: 节点恢复后再次调用成功

- **WHEN** master 在节点恢复后再次调用同一 worker 并成功
- **THEN** 台账中该节点的失败原因被清空且最后成功时间被刷新
- **AND** 节点列表中该节点恢复为在线

### Requirement: 主机归属按需解析并在失效后重新扫描

master MUST 维护主机到其所属 http_bind_worker 的归属映射，缓存命中时 MUST 直接返回归属节点；缓存未命中时 MUST 按需遍历已注册的 http 类型节点查询该主机，并把查询结果写入映射；主机被删除或对应 http_bind_worker 从台账移除时 MUST 清除相关映射。

#### Scenario: master 重启后首次查询主机归属

- **WHEN** master 重启后首次收到针对某主机的命令请求，且归属映射为空
- **THEN** master 依次向已注册的 http 类型节点查询该主机，找到后记录归属并把命令转发给该节点

#### Scenario: 主机被删除

- **WHEN** 某台主机被从其所属 http_bind_worker 上删除
- **THEN** master 清除该主机与节点之间的归属映射
- **AND** 后续针对该主机的请求不再命中缓存
