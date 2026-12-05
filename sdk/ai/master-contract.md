# master 侧行为契约摘要（没有 master 源码时怎么保证「完整适配」）

> 读者：要为本平台开发 worker / beacon / 插件的第三方开发者，以及读取本 SDK 的 AI agent。
> 本文不重复协议字段，而是回答一个具体问题：**master 在什么情况下会调用你、怎么调用、失败时怎么降级、哪些能力会被门控隐藏**。掌握这些，你不需要 master 源码也能做到行为对齐。
>
> 事实来源优先级：`proto/` > `spec/rpc-contract.md` 与 `spec/rpc/*.md` > `docs/rpc-spec.md` > 本文。本文与规范冲突时以规范为准，并应在 SDK 变更中修正本文。

## 0. 你能拿到什么、拿不到什么

| 拿得到 | 拿不到 |
|---|---|
| SDK 源码（`sdk/`，独立 Go 模块，自带 vendor） | master 仓库源码 |
| 规范：`spec/`、`docs/rpc-spec.md`、`proto/*.proto`、`spec/rpc-manifest.json` | 内置 worker 的完整实现（`http_bind_worker` 等） |
| 已部署的 master 控制台与 API（用于联调） | 部署级共享令牌（**不存在**） |
| `workercheck` / `pluginbuild` / `bofcheck` 等自检工具 | 自动注册 / 自动部署通道（**不存在**，节点需手工登记） |

## 1. 节点是怎么被 master 发现和调用的

```
操作员在控制台「节点管理」填 IP + gRPC 端口 + 16 位接入密钥
        │
        ▼
master 现场拨号 GetStatus（Bearer <access_key>）
        │  校验密钥 → 读取 kind / spec / name / version / meta_json / capability_json / features
        ▼
写入台账（worker 表，重启不丢）→ 之后每次业务调用按需拨号、用完即关
```

必须记住的 6 条：

1. **worker 启动时不联系 master，没有注册、没有周期心跳、没有长连接**。启动顺序无关紧要。
2. **服务端只认本节点自己的 16 位 `access_key`**（`authorization: Bearer <key>`）。令牌为空一律拒绝（fail-closed）；不存在部署级共享令牌，也不存在「关闭鉴权」开关。
3. **每次调用都重新拨号、用完即关**，master 不缓存连接；所以节点必须能在任意时刻接受新的连接与并发只读调用。
4. **只有 `GetStatus` 能刷新台账**：`kind`、`spec`、`meta_json`、`features`、`capability_json` 只在「添加节点 / 探活」时更新。节点升级后要在控制台点一次探活，否则 master 看到的还是旧能力。
5. **节点类别决定 master 调哪套 RPC 服务**：`listener` → `ListenerWorkerService`，`file` → `FileWorkerService`，`pty` / `nc` / `proxy` 同理。服务名固定、不带版本号。
6. **`spec` 只承担版本身份**：内置节点自述 `http/v1` / `file/v1` 等；第三方监听器自声明 `<协议>/v<主版本>`（如 `tcp/v1`）。master 按 `spec` 区分同类节点的不同协议实现，不按 SDK 版本号判定能力。

## 2. master 怎么判断「节点故障」和「业务失败」

这是第三方实现最容易踩、后果最隐蔽的坑：

| 你的返回 | master 的行为 |
|---|---|
| `ok=false` + 可读 `message`（gRPC error 为 nil） | 原样展示业务失败，**节点保持在线** |
| 可选方法返回 `codes.Unimplemented` | 走既定降级路径，**不写离线原因、不改在线状态** |
| 令牌错误/缺失 → `UNAUTHENTICATED` | 添加失败或按离线处理 |
| 传输失败 / 连接拒绝 / 超时 | 记台账 `last_error`，节点可能被判离线 |
| handler panic（未 recover） | 节点故障 |
| 业务失败却返回 `Unavailable` / `Internal` / `Unknown` | **禁止**：会把活节点误标离线 |

流式方法例外：`PutObject` / `GetObject` 没有 `Ack` 包装，对象不存在用 `codes.NotFound`、请求非法用 `codes.InvalidArgument`、内部错误用 `codes.Internal`；master 把 `NotFound` / `InvalidArgument` 当业务结果，只有 `Unavailable` / `DeadlineExceeded` / `Canceled` / `Unauthenticated` / `Unknown` 才算节点故障。

