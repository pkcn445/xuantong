# Spec Delta

## MODIFIED Requirements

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
