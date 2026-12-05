# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: 注册入参缺失或非法时拒绝登记`
- TO: `### Requirement: 添加节点入参缺失或非法时拒绝登记`
- FROM: `### Requirement: worker 上报规范标识作为版本路由依据`
- TO: `### Requirement: 添加节点时自动发现规范标识作为版本路由依据`
- FROM: `### Requirement: websocket_bind_worker 以最小骨架接入注册`
- TO: `### Requirement: websocket_bind_worker 以最小骨架接入纳管`

## REMOVED Requirements

### Requirement: worker 启动时向 master 注册一次并按固定间隔重试

**Reason**: 注册模型被 master 主动纳管取代，worker 不再产生任何指向 master 的启动 RPC。

**Migration**: 升级 worker 后，在 master 前端“节点管理”中用节点 IP、gRPC 端口与终端输出的 16 位密钥添加一次；master 台账中的存量记录继续有效。

### Requirement: 注册在后台进行且 worker 不依赖 master 存活即可自治

**Reason**: 注册流程删除后，“后台注册”不再存在；worker 不依赖 master 存活这一行为由新增要求《worker 启动与后台运行不产生指向 master 的 RPC》承接。

**Migration**: 无需操作；worker 的自治行为不变，且不再要求 master 地址可达。

### Requirement: worker 向 master 注册须携带部署级共享令牌

**Reason**: 不再有注册调用；部署级 rpc_token 只保留给对等 worker 调用与操作员令牌远程校验。

**Migration**: 无；rpc_token 仍需四进程一致以支持 http_bind_worker → fileworker 的产物推送。

## MODIFIED Requirements

### Requirement: master 按类型与实例名幂等更新 worker 台账

master MUST 在操作员添加节点时以 worker 类型与实例名作为联合键对台账执行 upsert：已存在同键记录时 MUST 原地更新其拨号地址、接入密钥密文、公开端点信息、版本与规范标识并刷新最后成功时间，同时 MUST 清空该记录的历史失败原因，且 MUST NOT 改变其添加时间顺序；不存在时 MUST 新建记录。台账 MUST 持久化在 master 自身的数据库中，master 重启后 MUST NOT 丢失已添加节点。除添加节点与探活刷新外，master MUST NOT 通过其他路径创建或修改台账记录。

#### Scenario: worker 更换监听地址后重启

- **WHEN** 某 http_bind_worker 更换 gRPC 地址后重启，操作员用新 IP 与端口重新添加同一实例名
- **THEN** master 台账中该类型的同实例名记录被原地更新为新地址，不产生第二条重复记录
- **AND** 该记录上的历史失败原因被清空，添加时间顺序保持不变

#### Scenario: master 重启后节点台账仍在

- **WHEN** master 进程重启
- **THEN** 先前添加的 http_bind_worker 与 fileworker 记录仍可从台账中列出
- **AND** 台账中的接入密钥密文仍可解密并用于后续拨号

#### Scenario: 已移除节点重启后不自动回册

- **WHEN** 管理员从台账移除某节点后，对端 worker 进程重启
- **THEN** 该节点 MUST NOT 自动重新出现在台账中
- **AND** 只有操作员再次添加该节点后，台账才出现对应记录

### Requirement: 添加节点入参缺失或非法时拒绝登记

master MUST 拒绝 IP 为空、端口非法、接入密钥为空或其长度不是 16 位的添加请求，MUST NOT 为其创建或修改任何台账记录，并 MUST 向调用方返回可读的失败原因。

#### Scenario: worker 上报空的接入密钥

- **WHEN** 操作员提交添加节点请求但未填写 16 位接入密钥
- **THEN** master 返回失败响应并说明接入密钥不能为空
- **AND** master 的台账中不出现该节点的记录

#### Scenario: worker 上报未知类型

- **WHEN** 目标节点应答 GetStatus，但自述的类型不是 http、ws、file 之一
- **THEN** master 返回失败响应并说明无法识别节点类型
- **AND** master 的台账中不出现该实例的记录

#### Scenario: 操作员提交非法端口

