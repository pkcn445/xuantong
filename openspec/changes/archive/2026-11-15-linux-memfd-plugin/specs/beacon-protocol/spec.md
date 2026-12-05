# Spec Delta

## MODIFIED Requirements

### Requirement: 文件与插件类任务的内容格式

0xA5 MUST 为 `文件节点数据面地址|一次性token|落地文件名|目标目录`、0xA6 MUST 为 `文件节点数据面地址|一次性token|目标文件路径`、0xA8 MUST 为 `文件节点数据面地址|对象key|文件类型|执行方式|参数`（参数放最后，允许包含分隔符）。一次性 token MUST 由文件节点铸造并对被控端不透明；插件加载 MUST 按对象 key 拉取而不走一次性 token。当 0xA8 的文件类型为 `bof` 时，执行方式段 MUST 承载 BOF 入口符号（默认 `go`），参数段 MUST 承载 base64 编码的 CS bof_pack 字节；非 BOF 插件的 0xA8 语义 MUST 保持不变。当 0xA8 由具备 `linux_memfd_v1` 能力的 Linux 后门处理且文件类型不是 `bof` 时，后门 MUST 把插件对象拉取到内存并以 `memfd_create` 承载、经 `/proc/self/fd` 执行，MUST NOT 把插件对象写入磁盘；不具备该能力的旧后门 MAY 继续按原有落盘方式执行。

#### Scenario: 投递文件到主机

- **WHEN** master 下发 0xA5 且内容为 `地址|token|落地文件名|目标目录`
- **THEN** 后门 MUST 用第 1 段地址直连文件节点的数据面下标 0 拉取对象
- **AND** MUST 把第 2 段的 token 放进 WebSocket 帧的文件名位透传给文件节点
- **AND** MUST 把文件落地到目标目录并按落地文件名命名

#### Scenario: 从主机回传文件

- **WHEN** master 下发 0xA6 且内容为 `地址|token|目标文件路径`
- **THEN** 后门 MUST 用第 1 段地址直连文件节点的数据面下标 2 推送
- **AND** MUST 把第 2 段的 token 放进新增的令牌字段传给文件节点

#### Scenario: 加载插件

- **WHEN** master 下发 0xA8 且内容为 `地址|对象key|文件类型|执行方式|参数`
- **THEN** 后门 MUST 用第 1 段地址经数据面下标 1 按对象 key 拉取插件
- **AND** MUST NOT 使用一次性 token 拉取插件

#### Scenario: 加载 BOF 插件

- **WHEN** master 下发 0xA8 且内容为 `地址|对象key|bof|go|<base64 参数>`
- **THEN** Windows x64 后门 MUST 经数据面下标 1 按对象 key 拉取 COFF 对象到内存
- **AND** MUST 以入口符号 `go` 与解码后的参数调用加载器
- **AND** MUST NOT 把插件对象写入目标磁盘或消耗一次性 token

#### Scenario: Linux 后门内存加载插件

- **WHEN** 具备 `linux_memfd_v1` 的 Linux 后门收到内容为 `地址|对象key|elf|执行方式|参数` 的 0xA8
- **THEN** 后门 MUST 经数据面下标 1 按对象 key 把插件对象拉取到内存
- **AND** MUST 使用 `memfd_create` 承载对象并经 `/proc/self/fd` 在子进程中执行
- **AND** MUST NOT 在目标机文件系统中创建插件文件


### Requirement: 各平台后门模板树保持一致

Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵后门模板树 MUST 保持一致的 API[6] 与 RAPI[7] 数组形状与下标注释。下标语义或数组长度变更 MUST 同步全部模板树；基于 C 的 stager 模板 MUST 使用编译期写入的 RAPI[5] 分段拉取路由，旧 `/api/v1/getcode` 仅作为已部署 stager 的过渡路径。两棵 Windows 模板树 MUST 包含行为一致的 BOF 加载器；两棵 Linux 模板树 MUST 在下载前明确拒绝 BOF 任务，且 MUST NOT 尝试解析 COFF。两棵 Linux 模板树 MUST 包含逐字节一致的 `core/memfd_exec.go`，并 MUST 在插件任务中采用一致的内存拉取与 memfd 执行路径；该文件 MUST NOT 引入 cgo 或平台相关的构建标签，以保证两棵树在 `CGO_ENABLED=0` 下均可编译。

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

#### Scenario: Linux 两棵树的 memfd 加载器一致

- **WHEN** 比较两棵 Linux 模板树的内存拉取与执行实现
- **THEN** 两棵树 MUST 包含逐字节一致的 `core/memfd_exec.go`
- **AND** 两棵树 MUST 在 `CGO_ENABLED=0` 下交叉编译通过


### Requirement: 植入端任务能力上报

Windows 与 Linux 后门 MUST 在上报的主机信息中携带 `caps` 字段。具有分段注入能力的后门 MUST 至少包含 `proc_inject_v1`；能发 v2 进程快照的后门 MUST 包含 `proc_list_v2`；能终止进程的后门 MUST 包含 `proc_kill_v1`。具备 Linux 插件无文件加载能力的后门 MUST 包含 `linux_memfd_v1`。http_bind_worker MUST 把 `caps` 落库并经 `GetHostInfo` 透出；master MUST 只向 `caps` 含 `proc_inject_v1` 的主机下发 0xB4，只向 `caps` 含 `proc_kill_v1` 的主机下发 0xAA，并按 `caps` 是否含 `proc_list_v2` 解释进程回报格式。`linux_memfd_v1` 仅用于识别后门的插件加载实现方式，MUST NOT 成为下发 0xA8 的前置条件。旧后门未上报 `caps` 时 MUST 视为不具备对应能力，master MUST NOT 据此下发 0xB4 或 0xAA。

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
