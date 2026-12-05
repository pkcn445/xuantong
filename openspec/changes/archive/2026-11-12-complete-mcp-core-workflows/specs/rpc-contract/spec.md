# Spec Delta

## ADDED Requirements

### Requirement: 任务下发应答携带稳定任务标识

`HttpWorkerService.SendCommand` 的 `Ack` MUST 新增 additive 字符串字段 `task_id`，成功入队时 MUST 返回该任务在任务日志中的 UUID，失败时留空。`task_id` MUST NOT 使用内部纳秒回写令牌（该令牌只用于后门结果回报的 `(host_id, token)` 精确回写，不外泄到 RPC 应答）。未实现该字段的旧 worker 返回空值，master MUST 把空值视为「标识不可用」的降级信号而非错误；字段新增 MUST NOT 改变服务名、旧字段编号或既有调用语义。

#### Scenario: 下发成功回传标识

- **WHEN** master 调用 `SendCommand` 且任务成功入队
- **THEN** `Ack.ok=true` 且 `task_id` 为该任务日志 UUID，master 侧工具响应可透出该标识

#### Scenario: 旧 worker 空值降级

- **WHEN** 旧 worker 应答 `Ack.ok=true` 但 `task_id` 为空
- **THEN** master 不视为失败，任务类接口按「标识不可用」降级，任务日志仍可按主机查询

### Requirement: 任务结果查询支持可选过滤

`GetTaskResults` 请求 MUST 新增 additive 可选过滤字段：`task_id`、`type`、`time_from`、`time_to`、`limit`、`offset`；携带过滤时 worker MUST 只返回匹配记录并按任务时间倒序稳定排序（同秒内按任务日志 ID 决定次序）。master MUST 对返回结果按相同条件二次过滤，兼容忽略新字段的旧 worker（旧 worker 返回全量，由 master 裁剪）。过滤字段 MUST NOT 改变无过滤调用既有行为。

#### Scenario: 按任务标识精确查询

- **WHEN** master 携带 `host_id` 与 `task_id` 调用 `GetTaskResults`
- **THEN** 新 worker 只返回该任务（若存在），响应不含其他任务内容

#### Scenario: 旧 worker 全量回传

- **WHEN** 旧 worker 忽略过滤字段并返回该主机全部任务
- **THEN** master 在本侧按 `task_id` 过滤后再使用，调用方可见行为与精确查询一致

#### Scenario: 分页与稳定排序

- **WHEN** 同一主机同秒存在多条任务且调用方带 `limit/offset` 翻页
- **THEN** 各页之间不重不漏，多次调用同一页结果次序一致
