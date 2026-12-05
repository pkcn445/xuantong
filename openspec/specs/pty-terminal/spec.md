# pty-terminal Specification

## Purpose

定义超级终端会话能力的端到端契约：pty_worker 作为独立终端节点如何铸发与配对会话凭证、浏览器与后门如何直连该节点完成字节流对接、master 如何跨节点编排（归属监听器节点下发任务 + 终端节点建会话），以及会话的生命周期与安全边界。

## Requirements

### Requirement: 终端会话由 pty 节点预建并返回双端凭证

master 经 PtyWorkerService 请求建立终端会话时，pty_worker MUST 在内存中预建会话并返回：会话标识、终端端点对外地址、后门侧 32 位十六进制连接密钥（解码后 16 字节）、操作员侧连接凭证。两条凭证 MUST 绑定同一会话、互不相同，且都受短 TTL 约束；浏览器与后门无论谁先连接 MUST 都能完成配对，不因连接顺序失败。会话建立 MUST 落审计日志。

#### Scenario: 会话预建后双端任一先连均可配对

- **WHEN** master 请求建立会话后，后门先于浏览器连接终端端点
- **THEN** pty_worker MUST 接受该连接并等待浏览器侧接入完成对接
- **AND** 浏览器先连时同理，后门后到仍能完成对接

#### Scenario: 未配对会话超时回收

- **WHEN** 某会话建立后超过 TTL 仍无任何一端连接
- **THEN** pty_worker MUST 回收该会话，其后凭该会话凭证的连接 MUST 被拒绝

### Requirement: 后门侧连接密钥按会话铸发且一次性消费

后门连接终端端点所用密钥 MUST 由 pty_worker 在会话建立时随机生成，仅对该会话有效、配对成功即失效；密钥 MUST NOT 为空且 MUST NOT 与其它会话重复。密钥 MUST 为 32 个十六进制字符（解码后 16 字节），MUST NOT 存在共享密钥模式，MUST NOT 取自任何部署级共享秘密。pty_worker 的节点接入密钥（access_key）MUST NOT 出现在任何下发给被控端的内容中。凭证缺失、错误或已失效的连接 MUST 被拒绝，且 MUST NOT 在响应中泄露会话存在性以外的信息。

#### Scenario: 密钥错误被拒绝

- **WHEN** 后门以错误的会话密钥连接终端端点
- **THEN** pty_worker MUST 拒绝该连接
- **AND** 既有会话与节点接入密钥不受任何影响

#### Scenario: 同一密钥不可复用

- **WHEN** 某会话已配对成功后，再次以该会话的后门侧密钥发起连接
- **THEN** pty_worker MUST 拒绝第二次连接

#### Scenario: 会话密钥长度承载加密模式

- **WHEN** pty_worker 建立会话并铸发后门侧密钥
- **THEN** 返回的后门侧密钥 MUST 为 32 个十六进制字符
- **AND** MUST NOT 为 16 个字符的部署级共享密钥

### Requirement: 终端字节流不经 master 中转

浏览器与后门 MUST 各自直连 pty_worker 的终端 WebSocket 端点完成收发，pty_worker 把两条连接按会话标识对接为双向管道；master MUST NOT 出现在终端字节流路径上。后门侧 WebSocket 帧 MUST 以 AES 加密，密钥 MUST 为该会话由 pty_worker 铸发的会话密钥，两侧 MUST 就同一会话选定同一把密钥，pty_worker 负责解密与再加密；后门侧帧的密文格式 MUST 遵循数据面密文的版本化与能力通告规则（见 `data-plane-cipher` 能力），MUST 支持带版本标记且每帧随机 IV 的密文形式，且 MUST 仍可解密不带版本标记的旧格式密文；浏览器侧输入为明文文本帧，输出为明文**二进制帧**（终端输出可能是任意字节，按文本帧下发会触发浏览器 UTF-8 校验并断开连接）。

后门侧帧的密文格式能力声明 MUST 遵循 `data-plane-cipher` 的受保护通道规则：pty_worker MUST NOT 仅凭客户端可控的明文请求头决定回帧格式。

#### Scenario: 终端交互直达

- **WHEN** 操作员在浏览器终端面板输入命令
- **THEN** 输入经 pty_worker 加密转发给后门，后门执行 shell 产生输出
- **AND** 输出经 pty_worker 解密回传浏览器呈现，全程不经过 master

#### Scenario: 存量后门接入新版终端节点

