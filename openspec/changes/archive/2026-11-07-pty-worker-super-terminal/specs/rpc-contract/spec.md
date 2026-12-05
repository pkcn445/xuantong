# Spec Delta

## MODIFIED Requirements

### Requirement: gRPC 服务按职责划分为四套

gRPC 契约 MUST 划分为四套服务并只承载本域职责：MasterService 由 master 实现、仅供 worker 远程校验操作员令牌，其注册方法 MUST 标记为废弃并在收到注册请求时返回失败说明且 MUST NOT 写台账；HttpWorkerService 由 http_bind_worker 实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法（0xB3 对它只是普通任务中转）；PtyWorkerService 由 pty_worker 实现、供 master 状态查询与创建/关闭终端会话，会话凭证仅在该服务面铸发；FileWorkerService 由 fileworker 实现、供 master 与 http_bind_worker 读写对象、查询元数据与申请直传授权。任一服务 MUST NOT 代理其他服务的职责。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 需要向被控端投递文件
- **THEN** master 只编排任务内容与一次性令牌，实际字节流由被控端直连 fileworker
- **AND** worker 需要校验操作员令牌
- **THEN** worker 通过 MasterService 由 master 完成校验，worker 自身不持有用户库

#### Scenario: ws 服务面仅状态查询

- **WHEN** master 需要探活终端节点或编排终端会话
- **THEN** 原 WebSocketWorkerService 已随 websocket_bind_worker 骨架删除，终端职责面整体由 PtyWorkerService 承接（GetStatus / CreateSession / CloseSession）
- **AND** master 对已删除的 ws 服务不存在任何调用路径

#### Scenario: 旧 worker 的注册请求被拒绝

- **WHEN** 未升级的 worker 二进制向 MasterService 发起注册调用
- **THEN** master 返回失败响应并说明注册已停用、需在前端添加节点
- **AND** master 台账 MUST NOT 因该请求新增或修改任何记录

## REMOVED Requirements

### Requirement: 终端会话请求按节点类型拒绝

**Reason**: 终端通道不再依赖主机归属节点的传输能力——HTTP 轮询的植入端可对独立 pty 节点发起出站 WebSocket 连接，按节点类型预检拒绝的整个前提（终端必须由 ws 传输控制面承载）已不成立，该 requirement 连同 websocket_bind_worker 骨架一并被 pty-terminal 能力的编排契约取代。
**Migration**: `/api/v1/c2/pty` 接口按 pty-terminal 的「master 跨节点编排终端会话」实现：任何归属 http 监听器节点的在线主机均可发起；无可用 pty 节点、主机离线或归属解析失败时返回可读错误。