## 3. GetStatus：master 需要的三份 JSON

| 字段 | 约束 | master 怎么用 |
|---|---|---|
| `name` | 非空 | 台账按 `(kind, name)` 幂等更新；同名重复添加视为更新 |
| `kind` | 五类之一 | 决定调哪套 RPC 服务 |
| `spec` | 固定值或监听器自声明 | 路由与展示；同一类别可并存多种协议 |
| `version` | 非空 | 展示；升级排查依据 |
| `meta_json` | 合法 JSON 对象，按类型含家族级字段 | 展示、数据面编排（地址/路由/端口） |
| `capability_json` | 合法 `xt-caps/v1` | 组装 MCP 工具目录与操作入口（**不参与调度**） |
| `detail_json` | 可选 JSON | 展示用资源摘要，不参与调度 |
| `host_count` / `task_count` / `uptime_seconds` | 可选非负 | 节点列表展示 |

`meta_json` 的家族级字段（详见 `spec/rpc-contract.md` §4.1）：

- listener：`public_addr`、`protocol`（必须等于 `spec`）、`features`、`extra`
- pty：`public_addr`、`route_path`
- file：`api_addr`、`public_addr_api`、`public_addr_beacon`、`routes`（固定 7 条）
- nc：`public_addr`、`route_path`、`shell_ports`
- proxy：`public_addr`、`route_path`、`forward_bind`、`forward_public_host`、`port_min`、`port_max`

三份 JSON 都不得含 `access_key`、私钥、`payload_secret`、会话密钥、凭据或任何令牌。

## 4. 行为特征（features）：master 的数据面开关心智模型

`features` 是「节点支持哪些运维动作」，与 `capability_json`（支持哪些业务操作）语义不同，**不能混用**。

| 特征 | 适用 | master 侧行为 | 不声明时 |
|---|---|---|---|
| `builder_v1` | listener | 节点列表/生成器页显示「编译」徽标；`GetBuilderMenu` 仍是权威探测 | 不显示徽标；生成菜单按未实现降级 |
| `console_v1` | listener | 节点控制台入口可用 | 控制台调用回可读业务提示，不写离线原因 |
| `host_command_v1` | listener | 主机后门指令入口可用 | 回「节点未实现主机指令」 |
| `lateral_v1` | listener | 横向链路契约入口可用；要求同时实现 Builder | 回「节点未升级」，不写离线原因 |
| `lateral_relay_v1` | listener | 自述型（不硬门控）：声明后 master/编排才承诺该节点可做 `OPEN(connect)` 白名单中继与多级 `OPEN(relay)` | 不承诺经该节点中继可用；中继相关能力按不可用处理 |
| `dp_key_v1` | pty | 编排超级终端 | fail-closed，不编排 |
| `cred_handshake_v1` | file | 编排文件/插件/注入类任务 | fail-closed，不编排 |
| `cred_store_v1` | file | 暴露凭据本入口 | 凭据本入口隐藏 |
| `proxy_stream_key_v1` | proxy | 编排端口转发 | fail-closed，不编排 |
| `socks5_v1` | proxy | 允许创建 `mode=socks5` 转发 | fail-closed：拒绝 socks5 模式 |
| `upstream_v1` | proxy | 允许 `exit_mode=worker/upstream` 与互联通道编排 | fail-closed：拒绝本机/上游出口与互联通道 |
| `port_probe_v1` | proxy | 新建转发端口推荐/校验入口可用 | 降级为操作员手填端口 |
| `fs_proto_v2` | file | 文件面协议 v2 切换校验（与主机 caps 双侧） | fail-closed：文件投递/回传与注入链路拒绝编排 |

规则：**实现与声明必须一致**。实现了却没声明 → master 看不到入口；声明了却没实现 → master 按未实现降级或下发必然失败的任务。使用 SDK 时，可选接口与 features 的一致性由 SDK 在启动期校验，不一致直接拒绝启动。

## 5. 可选方法：master 的降级矩阵

未实现的可选方法必须返回 `UNIMPLEMENTED`（不能用 `ok=false` 伪装）。master 的降级行为：

