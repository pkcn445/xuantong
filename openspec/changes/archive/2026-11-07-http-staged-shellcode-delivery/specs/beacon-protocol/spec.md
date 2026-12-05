# Spec Delta

## MODIFIED Requirements

### Requirement: 数据面下标语义固定

数据面 MUST 保持 7 个固定下标：0 拉取对象、1 拉取插件、2 推送文件、3 HTTP 拉取、4 HTTP 推送、5 stage 分段拉取、6 预留。下标 5 MUST 由文件节点挂载为 stage 分段拉取通道，供 C stager 按随机路由拉取常驻 Shellcode；下标 6 MUST 继续占位以维持下标不变；数据面路由 MUST 由文件节点提供，后门按同一下标访问。

#### Scenario: 投递文件与回传文件走各自下标

- **WHEN** 后门执行文件投递任务
- **THEN** 后门 MUST 通过数据面下标 0 拉取对象
- **AND** 后门回传文件时 MUST 通过数据面下标 2 推送

#### Scenario: 插件与 HTTP 兜底通道

- **WHEN** 后门加载插件
- **THEN** 后门 MUST 通过数据面下标 1 拉取插件二进制
- **AND** 走 HTTP 兜底时 MUST 分别使用下标 3（拉取）与下标 4（推送）

#### Scenario: stage 分段拉取通道

- **WHEN** C stager 需要拉取文件节点上的常驻 Windows 载荷
- **THEN** 文件节点 MUST 在下标 5 的路由上提供分段拉取
- **AND** 其他后门业务 MUST NOT 占用下标 5

#### Scenario: 预留下标保持占位

- **WHEN** 文件节点提供数据面路由表
- **THEN** 第 7 条（下标 6）MUST 仍然存在但不被任何业务通道挂载
- **AND** 后门访问下标 6 MUST 只得到未匹配路由的伪装响应

### Requirement: 各平台后门模板树保持一致

Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵后门模板树 MUST 保持一致的 API[6] 与 RAPI[7] 数组形状与下标注释。下标语义或数组长度变更 MUST 同步全部模板树；基于 C 的 stager 模板 MUST 使用编译期写入的 RAPI[5] 分段拉取路由，旧 `/api/v1/getcode` 仅作为已部署 stager 的过渡路径。两棵 Windows 模板树 MUST 包含行为一致的 BOF 加载器；两棵 Linux 模板树 MUST 在下载前明确拒绝 BOF 任务，且 MUST NOT 尝试解析 COFF。

#### Scenario: 四棵模板树形状一致

- **WHEN** 比对四棵后门模板树的配置
- **THEN** 它们的控制面数组 MUST 都是 6 项、数据面数组 MUST 都是 7 项
- **AND** 两者对下标含义的注释 MUST 一致

#### Scenario: C 模板不依赖路由数组

- **WHEN** 新 stager 的 RAPI[5] 路由不可用或目标为旧文件节点
- **THEN** 它 MUST 回退到固定的 `/api/v1/getcode` 拉取路径
- **AND** MUST NOT 因数据面路由数组缺失而无法启动

#### Scenario: C 模板使用 RAPI[5] 分段路由

- **WHEN** 基于 C 的 stager 模板请求文件节点上的常驻产物
- **THEN** 它 MUST 使用编译期写入的 RAPI[5] 随机路由
- **AND** 新生成的 stager MUST NOT 把固定 `/api/v1/getcode` 作为唯一拉取路径

#### Scenario: Windows 与 Linux 的 BOF 能力差异

- **WHEN** 比较两棵 Windows 模板树与两棵 Linux 模板树的插件处理逻辑
- **THEN** 两棵 Windows 树 MUST 内置同一套 BOF 加载器
- **AND** 两棵 Linux 树 MUST 对 `filetype=="bof"` 明确回报不支持，且不改变非 BOF 插件行为

### Requirement: 主机操作类任务的内容格式

