# Spec Delta

## MODIFIED Requirements

### Requirement: 主机操作类任务的内容格式

主机操作类任务的内容 MUST 为：0xA1 命令串、0xA2 空（请求进程列表）、0xA3 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`（进程克隆）、0xA4 路径、0xA7 路径（删除文件）、0xA9 `路径,新名`（压缩）、0xAA 进程 PID（终止进程）、0xB0 `路径,新路径`（重命名）、0xB1 路径（建目录）、0xB2 `路径|参数`（执行程序）、0xB3 `终端节点ws地址|会话密钥|可执行路径`（超级终端）、0xB4 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`（注入到指定 PID 进程）。0xA2 的进程列表回报 MUST 遵循「进程列表 v2 回报格式」；0xAA 的详细语义见「终止进程任务 0xAA」。0xB3 由 master 在编排终端会话时下发（编排契约见 pty-terminal 能力）：植入端 MUST 按格式解析，以 WebSocket 直连第 1 段终端节点地址、携带第 2 段会话密钥完成鉴权，并启动第 3 段可执行路径的本地终端会话；内容无法解析或连接失败时 MUST 回报一条失败结果并继续按心跳节奏运行。0xA3 与 0xB4 由 master 在进程克隆与进程注入时下发，详细语义分别见「进程克隆任务 0xA3」与「注入任务 0xB4」；不识别 0xA3、0xB3、0xB4、0xB6 或 0xAA 的存量植入端 MAY 回报「不支持该功能」并继续运行，master MUST 通过能力上报避免向无能力后门下发 0xA3、0xB4 或 0xAA。其余任务被控端 MUST 按格式解析并原样回报执行结果。0xB6 的内容格式见「设置数据面密钥任务 0xB6」。

#### Scenario: 命令与进程列表

- **WHEN** master 下发 0xA1 且内容为一条命令串
- **THEN** 后门 MUST 执行该命令并回报输出
- **AND** master 下发 0xA2 且内容为空时，后门 MUST 回传当前进程列表

#### Scenario: 伪造进程按平台实现

- **WHEN** master 下发 0xA3（进程克隆）且内容为 `地址|路由|token|PID|sha256`
- **THEN** 后门 MUST 按五段格式解析并按「进程克隆任务 0xA3」克隆并注入
- **AND** 在不支持克隆的平台上 MUST 回报一条「不支持该功能」的结果而不是静默无响应

#### Scenario: 文件与目录操作按约定格式解析

- **WHEN** master 下发 0xA4 且内容为目标路径
- **THEN** 后门 MUST 列出该目录并经目录回报下标回传
- **AND** 0xA7、0xA9、0xB0、0xB1 MUST 分别按路径、`路径,新名`、`路径,新路径`、路径解析后执行

#### Scenario: 执行程序与终端

- **WHEN** master 下发 0xB2 且内容为 `路径|参数`
- **THEN** 后门 MUST 以该路径为可执行文件、参数按空白切分后执行并回报输出
- **AND** master 下发 0xB3 且内容为 `终端节点ws地址|会话密钥|可执行路径` 时
- **THEN** 后门 MUST 直连该终端节点建立终端会话并回报一条连接结果
- **AND** 连接失败或内容无法解析时 MUST 回报失败结果，继续按心跳节奏运行

#### Scenario: 终止进程

- **WHEN** master 下发 0xAA 且内容为十进制 PID
- **THEN** 后门 MUST 终止该 PID 对应的进程并回报一条可读结果
- **AND** 内容不是数字时 MUST 回报参数错误且不执行终止

#### Scenario: 存量植入端对新任务的优雅降级

- **WHEN** 不识别 0xA3、0xB3、0xB4、0xB6 或 0xAA 的存量植入端收到对应任务
- **THEN** 该植入端回报「不支持该功能」并继续运行
- **AND** master 在任务日志中如实呈现该回报，终端会话凭证按 TTL 自然过期回收

### Requirement: 植入端任务能力上报

