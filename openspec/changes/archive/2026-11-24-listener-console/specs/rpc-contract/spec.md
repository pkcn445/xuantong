# Spec Delta

## ADDED Requirements

### Requirement: ListenerWorkerService 提供节点控制台命令执行方法

`ListenerWorkerService` MUST 提供可选方法 `ConsoleExec` 及配套消息：请求携带操作员输入的整行命令与发起操作员账号（仅用于节点侧日志归属），应答携带 `ok`/`message`/`output` 三字段。命令集 MUST 由监听器节点实现者自定义，MUST NOT 由 master 解释或校验命令语义；`help` MUST 是保留命令，由节点侧 SDK 统一渲染（列出全部已注册命令与摘要，`help <命令名>` 返回单条用法）。

业务失败（空命令、命令超长、引号未闭合、未知命令、执行出错、命令超时、命令 panic）MUST 以 `ok=false + message` 表达，MUST NOT 使用 gRPC 错误码——错误码会被 master 记为节点故障。未实现该方法的旧节点 MUST 返回 `UNIMPLEMENTED`，master MUST 据此返回「节点未升级或未实现控制台」的业务提示且 MUST NOT 写入台账离线原因。

节点 MUST 在自身侧限制单命令执行时长（不晚于调用方 deadline 到期前以业务失败回报超时），MUST 对命令输出设置截断上限（64KiB），MUST 保证单条命令崩溃不影响节点进程。节点侧系统日志 MUST 只记录命令行与操作员，MUST NOT 记录输出正文。

#### Scenario: 新节点执行自定义命令

- **WHEN** master 携带整行命令调用新节点的 `ConsoleExec`
- **THEN** 节点按实现者注册的命令集执行并返回 `ok=true` 与文本输出
- **AND** 输出超过 64KiB 时被截断并带截断标记

#### Scenario: 旧节点未实现控制台

- **WHEN** master 对未实现 `ConsoleExec` 的旧节点发起调用
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** master 返回「节点未升级或未实现控制台」的业务提示
- **AND** 该失败不写入节点离线原因、不改写节点在线状态

#### Scenario: 命令业务失败不用错误码

- **WHEN** 操作员输入的命令未知、参数引号未闭合或执行出错
- **THEN** 节点返回 `ok=false` 与可读原因
- **AND** 不产生任何 gRPC 错误码，master 不把它记为节点故障

#### Scenario: 节点侧先于调用方超时

- **WHEN** 一条命令的执行时长逼近调用方 deadline
- **THEN** 节点在 deadline 到期前以 `ok=false` 回报「命令执行超时」
- **AND** master 侧不出现 `DeadlineExceeded`，不写台账离线原因

#### Scenario: 单命令崩溃不带走节点

- **WHEN** 某条已注册命令的实现发生 panic
- **THEN** 该次调用返回 `ok=false` 与「命令 panic」类原因
- **AND** 节点进程继续运行，其余命令与 RPC 方法不受影响

#### Scenario: 输出正文不落日志

- **WHEN** 任一命令执行完成
- **THEN** 节点系统日志只记录命令行与操作员
- **AND** 命令输出正文不出现在节点日志、master 审计或任何列表接口中