- **WHEN** 操作员提交的端口不是 1–65535 之间的整数
- **THEN** master 返回失败响应并说明端口非法
- **AND** master 的台账中不出现该节点的记录

### Requirement: worker 接入密钥以密文形式落库并按需解密复用

master MUST 在添加节点时把操作员录入的接入密钥用自身的加密主密钥做对称加密后落库，台账 MUST NOT 保存接入密钥明文；master 回调该 worker 时 MUST 从台账取出密文解密为明文并作为内部令牌随调用携带；解密失败时 MUST 拒绝本次调用并说明加密主密钥可能已变更。

#### Scenario: master 回调 worker 时解密密钥

- **WHEN** 操作员添加某 fileworker 成功
- **THEN** master 台账中该节点的密钥字段为密文，明文不出现在数据库中
- **AND** master 因业务需要调用该 fileworker 时，从台账取出密文解密为明文令牌后发起调用

#### Scenario: 加密主密钥被更换后无法解密

- **WHEN** master 的加密主密钥被更换，而台账中存有旧主密钥加密的密文
- **THEN** master 拒绝向该 worker 发起调用并返回密钥无法解密的错误

### Requirement: 添加节点时自动发现规范标识作为版本路由依据

master MUST 在添加节点时通过状态查询自动获取并持久化规范标识：http_bind_worker 为 `http/v1`、websocket_bind_worker 为 `ws/v1`、fileworker 为 `file/v1`，并在节点列表中透出该标识。master MUST 按节点类型选择对应的服务接口发起调用（http 调用 HttpWorkerService、ws 调用 WebSocketWorkerService、file 调用 FileWorkerService），MUST NOT 因规范标识取值不同而改变已添加节点的可调用性；破坏性协议演进 MUST 采用新增并行服务的方式实现，旧规范 MUST 保留过渡期。

#### Scenario: 两类 worker 上报不同规范标识

- **WHEN** 操作员分别添加一个 http_bind_worker、一个 websocket_bind_worker 与一个 fileworker
- **THEN** master 台账分别记录 `http/v1`、`ws/v1`、`file/v1`，节点列表按节点展示各自的规范标识
- **AND** master 对 http 类型节点调用 HttpWorkerService、对 ws 类型节点调用 WebSocketWorkerService、对 file 类型节点调用文件面服务

#### Scenario: 台账记录缺少规范标识

- **WHEN** 某 worker 的状态应答中规范标识为空
- **THEN** master 仍然登记该节点，节点列表中该节点的规范标识为空
- **AND** master 仍能按发现的节点类型正常调用它

### Requirement: 台账记录可按类型与名称移除且缺省目标稳定

master MUST 支持按 worker 类型与实例名从台账中移除记录，移除 MUST NOT 通知对端节点；移除后的节点 MUST NOT 因对端重启或运行而自动回册，只能由操作员重新添加。同一类型存在多个节点且调用方未显式指定目标时，master MUST 选择该类型中最早添加的一条作为缺省目标；对已存在记录的重新添加 MUST NOT 改变其添加时间顺序。

#### Scenario: 管理员移除一个节点

- **WHEN** 管理员在控制台移除台账中的某个 fileworker
- **THEN** 该记录从台账消失，且对端进程不会收到任何通知
- **AND** 该节点进程重启后 MUST NOT 自动回到台账，操作员重新添加后才再次出现

#### Scenario: 缺省文件节点的选取

- **WHEN** 台账中先后添加了 fileworker-a 与 fileworker-b，调用方未指定目标文件节点
- **THEN** master 选中最早添加的 fileworker-a 作为缺省目标
- **AND** 操作员重新添加已存在的 fileworker-a 时，其添加时间顺序不变，缺省目标仍为 fileworker-a

### Requirement: websocket_bind_worker 以最小骨架接入纳管

