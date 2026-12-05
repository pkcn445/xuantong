# Spec Delta

## Purpose

定义超级终端会话能力的端到端契约：pty_worker 作为独立终端节点如何铸发与配对会话凭证、浏览器与后门如何直连该节点完成字节流对接、master 如何跨节点编排（归属监听器节点下发任务 + 终端节点建会话），以及会话的生命周期与安全边界。

## ADDED Requirements

### Requirement: 终端会话由 pty 节点预建并返回双端凭证

master 经 PtyWorkerService 请求建立终端会话时，pty_worker MUST 在内存中预建会话并返回：会话标识、终端端点对外地址、后门侧 16 位连接密钥、操作员侧连接凭证。两条凭证 MUST 绑定同一会话、互不相同，且都受短 TTL 约束；浏览器与后门无论谁先连接 MUST 都能完成配对，不因连接顺序失败。会话建立 MUST 落审计日志。

#### Scenario: 会话预建后双端任一先连均可配对

- **WHEN** master 请求建立会话后，后门先于浏览器连接终端端点
- **THEN** pty_worker MUST 接受该连接并等待浏览器侧接入完成对接
- **AND** 浏览器先连时同理，后门后到仍能完成对接

#### Scenario: 未配对会话超时回收

- **WHEN** 某会话建立后超过 TTL 仍无任何一端连接
- **THEN** pty_worker MUST 回收该会话，其后凭该会话凭证的连接 MUST 被拒绝

### Requirement: 后门侧连接密钥按会话铸发且一次性消费

后门连接终端端点所用 16 位密钥 MUST 由 pty_worker 在会话建立时随机生成，仅对该会话有效、配对成功即失效；pty_worker 的节点接入密钥（access_key）MUST NOT 出现在任何下发给被控端的内容中。凭证缺失、错误或已失效的连接 MUST 被拒绝，且 MUST NOT 在响应中泄露会话存在性以外的信息。

#### Scenario: 密钥错误被拒绝

- **WHEN** 后门以错误的 16 位密钥连接终端端点
- **THEN** pty_worker MUST 拒绝该连接
- **AND** 既有会话与节点接入密钥不受任何影响

#### Scenario: 同一密钥不可复用

- **WHEN** 某会话已配对成功后，再次以该会话的后门侧密钥发起连接
- **THEN** pty_worker MUST 拒绝第二次连接

### Requirement: 终端字节流不经 master 中转

浏览器与后门 MUST 各自直连 pty_worker 的终端 WebSocket 端点完成收发，pty_worker 把两条连接按会话标识对接为双向管道；master MUST NOT 出现在终端字节流路径上。后门侧 WebSocket 帧 MUST 以部署级通讯密钥 AES 加密，pty_worker 负责解密与再加密；浏览器侧输入为明文文本帧，输出为明文**二进制帧**（终端输出可能是任意字节，按文本帧下发会触发浏览器 UTF-8 校验并断开连接）。

#### Scenario: 终端交互直达

- **WHEN** 操作员在浏览器终端面板输入命令
- **THEN** 输入经 pty_worker 加密转发给后门，后门执行 shell 产生输出
- **AND** 输出经 pty_worker 解密回传浏览器呈现，全程不经过 master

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

操作员请求某主机的超级终端时 MUST 提供（或由前端代选）一个目标 pty 节点；master MUST 先校验操作员会话，再按需拨号该 pty 节点建立会话，然后经主机归属的 http 监听器节点下发 0xB3 任务（内容为 `终端节点ws地址|16位会话密钥|可执行路径`），最后把终端端点地址与操作员凭证返回给浏览器。可执行路径缺省时 master MUST 按主机平台填充默认值。目标 pty 节点不可达、主机不在线或归属解析失败时，master MUST 返回可读错误且 MUST NOT 下发 0xB3。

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