Windows 与 Linux 后门 MUST 在上报的主机信息中携带 `caps` 字段。具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`；能发 v2 进程快照的后门 MUST 包含 `proc_list_v2`；能终止进程的后门 MUST 包含 `proc_kill_v1`。具备 Linux 插件无文件加载能力的后门 MUST 包含 `linux_memfd_v1`；能接收并使用数据面会话密钥的后门 MUST 包含 `dp_key_v1`。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4，只向 `caps` 含 `proc_kill_v1` 的主机下发 0xAA，并按 `caps` 是否含 `proc_list_v2` 解释进程回报格式。`linux_memfd_v1` 仅用于识别后门的插件加载实现方式，MUST NOT 成为下发 0xA8 的前置条件。旧后门未上报 `caps` 时 MUST 视为不具备对应能力，master MUST NOT 据此下发 0xB4 或 0xAA。

#### Scenario: 新 Windows 后门上报能力

- **WHEN** 新编译的 Windows 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `caps`，且至少含 `proc_inject_v1`、`proc_list_v2` 与 `proc_kill_v1`
- **AND** master 读取到该能力后 MUST 允许对其下发 0xB4 与 0xAA，并按 v2 解释进程快照

#### Scenario: 新 Linux 后门上报能力

- **WHEN** 新编译的 Linux 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `proc_list_v2`、`proc_kill_v1` 与 `linux_memfd_v1`
- **AND** MUST NOT 包含 `proc_inject_v1`

#### Scenario: 旧后门无能力字段

- **WHEN** 未上报 `caps` 的旧后门上线
- **THEN** master MUST 视为不具备分段注入与终止能力
- **AND** 对其实施注入或终止时 MUST 返回明确错误，MUST NOT 下发 0xB4 或 0xAA

#### Scenario: 能力决定进程任务

- **WHEN** master 收到进程列表或终止请求
- **THEN** 进程列表 MUST 按 `proc_list_v2` 选择 v2/legacy 解析
- **AND** 终止 MUST 仅在 `caps` 含 `proc_kill_v1` 时下发 0xAA

#### Scenario: 无 linux_memfd_v1 不阻止插件下发

- **WHEN** 目标 Linux 后门未上报 `linux_memfd_v1`
- **THEN** master MUST 仍可下发非 BOF 的 0xA8 任务
- **AND** 该后门按原有落盘方式执行并回报结果

#### Scenario: 会话密钥能力标识

- **WHEN** 新编译的后门上线并上报主机信息
- **THEN** 上报的 `caps` MUST 包含 `dp_key_v1`
- **AND** master MUST 据此判定该主机可接收设置数据面密钥任务

## ADDED Requirements

### Requirement: 设置数据面密钥任务 0xB6

master MUST 使用独立的任务类型 0xB6 向目标主机下发数据面会话密钥，任务内容 MUST 为该主机派生密钥的十六进制文本（32 个十六进制字符），MUST NOT 与其它任务类型的分隔符格式混用，后门 MUST 按单段内容解析。0xB6 MUST 在同一主机的文件、插件与注入类数据面任务之前下发；后门 MUST 在处理 0xB6 时同步完成密钥保存，MUST NOT 交由后台协程延迟处理，以保证随后到达的数据面任务必然已持有密钥。

#### Scenario: 下发并保存数据面密钥

- **WHEN** master 下发 0xB6 且内容为 32 位十六进制文本
- **THEN** 后门 MUST 同步保存该密钥并回报一条成功结果
- **AND** 随后到达的数据面任务 MUST 使用该密钥而非部署级通讯密钥

#### Scenario: 内容格式非法

- **WHEN** 后门收到 0xB6 但内容不是 32 位十六进制文本
- **THEN** 后门 MUST 回报一条含可读原因的失败结果
- **AND** MUST NOT 覆盖已持有的密钥

#### Scenario: 存量后门降级

- **WHEN** 不认识 0xB6 的存量后门收到该任务
- **THEN** 该后门 MUST 回报「不支持该功能」并继续运行
- **AND** master MUST 据此回落共享密钥通道编排该主机的数据面任务
