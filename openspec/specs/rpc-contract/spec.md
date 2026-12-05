# RPC 通讯契约

## Purpose

定义玄同六进程（master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker）之间 gRPC 通讯的传输安全、令牌归属、服务职责划分、连接模型、错误语义、超时约定与版本演进规则。本能力只界定进程间 RPC 契约本身：后门控制面路由下标、任务类型内容格式、文件桶权限矩阵与直传凭证的细节各有归属，不在本规格内重复。机读契约以仓库的 proto 定义为准，语义说明见 docs/rpc-spec.md。

## Requirements

### Requirement: ProxyWorkerService 承载端口转发代理节点职责

ProxyWorkerService MUST 由 proxy_worker 实现、供 master 调用，只承载端口转发代理域职责：状态查询、端口探测、转发创建/关闭/删除/列表/备注、重新下发任务内容、互联通道管理与经转发探测目标。服务方法总数 MUST 为 13 个：7 个必需方法 `GetStatus`、`CreateForward`、`CloseForward`、`RemoveForward`、`ListForwards`、`SetForwardRemark`、`GetForwardTask`，与 6 个可选方法 `GetClientKey`、`ProbePort`、`ProbeForwardTarget`、`CreateUpstreamLink`、`ListUpstreamLinks`、`RemoveUpstreamLink`。服务 MUST NOT 承载主机任务下发、终端会话、文件对象、nc 反弹主机或横向链路编排职责。

`CreateForwardReq` MUST 保持既有字段号并新增 additive 字段：`mode`（字段 12，`port`/`socks5`）、`exit_mode`（13，`beacon`/`worker`/`upstream`）、`upstream_link_id`（14）、`relay_transport`（15，`direct`/`lateral`）；空串语义 MUST 由 worker 与 master 两侧按缺省 `port`/`beacon`/`direct` 归一。`CreateForwardRsp` MUST 新增 additive 字段 `mode`（11）与 `exit_mode`（12），保持既有字段号 `ok`/`message`/`forward_id`/`control_ws_addr`/`access_key`/`public_addr`/`listen_port`/`target`/`status`/`client_key` 不变。`ForwardMsg` MUST 在既有 20 个字段之后新增 additive 字段：`mode`（21）、`exit_mode`（22）、`upstream_link_id`（23）、`upstream_link_name`（24）、`socks5`（25，是否 SOCKS5 监听）、`relay_transport`（26）。新增字段 MUST 只增不改、不重排既有字段号。

`CreateForward` MUST 接受 master 生成的 `forward_id` 并与 worker 侧记录保持幂等；应答 MUST 返回控制 WebSocket 地址、16 位 access key、监听端口、状态、模式字段与一次性外部客户端凭据。`GetForwardTask` MUST 只对 `exit_mode=beacon`、active 且控制隧道未连接的转发返回六段任务内容，MUST NOT 对 closed/bind_error/已连接转发或 `exit_mode=worker`/`upstream` 的转发返回内容；旧节点 MAY 只返回四段内容，master MUST 原样下发。`ListForwards` MUST NOT 返回 access key、控制 WS 地址或外部客户端凭据。

`GetClientKey` MUST 只返回该转发的外部客户端凭据，MUST NOT 返回控制隧道 key、控制 WebSocket 地址或互联通道口令。6 个可选方法未实现时 MUST 回 `codes.Unimplemented`；master MUST 走可选调用路径，只提示「代理节点未升级」，MUST NOT 把 `UNIMPLEMENTED` 写成节点台账的离线原因、MUST NOT 改变节点在线状态。可选方法与 additive 字段 MUST NOT 提升规范标识——`proxy/v1` 保持不变。

proxy_worker MUST 在 `GetStatus` 的 `meta_json.features` 中声明行为特征：`proxy_stream_key_v1`（既有，按 stream 铸发数据面密钥）、`port_probe_v1`（实现 `ProbePort`）、`socks5_v1`（支持 `mode=socks5`）、`upstream_v1`（实现互联通道三个方法）。声明与实现 MUST 保持一致；master MUST 以台账声明作为可选能力与 SOCKS5/互联通道创建入口的硬门控（fail-closed），未声明时不得调用对应方法或展示对应入口。

#### Scenario: master 创建转发

- **WHEN** master 调用 ProxyWorkerService.CreateForward 并携带 forward_id、端口、目标、模式、出口与主机信息
- **THEN** worker 绑定端口、生成 access key、持久化记录并在应答中一次性返回 key 与 client_key
- **AND** 同一 forward_id 重试返回同一记录与同一 key，且应答含生效的 `mode`/`exit_mode`

#### Scenario: 列表不泄露凭证

- **WHEN** master 调用 ProxyWorkerService.ListForwards
- **THEN** 应答包含状态、端口、目标、主机、连接数、流量、`mode`、`exit_mode`、`upstream_link_id`、`upstream_link_name`、`socks5` 与 `relay_transport`
- **AND** 不包含 access key、控制 WebSocket 地址或外部客户端凭据

#### Scenario: 重新下发任务内容

- **WHEN** master 对一条等待后门接入的 active 固定转发调用 GetForwardTask
- **THEN** worker 返回 `控制WS地址|16位key|目标地址|转发ID|mode|transport` 六段内容
- **AND** 对已连接、closed/bind_error 或 worker/upstream 出口的转发返回失败 Ack

#### Scenario: 取回外部客户端凭据

- **WHEN** master 调用 ProxyWorkerService.GetClientKey 请求某条转发的外部客户端凭据
- **THEN** 应答返回该转发的客户端凭据，不含控制隧道 key、控制 WebSocket 地址或互联通道口令
- **AND** 未实现该方法的旧节点返回 UNIMPLEMENTED，master 提示节点未升级且不改写节点在线状态

#### Scenario: 可选方法集体降级

- **WHEN** master 调用的代理节点未实现 ProbePort/ProbeForwardTarget/UpstreamLink 方法
- **THEN** 节点 MUST 回 `UNIMPLEMENTED`（MUST NOT 用 `ok=false` 伪装业务失败）
- **AND** master MUST 只给出「节点未升级」类可读提示，不写台账离线原因、不改变在线状态

#### Scenario: 特征声明与门控

- **WHEN** 节点 `meta_json.features` 含 `socks5_v1` 与 `upstream_v1`，或缺少其中之一
- **THEN** master MUST 分别放行或拦截 SOCKS5 转发与互联通道创建入口
- **AND** 可选方法与新字段不改变规范标识 `proxy/v1`

### Requirement: 内部调用通过 metadata 携带 Bearer 令牌

所有内部 gRPC 调用 MUST 在 metadata 的 authorization 键上携带 `Bearer <token>` 形式的令牌。服务端 MUST 以拦截器同时校验一元调用与流式调用；缺失令牌或令牌不匹配时 MUST 拒绝该调用。进程间 gRPC MUST NOT 依赖传输层加密提供对端身份保证，节点身份 MUST 仅由令牌本身承担。

#### Scenario: 缺失或错误令牌被拒绝

- **WHEN** 客户端调用时未携带 authorization metadata
- **THEN** 服务端拦截器拒绝该调用，调用方收到 gRPC 错误而非业务响应
- **AND** 客户端携带了服务端接受的令牌
- **THEN** 请求进入业务处理并正常返回

### Requirement: 三类调用的令牌归属相互独立

令牌归属 MUST 严格区分：master 调用某个 worker 的业务接口 MUST 使用该 worker 自己的接入密钥 access_key，该密钥由操作员在添加节点时录入；worker MUST NOT 接受任何部署级共享令牌作为准入凭据。master MUST NOT 暴露任何接受 worker 调用的 gRPC 服务端——不存在 worker→master 的进程间调用方向。编译产物从监听器节点推向文件节点 MUST 不使用文件节点的接入密钥，而 MUST 使用文件节点铸造的一次性推送凭据（见 `file-transfer`）。

#### Scenario: master 调 worker 与 http_bind_worker 推产物各带各的令牌

- **WHEN** master 拨号调用某 http_bind_worker 的命令下发接口
- **THEN** 该请求携带的是这个 http_bind_worker 自己的 access_key，而非任何部署级共享令牌
- **AND** http_bind_worker 把编译产物推送到 fileworker
- **THEN** 该请求携带的是文件节点铸造的一次性推送凭据，而非 fileworker 的 access_key

#### Scenario: 添加节点时录入的密钥成为 master 调用凭据

