# Spec Delta

## ADDED Requirements

### Requirement: SDK 提供主机后门指令注册、固定命令与 help 渲染

`sdk/workersdk` 底座包 MUST 提供主机后门指令的注册与执行设施：`HostCommand`（名称、摘要、用法、参数模式、主机可用性函数、执行函数）、`HostTask`（任务类型与内容）、`HostCommandRegistry`（启动期校验后不可变）、`HostCommandExecutor`（统一执行护栏）、`HostView`（主机平台/架构/能力视图）与 `TaskQueuer`（入队回调）。

注册校验 MUST 拒绝：名称不匹配 `^[a-z0-9_-]{1,32}$`、与保留名 `help` 冲突、重名、摘要为空/含换行/超过 120 字、执行函数为 nil、缺少固定指令 `shell` 或 `execute`、`shell` 未声明 `RawArgs=true`、`execute` 未声明 `RawArgs=false`——任一不符 MUST 在节点启动期失败，MUST NOT 带病运行。

`HostCommandExecutor.Exec` MUST 依次提供：指令行长度上限（64 KiB）与空指令校验、指令名大小写不敏感匹配、引号感知的参数解析（`shell` 按原文透传、不解析）、固定指令必填参数校验（`shell` 余下原文非空、`execute` 至少一个路径参数，否则以业务失败回报用法错误）、按主机可用性标注的固定 `help` 渲染（不占执行预算；`Usage` 为空时回退为指令名）、执行时长预算（取调用方剩余 deadline 减安全余量与绝对上限 10 秒的较小值）、执行期 panic 恢复（转为业务失败，节点进程存活）、输出 64 KiB 截断、任务类型非空校验。执行器 MUST 通过装配方提供的 `TaskQueuer` 回调和既有 `SendCommand` 入队，MUST NOT 自行建队列。执行前 MUST 经装配方注入的日志回调记录操作员与命令行，MUST NOT 记录输出正文。

`HostCommandResult` 的 `Output` 与 `Task` MUST 至多一个非空；两者同时给出 MUST 视为指令实现错误并以业务失败拒绝，MUST NOT 静默丢弃其中一个。

`HostCommand.Run` 与 `Available` 的并发安全 MUST 由实现者保证（执行器允许多条指令并发执行）；`HostCommandExecutor` 本身 MUST 并发安全。

`help` MUST 接受零个或一个参数；多个参数 MUST 以业务失败回报 `用法：help [指令名]`。

`sdk/listenerworker` MUST 以可选接口 `HostCommandProvider`（返回命令集）暴露该能力：未实现时 `HostExec` 回 `UNIMPLEMENTED`；实现时 MUST 同时在 `Options.Features` 声明 `workersdk.FeatureHostCommandV1`（`host_command_v1`），启动期一致性校验对「实现未声明」与「声明未实现」两个方向都 MUST 拒绝启动。SDK 的 `HostExec` 适配层 MUST 用 `GetHostInfo` 构造主机视图，并把 `TaskQueuer` 接到使用者的 `Service.SendCommand`；该特征进入 `meta_json.features` 供前端提示，MUST NOT 作为入口显隐的硬性依据。

#### Scenario: 非法注册拒绝启动

- **WHEN** 使用者注册缺少 `shell` 或 `execute` 的命令集、注册 `help`、使用大写/超长名称或让 `shell` 声明非原文参数
- **THEN** 注册表构建返回可读错误，节点启动失败
- **AND** 错误信息点名不合法的指令或缺失项

#### Scenario: shell 原文透传

- **WHEN** 使用者把 `shell` 注册为 `RawArgs=true`，操作员输入 `shell echo "a b"`
- **THEN** 执行器 MUST 把 `Raw` 设为 `echo "a b"`（保留引号）
- **AND** `shell` 的执行函数 SHOULD 以该原文生成任务内容

#### Scenario: execute 引号分词

- **WHEN** 使用者把 `execute` 注册为 `RawArgs=false`，操作员输入 `execute "C:\Program Files\a.exe" -x`
- **THEN** 执行器 MUST 解析出参数 `["C:\Program Files\a.exe", "-x"]`

#### Scenario: 未实现可选接口回 UNIMPLEMENTED

