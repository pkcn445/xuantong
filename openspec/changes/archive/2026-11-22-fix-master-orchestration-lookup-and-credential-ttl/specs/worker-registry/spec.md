# Spec Delta

## MODIFIED Requirements

### Requirement: 主机归属按需解析并在失效后重新扫描

master MUST 维护主机到其所属 http_bind_worker 的归属映射，缓存命中时 MUST 直接返回归属节点；缓存未命中时 MUST 按需查询台账中的 http 类型节点以确定该主机归属，并把查询结果写入映射；主机被删除或对应 http_bind_worker 从台账移除时 MUST 清除相关映射。

归属解析 MUST 受调用方请求的 deadline 约束：MUST NOT 以「每节点固定超时 × 节点数」的方式无界等待，单台不可达节点 MUST NOT 耗尽本次请求的时间预算。master MUST 并发查询各 http 类型节点，MUST NOT 让台账顺序决定整体解析耗时；单节点查询 MUST 设有独立上限。

master MUST 区分两种解析失败：「所有 http 类型节点均不可达」与「有节点应答但不持有该主机」，两者 MUST 返回可区分的错误，MUST NOT 把节点不可达报成主机不存在。

节点明确应答「不持有该主机」时，master MUST 清除该主机的归属映射并重新解析，MUST NOT 依据被证伪的映射继续转发任务。

#### Scenario: master 重启后首次查询主机归属

- **WHEN** master 重启后首次收到针对某主机的命令请求，且归属映射为空
- **THEN** master 向台账中的 http 类型节点查询该主机，找到后记录归属并把命令转发给该节点

#### Scenario: 主机被删除

- **WHEN** 某台主机被从其所属 http_bind_worker 上删除
- **THEN** master 清除该主机与节点之间的归属映射
- **AND** 后续针对该主机的请求不再命中缓存

#### Scenario: 不可达节点不拖垮整体解析

- **WHEN** 台账中有多个 http 类型节点，其中若干台不可达，而目标主机归属的节点可达
- **THEN** master 在本次请求的时间预算内完成归属解析并把命令转发给持有该主机的节点
- **AND** 解析耗时不随不可达节点的数量线性增长

#### Scenario: 节点不可达与主机不存在可区分

- **WHEN** 台账中的全部 http 类型节点均不可达，master 无法解析某台主机的归属
- **THEN** master 返回「节点不可达」语义的错误
- **AND** 该错误 MUST NOT 被表述为主机不存在

#### Scenario: 归属映射被证伪后重新解析

- **WHEN** master 依据归属映射把请求转发给某节点，而该节点明确应答不持有该主机
- **THEN** master 清除该主机的归属映射并重新解析归属
- **AND** 重新解析到持有该主机的节点后，把请求转发给该节点