- **WHEN** 操作员在添加节点时输入某节点终端输出的 16 位接入密钥
- **THEN** master 用该密钥完成添加时的鉴权，并以密文形式落库
- **AND** 后续 master 调用该节点时使用该密钥解密后的明文作为 Bearer 令牌

#### Scenario: worker 不接受部署级共享令牌

- **WHEN** 任意调用方携带一个部署级共享令牌（无论其值是否已知）调用某 worker 的 gRPC 服务
- **THEN** 调用被拒绝，worker 不为任何部署级共享秘密提供准入

### Requirement: worker 服务端只接受自身接入密钥

worker 的 gRPC 服务端 MUST 只接受自身 access_key 一个令牌，携带该令牌的调用 MUST 被放行，缺失令牌或令牌不匹配 MUST 被拒绝。允许集合为空时 MUST 拒绝全部调用，MUST NOT 因缺少令牌而放行任何调用。

#### Scenario: 两种来源的调用都被放行

- **WHEN** master 携带某 worker 自身的 access_key 调用它的业务接口
- **THEN** 调用被放行并正常执行
- **AND** 携带任何其它来源凭据的调用（包括部署级共享令牌）不被放行

#### Scenario: 错误令牌被拒绝

- **WHEN** 调用方携带的令牌不等于该 worker 自身的 access_key
- **THEN** 调用被拒绝，调用方收到鉴权失败错误而非业务响应

#### Scenario: 允许集合为空时拒绝全部调用

- **WHEN** 某个 worker 的 gRPC 服务端在启动时接入密钥为空
- **THEN** 任何调用都被拒绝，调用方收到鉴权失败错误
- **AND** 该 worker 进程保持运行，不因鉴权失败而退出

### Requirement: gRPC 服务按职责划分为五套

gRPC 契约 MUST 划分为五套服务并只承载本域职责：ListenerWorkerService 由监听器节点实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法（0xB3/0xB5 对它只是普通任务中转）；PtyWorkerService 由 pty_worker 实现、供 master 状态查询与创建/关闭终端会话，pty 会话凭证仅在该服务面铸发；FileWorkerService 由 fileworker 实现、供 master 与监听器节点读取对象、查询元数据与申请直传授权；NcWorkerService 由 nc_worker 实现、供 master 管理 nc 反弹主机与铸发操作员终端凭证、反弹接入凭据，nc 终端凭证与反弹接入凭据仅在该服务面铸发；ProxyWorkerService 由 proxy_worker 实现、供 master 管理端口转发、铸发 16 位转发 key 与外部客户端凭据并重新下发任务内容，转发 key 与外部客户端凭据仅在该服务面铸发。任一服务 MUST NOT 代理其他服务的职责。master MUST NOT 实现任何供 worker 调用的 gRPC 服务，MUST NOT 监听进程间 gRPC 端口。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 编排一次文件投递
- **THEN** 字节流在被控端与文件节点之间直接流动，master 只传递地址与一次性凭据

#### Scenario: ws 服务面仅状态查询

- **WHEN** 节点以历史 ws 类别被纳管
- **THEN** 该记录被一次性清理，不保留任何服务面

#### Scenario: NC 终端凭证与数据面职责分离

- **WHEN** master 为 nc 反弹主机铸发操作员终端凭证
- **THEN** 凭证只经 NcWorkerService 铸发，nc 数据面不承载该职责

#### Scenario: 代理转发凭证与数据面职责分离

- **WHEN** master 创建端口转发
- **THEN** 转发凭证只经 ProxyWorkerService 铸发

#### Scenario: 监听器契约不约束后门交互方式

- **WHEN** 第三方实现监听器节点
- **THEN** 其与后门的交互方式由实现者自定，master 不感知

#### Scenario: 旧 worker 的注册请求被拒绝

- **WHEN** 未升级的 worker 二进制向 master 发起注册调用
- **THEN** master 不提供任何接受 worker 调用的 gRPC 服务端，该调用无处可去
- **AND** master 台账 MUST NOT 因该请求新增或修改任何记录

#### Scenario: master 不再暴露进程间 gRPC 服务端

- **WHEN** 检查 master 的监听面
- **THEN** master 只有控制台 HTTP 面，不存在任何接受 worker 调用的 gRPC 监听

### Requirement: master 对 worker 的调用按需拨号、用完即关

master 对 worker 的每一次业务调用 MUST 现场建立连接、调用返回后立即关闭，MUST NOT 缓存长连接。节点存活状态 MUST 按需拨号探活判定；节点列表 MUST 直接读台账返回而不发起任何 worker 调用。

#### Scenario: 列表零调用、点击才拨号

- **WHEN** 操作员打开节点列表
- **THEN** master 直接读台账返回，不发起任何 worker 调用
- **AND** 操作员点击某个节点触发探活
- **THEN** master 现场拨号该 worker 取状态快照，并在调用结束后关闭连接

### Requirement: 业务失败以 Ack 回传

参数缺失、状态不允许与业务校验类的失败 MUST 以 Ack 响应携带 ok=false 与 message 表达，MUST NOT 用 gRPC 错误表达；连接失败、超时与鉴权失败 MUST 走 gRPC 错误。master 的控制台接口 MUST 把 Ack 的失败消息透出为 code 与 message 字段。

#### Scenario: 参数不合法与令牌错误的两种失败形态

- **WHEN** worker 因缺少必填字段拒绝一次命令下发请求
- **THEN** worker 返回 ok=false 且带错误说明的 Ack，master 把该消息透出给操作员
- **AND** 调用方携带错误令牌调用 worker
- **THEN** 调用以 gRPC 错误失败，调用方拿到的是传输层错误而非 Ack 响应

### Requirement: 调用结果回写台账的在线状态与离线原因

master 每次调用 worker 后 MUST 把结果写回台账：成功 MUST 刷新最近在线时间并清空离线原因，失败 MUST 把错误信息写入该节点的离线原因字段。台账列表 MUST 同时暴露最近在线时间与离线原因，供前端显示节点离线与原因。

#### Scenario: 超时后离线原因被写入、恢复后被清空

- **WHEN** master 拨号调用 http_bind_worker 的命令下发接口超过约定超时
- **THEN** 调用以 gRPC 错误失败，超时错误被写入该节点的台账离线原因
- **AND** 后续同节点调用成功
- **THEN** 台账的离线原因被清空且最近在线时间刷新为当前时刻

### Requirement: master 侧调用按类别设置超时

master 侧的超时 MUST 按调用类别约定：命令下发与任务结果读取类 10 秒；主机查询、目录读取、备注与配置修改、文件元数据类 8 秒；nc 主机列表、备注、下线与删除类 8 秒；nc 操作员会话铸发类 10 秒；代理转发列表、备注与关闭类 8 秒；代理转发创建、删除与重新下发类 10 秒；植入物编译类 10 分钟。对象字节流的流式传输 MUST NOT 施加总超时，按实际传输时长推进。

#### Scenario: 命令类与编译类超时不同

- **WHEN** master 下发命令任务给被控端所属节点
- **THEN** 调用在 10 秒超时内等待 worker 的 Ack，超时即判为节点不可达
- **AND** master 请求生成后门或 shellcode
- **THEN** 调用超时放宽到 10 分钟以容纳本地编译流程

#### Scenario: NC 主机操作超时

- **WHEN** master 调用 nc 节点查询主机、修改备注、下线或删除记录
- **THEN** 调用使用 8 秒超时并在超时后写回节点台账的失败原因
- **AND** master 申请 nc 操作员终端凭证
- **THEN** 调用使用 10 秒超时

#### Scenario: 代理转发操作超时

- **WHEN** master 调用代理节点创建、删除或重新下发转发
- **THEN** 调用使用 10 秒超时
- **AND** master 查询转发列表、修改备注或关闭转发
- **THEN** 调用使用 8 秒超时

### Requirement: 对象读写走流式 RPC 并固定分片语义

文件节点的对象读取 MUST 走流式 RPC 并固定分片语义：单片上限 512 KiB，流式调用 MUST 在对象投递完成后由服务端关闭连接，MUST NOT 永久挂起。编译产物从监听器节点推向文件节点 MUST NOT 走对象读写 RPC，MUST 走文件节点数据面的一次性推送凭据链路（见 `file-transfer`），字节流 MUST NOT 经过 master。

#### Scenario: 编译产物按分片推送到文件节点

