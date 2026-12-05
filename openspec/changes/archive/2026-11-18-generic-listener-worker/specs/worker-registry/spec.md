# Spec Delta

## MODIFIED Requirements

### Requirement: 添加节点时自动发现节点类型与公开端点

master MUST 依次尝试目标地址上的 ListenerWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService 的状态查询，并以实际应答的服务确定节点类型；MUST 从应答读取名称、类别标识、规范标识、版本与 `meta_json`，把公开端点信息随台账保存。节点 `meta_json` MUST NOT 含流量塑形配置摘要——塑形是监听器自己的本地配置，master 不感知。应答自述类型与应答服务不一致、名称为空或公开端点无法解析时，master MUST 拒绝添加。

探测全部服务均无有效应答时，master MUST 给出可读错误；该错误 MUST 点明「目标若是旧版监听器节点，需与 master 同批升级」这一可能原因。

#### Scenario: 自动识别 http 与 file 节点

- **WHEN** 操作员添加的地址分别属于监听器节点、pty_worker、fileworker 与 nc_worker
- **THEN** master 按实际应答的服务分别落库为监听器节点类别、`pty`、`file` 与 `nc` 类型
- **AND** 台账保存的状态应答含监听器节点的 `public_addr`、pty 的 `public_addr` + `route_path`、file 的 `api_addr` / `public_addr_api` / `public_addr_beacon` + `routes`，或 nc 的 `public_addr` / `route_path` / `shell_ports`

#### Scenario: 自动识别 proxy 节点

- **WHEN** 操作员添加的地址属于 proxy_worker
- **THEN** master 落库为 `proxy` 类型
- **AND** 台账保存的状态应答包含 `public_addr` / `route_path` / `forward_bind` / `forward_public_host` / `port_min` / `port_max`

#### Scenario: 识别自声明协议标识的监听器节点

- **WHEN** 操作员添加的地址应答 ListenerWorkerService 且自述 `spec=tcp/v1`
- **THEN** master 落库为监听器节点类别，规范标识记为 `tcp/v1`
- **AND** master MUST NOT 因该标识不同于内置缺省而拒绝添加

#### Scenario: profile 摘要随探活刷新

- **WHEN** 操作员探活某节点
- **THEN** master MUST 用状态应答中的新 `meta_json` 覆盖台账中的公开端点信息
- **AND** 塑形配置摘要不再随台账流转——塑形是节点本地配置，master 不感知

#### Scenario: 密钥材料不回显

- **WHEN** 操作员查看节点台账或节点详情
- **THEN** 响应 MUST NOT 出现 beacon salt、RSA 私钥、部署密钥、会话密钥或接入密钥
- **AND** 页面 MUST NOT 提供修改已添加节点地址或密钥的入口

#### Scenario: 自述类型与应答服务不一致

- **WHEN** 目标节点由 ListenerWorkerService 应答，但状态应答自述类型为 `file`
- **THEN** master 拒绝添加并返回类型不一致的可读错误
- **AND** 台账中不出现该节点记录

#### Scenario: 名称为空的状态应答

- **WHEN** 目标节点状态应答中的名称为空
- **THEN** master 拒绝添加并返回节点名不能为空的可读错误
- **AND** 台账中不出现该节点记录

#### Scenario: 旧版监听器节点无法被识别

- **WHEN** 操作员添加的地址是未与 master 同批升级的旧版监听器节点
- **THEN** master 拒绝添加并返回可读错误，点明该节点可能是旧版监听器、需与 master 同批升级

### Requirement: 节点类别固定为五类且后续 worker 按功能归属

