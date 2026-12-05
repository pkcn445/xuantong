# 后门通讯协议契约

## Purpose

本能力定义后门（被控端）与玄同管控平台之间的通讯契约：控制面与数据面的随机路由形状与下标语义、后门上线握手与会话密钥、任务类型码与任务内容格式、任务结果的精确回写规则，以及后门配置模板在编译期如何被写入 API/RAPI 数组。它是 http_bind_worker、fileworker 与后门二进制多方共享的硬契约：下标或内容格式一旦变更，已编译的后门会静默失联或把结果写到错误的记录上，因此任何改动都必须同步后门模板源码、协议文档与本规格。本能力的边界仅覆盖"通讯契约"本身；文件字节流的直传授权与桶权限、worker 台账与调度策略属于其它能力，不在此处展开。

## Requirements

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

### Requirement: 每条路由的形状为前缀加随机标识

每条路由 MUST 是 `/<路由前缀>/<随机标识>` 形状（前缀与标识之间用一个斜杠，标识为随机 UUID）。路由前缀 MUST 在首次生成配置时由不可预测的随机字符串构成，MUST NOT 使用 `http`、`pty`、`nc`、`c2` 等固定业务语义词；配置中已有前缀 MUST 原样复用。路由 MUST 与业务语义无关，仅用于隐藏后门接口；同一 worker 的路由在重启后 MUST 复用同一批，以保证已植入的后门仍然能回连。

#### Scenario: 生成的路由形状

- **WHEN** worker 首次生成配置且路由字段为空
- **THEN** 每条路由 MUST 形如 `/<路由前缀>/<随机标识>`
- **AND** 路由前缀 MUST NOT 等于 `http`、`pty`、`nc` 或 `c2`
- **AND** 同一个 worker 生成的所有路由 MUST 共用同一个前缀
- **AND** 随机标识 MUST 逐条不同

#### Scenario: 重启后复用既有路由

- **WHEN** worker 重启且配置文件已存在
- **THEN** worker MUST 复用文件里已有的路由与前缀
- **AND** 已植入该批路由的后门 MUST 仍能回连

#### Scenario: 存量固定前缀配置不被迁移

- **WHEN** 已有配置中的 `route` 为 `c2`（或 `http` / `pty` / `nc`）且 `routes` 非空
- **THEN** worker MUST 原样保留该前缀与整批路由
- **AND** MUST NOT 因为前缀是固定语义词而自动重生成

### Requirement: 控制面下标语义固定

控制面 MUST 保持 6 个固定下标：0 上线、1 心跳取任务、2 结果回报、3 进程回报、4 预留（原超级终端槽位）、5 目录回报。后门 MUST 按同一下标回连；调整下标顺序 MUST 同步修改后门模板源码，否则已生成的后门会全部失联。下标 4 为预留槽位：终端通道不经传输控制面，由后门直连独立终端节点（见 pty-terminal 能力）；任何传输的控制面 MUST NOT 在该下标挂载业务，未挂载路由按未匹配路由处理（返回伪装响应），下标条数 MUST 保持 6 条不变。

#### Scenario: 上线与心跳走各自下标

- **WHEN** 后门首次上线
- **THEN** 后门 MUST 使用控制面下标 0 发起上线握手
- **AND** 后续每次心跳 MUST 使用下标 1 领取任务

#### Scenario: 结果与进程、目录回报走各自下标

- **WHEN** 后门回传任务执行结果
- **THEN** 后门 MUST 使用控制面下标 2 回报
- **AND** 进程列表 MUST 经下标 3 回报，目录列表 MUST 经下标 5 回报

#### Scenario: 超级终端走下标 4

- **WHEN** 后门收到终端任务 0xB3 并回连终端
- **THEN** 该后门 MUST 以 WebSocket 直连任务内容第 1 段携带的独立终端节点地址（见 pty-terminal 能力）
- **AND** 下标 4 已不再承载终端回连，后门 MUST NOT 经传输控制面的任何下标（含下标 4）建立终端会话

#### Scenario: 超级终端下标在 http 控制面不挂载

- **WHEN** 客户端以 WebSocket 方式访问 http 控制面下标 4 的路由
- **THEN** 该路由未被业务挂载，按未匹配路由返回伪装拦截页
- **AND** 路由条数与下标布局保持不变，存量已生成的后门仍按原下标回连其余通道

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

### Requirement: 控制面报文使用会话密钥与伪装信封

控制面报文 MUST 使用 profile 指定的 beacon id 请求头与请求/响应信封字段名。请求载荷 MUST 为 AES-256-GCM 密封的 JSON，明文包含时间戳，AEAD nonce 随密文传输，并绑定操作、方向与 beacon_id 作为 AAD。会话密钥 MUST 由 Beacon 用加密随机数生成并通过 RSA-OAEP 交给监听器。服务端 MUST 校验 GCM、时间戳窗口与 nonce 未重放；失败时 MUST NOT 返回任何任务内容。

#### Scenario: 心跳请求携带加密信封

- **WHEN** 后门向控制面下标 1 发起心跳
- **THEN** 请求 MUST 携带 profile 指定的 beacon id 头
- **AND** 数据字段 MUST 为使用本主机会话密钥密封的密文
- **AND** 响应中的任务载荷 MUST 以同一会话密钥密封回传

#### Scenario: 重放或篡改被拒绝

- **WHEN** 服务端收到相同 nonce 的重放请求，或密文/AAD 被篡改
- **THEN** 服务端 MUST 拒绝该请求
- **AND** MUST NOT 下发任务或改变主机状态

#### Scenario: 会话密钥无效时不泄露内容

- **WHEN** 请求无法用已知会话密钥解开
- **THEN** 控制面 MUST 返回 profile 定义的会话失效状态
- **AND** MUST NOT 返回任何任务内容

### Requirement: 上线为两阶段握手且主机标识为稳定 beacon_id

上线 MUST 是两阶段握手：Beacon 生成 32-byte 会话密钥并通过 RSA-OAEP 交给监听器；随后用该密钥密封主机信息上报。监听器 MUST 以 `beacon_id` 作为主机 ID，MUST 校验请求头与载荷中的 beacon_id 一致。同一 beacon_id 重复上线 MUST 更新既有记录并保留人工备注。

#### Scenario: 首次上线的两阶段