主机操作类任务的内容 MUST 为：0xA1 命令串、0xA2 空（请求进程列表）、0xA3 进程 PID（兼容路径）、0xA4 路径、0xA7 路径（删除文件）、0xA9 `路径,新名`（压缩）、0xB0 `路径,新路径`（重命名）、0xB1 路径（建目录）、0xB2 `路径|参数`（执行程序）、0xB3 `终端节点ws地址|16位会话密钥|可执行路径`（超级终端）、0xB4 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`（进程注入）。0xB3 由 master 在编排终端会话时下发（编排契约见 pty-terminal 能力）：植入端 MUST 按格式解析，以 WebSocket 直连第 1 段终端节点地址、携带第 2 段会话密钥完成鉴权，并启动第 3 段可执行路径的本地终端会话；内容无法解析或连接失败时 MUST 回报一条失败结果并继续按心跳节奏运行。0xB4 由 master 在进程注入时下发，详细语义见「注入任务 0xB4」；不识别 0xB3 或 0xB4 的存量植入端 MAY 回报「不支持该功能」并继续运行，master MUST 通过能力上报避免向无能力后门下发 0xB4。其余任务被控端 MUST 按格式解析并原样回报执行结果。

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
- **AND** master 下发 0xB3 且内容为 `终端节点ws地址|16位会话密钥|可执行路径` 时
- **THEN** 后门 MUST 直连该终端节点建立终端会话并回报一条连接结果
- **AND** 连接失败或内容无法解析时 MUST 回报失败结果，继续按心跳节奏运行

#### Scenario: 存量植入端对新任务的优雅降级

- **WHEN** 不识别 0xB3 的存量植入端收到该任务
- **THEN** 该植入端回报「不支持该功能」并继续运行
- **AND** master 在任务日志中如实呈现该回报，终端会话凭证按 TTL 自然过期回收

## ADDED Requirements

### Requirement: 注入任务 0xB4

0xB4 MUST 用于 Windows x64 后门的分段 Shellcode 进程注入，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`。后门 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段 token 完成 RAPI[3] 鉴权，按第 5 段摘要校验收到的 hex 文本，校验通过后才把解码后的 Shellcode 注入第 4 段 PID；校验失败 MUST 回报失败且 MUST NOT 注入。Linux 后门收到 0xB4 MUST 回报「不支持该功能」并继续心跳。

#### Scenario: 成功执行注入

- **WHEN** Windows x64 后门收到内容为 `地址|路由|token|PID|sha256` 的 0xB4
- **THEN** 后门 MUST 通过 RAPI[3] 的 check/work/end 分片协议拉取完整 hex 文本
- **AND** 后门 MUST 校验 hex 长度、二进制长度与 sha256
- **AND** 校验通过后 MUST 复用同名子进程注入流程并回报结果

#### Scenario: 载荷摘要不匹配

- **WHEN** 后门拉到的 hex 文本的 sha256 与任务第 5 段不一致
- **THEN** 后门 MUST 回报失败并放弃注入
- **AND** MUST NOT 执行任何从该载荷解码出的字节

#### Scenario: Linux 后门拒绝注入

- **WHEN** Linux 后门收到 0xB4
- **THEN** 后门 MUST 回报「不支持该功能」并继续按心跳节奏运行
- **AND** MUST NOT 尝试拉取或执行载荷

### Requirement: 植入端任务能力上报

Windows 后门 MUST 在上报的主机信息中携带 `caps` 字段，具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4。旧后门未上报 `caps` 时 MUST 视为不具备该能力，master MUST NOT 下发 0xB4。

#### Scenario: 新 Windows 后门上报能力

- **WHEN** 新编译的 Windows 后门上线并上报主机信息
- **THEN** 上报内容 MUST 包含 `caps`，且至少含 `proc_inject_v1`
- **AND** master 读取到该能力后 MUST 允许对其下发 0xB4

#### Scenario: 旧后门无能力字段

- **WHEN** 未上报 `caps` 的旧后门上线
- **THEN** master MUST 视为不具备分段注入能力
- **AND** 对其实施注入时 MUST 返回明确错误，MUST NOT 下发 0xB4
