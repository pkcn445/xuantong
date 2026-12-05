# 固定 RPC 总则（xt-worker-contract/v1）

本文件规定五套服务**共同**的强制约束。逐方法签名与语义见 [`rpc/`](rpc/)。凡是本文件与实现冲突的地方，以本文件为准；凡是本文件未写、proto 已定义的字段，以 proto 为准。

## 1. 五套固定服务

| 服务 | 节点类别 `kind` | 规范标识 `spec` | 方法数 | 可选方法 |
|---|---|---|---|---|
| `vb.ListenerWorkerService` | `listener` | 实现者声明（如 `tcp/v1`；内置 HTTP 为 `http/v1`） | 19 | `ListHostsPaged`、`GetBuilderMenu`、`GeneratePayload`、`ConsoleExec`、`HostExec`、`CreateLateralLink`、`RevokeLateralLink`、`ListLateralLinks`、`GetLateralTask` |
| `vb.PtyWorkerService` | `pty` | `pty/v1` | 3 | 无 |
| `vb.FileWorkerService` | `file` | `file/v1` | 20 | `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload`、`PutCredential`、`ListCredentials`、`GetCredential`、`DelCredential` |
| `vb.NcWorkerService` | `nc` | `nc/v1` | 8 | `ReleaseOperatorSession`、`CreateAccessCredential` |
| `vb.ProxyWorkerService` | `proxy` | `proxy/v1` | 13 | `GetClientKey`、`ProbePort`、`ProbeForwardTarget`、`CreateUpstreamLink`、`ListUpstreamLinks`、`RemoveUpstreamLink` |

- 服务名 MUST 与上表逐字一致，**不带版本号**。节点实现的是哪一套服务由 `kind` 决定，版本身份由 `spec` 承担。
- 每个服务的方法集 MUST 与 `proto/*.proto` 完全一致。节点 MUST NOT 删除、重命名既有方法；需要扩展时走 OpenSpec，新增**可选方法**并保持旧节点可降级。
- proto 包名 MUST 保持 `vb`；`go_package` MUST 保持 `xuantong/sdk/proto;pb`。第三方可以用其它语言实现，但线上服务名、方法名、消息字段号 MUST 与 proto 一致。
- `GetStatus` MUST 由节点实现。使用 SDK 时它由 SDK 组装，使用者不实现；不走 SDK 的节点必须自行返回同形结果（见 §4）。

机读方法表见 [`rpc-manifest.json`](rpc-manifest.json)。它由 proto 生成，`conformance` 与 `workercheck` 都以它为准。

## 2. 传输与鉴权

| 项 | 固定值 |
|---|---|
| 传输 | 明文 gRPC，无进程间 TLS、无客户端证书、无部署级共享令牌 |
| 鉴权 metadata | `authorization: Bearer <本节点 16 位 access_key>` |
| 服务端接受的令牌 | **只有本节点自己的 `access_key`** |
| 令牌为空 | **拒绝全部调用**（fail-closed，`codes.Unauthenticated`） |
| 单条消息上限 | 16 MiB（收发两侧对齐） |

要求：

- 服务端 MUST 对每一个 unary 与 stream 调用校验令牌；MUST NOT 存在"不校验"的模式（如空令牌放行、`insecure` 开关、调试白名单）。
- 令牌比较 SHOULD 使用常量时间比较；比较对象是 `Bearer ` + 令牌的完整串。
- 节点 MUST NOT 把 `access_key` 写入任何应答、日志、`meta_json`、`capability_json` 或错误信息。启动横幅是唯一允许输出它的地方。
- 节点 MUST NOT 主动拨号 master、注册、心跳或缓存连接；master 按需拨号、用完即关。
- 跨机部署 MUST 走内网 / VPN / SSH 隧道；gRPC 管理端口 MUST NOT 直接暴露到公网。

## 3. 错误语义

这是第三方实现最容易出错、后果最隐蔽的一部分：**用错错误类型会让 master 把业务失败记成节点离线，或把节点故障当成业务失败。**

