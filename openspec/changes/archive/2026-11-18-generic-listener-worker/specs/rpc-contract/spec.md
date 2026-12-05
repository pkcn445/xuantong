# Spec Delta

## MODIFIED Requirements

### Requirement: gRPC 服务按职责划分为六套

gRPC 契约 MUST 划分为六套服务并只承载本域职责：MasterService 由 master 实现、仅供 worker 远程校验操作员令牌，其注册方法 MUST 标记为废弃并在收到注册请求时返回失败说明且 MUST NOT 写台账；ListenerWorkerService 由监听器节点实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法（0xB3/0xB5 对它只是普通任务中转）；PtyWorkerService 由 pty_worker 实现、供 master 状态查询与创建/关闭终端会话，pty 会话凭证仅在该服务面铸发；FileWorkerService 由 fileworker 实现、供 master 与监听器节点读写对象、查询元数据与申请直传授权；NcWorkerService 由 nc_worker 实现、供 master 管理 nc 反弹主机与铸发操作员终端凭证，nc 终端凭证仅在该服务面铸发；ProxyWorkerService 由 proxy_worker 实现、供 master 管理端口转发、铸发 16 位转发 key 与重新下发任务内容，转发凭证仅在该服务面铸发。任一服务 MUST NOT 代理其他服务的职责。

ListenerWorkerService MUST 为**协议中立**的监听器契约：master MUST NOT 约束或依赖监听器与后门之间的交互方式（传输协议、加密封装、上线握手、心跳机制），该交互 MUST 由监听器实现者自行定义；契约 MUST 只规定 master 与监听器之间可观测的接口（主机台账、指令下发、结果取回、节点状态）。

ListenerWorkerService MUST NOT 含流量塑形配置读写方法：塑形描述的是监听器与后门之间那一段的形态，属监听器自己的实现细节（内置 HTTP 监听器放在本地配置文件里，改配置重启生效），不属于 master 与监听器之间的契约。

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

- **WHEN** master 需要为某主机创建端口转发
- **THEN** master 只调用 ProxyWorkerService 的 CreateForward 铸发 16 位转发 key，并把 key 与目标作为普通任务内容经监听器节点下发
- **AND** 转发凭证 MUST NOT 出现在该任务内容之外的任何位置

#### Scenario: 监听器契约不约束后门交互方式

- **WHEN** 开发者实现一个 tcp 协议的监听器节点并接入 ListenerWorkerService
- **THEN** 契约不要求该节点实现任何 HTTP 专属的交互逻辑（信封、挂载前缀、心跳 GET 化等）
- **AND** master 对该节点的下发、取果与台账管理路径与 HTTP 监听器完全一致

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 的规范标识（如 http/v1、pty/v1、file/v2、nc/v1、proxy/v1）MUST 在 master 添加节点时通过状态查询获得并落库，master MUST 据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

规范标识的提升 MUST 区分两种情形：当服务接口与线上协议未变、仅因 master 新增依赖新 worker RPC 的内置操作而需要区分能力清单版本时（例如 file 节点由 `file/v1` 提升为 `file/v2`），master MUST 继续按节点类型选择服务接口，MUST NOT 因此中断对已添加节点与旧版本节点的调用，该提升 MUST NOT 被视为需要并行服务的破坏性演进；master MUST 以节点自述的规范标识判定该节点支持哪些内置操作，自述标识与内置缺省不一致时以自述为准。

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

#### Scenario: 文件节点规范标识提升不中断调用

- **WHEN** 台账中存有自述 `file/v1` 的旧文件节点，而 master 内置的文件类型缺省标识已提升为 `file/v2`
- **THEN** master 仍按 `file` 类型调用该节点的 FileWorkerService，调用不受影响
- **AND** 该节点被判定为不支持新版本才提供的内置操作，对应工具不出现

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

### Requirement: worker 状态应答声明节点能力特征

节点的 `meta_json` MUST 支持 `features` 字符串数组作为能力特征声明;监听器节点的载荷编译能力以 `builder_v1` 标识,文件节点与终端节点的数据面会话密钥能力以 `dp_key_v1` 标识。`features` 属 additive 字段,旧 master MUST 能安全忽略未知取值。master MUST 把 `features` 随 meta_json 原样落台账并在节点列表接口中透出,前端与 MCP 执行器 MUST 以台账中的声明作为能力判据;未声明时 MUST NOT 触发对应操作并给出未升级提示。

#### Scenario: 声明随台账流转

- **WHEN** 添加或探活一个上报 features 的节点
- **THEN** 台账 meta_json 保存 features,节点列表接口透出
- **AND** 未重新探活前升级节点不会让声明自动出现

#### Scenario: 未声明即 fail-closed

- **WHEN** 操作员或 MCP 对未声明 builder_v1 的节点发起载荷编译
- **THEN** 控制台不展示编译徽标、MCP 执行器返回未升级失败
- **AND** 不产生对节点的无效 RPC 或台账污染

#### Scenario: 数据面会话密钥能力声明

- **WHEN** 支持数据面会话密钥的文件节点或终端节点应答节点状态
- **THEN** 其 meta_json 的 features MUST 含 dp_key_v1
- **AND** 不支持的旧节点 MUST NOT 携带该标识

## REMOVED

### Requirement: HttpWorkerService 提供塑形配置读取与下发方法

**Reason**: 塑形配置回归监听器本地配置，由部署者自行编辑并重启监听器生效；master 与监听器之间的契约不再承载 HTTP 专属概念，服务名同时改为 ListenerWorkerService。

**Migration**: `GetProfile` / `SetProfile` 两个方法与 `ProfileReq` / `ProfileRsp` / `SetProfileReq` 三个消息从 `ListenerWorkerService` 服务定义中移除，塑形的存放位置、变更生效方式与启动告警由 http-beacon-profile 能力承载。

## MODIFIED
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

### Requirement: 任务下发应答携带稳定任务标识

`ListenerWorkerService.SendCommand` 的 `Ack` MUST 新增 additive 字符串字段 `task_id`，成功入队时 MUST 返回该任务在任务日志中的 UUID，失败时留空。`task_id` MUST NOT 使用内部纳秒回写令牌（该令牌只用于后门结果回报的 `(host_id, token)` 精确回写，不外泄到 RPC 应答）。未实现该字段的旧 worker 返回空值，master MUST 把空值视为「标识不可用」的降级信号而非错误；字段新增 MUST NOT 改变服务名、旧字段编号或既有调用语义。

#### Scenario: 下发成功回传标识

- **WHEN** master 调用 `SendCommand` 且任务成功入队
- **THEN** `Ack.ok=true` 且 `task_id` 为该任务日志 UUID，master 侧工具响应可透出该标识

#### Scenario: 旧 worker 空值降级

- **WHEN** 旧 worker 应答 `Ack.ok=true` 但 `task_id` 为空
- **THEN** master 不视为失败，任务类接口按「标识不可用」降级，任务日志仍可按主机查询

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
