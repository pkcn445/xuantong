# Spec Delta

## MODIFIED Requirements

### Requirement: 主机操作类任务的内容格式

主机操作类任务的内容 MUST 为：0xA1 命令串、0xA2 空（请求进程列表）、0xA3 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`（进程克隆）、0xA4 路径、0xA7 路径（删除文件）、0xA9 `路径,新名`（压缩）、0xAA 进程 PID（终止进程）、0xB0 `路径,新路径`（重命名）、0xB1 路径（建目录）、0xB2 `路径|参数`（执行程序）、0xB3 `终端节点ws地址|16位会话密钥|可执行路径`（超级终端）、0xB4 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`（注入到指定 PID 进程）。0xA2 的进程列表回报 MUST 遵循「进程列表 v2 回报格式」；0xAA 的详细语义见「终止进程任务 0xAA」。0xB3 由 master 在编排终端会话时下发（编排契约见 pty-terminal 能力）：植入端 MUST 按格式解析，以 WebSocket 直连第 1 段终端节点地址、携带第 2 段会话密钥完成鉴权，并启动第 3 段可执行路径的本地终端会话；内容无法解析或连接失败时 MUST 回报一条失败结果并继续按心跳节奏运行。0xA3 与 0xB4 由 master 在进程克隆与进程注入时下发，详细语义分别见「进程克隆任务 0xA3」与「注入任务 0xB4」；不识别 0xA3、0xB3、0xB4 或 0xAA 的存量植入端 MAY 回报「不支持该功能」并继续运行，master MUST 通过能力上报避免向无能力后门下发 0xA3、0xB4 或 0xAA。其余任务被控端 MUST 按格式解析并原样回报执行结果。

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
- **AND** master 下发 0xB3 且内容为 `终端节点ws地址|16位会话密钥|可执行路径` 时
- **THEN** 后门 MUST 直连该终端节点建立终端会话并回报一条连接结果
- **AND** 连接失败或内容无法解析时 MUST 回报失败结果，继续按心跳节奏运行

#### Scenario: 终止进程

- **WHEN** master 下发 0xAA 且内容为十进制 PID
- **THEN** 后门 MUST 终止该 PID 对应的进程并回报一条可读结果
- **AND** 内容不是数字时 MUST 回报参数错误且不执行终止

#### Scenario: 存量植入端对新任务的优雅降级

- **WHEN** 不识别 0xA3、0xB3、0xB4 或 0xAA 的存量植入端收到对应任务
- **THEN** 该植入端回报「不支持该功能」并继续运行
- **AND** master 在任务日志中如实呈现该回报，终端会话凭证按 TTL 自然过期回收


### Requirement: 注入任务 0xB4

0xB4 MUST 用于 Windows x64 后门的分段 Shellcode 进程注入，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`。后门 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段 token 完成 RAPI[3] 鉴权，按第 5 段摘要校验收到的 hex 文本，校验通过后才把解码后的 Shellcode 注入第 4 段 PID 对应的**目标进程内**——MUST 打开该 PID 的进程句柄，在目标进程的地址空间内分配内存、写入载荷并创建远程线程执行载荷；MUST NOT 以目标进程的映像再启动一个同名新进程来承载载荷。注入失败（目标进程已退出、权限不足、远程内存分配失败或远程线程创建失败）MUST 回报失败并给出具体原因，MUST NOT 回报成功。Linux 后门收到 0xB4 MUST 回报「不支持该功能」并继续心跳。

#### Scenario: 成功执行注入

- **WHEN** Windows x64 后门收到内容为 `地址|路由|token|PID|sha256` 的 0xB4
- **THEN** 后门 MUST 通过 RAPI[3] 的 check/work/end 分片协议拉取完整 hex 文本
- **AND** 后门 MUST 校验 hex 长度、二进制长度与 sha256
- **AND** 校验通过后 MUST 在第 4 段 PID 的目标进程内创建远程线程执行载荷并回报结果
- **AND** MUST NOT 为该次注入新建任何进程

#### Scenario: 载荷摘要不匹配

- **WHEN** 后门拉到的 hex 文本的 sha256 与任务第 5 段不一致
- **THEN** 后门 MUST 回报失败并放弃注入
- **AND** MUST NOT 执行任何从该载荷解码出的字节

#### Scenario: 目标进程无法打开

- **WHEN** 第 4 段 PID 对应的进程已退出，或后门无权限打开该进程的句柄
- **THEN** 后门 MUST 回报失败并给出具体原因
- **AND** MUST NOT 改为启动同名新进程来替代本次注入

#### Scenario: 远程线程创建失败

- **WHEN** 远程内存写入成功但远程线程创建失败
- **THEN** 后门 MUST 回报失败并给出具体错误
- **AND** MUST NOT 回报注入成功

#### Scenario: Linux 后门拒绝注入

- **WHEN** Linux 后门收到 0xB4
- **THEN** 后门 MUST 回报「不支持该功能」并继续按心跳节奏运行
- **AND** MUST NOT 尝试拉取或执行载荷


### Requirement: 植入端任务能力上报

Windows 与 Linux 后门 MUST 在上报的主机信息中携带 `caps` 字段。具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`；能发 v2 进程快照的后门 MUST 包含 `proc_list_v2`；能终止进程的后门 MUST 包含 `proc_kill_v1`；能执行进程克隆的后门 MUST 包含 `proc_clone_v1`。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4，只向 `caps` 含 `proc_kill_v1` 的主机下发 0xAA，只向 `caps` 含 `proc_clone_v1` 的主机下发 0xA3，并按 `caps` 是否含 `proc_list_v2` 解释进程回报格式。旧后门未上报 `caps` 时 MUST 视为不具备对应能力，master MUST NOT 据此下发 0xA3、0xB4 或 0xAA。

