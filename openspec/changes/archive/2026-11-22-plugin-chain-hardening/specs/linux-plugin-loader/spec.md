# Spec Delta

## ADDED Requirements

### Requirement: 插件执行必须受时间上限约束

Linux 后门执行插件子进程时 MUST 设置时间上限（默认 300 秒）。超过上限时后门 MUST 终止插件进程组（`sh`/`bash` 执行方式下插件是孙进程，只终止直接子进程 MUST NOT 视为收干净），MUST 回报包含超时原因与已用上限的结果，MUST NOT 让任务永久挂起，MUST NOT 因此中断后门心跳。

#### Scenario: 插件超时被终止

- **WHEN** 插件在时间上限内未返回
- **THEN** 后门 MUST 终止插件进程组并结束该任务
- **AND** MUST 回报包含超时原因与上限值的结果
- **AND** MUST 关闭 memfd 描述符，MUST NOT 让后续插件任务被同一占用阻塞

#### Scenario: 超时不影响后门心跳

- **WHEN** 插件因超时被终止
- **THEN** 后门 MUST 继续按心跳节奏运行
- **AND** MUST NOT 因该插件崩溃或超时而退出

### Requirement: 插件输出必须受上限约束

Linux 后门 MUST 对插件子进程的标准输出与标准错误分别设置上限（默认各 512 KiB，与 BOF 加载器的输出上限同值）。超过上限的部分 MUST 被丢弃但 MUST NOT 打断子进程，任务结果 MUST 追加输出已截断的提示。

#### Scenario: 输出超限被截断

- **WHEN** 插件输出超过上限
- **THEN** 后门 MUST 只保留上限内的输出并追加截断提示
- **AND** MUST NOT 因输出量过大而耗尽后门内存
- **AND** 子进程 MUST NOT 因输出被截断而异常终止

#### Scenario: 非零退出附带标准错误

- **WHEN** 插件以非零状态退出
- **THEN** 后门 MUST 回报退出状态与已捕获的标准错误
- **AND** 标准错误超出上限时同样 MUST 被截断并提示

### Requirement: 插件架构必须匹配目标主机

Linux 后门 MUST 在执行插件前校验插件 ELF 头的机器架构与自身运行架构一致；不一致时 MUST 回报包含插件架构与目标主机架构的可读结果，MUST NOT 创建 memfd、MUST NOT 启动子进程。此校验 MUST 以插件真实字节为准，MUST NOT 依赖插件包内声明的架构。

#### Scenario: 架构不符被拒绝

- **WHEN** 插件 ELF 头的机器架构与后门自身架构不一致
- **THEN** 后门 MUST 回报包含插件架构与目标主机架构的结果
- **AND** MUST NOT 创建 memfd 或启动子进程
- **AND** MUST 继续按心跳节奏运行

#### Scenario: 架构一致正常执行

- **WHEN** 插件 ELF 头的机器架构与后门自身架构一致
- **THEN** 后门 MUST 继续走内存拉取与 memfd 执行路径