- **WHEN** 后门向控制面下标 0 发起 RSA 握手
- **THEN** 监听器 MUST 解出会话密钥并将其登记为待确认
- **AND** 后门用该密钥密封主机信息再次上报时 MUST 落库并返回上线成功

#### Scenario: beacon_id 不一致

- **WHEN** 上线载荷中的 beacon_id 与请求头不一致
- **THEN** 监听器 MUST 拒绝上线
- **AND** MUST NOT 插入或更新主机记录

#### Scenario: 重复上线不产生重复记录

- **WHEN** 同一 beacon_id 再次上报主机信息
- **THEN** 监听器 MUST 更新既有主机记录
- **AND** MUST NOT 插入第二行主机记录，人工备注 MUST 保留

### Requirement: 控制面挂载前缀可配置且路由形状不变

控制面 MUST 按 `profile.mount_prefix` 与 `profile.transport.method` 挂载 5 条业务路由；下标 4 MUST 保持未挂载。6 条路由值 MUST 仍为 `/<随机前缀>/<uuid>`，MUST NOT 因 profile 改变路由条数或下标语义。未匹配路由 MUST 继续返回伪装拦截页。

#### Scenario: 自定义挂载前缀

- **WHEN** profile 将 mount prefix 设为 `/assets/v2`
- **THEN** 5 条业务路由 MUST 可在 `/assets/v2/<随机前缀>/<uuid>` 访问
- **AND** 路由数组条数 MUST 仍为 6，下标语义不变

#### Scenario: 下标 4 保持未挂载

- **WHEN** 客户端访问控制面下标 4 的路由
- **THEN** 该路由 MUST 按未匹配路由返回伪装拦截页
- **AND** MUST NOT 承载任何业务

#### Scenario: 未匹配路由返回伪装页

- **WHEN** 客户端访问未注册的路径
- **THEN** 响应 MUST 为伪装的安全狗拦截页
- **AND** MUST NOT 暴露路由不存在或控制面身份

### Requirement: 控制面载荷防重放与时钟窗口

服务端 MUST 拒绝时间戳超出 profile 窗口的载荷，MUST 拒绝同一会话内已使用的 nonce。nonce 缓存 MUST 有 TTL 与容量上限。服务端 MUST 不因拒绝重放而改变主机会话或任务队列状态。

#### Scenario: 时间戳超出窗口

- **WHEN** 载荷时间戳与服务器时间相差超过 `profile.crypto.timestamp_skew_seconds`
- **THEN** 服务端 MUST 拒绝该载荷
- **AND** MUST NOT 下发任务

#### Scenario: nonce 重复

- **WHEN** 同一会话重复提交已使用过的 nonce
- **THEN** 服务端 MUST 拒绝该请求
- **AND** nonce 缓存 MUST 在 TTL 或容量上限内清理

#### Scenario: 拒绝不改变状态

- **WHEN** 服务端因重放、时钟窗口或 GCM 校验失败拒绝请求
- **THEN** 主机会话、在线状态与任务队列 MUST 保持不变
- **AND** 响应 MUST NOT 泄露会话密钥或任务内容

### Requirement: 任务内容由 master 拼装、http_bind_worker 只负责排队

任务类型码与任务内容 MUST 由 master 拼好（文件、进程、终端、插件等常规操作），**或**由监听器节点的后门指令注册表在 `HostExec` 路径上翻译生成（`shell` / `execute` / 监听器自定义指令；内置 `http/v1` 监听器的映射见 `host-command` 能力）。无论来源，http_bind_worker MUST 只负责把任务入队并落任务日志，MUST NOT 解析、改写内容；`SendCommand.content` 对节点仍是不透明字节串。任务队列 MUST 是按主机维度的先进先出队列，一次心跳 MUST 只取走一条任务，队列中的其余任务 MUST 保留等待后续心跳。

`HostExec` 路径生成的任务 MUST 复用既有任务类型与内容格式（内置实现：`shell` → `0xA1`、`execute` → `0xB2`、`sleep` → `0x002`），MUST NOT 引入新任务类型；任务日志、队列上限、结果 `(host_id, token)` 匹配与凭据脱敏规则 MUST 保持不变。

#### Scenario: 连续下发两条命令按序领取

- **WHEN** master 在同一秒内向同一主机先后下发两条命令任务
- **THEN** http_bind_worker MUST 把两条任务按先后顺序排入该主机的队列
- **AND** 后门第一次心跳 MUST 只取走第一条、第二次心跳 MUST 取走第二条

#### Scenario: 队列为空时不发任务

- **WHEN** 后门心跳时该主机队列为空
- **THEN** http_bind_worker MUST 以"无任务"状态应答
- **AND** 后门 MUST 把该应答视作心跳正常并继续按自身节奏休眠

#### Scenario: 监听器指令生成标准任务

- **WHEN** 操作员通过 `HostExec` 下发 `shell whoami`
- **THEN** 监听器 MUST 生成 `0xA1`、内容 `whoami` 的任务并经 `SendCommand` 入队
- **AND** 任务日志、队列顺序与结果回写 MUST 与 master 直接下发 `0xA1` 时完全一致

#### Scenario: 常规操作仍由 master 拼装

- **WHEN** master 下发插件加载 `0xA8`、进程注入 `0xB4` 或终端会话 `0xB3`
- **THEN** 任务内容 MUST 仍由 master 按既有五段/多段格式拼装
- **AND** 监听器 MUST NOT 解析或改写其中的凭据/地址段

#### Scenario: 指令生成任务不新增类型

- **WHEN** 监听器把 `shell` / `execute` / `sleep` 翻译成任务
- **THEN** 任务类型 MUST 属于既有 `0x001` / `0x002` / `0xA1`–`0xB9`
- **AND** MUST NOT 要求 Beacons 模板、C stager 或路由下标改动

### Requirement: 会话与心跳类任务的内容格式

0x001 MUST 携带空内容，后门收到后 MUST 结束本次运行；0x002 MUST 携带新的心跳间隔秒数（纯数字），后门 MUST 用它替换自身心跳间隔。心跳间隔 MUST 不低于 1 秒。

#### Scenario: 下线任务

- **WHEN** master 向主机下发 0x001 任务且内容为空
- **THEN** 后门收到后 MUST 结束运行并回报一条下线结果

#### Scenario: 修改心跳间隔

