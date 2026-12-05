# Worker 节点纳管与台账连接模型

## Purpose

本能力定义 master 与各类 worker（http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker）之间的节点纳管、台账维护与按需拨号调用模型。节点由操作员在 master 前端按 IP、端口与 16 位接入密钥添加，master 现场探测并持久化台账，按需拨活判定节点存活，并定义业务调用的连接生命周期与失败原因回写。核心约束是：worker 启动不注册、无周期心跳、连接用完即关、worker 自治不依赖 master 存活。本能力不覆盖后门回连协议、任务内容格式、文件直传凭证签发与 master 内部的业务编排逻辑，这些分属其他能力。

## Requirements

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

master MUST 拒绝 IP 为空、端口非法、接入密钥为空或其长度不是 16 位的添加请求，MUST NOT 为其创建或修改任何台账记录，并 MUST 向调用方返回可读的失败原因。节点自述类型 MUST 属于 `http`、`pty`、`file`、`nc`、`proxy` 之一；自述类型无法识别时 master MUST 拒绝登记。

#### Scenario: 操作员提交空的接入密钥

- **WHEN** 操作员提交添加节点请求但未填写 16 位接入密钥
- **THEN** master 返回失败响应并说明接入密钥不能为空
- **AND** master 的台账中不出现该节点的记录

#### Scenario: 节点自述类型无法识别

- **WHEN** 目标节点应答 GetStatus，但自述的类型不是 http、pty、file、nc、proxy 之一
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

master MUST 在添加节点时通过状态查询自动获取并持久化规范标识：http_bind_worker 为 `http/v1`、pty_worker 为 `pty/v1`、fileworker 为 `file/v1`、nc_worker 为 `nc/v1`、proxy_worker 为 `proxy/v1`，并在节点列表中透出该标识。master MUST 按节点类型选择对应的服务接口发起调用（监听器节点调用 ListenerWorkerService、pty 调用 PtyWorkerService、file 调用 FileWorkerService、nc 调用 NcWorkerService、proxy 调用 ProxyWorkerService），MUST NOT 因规范标识取值不同而改变已添加节点的可调用性；破坏性协议演进 MUST 采用新增并行服务的方式实现，旧规范 MUST 保留过渡期。

节点升级后其规范标识的变化 MUST 通过探活刷新回台账；master MUST NOT 依据本地缺省值覆盖节点自述的规范标识。

#### Scenario: 添加节点时分别发现规范标识

- **WHEN** 操作员分别添加一个 http_bind_worker、一个 pty_worker、一个 fileworker、一个 nc_worker 与一个 proxy_worker
- **THEN** master 台账分别记录 `http/v1`、`pty/v1`、`file/v1`、`nc/v1`、`proxy/v1`，节点列表按节点展示各自的规范标识
- **AND** master 分别调用 ListenerWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService

#### Scenario: 台账记录缺少规范标识

- **WHEN** 某 worker 的状态应答中规范标识为空
- **THEN** master 仍然登记该节点，节点列表中该节点的规范标识为空
- **AND** master 仍能按发现的节点类型正常调用它

#### Scenario: 节点升级后探活刷新规范标识

- **WHEN** 操作员升级某个 file 节点实现并对其执行探活（新实现自述 `file/v1` 与更完整的能力特征）
- **THEN** master 台账中该节点的规范标识刷新为 `file/v1`、能力特征与能力清单同步刷新
- **AND** 该节点在未探活前仍保留旧的规范标识，master 不擅自改写

### Requirement: master 对 worker 的每次调用按需拨号并用完即关

master MUST 为每一次面向 worker 的业务调用现场建立一条 gRPC 连接，调用结束后 MUST 立即关闭该连接；master MUST NOT 缓存或复用 worker 连接，也 MUST NOT 在没有业务请求时维持到 worker 的长连接。

#### Scenario: 连续两次下发命令

- **WHEN** master 先后两次向同一个 http_bind_worker 下发命令
- **THEN** 两次调用各自建立一条独立连接，并在各自返回后立即关闭
- **AND** master 侧不保留任何到该节点的常驻连接

#### Scenario: 调用过程中 worker 不可达

- **WHEN** master 拨号某 worker 但目标地址无法连通
- **THEN** 本次调用返回失败，连接被关闭且不残留未关闭的连接

### Requirement: 调用结果写回台账用于呈现节点可用性

