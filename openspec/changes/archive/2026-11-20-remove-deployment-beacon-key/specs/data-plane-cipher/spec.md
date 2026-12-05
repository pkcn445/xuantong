# Spec Delta

## MODIFIED Requirements

### Requirement: 文件面凭据握手为破坏性切换且不保留双栈

旧版后门与新版文件节点之间 MUST NOT 继续互通：旧版后门无法完成凭据握手，新版文件节点 MUST 拒绝其数据面请求并给出可读原因而非回落共享密钥；新版后门对旧版文件节点同样 MUST NOT 回落。master MUST 在编排文件上下传、插件加载与进程注入任务前校验后端能力与目标文件节点能力，不匹配时 MUST 明确报错，MUST NOT 发起必然失败的调用。终端面与代理面 MUST 同样采用破坏性切换且不保留双栈：终端面的会话密钥 MUST 由 pty_worker 按会话铸发、代理面的帧密钥 MUST 由代理节点按 stream 铸发，两者 MUST NOT 回落部署级共享密钥；master MUST 在编排终端会话与端口转发前校验后端与节点能力，不匹配时 MUST 明确报错。

#### Scenario: 旧后门对新文件节点被拒

- **WHEN** 旧版后门向新版文件节点发起数据面连接
- **THEN** 文件节点拒绝该连接并给出可读原因
- **AND** MUST NOT 改用共享密钥继续处理

#### Scenario: master 能力校验拦截

- **WHEN** master 为不具备凭据握手能力的主机编排文件类任务
- **THEN** master 返回可读错误，指明后门或文件节点版本不支持
- **AND** MUST NOT 下发必然失败的任务

#### Scenario: 旧后门申请终端会话被拦截

- **WHEN** master 为不具备终端面会话密钥能力的主机编排超级终端
- **THEN** master 返回可读错误，指明需重新编译并部署载荷
- **AND** MUST NOT 回落共享密钥模式建立会话

#### Scenario: 旧后门创建端口转发被拦截

- **WHEN** master 为不具备代理面 per-stream 密钥能力的主机编排端口转发
- **THEN** master 返回可读错误，指明需重新编译并部署载荷
- **AND** MUST NOT 下发必然失败的转发任务