| 场景 | 必须使用 | master 的行为 |
|---|---|---|
| 参数非法、对象不存在、主机离线、权限不足、状态冲突 | `ok=false` + 可读 `message`，gRPC error 为 `nil` | 原样展示业务失败，节点保持在线 |
| 可选方法未实现 | gRPC `codes.Unimplemented` | 走既定降级路径，**不写台账离线原因**、不改在线状态 |
| 令牌错误 / 缺失 | gRPC `codes.Unauthenticated` | 节点添加失败或按离线处理 |
| 传输失败、连接被拒、超时 | 由 gRPC 传输层产生 | 记台账 `last_error`，节点可能被判离线 |
| handler panic | SDK 统一转 `codes.Internal`，或由节点自行 recover | 记节点故障 |
| 业务失败却返回 `Unavailable`/`Internal`/`Unknown` | **禁止** | 会把活着的节点误标离线 |

**流式方法的例外**：`PutObject` / `GetObject` 没有 `Ack` 包装，对象级错误用 gRPC 状态表达——对象不存在用 `codes.NotFound`，请求非法用 `codes.InvalidArgument`，内部错误用 `codes.Internal`。调用方（master）MUST 把 `NotFound`/`InvalidArgument` 当作业务结果，MUST NOT 据此判节点离线；只有 `Unavailable`/`DeadlineExceeded`/`Canceled`/`Unauthenticated`/`Unknown` 才算节点故障。一元方法仍 MUST 按上表用 `ok=false`。

**应答没有 `ok` 字段的一元方法**（如 `ListObjects`、`ListHosts`、`ListForwards`）：参数非法用 `codes.InvalidArgument`、对象不存在用 `codes.NotFound` 表达，MUST NOT 用 `Internal`/`Unavailable`/`Unknown` 表达业务失败——否则 `workercheck` 与 master 都会按节点故障处理。

补充：

- 任何 `Ack`/`XxxRsp` 的业务字段 `ok=false` 时，`message` MUST 非空且可读；MUST NOT 包含凭据、密钥、完整任务内容。
- 可选方法 MUST 返回 `Unimplemented`，MUST NOT 返回 `ok=false` 伪装"业务失败"——后者会让 master 以为能力存在。
- `HostExec` 的指令业务失败（空指令、超长、未知指令、参数不合法、主机离线、队列满、执行超时、panic）MUST 用 `ok=false + message`；只有完全未实现 `HostExec` 时才用 `Unimplemented`。master 不得把前者记为节点故障，也不得把后者回落为 shell。
- 代理服务的可选方法一律按本节区分两类结果：**能力缺失**（未实现 → `Unimplemented`）与**业务失败**（参数非法、转发不存在、目标非法、互联通道不可用 → `ok=false + message`）。例如 `ProbePort` 的 `port` 越界是业务失败、`ProbeForwardTarget` 对已关闭或无客户端凭据的转发探测是业务失败、`CreateUpstreamLink` 握手验证失败是业务失败——都不是节点故障，MUST NOT 返回 `Unavailable`/`Internal`/`Unknown`。
- 端口探测（`ProbePort`）的「端口不可用」不是失败：`ok=true` + `available=false` + `reason`；只有参数非法 / 区间配置错误才 `ok=false`。
- 可选能力探测失败 MUST NOT 被节点当作故障上报；节点也不应因此改变自身在线状态。
- `SendCommand` 返回 `ok=true` 表示**任务已入本地队列**，不表示后门已执行。未入队 MUST 返回 `ok=false`。
- 节点 MUST 对 handler 做 panic 兜底（SDK 已内置），单个请求崩溃不得终止进程。

## 4. GetStatus：节点身份与公开端点

`GetStatus(Empty) → WorkerStatus` 是 master 添加节点、探活、刷新台账的唯一入口。字段要求：

