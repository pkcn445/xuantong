# listener-task-queue Specification

## Purpose
TBD - created by archiving change 2026-11-26-listener-task-queue. Update Purpose after archive.

## Requirements

### Requirement: 监听器节点待执行任务队列有节点级硬上界

http_bind_worker MUST 把经 `SendCommand` 受理的任务放进节点内存待执行队列，并 MUST 保持既有语义：队列按**主机维度**先进先出，一次心跳只取走一条任务，其余任务保留等待后续心跳。节点待执行任务总数 MUST 有与主机数量无关的硬上界 **50 条**；该上限 MUST 是节点内置常量，MUST NOT 由本地配置、RPC 参数或控制台命令调整。

达到上限时，`SendCommand` MUST 以 `Ack{ok:false, message}` 拒绝新任务，message MUST 包含「任务队列已满」与当前上限；该任务 MUST NOT 入队、MUST NOT 被执行，MUST NOT 改变已排队任务的顺序、主机会话或主机在线状态。

#### Scenario: 多主机合计达到上限

- **WHEN** 节点上已有 50 条待执行任务（可分布在任意多台主机上）
- **THEN** 第 51 条 `SendCommand` MUST 被拒绝
- **AND** 各主机原有任务的相对顺序与内容 MUST 保持不变

#### Scenario: 未达上限时按主机 FIFO 入队

- **WHEN** 节点待执行任务不足 50 条，master 向同一主机先后下发两条任务
- **THEN** 两条任务 MUST 按先后顺序排入该主机的队列
- **AND** 后门两次心跳 MUST 依次取走它们

#### Scenario: 主机的字节上限仍然生效

- **WHEN** 某主机的待执行任务内容累计达到每主机字节上限，而节点任务总数未达 50
- **THEN** 新任务 MUST 被拒绝并给出可读的容量原因
- **AND** 该拒绝 MUST 走与「队列已满」相同的留痕路径

### Requirement: 队列满时拒绝必须在主机执行日志留痕

任务日志行 MUST 先于入队写入，因此队列满（或体积超限）时该行已存在。此时 http_bind_worker MUST 保留该任务日志行并把失败原因写进其 `result`（可含上限与清理指引），MUST NOT 删除该行，使操作员在主机的「执行日志」窗口（轮询 `c2_task_log`）能看到「任务队列已满」提示并在刷新后仍然可见。被拒绝的任务没有对应内存任务，MUST NOT 被后门取走执行。

任务日志内容 MUST 继续按既有规则脱敏（凭据段不入库）。

#### Scenario: 队列满的下发在执行日志窗口可见

- **WHEN** 节点待执行任务已达 50 条，master 再向某主机下发一条任务
- **THEN** `Ack.ok=false` 且 message 含「任务队列已满」
- **AND** 该主机的任务日志中 MUST 出现本次下发对应的行，其 `result` 含同一提示
- **AND** 节点待执行任务总数 MUST 仍为 50

#### Scenario: 拒绝不产生可执行任务

- **WHEN** 某次下发因队列满被拒绝后，目标主机下一次心跳到来
- **THEN** 后门 MUST NOT 取走被拒绝的任务
- **AND** 节点 MUST NOT 因这次拒绝改变该主机的会话或在线状态

### Requirement: 节点控制台提供队列查询命令

内置 `http/v1` 监听器节点的控制台 MUST 提供只读命令 `queue`（等价 `queue list`），按入队顺序列出节点上全部待执行任务：任务标识（可截断为前缀）、所属主机、任务类型、下发操作员、入队时间与内容大小，并 MUST 显示当前容量（`n/50`）。空队列时 MUST 给出明确提示；无参数以外的非法用法 MUST 以 `ok=false + message` 返回用法错误。

`queue` MUST NOT 改变队列内容或顺序，MUST NOT 输出任务内容正文或任何凭据材料。输出 MUST 受节点控制台既有护栏约束（64 KiB 截断、25 秒限时、panic 恢复），MUST NOT 使用 gRPC 错误码表达业务失败。

#### Scenario: 查询当前队列

- **WHEN** 操作员在节点控制台执行 `queue`
- **THEN** 输出 MUST 按入队顺序列出全部待执行任务与 `n/50`
- **AND** 输出 MUST NOT 包含任务内容正文

#### Scenario: 空队列

- **WHEN** 节点当前没有待执行任务，操作员执行 `queue`
- **THEN** 输出 MUST 明确说明队列为空并给出容量上限

### Requirement: 节点控制台提供取消未执行任务的命令

内置 `http/v1` 监听器节点的控制台 MUST 提供 `queue cancel <任务ID>`，用于从待执行队列中原子移除一条**尚未被主机取走**的任务。成功时 MUST 从内存队列移除该任务并返回被取消任务的摘要（主机、类型、操作员、入队时间），MUST NOT 改变其它任务的相对顺序；MUST 保留该任务的任务日志行并把 `result` 置为「已取消」类的终态说明，MUST NOT 删除该行。取消与心跳取任务 MUST 互斥：不存在「已取走又被取消」的窗口，取消成功后该任务 MUST NOT 被执行。

#### Scenario: 取消一条未执行任务

- **WHEN** 待执行队列中有任务 `a1b2c3d4-…`，操作员执行 `queue cancel a1b2c3d4`
- **THEN** 该任务 MUST 从队列移除，节点待执行数减一
- **AND** 其任务日志行 MUST 保留且 `result` 标为已取消
- **AND** 该任务 MUST NOT 被执行

#### Scenario: 取消不影响其它任务顺序

- **WHEN** 同一主机队列中有 A、B、C 三条任务，操作员取消 B
- **THEN** 后续心跳 MUST 依次取走 A 与 C
- **AND** A、C 的内容与相对顺序 MUST 保持不变

### Requirement: 取消命令的匹配规则与审计边界

`queue cancel` 的任务 ID 匹配 MUST 支持唯一前缀（至少 8 位）；前缀匹配到多条时 MUST 拒绝并提示提供更长前缀，MUST NOT 猜测。未命中（不存在、已被取走、已被取消）MUST 以 `ok=false + message` 说明原因，MUST NOT 谎报成功。

写命令的鉴权来自控制台入口本身（master 侧 `worker:danger`，MCP 侧另有按次危险判定）；节点侧 MUST 在 `system_log` 记录「操作员 + 命令行」，MUST NOT 记录输出正文。取消动作的操作人追溯以 master 审计（`worker_console_exec`）与节点 `system_log` 为准。

#### Scenario: 前缀歧义被拒绝

- **WHEN** 操作员给出的前缀同时匹配多条待执行任务
- **THEN** 命令 MUST 以业务失败回报并列出「匹配到多条，请提供更长前缀」
- **AND** 队列 MUST 保持不变

#### Scenario: 已被取走的任务不可取消

- **WHEN** 目标主机的心跳已经取走该任务，操作员再对同一任务执行 `queue cancel`
- **THEN** 命令 MUST 以业务失败回报「不在待执行队列（可能已被主机取走）」
- **AND** MUST NOT 影响该任务的执行与结果回报
