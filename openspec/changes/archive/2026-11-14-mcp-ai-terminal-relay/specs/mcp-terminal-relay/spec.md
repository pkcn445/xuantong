# mcp-terminal-relay Specification

## Purpose

规定 MCP AI 终端中转的行为契约：master 以操作员客户端身份直连终端节点的终端 WebSocket 端点，为 AI 提供 PTY 与 NC 两族 open/exec/read/close/list 中转工具，并约束中转的归属、上限、空闲回收、输出缓冲与审计留痕。

## ADDED Requirements

### Requirement: AI 终端中转由 master 承载

master MUST 提供进程内的 AI 终端中转：以操作员客户端身份直连终端节点的既有终端 WebSocket 端点，为中转会话维护输出滚动缓冲。浏览器终端路径 MUST 保持直连终端节点、字节流不经 master；仅 AI 中转路径的终端字节流经过 master。中转 MUST NOT 改动终端节点协议、RPC 或后门任务格式，`pty/v1` / `nc/v1` / `http/v1` 节点 MUST 无需升级即可被中转使用。

#### Scenario: 浏览器终端不受影响

- **WHEN** AI 中转会话存在的同时操作员用浏览器打开同一主机的超级终端
- **THEN** 浏览器路径仍直连终端节点，行为与无中转时一致

#### Scenario: 旧节点直接可用

- **WHEN** master 升级后台账中仍是 `pty/v1` 与 `nc/v1` 的既有节点
- **THEN** 中转工具对该节点可用，节点无需升级或重新探活

### Requirement: PTY 中转工具族

master MUST 提供 `host.terminal.relay.open/exec/read/close/list` 五个工具。open MUST 复用既有超级终端编排（终端节点 CreateSession → 经监听器节点下发 0xB3）后，由 master 持操作员凭证拨终端 WebSocket 并返回 `relay_id`；MUST NOT 等待后门配对完成（状态标注等待接入），MUST NOT 在工具结果中回显 ws 地址或操作员凭证。exec MUST 写入命令与换行，并在采集窗口（可配、有上下限）内返回新输出与中转状态；read MUST 只采集不写入；close MUST 结束中转并回收会话；list MUST 只返回本 key 的中转。PTY 中转 MUST 依赖 `pty` 节点且 open 同时依赖 `http` 节点，权限点与既有终端编排一致。

#### Scenario: open 不回显凭证

- **WHEN** AI 调用 `host.terminal.relay.open` 成功
- **THEN** 结果包含 `relay_id`、主机与状态「等待后门接入」，不包含 ws 地址或操作员 token

#### Scenario: 后门未接入时 exec

- **WHEN** 后门尚未取到 0xB3 任务，AI 调用 exec
- **THEN** 命令写入缓冲，返回空输出与可读的等待接入状态，不报错

#### Scenario: exec 采集窗口

- **WHEN** AI 调用 exec 传入命令与采集窗口毫秒数
- **THEN** 窗口内到达的输出按序返回，超窗口未到达的输出留存缓冲供后续 read/exec 读取

#### Scenario: close 之后中转失效

- **WHEN** AI 对同一 `relay_id` 先 close 再 exec
- **THEN** exec 返回中转不存在，不产生任何写入

#### Scenario: list 只见本人中转

- **WHEN** 两把不同 key 各自打开中转后任一方调用 list
- **THEN** 结果只包含该 key 自己的中转条目

### Requirement: NC 中转工具族

master MUST 提供 `nc.relay.open`、`nc.relay.exec`、`nc.relay.read`、`nc.relay.close`、`nc.relay.list` 五个工具。open MUST 复用既有 `CreateOperatorSession` 铸发一次性凭证并由 master 挂载终端 WebSocket，挂载成功后节点回放的 scrollback MUST 进入中转缓冲。中转 MUST 继承 NC 主机的单占用语义：主机被占用（人工或另一中转）时 open MUST 失败并提示占用者，占用期间关闭中转或空闲超时 MUST 释放占用。其余工具语义与 PTY 中转一致，权限点与既有 NC 终端一致，MUST 依赖 `nc` 节点类型。

#### Scenario: 占用互斥

- **WHEN** NC 主机终端已被操作员占用，AI 调用 `nc.relay.open`
- **THEN** open 失败并返回占用者可读提示，不产生挂载

#### Scenario: 挂载即回放

- **WHEN** AI 成功打开 NC 中转
- **THEN** 节点回放的 scrollback 进入中转缓冲，首个 read/exec 可读到回放内容

#### Scenario: 释放占用

- **WHEN** AI 关闭 NC 中转或中转空闲超时被回收
- **THEN** 主机占用立即释放，操作员可再次打开终端

### Requirement: 中转会话生命周期与限额

中转会话 MUST 为 master 进程内存态并归属发起的 MCP key 与绑定账号，其它 key MUST 得到未找到。master MUST 对每条中转执行：空闲超时（缺省 20 分钟，无 exec/read 活动即回收并释放占用）、每 key 并发上限（缺省 4）与全局并发上限（缺省 32）超出时拒绝打开、每会话输出缓冲上限（缺省 256 KiB，保留最新）、单会话同一时刻至多一个 exec 在途。master 重启后中转 MUST 全部失效，AI MUST 重新打开。中转 open 与 close MUST 写入既有终端业务审计（动作沿用超级终端与 NC 终端，内容注明 AI 中转、主机与 relay 标识）。

#### Scenario: 空闲超时回收

- **WHEN** 一条中转超过空闲超时无任何 exec/read 活动
- **THEN** 中转被回收、占用释放，后续调用返回中转不存在

#### Scenario: 超出每 key 上限

- **WHEN** 一把 key 已打开的中转数达到上限再调用 open
- **THEN** 打开被拒绝并提示上限，既有中转不受影响

#### Scenario: exec 串行

- **WHEN** 同一中转上两个 exec 并发到达
- **THEN** 它们被串行执行，输出归属各自命令，不交错错乱

#### Scenario: 审计留痕

- **WHEN** AI 打开并随后关闭一条中转
- **THEN** 执行日志出现两条既有终端动作的记录，内容含 AI 中转标识与主机，不含凭证