| 服务 | 可选方法 | 未实现时 master 行为 |
|---|---|---|
| listener | `ListHostsPaged` | 降级为 `ListHosts` 整表列举 + master 侧过滤分页 |
| listener | `GetBuilderMenu` / `GeneratePayload` | 生成器页回五段全禁用菜单并提示节点版本过旧 |
| listener | `ConsoleExec` | 节点控制台回「节点未升级或未实现控制台」 |
| listener | `HostExec` | 主机详情回「节点未实现主机指令」业务错误 |
| listener | `CreateLateralLink` / `RevokeLateralLink` / `ListLateralLinks` / `GetLateralTask` | 横向入口回「节点未升级」；拓扑视图跳过该节点 |
| file | `GrantCurlUpload` / `ListCurlUploads` / `RevokeCurlUpload` | 控制台申请临时上传凭证提示「文件节点未升级」 |
| file | `PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential` | 凭据本入口回「节点未升级」；横向投递的凭据本引用不可用 |
| nc | `ReleaseOperatorSession` | 待接入预占等凭证 TTL 到期自动释放 |
| nc | `CreateAccessCredential` | 提示「节点未升级、不支持接入鉴权」 |
| proxy | `GetClientKey` | 提示「该节点未升级」；客户端凭据入口不可用 |
| proxy | `ProbePort` | 端口推荐/校验入口降级为操作员手填端口 |
| proxy | `ProbeForwardTarget` | TOP 编排探测边标记不可用；连通性测试入口提示节点未升级 |
| proxy | `CreateUpstreamLink` / `ListUpstreamLinks` / `RemoveUpstreamLink` | 互联通道入口不可用；`exit_mode=upstream` 不可编排 |

所有降级都**不写台账离线原因、不改节点在线状态**。

## 6. 能力清单（capability_json）：MCP 与操作员入口的来源

- **节点自述优先**：节点有合法自述清单 → 以自述为准，其未声明的操作视为不支持；节点没有合法自述（旧节点、清单为空或校验失败）→ 回落该类型的内置缺省清单。**不是并集**——并集会把内置操作补回自述清单，暴露节点实际不支持的能力。清单只影响 MCP 工具目录与操作员入口的可见性，**不参与调度**。
- 监听器采用**整体采用**语义：你给什么就是什么，master 不补内置操作。这样你才能表达「我的后门不支持注入/进程克隆/终端」。
- **fail-closed**：清单里没有的操作，操作员界面与 MCP 工具不会出现；未实现的能力不要声明。
- 使用 SDK 且不提供清单时，缺省清单只含 `Service` 接口保证的核心操作与已实现可选接口对应的操作；`host.inject`、`host.clone`、`host.proc.kill`、`host.terminal.*`、`proxy.forward.create`、`host.file.*`、`plugin.load` 等依赖具体后门或其它数据面节点的操作必须由实现者**显式声明**。

## 7. 任务模型：master 拼内容，监听器只搬字节

- master 把任务类型（`type`，字符串如 `"0xA1"`）与内容（`content`）拼好后调用 `SendCommand`。
- 监听器 **MUST** 把 `content` 当作不透明字节串：原样入队、原样送达后门、原样写回任务日志；**不得**解析、重排、截断、补全、转义或替换。
- 监听器 **MUST** 为每次成功入队返回稳定 `Ack.task_id`，并保证 `GetTaskResults` 能按它取回结果；`task_id` 不能每次查询都变。
- 监听器 **MUST NOT** 维护「支持的任务类型白名单」来拒收新类型码：未知类型应原样送达，由后门回报「不支持该功能」。
- 后门取任务时按一次一条；任务结果按 `(host_id, token)` 精确回写（token 是 master 写入任务报文的 `time` 字段，纳秒级）。
- 内置参考实现的节点级队列上限是 50 条（第三方可自定，建议接近）；队列满返回 `ok=false` 并留痕。

## 8. 数据面编排：master 只铸造凭据，字节流不经过它

