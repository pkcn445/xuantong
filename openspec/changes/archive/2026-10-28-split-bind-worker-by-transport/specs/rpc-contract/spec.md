# Spec Delta

## ADDED Requirements

### Requirement: gRPC 服务按职责划分为四套

gRPC 契约 MUST 划分为四套服务并只承载本域职责：MasterService 由 master 实现、供 worker 注册与远程校验操作员令牌；HttpWorkerService 由 http_bind_worker 实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法；WebSocketWorkerService 由 websocket_bind_worker 实现、现阶段仅含状态查询，实时通道方法由后续提案扩展；FileWorkerService 由 fileworker 实现、供 master 与 http_bind_worker 读写对象、查询元数据与申请直传授权。任一服务 MUST NOT 代理其他服务的职责。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 需要向被控端投递文件
- **THEN** master 只编排任务内容与一次性令牌，实际字节流由被控端直连 fileworker
- **AND** worker 需要校验操作员令牌
- **THEN** worker 通过 MasterService 由 master 完成校验，worker 自身不持有用户库

#### Scenario: ws 服务面仅状态查询

- **WHEN** master 探活 websocket_bind_worker
- **THEN** 调用走 WebSocketWorkerService 的状态查询方法
- **AND** 该服务在本变更落地后不含其它方法

### Requirement: 终端会话请求按节点类型拒绝

master 收到操作员针对某主机的终端会话请求时 MUST 解析该主机的归属节点；归属节点类型为 http（或任何不具备终端会话服务的类型）时，MUST 以 Ack 失败返回携带可读原因的提示，MUST NOT 向该节点发起终端相关 RPC，MUST NOT 为其创建终端会话任务。前端终端入口 MUST 保留并把该提示透出给操作员。

#### Scenario: 对 http 节点主机发起超级终端

- **WHEN** 操作员对归属 http_bind_worker 的主机点击超级终端
- **THEN** master 返回失败响应，消息说明该主机所属节点类型暂不支持超级终端
- **AND** master 不向该节点发起任何 RPC，也不下发 0xB3 任务

#### Scenario: 前端展示拒绝提示

- **WHEN** 终端请求被 master 以类型不支持拒绝
- **THEN** 前端终端入口保持可见并弹出该失败提示，不建立 WebSocket 连接

## MODIFIED Requirements

### Requirement: 三类调用的令牌归属相互独立

令牌归属 MUST 严格区分：worker 向 master 注册与远程校验操作员令牌 MUST 使用部署级共享的 rpc_token；master 调用某个 worker 的业务接口 MUST 使用该 worker 自己的接入密钥 access_key；http_bind_worker 向 fileworker 推送编译产物 MUST 使用部署级 rpc_token。master 的 gRPC 服务端 MUST 只接受部署级 rpc_token。

#### Scenario: master 调 worker 与 http_bind_worker 推产物各带各的令牌

- **WHEN** master 拨号调用某 http_bind_worker 的命令下发接口
- **THEN** 该请求携带的是这个 http_bind_worker 自己的 access_key，而非部署级 rpc_token
- **AND** http_bind_worker 把编译产物推送到 fileworker
- **THEN** 该请求携带的是部署级 rpc_token

### Requirement: worker 服务端接受双令牌且任一匹配即放行

worker 的 gRPC 服务端 MUST 同时接受自身 access_key 与部署级 rpc_token 两个令牌，任一匹配即放行，以同时支持 master 的按需调用与对等 worker 的调用。两个令牌都为空时 MUST 不做校验，且该情形仅允许用于本机调试。

#### Scenario: 两种来源的调用都被放行

- **WHEN** http_bind_worker 收到携带部署级 rpc_token 的对等调用
- **THEN** 调用被放行并正常执行
- **AND** 同一 worker 收到携带自身 access_key 的 master 调用
- **THEN** 调用同样被放行

### Requirement: master 侧调用按类别设置超时

master 侧的超时 MUST 按调用类别约定：命令下发与任务结果读取类 10 秒；主机查询、目录读取、备注与配置修改、文件元数据类 8 秒；植入物编译类 10 分钟。对象字节流的流式传输 MUST NOT 施加总超时，按实际传输时长推进。

#### Scenario: 命令类与编译类超时不同

- **WHEN** master 下发命令任务给被控端所属节点
- **THEN** 调用在 10 秒超时内等待 worker 的 Ack，超时即判为节点不可达
- **AND** master 请求生成后门或 shellcode
- **THEN** 调用超时放宽到 10 分钟以容纳本地编译流程

### Requirement: 对象读写走流式 RPC 并固定分片语义

FileWorkerService 的对象写入 MUST 使用客户端流式方法，调用方 MUST 以 512KB 为步长按固定偏移分片发送并在最后一片显式标记结束；对象读取 MUST 使用服务端流式方法逐块回传并在末块标记结束。写入 MUST 支持乱序偏移并以实际写入长度截断对象。流式传输 MUST NOT 施加总超时，按实际传输时长推进。

#### Scenario: 编译产物按分片推送到文件节点

- **WHEN** http_bind_worker 把编译产物推送到文件节点
- **THEN** 它以 512KB 为步长按偏移连续发送分片并在末片标记结束，文件节点据此得到完整对象
- **AND** 文件节点返回的对象信息中包含桶、对象 key 与实际大小

### Requirement: 调用结果回写台账的在线状态与离线原因

master 每次调用 worker 后 MUST 把结果写回台账：成功 MUST 刷新最近在线时间并清空离线原因，失败 MUST 把错误信息写入该节点的离线原因字段。台账列表 MUST 同时暴露最近在线时间与离线原因，供前端显示节点离线与原因。

#### Scenario: 超时后离线原因被写入、恢复后被清空

- **WHEN** master 拨号调用 http_bind_worker 的命令下发接口超过约定超时
- **THEN** 调用以 gRPC 错误失败，超时错误被写入该节点的台账离线原因
- **AND** 后续同节点调用成功
- **THEN** 台账的离线原因被清空且最近在线时间刷新为当前时刻

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 注册时 MUST 上报规范标识（如 http/v1、ws/v1、file/v1），master MUST 落库该标识并据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

#### Scenario: 规范标识上报与并行服务并存

- **WHEN** 某 worker 注册时上报规范标识 http/v1
- **THEN** master 台账中记录该标识并透出给控制台，当前实现按 worker 分类选定对应的服务实现，规范标识作为并行服务并存时的路由依据
- **AND** 未来引入破坏性变更的并行服务
- **THEN** 上报旧标识的 worker 仍可使用旧规范的服务，形成并存过渡期

## REMOVED Requirements

### Requirement: gRPC 服务按职责划分为三套

**Reason**: bind worker 按传输类型拆分（http_bind_worker + websocket_bind_worker 骨架）后，服务面从三套变为四套，且 C2WorkerService 更名 HttpWorkerService 并移除终端会话方法，原三套划分的职责表述不再成立。

**Migration**: 由本变更新增的「gRPC 服务按职责划分为四套」整体取代；服务更名与 CreatePtySession 移除的机读契约以 `pkg/proto/*.proto` 为准，语义说明同步修订 `docs/rpc-spec.md`。升级部署 MUST 三进程同版本替换，新旧规范无并存期。
