# Spec Delta

## ADDED Requirements

### Requirement: 插件治理任务 0xAB

0xAB 是插件治理任务，内容由 master 拼好（子动作风格与 0xB9 一致）：`list` MUST 为空子动作（列出运行中插件），`kill` MUST 为 `kill|<十进制插件编号>`（终止指定插件）。0xAB 的任务内容 MUST NOT 包含任何凭据、路由或摘要，master 的任务摘要与任务日志 MUST 原样回显内容。

后门 MUST 维护**运行中插件登记表**：每次 0xA8 插件任务受理并开始执行时 MUST 登记一条（分配后门进程内单调递增的十进制编号，从 1 起、进程重启归零），记录插件编号、类型（0xA8 第三段文件类型原样）、入口符号或执行方式、启动 Unix 秒与执行阶段；任务结束（正常结束、失败或被终止）时 MUST 注销该条。`kill` 指向刚结束的编号时后门 MUST 回报「无此插件或已结束」（幂等，MUST NOT 视为错误重试）。

`list` 的结果 MUST 为 JSON 对象 `{"running":[...]}`，无运行中插件时 `running` MUST 为空数组；每条 MUST 包含 `id`（编号）、`kind`（文件类型）、`started_at`（Unix 秒）、`phase`、`output_bytes`（已收集输出字节数），SHOULD 包含 `entry`（BOF/PE 入口符号或 elf/exe 执行方式）；Linux 子进程条目 SHOULD 包含 `pid`。`phase` 在 Windows BOF/PE 上 MUST 为 `entry`（入口执行中）或 `async`（入口已返回、回调未注销），Linux 上 MUST 为 `running`。Windows 后门同一时刻 BOF/PE 条目 MUST 至多一条（单会话位）；落盘执行的其它类型插件（exe 等）条目各自独立登记。

`kill` 的结果 MUST 为人读文案（终止信号已发出 / 无此插件或已结束 / 失败原因）；被终止插件的原 0xA8 任务结果 MUST 包含「已被操作员强制终止」与插件编号，并 MUST 回带终止前已收集的输出（受输出上限约束）。插件正常结束时其 0xA8 结果 SHOULD 附插件编号。各平台终止语义见 `bof-loader` 与 `linux-plugin-loader` 能力。

master MUST 只向 `caps` 含 `plugin_ctl_v1` 的在线主机下发 0xAB。未实现该任务类型的存量后门收到 0xAB MAY 回报「不支持该功能」并继续运行（master 侧经 caps 门控本不应下发）。

#### Scenario: 列出运行中插件

- **WHEN** master 向 caps 含 `plugin_ctl_v1` 的主机下发 0xAB 且内容为 `list`，该主机有一个 BOF 已入口返回但回调未注销
- **THEN** 后门 MUST 回报 JSON，`running` 含一条 `phase=async` 的条目，含编号、类型、入口符号与启动时间
- **AND** 后门 MUST 继续按心跳节奏运行

#### Scenario: 终止运行中插件

- **WHEN** master 下发 0xAB 且内容为 `kill|3`，编号 3 的插件仍在运行
- **THEN** 后门 MUST 触发终止并回报「终止信号已发出」类可读结果
- **AND** 该插件对应的原 0xA8 任务结果 MUST 包含「已被操作员强制终止（插件编号 #3）」与已收集输出

#### Scenario: 终止已结束的插件

- **WHEN** 编号 3 的插件已正常结束注销后，master 下发 `kill|3`
- **THEN** 后门 MUST 回报「无此插件或已结束」
- **AND** MUST NOT 影响其它运行中插件

#### Scenario: 旧后门收到 0xAB

- **WHEN** 未上报 `plugin_ctl_v1` 的存量后门收到 0xAB
- **THEN** 该后门 MAY 回报「不支持该功能」并继续运行
- **AND** master MUST 经 caps 门控避免此类下发

## MODIFIED Requirements

### Requirement: 植入端任务能力上报

