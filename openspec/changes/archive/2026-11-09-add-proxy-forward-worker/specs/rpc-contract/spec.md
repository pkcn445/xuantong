# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: gRPC 服务按职责划分为四套`
- TO: `### Requirement: gRPC 服务按职责划分为六套`

## ADDED Requirements

### Requirement: ProxyWorkerService 承载端口转发代理节点职责

ProxyWorkerService MUST 由 proxy_worker 实现、供 master 调用，只承载端口转发代理域职责：状态查询、转发创建/关闭/删除/列表/备注与重新下发任务内容。服务 MUST 提供 `GetStatus`、`CreateForward`、`CloseForward`、`RemoveForward`、`ListForwards`、`SetForwardRemark`、`GetForwardTask`；MUST NOT 承载主机任务下发、终端会话、文件对象或 nc 反弹主机职责。

`CreateForward` MUST 接受 master 生成的 `forward_id` 并与 worker 侧记录保持幂等；应答 MUST 返回控制 WebSocket 地址、16 位 access key、监听端口与状态。`GetForwardTask` MUST 只对 active 且控制隧道未连接的转发返回四段任务内容，MUST NOT 对 closed/bind_error/已连接转发返回内容。`ListForwards` MUST NOT 返回 access key 或控制 WS 地址。

#### Scenario: master 创建转发

- **WHEN** master 调用 ProxyWorkerService.CreateForward 并携带 forward_id、端口、目标、主机与监听器信息
- **THEN** worker 绑定端口、生成 access key、持久化记录并在应答中一次性返回 key
- **AND** 同一 forward_id 重试返回同一记录与同一 key

#### Scenario: 列表不泄露凭证

- **WHEN** master 调用 ProxyWorkerService.ListForwards
- **THEN** 应答包含转发状态、端口、目标、主机、连接数与流量
- **AND** 不包含 access key 或控制 WebSocket 地址

#### Scenario: 重新下发任务内容

- **WHEN** master 对一条等待后门接入的 active 转发调用 GetForwardTask
- **THEN** worker 返回 `控制WS地址|16位key|目标地址|转发ID` 四段内容
- **AND** 对已连接或 closed 的转发返回失败 Ack

## MODIFIED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且证书自签

master、http_bind_worker、pty_worker、fileworker、nc_worker 与 proxy_worker 之间的所有 gRPC 通讯 MUST 使用 TLS 加密。每个进程 MUST 在各自的证书目录内自签生成 CA 与服务端证书并在后续启动复用，证书缺失时自动补齐。内部客户端 MUST 只加密而不校验服务端证书链，跨机部署无需分发 CA，对端身份改由 metadata 令牌认证。六进程 MUST 提供仅用于本机调试的关闭 TLS 开关（默认关闭），开启后服务端 MUST NOT 加载 TLS 凭据、客户端 MUST 改用明文连接。

#### Scenario: 节点首启自签证书并被不校验证书链的客户端接入

- **WHEN** 某 worker 首次启动且证书目录内不存在 CA 与服务端证书
- **THEN** 该进程自签生成 CA 与服务端证书（写入本机监听地址与公网地址）并以加密方式提供 gRPC 服务
- **AND** 另一进程以不校验证书链的客户端连接该 worker
- **THEN** 加密通道建立成功，连接不会因证书链不受信任而失败

#### Scenario: 本机调试关闭 TLS

- **WHEN** 进程以关闭 TLS 的调试开关启动
- **THEN** 该进程的 gRPC 服务端不加载 TLS 凭据，内部客户端改用明文连接
- **AND** 未开启该开关的默认部署
- **THEN** 进程间通讯全程加密

### Requirement: gRPC 服务按职责划分为六套

gRPC 契约 MUST 划分为六套服务并只承载本域职责：MasterService 由 master 实现、仅供 worker 远程校验操作员令牌，其注册方法 MUST 标记为废弃并在收到注册请求时返回失败说明且 MUST NOT 写台账；HttpWorkerService 由 http_bind_worker 实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法（0xB3/0xB5 对它只是普通任务中转）；PtyWorkerService 由 pty_worker 实现、供 master 状态查询与创建/关闭终端会话，pty 会话凭证仅在该服务面铸发；FileWorkerService 由 fileworker 实现、供 master 与 http_bind_worker 读写对象、查询元数据与申请直传授权；NcWorkerService 由 nc_worker 实现、供 master 管理 nc 反弹主机与铸发操作员终端凭证，nc 终端凭证仅在该服务面铸发；ProxyWorkerService 由 proxy_worker 实现、供 master 管理端口转发、铸发 16 位转发 key 与重新下发任务内容，转发凭证仅在该服务面铸发。任一服务 MUST NOT 代理其他服务的职责。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 需要向被控端投递文件
- **THEN** master 只编排任务内容与一次性令牌，实际字节流由被控端直连 fileworker
- **AND** worker 需要校验操作员令牌
- **THEN** worker 通过 MasterService 由 master 完成校验，worker 自身不持有用户库

#### Scenario: ws 服务面仅状态查询

- **WHEN** master 需要探活终端节点或编排超级终端会话
- **THEN** 原 WebSocketWorkerService 已随 websocket_bind_worker 骨架删除，pty 终端职责面由 PtyWorkerService 承接（GetStatus / CreateSession / CloseSession），nc 终端职责面由 NcWorkerService 承接
- **AND** master 对已删除的 ws 服务不存在任何调用路径