- **WHEN** 监听器节点编译出产物并按 master 下发的一次性凭据推送
- **THEN** 产物经文件节点数据面分片写入指定分区
- **AND** 凭据在握手通过时即被消费，产物不经过任何对象读写 RPC

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 的规范标识（如 http/v1、pty/v1、file/v1、nc/v1、proxy/v1）MUST 在 master 添加节点时通过状态查询获得并落库，master MUST 据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

规范标识 MUST NOT 因新增**可选方法**或新增依赖新 worker RPC 的内置操作而提升：这类能力差异 MUST 由节点自述的 `capability_json`（支持哪些操作）与 `meta_json.features`（行为特征）承载，master MUST 以自述清单判定该节点支持哪些内置操作，未声明即视为不支持（fail-closed），自述与内置缺省不一致时以自述为准。规范标识的提升 MUST 只用于破坏性演进——新增并行服务，或内置操作依赖**节点侧的线上行为**发生了不兼容变化；此时 master MUST 按台账中的自述标识识别旧节点并对该内置操作给出可读失败，MUST NOT 静默发起必然失败的调用。

监听器节点的规范标识 MUST 承载其**协议身份**：内置 HTTP 监听器上报 `http/v1`，其它协议的监听器 MUST 上报各自的协议标识（如 `tcp/v1`）。master MUST NOT 依据规范标识推断监听器与后门的交互方式，MUST NOT 因协议标识不同于内置缺省而拒绝该节点或中断对其调用。

#### Scenario: 规范标识上报与并行服务并存

- **WHEN** master 添加某节点时，其状态应答中的规范标识为 http/v1
- **THEN** master 台账中记录该标识并透出给控制台，当前实现按发现到的节点类型选定对应的服务实现
- **AND** 未来引入破坏性变更的并行服务
- **THEN** 添加时上报旧标识的 worker 仍可使用旧规范的服务，形成并存过渡期

#### Scenario: 代理节点上报 proxy/v1

- **WHEN** master 添加 proxy_worker
- **THEN** 状态应答自述规范标识 `proxy/v1`，master 按 `proxy` 类型调用 ProxyWorkerService
- **AND** 该标识不改变已添加节点按类型路由的行为

#### Scenario: 可选方法带来的能力差异不升规范标识

- **WHEN** 台账中某个文件节点自述 `spec=file/v1`，其能力清单未声明临时上传凭证操作（`file.curlkey.*`），而 master 内置清单声明了该操作
- **THEN** master 以节点自述为准，判定该节点不支持该操作，对应工具与入口不出现（fail-closed）
- **AND** 该节点的规范标识仍为 `file/v1`，master 照常按 `file` 类型调用其 FileWorkerService

#### Scenario: 数据面行为差异由 features 判定

- **WHEN** 台账中某个文件节点的 `meta_json.features` 不含 `cred_handshake_v1` 或 `fs_proto_v2`
- **THEN** master MUST 在编排文件类任务（0xA5 / 0xA6 / 0xA8 / 0xA3 / 0xB4）前拒绝下发并给出可读的版本不匹配错误，MUST NOT 发起必然失败的调用
- **AND** 该判定 MUST NOT 依赖规范标识的取值（规范标识恒为 `file/v1`）

#### Scenario: 监听器节点自声明协议标识

- **WHEN** 操作员添加一个自述 `spec=tcp/v1` 的监听器节点
- **THEN** master 按监听器节点类别调用其 ListenerWorkerService，调用不受协议标识影响
- **AND** 该节点的协议标识在台账与节点详情中可见，供操作员区分同类的不同协议实现

### Requirement: worker 状态查询返回节点身份与公开端点信息

worker 的状态查询 MUST 返回节点身份与公开端点信息：名称、类别标识（`kind`）、规范标识（`spec`）、版本、运行时长、平台资源摘要、公开端点信息（`meta_json`）与能力清单（`capability_json`）。公开端点信息 MUST 含节点对浏览器或被控端可见的地址（`public_addr`）；协议专属的补充信息 MUST 由节点自行放入 `meta_json` 的扩展段，MUST NOT 由 master 解析其内容做逻辑判断。

#### Scenario: 添加 http 节点时取得公开端点

- **WHEN** 操作员添加一个监听器节点
- **THEN** 状态应答含 `kind=listener`、节点自述的协议标识与含 `public_addr` 的 `meta_json`
- **AND** master 据此保存公开端点信息

#### Scenario: profile 摘要不含密钥材料

- **WHEN** master 读取监听器节点的 `meta_json`
- **THEN** `meta_json` MUST NOT 含流量塑形配置摘要（塑形是节点本地配置，master 不感知）
- **AND** MUST NOT 出现 beacon salt、RSA 私钥、部署密钥或会话密钥

#### Scenario: 添加 file 节点时取得公开端点

- **WHEN** 操作员添加一个文件管理节点
- **THEN** 状态应答含 `kind=file` 与含 `api_addr` / `public_addr_api` / `public_addr_beacon` 的 `meta_json`

#### Scenario: ws 骨架返回空端点对象

- **WHEN** 已删除的 ws 骨架节点被探测
- **THEN** 该路径不存在任何调用

#### Scenario: 添加 pty 节点时取得终端端点

- **WHEN** 操作员添加一个终端节点
- **THEN** 状态应答含 `kind=pty` 与含 `public_addr` / `route_path` 的 `meta_json`

#### Scenario: 添加 nc 节点时取得终端端点与反弹端口

- **WHEN** 操作员添加一个 nc 节点
- **THEN** 状态应答含 `kind=nc` 与含 `public_addr` / `route_path` / `shell_ports` 的 `meta_json`

#### Scenario: 添加 proxy 节点时取得转发端点

- **WHEN** 操作员添加一个代理节点
- **THEN** 状态应答含 `kind=proxy` 与含 `public_addr` / `route_path` / `forward_bind` / `forward_public_host` / `port_min` / `port_max` 的 `meta_json`

### Requirement: FileWorkerService 承载临时上传凭证的签发、列举与撤销

FileWorkerService MUST 提供 `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload` 三个方法，且 MUST NOT 改动任何既有方法的字段号与语义。签发方法 MUST 接受调用方身份、有效期与调用方能力清单（以及是否按清单判定的标记），MUST 独立复核后返回凭据本体、凭据标识、数据面上传地址与过期时间；列举方法 MUST 只返回凭证标识、申请人、创建时间、过期时间与状态，MUST NOT 返回凭证本体；撤销方法 MUST 按凭证标识撤销一把尚未使用的凭证。旧版本文件节点 MUST 对这三个方法返回未实现。

#### Scenario: 签发临时上传凭证

- **WHEN** master 向 file 节点调用签发方法并附上调用方能力清单
- **THEN** 文件节点独立复核通过后返回凭据本体、凭证标识、数据面上传地址与过期时间
- **AND** 上传地址指向数据面路径 `/api/v1/curl/<curl_route>`，其中 `curl_route` 与后门路由前缀无关

#### Scenario: 列举不返回凭证本体

- **WHEN** master 向 file 节点调用列举方法
- **THEN** 返回的每一项只含凭证标识、申请人、创建时间、过期时间与状态
- **AND** 返回内容中 MUST NOT 出现凭证本体

#### Scenario: 撤销临时上传凭证

- **WHEN** master 按凭证标识调用撤销方法
- **THEN** 该凭证立即不可用，后续凭它发起的上传被拒绝
- **AND** 其它凭证不受影响

#### Scenario: 旧文件节点返回未实现

- **WHEN** master 向尚未支持该能力的文件节点调用签发方法
- **THEN** 该调用返回未实现，master 转换为可读的文件节点版本过低提示
- **AND** 已添加的旧节点仍可被正常调用与探活

### Requirement: 文件节点数据面提供临时上传端点

数据面上的临时上传端点 MUST 为 `/api/v1/curl/<curl_route>`：`<curl_route>` MUST 由文件节点独立的随机配置项派生，MUST NOT 取自写入后门配置的路由前缀，MUST NOT 占用数据面路由数组的任何一个下标，MUST NOT 出现在任何后门产物中。端点 MUST 接受 `POST` 与 `PUT` 的裸请求体与 `multipart/form-data` 请求体，并 MUST 从查询参数 `key` 或请求头 `X-VB-Curl-Key` 中取出凭证。端点自身产生的错误 MUST 以可解析的结构化响应返回，MUST NOT 退化为与路径错误无法区分的伪装页面；数据面上未匹配的路径 MUST 仍表现为普通页面。

