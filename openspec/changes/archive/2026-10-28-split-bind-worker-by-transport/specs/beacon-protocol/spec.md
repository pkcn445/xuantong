# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: 任务内容由 master 拼装、c2worker 只负责排队`
- TO: `### Requirement: 任务内容由 master 拼装、http_bind_worker 只负责排队`

## MODIFIED Requirements

### Requirement: 控制面与数据面路由条数固定

控制面路由 MUST 恰好 6 条、数据面路由 MUST 恰好 7 条。worker 启动时若配置中的路由条数与约定不符，MUST 拒绝启动并报出实际条数，绝不静默重生成（路由一变，已编译的后门会全部失联且只拿到伪装页、无任何报错）；仅当路由字段为空时才自动生成一批并落盘。

#### Scenario: 路由条数不符时拒绝启动

- **WHEN** http_bind_worker 启动时配置中的控制面路由条数不是 6 条
- **THEN** http_bind_worker MUST 拒绝启动并提示控制面路由应为 6 条、当前为多少条
- **AND** MUST NOT 自动重新生成路由

#### Scenario: 数据面路由条数不符时拒绝启动

- **WHEN** fileworker 启动时配置中的数据面路由条数不是 7 条
- **THEN** fileworker MUST 拒绝启动并提示数据面路由应为 7 条、当前为多少条
- **AND** MUST NOT 自动重新生成路由

#### Scenario: 路由字段为空时自动生成

- **WHEN** worker 首次启动且配置里的路由字段为空
- **THEN** worker MUST 生成规定条数的随机路由并落盘，供后门编译时写入

### Requirement: 控制面下标语义固定

控制面 MUST 保持 6 个固定下标：0 上线、1 心跳取任务、2 结果回报、3 进程回报、4 超级终端、5 目录回报。后门 MUST 按同一下标回连；调整下标顺序 MUST 同步修改后门模板源码，否则已生成的后门会全部失联。下标 4 的终端 WebSocket 服务 MUST 只由具备实时连接的传输控制面（websocket 控制面）挂载；http 控制面 MUST NOT 挂载该下标，未挂载路由按未匹配路由处理（返回伪装响应）。

#### Scenario: 上线与心跳走各自下标

- **WHEN** 后门首次上线
- **THEN** 后门 MUST 使用控制面下标 0 发起上线握手
- **AND** 后续每次心跳 MUST 使用下标 1 领取任务

#### Scenario: 结果与进程、目录回报走各自下标

- **WHEN** 后门回传任务执行结果
- **THEN** 后门 MUST 使用控制面下标 2 回报
- **AND** 进程列表 MUST 经下标 3 回报，目录列表 MUST 经下标 5 回报

#### Scenario: 超级终端走下标 4

- **WHEN** 具备实时连接的后门收到终端任务并回连
- **THEN** 该后门 MUST 以 WebSocket 方式连接其传输控制面下标 4 的路径（该挂载由 websocket 控制面提供，http 控制面不提供）

#### Scenario: 超级终端下标在 http 控制面不挂载

- **WHEN** 客户端以 WebSocket 方式访问 http 控制面下标 4 的路由
- **THEN** 该路由未被业务挂载，按未匹配路由返回伪装拦截页
- **AND** 路由条数与下标布局保持不变，存量已生成的后门仍按原下标回连其余通道

### Requirement: 上线为两阶段握手且主机标识即会话密钥

上线 MUST 是两阶段握手：后门先用通讯密钥加密 `getlive` 发起握手，http_bind_worker 下发一个新的会话密钥；后门再用新密钥加密主机信息上报，http_bind_worker 落库并确认上线。主机标识 MUST 等于该会话密钥；同一主机重复上线 MUST 更新既有记录而不是插入重复行。

#### Scenario: 首次上线的两阶段

- **WHEN** 后门用通讯密钥加密 `getlive` 请求控制面下标 0
- **THEN** http_bind_worker MUST 生成一个新的会话密钥并通过响应的 Cookie 下发
- **AND** 后门用新密钥加密主机信息再次上报时，http_bind_worker MUST 落库并返回上线成功

#### Scenario: 重复上线不产生重复记录

- **WHEN** 同一台后门用已确认的会话密钥再次上报主机信息
- **THEN** http_bind_worker MUST 更新既有主机记录
- **AND** MUST NOT 插入第二行主机记录，人工备注 MUST 保留