| 字段 | 必填 | 约束 |
|---|---|---|
| `name` | 是 | 非空；台账按 `(kind, name)` 幂等更新 |
| `kind` | 是 | 五类之一，必须与本节点实现的服务一致 |
| `spec` | 是 | 符合 §1 的固定值（监听器为实现者声明的协议标识） |
| `version` | 是 | 非空；建议 `日期-gitshort` 或语义化版本 |
| `meta_json` | 是 | 合法 JSON 对象；按节点类型包含 §4.1 的字段 |
| `capability_json` | 是 | 合法 `xt-caps/v1`；可以是空清单 `{"schema":"xt-caps/v1","worker":{...},"operations":[]}` |
| `detail_json` | 否 | 合法 JSON 对象；非 Linux 平台可空或 `{}` |
| `host_count` / `task_count` | 否 | 非负；用于节点列表展示 |
| `uptime_seconds` | 否 | 非负 |

### 4.1 `meta_json` 的家族级字段

| 类型 | 字段 | 说明 |
|---|---|---|
| `listener` | `public_addr` | 后门回连地址（写进后门编译配置）；必填 |
| | `protocol` | 协议标识，必须等于 `WorkerStatus.spec` |
| | `features` | 行为特征数组，可为空 |
| | `extra` | 协议专属公开元数据（对象），master 只展示、不解析 |
| `pty` | `public_addr` | 终端数据面对外地址 |
| | `route_path` | 终端端点路径 |
| `file` | `api_addr` | master 代理操作员请求时拨号的地址 |
| | `public_addr_api` | 浏览器直连操作员面的地址 |
| | `public_addr_beacon` | 被控端直连数据面的地址 |
| | `routes` | 数据面路由数组，固定 7 条 |
| `nc` | `public_addr` / `route_path` | 操作员终端数据面地址与路径 |
| | `shell_ports` | 裸 TCP 反弹监听端口数组 |
| `proxy` | `public_addr` / `route_path` | 控制/数据隧道地址与路径 |
| | `forward_bind` / `forward_public_host` | 转发监听绑定地址与对外主机 |
| | `port_min` / `port_max` | 允许创建的监听端口区间 |

- `meta_json` MUST NOT 含 `access_key`、RSA 私钥、`payload_secret`、会话密钥、凭据或任何令牌。
- 协议专属信息放 `listener.extra`，master 只透出展示；MUST NOT 把 master 需要解析的字段藏进 `extra`。
- `detail_json` 是展示用资源摘要，不参与调度与路由；MUST NOT 把密钥材料放进去。

### 4.2 行为特征 `features`

`features` 是"节点支持哪些运维动作"，与 `capability_json`（"支持哪些业务操作"）语义不同，MUST NOT 混用。

| 特征 | 适用类型 | 含义 | 不声明时 master 的行为 |
|---|---|---|---|
| `builder_v1` | `listener` | 具备载荷编译能力 | 不展示「编译」徽标；生成菜单仍是权威探测 |
| `console_v1` | `listener` | 节点控制台（`ConsoleExec`）可用 | 控制台调用回可读业务提示，不写离线原因 |
| `host_command_v1` | `listener` | 主机后门指令（`HostExec`）可用 | 回「节点未实现主机指令」 |
| `lateral_v1` | `listener` | 横向链路契约（`LateralProvider`）可用；要求同时实现 `Builder` | 横向入口回「节点未升级」 |
| `lateral_relay_v1` | `listener` | 横向中继：`OPEN(connect)` 白名单代拨 / `OPEN(relay)` 多级中继 | 自述型提示，不硬门控；未声明时 master 不承诺经该节点中继可用 |
| `dp_key_v1` | `pty` | 终端面会话密钥模式 | fail-closed，不编排超级终端 |
| `cred_handshake_v1` | `file` | 文件数据面凭据握手（必需） | fail-closed，不编排文件/插件/注入类任务 |
| `cred_store_v1` | `file` | 平台级凭据本（`CredentialStore`） | 凭据本入口隐藏 |
| `proxy_stream_key_v1` | `proxy` | 代理面 per-stream 密钥（必需） | fail-closed，不编排端口转发 |
| `socks5_v1` | `proxy` | SOCKS5 动态目标转发（RFC 1928 CONNECT） | 创建 `mode=socks5` 转发前 fail-closed 拦截 |
| `upstream_v1` | `proxy` | 互联通道与本机/上游出口（`exit_mode=worker` / `upstream`） | `exit_mode=worker/upstream` 与互联通道编排前 fail-closed 拦截 |
| `port_probe_v1` | `proxy` | 端口探测（`ProbePort`） | 新建转发的端口推荐/校验入口降级为手填端口 |
| `fs_proto_v2` | `file` | 文件面协议 v2（统一帧 + 认证加密，文件节点实际必需） | fail-closed：文件投递/回传与注入链路拒绝编排 |