#### Scenario: 目标机用 curl 上传文件

- **WHEN** 目标机凭有效凭证向数据面上传端点提交文件内容
- **THEN** 文件节点直接接收并落盘，master 进程不接收该文件的任何字节
- **AND** 响应中包含对象 key、展示文件名与大小，不包含凭证本体

#### Scenario: 凭证无效时返回可解析错误

- **WHEN** 上传请求携带的凭证无效、已过期或已被撤销
- **THEN** 文件节点返回结构化的鉴权失败响应，不创建任何对象
- **AND** 该响应与「路径写错」的伪装页面在外观上可区分

#### Scenario: 路径写错仍表现为普通页面

- **WHEN** 请求命中数据面上未匹配的路径
- **THEN** 文件节点返回伪装页面，MUST NOT 暴露上传端点的存在

### Requirement: 主机信息透出当前进程 PID

`HostInfoMsg` MUST 新增 `current_process` 字段用于承载后门上线/心跳上报的当前进程（PID）；http_bind_worker MUST 在 `ListHosts` 与 `GetHostInfo` 应答中填充该字段。现有 `process` 字段 MUST 继续保持“0xA2 进程列表缓存”的语义，两个字段 MUST NOT 混用。新增字段 MUST 为非破坏性演进：旧调用方忽略该字段时，其余字段与服务方法的行为保持不变。

#### Scenario: 主机列表返回当前 PID

- **WHEN** master 调用某 http_bind_worker 的 `ListHosts`
- **THEN** 每条 `HostInfoMsg` 的 `current_process` 为该主机最近一次上线/心跳上报的 PID
- **AND** `process` 字段不被 PID 覆盖，仍只承载进程列表缓存

#### Scenario: 单主机详情返回当前 PID

- **WHEN** master 调用 `GetHostInfo` 查询某台主机
- **THEN** 应答同时包含 `current_process`（PID）与 `process`（若有进程列表缓存）
- **AND** master 的主机视图把 `current_process` 透出给控制台

#### Scenario: 旧调用方兼容

- **WHEN** 旧调用方按既有字段解析 `HostInfoMsg` 而不读取 `current_process`
- **THEN** 解析结果与变更前一致，服务方法与其它字段语义不受影响

### Requirement: 主机信息增加任务能力字段

`HostInfoMsg` MUST 增加 additive 字段 `caps`，用于表示后门支持的任务能力（逗号分隔，至少包含 `proc_inject_v1` 表示支持分段注入）。http_bind_worker MUST 把后门上报的 `caps` 落库并经 `GetHostInfo` 透出；旧后门未上报时 MUST 返回空串，master MUST 视为不具备对应能力。

#### Scenario: 新后门上报能力

- **WHEN** 新 Windows 后门上线并上报 `caps=proc_inject_v1`
- **THEN** worker MUST 把该值写入主机记录
- **AND** `GetHostInfo` MUST 在 `caps` 字段返回该值

#### Scenario: 旧后门无能力字段

- **WHEN** 旧后门上线且主机信息不含 `caps`
- **THEN** `GetHostInfo` MUST 返回空 `caps`
- **AND** master MUST NOT 据此下发分段注入任务

### Requirement: ListenerWorkerService 增加标准生成菜单与通用生成方法

`ListenerWorkerService` MUST 提供 additive 方法 `GetBuilderMenu` 与 `GeneratePayload` 及配套消息，用于监听器节点自述五段式生成参数菜单与按菜单键生成载荷。旧生成方法 `GenerateTrojan`/`GenerateShellcode` 及其配套消息 MUST 从服务定义中移除，载荷生成 MUST 仅经这两个方法进行；移除 MUST NOT 改变服务名、保留方法的字段编号或调用语义。

#### Scenario: 新方法 additive 演进

- **WHEN** 新 master 调用新 worker 的 `GetBuilderMenu` 与 `GeneratePayload`
- **THEN** 调用按新消息正常返回
- **AND** 服务名与保留方法的字段编号与移除前一致
- **AND** 生成只经这两个方法完成，不再有旧生成方法并存

#### Scenario: 旧 worker 缺新方法

- **WHEN** master 调用旧 worker 的 `GetBuilderMenu`
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** master 返回不可用的降级菜单并提示节点版本过旧
- **AND** 该失败不写入节点离线原因

#### Scenario: 旧方法已不存在

- **WHEN** 任何调用方尝试调用 `GenerateTrojan` 或 `GenerateShellcode`
- **THEN** 调用以 `UNIMPLEMENTED` 失败
- **AND** 生成只可能经 `GetBuilderMenu` + `GeneratePayload` 完成

### Requirement: 可选能力探测不污染节点离线原因

master 对可选能力方法（如 `GetBuilderMenu`）收到 `UNIMPLEMENTED` 时 MUST NOT 把该错误写入 worker 台账的离线原因；连接失败、超时与鉴权失败 MUST 仍按既有规则写入。节点在线状态 MUST NOT 因可选能力缺失而被误判为离线。

#### Scenario: 旧节点可选能力未实现

- **WHEN** master 对旧节点发起菜单探测并收到 `UNIMPLEMENTED`
- **THEN** 台账 `last_error` 保持原值或被清空
- **AND** 节点列表仍按既有在线状态展示

#### Scenario: 可选能力调用真实失败

- **WHEN** 菜单探测因超时或鉴权失败结束
- **THEN** 该错误 MUST 写入台账离线原因

### Requirement: 菜单与通用生成的调用超时

master 调用 `GetBuilderMenu` MUST 使用 8 秒超时；调用 `GeneratePayload` MUST 使用 10 分钟超时以容纳本地编译。对象字节流仍 MUST NOT 施加总超时。

#### Scenario: 菜单超时

- **WHEN** 监听器节点在 8 秒内未返回菜单
- **THEN** master 以超时失败并返回可读错误

#### Scenario: 通用生成超时

- **WHEN** 通用生成在 10 分钟内未完成
- **THEN** master 以编译超时失败并提示稍后重试

### Requirement: WorkerStatus 增加节点能力清单字段

worker 状态应答 MUST 携带节点能力清单字段（`capability_json`），内容为符合 `xt-caps/v1` 的清单，声明该节点支持的业务操作及其风险档；清单 MUST NOT 含密钥材料。调用方 MUST 容忍该字段为空（按内置缺省处理）。

节点自述能力清单时，master MUST 以**自述为准**：该清单即为该节点支持的操作集合，其未声明的操作 MUST 视为不支持，master MUST NOT 把内置缺省清单中的操作补入自述清单。内置缺省清单仅在节点未自述清单（字段为空或解析失败）时作为缺省使用。

以自述为准而非与内置缺省取并集，是因为监听器节点可由第三方实现且协议各异：并集会把内置操作补回自述清单，让工具目录暴露节点实际不支持的操作（尤其是注入、进程克隆这类危险操作）。

#### Scenario: 新 worker 返回能力清单

- **WHEN** 节点在状态应答中返回合法的 `capability_json`
- **THEN** master 按该节点的规范标识判定清单效力并组装工具目录

#### Scenario: 旧 worker 兼容

- **WHEN** 节点未返回能力清单字段
- **THEN** master 按该节点类别的内置缺省清单处理，行为与旧版本一致

#### Scenario: 能力清单不含密钥

- **WHEN** 检查节点上报的能力清单
- **THEN** 清单 MUST NOT 含密钥材料

### Requirement: 任务下发应答携带稳定任务标识

`ListenerWorkerService.SendCommand` 的 `Ack` MUST 新增 additive 字符串字段 `task_id`，成功入队时 MUST 返回该任务在任务日志中的 UUID，失败时留空。`task_id` MUST NOT 使用内部纳秒回写令牌（该令牌只用于后门结果回报的 `(host_id, token)` 精确回写，不外泄到 RPC 应答）。未实现该字段的旧 worker 返回空值，master MUST 把空值视为「标识不可用」的降级信号而非错误；字段新增 MUST NOT 改变服务名、旧字段编号或既有调用语义。

#### Scenario: 下发成功回传标识

- **WHEN** master 调用 `SendCommand` 且任务成功入队
- **THEN** `Ack.ok=true` 且 `task_id` 为该任务日志 UUID，master 侧工具响应可透出该标识

#### Scenario: 旧 worker 空值降级

- **WHEN** 旧 worker 应答 `Ack.ok=true` 但 `task_id` 为空
- **THEN** master 不视为失败，任务类接口按「标识不可用」降级，任务日志仍可按主机查询

