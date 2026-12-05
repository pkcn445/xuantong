# Spec Delta

## ADDED Requirements

### Requirement: ListenerWorkerService 提供主机后门指令执行方法

`ListenerWorkerService` MUST 提供可选方法 `HostExec` 及配套消息 `HostExecReq` / `HostExecRsp`。请求 MUST 携带 `host_id`、整行后门指令 `command`（上限 64 KiB）与发起操作员账号 `operator`（仅用于节点侧日志归属与任务审计）；应答 MUST 携带 `ok`、`message`、`output`、`task_id`、`queued`、`task_type` 六字段：

- `ok/message`：业务成功/失败与可读原因；
- `output`：仅即时本地输出（如 `help`）有值，产生任务时为空；
- `task_id`：产生任务时为任务日志的稳定 UUID，可为空（简化/旧式实现不回传）；
- `queued`：本次是否产生了任务；
- `task_type`：产生任务时的任务类型码（如 `0xA1`），无任务为空。

`HostExec` MUST 由监听器节点解析整行指令、校验主机与指令可用性，并把指令翻译为至多一条任务；任务 MUST 经既有 `SendCommand` 语义入队与落任务日志，MUST NOT 绕过 `SendCommand` 另建队列。命令集 MUST 由监听器实现者自定义，固定指令 `shell` / `execute` MUST 存在、`help` 为 SDK 固定渲染。

业务失败（空指令、超长、未知指令、参数不合法、指令对当前主机不可用、主机离线、队列满、执行超时、panic）MUST 以 `ok=false + message` 表达，MUST NOT 使用 gRPC 错误码——错误码会被 master 记为节点故障。节点 MUST 在自身侧限制单指令执行预算（不超过 10 秒），MUST 在调用方 deadline 到期前以业务失败回报超时；MUST 对指令输出设置 64 KiB 截断；MUST 保证单条指令崩溃不影响节点进程。节点侧系统日志 MUST 只记录操作员与命令行，MUST NOT 记录输出正文。

未实现 `HostExec` 的节点 MUST 返回 `UNIMPLEMENTED`。master MUST 把它转成可读的业务错误（「节点未实现主机指令」），MUST NOT 写入台账离线原因、MUST NOT 改变节点在线状态；master MUST NOT 回落到把整行当 shell 命令下发。新增该方法 MUST NOT 改变服务名、既有方法签名、既有字段编号或 `SendCommand` 的语义；`xt-worker-contract/v1` 主版本不变。

#### Scenario: 新节点执行 shell

- **WHEN** master 携带 `{host_id, command:"shell whoami", operator:"alice"}` 调用新节点的 `HostExec`
- **THEN** 节点 MUST 返回 `ok=true`、`queued=true`、`task_type=0xA1` 与非空 `task_id`
- **AND** 该任务 MUST 已按 `SendCommand` 语义写入任务日志并入队

#### Scenario: 新节点返回 help

- **WHEN** master 携带 `command:"help"` 调用 `HostExec`
- **THEN** 节点 MUST 返回 `ok=true`、`queued=false`、`output` 为指令列表
- **AND** MUST NOT 产生任务、MUST NOT 写任务日志

#### Scenario: 节点未实现 HostExec

- **WHEN** master 对未实现 `HostExec` 的节点发起调用
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** master MUST 返回可读的「节点未实现主机指令」业务错误，MUST NOT 写入节点离线原因
- **AND** master MUST NOT 把整行指令回落为 shell 任务

#### Scenario: 业务失败不用错误码

- **WHEN** 指令未知、参数不合法或主机离线
- **THEN** 节点 MUST 返回 `ok=false` 与可读原因
- **AND** MUST NOT 产生 gRPC 错误码，master MUST NOT 将其记为节点故障

#### Scenario: 节点侧先于调用方超时

- **WHEN** 一条指令的执行时长逼近调用方 deadline
- **THEN** 节点 MUST 在 deadline 到期前以 `ok=false` 回报超时
- **AND** master 侧 MUST NOT 出现 `DeadlineExceeded`，MUST NOT 写台账离线原因

#### Scenario: 输出正文不落日志

- **WHEN** 任一指令执行完成
- **THEN** 节点系统日志 MUST 只记录操作员与命令行
- **AND** 即时输出正文 MUST NOT 出现在节点日志、master 审计或任何列表接口中
