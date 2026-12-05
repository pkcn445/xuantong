# Spec Delta

## MODIFIED Requirements

### Requirement: 文件与插件类任务的内容格式

0xA5 MUST 为 `文件节点数据面地址|一次性token|落地文件名|目标目录`、0xA6 MUST 为 `文件节点数据面地址|一次性token|目标文件路径`、0xA8 MUST 为 `文件节点数据面地址|一次性token|文件类型|执行方式|参数`（参数放最后，允许包含分隔符）。三者的 token 段 MUST 为文件节点铸造的 32 位十六进制凭据，该凭据同时充当该次数据面会话的加密密钥，后门 MUST 以它发起数据面握手而非放进帧的固定字段。插件加载 MUST 凭该凭据拉取，MUST NOT 再按对象 key 直取。当 0xA8 的文件类型为 `bof` 时，执行方式段 MUST 承载 BOF 入口符号（默认 `go`），参数段 MUST 承载 base64 编码的 CS bof_pack 字节；非 BOF 插件的 0xA8 语义 MUST 保持不变。当 0xA8 由具备 `linux_memfd_v1` 能力的 Linux 后门处理且文件类型不是 `bof` 时，后门 MUST 把插件对象拉取到内存并以 `memfd_create` 承载、经 `/proc/self/fd` 执行，MUST NOT 把插件对象写入磁盘。

#### Scenario: 投递文件到主机

- **WHEN** master 下发 0xA5 且内容为 `地址|凭据|落地文件名|目标目录`
- **THEN** 后门 MUST 用第 1 段地址直连文件节点的数据面下标 0
- **AND** MUST 以第 2 段的凭据发起数据面握手，握手通过后再传输文件内容
- **AND** MUST 把文件落地到目标目录并按落地文件名命名

#### Scenario: 从主机回传文件

- **WHEN** master 下发 0xA6 且内容为 `地址|凭据|目标文件路径`
- **THEN** 后门 MUST 用第 1 段地址直连文件节点的数据面下标 2 推送
- **AND** MUST 以第 2 段的凭据发起数据面握手，握手通过后再推送文件内容

#### Scenario: 加载插件

- **WHEN** master 下发 0xA8 且内容为 `地址|凭据|文件类型|执行方式|参数`
- **THEN** 后门 MUST 用第 1 段地址经数据面下标 1 直连文件节点
- **AND** MUST 以第 2 段的凭据完成握手后拉取凭据绑定的插件对象

#### Scenario: 加载 BOF 插件

- **WHEN** master 下发 0xA8 且内容为 `地址|凭据|bof|go|<base64 参数>`
- **THEN** Windows x64 后门 MUST 经数据面下标 1 以第 2 段凭据握手后把 COFF 对象拉取到内存
- **AND** MUST 以入口符号 `go` 与解码后的参数调用加载器
- **AND** MUST NOT 把插件对象写入目标磁盘

#### Scenario: Linux 后门内存加载插件

- **WHEN** 具备 `linux_memfd_v1` 的 Linux 后门收到内容为 `地址|凭据|elf|执行方式|参数` 的 0xA8
- **THEN** 后门 MUST 经数据面下标 1 以第 2 段凭据握手后把插件对象拉取到内存
- **AND** MUST 使用 `memfd_create` 承载对象并经 `/proc/self/fd` 在子进程中执行
- **AND** MUST NOT 在目标机文件系统中创建插件文件

### Requirement: 注入任务 0xB4