### Requirement: 任务结果查询支持可选过滤

`GetTaskResults` 请求 MUST 新增 additive 可选过滤字段：`task_id`、`type`、`time_from`、`time_to`、`limit`、`offset`；携带过滤时 worker MUST 只返回匹配记录并按任务时间倒序稳定排序（同秒内按任务日志 ID 决定次序）。master MUST 对返回结果按相同条件二次过滤，兼容忽略新字段的旧 worker（旧 worker 返回全量，由 master 裁剪）。过滤字段 MUST NOT 改变无过滤调用既有行为。

#### Scenario: 按任务标识精确查询

- **WHEN** master 携带 `host_id` 与 `task_id` 调用 `GetTaskResults`
- **THEN** 新 worker 只返回该任务（若存在），响应不含其他任务内容

#### Scenario: 旧 worker 全量回传

- **WHEN** 旧 worker 忽略过滤字段并返回该主机全部任务
- **THEN** master 在本侧按 `task_id` 过滤后再使用，调用方可见行为与精确查询一致

#### Scenario: 分页与稳定排序

- **WHEN** 同一主机同秒存在多条任务且调用方带 `limit/offset` 翻页
- **THEN** 各页之间不重不漏，多次调用同一页结果次序一致

### Requirement: HostInfoMsg 增加进程快照字段

`HostInfoMsg` MUST 增加 additive 字段 `process_json = 17` 与 `process_at = 18`。`process_json` MUST 承载最近一次 `0xA2` v2 快照的原始 JSON；`process_at` MUST 承载 http_bind_worker 收到该回报的 Unix 毫秒时间戳，`0` 表示未知。现有 `process` 字段 MUST 继续承载旧格式进程缓存（v2 回报时由 worker 从快照派生），三个字段 MUST NOT 混用。新增字段 MUST 为非破坏性演进，服务名、服务方法与既有字段语义 MUST NOT 改变。

#### Scenario: 新 worker 返回进程快照字段

- **WHEN** master 调用新 http_bind_worker 的 `GetHostInfo`
- **THEN** 应答 MUST 包含 `process_json` 与 `process_at`
- **AND** `process` MUST 仍为旧格式字符串，供旧调用方解析

#### Scenario: 旧调用方兼容

- **WHEN** 旧调用方按既有字段解析 `HostInfoMsg` 而不读取新字段
- **THEN** 解析结果与变更前一致
- **AND** 服务名、服务方法与既有字段语义 MUST NOT 改变

### Requirement: 进程快照字段的兼容处理

http_bind_worker MUST 在 `GetHostInfo` 应答中填充 `process_json` 与 `process_at`；`ListHosts` MAY 不返回进程缓存。旧 worker 不填新字段时 master MUST 按空串/`0` 处理。旧 worker 把 raw JSON 存入 `process` 且 `process_json` 为空时，master MUST 检测 `process` 是否以 `{` 开头并按 v2 解析；解析失败 MUST 按旧格式降级，MUST NOT 让接口失败。

#### Scenario: 旧 worker 不返回新字段

- **WHEN** master 调用旧 http_bind_worker 的 `GetHostInfo`
- **THEN** `process_json` MUST 为空串，`process_at` MUST 为 `0`
- **AND** master MUST 按 `process` 的内容决定按 v2 或旧格式解析

#### Scenario: 旧 worker 的 raw JSON

- **WHEN** 旧 worker 把新后门的 v2 JSON 原样写入 `process`
- **THEN** master MUST 检测首字符 `{` 并尝试按 v2 解析
- **AND** 解析失败时 MUST 按旧格式降级，MUST NOT 让接口失败

### Requirement: 插件元数据响应增加 BOF 清单字段

FileWorkerService 的 `ListFileMeta` 响应项 MUST 增加可选 `manifest` 字段，用于承载 BOF 插件的规范化清单（arch/entry/args）；非 BOF 插件与旧记录 MUST 返回空值。该字段 MUST 按非破坏性演进处理：方法签名、既有字段语义与其它服务行为 MUST 保持不变，旧调用方忽略该字段即可。`GetPluginMeta` 的既有契约 MUST 保持现状。

#### Scenario: 列出 BOF 插件时返回 manifest

- **WHEN** master 调用文件节点的 `ListFileMeta` 且类型为插件
- **THEN** BOF 插件项的 `manifest` MUST 包含该插件的架构、入口与参数清单
- **AND** 其 `id`/`key`/`extra` 等既有字段 MUST 与升级前一致

#### Scenario: 旧调用方解析新字段

- **WHEN** 未升级的调用方按既有字段解析 `ListFileMeta` 响应
- **THEN** 解析结果 MUST 与变更前一致
- **AND** 它 MUST 可以安全忽略 `manifest`

#### Scenario: 旧文件节点未返回 manifest

- **WHEN** master 调用未升级的 fileworker 且响应中没有 manifest
- **THEN** master MUST 把该插件视为非 BOF 或缺少清单
- **AND** 对 BOF 下发请求 MUST 明确报“文件节点未提供 manifest，请升级 fileworker”

### Requirement: 主机列表按需分页列举

`ListenerWorkerService` MUST 提供按需分页列举主机的方法 `ListHostsPaged(ListHostsReq) → ListHostsRsp`，供 master 在主机管理列表中只取当前页。既有 `ListHosts` MUST 保留，其语义与 wire 格式 MUST NOT 改变。

分页请求 MUST 支持四个可选参数：`limit`（每页条数，缺省 20、上限 200）、`offset`（跳过的条数，小于 0 时按 0 处理）、`keyword`（对本地 IP、出口 IP、主机名、运行账户与备注的模糊匹配，空值表示不过滤）、`status`（`online` / `offline`，空值或未知取值表示不过滤）。应答 MUST 返回当页主机，并给出四个计数：`total`（关键字与状态共同命中的条数，作为分页总数）、`all`（关键字过滤后的条数）、`online` 与 `offline`（关键字过滤后的在线与离线条数）。

节点 MUST 以自身的权威口径判定在线（内存会话与 `sleep + sleep * jitter_percent / 100 + 60` 的余量），MUST NOT 用数据库里可能过期的字段近似。列表排序 MUST 保持最近心跳倒序。

master MUST 优先调用该分页方法；节点返回 `UNIMPLEMENTED` 时 MUST 降级为「整表列举后由 master 本地过滤与分页」，降级路径 MUST 以节点返回的在线布尔值判定状态，MUST NOT 在 master 侧重算在线状态。探测该可选方法失败 MUST NOT 把错误写进节点台账的离线原因，MUST NOT 改变节点的在线状态。分页方法属可选能力，节点规范标识 `http/v1` MUST NOT 因此提升，旧节点 MUST 免升级、免重新探活。

#### Scenario: 只返回当前页主机

- **WHEN** master 以 `limit=20`、`offset=40` 调用分页列举方法
- **THEN** 应答只包含该节点排序后的第 41 至 60 台主机
- **AND** 应答同时给出 `total`（命中总数）与 `all`/`online`/`offline` 三个统计计数

#### Scenario: 关键字与状态过滤在节点侧完成

- **WHEN** master 以关键字「10.0.0」与状态 `offline` 调用分页列举方法
- **THEN** 节点只返回匹配关键字且判定为离线的主机
- **AND** 统计计数按关键字过滤后的集合给出

#### Scenario: 旧节点降级为本地分页

- **WHEN** master 调用分页列举方法收到 `UNIMPLEMENTED`
- **THEN** master 改用整表列举并在本地完成过滤与分页，返回页大小与统计口径与新节点一致
- **AND** 节点台账的离线原因 MUST NOT 出现该错误，节点在线状态 MUST NOT 改变

#### Scenario: 单次请求不得退化为整表拉取

- **WHEN** master 以超过上限的 `limit` 调用分页列举方法
- **THEN** 节点按上限截断该页条数，MUST NOT 因此返回该节点的全部主机

### Requirement: worker 状态应答声明节点能力特征

节点的 `meta_json` MUST 支持 `features` 字符串数组作为能力特征声明;监听器节点的载荷编译能力以 `builder_v1` 标识,文件节点的凭据握手能力以 `cred_handshake_v1` 标识,终端节点的数据面会话密钥能力以 `dp_key_v1` 标识。`features` 属 additive 字段,旧 master MUST 能安全忽略未知取值。master MUST 把 `features` 随 meta_json 原样落台账并在节点列表接口中透出,前端与 MCP 执行器 MUST 以台账中的声明作为能力判据;未声明时 MUST NOT 触发对应操作并给出未升级提示。