master MUST 在每次面向 worker 的调用结束后把结果写回该节点台账。判定 MUST 区分两类结果：

- **节点已应答**：节点对本次请求作出了应答——包括业务失败（`Ack{ok:false}`）与以 gRPC 状态码形式返回的业务结果（`NOT_FOUND`、`INVALID_ARGUMENT`、`FAILED_PRECONDITION`、`ALREADY_EXISTS`、`PERMISSION_DENIED`、`RESOURCE_EXHAUSTED`、`UNIMPLEMENTED`、`INTERNAL` 等）。此时 master MUST 刷新该节点的最后成功时间并保持失败原因为空，MUST NOT 改变节点的在线状态。
- **通信失败**：master 未能与节点完成这一次请求——传输层失败（`UNAVAILABLE`、`DEADLINE_EXCEEDED`、`CANCELED`）、身份校验失败（`UNAUTHENTICATED`）与非 status 错误（`UNKNOWN`）。此时 master MUST 记录失败原因原文。

判定 MUST 采用「默认已应答」：除通信失败集合之外的一切错误码 MUST 视为节点已应答。新增的 gRPC 状态码 MUST 默认落在已应答一侧，通信失败集合 MUST 以显式枚举维护，MUST NOT 依赖「枚举所有业务结果码」的白名单。

master MUST NOT 因为调用了节点未实现的可选方法（`UNIMPLEMENTED`）而把该节点标记为离线——可选能力探测失败是能力缺失，不是节点故障。master MUST NOT 因为单次响应超出收包上限（`RESOURCE_EXHAUSTED`）而把该节点标记为离线。

节点列表 MUST 依据失败原因是否为空呈现节点在线状态与离线原因。

#### Scenario: 调用失败后节点列表显示离线原因

- **WHEN** master 调用某 http_bind_worker 失败（该节点已下线）
- **THEN** 台账中该节点的失败原因字段被写入本次错误信息
- **AND** 节点列表中该节点显示为离线并携带该失败原因

#### Scenario: 节点恢复后再次调用成功

- **WHEN** master 在节点恢复后再次调用同一 worker 并成功
- **THEN** 台账中该节点的失败原因被清空且最后成功时间被刷新
- **AND** 节点列表中该节点恢复为在线

#### Scenario: 业务结果不算节点故障

- **WHEN** master 调用某节点查询一个该节点不持有的对象，节点以 `NOT_FOUND` 应答
- **THEN** 台账中该节点的最后成功时间被刷新且失败原因保持为空
- **AND** 节点列表中该节点仍显示为在线

#### Scenario: 可选方法未实现不污染在线状态

- **WHEN** master 探测某节点的可选方法，节点以 `UNIMPLEMENTED` 应答
- **THEN** 台账中该节点的失败原因保持为空，在线状态不变

#### Scenario: 响应超出收包上限不算节点故障

- **WHEN** master 收到的响应超出客户端收包上限，调用以 `RESOURCE_EXHAUSTED` 结束
- **THEN** 台账中该节点的失败原因保持为空，在线状态不变
- **AND** 该响应体积 MUST NOT 大于客户端与服务端共同约定的收包上限

### Requirement: 节点存活依赖按需探活而非周期心跳

master MUST NOT 对台账中的节点发起周期性存活探测；节点列表接口 MUST 只读取台账而不产生任何 RPC；master MUST 在需要判断节点实时状态时按需拨号调用该节点的状态查询接口完成探活。

#### Scenario: 前端刷新节点列表

- **WHEN** 操作员在前端刷新节点列表
- **THEN** master 直接返回台账中的节点信息，不向任何 worker 发起 RPC
- **AND** 该响应不依赖 worker 进程是否在线

#### Scenario: 操作员点击节点查看状态

- **WHEN** 操作员点击某个节点查看其实时状态
- **THEN** master 按需拨号该节点调用状态查询接口，并把返回的实时状态透出给操作员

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

### Requirement: 主机归属按需解析并在失效后重新扫描

master MUST 维护主机到其所属 http_bind_worker 的归属映射，缓存命中时 MUST 直接返回归属节点；缓存未命中时 MUST 按需查询台账中的 http 类型节点以确定该主机归属，并把查询结果写入映射；主机被删除或对应 http_bind_worker 从台账移除时 MUST 清除相关映射。

