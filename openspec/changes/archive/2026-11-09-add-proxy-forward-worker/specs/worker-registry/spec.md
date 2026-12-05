# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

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

### Requirement: 添加节点时自动发现规范标识作为版本路由依据

master MUST 在添加节点时通过状态查询自动获取并持久化规范标识：http_bind_worker 为 `http/v1`、pty_worker 为 `pty/v1`、fileworker 为 `file/v1`、nc_worker 为 `nc/v1`、proxy_worker 为 `proxy/v1`，并在节点列表中透出该标识。master MUST 按节点类型选择对应的服务接口发起调用（http 调用 HttpWorkerService、pty 调用 PtyWorkerService、file 调用 FileWorkerService、nc 调用 NcWorkerService、proxy 调用 ProxyWorkerService），MUST NOT 因规范标识取值不同而改变已添加节点的可调用性；破坏性协议演进 MUST 采用新增并行服务的方式实现，旧规范 MUST 保留过渡期。

#### Scenario: 添加节点时分别发现规范标识

- **WHEN** 操作员分别添加一个 http_bind_worker、一个 pty_worker、一个 fileworker、一个 nc_worker 与一个 proxy_worker
- **THEN** master 台账分别记录 `http/v1`、`pty/v1`、`file/v1`、`nc/v1`、`proxy/v1`，节点列表按节点展示各自的规范标识
- **AND** master 分别调用 HttpWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService

#### Scenario: 台账记录缺少规范标识

- **WHEN** 某 worker 的状态应答中规范标识为空
- **THEN** master 仍然登记该节点，节点列表中该节点的规范标识为空
- **AND** master 仍能按发现的节点类型正常调用它

### Requirement: 添加节点时自动发现节点类型与公开端点

master MUST 依次尝试目标地址上的 HttpWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService 的状态查询，并以实际应答的服务确定节点类型；MUST 从应答读取名称、规范标识、版本与 `meta_json`，把公开端点信息随台账保存。应答自述类型与应答服务不一致、名称为空或公开端点无法解析时，master MUST 拒绝添加。

#### Scenario: 自动识别 http 与 file 节点

- **WHEN** 操作员添加的地址分别属于 http_bind_worker、pty_worker、fileworker 与 nc_worker
- **THEN** master 按实际应答的服务分别落库为 `http`、`pty`、`file` 与 `nc` 类型
- **AND** 台账保存的状态应答包含 http 的 `public_addr` + `routes`、pty 的 `public_addr` + `route_path`、file 的 `api_addr` / `public_addr_api` / `public_addr_beacon` + `routes`，或 nc 的 `public_addr` / `route_path` / `shell_ports`

#### Scenario: 自动识别 proxy 节点

- **WHEN** 操作员添加的地址属于 proxy_worker
- **THEN** master 落库为 `proxy` 类型
- **AND** 台账保存的状态应答包含 `public_addr` / `route_path` / `forward_bind` / `forward_public_host` / `port_min` / `port_max`

#### Scenario: profile 摘要随探活刷新

- **WHEN** 某 http_bind_worker 修改了 profile 并重启，操作员随后探活该节点
- **THEN** master MUST 用状态应答中的新 `meta_json` 覆盖台账中的公开端点与 profile 摘要
- **AND** 节点详情 MUST 展示新的非敏感摘要

#### Scenario: 密钥材料不回显

- **WHEN** 操作员查看节点台账或节点详情
- **THEN** 响应 MUST NOT 出现 beacon salt、RSA 私钥、部署密钥、会话密钥或接入密钥
- **AND** 页面 MUST NOT 提供修改已添加节点地址、密钥或 profile 的入口

#### Scenario: 自述类型与应答服务不一致

- **WHEN** 目标节点由 HttpWorkerService 应答，但状态应答自述类型为 `file`
- **THEN** master 拒绝添加并返回类型不一致的可读错误
- **AND** 台账中不出现该节点记录

#### Scenario: 名称为空的状态应答

- **WHEN** 目标节点状态应答中的名称为空
- **THEN** master 拒绝添加并返回节点名不能为空的可读错误
- **AND** 台账中不出现该节点记录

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