#### Scenario: 声明随台账流转

- **WHEN** 添加或探活一个上报 features 的节点
- **THEN** 台账 meta_json 保存 features,节点列表接口透出
- **AND** 未重新探活前升级节点不会让声明自动出现

#### Scenario: 未声明即 fail-closed

- **WHEN** 操作员或 MCP 对未声明 builder_v1 的节点发起载荷编译
- **THEN** 控制台不展示编译徽标、MCP 执行器返回未升级失败
- **AND** 不产生对节点的无效 RPC 或台账污染

#### Scenario: 数据面会话密钥能力声明

- **WHEN** 支持凭据握手的文件节点应答节点状态
- **THEN** 其 meta_json 的 features MUST 含 cred_handshake_v1
- **AND** 不支持的旧文件节点 MUST NOT 携带该标识

#### Scenario: 终端节点会话密钥能力声明

- **WHEN** 支持数据面会话密钥的终端节点应答节点状态
- **THEN** 其 meta_json 的 features MUST 含 dp_key_v1
- **AND** 该标识 MUST NOT 被解释为文件面的凭据握手能力

### Requirement: http 节点声明编译能力特征

http 节点 MUST 在 `meta_json.features` 中以 `builder_v1` 声明编译能力，声明条件为 `go` 工具链可用（PATH 可寻址）且 `beacons_dir` 模板树存在；条件不满足时 MUST NOT 携带该标识。`builder_v1` MUST 在 GetStatus 应答时现算，使探活即刷新。garble/UPX/Mangle/mingw 等可选工具的存在性 MUST NOT 进入该声明，仍由生成菜单按选项置灰表达。master MUST 把该声明随台账透出，并 MUST 在生成入口对未声明节点给出可读提示；提示 MUST NOT 阻断菜单拉取与生成调用（`GetBuilderMenu` 仍是编译可用性的权威探测，未声明的旧版本节点可能仍具备工具链）。

#### Scenario: 工具链齐全的节点声明能力

- **WHEN** http 节点的 go 工具链与模板树可用且应答 GetStatus
- **THEN** `meta_json.features` 含 `builder_v1`
- **AND** master 台账随添加/探活记录该声明并在节点列表透出

#### Scenario: 缺工具链的节点不声明

- **WHEN** http 节点缺少 go 工具链或模板树且应答 GetStatus
- **THEN** `meta_json.features` 不含 `builder_v1`
- **AND** 可选混淆工具的缺失不影响已满足的声明条件

#### Scenario: 运行期补装工具链后探活刷新

- **WHEN** 节点在运行期补装 go 工具链后被探活
- **THEN** 刷新后的台账 features 出现 `builder_v1`

#### Scenario: 未声明节点的软提示

- **WHEN** 操作员对台账未声明 `builder_v1` 的节点拉取生成菜单或发起生成
- **THEN** master 响应携带「节点未声明编译能力」的可读提示
- **AND** 菜单拉取与生成调用照常进行，不因提示被拒绝

### Requirement: 终端会话请求不再携带数据面密钥模式

`CreateSessionReq` MUST NOT 携带 `data_key_mode` 字段（字段号 5 保留不用）。`CreateSessionRsp` 返回的后门侧密钥 MUST 恒为 32 个十六进制字符（解码后 16 字节），由 pty_worker 按会话铸发；pty_worker MUST NOT 提供共享密钥模式，旧 master 不携带该字段时亦 MUST 得到同一形态的会话密钥。

#### Scenario: 会话密钥铸发

- **WHEN** master 请求建立终端会话
- **THEN** pty_worker MUST 铸发 32 个十六进制字符的后门侧密钥
- **AND** 该会话的后门侧帧 MUST 以该密钥加解密

#### Scenario: 旧字段被忽略

- **WHEN** 请求中带有已删除的 `data_key_mode` 字段
- **THEN** pty_worker MUST 忽略该字段并仍铸发 32 个十六进制字符的会话密钥
- **AND** MUST NOT 铸发 16 个字符的部署级通讯密钥

### Requirement: 文件节点授权接口返回统一凭据

FileWorkerService 的直传授权、操作员授权与临时上传授权三个接口 MUST 返回同一种凭据：32 位十六进制字符串（解码后 16 字节），由文件节点铸造并只存在于文件节点内存。三个接口的响应字段 MUST 统一命名为「凭据」语义，MUST NOT 再以「token」或「key」命名。被控端方向的凭据 MUST 同时充当该次数据面会话的加密密钥。凭据本体 MUST NOT 出现在列举类接口的返回中。

#### Scenario: 三类授权返回同形态凭据

- **WHEN** master 分别调用直传授权、操作员授权与临时上传授权三个接口
- **THEN** 三者返回的凭据 MUST 同为 32 位十六进制字符串
- **AND** 被控端方向的凭据 MUST 可直接用作该次数据面会话的加密密钥

#### Scenario: 列举不返回凭据本体

- **WHEN** master 列举某文件节点上存活的临时上传凭据
- **THEN** 返回的每一项只含凭据标识、申请人、创建时间、过期时间与状态
- **AND** 返回内容中 MUST NOT 出现凭据本体

### Requirement: 进程间 gRPC 明文传输且不提供对端身份保证

master 与五类 worker 之间的进程间 gRPC MUST 使用明文传输，不做加密，也 MUST NOT 加载、校验或比对任何进程间证书。五类 worker MUST NOT 在各自配置中保留进程间证书目录；http_bind_worker 保留的 `cert_dir` 只服务后门控制面 TLS 与后门 RSA 私钥，与进程间通讯无关。

进程间通道 MUST NOT 被当作对端身份保证：链路中间人可以直接读到明文 Bearer 令牌，从而取得对应节点的完全控制权。部署 MUST 把 gRPC 管理端口限制在受信网络内（容器编排下默认只绑回环），跨机部署 MUST 走内网 / VPN / SSH 隧道。

#### Scenario: 进程间调用以明文建立

- **WHEN** master 拨号调用某 worker 的 gRPC 接口
- **THEN** 该连接以明文建立，服务端不加载 TLS 凭据
- **AND** 调用方不校验对端证书链，也不比对证书指纹

#### Scenario: 链路中间人可直接取得节点令牌

- **WHEN** 处在 master 与节点之间的攻击者被动嗅探 gRPC 流量
- **THEN** 该节点的 access_key 以明文 Bearer 形式出现在流量中
- **AND** 攻击者可用该令牌冒充该节点发起调用

#### Scenario: 控制面 TLS 与进程间通讯互不影响

- **WHEN** http_bind_worker 启用了后门控制面 profile TLS
- **THEN** 控制面自签证书与后门 RSA 私钥仍照常生成与使用
- **AND** 进程间 gRPC 仍为明文，不加载这些证书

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

### Requirement: ListenerWorkerService 增加横向链路可选方法

`ListenerWorkerService` MUST 增加四个可选方法：

| 方法 | 请求 → 应答 | 语义 |
|---|---|---|
| `CreateLateralLink` | `CreateLateralLinkReq → CreateLateralLinkRsp` | 校验父级与参数、接收 `link_id` 并派生密钥、编译叶子载荷、经 `push_grants` 推文件节点、落 pending 链路、返回产物与地址 |
| `RevokeLateralLink` | `LateralLinkReq → Ack` | 关闭中继与链路会话、置 closed；幂等 |
| `ListLateralLinks` | `ListLateralLinksReq → LateralLinkList` | 按父级/状态列举；不含任何密钥 |
| `GetLateralTask` | `LateralLinkReq → LateralTaskRsp` | 仅对 pending/offline 且中继未连接的 link 返回 0xB6 内容 |

未实现时四个方法 MUST 回 `codes.Unimplemented`。master MUST 经可选调用路径调用，MUST NOT 把 `UNIMPLEMENTED` 写成节点台账的 `last_error`，MUST NOT 改变节点在线状态。

