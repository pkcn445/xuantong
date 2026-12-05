# Spec Delta

## MODIFIED Requirements

### Requirement: 主机操作类任务的内容格式

主机操作类任务的内容 MUST 为：0xA1 命令串、0xA2 空（请求进程列表）、0xA3 进程 PID（兼容路径）、0xA4 路径、0xA7 路径（删除文件）、0xA9 `路径,新名`（压缩）、0xAA 进程 PID（终止进程）、0xB0 `路径,新路径`（重命名）、0xB1 路径（建目录）、0xB2 `路径|参数`（执行程序）、0xB3 `终端节点ws地址|16位会话密钥|可执行路径`（超级终端）、0xB4 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`（进程注入）。0xA2 的进程列表回报 MUST 遵循「进程列表 v2 回报格式」；0xAA 的详细语义见「终止进程任务 0xAA」。0xB3 由 master 在编排终端会话时下发（编排契约见 pty-terminal 能力）：植入端 MUST 按格式解析，以 WebSocket 直连第 1 段终端节点地址、携带第 2 段会话密钥完成鉴权，并启动第 3 段可执行路径的本地终端会话；内容无法解析或连接失败时 MUST 回报一条失败结果并继续按心跳节奏运行。0xB4 由 master 在进程注入时下发，详细语义见「注入任务 0xB4」；不识别 0xB3、0xB4 或 0xAA 的存量植入端 MAY 回报「不支持该功能」并继续运行，master MUST 通过能力上报避免向无能力后门下发 0xB4 或 0xAA。其余任务被控端 MUST 按格式解析并原样回报执行结果。

#### Scenario: 命令与进程列表

- **WHEN** master 下发 0xA1 且内容为一条命令串
- **THEN** 后门 MUST 执行该命令并回报输出
- **AND** master 下发 0xA2 且内容为空时，后门 MUST 回传当前进程列表

#### Scenario: 伪造进程按平台实现

- **WHEN** master 下发 0xA3 且内容为某个 PID
- **THEN** 后门 MUST 尝试伪造该 PID 的进程
- **AND** 在不支持伪造的平台上 MUST 回报一条“不支持该功能”的结果而不是静默无响应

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

- **WHEN** 不识别 0xB3、0xB4 或 0xAA 的存量植入端收到对应任务
- **THEN** 该植入端回报「不支持该功能」并继续运行
- **AND** master 在任务日志中如实呈现该回报，终端会话凭证按 TTL 自然过期回收

### Requirement: 植入端任务能力上报

Windows 与 Linux 后门 MUST 在上报的主机信息中携带 `caps` 字段。具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`；能发 v2 进程快照的后门 MUST 包含 `proc_list_v2`；能终止进程的后门 MUST 包含 `proc_kill_v1`。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4，只向 `caps` 含 `proc_kill_v1` 的主机下发 0xAA，并按 `caps` 是否含 `proc_list_v2` 解释进程回报格式。旧后门未上报 `caps` 时 MUST 视为不具备对应能力，master MUST NOT 据此下发 0xB4 或 0xAA。

#### Scenario: 新 Windows 后门上报能力

- **WHEN** 新编译的 Windows 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `caps`，且至少含 `proc_inject_v1`、`proc_list_v2` 与 `proc_kill_v1`
- **AND** master 读取到该能力后 MUST 允许对其下发 0xB4 与 0xAA，并按 v2 解释进程快照

#### Scenario: 新 Linux 后门上报能力

- **WHEN** 新编译的 Linux 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `proc_list_v2` 与 `proc_kill_v1`
- **AND** MUST NOT 包含 `proc_inject_v1`

#### Scenario: 旧后门无能力字段

- **WHEN** 未上报 `caps` 的旧后门上线
- **THEN** master MUST 视为不具备分段注入与终止能力
- **AND** 对其实施注入或终止时 MUST 返回明确错误，MUST NOT 下发 0xB4 或 0xAA

#### Scenario: 能力决定进程任务

- **WHEN** master 收到进程列表或终止请求
- **THEN** 进程列表 MUST 按 `proc_list_v2` 选择 v2/legacy 解析
- **AND** 终止 MUST 仅在 `caps` 含 `proc_kill_v1` 时下发 0xAA

## ADDED Requirements