#### Scenario: 新 Windows 后门上报能力

- **WHEN** 新编译的 Windows 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `caps`，且至少含 `proc_inject_v1`、`proc_clone_v1`、`proc_list_v2` 与 `proc_kill_v1`
- **AND** master 读取到该能力后 MUST 允许对其下发 0xA3、0xB4 与 0xAA，并按 v2 解释进程快照

#### Scenario: 新 Linux 后门上报能力

- **WHEN** 新编译的 Linux 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `proc_list_v2` 与 `proc_kill_v1`
- **AND** MUST NOT 包含 `proc_inject_v1` 与 `proc_clone_v1`

#### Scenario: 旧后门无能力字段

- **WHEN** 未上报 `caps` 的旧后门上线
- **THEN** master MUST 视为不具备分段注入、进程克隆与终止能力
- **AND** 对其实施注入、克隆或终止时 MUST 返回明确错误，MUST NOT 下发 0xA3、0xB4 或 0xAA

#### Scenario: 能力决定进程任务

- **WHEN** master 收到进程列表、终止或克隆请求
- **THEN** 进程列表 MUST 按 `proc_list_v2` 选择 v2/legacy 解析
- **AND** 终止 MUST 仅在 `caps` 含 `proc_kill_v1` 时下发 0xAA
- **AND** 克隆 MUST 仅在 `caps` 含 `proc_clone_v1` 时下发 0xA3


## ADDED Requirements

### Requirement: 进程克隆任务 0xA3

0xA3 MUST 用于以目标进程的映像为模板克隆出新进程并向其注入 Shellcode，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`，与 0xB4 同构；第 4 段 PID MUST 表示克隆模板的来源进程。植入端 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段 token 完成 RAPI[3] 鉴权，按第 5 段摘要校验收到的 hex 文本，校验通过后才克隆并注入；克隆时 MUST 以目标进程的**完整映像路径**启动新进程，MUST NOT 以裸基名经默认搜索顺序解析（取不到完整路径时 MAY 回落基名）。Linux 植入端收到 0xA3 MUST 回报「不支持该功能」并继续心跳。存量植入端按旧格式（纯十进制 PID）收到 0xA3 时 MUST 回报参数错误，MUST NOT 回落到不经一次性 token 与摘要校验的旧拉取路径。

#### Scenario: 成功克隆并注入

- **WHEN** Windows x64 后门收到内容为 `地址|路由|token|PID|sha256` 的 0xA3
- **THEN** 后门 MUST 通过 RAPI[3] 的 check/work/end 分片协议拉取完整 hex 文本
- **AND** 后门 MUST 校验 hex 长度、二进制长度与 sha256
- **AND** 校验通过后 MUST 以第 4 段 PID 的映像路径启动一个新进程并向该新进程注入载荷
- **AND** MUST 回报一条可读结果

#### Scenario: 载荷摘要不匹配

- **WHEN** 后门拉到的 hex 文本的 sha256 与任务第 5 段不一致
- **THEN** 后门 MUST 回报失败并放弃克隆与注入
- **AND** MUST NOT 启动任何新进程

#### Scenario: 克隆目标不存在

- **WHEN** 第 4 段 PID 对应的进程不存在或已退出
- **THEN** 后门 MUST 回报失败并给出具体原因
- **AND** MUST NOT 启动任何新进程

#### Scenario: Linux 植入端拒绝克隆

- **WHEN** Linux 后门收到 0xA3
- **THEN** 后门 MUST 回报「不支持该功能」并继续按心跳节奏运行
- **AND** MUST NOT 尝试拉取载荷

#### Scenario: 旧格式内容被拒绝

- **WHEN** 后门收到内容为纯十进制 PID 的 0xA3
- **THEN** 后门 MUST 回报参数错误
- **AND** MUST NOT 走无一次性 token、无摘要校验的旧拉取路径
