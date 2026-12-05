# Spec Delta

## MODIFIED Requirements

### Requirement: 文件与插件类任务的内容格式

0xA5 MUST 为 `文件节点数据面地址|一次性token|落地文件名|目标目录`、0xA6 MUST 为 `文件节点数据面地址|一次性token|目标文件路径`、0xA8 MUST 为 `文件节点数据面地址|对象key|文件类型|执行方式|参数`（参数放最后，允许包含分隔符）。一次性 token MUST 由文件节点铸造并对被控端不透明；插件加载 MUST 按对象 key 拉取而不走一次性 token。当 0xA8 的文件类型为 `bof` 时，执行方式段 MUST 承载 BOF 入口符号（默认 `go`），参数段 MUST 承载 base64 编码的 CS bof_pack 字节；非 BOF 插件的 0xA8 语义 MUST 保持不变。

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

## ADDED Requirements

### Requirement: BOF 任务的平台可用性与降级

0xA8 的 BOF 语义 MUST 只在 Windows x64 后门上执行。Linux 后门收到 BOF 任务时 MUST 在下载插件对象前回报不支持并继续运行；不认识 BOF 语义的旧后门 MUST 按普通插件路径执行失败、回报错误并继续心跳，MUST NOT 崩溃或中断会话。master 与 http_bind_worker MUST NOT 因 BOF 任务改变任务类型码、路由下标、队列顺序或结果匹配令牌。

#### Scenario: Linux 后门拒绝 BOF

- **WHEN** Linux 后门收到 `filetype=="bof"` 的 0xA8 任务
- **THEN** 后门 MUST 回报“当前平台不支持 BOF 插件（仅支持 Windows x64）”
- **AND** MUST NOT 下载或解析插件对象

#### Scenario: 旧后门收到 BOF 任务

- **WHEN** 不支持 BOF 的存量后门收到 0xA8 且文件类型为 bof
- **THEN** 后门 MUST 回报一条执行失败的结果
- **AND** 后续命令与心跳 MUST 继续正常工作

#### Scenario: BOF 任务不改变协议形状

- **WHEN** master 下发 BOF 任务
- **THEN** 任务 MUST 仍使用 0xA8、仍按纳秒令牌匹配结果
- **AND** 控制面与数据面路由下标、token 传输位置与 plugin 桶权限 MUST 保持不变
