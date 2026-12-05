# Spec Delta

## MODIFIED Requirements

### Requirement: 调用结果写回台账用于呈现节点可用性

master MUST 在每次面向 worker 的调用结束后把结果写回该节点台账。判定 MUST 区分两类结果：

- **节点已应答**：节点对本次请求作出了应答——包括业务失败（`Ack{ok:false}`）与以 gRPC 状态码形式返回的业务结果（`NOT_FOUND`、`INVALID_ARGUMENT`、`FAILED_PRECONDITION`、`ALREADY_EXISTS`、`PERMISSION_DENIED`、`RESOURCE_EXHAUSTED`、`UNIMPLEMENTED`、`INTERNAL` 等）。此时 master MUST 刷新该节点的最后成功时间并保持失败原因为空，MUST NOT 改变节点的在线状态。
- **通信失败**：master 未能与节点完成这一次请求——传输层失败（`UNAVAILABLE`、`DEADLINE_EXCEEDED`、`CANCELED`）、身份校验失败（`UNAUTHENTICATED`）与非 status 错误（`UNKNOWN`）。此时 master MUST 记录失败原因原文。

判定 MUST 采用「默认已应答」：除通信失败集合之外的一切错误码 MUST 视为节点已应答。新增的 gRPC 状态码 MUST 默认落在已应答一侧，通信失败集合 MUST 以显式枚举维护，MUST NOT 依赖「枚举所有业务结果码」的白名单。

master MUST NOT 因为调用了节点未实现的可选方法（`UNIMPLEMENTED`）而把该节点标记为离线——可选能力探测失败是能力缺失，不是节点故障。master MUST NOT 因为单次响应超出收包上限（`RESOURCE_EXHAUSTED`）而把该节点标记为离线。

节点列表 MUST 依据失败原因是否为空呈现节点在线状态与离线原因。

#### Scenario: 调用失败后节点列表显示离线原因

- **WHEN** master 调用某 http_bind_worker 失败（该节点已下线）
- **THEN** 台账中该节点的失败原因字段被写入本次错误信息
- **AND** 节点列表中该节点显示为离线并携带该失败原因

#### Scenario: 节点恢复后再次调用成功

- **WHEN** master 在节点恢复后再次调用同一 worker 并成功
- **THEN** 台账中该节点的失败原因被清空且最后成功时间被刷新
- **AND** 节点列表中该节点恢复为在线

#### Scenario: 业务结果不算节点故障

- **WHEN** master 调用某节点查询一个该节点不持有的对象，节点以 `NOT_FOUND` 应答
- **THEN** 台账中该节点的最后成功时间被刷新且失败原因保持为空
- **AND** 节点列表中该节点仍显示为在线

#### Scenario: 可选方法未实现不污染在线状态

- **WHEN** master 探测某节点的可选方法，节点以 `UNIMPLEMENTED` 应答
- **THEN** 台账中该节点的失败原因保持为空，在线状态不变

#### Scenario: 响应超出收包上限不算节点故障

- **WHEN** master 收到的响应超出客户端收包上限，调用以 `RESOURCE_EXHAUSTED` 结束
- **THEN** 台账中该节点的失败原因保持为空，在线状态不变
- **AND** 该响应体积 MUST NOT 大于客户端与服务端共同约定的收包上限
