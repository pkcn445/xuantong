# Spec Delta

## ADDED Requirements

### Requirement: MCP 提供主机后门指令执行与帮助工具

master MUST 提供 `host.command` 与 `host.command.help` 两个工具，并 MUST 保持既有 `host.cmd` 的 shell 语义不变：

- `host.cmd`：参数 `host_id`、`command`（shell 命令串），master MUST 在内部拼成 `shell <command>` 后调用 `/api/v1/c2/cmd`；返回任务标识的既有语义不变。
- `host.command`：参数 `host_id`、`command`（整行后门指令，如 `shell whoami`、`execute ...`、`help`、扩展指令），master MUST 把整行交给 `/api/v1/c2/cmd` 链路（经 `HostExec` 原样透传给监听器）；产生任务时返回 `task_id` 与 `task_type`，`help`/本地输出时返回 `output` 且不产生任务。
- `host.command.help`：参数 `host_id`，只读，master MUST 以 `help` 调用同一链路并返回指令列表文本；该工具 MUST NOT 产生任务、MUST NOT 走危险操作审批。

`host.command` 的风险档 MUST 为 `normal`、权限点 MUST 为 `host:op`；`host.command.help` 的风险档 MUST 为 `safe`、权限点 MUST 为 `host:view`。`host.command` 的按次危险判定 MUST 只作用于首词为 `shell` 或 `execute` 的指令载荷（余下部分交给既有危险命令模式），首词为 `help` 或监听器自定义指令时 MUST NOT 套用 shell 正则——自定义指令的语义只有监听器实现者知道，节点本身已是全权受信方。工具描述 MUST 明示这一点。

两个新工具 MUST 依赖监听器节点类型，并 MUST 只在至少一个监听器节点的有效能力清单声明对应操作 id（`host.command` / `host.command.help`）时出现在 `tools/list`；声明缺失时按既有能力清单规则隐藏并返回不支持错误。工具结果 MUST 只返回任务标识、任务类型、状态或 `help` 文本；MUST NOT 附带节点接入密钥、一次性凭据、文件面会话密钥等内部材料。`host.command` 的指令行按既有 `host.cmd` 口径记录。

#### Scenario: AI 执行 shell 指令

- **WHEN** AI 调用 `host.command` 传入 `shell whoami`
- **THEN** master MUST 把整行透传给监听器节点并返回 `task_id` 与 `task_type=0xA1`
- **AND** MUST NOT 在 master 侧把整行重新拼成另一条命令

#### Scenario: AI 获取指令帮助

- **WHEN** AI 调用 `host.command.help`
- **THEN** master MUST 返回监听器节点渲染的指令列表文本
- **AND** MUST NOT 产生任务、MUST NOT 创建审批记录

#### Scenario: 危险 shell 载荷被拦截

- **WHEN** AI 通过 `host.command` 传入 `shell rm -rf /`
- **THEN** 该次调用 MUST 命中既有危险命令模式并走危险操作审批
- **AND** 审批记录的参数 MUST 为完整指令行（脱敏后）

#### Scenario: 自定义指令不套 shell 正则

- **WHEN** AI 通过 `host.command` 传入监听器自定义指令 `forensics collect`
- **THEN** master MUST NOT 用 shell 危险模式判定该自定义指令
- **AND** 是否产生任务由监听器节点按自己的指令表决定

#### Scenario: 旧 MCP 客户端不受影响

- **WHEN** 既有 AI 客户端继续调用 `host.cmd` 并传入裸 shell 命令
- **THEN** 行为与变更前一致：master 拼 `shell` 前缀后下发，返回 `task_id`
