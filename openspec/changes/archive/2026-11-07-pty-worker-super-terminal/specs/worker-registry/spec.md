# Spec Delta

## ADDED Requirements

### Requirement: pty_worker 以终端节点类型接入纳管

pty_worker 进程 MUST 以 worker 类型 `pty` 与规范标识 `pty/v1` 暴露 gRPC 服务，由操作员经 IP、端口与 16 位接入密钥添加后进入台账；master MUST 在添加时经状态查询自动发现其类型、实例名、版本与终端端点公开地址并落库。该进程 MUST 遵循统一连接模型：启动不注册、无周期心跳、按需探活；进程未运行时仅表现为该节点探活失败，MUST NOT 影响其他 worker 的添加与调用。

#### Scenario: pty 节点添加后入册并可探活

- **WHEN** 操作员在节点管理中添加一个运行中的 pty_worker
- **THEN** master 台账出现类型 `pty`、规范标识 `pty/v1` 的节点记录，携带其终端端点公开地址
- **AND** 操作员探活该节点时，master 按需拨号其状态查询接口并返回实时状态

#### Scenario: pty 节点离线不影响其他节点

- **WHEN** pty_worker 进程停止运行
- **THEN** 该节点在节点列表中显示离线并携带探活失败原因
- **AND** http 与 file 类型节点的添加、调用与探活不受影响

### Requirement: 存量台账的 ws 类型记录一次性清理

master 升级启动时 MUST 把台账中既有的 `kind='ws'` 记录一次性删除；websocket_bind_worker 从未承载业务（仅状态查询骨架），其记录 MUST NOT 迁移为 `pty`（pty_worker 是新进程、持有新的接入密钥，需操作员重新添加）。清理 MUST NOT 影响其他类型记录，MUST NOT 产生重复记录。

#### Scenario: 升级后 ws 骨架记录消失

- **WHEN** master 从带 websocket_bind_worker 的版本升级启动，台账中存在 `kind='ws'` 的记录
- **THEN** 该记录被删除，http 与 file 类型记录保持原样
- **AND** 操作员添加 pty_worker 后以 `pty` 类型正常入册

## REMOVED Requirements

### Requirement: websocket_bind_worker 以最小骨架接入纳管

**Reason**: websocket_bind_worker 的唯一存在目的是承载超级终端实时通道；本变更把终端能力独立为 pty_worker，该骨架进程连同其 gRPC 服务（WebSocketWorkerService）与 `ws` 类型一并删除。
**Migration**: 部署侧停用并移除 websocket_bind_worker 及其配置；部署 pty_worker（首启自动生成 `pty_worker.json` 与 `key.txt`）并在前端按新密钥添加；master 启动时自动清理 ws 台账记录，无需人工清库。