归属解析 MUST 受调用方请求的 deadline 约束：MUST NOT 以「每节点固定超时 × 节点数」的方式无界等待，单台不可达节点 MUST NOT 耗尽本次请求的时间预算。master MUST 并发查询各 http 类型节点，MUST NOT 让台账顺序决定整体解析耗时；单节点查询 MUST 设有独立上限。

master MUST 区分两种解析失败：「所有 http 类型节点均不可达」与「有节点应答但不持有该主机」，两者 MUST 返回可区分的错误，MUST NOT 把节点不可达报成主机不存在。

节点明确应答「不持有该主机」时，master MUST 清除该主机的归属映射并重新解析，MUST NOT 依据被证伪的映射继续转发任务。

#### Scenario: master 重启后首次查询主机归属

- **WHEN** master 重启后首次收到针对某主机的命令请求，且归属映射为空
- **THEN** master 向台账中的 http 类型节点查询该主机，找到后记录归属并把命令转发给该节点

#### Scenario: 主机被删除

- **WHEN** 某台主机被从其所属 http_bind_worker 上删除
- **THEN** master 清除该主机与节点之间的归属映射
- **AND** 后续针对该主机的请求不再命中缓存

#### Scenario: 不可达节点不拖垮整体解析

- **WHEN** 台账中有多个 http 类型节点，其中若干台不可达，而目标主机归属的节点可达
- **THEN** master 在本次请求的时间预算内完成归属解析并把命令转发给持有该主机的节点
- **AND** 解析耗时不随不可达节点的数量线性增长

#### Scenario: 节点不可达与主机不存在可区分

- **WHEN** 台账中的全部 http 类型节点均不可达，master 无法解析某台主机的归属
- **THEN** master 返回「节点不可达」语义的错误
- **AND** 该错误 MUST NOT 被表述为主机不存在

#### Scenario: 归属映射被证伪后重新解析

- **WHEN** master 依据归属映射把请求转发给某节点，而该节点明确应答不持有该主机
- **THEN** master 清除该主机的归属映射并重新解析归属
- **AND** 重新解析到持有该主机的节点后，把请求转发给该节点

### Requirement: proxy_worker 以代理节点类型接入纳管

proxy_worker MUST 以 worker 类型 `proxy` 与规范标识 `proxy/v1` 暴露 gRPC 服务，由操作员经 IP、gRPC 端口与 16 位接入密钥添加后进入台账；master MUST 在添加时经状态查询自动发现其类型、实例名、版本与公开端点信息（数据面地址、隧道路由、转发绑定地址、对外展示主机、端口区间）并落库。该进程 MUST 遵循统一连接模型：启动不注册、无周期心跳、按需探活；进程未运行时仅表现为该节点探活失败，MUST NOT 影响其他 worker 的添加与调用。

#### Scenario: 代理节点添加后入册并可探活

- **WHEN** 操作员在节点管理中添加一个运行中的 proxy_worker
- **THEN** master 台账出现类型 `proxy`、规范标识 `proxy/v1` 的节点记录，携带数据面地址、隧道路由、绑定地址、对外展示主机与端口区间
- **AND** 操作员探活该节点时，master 按需拨号其状态查询接口并返回实时状态、活跃转发数与当前 stream 数

#### Scenario: 代理节点离线不影响其他节点

- **WHEN** proxy_worker 进程停止运行
- **THEN** 该节点在节点列表中显示离线并携带探活失败原因
- **AND** http、pty、file 与 nc 类型节点的添加、调用与探活不受影响

#### Scenario: 代理节点端口区间可见

- **WHEN** 操作员查看代理节点详情
- **THEN** 节点信息包含转发绑定地址、对外展示主机与端口区间
- **AND** 该信息来自节点自述的 `meta_json`，不需要 master 额外拨号

### Requirement: pty_worker 以终端节点类型接入纳管

pty_worker 进程 MUST 以 worker 类型 `pty` 与规范标识 `pty/v1` 暴露 gRPC 服务，由操作员经 IP、端口与 16 位接入密钥添加后进入台账；master MUST 在添加时经状态查询自动发现其类型、实例名、版本与终端端点公开地址并落库。该进程 MUST 遵循统一连接模型：启动不注册、无周期心跳、按需探活；进程未运行时仅表现为该节点探活失败，MUST NOT 影响其他 worker 的添加与调用。

#### Scenario: pty 节点添加后入册并可探活