- **WHEN** master 下发 0x002 任务且内容为 `30`
- **THEN** 后门 MUST 把自身心跳间隔更新为 30 秒
- **AND** MUST 回报一条含新间隔的结果

#### Scenario: 心跳间隔低于下限

- **WHEN** master 下发的 0x002 内容小于 1 秒
- **THEN** master MUST 在下发前把它收敛为 1 秒

### Requirement: 主机操作类任务的内容格式

主机操作类任务的内容 MUST 为：0xA1 命令串、0xA2 空（请求进程列表）、0xA3 `文件节点数据面地址|HTTP拉取路由|临时拉取凭据|PID|载荷sha256`（进程克隆）、0xA4 路径、0xA7 路径（删除文件）、0xA9 `路径,新名`（压缩）、0xAA 进程 PID（终止进程）、0xB0 `路径,新路径`（重命名）、0xB1 路径（建目录）、0xB2 `路径|参数`（执行程序）、0xB3 `终端节点ws地址|会话密钥|可执行路径`（超级终端）、0xB4 `文件节点数据面地址|HTTP拉取路由|临时拉取凭据|PID|载荷sha256`（注入到指定 PID 进程）。0xA2 的进程列表回报 MUST 遵循「进程列表 v2 回报格式」；0xAA 的详细语义见「终止进程任务 0xAA」。0xB3 由 master 在编排终端会话时下发（编排契约见 pty-terminal 能力）：植入端 MUST 按格式解析，以 WebSocket 直连第 1 段终端节点地址、携带第 2 段会话密钥完成鉴权，并启动第 3 段可执行路径的本地终端会话；内容无法解析或连接失败时 MUST 回报一条失败结果并继续按心跳节奏运行。0xA3 与 0xB4 由 master 在进程克隆与进程注入时下发，详细语义分别见「进程克隆任务 0xA3」与「注入任务 0xB4」；不识别 0xA3、0xB3、0xB4 或 0xAA 的存量植入端 MAY 回报「不支持该功能」并继续运行，master MUST 通过能力上报避免向无能力后门下发 0xA3、0xB4 或 0xAA。其余任务被控端 MUST 按格式解析并原样回报执行结果。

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

- **WHEN** 不识别 0xA3、0xB3、0xB4 或 0xAA 的存量植入端收到对应任务
- **THEN** 该植入端回报「不支持该功能」并继续运行
- **AND** master 在任务日志中如实呈现该回报，终端会话凭证按 TTL 自然过期回收

### Requirement: 文件与插件类任务的内容格式

0xA5 MUST 为 `文件节点数据面地址|临时拉取凭据|落地文件名|目标目录`、0xA6 MUST 为 `文件节点数据面地址|临时拉取凭据|目标文件路径`、0xA8 MUST 为 `文件节点数据面地址|临时拉取凭据|文件类型|执行方式|参数`（参数放最后，允许包含分隔符）。三者的 token 段 MUST 为文件节点铸造的 32 位十六进制凭据，该凭据同时充当该次数据面会话的加密密钥，后门 MUST 以它发起数据面握手而非放进帧的固定字段。插件加载 MUST 凭该凭据拉取，MUST NOT 再按对象 key 直取。当 0xA8 的文件类型为 `bof` 时，执行方式段 MUST 承载 BOF 入口符号（默认 `go`），参数段 MUST 承载 base64 编码的 CS bof_pack 字节；非 BOF 插件的 0xA8 语义 MUST 保持不变。当 0xA8 由具备 `linux_memfd_v1` 能力的 Linux 后门处理且文件类型不是 `bof` 时，后门 MUST 把插件对象拉取到内存并以 `memfd_create` 承载、经 `/proc/self/fd` 执行，MUST NOT 把插件对象写入磁盘。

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

### Requirement: 后门配置模板在编译期写入 API 与 RAPI 数组

后门配置 MUST 在编译期由编译器写入：控制面地址与路由数组 API[6]、数据面地址与路由数组 RAPI[7]。数据面 MUST 按每次生成请求临时切换到所选文件节点（地址取其对外数据面地址、路由取其 7 条数据面路由），编译结束后 MUST 还原；编译 MUST 串行化以免并发请求互相污染。控制面或数据面配置缺失时 MUST 报错中止生成，不得产出静默失联的植入物。

#### Scenario: 按请求切换数据面

- **WHEN** master 指定某个文件节点请求生成后门
- **THEN** 编译出的后门配置 MUST 写入该文件节点的数据面地址与 7 条数据面路由
- **AND** 编译结束后编译器的数据面字段 MUST 恢复为原值

#### Scenario: 数据面配置缺失时中止生成

- **WHEN** 生成请求没有携带目标文件节点的数据面地址或路由
- **THEN** 编译 MUST 报错中止
- **AND** MUST NOT 产出会静默失联的植入物

### Requirement: 各平台后门模板树保持一致

Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵后门模板树 MUST 保持一致的 API[6] 与 RAPI[7] 数组形状与下标注释。下标语义或数组长度变更 MUST 同步全部模板树；基于 C 的 stager 模板 MUST 使用编译期写入的 RAPI[5] 分段拉取路由，MUST NOT 内置任何固定拉取路径。两棵 Windows 模板树 MUST 包含行为一致的 BOF 加载器；两棵 Linux 模板树 MUST 在下载前明确拒绝 BOF 任务，且 MUST NOT 尝试解析 COFF。两棵 Linux 模板树 MUST 包含逐字节一致的 `core/memfd_exec.go`，并 MUST 在插件任务中采用一致的内存拉取与 memfd 执行路径；该文件 MUST NOT 引入 cgo 或平台相关的构建标签，以保证两棵树在 `CGO_ENABLED=0` 下均可编译。

#### Scenario: 四棵模板树形状一致

- **WHEN** 比对四棵后门模板树的配置
- **THEN** 它们的控制面数组 MUST 都是 6 项、数据面数组 MUST 都是 7 项
- **AND** 两者对下标含义的注释 MUST 一致

#### Scenario: C 模板不依赖路由数组

- **WHEN** 新 stager 的 RAPI[5] 路由不可用，或目标文件节点未挂载该通道
- **THEN** stager MUST 判定拉取失败并退出
- **AND** MUST NOT 回退到任何固定路径

#### Scenario: C 模板使用 RAPI[5] 分段路由