`CreateLateralLink` 的业务失败 MUST 以 `ok=false + message` 表达（父级离线、无 `lateral_parent_v1`、传输/平台不匹配、地址非法、超过 `max_links`/`max_depth`、编译工具链缺失、所选文件节点不可用），MUST NOT 用 gRPC 错误码。请求 MUST 携带所选文件节点的 `fileworker`/`file_rpc_addr`/`file_meta_json`（与 `GeneratePayload` 同构）与 `push_grants`；缺少时 MUST 以业务失败拒绝，MUST NOT 产出静默失联的载荷。成功时 MUST 返回非空 `link_id`、`object_key`、`filename`、`sha256`、`parent_addr`、`leaf_addr`、`transport`、`direction`；MUST NOT 返回 `link_key`/`relay_key`。`link_id` MUST 在节点内唯一；重复创建同一 `link_id` MUST 幂等失败并说明。

`ListLateralLinks` 返回的 `LateralLinkMsg` SHOULD 含 `object_key`/`filename`/`sha256`/`size_bytes` 供载荷下载与溯源；MUST NOT 含任何密钥。`lateral_link` 表 MUST 持久化这些产物元数据与 `link_id`/父级/子级/传输/方向/地址/状态/深度/备注，MUST NOT 持久化 `link_key`/`relay_key` 明文。

`GetLateralTask` 对 `active`、`closed`、`expired` 或中继已连接的 link MUST 返回业务失败并给出可读原因；返回的 `content` MUST 含 `relay_key`（`ws` 形式），MUST NOT 被节点持久化（任务日志只存掩码后的副本）。`RevokeLateralLink` 的 `purge=true` 时，若 link 已 `closed`/`expired`，节点 MUST 删除该记录并返回成功；对 active/pending 记录 MUST 拒绝 purge（先撤销）。`ListLateralLinks` 与 `RevokeLateralLink` MUST NOT 回显 `link_key`/`relay_key`。

#### Scenario: 创建链路返回产物

- **WHEN** master 对在线父级调用 `CreateLateralLink` 且参数合法
- **THEN** 应答 MUST `ok=true`，并含 `link_id`、`object_key`、`sha256`、`parent_addr`、`leaf_addr`
- **AND** MUST NOT 含任何密钥

#### Scenario: 非法父级

- **WHEN** 父级不在本节点、已离线或 `caps` 不含 `lateral_parent_v1`
- **THEN** 应答 MUST `ok=false` 且 message 指明具体原因
- **AND** MUST NOT 编译载荷、MUST NOT 落链路

#### Scenario: 已连接时取任务失败

- **WHEN** 链路 `active` 且中继在线，master 调 `GetLateralTask`
- **THEN** 应答 MUST `ok=false` 并提示中继已建立
- **AND** MUST NOT 返回 0xB6 内容

#### Scenario: 旧节点未实现

- **WHEN** 目标节点未实现四个方法
- **THEN** 四个调用 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示节点未升级，不写离线原因

### Requirement: HostInfoMsg 增加横向元数据字段

`HostInfoMsg` MUST 增加 additive 字段 `LateralInfo lateral = 20`，包含：`link_id`、`parent_host_id`、`root_host_id`、`depth`（根为 0，直接子级为 1）、`transport`、`direction`、`parent_addr`、`state`（`pending`/`active`/`offline`/`closed`/`expired`/`orphaned`）。直连主机的 `lateral` MUST 为空消息或空字段；旧 worker 未设置时 master MUST 按直连主机展示。

节点 MUST 在 `ListHosts`、`ListHostsPaged`、`GetHostInfo` 中一致返回该字段；MUST NOT 返回 `link_key`/`relay_key`/会话密钥。master MUST 在主机列表/详情展示父级、根、深度、传输、方向与状态，并据此显示「内网」标识与「断开链路」入口。

#### Scenario: 内网主机带链路元数据

- **WHEN** 叶子经链路完成 alive
- **THEN** `GetHostInfo` 的 `lateral.link_id`/`parent_host_id`/`root_host_id`/`depth`/`transport`/`direction`/`state` MUST 非空
- **AND** master MUST 把它显示为内网主机并挂在父级下

#### Scenario: 直连主机为空

- **WHEN** 主机通过直连控制面上线
- **THEN** `lateral` MUST 为空
- **AND** master MUST 不显示「内网」标识或「断开链路」

#### Scenario: 旧 worker 兼容

- **WHEN** 旧 worker 不认识 `lateral` 字段
- **THEN** 它 MUST 返回字段 0 值（空）
- **AND** 新 master MUST 按直连主机正常展示

### Requirement: 节点状态增加横向能力特征与清单

监听器节点实现横向能力时 MUST 在 `GetStatus` 的 `meta_json.features` 中声明 `lateral_v1`；实现数据面中转时 MUST 额外声明 `lateral_relay_v1`。`meta_json.extra.lateral` SHOULD 暴露 `protocol`（`xt-lateral/v1`）、`transports`、`max_links`、`max_depth`、`relay`（布尔）供展示；MUST NOT 放任何密钥。

`capability_json` SHOULD 声明 `host.lateral.list` / `host.lateral.create` / `host.lateral.close` / `host.lateral.remove` 四个操作；未实现对应方法时 MUST NOT 声明。`host.lateral.start` 是 master 编排动作（取任务内容后 `SendCommand`），不属于 worker 能力清单。master MUST 以 `features` 作为硬门控（未声明 `lateral_v1` 的节点不进入可创建集合），`extra` 只作展示、MUST NOT 据此做权限或安全判断。

#### Scenario: 新节点自述横向能力

- **WHEN** 支持横向的 listener 节点被添加/探活
- **THEN** `meta_json.features` MUST 含 `lateral_v1`
- **AND** `extra.lateral.protocol` MUST 为 `xt-lateral/v1`
- **AND** 台账 MUST 保存该特征供前端判定

#### Scenario: 旧节点无特征

- **WHEN** 旧 listener 节点未声明 `lateral_v1`
- **THEN** master MUST 在创建入口提示节点未升级
- **AND** MUST NOT 调用四个可选方法以外的编排路径

#### Scenario: 特征与清单一致

- **WHEN** 节点声明 `lateral_v1` 但能力清单声明了 `host.lateral.create`
- **THEN** 清单校验 MUST 要求节点实际实现 `CreateLateralLink`
- **AND** 声明与实现不一致时 SDK MUST 拒绝启动

### Requirement: CreateLateralLink 的投递扩展字段

`CreateLateralLinkReq` MUST 新增 additive 字段 `LateralExecOptions exec_options`（remote_name、cleanup、self_delete、ssh_port、credential_kind），`technique` 字段允许 `psexec`/`ssh`（既有 `manual` 语义不变）。`CreateLateralLinkRsp` MUST 新增 additive 字段 `temp_object_key`：technique 非 manual 且二次推送成功时为 temp 桶对象 key（`vb-lateral-<link_id>`），manual 时为空。旧 master 不传新字段时行为与现状完全一致；旧 worker 忽略新字段。

#### Scenario: manifest 同步

- **WHEN** `cd sdk && make spec` 重新生成清单
- **THEN** `rpc-manifest.json` MUST 包含 exec_options 字段与四个凭据方法且方法标注可选
- **AND** 规范标识 `http/v1` MUST NOT 变更（可选方法不升版）

### Requirement: FileWorkerService 凭据本四个可选方法

`FileWorkerService` MUST 新增可选方法 `PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential`（语义见 `credential-store` 能力）；配套消息形状见「FileWorkerService 凭据本消息形状」要求。全部请求携带 `operator` 供节点审计。业务失败 MUST 以 `ok=false` 应答；未实现 MUST 回 `UNIMPLEMENTED` 且 master 不得写离线原因（可选能力探测不污染节点离线原因的既有口径）。文件节点 MUST 在 `GetStatus` 的 `meta_json.features` 自述特征 `cred_store_v1`，实现与声明 MUST 启动期一致性校验；规范标识保持 `file/v1` 不变（可选新方法不升规范标识）。

#### Scenario: 业务失败不用 gRPC 错误码

- **WHEN** `PutCredential` 收到空 username
- **THEN** 应答 MUST 为 `ok=false` 带可读 message
- **AND** MUST NOT 返回 gRPC 错误状态

#### Scenario: secret 应答不落日志

- **WHEN** master 调用 `GetCredential` 成功
- **THEN** master 与节点两侧日志 MUST NOT 出现 secret 值
- **AND** secret 仅存在于编排线程内存直至拼入 0xB8 内容

#### Scenario: 旧文件节点降级

- **WHEN** master 向未实现凭据方法的文件节点调用 `ListCredentials`
- **THEN** 节点 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示「文件节点未升级」，MUST NOT 写台账离线原因

### Requirement: FileWorkerService 凭据本消息形状

