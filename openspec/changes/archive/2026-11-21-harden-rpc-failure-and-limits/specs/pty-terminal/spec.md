# Spec Delta

## ADDED Requirements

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