### Requirement: 进程列表 v2 的 JSON 结构

具备 `proc_list_v2` 能力的后门 MUST 经控制面 `API[3]` 回报 JSON 字符串，顶层包含 `version`（MUST 为 2）、`generated_at`（后门采集 Unix 秒，仅作参考）、`total`、`truncated`、`error` 与 `entries`。每条 entry MUST 包含 `pid`、`ppid`、`name`、`user`、`arch`、`session`、`path`；`ppid`/`session` 未知时 MUST 为 `-1`，字符串未知时 MUST 为空串。entries MUST 按 `pid` 升序。Windows 后门 MUST 填充完整字段；Linux 后门的 `arch` MUST 为空串、`session` MUST 为 `-1`。

#### Scenario: 新后门返回 v2 快照

- **WHEN** 具备 `proc_list_v2` 的后门收到内容为空的 0xA2
- **THEN** 它 MUST 经 `API[3]` 发送 `version=2` 的 JSON 快照
- **AND** entries MUST 按 PID 升序

#### Scenario: Linux 部分字段

- **WHEN** Linux 后门生成 v2 快照
- **THEN** `arch` MUST 为空串，`session` MUST 为 `-1`
- **AND** `pid/ppid/name/user/path` MUST 尽力填充

### Requirement: 进程列表 v2 的上限与降级

v2 快照 entries MUST 最多 2048 条、序列化后最多 512 KiB；超过上限时后门 MUST 截断并置 `truncated=true`，`total` MUST 保留截断前的数量。采集失败时后门 MUST 回报 `version=2`、非空 `error` 与空 entries，MUST NOT 静默不回报。未上报 `proc_list_v2` 的旧后门 MUST 继续回报 `"pid,name "` 旧格式，该格式 MUST 被视为合法降级路径。

#### Scenario: 快照截断

- **WHEN** 进程数超过 2048 或序列化后超过 512 KiB
- **THEN** 后门 MUST 截断 entries 并置 `truncated=true`
- **AND** `total` MUST 保留截断前的数量

#### Scenario: 采集失败

- **WHEN** 后门无法枚举进程
- **THEN** 它 MUST 发送 `version=2`、非空 `error` 与空 entries
- **AND** MUST NOT 静默不回报

#### Scenario: 旧后门返回旧格式

- **WHEN** 未上报 `proc_list_v2` 的后门收到 0xA2
- **THEN** 它 MUST 继续发送 `"pid,name "` 旧格式
- **AND** 该格式 MUST 被视为合法降级路径

### Requirement: 终止进程任务 0xAA

0xAA MUST 用于终止目标主机上的指定进程，内容 MUST 仅为十进制 PID。后门 MUST 拒绝终止自身 PID；Windows 后门 MUST 拒绝 PID 0 与 4，Linux 后门 MUST 拒绝 PID 1。后门 MUST 使用平台终止原语结束目标进程，并 MUST 回报一条可读结果（成功含 PID 与进程名，失败含可读原因）。master MUST 仅向在线且 `caps` 含 `proc_kill_v1` 的主机下发 0xAA；未上报该能力的旧后门 MUST NOT 收到 0xAA，若收到 MUST 回报「不支持该功能」并继续心跳。终止动作的执行日志要求见 process-browser 能力。

#### Scenario: 成功终止

- **WHEN** 具备 `proc_kill_v1` 的后门收到内容为某个普通进程 PID 的 0xAA
- **THEN** 后门 MUST 终止该进程并回报成功结果
- **AND** 结果 MUST 含 PID 与尽力获取的进程名

#### Scenario: 拒绝自身与系统 PID

- **WHEN** 0xAA 的 PID 等于后门自身 PID，或 Windows 0/4、Linux 1
- **THEN** 后门 MUST 拒绝终止并回报明确原因
- **AND** MUST NOT 调用终止原语

#### Scenario: 非法内容

- **WHEN** 0xAA 的内容不是十进制 PID
- **THEN** 后门 MUST 回报参数错误
- **AND** MUST NOT 执行任何终止操作

#### Scenario: 旧后门降级

- **WHEN** 未具备 `proc_kill_v1` 的旧后门收到 0xAA
- **THEN** 它 MUST 回报「不支持该功能」并继续按心跳节奏运行
