# Spec Delta

## ADDED Requirements

### Requirement: 插件生命周期由操作员治理

Linux 后门执行插件子进程时 MUST NOT 设置固定时间上限：插件运行到自然结束或被操作员经 0xAB 终止。后门 MUST 为每个运行中插件子进程维护登记（插件编号、类型、执行方式、启动时间、进程号），多个插件子进程 MAY 并发运行（各自在独立的任务执行单元）；登记在子进程结束（正常退出、失败或被终止）时注销。

0xAB `kill` 终止时后门 MUST 对该插件的**进程组**发送 SIGKILL（`sh`/`bash` 执行方式下插件是孙进程，只终止直接子进程 MUST NOT 视为收干净），等待退出的兜底上限（既有 `WaitDelay` 语义）保留；被终止插件的原 0xA8 任务结果 MUST 回报「已被操作员强制终止（进程组 SIGKILL，插件编号 #N）」并回带已收集的标准输出与标准错误（受各 512 KiB 上限约束）；memfd 描述符 MUST 照常关闭。终止 MUST NOT 中断后门心跳，MUST NOT 影响其它运行中插件。

#### Scenario: 长跑插件不限时

- **WHEN** 一个插件子进程运行超过任意固定时长（如 `sleep 3600`）仍未退出
- **THEN** 后门 MUST 保持其登记与输出收集，MUST NOT 因超时终止它
- **AND** 后门 MUST 继续按心跳节奏运行，其它任务照常领取执行

#### Scenario: 操作员终止插件进程组

- **WHEN** 操作员对编号 2 的运行中插件下发 0xAB `kill|2`
- **THEN** 后门 MUST 对该插件进程组发送 SIGKILL 并注销登记
- **AND** 原 0xA8 任务结果 MUST 回报「已被操作员强制终止（进程组 SIGKILL，插件编号 #2）」并回带已收集输出
- **AND** memfd 描述符 MUST 被关闭，其它运行中插件 MUST 不受影响

#### Scenario: 解释器执行方式的孙进程被收干净

- **WHEN** 以 `sh` 执行方式运行的插件被操作员终止
- **THEN** 后门 MUST 终止其整个进程组（含孙进程形态的插件本体）
- **AND** MUST NOT 只终止直接子进程留下孤儿插件进程

## REMOVED Requirements

### Requirement: 插件执行必须受时间上限约束

**Reason**: 固定 300 秒上限与长跑插件（持续采集类 ELF）的使用场景冲突；进程组 SIGKILL 终止机制保留，触发权从定时器移交操作员（0xAB）。

**Migration**: 由「插件生命周期由操作员治理」承接：时间上限移除，进程组终止、输出上限与心跳隔离语义不变，触发条件改为 0xAB kill。需重新编译部署后门；存量后门维持 300 秒行为。
