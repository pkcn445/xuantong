# Spec Delta

## MODIFIED Requirements

### Requirement: 后门侧连接密钥按会话铸发且一次性消费

后门连接终端端点所用密钥 MUST 由 pty_worker 在会话建立时随机生成，仅对该会话有效、配对成功即失效；密钥 MUST NOT 为空且 MUST NOT 与其它会话重复。密钥的编码形式 MUST 承载本会话的数据面加密模式：会话密钥模式下 MUST 为 32 个十六进制字符（解码后 16 字节），存量共享密钥模式下 MUST 为 16 个字符。pty_worker 的节点接入密钥（access_key）MUST NOT 出现在任何下发给被控端的内容中。凭证缺失、错误或已失效的连接 MUST 被拒绝，且 MUST NOT 在响应中泄露会话存在性以外的信息。

#### Scenario: 密钥错误被拒绝

- **WHEN** 后门以错误的会话密钥连接终端端点
- **THEN** pty_worker MUST 拒绝该连接
- **AND** 既有会话与节点接入密钥不受任何影响

#### Scenario: 同一密钥不可复用

- **WHEN** 某会话已配对成功后，再次以该会话的后门侧密钥发起连接
- **THEN** pty_worker MUST 拒绝第二次连接

#### Scenario: 会话密钥长度承载加密模式

- **WHEN** pty_worker 按会话密钥模式铸发密钥
- **THEN** 返回的后门侧密钥 MUST 为 32 个十六进制字符
- **AND** 按存量共享密钥模式铸发时 MUST 为 16 个字符

### Requirement: 终端字节流不经 master 中转

浏览器与后门 MUST 各自直连 pty_worker 的终端 WebSocket 端点完成收发，pty_worker 把两条连接按会话标识对接为双向管道；master MUST NOT 出现在终端字节流路径上。后门侧 WebSocket 帧 MUST 以 AES 加密，密钥 MUST 为该会话铸发的会话密钥（会话密钥模式）或部署级通讯密钥（存量共享密钥模式），两侧 MUST 就同一会话选定同一把密钥，pty_worker 负责解密与再加密；后门侧帧的密文格式 MUST 遵循数据面密文的版本化与能力通告规则（见 `data-plane-cipher` 能力），MUST 支持带版本标记且每帧随机 IV 的密文形式，且 MUST 仍可解密不带版本标记的旧格式密文；浏览器侧输入为明文文本帧，输出为明文**二进制帧**（终端输出可能是任意字节，按文本帧下发会触发浏览器 UTF-8 校验并断开连接）。

#### Scenario: 终端交互直达

- **WHEN** 操作员在浏览器终端面板输入命令
- **THEN** 输入经 pty_worker 加密转发给后门，后门执行 shell 产生输出
- **AND** 输出经 pty_worker 解密回传浏览器呈现，全程不经过 master

#### Scenario: 存量后门接入新版终端节点

- **WHEN** 旧版后门（不声明密文格式能力）连接新版 pty_worker 的终端端点
- **THEN** pty_worker MUST 以旧格式密文回帧
- **AND** 终端交互 MUST 与引入版本标记之前一致

#### Scenario: 会话密钥模式下两侧选同一把密钥

- **WHEN** 会话以会话密钥模式建立且后门接入
- **THEN** pty_worker MUST 用该会话的会话密钥解密后门帧
- **AND** 后门 MUST 用同一把密钥加密上行帧

### Requirement: master 跨节点编排终端会话

操作员请求某主机的超级终端时 MUST 提供（或由前端代选）一个目标 pty 节点；master MUST 先校验操作员会话，再按需拨号该 pty 节点建立会话，然后经主机归属的 http 监听器节点下发 0xB3 任务（内容为 `终端节点ws地址|会话密钥|可执行路径`），最后把终端端点地址与操作员凭证返回给浏览器。master MUST 按目标主机是否具备数据面会话密钥能力与目标 pty 节点是否支持会话密钥模式，决定本次会话采用会话密钥模式还是存量共享密钥模式，并在建立会话时把该模式告知 pty 节点。可执行路径缺省时 master MUST 按主机平台填充默认值。目标 pty 节点不可达、主机不在线或归属解析失败时，master MUST 返回可读错误且 MUST NOT 下发 0xB3。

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

- **WHEN** 目标主机具备数据面会话密钥能力且目标 pty 节点支持会话密钥模式
- **THEN** master MUST 以会话密钥模式建立会话
- **AND** 目标主机不具备该能力时 MUST 以存量共享密钥模式建立会话

## ADDED Requirements

### Requirement: 终端会话的数据面密钥模式不可错配

终端会话两侧 MUST 就加密模式达成一致，且 MUST NOT 通过试解猜测对端使用的密钥。会话密钥模式 MUST 由会话密钥的编码形式唯一确定：32 个十六进制字符即会话密钥模式，16 个字符即存量共享密钥模式。后门 MUST 按会话密钥的编码形式选定加密密钥，pty_worker MUST 按其铸发该会话时选定的模式解密，两者在同一会话上 MUST 得出相同结论。

#### Scenario: 后门按密钥编码形式选密钥

- **WHEN** 后门收到 0xB3 且第 2 段为 32 个十六进制字符
- **THEN** 后门 MUST 解码该值并用它加密终端帧
- **AND** 第 2 段为 16 个字符时 MUST 改用部署级通讯密钥加密

#### Scenario: 模式不一致时显式失败

- **WHEN** 后门选定的加密密钥与 pty_worker 选定的解密密钥不一致
- **THEN** 该会话 MUST 以可读的连接失败结束
- **AND** MUST NOT 把解密失败的字节当作终端输入投递给被控端