玄同 1.0 的节点类别 MUST 固定为五类：监听器节点、NC 节点、终端节点、文件管理节点、代理节点；当前 kind 映射为 `listener` / `nc` / `pty` / `file` / `proxy`。后续新增 worker MUST 按功能属性归入上述五类之一：监听与后门回连归监听器节点，裸 TCP 反弹归 NC 节点，终端会话中继归终端节点，文件/对象存储与传输归文件管理节点，端口转发代理归代理节点。MUST NOT 为单个 worker 新增第六个节点类别；类别内可扩展 kind 或规范标识，但类别集合 MUST NOT 因新增 worker 而变化。新 worker 无法归入任一类时，MUST 先通过 OpenSpec 变更扩展类别集合，扩展前 master MUST NOT 登记、控制台 MUST NOT 作为独立类别展示。

监听器节点类别 MUST 容纳**多种协议实现**：同一类别内可并存多种传输协议的监听器节点，其协议身份由各自上报的规范标识区分（如内置 HTTP 监听器上报 `http/v1`，其它协议监听器上报各自的协议标识）。控制台 MUST 按类别而非协议分组展示监听器节点，并 MUST NOT 因协议标识不同而把同类节点拆成不同类别。

#### Scenario: 新增终端类 worker 归入终端节点

- **WHEN** 新增一个提供终端会话中继能力的 worker，并在 GetStatus 中自述终端类规范标识
- **THEN** master 台账与节点管理把它归入终端节点
- **AND** 节点类别集合仍为五类，不新增第六类

#### Scenario: 类别内新增实现或规范标识

- **WHEN** 现有五类中的某一类新增一个协议实现或升级规范标识
- **THEN** 该 worker 仍归入其功能对应的既有类别
- **AND** kind 或 spec 可以扩展，但监听器、NC、终端、文件管理、代理五个类别名称与数量保持不变

#### Scenario: 监听器类别容纳多种协议实现

- **WHEN** 一个 HTTP 监听器节点与一个 tcp 监听器节点同时被添加
- **THEN** 两者在台账与控制台中同属监听器节点类别
- **AND** 两者的协议标识分别可见，操作员据此区分

#### Scenario: 无法归类的 worker

- **WHEN** 新 worker 的功能无法归入五类中的任何一类
- **THEN** master MUST NOT 将其登记为第六类节点，控制台 MUST NOT 展示独立类别
- **AND** 必须先通过 OpenSpec 变更扩展类别集合，扩展完成后才能纳管

## ADDED Requirements

### Requirement: 存量台账的 http 与 c2 类型记录一次性迁移为 listener

master MUST 在启动期把存量台账中 `kind=http` 与 `kind=c2` 的记录一次性迁移为监听器节点类别（`kind=listener`）。迁移 MUST 保留这些记录的名称、地址、接入密钥密文与其它字段，规范标识 MUST 置为 `http/v1`，MUST NOT 要求操作员重新添加节点或更换密钥。迁移 MUST 幂等——重复启动 MUST NOT 产生重复记录或报错。

#### Scenario: 升级后旧监听器记录并入监听器类别

- **WHEN** master 启动时台账中存有 `kind=http` 或 `kind=c2` 的记录
- **THEN** 这些记录被迁移为 `kind=listener`，规范标识为 `http/v1`
- **AND** 节点的接入密钥与地址不变，操作员无需重新添加节点

#### Scenario: 迁移幂等

- **WHEN** master 多次启动
- **THEN** 迁移只生效一次，不产生重复记录、不报错

### Requirement: 监听器节点按类别统一纳管并按协议标识区分

master MUST 以监听器节点类别（`kind=listener`）为键组织监听器节点的全部调用路径：按需拨号、探活、主机归属解析、公开端点读取与能力清单缺省 MUST NOT 依赖具体协议标识。协议标识 MUST 只用于区分同类节点的协议实现与判定其能力清单，MUST NOT 参与节点类别判定。

master MUST 接受自述任意合法协议标识的监听器节点，MUST NOT 因其协议标识不同于内置缺省而拒绝添加、拒绝调用或写入离线原因。

#### Scenario: 调用按类别而非协议

- **WHEN** master 向某监听器节点下发指令
- **THEN** 拨号依据台账中的类别标识与实例名，不依据协议标识
- **AND** 协议标识不同的两类监听器节点走完全相同的调用路径