- **WHEN** 操作员在节点管理中添加一个运行中的 pty_worker
- **THEN** master 台账出现类型 `pty`、规范标识 `pty/v1` 的节点记录，携带其终端端点公开地址
- **AND** 操作员探活该节点时，master 按需拨号其状态查询接口并返回实时状态

#### Scenario: pty 节点离线不影响其他节点

- **WHEN** pty_worker 进程停止运行
- **THEN** 该节点在节点列表中显示离线并携带探活失败原因
- **AND** http 与 file 类型节点的添加、调用与探活不受影响

### Requirement: nc_worker 以 nc 监听器节点类型接入纳管

nc_worker MUST 以 worker 类型 `nc` 与规范标识 `nc/v1` 暴露 gRPC 服务，由操作员经 IP、gRPC 端口与 16 位接入密钥添加后进入台账；master MUST 在添加时经状态查询自动发现其类型、实例名、版本与公开端点信息（操作员数据面地址、随机路由与反弹监听端口）并落库。该进程 MUST 遵循统一连接模型：启动不注册、无周期心跳、按需探活；进程未运行时仅表现为该节点探活失败，MUST NOT 影响其他 worker 的添加与调用。

#### Scenario: nc 节点添加后入册并可探活

- **WHEN** 操作员在节点管理中添加一个运行中的 nc_worker
- **THEN** master 台账出现类型 `nc`、规范标识 `nc/v1` 的节点记录，携带操作员终端端点地址、随机路由与反弹监听端口
- **AND** 操作员探活该节点时，master 按需拨号其状态查询接口并返回实时状态与在线连接数

#### Scenario: nc 节点离线不影响其他节点

- **WHEN** nc_worker 进程停止运行
- **THEN** 该节点在节点列表中显示离线并携带探活失败原因
- **AND** http、pty 与 file 类型节点的添加、调用与探活不受影响

#### Scenario: nc 节点的反弹端口可见

- **WHEN** 操作员查看 nc 节点详情
- **THEN** 节点信息包含该节点配置的反弹监听端口列表
- **AND** 该列表来自节点自述的 `meta_json`，不需要 master 额外拨号

### Requirement: 存量台账的 ws 类型记录一次性清理

master 升级启动时 MUST 把台账中既有的 `kind='ws'` 记录一次性删除；该类别对应的是早期版本的 websocket_bind_worker 骨架进程，从未承载业务（仅状态查询骨架），其记录 MUST NOT 迁移为 `pty`（pty_worker 是新进程、持有新的接入密钥，需操作员重新添加）。清理 MUST NOT 影响其他类型记录，MUST NOT 产生重复记录。

#### Scenario: 升级后 ws 骨架记录消失

- **WHEN** master 从带 websocket_bind_worker 的版本升级启动，台账中存在 `kind='ws'` 的记录
- **THEN** 该记录被删除，http 与 file 类型记录保持原样
- **AND** 操作员添加 pty_worker 后以 `pty` 类型正常入册

### Requirement: worker 启动后输出稳定的 16 位接入密钥

http_bind_worker、pty_worker、fileworker、nc_worker 与 proxy_worker MUST 在 gRPC 监听建立成功后，每次启动都向终端输出完整的 16 位接入密钥、可拨号的 gRPC 监听地址与在 master 前端添加节点的提示。该密钥 MUST 复用配置同目录 `key.txt` 中既有的 access_key，MUST 在重启之间保持不变；只有显式执行密钥重置才轮换。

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

http_bind_worker、pty_worker、fileworker、nc_worker 与 proxy_worker MUST NOT 在启动、运行或重试周期内向 master 发起注册或任何周期性 RPC；master 不存在时，其控制面监听、gRPC 服务端与本地业务 MUST 照常可用。仅由操作员请求触发的远程令牌校验可以产生 worker→master 的按需调用。

#### Scenario: master 不存在时 worker 正常服务

- **WHEN** master 尚未启动或已宕机，而 worker 已完成自身监听启动
- **THEN** worker 持续接受后门回连、nc 反弹连接或代理隧道连接、在本地派发任务并回写执行结果
- **AND** 启动与运行日志中 MUST NOT 出现注册失败或注册重试

#### Scenario: 长时间运行无周期 RPC