### Requirement: 任务内容由 master 拼装、http_bind_worker 只负责排队

任务类型码与任务内容 MUST 由 master 拼好，http_bind_worker 只负责把任务入队并落任务日志，不解析、不改写内容。任务队列 MUST 是按主机维度的先进先出队列，一次心跳 MUST 只取走一条任务，队列中的其余任务 MUST 保留等待后续心跳。

#### Scenario: 连续下发两条命令按序领取

- **WHEN** master 在同一秒内向同一主机先后下发两条命令任务
- **THEN** http_bind_worker MUST 把两条任务按先后顺序排入该主机的队列
- **AND** 后门第一次心跳 MUST 只取走第一条、第二次心跳 MUST 取走第二条

#### Scenario: 队列为空时不发任务

- **WHEN** 后门心跳时该主机队列为空
- **THEN** http_bind_worker MUST 以"无任务"状态应答
- **AND** 后门 MUST 把该应答视作心跳正常并继续按自身节奏休眠

### Requirement: 主机操作类任务的内容格式

主机操作类任务的内容 MUST 为：0xA1 命令串、0xA2 空（请求进程列表）、0xA3 进程 PID、0xA4 路径、0xA7 路径（删除文件）、0xA9 `路径,新名`（压缩）、0xB0 `路径,新路径`（重命名）、0xB1 路径（建目录）、0xB2 `路径|参数`（执行程序）、0xB3 `会话凭证|可执行路径`（终端，预留码位）。0xB3 为终端会话预留：master MUST NOT 向 http 控制面族的植入端下发 0xB3；http 族植入端收到 0xB3 时 MUST 回报一条「不支持该功能」的结果并继续运行，MUST NOT 回连终端通道。其余任务被控端 MUST 按格式解析并原样回报执行结果。

#### Scenario: 命令与进程列表

- **WHEN** master 下发 0xA1 且内容为一条命令串
- **THEN** 后门 MUST 执行该命令并回报输出
- **AND** master 下发 0xA2 且内容为空时，后门 MUST 回传当前进程列表

#### Scenario: 伪造进程按平台实现

- **WHEN** master 下发 0xA3 且内容为某个 PID
- **THEN** 后门 MUST 尝试伪造该 PID 的进程
- **AND** 在不支持伪造的平台上 MUST 回报一条"不支持该功能"的结果而不是静默无响应

#### Scenario: 文件与目录操作按约定格式解析

- **WHEN** master 下发 0xA4 且内容为目标路径
- **THEN** 后门 MUST 列出该目录并经目录回报下标回传
- **AND** 0xA7、0xA9、0xB0、0xB1 MUST 分别按路径、`路径,新名`、`路径,新路径`、路径解析后执行

#### Scenario: 执行程序与终端

- **WHEN** master 下发 0xB2 且内容为 `路径|参数`
- **THEN** 后门 MUST 以该路径为可执行文件、参数按空白切分后执行并回报输出
- **AND** master 下发 0xB3 且内容为 `会话凭证|可执行路径` 时
- **THEN** http 族后门 MUST 回报一条「不支持该功能」的结果并继续按心跳节奏运行，MUST NOT 回连控制面终端通道

### Requirement: 任务结果按主机与纳秒令牌精确回写

任务下发时 http_bind_worker MUST 生成一个纳秒级唯一令牌并写进下发给后门的报文 `time` 字段，后门 MUST 原样回带该值。结果 MUST 按 `(主机, 令牌)` 精确回写到对应任务记录，MUST NOT 退回按秒级时间戳匹配（秒级时间戳只允许在令牌未命中时作为兜底，填最早一条尚未回填的记录）。

#### Scenario: 同一秒内下发两条命令结果互不串写

- **WHEN** master 在同一秒内向同一主机下发两条命令任务
- **THEN** 两条任务 MUST 各带一个互不相同的纳秒令牌
- **AND** 后门执行后 MUST 分别回带各自的令牌
- **AND** http_bind_worker MUST 把两条结果分别写回各自的任务记录，一条结果 MUST NOT 覆盖另一条

#### Scenario: 令牌未命中时的兜底

- **WHEN** 后门回带的值命中不到任何按令牌记录的任务
- **THEN** http_bind_worker MUST 仅在按秒级时间戳的兜底路径上填补最早一条未回填的记录
- **AND** MUST NOT 用秒级时间戳作为正常结果的匹配键
