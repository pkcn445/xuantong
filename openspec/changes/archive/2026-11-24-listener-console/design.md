# Design

## Context

监听器是平台里唯一协议中立的节点类别：`ListenerWorkerService` 的既有方法全部围绕「master 编排」语义（主机、任务、生成），协议私有的运维诉求没有承载位置。给每条私属命令加 RPC 方法会让契约随实现者需求膨胀，且每次都要 master 同步改调用方与前端——这违背「master 不关心监听器与后门如何交互」的分层原则。

节点控制台把这个面收拢为**一条不透明通道**：master 只搬运「一行命令 → 文本输出」，命令的语义完全属于节点实现者。这与 0xA8 插件加载的「不透明中转」是同一个分层决策在运维面的应用。

## Goals / Non-Goals

**Goals:**

- 一条可选 RPC 承载全部节点私属运维命令，第三方开发者只注册命令、不碰协议。
- `help` 由 SDK 固定生成，操作员不需要文档就能发现节点能力。
- 单命令崩溃/超时绝不超过节点进程与 master 的调用语义（业务失败，不是节点故障）。
- 输出正文不落任何日志（master 审计与节点 system_log 都只记命令行与结果）。

**Non-Goals:**

- 不做流式/交互式命令（v1 是同步请求-应答；需要 stdin 往返的命令不属于这个通道）。
- 不改规范标识、不升契约主版本（additive 可选方法）。
- 不做节点侧命令级 RBAC（谁能跑哪条命令由实现者在命令内部判断；准入已由 master 的 `worker:danger` 与节点 access_key 双重把守）。
- 不把控制台命令映射成 MCP 能力清单操作目录（工具描述固定，引导 AI 先跑 `help` 发现命令）。
- 不做控制台会话状态（无连接概念，每次调用独立；前端终端只是本地渲染历史）。

## 关键取舍

### 可选方法 + 类型断言探测，不扩 Service 接口

`ConsoleExec` 走 `ListHostsPaged`/`Builder` 的既有可选能力模式：SDK 定义可选接口 `ConsoleProvider`，装配时类型断言探测，未实现时 gRPC 层回 `UNIMPLEMENTED`（master 走 `CallListenerOptional` 降级）。这样旧 SDK 使用者的 `Service` 实现零改动、编译不受影响；`featureBindings` 启动期校验「实现 ↔ `console_v1` 声明」一致性，杜绝行为与声明不符。

### 业务失败不用 gRPC 错误码，节点侧先于 master 超时

未知命令、引号未闭合、执行出错、超时、panic 一律 `ok=false + message`，与 `GeneratePayloadRsp` 的约定一致——错误码会被 master 的 `isNodeFault` 记为节点故障写 last_error。超时是重点：master 的 deadline 到期产生 `DeadlineExceeded`（算节点故障），因此执行器在节点侧计算预算 `min(剩余 deadline − 1s, 25s)`，到点先回业务失败「命令执行超时」。代价是超时路径拿不到部分输出（`Run` 同步返回整串）——proto 注释如实声明，本期接受。

### help 不占执行预算、命令允许并发

help 是纯本地注册表渲染，不受 25s 预算约束（master 配 3s 时 help 仍可用）。命令执行允许并发：gRPC handler 天然并发，串行化会让一条慢命令堵住后续命令与 help；命令的并发安全由实现者负责（与 `Service` 其它方法同等待遇），recover/超时/截断护栏在执行器统一。

### 输出正文不落日志是约定 + 测试锁，不是机制保证

审计中间件把完整 `data`（含 output）解出传给规则闭包，「不记输出」只能靠规则侧白名单读取（只读 `name/command/ok/message`）。用单测断言审计 content 不含输出正文锁住该约定。节点侧 system_log 同口径（命令 + 操作员）。

### 按钮不做 features 硬门槛

`meta_json.features` 只在探活/添加时刷新进台账，节点升级后未探活则 features 滞后——按特征隐藏按钮会让可用节点看起来不可用（builder 徽标同理只是提示）。因此「控制台」按钮对 listener 节点恒显示（权限 `worker:danger`），`console_v1` 只作提示徽标；未实现时由 master 的 UNIMPLEMENTED 降级提示兜底（打开对话框自动跑 help，失败即见提示）。

### 权限挂 worker:danger

命令内容由节点开发者自定义，master 无法预知风险——按最保守档位挂 `worker:danger`（与添加/移除节点同级）。MCP 工具同权限点，风险档 normal + 按次危险命令判定（复用 `commandRiskCheck` 的内置 + 控制台追加模式）：常规命令直接执行，命中危险模式走审批拦截，与 `host.cmd` 同等待遇。

## 风险与缓解

- **protoc 工具链**：`protogen.sh` 依赖 protoc 与两个 plugin 的固定版本，版本不符会产生大段 diff 噪声——生成失败时不手改 `*.pb.go`，先修工具链。
- **审计闭包可见输出**：见上，白名单读取 + 测试锁。
- **长命令占用连接**：按需拨号模型下一条连接被占用至命令结束（最长 25s），可接受；不做队列。