#### Scenario: 自定义协议标识不影响可用性

- **WHEN** 某监听器节点自述 `spec=tcp/v1` 且 master 的内置缺省标识为 `http/v1`
- **THEN** master 对该节点的添加、探活与调用行为与内置 HTTP 监听器一致
- **AND** 该节点的能力清单以其自述为准，不被内置缺省清单覆盖

## REMOVED Requirements

### Requirement: 存量台账的 c2 类型记录一次性迁移为 http

**Reason**: 迁移目标类别已由 `http` 变更为监听器节点类别，本 requirement 的目标标识过时。

**Migration**: 迁移行为、保留字段与幂等要求由「存量台账的 http 与 c2 类型记录一次性迁移为 listener」完整承接——`c2` 与 `http` 两类存量记录均迁移为 `kind=listener`、规范标识 `http/v1`。

## MODIFIED
### Requirement: 台账透出节点能力特征供前端判定

worker 台账 MUST 随 meta_json 保存节点自述的 `features` 能力特征,并在节点列表接口对监听器节点透出 `features` 字段;刷新口径与 spec/capability_json 一致,仅在添加与探活时更新。节点列表 MUST NOT 因 features 缺失把节点判为异常;master 对依赖 features 的调用 MUST 先查台账声明,未声明时 fail-closed 并提示未升级,不发起对节点的无效调用。

#### Scenario: 探活刷新声明

- **WHEN** 监听器节点升级后操作员点一次探活
- **THEN** 台账 features 更新为新上报值,节点列表接口随之透出
- **AND** 该节点在载荷编译能力就绪后出现「编译」徽标

#### Scenario: 未声明节点不发起调用

- **WHEN** 台账中某监听器节点的 meta_json 不含 builder_v1
- **THEN** 节点列表不透出该能力,前端不展示「编译」徽标
- **AND** master 侧编译接口对该节点直接返回未升级提示而不拨号

### Requirement: 添加节点时自动发现规范标识作为版本路由依据

master MUST 在添加节点时通过状态查询自动获取并持久化规范标识：http_bind_worker 为 `http/v1`、pty_worker 为 `pty/v1`、fileworker 为 `file/v2`、nc_worker 为 `nc/v1`、proxy_worker 为 `proxy/v1`，并在节点列表中透出该标识。master MUST 按节点类型选择对应的服务接口发起调用（监听器节点调用 ListenerWorkerService、pty 调用 PtyWorkerService、file 调用 FileWorkerService、nc 调用 NcWorkerService、proxy 调用 ProxyWorkerService），MUST NOT 因规范标识取值不同而改变已添加节点的可调用性；破坏性协议演进 MUST 采用新增并行服务的方式实现，旧规范 MUST 保留过渡期。

节点升级后其规范标识的变化 MUST 通过探活刷新回台账；master MUST NOT 依据本地缺省值覆盖节点自述的规范标识。

#### Scenario: 添加节点时分别发现规范标识

- **WHEN** 操作员分别添加一个 http_bind_worker、一个 pty_worker、一个 fileworker、一个 nc_worker 与一个 proxy_worker
- **THEN** master 台账分别记录 `http/v1`、`pty/v1`、`file/v2`、`nc/v1`、`proxy/v1`，节点列表按节点展示各自的规范标识
- **AND** master 分别调用 ListenerWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService

#### Scenario: 台账记录缺少规范标识

- **WHEN** 某 worker 的状态应答中规范标识为空
- **THEN** master 仍然登记该节点，节点列表中该节点的规范标识为空
- **AND** master 仍能按发现的节点类型正常调用它

#### Scenario: 文件节点升级后探活刷新规范标识

- **WHEN** 操作员升级某个 file 节点到自述 `file/v2` 的版本并对其执行探活
- **THEN** master 台账中该节点的规范标识刷新为 `file/v2`
- **AND** 该节点在未探活前仍保留旧的规范标识，master 不擅自改写