- **WHEN** 基于 C 的 stager 模板请求文件节点上的常驻产物
- **THEN** 它 MUST 使用编译期写入的 RAPI[5] 随机路由
- **AND** 生成的源码 MUST NOT 包含任何固定拉取路径

#### Scenario: Windows 与 Linux 的 BOF 能力差异

- **WHEN** 比较两棵 Windows 模板树与两棵 Linux 模板树的插件处理逻辑
- **THEN** 两棵 Windows 树 MUST 内置同一套 BOF 加载器
- **AND** 两棵 Linux 树 MUST 对 `filetype=="bof"` 明确回报不支持，且不改变非 BOF 插件行为

#### Scenario: Linux 两棵树的 memfd 加载器一致

- **WHEN** 比较两棵 Linux 模板树的内存拉取与执行实现
- **THEN** 两棵树 MUST 包含逐字节一致的 `core/memfd_exec.go`
- **AND** 两棵树 MUST 在 `CGO_ENABLED=0` 下交叉编译通过

### Requirement: 未匹配路由返回伪装拦截页

控制面与数据面对未匹配的路由 MUST 返回伪装的安全狗拦截页（正常响应状态加一段 HTML），而不是暴露路由不存在。这 MUST 被视为预期行为，不得当作缺陷排查。

#### Scenario: 访问不存在的后门路径

- **WHEN** 客户端访问控制面或数据面上未注册的路径
- **THEN** 服务 MUST 返回伪装的安全狗拦截页
- **AND** MUST NOT 返回暴露内部路由结构的错误信息

### Requirement: stager 拉取常驻 Windows 载荷

文件节点 MUST NOT 提供任何固定路径的免凭据载荷端点：数据面只挂路由数组里的随机路由，未匹配路径 MUST 落到伪装拦截页。C stager MUST 只经 RAPI[5] 分段拉取 `shellcode` 分区常驻 key `windows` 的内容，MUST NOT 请求或依赖任何固定路径。`windows` 缺失、内容不是偶数长度 hex、或目标节点未挂载 RAPI[5] 时，stager MUST 判定拉取失败并退出，MUST NOT 执行任何未通过最终 CRC 校验的字节，MUST NOT 回退到其它路径。`stager` 常驻 key MUST 仅保存 stager 加载器产物本身。

#### Scenario: stager 拉取全量载荷

- **WHEN** stager 请求文件节点的 RAPI[5] 分段路由
- **THEN** 文件节点 MUST 按 `offset` 与 `checksum` 返回 `shellcode/windows` 的二进制分片
- **AND** MUST NOT 返回 `shellcode/stager` 的内容
- **AND** 响应 MUST 带 `Content-Length` 与 `X-Stage-Total`/`X-Stage-Offset`/`X-Stage-CRC32`

#### Scenario: windows 载荷尚未生成

- **WHEN** `shellcode/windows` 不存在或内容不是偶数长度 hex
- **THEN** RAPI[5] MUST 返回同形诱饵响应，不暴露真实状态
- **AND** stager MUST 因最终 CRC 校验不通过而退出，不执行任何字节
- **AND** MUST NOT 回退返回 `stager` key 的内容

#### Scenario: 大载荷响应

- **WHEN** `shellcode/windows` 的 hex 内容超过 2048 字节
- **THEN** 每个分段响应 MUST 仍为带 `Content-Length` 的定长响应且 MUST NOT 使用 chunked
- **AND** stager 拼接出的二进制 MUST 与对象内容的最终 CRC 一致

#### Scenario: 非伪装 Host

- **WHEN** 请求的 Host 不是 `360.net`、`360.net:80` 或 `360.net:443`，或请求的是任何固定路径（如 `GET /api/v1/getcode`）
- **THEN** 文件节点 MUST 返回伪装拦截页
- **AND** MUST NOT 读取或返回任何 shellcode 对象

### Requirement: 注入任务 0xB4

0xB4 MUST 用于 Windows x64 后门的分段 Shellcode 进程注入，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|临时拉取凭据|PID|载荷sha256`。后门 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段的凭据完成 RAPI[3] 的数据面握手，按第 5 段摘要校验收到的 hex 文本，校验通过后才把解码后的 Shellcode 注入第 4 段 PID 对应的**目标进程内**——MUST 打开该 PID 的进程句柄，在目标进程的地址空间内分配内存、写入载荷并创建远程线程执行载荷；MUST NOT 以目标进程的映像再启动一个同名新进程来承载载荷。注入失败（目标进程已退出、权限不足、远程内存分配失败或远程线程创建失败）MUST 回报失败并给出具体原因，MUST NOT 回报成功。Linux 后门收到 0xB4 MUST 回报「不支持该功能」并继续心跳。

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

### Requirement: 端口转发任务 0xB5

0xB5 MUST 为端口转发任务。任务内容 MUST 由 master 拼装为六段：

```
<代理节点控制ws地址>|<16位转发key>|<目标地址或 ->|<转发ID>|<mode:port|socks5>|<transport:direct|lateral>
```

第 5 段 MUST 为 `port`（固定目标，兼容存量）或 `socks5`（RFC1928 动态目标）；第 6 段 MUST 为 `direct`（后门直拨，缺省）或 `lateral`（控制/数据 WS 经横向链路中转）。`mode=socks5` 时第 3 段 MUST 为 `-`，动态目标由 `open` 控制帧按 CONNECT 下发。`http_bind_worker` MUST 只负责排队，不解析、不改写。master MUST 拒绝包含 `|` 的目标地址，并 MUST 用 `net.SplitHostPort` 校验第 3 段为合法 `host:port`（`socks5` 的 `-` 除外）。

master MUST 按主机 `caps` 门控下发：`mode=socks5` 只下发给 `caps` 含 `proxy_socks_v1` 的后门，`transport=lateral` 只下发给 `caps` 含 `proxy_relay_v1` 且自身是内网叶子的主机；未声明对应能力的旧后门 MUST NOT 收到 `socks5`/`lateral` 的转发。后门 MUST 在主机信息 `caps` 中如实声明 `proxy_socks_v1`（能解析动态目标 `open` 帧并按第 4 段拨号）与 `proxy_relay_v1`（能用横向链路 `OPEN(connect)` 承载代理协议），未实现 MUST NOT 声明。

植入端 MUST 解析并校验 ws 地址、16 位 key 与目标格式；MUST 在独立 goroutine 中运行，不得阻塞心跳循环。植入端 MUST 主动出站连接第 1 段控制 WebSocket 并携带 `?type=t&key=<key>`，首帧 MUST 为精确的 `hello|proxyv1`（MUST NOT 追加版本段，旧代理节点要求精确匹配），收到 `ready|<forward_id>|<listen_port>` 后才可回报「转发已建立」。密文格式能力协商 MUST 走控制隧道：代理节点 MAY 在 `ready` 第 4 段追加自身支持的密文格式版本（`3` = v3）；植入端收到 ≥3 的声明后 MUST 回发 `cipher|<自身最高版本>` 帧，双方均声明 v3 后该连接才使用 v3 格式，否则 MUST 按旧格式互通。植入端 MUST 以 `forward_id` 在进程内去重，重复任务 MUST 回报「转发任务已在运行」并返回，MUST NOT 建立第二条控制连接。旧后门兼容性 MUST 保留：四段内容（第 5/6 段缺省）MUST 按 `port`/`direct` 语义处理；新后门解析六段时第 5/6 段缺失 MUST 按缺省归一；旧后门以 `SplitN(...,4)` 解析六段内容时第 4 段为 `转发ID|mode|transport`，仅用于进程内去重，MUST NOT 影响连接行为。

`transport=lateral` 时，植入端 MUST 自身是内网叶子后门（编译期已写入横向链路配置），并 MUST 用横向链路的 `OPEN(connect, <控制ws地址的 host:port>)` 获得字节流代替 `net.Dial`，控制 WS 与数据 WS MUST 各开一条流；WebSocket 拨号 MUST 通过 `gorilla.Dialer.NetDial` 使用该流建立，`wss://` 地址 MUST 直接回报不支持。流打开失败 MUST 视为该隧道不可用并按既有重连策略处理（经链路的控制重连间隔为 5 秒，永久错误 MUST 退出），MUST NOT 静默改直连。直连后门（未配置横向链路）收到 `transport=lateral` 的任务 MUST 回报「不支持该功能：当前后门未配置横向链路」并继续运行。

