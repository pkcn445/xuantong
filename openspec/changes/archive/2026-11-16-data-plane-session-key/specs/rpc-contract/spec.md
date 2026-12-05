# Spec Delta

## MODIFIED Requirements

### Requirement: worker 状态应答声明节点能力特征

节点的 `meta_json` MUST 支持 `features` 字符串数组作为能力特征声明;http 节点的塑形配置远程下发能力以 `profile_push` 标识,文件节点与终端节点的数据面会话密钥能力以 `dp_key_v1` 标识。`features` 属 additive 字段,旧 master MUST 能安全忽略未知取值。master MUST 把 `features` 随 meta_json 原样落台账并在节点列表接口中透出,前端与 MCP 执行器 MUST 以台账中的声明作为能力判据;未声明时 MUST NOT 调用对应可选方法并给出未升级提示。

#### Scenario: 声明随台账流转

- **WHEN** 添加或探活一个上报 features 的 http 节点
- **THEN** 台账 meta_json 保存 features,节点列表接口透出
- **AND** 未重新探活前升级节点不会让声明自动出现

#### Scenario: 未声明即 fail-closed

- **WHEN** 操作员或 MCP 对未声明 profile_push 的节点发起塑形配置读取或下发
- **THEN** 前端隐藏编辑入口、MCP 执行器返回未升级失败
- **AND** 不产生对节点的无效 RPC 或台账污染

#### Scenario: 数据面会话密钥能力声明

- **WHEN** 支持数据面会话密钥的文件节点或终端节点应答节点状态
- **THEN** 其 meta_json 的 features MUST 含 dp_key_v1
- **AND** 不支持的旧节点 MUST NOT 携带该标识

## ADDED Requirements

### Requirement: 主机信息增加数据面密钥就绪状态字段

`HostInfoMsg` MUST 增加 additive 字段 `dp_key_ready`,用于表示该主机后门当前是否已持有数据面会话密钥。http_bind_worker MUST 把后门上报的就绪状态落库并经 `GetHostInfo` 透出;后门未上报该状态时 MUST 返回 false,master MUST 据此判定该主机需要补发设置数据面密钥任务。

#### Scenario: 就绪状态透出

- **WHEN** 已持有数据面会话密钥的后门上报主机信息
- **THEN** worker MUST 把该状态写入主机记录
- **AND** `GetHostInfo` MUST 在 `dp_key_ready` 字段返回 true

#### Scenario: 旧后门无状态字段

- **WHEN** 旧后门上线且主机信息不含就绪状态
- **THEN** `GetHostInfo` MUST 返回 false
- **AND** master MUST NOT 据此向该主机下发设置数据面密钥任务

### Requirement: 终端会话请求支持数据面密钥模式

`CreateSessionReq` MUST 增加 additive 字段 `data_key_mode`,取值区分会话密钥模式与存量共享密钥模式,缺省 MUST 为存量共享密钥模式。`CreateSessionRsp` MUST 返回的后门侧密钥 MUST 与所请求的模式一致:会话密钥模式返回 32 个十六进制字符的密钥,存量共享密钥模式返回 16 个字符的密钥。旧 master 不携带该字段时,pty_worker MUST 以存量共享密钥模式铸发密钥。

#### Scenario: 会话密钥模式铸发

- **WHEN** master 以会话密钥模式请求建立会话
- **THEN** pty_worker MUST 铸发 32 个十六进制字符的后门侧密钥
- **AND** 该会话的后门侧帧 MUST 以该密钥加解密

#### Scenario: 缺省保持存量行为

- **WHEN** 请求未携带数据面密钥模式
- **THEN** pty_worker MUST 以存量共享密钥模式铸发密钥
- **AND** 后门侧帧 MUST 继续以部署级通讯密钥加解密
