# Spec Delta

## ADDED Requirements

### Requirement: SDK 提供节点控制台命令注册与固定 help 命令

`sdk/workersdk` 底座包 MUST 提供节点控制台的命令注册与执行设施：`ConsoleCommand`（名称、摘要、用法、执行函数）、`ConsoleRegistry`（启动期校验后不可变）与 `ConsoleExecutor`（统一执行护栏）。注册校验 MUST 拒绝：名称不匹配 `^[a-z0-9_-]{1,32}$`、与保留名 `help` 冲突、重名、摘要为空、执行函数为 nil——任一不符 MUST 在节点启动期失败，MUST NOT 带病运行。

`ConsoleExecutor.Exec` MUST 依次提供：命令行长度上限（4096 字节）与空命令校验、引号感知的行解析（支持单/双引号与双引号内转义，未闭合报错）、固定 `help` 渲染（不占执行预算）、执行时长预算（取调用方剩余 deadline 减安全余量与绝对上限 25 秒的较小值）、执行期 panic 恢复（转为业务失败，节点进程存活）、输出 64KiB 截断。执行前 MUST 经装配方注入的日志回调记录命令行与操作员，MUST NOT 记录输出正文。

`sdk/listenerworker` MUST 以可选接口 `ConsoleProvider`（返回命令集）暴露该能力：未实现时 `ConsoleExec` 回 `UNIMPLEMENTED`；实现时 MUST 同时在 `Options.Features` 声明 `workersdk.FeatureConsoleV1`，启动期一致性校验对「实现未声明」与「声明未实现」两个方向都 MUST 拒绝启动。该特征进入 `meta_json.features` 供前端提示，MUST NOT 作为入口显隐的硬性依据。

#### Scenario: 非法注册拒绝启动

- **WHEN** 使用者注册名为 `help`、含大写、超长或与既有命令重名的命令
- **THEN** 注册表构建返回可读错误，节点启动失败
- **AND** 错误信息点名不合法的命令名

#### Scenario: 未实现可选接口回 UNIMPLEMENTED

- **WHEN** 使用者的 Service 只实现必需方法，master 调用 `ConsoleExec`
- **THEN** SDK 的 gRPC 适配层返回 `UNIMPLEMENTED`
- **AND** 其余必需方法行为不变

#### Scenario: 特征与实现的一致性校验

- **WHEN** 使用者实现了 `ConsoleProvider` 但未声明 `console_v1`，或声明了 `console_v1` 但未实现
- **THEN** 装配在启动期失败并给出一致性错误
- **AND** 节点不会以「行为与声明不符」的状态上线

#### Scenario: help 列出全部命令

- **WHEN** 操作员执行 `help`
- **THEN** 输出按名称字典序列出全部已注册命令（含 help 自身）与一行摘要
- **AND** `help <命令名>` 返回该命令的摘要与用法两行，未知名报错

#### Scenario: 超时以业务失败回报

- **WHEN** 某命令执行超过节点侧预算
- **THEN** `Exec` 返回 `ok=false` 的超时结果
- **AND** 不产生 gRPC 错误码，master 侧 deadline 不会到期