控制隧道断开后，植入端 MUST 在 5 秒加抖动后使用同一 key 重试；握手 HTTP 401/404、关闭码 4001/4002/4003 或非 503 的握手失败 MUST 永久退出并回报原因；503、网络错误与关闭码 1001 MUST 重试。植入端 MUST 为控制与数据 WebSocket 设置读超时与 pong handler，MUST NOT 因半开连接永久阻塞。

收到控制帧 `open|<stream_token>|<stream_key>` 后，植入端 MUST 按 0xB5 第 5 段解释目标：`port` 模式下固定拨号第 3 段目标；`socks5` 模式下 `open` 帧 MUST 为 `open|<stream_token>|<stream_key>|<target>`，植入端 MUST 以第 4 段为动态目标拨号，第 4 段为空时 MUST 回落第 3 段。与节点协商 cipher v3 时 `open` 帧 MUST 追加 cipherVer 段（固定模式第 4 段、SOCKS5 模式第 5 段），未协商时 MUST 保持旧段数。植入端 MUST NOT 对固定模式的多余段做目标解释。拨号成功后再以 `?type=d&key=<key>&stream=<token>` 连接数据 WebSocket；目标拨号失败 MUST 通过控制帧 `error|<token>|<可读原因>` 回报并放弃该 stream。

数据 WebSocket MUST 承载 AES 密文文本帧，密钥 MUST 为该控制帧下发的 `stream_key`（32 个十六进制字符，解码后 16 字节），MUST NOT 取自任何部署级共享秘密；单帧明文上限 32 KiB。TCP EOF MUST 通过明文哨兵 `vbfwd1:fin` 传播为对端 `CloseWrite`，两个方向都结束或任一端错误时关闭 stream。解密失败或空明文 MUST 关闭该 stream，MUST NOT 静默丢帧。

不识别 0xB5 的存量植入端 MUST 继续按未知任务类型回报「不支持该功能」并继续运行。新模板 MUST 在 Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵树中同时实现 `core/send.go` 的 0xB5 分支、平台无关的 `core/proxy.go`（含动态目标与 `transport=lateral` 分支）与 `core/relay.go` 的 `stream` 形式；同平台两棵树（Linux 与 ShellCode/Linux、Windows 与 ShellCode/Windows）的对应文件 MUST 逐字节一致，跨平台之间 MUST 逻辑一致且仅允许 module 导入名不同。模板 `AESDecrypt` MUST 对畸形 hex、非块长度整数倍与非法 padding 安全失败而不 panic。后门编译配置 MUST NOT 再包含部署级通讯密钥 `config.KEY`。

#### Scenario: 创建转发后建立控制隧道

- **WHEN** master 下发 0xB5 且内容为 `ws地址|16位key|target|forward_id|port|direct`
- **THEN** 后门连接控制 WS、发送 hello 并等待 ready
- **AND** 收到 ready 后回报「转发已建立」，控制隧道保持在线

#### Scenario: 外部连接触发数据通道

- **WHEN** 外部客户端连接代理节点固定转发监听端口
- **THEN** 后门收到 `open|token|stream_key`（协商 v3 时第 4 段为 cipherVer），拨通第 3 段 target 后连接数据 WS
- **AND** 两侧字节经 AES 帧双向转发

#### Scenario: SOCKS5 动态目标

- **WHEN** master 下发 0xB5 且第 3 段为 `-`、第 5 段为 `socks5`，后门随后收到 `open|token|stream_key|<target>`
- **THEN** 后门 MUST 以第 4 段 target 为动态目标拨号
- **AND** 第 4 段为空时 MUST 回落第 3 段；目标缺失或非法时 MUST 通过 error 帧回报

#### Scenario: 经横向链路传输

- **WHEN** 0xB5 第 6 段为 `lateral`
- **THEN** 后门 MUST 先用 `OPEN(connect, 代理节点 host:port)` 打开字节流，再在其上跑控制 WS 与数据 WS
- **AND** 流打开失败 MUST 按重连策略处理并回报可读原因，MUST NOT 改直连

#### Scenario: 断线重连

- **WHEN** 控制 WS 因网络抖动断开
- **THEN** 后门 5 秒加抖动后使用同一 key 重连
- **AND** 重连成功后转发恢复，不重复上报「转发已建立」