#### Scenario: NC 终端凭证与数据面职责分离

- **WHEN** master 需要为某条 nc 反弹主机打开终端
- **THEN** master 只调用 NcWorkerService 的 CreateOperatorSession 铸发一次性凭证，并把 nc 节点返回的终端地址交给浏览器
- **AND** 浏览器之后直连 nc 节点，终端字节流 MUST NOT 经 master 或其它 worker 中转

#### Scenario: 旧 worker 的注册请求被拒绝

- **WHEN** 未升级的 worker 二进制向 MasterService 发起注册调用
- **THEN** master 返回失败响应并说明注册已停用、需在前端添加节点
- **AND** master 台账 MUST NOT 因该请求新增或修改任何记录

#### Scenario: 代理转发凭证与数据面职责分离

- **WHEN** master 需要创建端口转发
- **THEN** master 只调用 ProxyWorkerService 的 CreateForward 获取控制 WS 地址与 16 位转发 key，并把 0xB5 下发给主机所属监听器节点
- **AND** 外部客户端与后门的转发字节流直连 proxy_worker，MUST NOT 经 master 或其它 worker 中转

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

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 的规范标识（如 http/v1、pty/v1、file/v1、nc/v1、proxy/v1）MUST 在 master 添加节点时通过状态查询获得并落库，master MUST 据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

#### Scenario: 规范标识上报与并行服务并存

- **WHEN** master 添加某节点时，其状态应答中的规范标识为 http/v1
- **THEN** master 台账中记录该标识并透出给控制台，当前实现按发现到的节点类型选定对应的服务实现
- **AND** 未来引入破坏性变更的并行服务
- **THEN** 添加时上报旧标识的 worker 仍可使用旧规范的服务，形成并存过渡期

#### Scenario: 代理节点上报 proxy/v1

- **WHEN** master 添加 proxy_worker
- **THEN** 状态应答自述规范标识 `proxy/v1`，master 按 `proxy` 类型调用 ProxyWorkerService
- **AND** 该标识不改变已添加节点按类型路由的行为

### Requirement: worker 状态查询返回节点身份与公开端点信息

worker 的 GetStatus MUST 返回节点名称、类型、规范标识、版本与 `meta_json`。`meta_json` MUST 为 JSON 文本：http 节点包含 `public_addr` 与 6 条控制面路由；file 节点包含 `api_addr`、`public_addr_api`、`public_addr_beacon` 与 7 条数据面路由；pty 节点包含 `public_addr` 与 `route_path`；nc 节点包含 `public_addr`、`route_path` 与 `shell_ports`；proxy 节点包含 `public_addr`、`route_path`、`forward_bind`、`forward_public_host`、`port_min` 与 `port_max`。master MUST 仅依赖该应答完成添加节点时的类型与公开端点发现。

#### Scenario: 添加 http 节点时取得公开端点

- **WHEN** master 向 http_bind_worker 请求 GetStatus
- **THEN** 应答包含节点名、`http` 类型、`http/v1` 规范标识、版本，以及含 public_addr 与 6 条 routes 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续生成后门时据此取回连地址与路由

#### Scenario: profile 摘要不含密钥材料

- **WHEN** master 读取 http 节点的 meta_json.profile
- **THEN** 摘要 MUST 只包含名称、scheme、前缀、编码、调度参数、TLS 开关、pin 与 UA 等非敏感字段
- **AND** MUST NOT 出现 beacon salt、RSA 私钥、部署密钥或会话密钥

#### Scenario: 添加 file 节点时取得公开端点

- **WHEN** master 向 fileworker 请求 GetStatus
- **THEN** 应答包含节点名、`file` 类型、`file/v1` 规范标识、版本，以及含 api_addr、public_addr_api、public_addr_beacon 与 7 条 routes 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续文件直传编排从台账读取数据面地址与路由

#### Scenario: ws 骨架返回空端点对象

- **WHEN** master 向已删除的 ws 骨架服务请求 GetStatus（仅历史兼容路径）
- **THEN** 该服务已不存在，master 不再对 ws 类型发起调用
- **AND** pty 与 nc 节点分别返回完整的终端端点 meta_json，不再有空端点对象

#### Scenario: 添加 pty 节点时取得终端端点

- **WHEN** master 向 pty_worker 请求 GetStatus
- **THEN** 应答包含节点名、`pty` 类型、`pty/v1` 规范标识、版本，以及含 public_addr 与 route_path 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续超级终端编排从台账读取终端端点地址

#### Scenario: 添加 nc 节点时取得终端端点与反弹端口

- **WHEN** master 向 nc_worker 请求 GetStatus
- **THEN** 应答包含节点名、`nc` 类型、`nc/v1` 规范标识、版本，以及含 public_addr、route_path 与 shell_ports 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续 NC 终端编排从台账读取终端端点地址，节点详情展示反弹监听端口

#### Scenario: 添加 proxy 节点时取得转发端点

- **WHEN** master 向 proxy_worker 请求 GetStatus
- **THEN** 应答包含节点名、`proxy` 类型、`proxy/v1` 规范标识、版本，以及含 public_addr、route_path、forward_bind、forward_public_host、port_min 与 port_max 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续代理转发编排从台账读取隧道地址与端口区间
