# Spec Delta

## MODIFIED Requirements

### Requirement: 控制面报文使用会话密钥与伪装信封

控制面报文 MUST 使用 profile 指定的 beacon id 请求头与请求/响应信封字段名。请求载荷 MUST 为 AES-256-GCM 密封的 JSON，明文包含时间戳，AEAD nonce 随密文传输，并绑定操作、方向与 beacon_id 作为 AAD。会话密钥 MUST 由 Beacon 用加密随机数生成并通过 RSA-OAEP 交给监听器。服务端 MUST 校验 GCM、时间戳窗口与 nonce 未重放；失败时 MUST NOT 返回任何任务内容。

#### Scenario: 心跳请求携带加密信封

- **WHEN** 后门向控制面下标 1 发起心跳
- **THEN** 请求 MUST 携带 profile 指定的 beacon id 头
- **AND** 数据字段 MUST 为使用本主机会话密钥密封的密文
- **AND** 响应中的任务载荷 MUST 以同一会话密钥密封回传

#### Scenario: 重放或篡改被拒绝

- **WHEN** 服务端收到相同 nonce 的重放请求，或密文/AAD 被篡改
- **THEN** 服务端 MUST 拒绝该请求
- **AND** MUST NOT 下发任务或改变主机状态

#### Scenario: 会话密钥无效时不泄露内容

- **WHEN** 请求无法用已知会话密钥解开
- **THEN** 控制面 MUST 返回 profile 定义的会话失效状态
- **AND** MUST NOT 返回任何任务内容

## REMOVED Requirements

### Requirement: 上线为两阶段握手且主机标识即会话密钥

**Reason**: 控制面改为 profile 驱动的 RSA-OAEP 握手与 AES-256-GCM 载荷，主机标识改为稳定 `beacon_id`；旧共享密钥握手不再接受。

**Migration**: 升级后必须重新生成并部署全部载荷；旧载荷不再上线。旧主机行保留但不再可用，由操作员手工清理。

## ADDED Requirements

### Requirement: 上线为两阶段握手且主机标识为稳定 beacon_id

上线 MUST 是两阶段握手：Beacon 生成 32-byte 会话密钥并通过 RSA-OAEP 交给监听器；随后用该密钥密封主机信息上报。监听器 MUST 以 `beacon_id` 作为主机 ID，MUST 校验请求头与载荷中的 beacon_id 一致。同一 beacon_id 重复上线 MUST 更新既有记录并保留人工备注。

#### Scenario: 首次上线的两阶段

- **WHEN** 后门向控制面下标 0 发起 RSA 握手
- **THEN** 监听器 MUST 解出会话密钥并将其登记为待确认
- **AND** 后门用该密钥密封主机信息再次上报时 MUST 落库并返回上线成功

#### Scenario: beacon_id 不一致

- **WHEN** 上线载荷中的 beacon_id 与请求头不一致
- **THEN** 监听器 MUST 拒绝上线
- **AND** MUST NOT 插入或更新主机记录

#### Scenario: 重复上线不产生重复记录

- **WHEN** 同一 beacon_id 再次上报主机信息
- **THEN** 监听器 MUST 更新既有主机记录
- **AND** MUST NOT 插入第二行主机记录，人工备注 MUST 保留

### Requirement: 控制面挂载前缀可配置且路由形状不变

控制面 MUST 按 `profile.mount_prefix` 与 `profile.transport.method` 挂载 5 条业务路由；下标 4 MUST 保持未挂载。6 条路由值 MUST 仍为 `/<随机前缀>/<uuid>`，MUST NOT 因 profile 改变路由条数或下标语义。未匹配路由 MUST 继续返回伪装拦截页。

#### Scenario: 自定义挂载前缀

- **WHEN** profile 将 mount prefix 设为 `/assets/v2`
- **THEN** 5 条业务路由 MUST 可在 `/assets/v2/<随机前缀>/<uuid>` 访问
- **AND** 路由数组条数 MUST 仍为 6，下标语义不变

#### Scenario: 下标 4 保持未挂载

- **WHEN** 客户端访问控制面下标 4 的路由
- **THEN** 该路由 MUST 按未匹配路由返回伪装拦截页
- **AND** MUST NOT 承载任何业务

#### Scenario: 未匹配路由返回伪装页

- **WHEN** 客户端访问未注册的路径
- **THEN** 响应 MUST 为伪装的安全狗拦截页
- **AND** MUST NOT 暴露路由不存在或控制面身份

### Requirement: 控制面载荷防重放与时钟窗口

服务端 MUST 拒绝时间戳超出 profile 窗口的载荷，MUST 拒绝同一会话内已使用的 nonce。nonce 缓存 MUST 有 TTL 与容量上限。服务端 MUST 不因拒绝重放而改变主机会话或任务队列状态。

#### Scenario: 时间戳超出窗口

- **WHEN** 载荷时间戳与服务器时间相差超过 `profile.crypto.timestamp_skew_seconds`
- **THEN** 服务端 MUST 拒绝该请求
- **AND** MUST NOT 下发任务

#### Scenario: nonce 重复

- **WHEN** 同一会话重复提交已使用过的 nonce
- **THEN** 服务端 MUST 拒绝该请求
- **AND** nonce 缓存 MUST 在 TTL 或容量上限内清理

#### Scenario: 拒绝不改变状态

- **WHEN** 服务端因重放、时钟窗口或 GCM 校验失败拒绝请求
- **THEN** 主机会话、在线状态与任务队列 MUST 保持不变
- **AND** 响应 MUST NOT 泄露会话密钥或任务内容