- 特征 MUST 来自节点的**实际实现**，MUST NOT 为了"看起来支持"而声明。
- 实现与声明必须一致：实现了能力却没声明（master 看不到入口）或声明了却没实现（master 按未实现降级）都属不合规；使用 SDK 时启动期会拒绝。
- 旧节点未声明时 master 保持 fail-closed，不会下发必然失败的任务。

### 4.3 能力清单 `capability_json`

`capability_json` 是 `xt-caps/v1` 文档，只用于 master 组装 MCP 工具目录与展示，**不参与调度与路由**：

- `schema` MUST 为 `xt-caps/v1`；
- `worker.kind` MUST 等于 `WorkerStatus.kind`，`worker.spec` MUST 等于 `WorkerStatus.spec`；
- 操作 `id` MUST 形如 `host.cmd`（小写字母/数字/下划线/点，≤64 字符），单清单最多 64 个操作、64 KiB；
- `risk` MUST 为 `safe` / `normal` / `dangerous`；
- 参数 schema 只支持顶层 `object` 与 `string`/`integer`/`number`/`boolean`/`array`/`object` 属性；
- MUST NOT 含密钥、令牌、会话凭证或任何秘密；
- 清单 MUST 来自**实际实现的方法集**：未实现的可选能力对应的操作不得声明（例如未实现 `Builder` 不得声明 `implant.menu`/`implant.generate`）。
- 监听器采用**整体采用**语义：使用者给的清单就是完整清单，master 不补内置操作。这样才能表达"我的后门不支持注入/进程克隆/终端"。
- 使用 SDK 且不提供清单时，缺省清单只含 `Service` 接口保证的核心操作与已实现可选接口对应的操作；`host.inject`、`host.clone`、`host.proc.kill`、`host.terminal.*`、`proxy.forward.create`、`host.file.*`、`plugin.load` 等依赖具体后门/其它数据面节点的操作必须由实现者显式声明。

## 5. 固定任务内容与监听器义务

任务类型与内容格式由 master 维护，定义见 [`../docs/rpc-spec.md`](../docs/rpc-spec.md) 与 `beacon-protocol` 规格。对 worker 的强制要求：

- 监听器 MUST 把 `SendCommand.content` 视为**不透明字节串**：原样入队、原样送达、原样写回任务日志，MUST NOT 解析、重排、截断、补全、转义或替换。
- 监听器 MUST 为每次成功入队返回稳定 `Ack.task_id`，并保证 `GetTaskResults` 能按该标识取回对应结果。
- 监听器 MUST NOT 消费任务内容里的文件面凭据、数据面地址或转发 key；这些只属于后门。
- 其它类型节点不消费任务类型；`SendCommand` 只存在于监听器服务。
- 任务内容的字段分隔符、参数转义、BOF 参数编码属于 master 与后门的契约，监听器不得自行解释。

插件加载（`0xA8`）的完整监听器侧标准见 [`listener-plugin-loading.md`](listener-plugin-loading.md)。

## 6. 状态、并发与幂等

