# Spec Delta

## ADDED Requirements

### Requirement: BOF 入口调用必须有时间上限

加载器 MUST 在调用 BOF 入口时设置时间上限（默认 300 秒），并在独立于主流程的线程上调用入口。超过上限时加载器 MUST 放弃等待、MUST 丢弃该 BOF 后续产生的输出、MUST 回报包含超时原因与上限值的结果，MUST NOT 让任务永久挂起。被放弃的线程与镜像内存 MUST NOT 被回收，与「镜像不主动释放」的既有设计一致。

#### Scenario: 入口超时被放弃

- **WHEN** BOF 入口在时间上限内未返回
- **THEN** 加载器 MUST 放弃等待并结束该任务
- **AND** MUST 回报包含超时原因与上限值的结果
- **AND** 该 BOF 之后产生的输出 MUST 被丢弃，MUST NOT 计入后续任务的结果

#### Scenario: 超时后仍可执行后续 BOF

- **WHEN** 某个 BOF 入口超时被放弃后收到新的 BOF 任务
- **THEN** 加载器 MUST 接受并执行新的 BOF 任务
- **AND** MUST NOT 继续以「另一个 BOF 正在执行」拒绝后续任务

## MODIFIED Requirements

### Requirement: 异步回调生命周期与并发

入口返回前注册的回调 SHALL 使镜像保持常驻；加载器 MUST 等待至多 60 秒聚合异步输出，超时 MUST 返回已收集输出并提示后续输出不再回传。同一后门同一时刻 MUST 只允许一个活跃 BOF，其余 BOF 任务 MUST 立即回报“另一个 BOF 正在执行”；入口调用超时被放弃时 MUST 释放该占用，使后续 BOF 任务仍可执行——此时被放弃的 BOF 仍可能在后台运行，加载器 MUST NOT 把它产生的输出计入任何任务结果。

#### Scenario: 异步输出聚合

- **WHEN** BOF 在入口返回前注册回调，并在另一个线程中延迟输出后注销
- **THEN** 加载器 MUST 在注销前收集输出并在任务结果中返回
- **AND** MUST 保持镜像内存有效直到注销

#### Scenario: 异步超时

- **WHEN** BOF 在 60 秒内未注销回调
- **THEN** 加载器 MUST 返回已收集输出与超时提示
- **AND** MUST 允许后续 BOF 任务继续执行

#### Scenario: 并发 BOF 被拒绝

- **WHEN** 前一个 BOF 仍在执行或等待回调时收到新的 BOF 任务
- **THEN** 新任务 MUST 立即回报“另一个 BOF 正在执行，请稍后重试”
- **AND** MUST NOT 并发执行两个入口

#### Scenario: 入口超时释放占用

- **WHEN** 前一个 BOF 的入口调用超时被放弃后收到新的 BOF 任务
- **THEN** 新任务 MUST 被接受并执行
- **AND** 被放弃的 BOF 后续输出 MUST NOT 进入新任务的结果
