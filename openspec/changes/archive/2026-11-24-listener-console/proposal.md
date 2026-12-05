# Proposal

## Why

监听器类型 worker 节点（kind=listener）是平台里唯一允许第三方按自选协议实现的节点类别，但它的 RPC 契约（`ListenerWorkerService`）只覆盖主机台账、任务中转与载荷生成这些**平台编排语义**——协议私有的运维诉求（自定义诊断、调试钩子、协议状态查看）没有任何通道。第三方开发者今天只有两个糟糕的选择：为每条私属命令加一个 RPC 方法（契约膨胀、每次都要 master 同步改调用方），或者不做（运维只能上机器看日志）。

没有这条通道的后果：监听器节点的通用适配能力被锁死在平台预定义的方法集上，每接入一种新协议就要评估「要不要为主机管理加一个专用方法」，节点可运维性完全依赖实现者的日志习惯。内置 http_bind_worker 同样受累——它的运行时状态（会话数、主机分布）只能靠探活摘要间接观察。

## What Changes

- **新增可选 RPC** `ListenerWorkerService.ConsoleExec`（additive）：请求带整行命令与操作员名，应答带 `ok/message/output` 三字段。命令集由监听器开发者自定义，`help` 是 SDK 固定保留命令。旧节点回 `UNIMPLEMENTED`，master 降级为业务提示、不写台账离线原因；`http/v1` 等规范标识不变。
- **SDK 控制台执行器**（`sdk/workersdk` 新增）：`ConsoleCommand`/`ConsoleRegistry`/`ConsoleExecutor`——启动期注册校验（名称形状、保留名、重名）、引号感知的行解析、固定 help 渲染、单命令超时（节点侧限时，超时以业务失败回报、绝不让 master 侧 deadline 到期）、panic recover（单命令崩溃不带走节点进程）、输出 64KiB 截断。`sdk/listenerworker` 新增可选接口 `ConsoleProvider`（类型断言探测）与特征 `console_v1`（featureBindings 启动期一致性校验）。
- **内置 http_bind_worker**：注册 status / hosts / sessions / version 四条只读诊断命令，`GetStatus` 的 `meta_json.features` 增加 `console_v1`。
- **master**：新增 `POST /api/v1/c2/worker/console`（要 `worker:danger`——命令内容由开发者自定义，master 无法预知风险），走 `CallListenerOptional` 按需拨号，超时接 `rpc_timeout_seconds`（该配置的接线从仅主机列表链路扩到本链路）。审计 action `worker_console_exec` 只记命令行与结果，**绝不记输出正文**（输出内容由节点开发者命令决定，无法保证不含敏感材料）；节点侧 system_log 同口径（只记命令与操作员）。
- **前端**：节点管理页操作列为 listener 节点加「控制台」按钮（要 `worker:danger`），弹出模仿命令终端的行式对话框（打开自动跑一次 `help`、↑/↓ 历史、清屏）；节点列表对 `console_v1` 特征显示提示徽标（不是按钮显隐的硬门槛——features 只在探活时刷新，硬门槛会让升级后未探活的节点看起来不可用）。
- **MCP**：注册 `worker.console.exec` 工具（风险档 normal + 按次危险命令判定复用 `commandRiskCheck`），内置监听器能力清单同步加该操作 id（`HasCapableMcpNode` 要求带 RequiredKinds 的工具出现在节点有效能力清单，否则 tools/list 隐藏）。
- **权限点语义微调**：`worker:danger` 描述改为「添加与移除节点、节点控制台命令」（key 不变，存量角色无感）。
- **不改**：路由下标布局、控制面 API[6] 与数据面 RAPI[7]、任务类型集合、token 传输位置、桶权限、四棵 Beacons 模板树与 C stager 源码、规范标识。

## Capabilities

### New Capabilities

- 无。控制台是监听器节点服务面的能力扩展，不引入新的能力边界。

### Modified Capabilities

- `rpc-contract`: ADDED requirement「ListenerWorkerService 提供节点控制台命令执行方法」——可选方法语义、业务失败不用 gRPC 错误码、节点侧限时、help 保留。
- `worker-sdk`: ADDED requirement「SDK 提供节点控制台命令注册与固定 help 命令」——注册校验、执行护栏、ConsoleProvider 可选接口与 `console_v1` 特征绑定。
- `console-webui`: ADDED requirement「监听器节点提供控制台弹窗」——按钮权限与显示口径、终端交互、旧节点降级提示、输出不入审计。

## Impact

- **进程**：SDK 模块（proto/workersdk/listenerworker/示例）、http_bind_worker（内置命令 + features）、master（路由/handler/审计/MCP 工具/内置能力清单）、web-client（按钮/徽标/对话框）。
- **协议面**：`sdk/proto/listenerworker.proto` 新增 1 个可选方法与 2 个 message（additive，非破坏）；进程间其余四套服务、控制面与数据面零改动。
- **后门模板与 Beacons 源码**：**不涉及**。控制台命令是 master→监听器节点的进程间运维通道，不产生任何后门任务、不改任务类型常量，四棵模板树与 C stager 源码不变。
- **兼容性**：完全向后兼容。旧监听器节点不实现 ConsoleExec，master 回明确提示「节点未升级或未实现控制台」且不误判离线；旧 master 对新节点只是多出一个永不调用的方法。SDK 使用者不实现 `ConsoleProvider` 则行为与旧版一致。
- **数据**：无数据库迁移。master 新增审计 action 常量（`user_opt_log` 复用既有表结构）；节点侧每次执行只写一行 system_log（命令 + 操作员，不含输出）。
- **范围外**：控制台命令的流式/交互式输出（stdin 往返）；节点侧命令级 RBAC（谁能跑哪条命令由开发者在自己的命令实现里判断）；MCP 面的命令目录自描述（工具描述只引导先跑 help）。