websocket_bind_worker 进程 MUST 以 worker 类型 `ws` 与规范标识 `ws/v1` 暴露 gRPC 服务，由操作员经 IP、端口与 16 位接入密钥添加后进入台账；master MUST 接受该类型并落入台账。该进程 MUST 通过 WebSocketWorkerService 提供状态查询接口供 master 按需探活，MUST NOT 提供后门回连监听或任何业务面（业务能力由后续提案扩展）。进程未运行时仅表现为该节点探活失败，MUST NOT 影响其他 worker 的添加与调用。

#### Scenario: ws 骨架注册入册并可探活

- **WHEN** 操作员在节点管理中添加一个运行中的 websocket_bind_worker
- **THEN** master 台账出现类型 `ws`、规范标识 `ws/v1` 的节点记录
- **AND** 操作员探活该节点时，master 按需拨号其状态查询接口并返回实时状态

#### Scenario: ws 骨架离线不影响其他节点

- **WHEN** websocket_bind_worker 进程停止运行
- **THEN** 该节点在节点列表中显示离线并携带探活失败原因
- **AND** http 与 file 类型节点的添加、调用与探活不受影响

### Requirement: 存量台账的 c2 类型记录一次性迁移为 http

master 升级启动时 MUST 把台账中既有的 `kind='c2'` 记录一次性改写为 `http`，其规范标识 `c2/v1` 同步改写为 `http/v1`；迁移 MUST NOT 产生同实例名的重复记录，MUST NOT 清空既有接入密钥与备注。迁移后的记录 MUST 继续可被 master 按需调用，无需操作员重新添加。

#### Scenario: 升级后旧节点记录并入新类型

- **WHEN** master 从旧版本升级启动，台账中存在 `kind='c2'` 的节点记录
- **THEN** 该记录被改写为 `kind='http'`、规范标识 `http/v1`，实例名与接入密钥保持不变
- **AND** 该记录无需重新添加即可继续被调用

#### Scenario: 升级后重新添加同实例名不产生重复记录

- **WHEN** 迁移完成后，操作员以前端添加同实例名的 http_bind_worker
- **THEN** master 按联合键原地更新该记录而非新建第二条

## ADDED Requirements

### Requirement: worker 启动后输出稳定的 16 位接入密钥

http_bind_worker、websocket_bind_worker 与 fileworker MUST 在 gRPC 监听建立成功后，每次启动都向终端输出完整的 16 位接入密钥、可拨号的 gRPC 监听地址与在 master 前端添加节点的提示。该密钥 MUST 复用配置同目录 `key.txt` 中既有的 access_key，MUST 在重启之间保持不变；只有显式执行密钥重置才轮换。

#### Scenario: 首次启动生成并输出密钥

- **WHEN** 某 worker 首次启动且同目录不存在 `key.txt`
- **THEN** worker 生成一个 16 位接入密钥写入 `key.txt`
- **AND** gRPC 监听建立成功后，终端输出该密钥、gRPC 地址与添加节点提示

#### Scenario: 重启复用同一密钥

- **WHEN** 某 worker 使用既有 `key.txt` 重启
- **THEN** 终端输出与上次相同的 16 位接入密钥
- **AND** master 台账中已添加的该节点无需重新添加即可继续被调用

#### Scenario: 重置密钥后需重新添加

- **WHEN** 操作员对该 worker 执行密钥重置并重启
- **THEN** 终端输出新的 16 位接入密钥
- **AND** master 使用台账中的旧密钥调用该节点失败，直到操作员用新密钥重新添加该节点

### Requirement: master 通过 IP、端口与 16 位接入密钥添加节点

master MUST 在控制台提供添加节点功能，入参 MUST 仅包含节点 IP、端口与 16 位接入密钥，MUST NOT 要求操作员预先选择节点类型或名称。添加成功 MUST 返回发现到的节点名称、类型、规范标识、版本与公开端点。节点不可达或密钥无效时 MUST 以可读失败返回，且 MUST NOT 写入台账。

#### Scenario: 添加在线节点

- **WHEN** 操作员输入在线 worker 的 IP、gRPC 端口与终端输出的 16 位密钥并提交
- **THEN** master 拨号该节点并用密钥完成鉴权，自动发现节点名称与类型后写入台账
- **AND** 操作员收到包含节点名称、类型与地址的成功响应

