# Spec Delta

## MODIFIED Requirements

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
