# Spec Delta

## MODIFIED Requirements

### Requirement: 转发数据使用按转发与 stream 派生的 AES 密钥加密

数据 WebSocket MUST 承载带版本标记的加密文本帧，帧内容为 hex 密文；MUST NOT 传输明文业务数据。加密密钥 MUST 由代理节点在控制帧中随 stream 一次性下发，仅对该 stream 有效，MUST NOT 取自任何部署级共享秘密，MUST NOT 与其它 stream 重复。代理节点 MUST 为每个 stream 独立生成该密钥并经控制帧下发给后端，后端 MUST 用它加解密该 stream 的双向数据帧。单帧明文上限 MUST 为 32 KiB，读取上限 MUST 为 1 MiB。解密失败、密文为空、不是合法块长度或认证校验不通过时 MUST 视为协议错误并关闭该 stream，MUST NOT 静默丢帧。

帧的密文格式 MUST 遵循 `data-plane-cipher` 能力的版本化与能力通告规则：接收端 MUST 能按版本标记自动判别格式；声明支持认证加密格式的一端 MUST NOT 回落到更弱的格式；存量后端未声明该能力时 MUST 仍能以旧格式与节点互通。

TCP 半关闭 MUST 通过数据 WS 上的明文哨兵 `vbfwd1:fin` 传播：一端读到 EOF 时发送 FIN，接收方对目标 `CloseWrite()` 并继续接收反向数据；两个方向都结束、任一端报错或 WS 关闭时才释放 stream。单方向 FIN 后 MUST 设置兜底超时，避免半开流永久占用。

#### Scenario: 明文不出现在数据通道

- **WHEN** 外部客户端通过转发发送业务字节
- **THEN** 代理节点与后门之间的数据 WS 帧为 hex 密文
- **AND** 只有持有该 stream 密钥的一方能解密

#### Scenario: 半关闭传播

- **WHEN** 外部客户端发送完请求后关闭写方向
- **THEN** 代理节点发送 `vbfwd1:fin`，后门对目标执行 CloseWrite
- **AND** 目标仍可通过反向通道返回响应，响应完整到达外部客户端后 stream 释放

#### Scenario: 畸形密文

- **WHEN** 数据 WS 收到非法 hex、非块长度整数倍、非法 padding 或认证校验不通过的帧
- **THEN** 节点关闭该 stream 与对应外部连接
- **AND** 不把空明文写入 TCP，不影响其他 stream

#### Scenario: 每个 stream 独立密钥

- **WHEN** 同一转发上先后接入两个外部客户端产生两个 stream
- **THEN** 代理节点 MUST 为两个 stream 分别下发不同的密钥
- **AND** 一个 stream 的密钥 MUST NOT 能解密另一个 stream 的数据帧

#### Scenario: 存量后端与节点互通

- **WHEN** 一个未声明认证加密格式能力的后端连接新版代理节点的转发隧道
- **THEN** 双方 MUST 以旧格式密文互通
- **AND** 转发功能 MUST NOT 因新格式的存在而失效