- **WHEN** 使用者的 Service 只实现必需方法，master 调用 `HostExec`
- **THEN** SDK 的 gRPC 适配层 MUST 返回 `UNIMPLEMENTED`
- **AND** 其余必需方法行为不变

#### Scenario: 特征与实现的一致性校验

- **WHEN** 使用者实现了 `HostCommandProvider` 但未声明 `host_command_v1`，或声明了却未实现
- **THEN** 装配 MUST 在启动期失败并给出一致性错误
- **AND** 节点 MUST NOT 以「行为与声明不符」的状态上线

#### Scenario: 队列回调失败转为业务失败

- **WHEN** 指令执行函数返回任务，但 `TaskQueuer`（`SendCommand`）返回主机离线/队列满
- **THEN** 执行器 MUST 返回 `ok=false` 与该可读原因
- **AND** MUST NOT 返回 gRPC 错误码

#### Scenario: help 标注主机不可用

- **WHEN** 某条自定义指令的 `Available(host)` 对当前主机返回 false
- **THEN** 无参数 `help` MUST 仍列出该指令并标注「当前主机不可用」
- **AND** 直接下发该指令 MUST 以业务失败回报「当前主机不可用」

#### Scenario: 超时以业务失败回报

- **WHEN** 某指令执行超过节点侧预算
- **THEN** `Exec` MUST 返回 `ok=false` 的超时结果
- **AND** MUST NOT 产生 gRPC 错误码，master 侧 deadline 不会到期

#### Scenario: 输出正文不落日志

- **WHEN** 任一指令执行完成
- **THEN** 注入的日志回调 MUST 只收到操作员与命令行
- **AND** MUST NOT 收到指令输出正文

## MODIFIED Requirements

### Requirement: SDK 只覆盖 master RPC 控制面

SDK MUST NOT 承担节点的数据面实现（终端 WebSocket 端点、裸 TCP 反弹接管、文件直传端点、代理控制与数据隧道）。SDK MUST 在包文档中明示这一边界，并指向 RPC 通讯规范中对应章节供使用者参考。

对监听器节点，SDK MUST 进一步明示：监听器与后门之间的交互方式（回连接听、心跳、传输协议、加密封装、上线握手）MUST 完全由实现者定义，SDK MUST NOT 规定或约束该交互；SDK MUST NOT 提供任何 HTTP 专属的可选能力（流量塑形配置的读写）。

SDK MUST NOT 改动任何**既有**协议面：不得删除、重命名或改变既有 RPC 方法与消息字段的语义，不得改变后门路由下标、控制面与数据面路由、既有任务类型、令牌传输位置与桶权限。新增可选方法或 additive 字段 MUST 按 `xt-worker-contract/v1` 的版本规则走 OpenSpec 提案，MUST 保持既有方法/字段/任务类型不变，MUST NOT 提升契约主版本。

#### Scenario: 数据面边界在文档中可见

- **WHEN** 使用者阅读任一 SDK 包的包文档
- **THEN** 文档明示该包只覆盖 master RPC 控制面，数据面协议需按 RPC 通讯规范自行实现

#### Scenario: 监听器节点的后门交互由实现者定义

- **WHEN** 使用者阅读监听器 SDK 的包文档
- **THEN** 文档明示后门交互方式（协议、传输、加密、握手）由实现者自行定义，SDK 不作规定
- **AND** SDK 包内不存在要求实现 HTTP 流量塑形配置的可选接口

#### Scenario: 本次变更不动协议面

- **WHEN** 检查任一 SDK 增量变更的改动范围
- **THEN** 既有方法签名、字段编号与语义、后门路由下标、任务类型、令牌传输位置、桶权限与 Beacons 模板树 MUST 保持不变

#### Scenario: 新增可选方法遵循增量演进

- **WHEN** 一个 OpenSpec 提案为既有服务新增可选方法（如 `HostExec`）
- **THEN** 既有方法签名、既有字段编号与语义、任务类型、路由下标与桶权限 MUST 保持不变
- **AND** 未实现节点 MUST 以 `UNIMPLEMENTED` 可被识别，master MUST 返回可读错误且不写节点离线原因，`xt-worker-contract/v1` 主版本 MUST NOT 提升