- `GetStatus`、`ListHosts`、`GetTaskResults` 等只读方法 MUST 可并发调用；不得因并发返回 `Internal`。
- `CreateForward`（proxy）与 `CreateForward` 的重试 MUST 以 `forward_id` 幂等：同 ID 同参数返回既有记录与同一把 key。
- `CreateUpstreamLink`（proxy）MUST 以 `link_id` 幂等：同 ID 同参数返回既有互联通道记录，不重复建链；同 ID 不同参数返回 `ok=false`。
- `ProbePort` / `ProbeForwardTarget` / `ListUpstreamLinks`（proxy）是只读方法，MUST 可并发调用、MUST NOT 改变任何转发或链路状态。
- `CreateSession`（pty）/`CreateOperatorSession`（nc） MUST 按会话铸发新凭证，MUST NOT 复用旧凭证。
- `GrantTransfer`/`GrantOperatorAccess`/`GrantCurlUpload`（file）每次调用 MUST 铸发新凭据；凭据 MUST 只存节点内存、绑定用途、TTL 到期或消费即失效。
- 删除类方法（`RemoveHost`、`DeleteObject`、`RemoveForward` 等）对不存在的目标 SHOULD 返回 `ok=true`（幂等）或 `ok=false` + 可读原因；不得用 gRPC 错误表达。
- 任何方法都 MUST NOT 把"未找到"表达成 `codes.NotFound` 之外的节点故障；业务上的"不存在"优先用 `ok=false`。

## 7. 凭据与日志卫生（强制）

- `access_key`、会话密钥、操作员 token、转发 key、一次性凭据 MUST NOT 出现在：`List*` 应答、`detail_json`、`meta_json`、`capability_json`、系统日志、错误信息、任务摘要、审计内容。
- 允许一次性回显的只有规范明确写出的字段（如 `CreateSessionRsp.beacon_key`、`CreateForwardRsp.access_key`、`GrantTransferRsp.credential`），且 MUST 只在对应应答中出现一次。
- 节点 SHOULD 在日志中对任务内容做摘要/脱敏，尤其是 `0xA3/0xA5/0xA6/0xA8/0xB3/0xB4/0xB5` 这类含凭据的任务。
- 代理互联通道（`CreateUpstreamLink`）的 `password` 属于上游转发的一次性客户端凭据：节点 MUST 加密落库、MUST NOT 回显；`ListUpstreamLinks` 等列表应答与系统日志 MUST NOT 出现该字段。
- 服务端 MUST NOT 在 panic 日志里打印完整请求体；SDK 的 recovery 只打印方法名与堆栈。

## 8. 版本演进

- **additive**：新增 proto 字段（不改变既有字段语义）、新增可选方法、新增 `meta_json.extra` 键、新增能力操作，均不升契约主版本；旧调用方 MUST 忽略未知字段，旧节点对未知字段 MUST 不报错。
- **破坏性**：删除/重命名方法或字段、改变字段语义、改变令牌位置、改变任务内容格式、改变路由下标，必须提升契约主版本并走 OpenSpec。
- 节点 MUST 在 `GetStatus.version` 与 `spec` 中如实反映实现版本；MUST NOT 用新 `spec` 标识包装旧行为。
- master 按 `spec` 与自述能力判定，不按 SDK 版本号判定；因此升级 SDK 不会自动改变节点对 master 的可见能力，能力变化必须体现在实现与清单里。

## 9. 禁止事项（逐条可判定）

1. 改服务名、加版本后缀、改 proto 包名。
2. 删除/重命名固定方法，或把必需方法实现成 `UNIMPLEMENTED`。
3. 把可选方法实现成 `ok=false`，而不是 `Unimplemented`。
4. 用 `Unavailable`/`Internal`/`Unknown` 表达业务失败。
5. 在空令牌时放行、或提供任何"关闭鉴权"的开关。
6. 在应答/日志/清单里回显 `access_key` 或任何凭据。
7. 监听器解析、改写或丢弃任务内容。
8. 监听器消费文件面凭据或代替后门访问文件节点。
9. 声明未实现的能力/特征，或实现后不声明。
10. 主动拨号 master、注册、心跳或缓存连接。
11. 把数据面实现塞进 RPC 服务（终端字节流、文件字节流、代理字节流 MUST NOT 经过这些 RPC）。
12. 在 `meta_json`/`capability_json` 里放协议私有秘密或让 master 解析的字段。

违反以上任一条，`workercheck` 应判定不合规；使用 SDK 时，能在启动期发现的问题会直接拒绝启动。
