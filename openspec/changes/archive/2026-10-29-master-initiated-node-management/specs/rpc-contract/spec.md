# Spec Delta

## REMOVED Requirements

### Requirement: worker 只在启动时注册一次

**Reason**: 节点纳管改为 master 主动发起，worker 不再注册；台账由操作员在前端添加节点时写入。

**Migration**: 升级 worker 后无需配置 master 地址；在 master 前端“节点管理”中输入节点 IP、gRPC 端口与终端输出的 16 位密钥完成添加。旧 worker 的注册请求会收到失败说明，需升级二进制。

## MODIFIED Requirements

### Requirement: 三类调用的令牌归属相互独立

令牌归属 MUST 严格区分：worker 远程校验操作员令牌 MUST 使用部署级共享的 rpc_token；master 调用某个 worker 的业务接口 MUST 使用该 worker 自己的接入密钥 access_key，该密钥由操作员在添加节点时录入；http_bind_worker 向 fileworker 推送编译产物 MUST 使用部署级 rpc_token。master 的 gRPC 服务端 MUST 只接受部署级 rpc_token。

#### Scenario: master 调 worker 与 http_bind_worker 推产物各带各的令牌

- **WHEN** master 拨号调用某 http_bind_worker 的命令下发接口
- **THEN** 该请求携带的是这个 http_bind_worker 自己的 access_key，而非部署级 rpc_token
- **AND** http_bind_worker 把编译产物推送到 fileworker
- **THEN** 该请求携带的是部署级 rpc_token

#### Scenario: 添加节点时录入的密钥成为 master 调用凭据

- **WHEN** 操作员在添加节点时输入某节点终端输出的 16 位接入密钥
- **THEN** master 用该密钥完成添加时的鉴权，并以密文形式落库
- **AND** 后续 master 调用该节点时使用该密钥解密后的明文作为 Bearer 令牌

### Requirement: gRPC 服务按职责划分为四套

gRPC 契约 MUST 划分为四套服务并只承载本域职责：MasterService 由 master 实现、仅供 worker 远程校验操作员令牌，其注册方法 MUST 标记为废弃并在收到注册请求时返回失败说明且 MUST NOT 写台账；HttpWorkerService 由 http_bind_worker 实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法；WebSocketWorkerService 由 websocket_bind_worker 实现、现阶段仅含状态查询，实时通道方法由后续提案扩展；FileWorkerService 由 fileworker 实现、供 master 与 http_bind_worker 读写对象、查询元数据与申请直传授权。任一服务 MUST NOT 代理其他服务的职责。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 需要向被控端投递文件
- **THEN** master 只编排任务内容与一次性令牌，实际字节流由被控端直连 fileworker
- **AND** worker 需要校验操作员令牌
- **THEN** worker 通过 MasterService 由 master 完成校验，worker 自身不持有用户库

#### Scenario: ws 服务面仅状态查询

- **WHEN** master 探活 websocket_bind_worker
- **THEN** 调用走 WebSocketWorkerService 的状态查询方法
- **AND** 该服务在本变更落地后不含其它方法

#### Scenario: 旧 worker 的注册请求被拒绝

- **WHEN** 未升级的 worker 二进制向 MasterService 发起注册调用
- **THEN** master 返回失败响应并说明注册已停用、需在前端添加节点
- **AND** master 台账 MUST NOT 因该请求新增或修改任何记录

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 的规范标识（如 http/v1、ws/v1、file/v1）MUST 在 master 添加节点时通过状态查询获得并落库，master MUST 据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

#### Scenario: 规范标识上报与并行服务并存

- **WHEN** master 添加某节点时，其状态应答中的规范标识为 http/v1
- **THEN** master 台账中记录该标识并透出给控制台，当前实现按发现到的节点类型选定对应的服务实现
- **AND** 未来引入破坏性变更的并行服务
- **THEN** 添加时上报旧标识的 worker 仍可使用旧规范的服务，形成并存过渡期

## ADDED Requirements

### Requirement: worker 状态查询返回节点身份与公开端点信息

worker 的 GetStatus MUST 返回节点名称、类型、规范标识、版本与 `meta_json`。`meta_json` MUST 为 JSON 文本：http 节点包含 `public_addr` 与 6 条控制面路由；file 节点包含 `api_addr`、`public_addr_api`、`public_addr_beacon` 与 7 条数据面路由；ws 节点为空对象。master MUST 仅依赖该应答完成添加节点时的类型与公开端点发现。

#### Scenario: 添加 http 节点时取得公开端点

- **WHEN** master 向 http_bind_worker 请求 GetStatus
- **THEN** 应答包含节点名、`http` 类型、`http/v1` 规范标识、版本，以及含 public_addr 与 6 条 routes 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续生成后门时据此取回连地址与路由

#### Scenario: 添加 file 节点时取得公开端点

- **WHEN** master 向 fileworker 请求 GetStatus
- **THEN** 应答包含节点名、`file` 类型、`file/v1` 规范标识、版本，以及含 api_addr、public_addr_api、public_addr_beacon 与 7 条 routes 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续文件直传编排从台账读取数据面地址与路由

#### Scenario: ws 骨架返回空端点对象

- **WHEN** master 向 websocket_bind_worker 请求 GetStatus
- **THEN** 应答包含节点名、`ws` 类型、`ws/v1` 规范标识与版本
- **AND** meta_json 为空对象
