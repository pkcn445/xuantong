# Spec Delta

## MODIFIED Requirements

### Requirement: nc 操作写入审计且敏感凭证不出现在日志

master MUST 为“打开 NC 终端”“修改 NC 主机备注”“下线 NC 主机”“删除 NC 主机记录”写入执行日志，记录 MUST 包含操作人、来源地址、nc 节点名、主机标识（可用反弹 IP:端口）与成功与否；只读的主机列表查询 MUST NOT 写入执行日志。

执行日志、系统日志与任何面向浏览器的响应 MUST NOT 包含操作员终端凭证、终端 WebSocket 地址或 nc 节点接入密钥。失败申请（例如主机被占用）MUST 记录失败原因，但 MUST NOT 记录凭证内容。

#### Scenario: 打开终端留痕

- **WHEN** 操作员成功为某 nc 主机建立终端会话
- **THEN** 执行日志新增一条 NC 终端动作记录，含节点名与反弹 IP:端口
- **AND** 日志中不出现操作员凭证或终端 WebSocket 地址

#### Scenario: 主机被占用时留痕

- **WHEN** 操作员申请终端但主机已被其他操作员占用
- **THEN** master 记录失败结果与占用原因
- **AND** 不记录任何凭证内容

#### Scenario: 只读列表不写日志

- **WHEN** 操作员刷新 NC 主机列表
- **THEN** 执行日志不新增记录