#### Scenario: 接入密钥错误

- **WHEN** 操作员输入的 16 位密钥与该节点实际密钥不一致
- **THEN** master 返回密钥校验失败的可读响应
- **AND** 台账中 MUST NOT 新增或修改任何记录

#### Scenario: 节点不可达

- **WHEN** 操作员输入的 IP 与端口无法建立 gRPC 连接
- **THEN** master 返回节点不可达的可读响应
- **AND** 台账中 MUST NOT 新增或修改任何记录

#### Scenario: 非管理员添加节点

- **WHEN** 普通用户调用添加节点接口
- **THEN** master 以权限不足拒绝该请求，不发起任何探测
- **AND** 台账中 MUST NOT 新增或修改任何记录

### Requirement: 添加节点时自动发现节点类型与公开端点

master MUST 依次尝试目标地址上的 HttpWorkerService、WebSocketWorkerService 与 FileWorkerService 的状态查询，并以实际应答的服务确定节点类型；MUST 从应答读取名称、规范标识、版本与 `meta_json`，把公开端点信息随台账保存。应答自述类型与应答服务不一致、名称为空或公开端点无法解析时，master MUST 拒绝添加。

#### Scenario: 自动识别 http 与 file 节点

- **WHEN** 操作员添加的地址分别属于 http_bind_worker 与 fileworker
- **THEN** master 按实际应答的服务分别落库为 `http` 与 `file` 类型
- **AND** 台账保存的状态应答包含 http 的 `public_addr` + `routes` 或 file 的 `api_addr` / `public_addr_api` / `public_addr_beacon` + `routes`

#### Scenario: 自述类型与应答服务不一致

- **WHEN** 目标节点由 HttpWorkerService 应答，但状态应答自述类型为 `file`
- **THEN** master 拒绝添加并返回类型不一致的可读错误
- **AND** 台账中不出现该节点记录

#### Scenario: 名称为空的状态应答

- **WHEN** 目标节点状态应答中的名称为空
- **THEN** master 拒绝添加并返回节点名不能为空的可读错误
- **AND** 台账中不出现该节点记录

### Requirement: 探活成功时刷新节点自述信息

master MUST 在节点探活成功后把应答中的版本、规范标识与 `meta_json` 写回台账，并刷新最后成功时间、清空失败原因；探活失败 MUST 只写入失败原因，MUST NOT 覆盖台账中已有的自述信息。

#### Scenario: 节点修改公开地址后探活刷新台账

- **WHEN** 某 http_bind_worker 运行中修改了公开回连地址，操作员随后探活该节点
- **THEN** master 用状态应答中的新 `meta_json` 覆盖台账中的公开端点信息
- **AND** 后续生成后门与回连地址查询使用新地址

#### Scenario: 探活失败不覆盖自述信息

- **WHEN** master 探活某节点时连接失败
- **THEN** 台账只更新失败原因，原有版本、规范标识与公开端点信息保持不变
- **AND** 节点恢复后再次探活成功即清空失败原因

### Requirement: worker 启动与后台运行不产生指向 master 的 RPC

http_bind_worker、websocket_bind_worker 与 fileworker MUST NOT 在启动、运行或重试周期内向 master 发起注册或任何周期性 RPC；master 不存在时，其控制面监听、gRPC 服务端与本地业务 MUST 照常可用。仅由操作员请求触发的远程令牌校验可以产生 worker→master 的按需调用。

#### Scenario: master 不存在时 worker 正常服务

- **WHEN** master 尚未启动或已宕机，而 worker 已完成自身监听启动
- **THEN** worker 持续接受后门回连、在本地派发任务并回写执行结果
- **AND** 启动与运行日志中 MUST NOT 出现注册失败或注册重试

#### Scenario: 长时间运行无周期 RPC

- **WHEN** worker 持续运行且没有操作员触发远程令牌校验
- **THEN** 该进程 MUST NOT 向 master 发起任何 gRPC 调用
- **AND** master 侧无需依赖任何来自 worker 的周期性消息即可维持台账
