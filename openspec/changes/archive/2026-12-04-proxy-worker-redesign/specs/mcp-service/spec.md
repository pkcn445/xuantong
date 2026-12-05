# Spec Delta

## ADDED Requirements

### Requirement: MCP 提供代理端口探测与 TOP 编排工具

MCP 注册表 MUST 新增代理端口探测与 TOP 编排工具，工具名、权限点与风险档 MUST 为：

| 工具名 | 权限点 | 风险档 | 依赖类型 | 语义 |
|---|---|---|---|---|
| `proxy.port.recommend` | `proxy:view` | safe | `proxy` | 经代理节点推荐空闲监听端口（`ProbePort(port=0)`） |
| `proxy.port.check` | `proxy:view` | safe | `proxy` | 校验指定端口可用性（`ProbePort(port>0)`） |
| `proxy.top.graph` | `proxy:view` | safe | `proxy` | 只读代理 TOP 图数据（与控制台 `top/graph` 同一执行口径） |
| `proxy.top.status` | `proxy:view` | safe | `proxy` | 查询编排任务状态与进度 |
| `proxy.top.plan.save` | `proxy:op` | normal | `proxy` | 保存编排草稿 |
| `proxy.top.run` | `proxy:danger` | normal | `proxy`、`http` | 执行编排任务，立即返回 `running` |
| `proxy.top.abort` | `proxy:danger` | normal | `proxy` | 终止运行中的编排任务并尽力回滚 |
| `proxy.top.restore` | `proxy:danger` | dangerous | `proxy` | 删除本次执行创建的资源并恢复执行前图 |

所需类型 MUST 在台账中至少存在一个节点，且该类型至少一个节点的有效能力清单声明了对应操作 id 时，工具才出现在 `tools/list`；否则整组隐藏（fail-closed）。master 内置 proxy 能力清单 MUST 声明上述操作 id。工具名 MUST 与控制台路由一一对应（`/c2/proxy/port/recommend` → `proxy.port.recommend`，其余同理）；实现期若调整工具名，MUST 在同一变更内同步本节、`docs/mcp-tools.md` 与工具目录快照，MUST NOT 只改代码。只读工具 MUST 直接执行、不创建审批记录；`proxy.top.restore` MUST 以 `dangerous` 档进入审批队列并返回 `approval_id`，批准后 MUST 按既有口径忠实重放，审批人 MUST 同时持有 `mcp:op` 与 `proxy:danger`。

工具参数 MUST 含代理节点参数（`proxy_node`，可空取最早添加的在线代理节点）、`worker`/`plan_id`/`port` 等必要字段；`proxy.top.plan.save` MUST 接收 `worker`、`name` 与 `graph`（`nodes`/`edges`），`graph` 作为自由结构提示并按控制台同口径校验。工具结果 MUST NOT 含转发 key、控制 WS 地址、外部客户端凭据、互联通道口令或任何会话密钥；执行/失败原因 MUST 为可读文案。调用 MUST 按既有口径写 `mcp_tool_call` 审计与调用统计，危险档被拦截时记「被拦截」。

#### Scenario: 推荐端口工具

- **WHEN** AI 调用 `proxy.port.recommend` 并指定代理节点
- **THEN** master 调用该节点 `ProbePort(0)`，工具结果返回推荐端口与端口区间
- **AND** 不创建转发、不写审批记录，结果不含凭据

#### Scenario: 端口不可用

- **WHEN** AI 调用 `proxy.port.check` 检查一个被占用或越界的端口
- **THEN** 工具结果返回 `available=false` 与可读原因
- **AND** MUST NOT 占用端口或改变转发状态

#### Scenario: 查询 TOP 图与状态

- **WHEN** AI 调用 `proxy.top.graph` 或 `proxy.top.status`
- **THEN** 返回与控制台同口径的图数据或执行进度
- **AND** 结果不含任何 key、WS 地址或口令

#### Scenario: 恢复走审批

- **WHEN** AI 调用 `proxy.top.restore`
- **THEN** master MUST 创建 `pending` 审批记录并返回 `approval_id`，MUST NOT 立即删除资源
- **AND** 批准后按完整参数重放，拒绝或超时则资源保持不变

