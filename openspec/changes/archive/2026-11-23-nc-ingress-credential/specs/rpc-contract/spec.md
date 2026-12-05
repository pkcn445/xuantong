# Spec Delta

## MODIFIED Requirements

### Requirement: gRPC 服务按职责划分为五套

gRPC 契约 MUST 划分为五套服务并只承载本域职责：ListenerWorkerService 由监听器节点实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法（0xB3/0xB5 对它只是普通任务中转）；PtyWorkerService 由 pty_worker 实现、供 master 状态查询与创建/关闭终端会话，pty 会话凭证仅在该服务面铸发；FileWorkerService 由 fileworker 实现、供 master 与监听器节点读取对象、查询元数据与申请直传授权；NcWorkerService 由 nc_worker 实现、供 master 管理 nc 反弹主机与铸发操作员终端凭证、反弹接入凭据，nc 终端凭证与反弹接入凭据仅在该服务面铸发；ProxyWorkerService 由 proxy_worker 实现、供 master 管理端口转发、铸发 16 位转发 key 与外部客户端凭据并重新下发任务内容，转发 key 与外部客户端凭据仅在该服务面铸发。任一服务 MUST NOT 代理其他服务的职责。master MUST NOT 实现任何供 worker 调用的 gRPC 服务，MUST NOT 监听进程间 gRPC 端口。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 编排一次文件投递
- **THEN** 字节流在被控端与文件节点之间直接流动，master 只传递地址与一次性凭据

#### Scenario: ws 服务面仅状态查询

- **WHEN** 节点以历史 ws 类别被纳管
- **THEN** 该记录被一次性清理，不保留任何服务面

#### Scenario: NC 终端凭证与数据面职责分离

- **WHEN** master 为 nc 反弹主机铸发操作员终端凭证
- **THEN** 凭证只经 NcWorkerService 铸发，nc 数据面不承载该职责

#### Scenario: 代理转发凭证与数据面职责分离

- **WHEN** master 创建端口转发
- **THEN** 转发凭证只经 ProxyWorkerService 铸发

#### Scenario: 监听器契约不约束后门交互方式

- **WHEN** 第三方实现监听器节点
- **THEN** 其与后门的交互方式由实现者自定，master 不感知

#### Scenario: 旧 worker 的注册请求被拒绝

- **WHEN** 未升级的 worker 二进制向 master 发起注册调用
- **THEN** master 不提供任何接受 worker 调用的 gRPC 服务端，该调用无处可去
- **AND** master 台账 MUST NOT 因该请求新增或修改任何记录

#### Scenario: master 不再暴露进程间 gRPC 服务端

- **WHEN** 检查 master 的监听面
- **THEN** master 只有控制台 HTTP 面，不存在任何接受 worker 调用的 gRPC 监听