#### Scenario: 手动关闭转发

- **WHEN** 代理节点以关闭码 4001 关闭控制 WS
- **THEN** 后门永久退出该转发并回报「转发已关闭」
- **AND** 不再重试；其他 0xB5 转发不受影响

#### Scenario: 存量后门降级

- **WHEN** 不支持 0xB5 的存量后门收到该任务，或六段内容到达未声明新 caps 的旧后门
- **THEN** 不支持的后门回报「不支持该功能」并继续按心跳节奏运行
- **AND** 六段内容到达旧后门时第 4 段为 `转发ID|port|direct`，仅用于去重，行为与四段一致

#### Scenario: 目标不可达

- **WHEN** 后门收到 open 但 target 拒绝连接
- **THEN** 后门发送 error 控制帧并放弃该 stream
- **AND** 控制隧道保持在线，后续外部连接仍可重试

#### Scenario: 能力门控

- **WHEN** master 为缺少 `proxy_socks_v1` 的后门创建 SOCKS5 转发，或为缺少 `proxy_relay_v1` 的主机创建 `lateral` 传输转发
- **THEN** master MUST 在创建前拒绝并提示重新编译部署后门
- **AND** MUST NOT 下发对应 0xB5 任务

#### Scenario: 四棵模板树一致

- **WHEN** 比对四棵后门模板树
- **THEN** 四棵 `core/send.go` 都包含 0xB5 分支且 `core/proxy.go` 都包含动态目标与 lateral 分支
- **AND** 两棵 Linux 树与两棵 Windows 树各自的 `core/proxy.go` 逐字节一致，跨平台仅 module 导入名不同
- **AND** 四棵树的后门配置 MUST NOT 含 `config.KEY`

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

### Requirement: 进程克隆任务 0xA3

0xA3 MUST 用于以目标进程的映像为模板克隆出新进程并向其注入 Shellcode，内容 MUST 为 `文件节点数据面地址|HTTP拉取路由|临时拉取凭据|PID|载荷sha256`，与 0xB4 同构；第 4 段 PID MUST 表示克隆模板的来源进程。植入端 MUST 使用第 2 段路由而不是编译期 RAPI 数组拉取第 1 段地址上的对象，用第 3 段的凭据完成 RAPI[3] 的数据面握手，按第 5 段摘要校验收到的 hex 文本，校验通过后才克隆并注入；克隆时 MUST 以目标进程的**完整映像路径**启动新进程，MUST NOT 以裸基名经默认搜索顺序解析（取不到完整路径时 MAY 回落基名）。Linux 植入端收到 0xA3 MUST 回报「不支持该功能」并继续心跳。存量植入端按旧格式（纯十进制 PID）收到 0xA3 时 MUST 回报参数错误，MUST NOT 回落到不经凭据握手与摘要校验的旧拉取路径。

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

### Requirement: 后门编译配置不含部署级通讯密钥

后门编译配置 MUST NOT 包含部署级通讯密钥。后门各数据面（文件、插件、终端、代理）使用的加密材料 MUST 由目标节点按会话或按 stream 独立铸发并下发，MUST NOT 取自编译期写入的共享密钥。MUST NOT 存在任何需要多份节点配置逐字节对齐才能工作的部署级通讯密钥。

#### Scenario: 编译产物不含共享密钥

- **WHEN** 编译任一后门载荷
- **THEN** 产物配置中 MUST NOT 出现部署级通讯密钥字段
- **AND** 产物 MUST NOT 因缺少该字段而使任何数据面降级为共享密钥通道

#### Scenario: 部署不再要求跨节点对齐密钥

- **WHEN** 操作员部署 http_bind_worker、pty_worker 与 proxy_worker
- **THEN** 三者 MUST NOT 需要写入或对齐同一个通讯密钥
- **AND** 各节点首启生成的配置 MUST 可直接互联工作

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

### Requirement: 横向链路任务 0xB6 与 0xB7

`0xB6`（`LATERAL_LINK`）MUST 由 master 在操作员「启动链路/重新下发」时下发，内容 MUST 为以下两种之一：

```
xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
xtl1|stream|-|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
```

`0xB7`（`LATERAL_UNLINK`）内容 MUST 仅为 `link_id`。`0xB6` 的 `relay_key` MUST 为 64 位十六进制（32 字节）per-link 密钥；`stream` 形式第 3 段 MUST 为固定占位 `-`（不使用中继 WebSocket、不携带 `relay_key`），其余段与 `ws` 形式对齐。`link_id` MUST 为 32 位十六进制；`transport` MUST 为 `smb`/`tcp`；`direction` MUST 为 `bind`/`reverse`；`connect_timeout`/`retry_interval` 为秒，缺省 600/5。`http_bind_worker` MUST 只排队与送达，MUST NOT 解析、改写或消费其中任何字段。

`0xB6`/`0xB7` 的内容由监听器节点在 `GetLateralTask` 中拼装（因为含 per-link `relay_key`），master MUST 原样 `SendCommand`、MUST NOT 解析或改写。父级主机自身是内网叶子时 MUST 由监听器返回 `stream` 形式，否则返回 `ws` 形式。这是既有 `GetForwardTask`（0xB5 重新下发）模式的延续，不改变「0xA1–0xB5 由 master 拼装」的语义。

父级后门收到 0xB6 后 MUST 校验内容、以 `link_id` 去重、先建立中继（`ws` 或 `stream`）再拨/听叶子传输，并只做字节 copy；MUST NOT 解析 `xt-lateral/v1` 帧、MUST NOT 持有 `link_key`。`stream` 形式下父级 MUST 用自身上行链路的 `OPEN(relay, link_id)` 作为中继通道并等待 `OPEN_OK`，MUST NOT 连接中继 WebSocket 或新建监听端口；`ws` 形式语义保持不变。收到 0xB7 MUST 关闭中继与叶子传输并幂等清理。结果 MUST NOT 含 `relay_key`。

未声明 `lateral_parent_v1` 的存量后门收到 0xB6/0xB7 MUST 回报「不支持该功能」并继续按心跳运行；master MUST 只向声明该能力的在线父级下发。

#### Scenario: 下发 ws 形式