| 链路 | master 做什么 | 你和其它节点做什么 |
|---|---|---|
| 文件投递 / 回传（0xA5/0xA6） | 向文件节点申请一次性直传凭据，拼进任务内容 | 后门凭据直连文件节点数据面；监听器只转发任务 |
| 插件加载（0xA8） | 查插件元数据、校验平台、向文件节点申请 PULL 凭据、拼五段内容 | 监听器原样中转；后门拉取并执行 |
| 超级终端（0xB3） | 让终端节点铸发双侧凭证，拼进任务内容 | 浏览器与被控端各自直连终端节点 WS，字节流不经 master |
| 端口转发（0xB5） | 让代理节点创建转发（`mode=port/socks5`；`exit_mode=beacon/worker/upstream`；可选 `relay_transport=lateral`），把控制 WS + 转发 key + 目标 + 转发 ID + 模式 + 传输方式拼成**六段**任务；端口探测/互联通道经可选方法编排 | 后门与代理节点走控制/数据隧道（lateral 时经横向链路 `OPEN(connect)` 承载 WS）；外部客户端须先用客户端凭据换票，SOCKS5 监听口用用户名/口令或票据认证；`client_key` 只在创建/取回应答出现 |
| 横向链路（0xB6/0xB7/0xB8） | 让监听器创建链路、编译叶子、下发中继与投递任务 | 父级中继只搬字节；叶子走链路；`link_key` 从不经过 master |
| 注入 / 克隆（0xB4/0xA3） | 生成载荷、申请一次性 PULL 凭据 | 后门拉取、校验 sha256、注入目标进程 |
| 插件治理（0xAB） | 向具备 `plugin_ctl_v1` 的主机下发 list/kill | 后门维护运行中插件登记表 |

共同规则：一次性凭据只在对应应答/任务内容里出现一次；节点侧不得把凭据写进日志、列表、`meta_json`、`capability_json` 或错误信息。数据面字节流 **MUST NOT** 经过 RPC 服务，也 **MUST NOT** 经过 master（AI 终端中转是唯一的例外路径，且只走 master 的专用工具面）。

## 9. 权限、审计与「节点不该做的事」

- 权限与审批全部在 master 侧：节点 **不负责**鉴权操作员、不解析角色、不做权限判定。
- 唯一的节点侧权限复核是文件节点的 `GrantOperatorAccess`：`use_capabilities=true` 时按 master 解析出的权限点清单判定（`sync`/`temp`/`file` 读写要 `file:op`；`plugin` PULL 要 `file:op`、PUSH 要 `file:danger`；`trojan`/`shellcode` PULL 要 `implant:danger`）；清单为空必须拒绝（fail-closed）。
- 执行日志由 master 的审计中间件记录；节点只需保证自己的系统日志**不含**凭据正文、任务内容中的凭据段、会话密钥与转发 key。
- 任务日志落库前，master 会对 `0xA3/0xA5/0xA6/0xA8/0xB3/0xB4/0xB5/0xB6/0xB8` 等任务的凭据段脱敏；节点自己在 `GetTaskResults` 返回摘要时也应做同样处理。

## 10. 兼容与升级

- **additive 不升主版本**：新增 proto 字段（不改语义）、新增可选方法、新增 `meta_json.extra` 键、新增能力操作，旧调用方忽略未知字段即可。
- **破坏性**：删除/重命名方法或字段、改字段语义、改令牌位置、改任务内容格式、改路由下标 → 必须升契约主版本并走 OpenSpec。
- 旧节点面对新 master：未实现的可选方法回 `UNIMPLEMENTED`，master 走降级；不要求所有节点同批升级。
- 新功能上线后，第三方节点**必须重新探活**才会把新的 `features` / `capability_json` 刷新进台账。
- master 按 `spec` 与自述能力判定，不按 SDK 版本号判定；升级 SDK 本身不会改变你的节点能力，能力变化必须体现在实现与清单里。

## 11. 联调前的最小自检清单

1. `cd sdk && go test ./...` 全绿（契约漂移 + 启动期自检）。
2. 启动节点，确认终端打印 16 位接入密钥；`workercheck` 退出码 0（至少 L2）。
3. 在 master「节点管理」按 IP + gRPC 端口 + 密钥添加成功；探活后台账 `spec`、`meta_json`、`capability_json` 正确。
4. 至少跑一次真实业务并取回结果（如 `ListHosts`、`SendCommand`）。
5. 错误路径抽测：错误密钥被拒、业务失败保持在线、可选方法 `UNIMPLEMENTED` 不写离线原因。
6. 凭据卫生抽测：应答、`GetTaskResults`、节点日志里均无 `access_key` / 凭据正文。

通过以上 6 项，就可以认为「行为上完整适配了 master」；数据面能力另按各自规范做端到端验收。