0xB4 MUST 用于 Windows x64 后门的分段 Shellcode 进程注入，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`。后门 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段的凭据完成 RAPI[3] 的数据面握手，按第 5 段摘要校验收到的 hex 文本，校验通过后才把解码后的 Shellcode 注入第 4 段 PID 对应的**目标进程内**——MUST 打开该 PID 的进程句柄，在目标进程的地址空间内分配内存、写入载荷并创建远程线程执行载荷；MUST NOT 以目标进程的映像再启动一个同名新进程来承载载荷。注入失败（目标进程已退出、权限不足、远程内存分配失败或远程线程创建失败）MUST 回报失败并给出具体原因，MUST NOT 回报成功。Linux 后门收到 0xB4 MUST 回报「不支持该功能」并继续心跳。

#### Scenario: 成功执行注入

- **WHEN** Windows x64 后门收到内容为 `地址|路由|凭据|PID|sha256` 的 0xB4
- **THEN** 后门 MUST 通过 RAPI[3] 以第 3 段凭据完成握手并按 check/work/end 分片协议拉取完整 hex 文本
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

### Requirement: 进程克隆任务 0xA3

0xA3 MUST 用于以目标进程的映像为模板克隆出新进程并向其注入 Shellcode，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`，与 0xB4 同构；第 4 段 PID MUST 表示克隆模板的来源进程。植入端 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段的凭据完成 RAPI[3] 的数据面握手，按第 5 段摘要校验收到的 hex 文本，校验通过后才克隆并注入；克隆时 MUST 以目标进程的**完整映像路径**启动新进程，MUST NOT 以裸基名经默认搜索顺序解析（取不到完整路径时 MAY 回落基名）。Linux 植入端收到 0xA3 MUST 回报「不支持该功能」并继续心跳。存量植入端按旧格式（纯十进制 PID）收到 0xA3 时 MUST 回报参数错误，MUST NOT 回落到不经凭据握手与摘要校验的旧拉取路径。

#### Scenario: 成功克隆并注入

- **WHEN** Windows x64 后门收到内容为 `地址|路由|凭据|PID|sha256` 的 0xA3
- **THEN** 后门 MUST 通过 RAPI[3] 以第 3 段凭据完成握手并按 check/work/end 分片协议拉取完整 hex 文本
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
- **AND** MUST NOT 走无凭据握手、无摘要校验的旧拉取路径

### Requirement: 植入端任务能力上报

Windows 与 Linux 后门 MUST 在上报的主机信息中携带 `caps` 字段。具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`；能发 v2 进程快照的后门 MUST 包含 `proc_list_v2`；能终止进程的后门 MUST 包含 `proc_kill_v1`。具备 Linux 插件无文件加载能力的后门 MUST 包含 `linux_memfd_v1`；支持文件节点凭据握手的后门 MUST 包含 `file_cred_v1`；能接收 32 位十六进制会话密钥的后门 MUST 包含 `dp_key_v1`（该标识只用于终端面会话密钥模式，与文件面无关）。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4，只向 `caps` 含 `proc_kill_v1` 的主机下发 0xAA，只向 `caps` 含 `file_cred_v1` 的主机下发文件上下传、插件加载与进程注入任务，并按 `caps` 是否含 `proc_list_v2` 解释进程回报格式。`linux_memfd_v1` 仅用于识别后门的插件加载实现方式，MUST NOT 成为下发 0xA8 的前置条件。旧后门未上报 `caps` 时 MUST 视为不具备对应能力，master MUST NOT 据此下发 0xB4、0xAA 或文件类任务。

#### Scenario: 新 Windows 后门上报能力

- **WHEN** 新编译的 Windows 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `caps`，且至少含 `proc_inject_v1`、`proc_list_v2`、`proc_kill_v1` 与 `file_cred_v1`
- **AND** master 读取到该能力后 MUST 允许对其下发 0xB4 与 0xAA，并按 v2 解释进程快照

#### Scenario: 新 Linux 后门上报能力

- **WHEN** 新编译的 Linux 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `proc_list_v2`、`proc_kill_v1`、`linux_memfd_v1` 与 `file_cred_v1`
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
- **THEN** 上报的 `caps` MUST 包含 `file_cred_v1`
- **AND** master MUST 据此判定该主机可接收文件类任务
- **AND** MUST NOT 再以 `dp_key_v1` 判定文件类任务的下发资格

## REMOVED Requirements

### Requirement: 设置数据面密钥任务 0xB6

**Reason**: 0xB6 的唯一用途是经控制面下发由部署级秘密派生的主机级数据面密钥，随 `dp_secret` 共享秘密一并取消。新的密钥来源是凭据握手签发的一次性会话密钥，不需要控制面下发密钥的任务类型。

**Migration**: master 不再下发 0xB6，文件类任务改为携带 32 位凭据由后门自行发起握手。存量后门无需再回报「不支持该功能」——它们与新版文件节点已不再互通，需重新编译全部载荷。