- **WHEN** master 向声明 `lateral_parent_v1` 的父级下发 `xtl1|ws|…` 的 0xB6
- **THEN** `http_bind_worker` MUST 原样入队并送达
- **AND** 父级 MUST 先连中继、再拨/听叶子地址、再开始字节 copy

#### Scenario: 下发 stream 形式

- **WHEN** 父级本身是内网叶子且声明 `lateral_multi_hop_v1`，master 下发 `xtl1|stream|-|…` 的 0xB6
- **THEN** 父级 MUST 在自己上行链路上 `OPEN(relay, link_id)` 并等待 `OPEN_OK`
- **AND** MUST NOT 要求 `relay_key` 或建立新的监听端口

#### Scenario: 重复任务去重

- **WHEN** 同一 `link_id` 的中继已在父级运行，又收到一条 0xB6
- **THEN** 父级 MUST 回报「链路任务已在运行」
- **AND** MUST NOT 建立第二条中继

#### Scenario: 旧后门降级

- **WHEN** 未声明 `lateral_parent_v1` 的旧后门收到 0xB6 或 0xB7
- **THEN** 它 MUST 回报「不支持该功能」并继续心跳
- **AND** MUST NOT 关闭进程或中断已有任务

### Requirement: 横向能力标识与下发门控

后门 MUST 在上报的 `caps` 中使用以下横向能力标识：

| 标识 | 含义 |
|---|---|
| `lateral_parent_v1` | 能执行 0xB6/0xB7 中继（含 `ws` 载体） |
| `lateral_leaf_v1` | 能作为内网叶子运行（链路客户端） |
| `lateral_smb_v1` | 支持 SMB 命名管道 `bind` |
| `lateral_smb_reverse_v1` | 支持 SMB `reverse`（可选） |
| `lateral_tcp_v1` | 支持 TCP `bind`/`reverse` |
| `lateral_relay_v1` | 支持 `OPEN(connect)` 数据面中转 |
| `lateral_multi_hop_v1` | 支持 `OPEN(relay)` 与作为下层父级 |

master MUST 只向同时在线且 `caps` 含 `lateral_parent_v1` 与对应传输标识的主机下发 0xB6；MUST 只对声明 `lateral_leaf_v1` 的载荷创建链路。未上报 `caps` 的旧后门 MUST 视为不具备全部横向能力。节点 MUST 把 `caps` 落库并经 `GetHostInfo` 透出；旧 worker 未上报时 master MUST NOT 据此下发 0xB6。

#### Scenario: 能力齐全才可作父级

- **WHEN** 主机在线且 `caps` 同时含 `lateral_parent_v1` 与 `lateral_smb_v1`
- **THEN** master MUST 允许对其创建 SMB 父级链路
- **AND** MUST 在创建前校验目标平台为 Windows

#### Scenario: 缺少传输能力

- **WHEN** 父级只声明 `lateral_parent_v1` 而没有 `lateral_smb_v1`
- **THEN** master MUST 拒绝 `transport=smb` 的创建请求
- **AND** MUST 允许其声明支持的 TCP 传输（若能力齐全）

#### Scenario: 旧后门无 caps

- **WHEN** 未上报 `caps` 的旧后门在线
- **THEN** master MUST NOT 向其下发 0xB6/0xB7
- **AND** MUST 在创建入口给出「需重新编译部署」原因

### Requirement: 横向链路不改变控制面与数据面路由形状

横向链路 MUST NOT 改变控制面 6 条路由的条数、下标语义或数据面 7 条路由的条数、下标语义。本要求所说的「控制面路由」指后门编译配置里的 `API[6]` 数组；监听器节点自身的运维/中继 HTTP 端点不属于后门控制面路由，MUST NOT 写入 `API[]`。链路中继端点 MUST 是监听器节点控制面 HTTP(S) 服务上的独立随机路径，MUST NOT 占用 `API[]` 的任何下标，MUST NOT 复用 `API[4]` 预留槽位，MUST NOT 出现在后门编译配置的 `API[6]`/`RAPI[7]` 数组中。叶子载荷 MUST 继续使用与直连载荷相同的 `API[6]` 与 `RAPI[7]`；控制面请求 MUST 继续走 `API[0..5]`，数据面继续走 `RAPI[0..6]`。

`0xA1`–`0xB5` 的内容格式、任务结果 `(host_id, token)` 匹配、路由前缀与路由条数校验 MUST 保持不变；新增 `0xB6`/`0xB7` MUST NOT 改变既有任务类型的任何语义。

#### Scenario: 叶子载荷路由不变

- **WHEN** 监听器节点编译一份横向叶子载荷
- **THEN** 产物配置中的 `API` MUST 仍为 6 项、`RAPI` MUST 仍为 7 项
- **AND** 下标含义 MUST 与直连载荷一致

#### Scenario: 中继端点不占下标

- **WHEN** 监听器节点挂载横向中继端点
- **THEN** 该端点 MUST 使用独立随机路径
- **AND** `API[4]` MUST 仍为未挂载的预留槽位
- **AND** 控制面路由条数 MUST 仍为 6

#### Scenario: 既有任务不受影响

- **WHEN** master 在支持横向链路的节点上下发 0xA1/0xA5/0xB3/0xB5
- **THEN** 内容格式与结果匹配 MUST 与升级前一致
- **AND** MUST NOT 因横向能力改变任务类型码或队列顺序

### Requirement: 横向投递任务 0xB8

`0xB8`（`LATERAL_EXEC`）由 master 在横向投递编排时下发，内容 MUST 为：

```
xtle1|<technique>|<target_host>|<cred>|<dp_addr>|<pull_route>|<pull_credential>|<filename>|<sha256>|<remote_name>|<cleanup>|<link_id>|<extra>
```

字段约束：`technique` MUST 为 `psexec`/`ssh`；`cred` MUST 为 `pw:<b64(user)>:<b64(pass)>` 或 `token:`（base64 规避 `|` 冲突）；`cleanup` MUST 为 `full`/`service`/`none`；`extra` 承载技术专属参数（ssh 端口缺省 22）。`http_bind_worker` MUST 只排队与送达，内容由 master 拼装。父级 MUST 经 RAPI[3] 分段拉取并校验 `sha256`（载荷上限 128 MiB）、以 `link_id` 去重并发投递、执行总时长上限 300 秒；结果 MUST NOT 回显 `cred`、`pull_credential` 或任务原文。未声明对应技术能力的存量后门收到 0xB8 MUST 回报「不支持该功能」并继续心跳；master MUST 只向声明对应能力的在线父级下发。