- **WHEN** 旧版后门（不声明密文格式能力）连接新版 pty_worker 的终端端点
- **THEN** pty_worker MUST 以旧格式密文回帧
- **AND** 终端交互 MUST 与引入版本标记之前一致

#### Scenario: 会话密钥模式下两侧选同一把密钥

- **WHEN** 会话建立且后门接入
- **THEN** pty_worker MUST 用该会话铸发的会话密钥解密后门帧
- **AND** 后门 MUST 用同一把密钥加密上行帧

### Requirement: 终端窗口尺寸与浏览器面板同步

浏览器终端面板的行列数发生变化时，pty_worker MUST 把最新尺寸同步给支持该能力的后门 PTY，使全屏程序（vim/top 等）按实际窗口渲染；不支持的后门 MUST NOT 收到该控制，且 MUST NOT 因此产生终端输入。

- 浏览器 → pty_worker：二进制帧 `{"t":"resize","c":<cols>,"r":<rows>}`（文本帧仍专用于键盘输入）。
- pty_worker → 后门：WebSocket Ping 载荷 `vbpty1:resize:<cols>:<rows>`；后门收到后调整 PTY 行列数并原样回 Pong。
- 后门接入后 MUST 以 Ping 载荷 `vbpty1:hello:resize` 声明能力；pty_worker MUST 在声明前缓存浏览器尺寸、声明后补发。
- 旧版对端 MUST 保持可用：控制帧走 Ping 控制帧，标准实现会自动回 Pong 且不会把它当终端数据；未声明能力的后门不接收 resize 控制。

#### Scenario: 浏览器窗口变化同步到被控端

- **WHEN** 操作员调整浏览器窗口使 xterm 行列数从 80×24 变为 120×40
- **THEN** 被控端 PTY 的行列数变为 120×40，`stty size` 返回 `40 120`

#### Scenario: 旧后门不受影响

- **WHEN** 与会话配对的后门未声明 resize 能力
- **THEN** pty_worker 不下发 resize 控制帧
- **AND** 终端输入输出保持原样

### Requirement: master 跨节点编排终端会话

操作员请求某主机的超级终端时 MUST 提供（或由前端代选）一个目标 pty 节点；master MUST 先校验操作员会话，再按需拨号该 pty 节点建立会话，然后经主机归属的 http 监听器节点下发 0xB3 任务（内容为 `终端节点ws地址|会话密钥|可执行路径`），最后把终端端点地址与操作员凭证返回给浏览器。master MUST 校验目标主机具备终端面会话密钥能力且目标 pty 节点支持会话密钥模式，任一不满足时 MUST 返回可读错误并 MUST NOT 下发 0xB3；master MUST NOT 回落共享密钥模式。可执行路径缺省时 master MUST 按主机平台填充默认值。目标 pty 节点不可达、主机不在线或归属解析失败时，master MUST 返回可读错误且 MUST NOT 下发 0xB3。

#### Scenario: 正常建立终端会话

- **WHEN** 操作员对在线主机选择可用 pty 节点发起超级终端
- **THEN** master 在该 pty 节点建立会话、经归属监听器节点下发 0xB3，并把操作员凭证与终端地址返回浏览器
- **AND** 后门下次心跳取到任务后直连终端节点完成配对

#### Scenario: 无可用 pty 节点时拒绝

- **WHEN** 台账中不存在在线的 pty 节点而操作员发起超级终端
- **THEN** master 返回可读错误提示，不下发 0xB3 任务
- **AND** 浏览器不建立任何 WebSocket 连接

#### Scenario: 主机离线时拒绝

- **WHEN** 操作员对离线主机发起超级终端
- **THEN** master 返回可读错误提示，不向 pty 节点建立会话也不下发任务

#### Scenario: 按能力选择会话密钥模式

- **WHEN** 目标主机不具备终端面会话密钥能力，或目标 pty 节点未声明支持会话密钥模式
- **THEN** master 返回可读错误，指明需重新编译并部署载荷或升级节点
- **AND** MUST NOT 建立会话或下发 0xB3
- **AND** MUST NOT 回落共享密钥模式

### Requirement: 会话结束的另一端得到关闭

会话任一端断开（浏览器关闭页面、后门 shell 退出、连接异常）或 master 主动关闭时，pty_worker MUST 结束该会话并让另一端连接收到关闭信号；会话结束 MUST 落审计日志。会话结束后两侧凭证 MUST 一并失效。

#### Scenario: 浏览器关闭后后门侧同步退出

