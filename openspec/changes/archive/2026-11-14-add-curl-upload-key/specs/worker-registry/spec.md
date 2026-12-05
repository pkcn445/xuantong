# Spec Delta

## MODIFIED Requirements

### Requirement: 添加节点时自动发现规范标识作为版本路由依据

master MUST 在添加节点时通过状态查询自动获取并持久化规范标识：http_bind_worker 为 `http/v1`、pty_worker 为 `pty/v1`、fileworker 为 `file/v2`、nc_worker 为 `nc/v1`、proxy_worker 为 `proxy/v1`，并在节点列表中透出该标识。master MUST 按节点类型选择对应的服务接口发起调用（http 调用 HttpWorkerService、pty 调用 PtyWorkerService、file 调用 FileWorkerService、nc 调用 NcWorkerService、proxy 调用 ProxyWorkerService），MUST NOT 因规范标识取值不同而改变已添加节点的可调用性；破坏性协议演进 MUST 采用新增并行服务的方式实现，旧规范 MUST 保留过渡期。

节点升级后其规范标识的变化 MUST 通过探活刷新回台账；master MUST NOT 依据本地缺省值覆盖节点自述的规范标识。

#### Scenario: 添加节点时分别发现规范标识

- **WHEN** 操作员分别添加一个 http_bind_worker、一个 pty_worker、一个 fileworker、一个 nc_worker 与一个 proxy_worker
- **THEN** master 台账分别记录 `http/v1`、`pty/v1`、`file/v2`、`nc/v1`、`proxy/v1`，节点列表按节点展示各自的规范标识
- **AND** master 分别调用 HttpWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService

#### Scenario: 台账记录缺少规范标识

- **WHEN** 某 worker 的状态应答中规范标识为空
- **THEN** master 仍然登记该节点，节点列表中该节点的规范标识为空
- **AND** master 仍能按发现的节点类型正常调用它

#### Scenario: 文件节点升级后探活刷新规范标识

- **WHEN** 操作员升级某个 file 节点到自述 `file/v2` 的版本并对其执行探活
- **THEN** master 台账中该节点的规范标识刷新为 `file/v2`
- **AND** 该节点在未探活前仍保留旧的规范标识，master 不擅自改写