四个凭据方法的配套消息 MUST 为：`PutCredentialReq`（fileworker 节点定位由连接本身承载，不含节点名字段；id 可空表示新建、username、kind、secret、remark、operator）→ `CredentialAck`（ok/message/id）；`ListCredentialsReq`（无过滤，v1 全量）→ `CredentialList`（`CredentialMsg` 仅元数据：id/username/kind/remark/created_by/created_at/last_used_at/use_count，MUST NOT 含明文或密文）；`GetCredentialReq`（id、operator）→ `CredentialSecretRsp`（ok/message/username/kind/secret）；`DelCredentialReq`（id、operator）→ `Ack`。

#### Scenario: 消息与 manifest 一致

- **WHEN** `cd sdk && make spec` 重生成清单
- **THEN** `rpc-manifest.json` 的方法请求/应答类型 MUST 与上述消息一一对应
- **AND** 四方法 MUST 标注可选

### Requirement: ProxyWorkerService 互联通道方法组

`ProxyWorkerService` MUST 新增三个可选方法 `CreateUpstreamLink(CreateUpstreamLinkReq) returns (UpstreamLinkRsp)`、`ListUpstreamLinks(Empty) returns (ListUpstreamLinksRsp)`、`RemoveUpstreamLink(UpstreamLinkIdReq) returns (Ack)`，实现节点在 `features` 中声明 `upstream_v1`。

`CreateUpstreamLinkReq` MUST 为：`link_id`（master 生成的幂等键）、`name`、`peer_addr`（上游代理节点 SOCKS5 出口 `host:port`）、`peer_forward_id`、`username`（等于上游转发 ID）、`password`（等于上游转发的客户端凭据）、`created_by`、`remark`。节点 MUST 校验参数、以一次真实 SOCKS5 握手 + CONNECT 验证通道可用、以节点本地密钥加密 `password` 后落库；验证失败 MUST 返回 `ok=false` 且不落记录。同一 `link_id` 同参数 MUST 幂等返回既有记录，参数或口令不一致 MUST 返回冲突错误。

`UpstreamLinkMsg` MUST 含 `id`、`name`、`peer_addr`、`peer_forward_id`、`status`（`active`/`error`）、`last_error`、`created_at`、`created_by`、`remark`、运行期 `bytes_in`/`bytes_out`/`active_conns` 与 `last_ok_at`；`password` MUST NOT 出现在任何应答中（`username` MAY 展示，即 `peer_forward_id`）。`ListUpstreamLinks` MUST 返回全部通道元数据与状态；`RemoveUpstreamLink` MUST 拒绝删除仍被非 closed 转发引用的通道并返回可读原因，删除不存在的通道 MAY 幂等成功。

三个方法未实现时 MUST 回 `codes.Unimplemented`；master MUST 走可选调用路径并只提示节点未升级，MUST NOT 写台账离线原因、MUST NOT 改变在线状态；方法 MUST NOT 提升规范标识（保持 `proxy/v1`）。`CreateUpstreamLink` 请求中的 `password` MUST NOT 写入节点系统日志、任务日志、审计或任何应答；master 侧记录审计时 MUST 只记两端节点与 `link_id`。

#### Scenario: 创建互联通道

- **WHEN** master 以 `link_id`、上游地址、`peer_forward_id`、用户名与口令调用 CreateUpstreamLink
- **THEN** 节点完成 SOCKS5 验证、加密落库并返回 `ok=true` 与不含口令的链路元数据
- **AND** 同一 `link_id` 重试返回既有记录，不重复握手

#### Scenario: 删除被引用的通道

- **WHEN** 调用 RemoveUpstreamLink 删除一条仍被 active 转发引用的通道
- **THEN** 节点 MUST 返回 `ok=false` 并提示先删除引用它的转发
- **AND** 链路记录与既有转发 MUST 保持不变

#### Scenario: 列表不含口令

- **WHEN** 调用 ListUpstreamLinks
- **THEN** 返回全部通道的元数据、状态与运行期计数
- **AND** MUST NOT 含 `password`、`password_cipher` 或上游转发 key

#### Scenario: 旧节点降级

- **WHEN** 目标节点未实现三个互联通道方法
- **THEN** 调用 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示节点未升级，不写离线原因、不改变在线状态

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

### Requirement: ProxyWorkerService 端口探测方法

`ProxyWorkerService` MUST 提供可选方法 `ProbePort(ProbePortReq) returns (ProbePortRsp)`，并 MUST 在节点 `features` 中以 `port_probe_v1` 声明其实现。`port=0` MUST 表示「推荐」：从节点内单调游标出发，跳过 `port_min..port_max` 中已被 active 转发占用、节点自身端口与试绑失败的端口，返回第一个可绑定端口（游标回绕），应答 `available` MUST 为 true；`port>0` MUST 表示「检查」：越界、节点保留端口、已被 active 转发占用、试绑失败均返回 `available=false` 与可读 `reason`，MUST NOT 因检查而长期占用端口、MUST NOT 改写任何转发记录。应答 MUST 带 `port`、`port_min`、`port_max` 与可选的当前占用端口 `taken_ports`。

#### Scenario: 推荐端口

- **WHEN** master 以 `port=0` 调用 ProbePort
- **THEN** 应答 `ok=true`、`port` 为区间内第一个可绑定端口、`available=true`，并带回 `port_min`/`port_max`
- **AND** 探测结束后该端口 MUST 不被节点继续占用；探测与真实创建之间的竞态 MUST 由创建时的真实绑定结果兜底（创建失败回 `bind_error`）

#### Scenario: 校验端口不可用

- **WHEN** master 以 `port>0` 检查一个越界、节点自身端口或已被 active 转发占用的端口
- **THEN** 应答 `ok=true`、`available=false` 与可读 `reason`
- **AND** MUST NOT 留下占用的监听器或改变既有转发

#### Scenario: 非法参数与区间配置非法

- **WHEN** master 以 `port<0` 调用 ProbePort，或节点的端口区间配置非法
- **THEN** 应答 MUST 为业务失败（`ok=false` 与可读原因）
- **AND** MUST NOT 用本机错误码拒绝

### Requirement: ProxyWorkerService 转发可达性探测方法

`ProxyWorkerService` MUST 提供可选方法 `ProbeForwardTarget(ProbeForwardReq) returns (ProbeForwardRsp)`，探测一条 `active` 转发的目标可达性并返回往返时延。`mode=socks5` 时 MUST 以完整 SOCKS5 客户端身份连接本机监听口（用户名=转发 ID、口令=该转发外部客户端凭据）并 CONNECT 到 `target`；`mode=port` 时 MUST 由节点为自身来源地址签发一张票据、连接本机监听口，并以数据通道配对成功作为可达、失败或超时作为不可达。转发不存在、已关闭、端口异常、无客户端凭据或目标不可达时 MUST 返回 `ok=false` 与可读原因；成功时 MUST 返回非负 `rtt_ms`。

#### Scenario: 经 SOCKS5 转发探测目标

- **WHEN** master 以某条 SOCKS5 转发的 `forward_id` 与目标 `host:port` 调用 ProbeForwardTarget
- **THEN** 节点通过本机 SOCKS5 监听口完成认证与 CONNECT，成功时返回 `ok=true` 与 `rtt_ms`
- **AND** 失败时返回可读原因；应答 MUST NOT 含客户端凭据、stream 密钥或控制 WS 地址

#### Scenario: 经固定目标转发探测自身目标

- **WHEN** master 以某条 `mode=port`、`active` 转发的 `forward_id` 调用 ProbeForwardTarget
- **THEN** 节点自签票据连接本机监听口，数据通道配对成功时返回 `ok=true` 与 `rtt_ms`
- **AND** 后门回报目标不可达或等待数据通道超时时返回 `ok=false` 与可读原因；探测 MUST NOT 改变转发记录与状态，自签票据 MUST 只被探测连接消费

#### Scenario: 不可探测的转发被拒绝

- **WHEN** master 对已关闭、端口异常或没有客户端凭据的转发调用 ProbeForwardTarget
- **THEN** 应答 MUST `ok=false` 并说明状态不可探测
- **AND** MUST NOT 触发任何目标拨号

#### Scenario: 参数与超时

- **WHEN** `target` 不是合法 `host:port`，或 `timeout_ms` 未指定、≤0、小于 1 秒
- **THEN** 非法目标 MUST 返回 `ok=false` 与可读原因
- **AND** 超时 MUST 依次取 10 秒、10 秒、1 秒