- **WHEN** 操作员关闭浏览器终端面板
- **THEN** 浏览器侧连接断开，pty_worker 结束会话
- **AND** 后门侧连接收到关闭信号，后门终止本地 shell 并按心跳节奏继续运行

#### Scenario: master 主动关闭会话

- **WHEN** master 调用关闭会话接口
- **THEN** pty_worker MUST 结束会话，两条已建立的连接都被关闭，凭证失效

### Requirement: 终端端点隐藏于随机路由

pty_worker 的终端 WebSocket 端点 MUST 挂载于 `/<路由前缀>/<随机标识>` 形状的随机路由下，路由在首次启动时生成并持久化、重启复用；未匹配路由 MUST 返回伪装拦截页。终端端点 MUST NOT 暴露目录列表或任何路由结构信息。

#### Scenario: 访问终端节点上不存在的路径

- **WHEN** 客户端访问 pty_worker 终端数据面上未注册的路径
- **THEN** 服务返回伪装的安全狗拦截页，不暴露终端端点的存在

#### Scenario: 重启后路由不变

- **WHEN** pty_worker 重启
- **THEN** 终端端点复用既有随机路由，已下发给被控端的会话地址在路由层面不受影响

### Requirement: 终端会话的数据面密钥只有会话密钥一种模式

终端会话的加密密钥 MUST 唯一由 pty_worker 按会话铸发：32 个十六进制字符（解码后 16 字节），仅对该会话有效。MUST NOT 存在共享密钥模式，MUST NOT 接受 16 个字符的部署级通讯密钥，MUST NOT 按密钥长度切换加密模式。后门收到 0xB3 时的第 2 段 MUST 恰为 32 个十六进制字符，其它长度 MUST 视为参数错误并以可读原因结束会话、MUST NOT 用任何部署级密钥试解。pty_worker MUST 用该会话铸发的会话密钥解密后门帧，两侧在同一会话上 MUST 使用同一把密钥。

#### Scenario: 后门按会话密钥连接

- **WHEN** 后门收到 0xB3 且第 2 段为 32 个十六进制字符
- **THEN** 后门 MUST 解码该值并用它加密终端帧
- **AND** pty_worker MUST 用同一把会话密钥解密

#### Scenario: 密钥长度非法时显式失败

- **WHEN** 0xB3 第 2 段不是 32 个十六进制字符
- **THEN** 该会话 MUST 以可读的参数错误结束
- **AND** MUST NOT 把解密失败的字节当作终端输入投递给被控端

### Requirement: 终端帧的解密失败与合法空明文严格区分

pty_worker 与后端 MUST 区分「解密失败」与「解密成功但明文为空串」两种情形。MUST NOT 用「解出的明文为空串」这一条件同时表达两者。

判定 MUST 使用带成功标志的解密接口：解密失败时返回失败标志，MUST NOT 把失败当作空明文处理。MUST NOT 因为明文合法为空串而结束终端会话——合法空明文 MUST NOT 触发杀进程、关连接或会话终止。

浏览器侧输入为空文本帧时，pty_worker MUST NOT 把它转发给后端：空明文经加密后是一段合法密文，后端无法据密文区分「空输入」与「解密失败」，转发它会让后端误判并终止整条会话。

后端侧 MUST NOT 因为收到合法空明文而终止会话进程。解密失败时后端终止会话的既有行为 MUST 保留。

pty_worker MUST NOT 在浏览器输入通道上用魔术字符串（如 `exit`）拦截终端输入：浏览器输入的文本帧 MUST 一律作为终端输入转发给后端。

#### Scenario: 合法空明文不终止会话

- **WHEN** 后端发来一段解密成功但明文为空串的帧
- **THEN** pty_worker 把它当作空输出处理，MUST NOT 结束会话
- **AND** 会话继续可用

#### Scenario: 解密失败终止会话

- **WHEN** 后端发来一段无法用会话密钥解密的帧
- **THEN** pty_worker 以可读原因结束会话，MUST NOT 把字节当作终端输入投递

#### Scenario: 浏览器空输入不打断会话

- **WHEN** 浏览器向终端端点发送一个空文本帧
- **THEN** pty_worker 不把它转发给后端，会话不被终止
- **AND** 浏览器随后发送的正常输入照常到达被控端

#### Scenario: 终端输入不被魔术字符串劫持

- **WHEN** 操作员在终端里输入或粘贴文本 `exit`
- **THEN** 该文本作为普通终端输入转发给被控端
- **AND** pty_worker MUST NOT 因该文本结束会话