#### Scenario: 拉取校验失败

- **WHEN** 父端拉取的字节 sha256 与任务第 9 段不符
- **THEN** 任务 MUST 回报校验失败且 MUST NOT 在目标侧写入任何文件
- **AND** 链路保持 pending

#### Scenario: 非法字段拒绝

- **WHEN** 0xB8 内容的 `technique`、`cleanup` 或 `cred` 形态不合法，或 `target_host` 含 `|` 与空白
- **THEN** 父级 MUST 回报参数错误且 MUST NOT 建立任何连接

#### Scenario: 远端名缺省生成

- **WHEN** `remote_name` 为空
- **THEN** 父端 MUST 以密码学随机生成目标侧文件/服务名并在结果中回报

#### Scenario: 并发去重

- **WHEN** 同一 `link_id` 的投递仍在执行，又收到一条 0xB8
- **THEN** 父级 MUST 回报「投递任务已在运行」且 MUST NOT 重复投递

#### Scenario: 凭据段脱敏

- **WHEN** 0xB8 任务被节点落库或 master 展示
- **THEN** 第 4 段（cred）与第 7 段（pull_credential）MUST 掩码为 `***`
- **AND** 其余段 MUST 原样保留（与 0xB6 的 relay_key 掩码同规）

#### Scenario: 旧后门降级

- **WHEN** 未声明技术能力标识的旧后门收到 0xB8
- **THEN** 它 MUST 回报「不支持该功能」并继续心跳
- **AND** MUST NOT 关闭进程或中断已有任务

### Requirement: 令牌任务 0xB9

`0xB9`（`TOKEN`）内容 MUST 为 `steal|<pid>` / `make|<b64(user)>|<b64(pass)>|<logontype>` / `revert` / `status` 四种子动作之一；语义、线程亲和与门控见 `token-operations` 能力。`http_bind_worker` MUST 只排队与送达；`make` 口令段与 0xB8 凭据段共用同一张脱敏规则表。

#### Scenario: 子动作分发

- **WHEN** 后门收到内容为 `status` 的 0xB9
- **THEN** 任务结果 MUST 回报当前有效身份（用户名/来源）
- **AND** MUST NOT 含任何句柄或秘密

### Requirement: 横向投递与令牌能力标识

后门 MUST 在 `caps` 中新增以下标识，master 按标识 fail-closed 门控：

| 标识 | 含义 |
|---|---|
| `lateral_exec_psexec_v1` | 能执行 0xB8 的 psexec 技术（Windows 树声明） |
| `lateral_exec_ssh_v1` | 能执行 0xB8 的 ssh 技术（Linux 树声明） |
| `token_ops_v1` | 能执行 0xB9 令牌操纵（Windows 树声明） |

控制面 6 条路由、数据面 7 条路由、`0xA1`–`0xB7` 内容格式与 `(host_id, token)` 结果匹配 MUST NOT 因 0xB8/0xB9 改变。

#### Scenario: caps 门控

- **WHEN** master 向 `caps` 不含 `lateral_exec_ssh_v1` 的主机下发 ssh 技术的 0xB8
- **THEN** 下发前校验 MUST 拒绝（fail-closed）
- **AND** 提示需重新编译部署后门

### Requirement: 握手拒绝必须留下可读诊断

控制面 MUST 在握手被拒时记录一条诊断并写一条节点系统日志：记录至少包含时间、原因码、
来源 IP 与主机标识前缀；时间戳越界时 MUST 额外记录偏差秒数。系统日志 MUST 包含可读
说明（例如「目标机比监听器慢 N 秒，请先校正目标机时间」）。

原因码 MUST 保持稳定英文 token（`stale handshake` / `replayed handshake` /
`bad payload proof` / `payload proof required` / `payload binding conflict` 等）。
诊断记录 MUST NOT 包含握手材料、会话密钥、载荷证明或任何密文。

记录 MUST 发生在拒绝路径上、回写错误响应之前；拒绝判定本身的顺序与语义
（时间戳窗口、nonce 防重放、载荷证明、绑定策略）MUST NOT 改变。

#### Scenario: 目标机时钟偏移

- **WHEN** 目标机时间比监听器慢 601 秒（窗口 ±300 秒）并发起握手
- **THEN** 握手 MUST 被拒绝
- **AND** 节点系统日志 MUST 出现 `stale handshake` 与偏差秒数
- **AND** 日志 MUST 带来源 IP 与主机标识前缀

#### Scenario: 时钟恢复后不再新增

- **WHEN** 目标机时间被校正并重新握手成功
- **THEN** 该主机 MUST 正常上线
- **AND** 后续握手 MUST NOT 因历史记录被拒

### Requirement: 探活详情上报最近被拒握手

控制面 MUST 在内存中保留最近 20 条拒绝记录（固定容量、环形覆盖，不得随请求数增长），
并在 `GetStatus` 的 `detail_json` 中以 `handshake_rejects` 上报其中最近 10 条（新的在前）。
无拒绝记录时 MUST NOT 出现该字段。

字段 MUST 为 `time` / `reason` / `ip` / `beacon`（前 12 位）/ `skew_seconds`
（仅时间戳越界）/ `detail`（可读说明）。该字段是既有 `detail_json` 的 additive 扩展，
MUST NOT 改变 `meta_json`、`capability_json` 或任何 RPC 方法集。

#### Scenario: 探活看到拒绝原因

- **WHEN** 目标机因时钟偏移被拒后，操作员对节点探活
- **THEN** `detail_json.handshake_rejects` MUST 出现 `reason="stale handshake"`
- **AND** 记录 MUST 带 `skew_seconds≈601`、来源 IP 与主机标识前缀
- **AND** `system` 字段 MUST 与既有格式一致

#### Scenario: 无拒绝时的探活详情

- **WHEN** 节点启动后没有任何握手被拒
- **THEN** `detail_json` MUST NOT 包含 `handshake_rejects` 字段

#### Scenario: 记录容量有界

- **WHEN** 连续发生 25 次拒绝
- **THEN** 内存中 MUST 只保留最近 20 条
- **AND** 上报给 master 的 MUST 是其中最近的 10 条且新的在前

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