- **WHEN** worker 持续运行且没有操作员触发远程令牌校验
- **THEN** 该进程 MUST NOT 向 master 发起任何 gRPC 调用
- **AND** master 侧无需依赖任何来自 worker 的周期性消息即可维持台账

### Requirement: 节点台账持久化并透出状态详情

master MUST 在添加节点或按需探活成功时，把该节点 `GetStatus` 返回的 `detail_json` 一并持久化到台账；节点列表 MUST 返回最近一次持久化的 `detail_json`，从未取得时 MUST 返回空对象；master MUST 把 `detail_json` 作为不透明 JSON 原样透出，MUST NOT 依赖其内部字段做调度或路由决策。

#### Scenario: 添加节点时保存状态详情

- **WHEN** 操作员添加一个节点且该节点在 `GetStatus` 中返回了 `detail_json`
- **THEN** master 把该 JSON 与节点台账一并保存，节点列表可返回同一内容

#### Scenario: 探活刷新状态详情

- **WHEN** 操作员对已添加节点执行按需探活且节点返回了新的 `detail_json`
- **THEN** master 用新内容覆盖台账中的旧状态详情

#### Scenario: 旧台账缺少状态详情

- **WHEN** 节点列表读取一条在本能力上线前添加、没有 `detail_json` 的台账记录
- **THEN** master 返回空对象而不是报错，节点仍可正常展示与调用

### Requirement: 添加节点可携带备注

添加节点请求 MAY 携带备注；master MUST 在校验通过后把非空备注写入台账；对同一类型与实例名的节点重新添加时，非空备注 MUST 覆盖旧备注，空备注 MUST 保留台账中已有备注，MUST NOT 因重新添加而清空人工标注。

#### Scenario: 添加节点时填写备注

- **WHEN** 操作员添加节点并填写备注
- **THEN** master 在台账中保存该备注，节点列表返回同一内容

#### Scenario: 重新添加节点未填写备注

- **WHEN** 操作员对已存在节点重新添加且未填写备注
- **THEN** 台账中的原备注保持不变

#### Scenario: 重新添加节点填写新备注

- **WHEN** 操作员对已存在节点重新添加并填写了新备注
- **THEN** 台账中的备注被更新为新内容

### Requirement: 节点列表不回显接入密钥

节点列表、探活与节点详情响应 MUST NOT 以明文、掩码或片段形式返回接入密钥；接入密钥 MUST 只在 master 内部解密后用于拨号，MUST NOT 出现在任何面向浏览器的响应中。

#### Scenario: 查询节点列表

- **WHEN** 操作员请求节点列表
- **THEN** 响应只包含节点名、类型、地址、规范标识、版本、在线状态、时间与备注等字段，不包含接入密钥

#### Scenario: 探活节点

- **WHEN** 操作员请求对某节点执行按需探活
- **THEN** 响应返回节点自述状态，不包含接入密钥或其片段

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

### Requirement: 节点添加与探活时拉取并持久化能力清单

master MUST 在添加节点与探活成功时读取 `GetStatus` 应答中的 `capability_json`，校验其符合 `xt-caps/v1` 格式后写入台账的能力清单列；探活失败 MUST NOT 覆盖已有能力清单。校验失败或字段为空时 MUST NOT 拒绝该节点：master MUST 回落到该节点类型的内置缺省能力清单用于展示与工具组装，并记入系统日志。台账列表 MUST 透出能力清单来源（节点自述/内置缺省）。

#### Scenario: 新 worker 上报能力清单

- **WHEN** 操作员添加一个在 `GetStatus` 中返回合法 `capability_json` 的 worker
- **THEN** 台账保存该清单，节点详情展示其声明的操作集合与风险档

#### Scenario: 旧 worker 未上报

- **WHEN** 操作员添加一个 `capability_json` 为空的旧版 worker
- **THEN** 添加成功，master 使用其类型的内置缺省能力清单
- **AND** 台账把来源标记为内置缺省

#### Scenario: 清单格式非法

- **WHEN** worker 上报的 `capability_json` 不是合法 JSON 或不符合 `xt-caps/v1`
- **THEN** 节点仍被登记且可正常调用，系统日志记录校验失败原因，展示回落内置缺省清单

#### Scenario: 探活刷新清单

- **WHEN** worker 升级后修改了能力清单并重启，操作员随后探活该节点
- **THEN** 台账能力清单被新内容覆盖，工具目录在下次查询时反映新操作集合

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