Windows 与 Linux 后门 MUST 在上报的主机信息中携带 `caps` 字段。具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`；能发 v2 进程快照的后门 MUST 包含 `proc_list_v2`；能终止进程的后门 MUST 包含 `proc_kill_v1`。具备 Linux 插件无文件加载能力的后门 MUST 包含 `linux_memfd_v1`；支持文件节点凭据握手的后门 MUST 包含 `file_cred_v1`；能接收 32 位十六进制会话密钥的后门 MUST 包含 `dp_key_v1`（该标识只用于终端面会话密钥模式，与文件面无关）；实现 0xAB 插件治理（运行中插件登记、列出与操作员终止）的后门 MUST 包含 `plugin_ctl_v1`。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4，只向 `caps` 含 `proc_kill_v1` 的主机下发 0xAA，只向 `caps` 含 `plugin_ctl_v1` 的主机下发 0xAB，只向 `caps` 含 `file_cred_v1` 的主机下发文件上下传、插件加载与进程注入任务，并按 `caps` 是否含 `proc_list_v2` 解释进程回报格式。`linux_memfd_v1` 仅用于识别后门的插件加载实现方式，MUST NOT 成为下发 0xA8 的前置条件。旧后门未上报 `caps` 时 MUST 视为不具备对应能力，master MUST NOT 据此下发 0xB4、0xAA、0xAB 或文件类任务。

#### Scenario: 新 Windows 后门上报能力

- **WHEN** 新编译的 Windows 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `caps`，且至少含 `proc_inject_v1`、`proc_list_v2`、`proc_kill_v1`、`file_cred_v1` 与 `plugin_ctl_v1`
- **AND** master 读取到该能力后 MUST 允许对其下发 0xB4、0xAA 与 0xAB，并按 v2 解释进程快照

#### Scenario: 新 Linux 后门上报能力

- **WHEN** 新编译的 Linux 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `proc_list_v2`、`proc_kill_v1`、`linux_memfd_v1`、`file_cred_v1` 与 `plugin_ctl_v1`
- **AND** MUST NOT 包含 `proc_inject_v1`

#### Scenario: 旧后门无能力字段

- **WHEN** 未上报 `caps` 的旧后门上线
- **THEN** master MUST 视为不具备分段注入、终止与插件治理能力
- **AND** 对其实施注入、终止或插件治理时 MUST 返回明确错误，MUST NOT 下发 0xB4、0xAA 或 0xAB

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

#### Scenario: 插件治理能力标识

- **WHEN** master 收到运行中插件列表或终止请求
- **THEN** 列表与终止 MUST 仅在 `caps` 含 `plugin_ctl_v1` 时下发 0xAB
- **AND** 缺少该标识时 master MUST 返回「需重新编译部署后门」类可读错误且 MUST NOT 下发

### Requirement: 插件任务的执行期约束

后门执行 0xA8 插件任务时 MUST 受执行期约束：插件执行 MUST NOT 设固定时间上限，生命周期由操作员经 0xAB 治理（详见「插件治理任务 0xAB」）；插件挂死 MUST NOT 拖住后门心跳、MUST NOT 阻碍其它任务执行（每个插件任务在独立执行单元运行）；输出过量 MUST NOT 耗尽后门内存（聚合输出上限 512 KiB）；架构不匹配 MUST 回报可读失败原因。插件被操作员终止或自然结束后任务 MUST 回报可读结果。Windows 后门对非 BOF 插件的落盘执行路径 MUST 落在后端进程可写的临时目录、文件名 MUST 不可预测、创建时 MUST 独占、MUST NOT 复用既有文件；无论下载成功还是失败 MUST 清理落地文件；该路径的输出 MUST 与内存加载路径受同值上限约束。

Linux 后门的输出上限与架构校验细则归属 `linux-plugin-loader` 能力，BOF 运行时治理归属 `bof-loader` 能力；本要求只约束跨平台通则与 Windows 落盘路径。

#### Scenario: 插件异常不拖住后门

- **WHEN** 插件挂死、输出过量或架构与目标主机不符
- **THEN** 后门 MUST 继续按心跳节奏运行，其它任务 MUST 照常领取执行
- **AND** 挂死插件的任务在其被操作员终止时回报可读结果，MUST NOT 无限期无果也不拖累后门
- **AND** MUST NOT 因该插件耗尽后门内存

#### Scenario: 插件不限时运行由操作员终止

- **WHEN** 一个键击记录类长跑插件运行超过任意固定时长仍未退出
- **THEN** 后门 MUST 继续聚合其输出并保持登记，MUST NOT 因超时终止它
- **AND** 操作员经 0xAB `kill|<编号>` 终止后，该任务结果 MUST 回带已收集输出与终止说明

#### Scenario: Windows 非 BOF 插件落地路径不可预测

- **WHEN** Windows 后门执行非 BOF 插件任务
- **THEN** 落地文件 MUST 位于后端进程可写的临时目录
- **AND** 文件名 MUST 不可预测，MUST NOT 复用既有文件
- **AND** 无论下载成功还是失败 MUST 清理该落地文件