#### Scenario: 无代理节点时整组隐藏

- **WHEN** 台账中没有任何代理节点
- **THEN** 上述工具 MUST 不出现在 `tools/list`
- **AND** 直接调用 MUST 返回节点不可用错误

### Requirement: MCP 提供互联通道工具与转发创建的模式参数

MCP 注册表 MUST 新增互联通道工具：`proxy.link.list`（`proxy:view`，safe）、`proxy.link.create`（`proxy:danger`，normal）、`proxy.link.remove`（`proxy:danger`，dangerous）。`proxy.link.create` 参数 MUST 为下游代理节点、上游代理节点、名称与备注，上游 SOCKS5 出口转发、端口推荐与凭据流转 MUST 全部由 master 编排；工具结果 MUST 只含链路元数据（id、name、`peer_addr`、`peer_forward_id`、状态），MUST NOT 含 `password`、`client_key` 或上游转发 key。`proxy.link.remove` MUST 进入审批队列并返回 `approval_id`，批准后由 master 先删除下游链路再删除上游转发；上游转发删除失败时错误 MUST 给出遗留 `forward_id`。`proxy.link.list` MUST 返回元数据与状态，MUST NOT 回显口令。

既有 `proxy.forward.create` 工具 MUST 保持 `normal` 风险档与既有参数，并 MUST 新增 additive 参数：`mode`（`port`/`socks5`，缺省 `port`）、`exit_mode`（`beacon`/`worker`/`upstream`，缺省 `beacon`）、`upstream_link_id`（`exit_mode=upstream` 时必填）、`relay_transport`（`direct`/`lateral`，缺省 `direct`）。`mode=socks5` 时 `target` MAY 省略或传 `-`；`exit_mode=worker`/`upstream` 时 `host_id`/`listener_worker` MAY 省略。工具 MUST 复用控制台创建路径的全部校验与回滚语义，MUST NOT 为 MCP 单独实现一套编排。

上述工具的参数、结果、执行日志、审批记录的 `args_json`/`args_exec_json` MUST 对 `access_key`、`client_key`、互联通道口令、转发 key 与控制 WS 地址做掩码或省略；凭证类真实值 MUST 只存在于 master 进程内存或节点加密库，MUST NOT 持久化到审批结果。工具可见性 MUST 按代理节点有效能力清单判定（`upstream_v1` 对应互联通道操作），未声明时隐藏；调用 MUST 写 `mcp_tool_call` 审计与调用统计。

#### Scenario: 创建互联通道

- **WHEN** AI 调用 `proxy.link.create` 并指定下游与上游代理节点
- **THEN** master 编排上游 SOCKS5 转发与下游加密链路，工具结果只含链路元数据
- **AND** 执行日志、审批记录与结果中不出现口令或 `client_key`

#### Scenario: 删除互联通道走审批

- **WHEN** AI 调用 `proxy.link.remove`
- **THEN** master MUST 创建 `pending` 审批记录并返回 `approval_id`，MUST NOT 立即删除
- **AND** 批准后先删下游链路再删上游转发，上游删除失败时返回包含 `forward_id` 的可读错误

#### Scenario: 创建 SOCKS5 转发

- **WHEN** AI 调用 `proxy.forward.create` 并传入 `mode=socks5`、`exit_mode=beacon` 与在线主机
- **THEN** master 校验节点特征与主机 `caps`，创建 SOCKS5 转发并下发六段 0xB5
- **AND** 工具结果不含转发 key、控制 WS 地址或客户端凭据

#### Scenario: 参数非法与能力不足

- **WHEN** AI 传入非法 `mode`/`exit_mode` 组合、缺少 `upstream_link_id`，或节点未声明 `socks5_v1`/`upstream_v1`/`port_probe_v1`
- **THEN** master MUST 返回可读错误且 MUST NOT 执行创建
- **AND** 对应工具在能力未声明时 MUST 不从 `tools/list` 出现（fail-closed）
