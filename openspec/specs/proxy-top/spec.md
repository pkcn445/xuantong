# proxy-top Specification

## Purpose
定义代理管理页「拓扑编排」Tab 的数据模型与编排任务：把代理节点、已建代理主机、内网叶子与链路聚合为一张只读关系图；操作员把尚未建代理的在线主机勾选或拖入画布、规划连接并保存为草稿；「开始建立」按固定顺序逐条建链并探测连通性，执行中画布锁定，任一步失败即终止且可「撤销本次改动」。本能力只覆盖 master 侧图数据、草稿、执行状态机与恢复语义；画布视觉与交互规范见 `console-webui`，转发/互联通道的底层语义见 `proxy-forward` 与 `proxy-upstream-link`。

## Requirements

### Requirement: 代理 TOP 的只读图数据与未代理主机

master MUST 提供代理 TOP 图数据接口（`POST /api/v1/c2/proxy/top/graph`，权限点 `proxy:view`，请求可带一个代理节点名，缺省为全部在线代理节点），返回 `workers`、`nodes`、`edges`、`unproxied_hosts`、`plan` 与 `stats`。`workers` MUST 含代理节点名、`public_addr` 与在线状态；`stats` MUST 含节点数、主机数、已代理数、未代理数、SOCKS5 数与链路数。

`nodes` MUST 含两类真实节点与一类计划节点：代理节点（`kind=worker`，`meta` 含 `public_addr`、`port_min`、`port_max`）；主机节点（`kind=host`，`meta` 含 `os`、`local_ip`、`egress_ip`、`listener`、`forward_id`、`listen_port`、`mode`、`exit_mode`、`status`、`relay`、`lateral_depth`，内网叶子另含 `lateral_parent`）；从草稿拖入但尚未建转发的计划节点（`meta.planned=true`，位置来自草稿）。`edges` MUST 含三类边：`attach`（代理节点→主机，来自真实 `active`/forwarding 转发，标签展示监听口与目标/模式）、`lateral`（内网叶子→父级，来自真实链路台账）、`probe`（操作员规划的主机→主机探测边，带 `probe_target` 与 `planned=true`）。

真实节点与边 MUST 来自代理节点转发台账、主机台账与横向链路台账的聚合，MUST NOT 由前端或 master 伪造。某个代理节点查询失败时 MUST 跳过该节点并在响应中注明，MUST NOT 使整张图失败，MUST NOT 把该失败写成节点离线原因。图数据 MUST NOT 含 16 位转发 key、控制 WS 地址、外部客户端凭据、互联通道口令或任何会话密钥；`forward_id`、监听口、模式与目标 MAY 展示。

`unproxied_hosts` MUST 列为在线、当前没有任何 `active`/forwarding 转发的主机，字段 MUST 含主机标识、主机名、本地 IP、出口/远端 IP、平台、所属监听器、在线状态与横向父级；内网叶子子级 MAY 一并列出（需带 `lateral_parent`/`lateral_depth` 标注）。接口 MUST NOT 因某个监听器节点不可达而返回半张图或整体失败。

#### Scenario: 拉取 TOP 图

- **WHEN** 操作员打开「拓扑编排」页签且存在代理节点、已建转发与内网叶子
- **THEN** 返回 workers/nodes/edges/unproxied_hosts/plan/stats，已建转发显示为 `attach` 边、内网叶子显示为 `lateral` 边
- **AND** 任何节点与边数据中不出现 key、WS 地址或凭据

#### Scenario: 计划节点与探测边

- **WHEN** 操作员把一台未代理主机拖入画布并按默认平台端口连到另一台主机
- **THEN** 图数据中该主机为 `meta.planned=true` 的计划节点，该连接为带 `probe_target` 的 `probe` 计划边
- **AND** 保存草稿前 `probe_target` MUST 可被修改为合法 `host:port`

#### Scenario: 部分节点不可达降级

- **WHEN** 聚合过程中某个代理节点或监听器节点查询失败
- **THEN** 响应 MUST 跳过该节点的数据并注明，其余节点与边照常返回
- **AND** MUST NOT 写节点台账的离线原因

### Requirement: 编排草稿的保存与运行期锁定

master MUST 提供编排草稿保存接口（`POST /api/v1/c2/proxy/top/plan/save`，权限点 `proxy:op`），请求含代理节点、名称与图 `{nodes,edges}`，落 master 库的编排计划记录（每个代理节点只保留当前一份计划，不做执行历史列表）。保存 MUST 仅在计划状态为 `draft`、`failed` 或 `aborted` 时允许；状态为 `running` 时 MUST 拒绝并返回「编排任务执行中，不可修改（请先终止任务）」类可读错误，MUST NOT 改写图。

保存前 master MUST 校验图结构：节点 `id` 全局唯一、`kind` 合法、`x`/`y` 为数值、节点 `meta` 形状合法；边 `id` 唯一、两端 MUST 存在于本次提交的图、`kind` 合法、计划探测边的 `probe_target` MUST 为合法 `host:port`；MUST 禁止自环与同向重复边（同一对节点允许相反方向的两条不同边）。校验失败 MUST 拒绝保存并说明具体节点/边，MUST NOT 落半份草稿。保存成功后 `plan` MUST 含 id、name、status 与图内容；再次保存 MUST 覆盖为最新草稿（非执行期多操作员后保存者覆盖）。

执行期间（`running`）除状态查询外的编辑类操作（保存草稿、修改图）MUST 一律业务失败，只读拉取图与状态 MAY 继续；任务终止、失败或成功结束后 MUST 解锁，允许再次保存草稿。

#### Scenario: 保存草稿

- **WHEN** 操作员把计划主机与计划探测边排好后点击「保存草稿」
- **THEN** master 校验通过后落草稿并返回 plan id 与 `draft` 状态
- **AND** 再次拉取 TOP 图时返回该草稿的节点与边

#### Scenario: 自环或重复边被拒绝

- **WHEN** 提交的图中存在自环、同向重复边或指向不存在节点的边
- **THEN** master MUST 拒绝保存并指出非法边
- **AND** 既有草稿保持不变

#### Scenario: 执行期锁定

- **WHEN** 编排任务处于 `running` 时操作员尝试保存草稿或修改图
- **THEN** master MUST 返回「编排任务执行中，不可修改」类错误
- **AND** 正在执行的图与进度 MUST 保持不变

### Requirement: 编排执行状态机与固定顺序

master MUST 提供编排执行接口（`POST /api/v1/c2/proxy/top/run`，权限点 `proxy:danger`）。执行前 MUST 校验草稿非空、计划主机在线、图无环；校验通过后 MUST 生成执行快照（执行前图 + 将创建资源清单）并把状态置 `running`，立即返回 `{plan_id, status:"running"}`，执行 MUST 在后台 goroutine 按拓扑序串行进行，状态 MUST 落 master 库，任务 goroutine MUST 与请求 handler 解耦。串行执行 MUST 避免端口与隧道竞争，每个步骤 MUST 有超时。

节点步骤 MUST 按以下语义执行：代理节点 MUST 在线；已建转发的计划节点（`meta.forward_id` 非空）只需等待隧道，处于等待态时 MUST 触发重新下发并等待，超时 15 秒；计划节点 MUST 在上游/所属代理节点上创建 `mode=socks5`、`exit_mode=beacon` 的转发（端口用 `ProbePort` 推荐值、`listener_worker`/`host_id` 来自主机台账、内网叶子自动 `relay_transport=lateral`、平台或 `caps` 不满足时该步骤失败），并以六段 0xB5 下发后等待控制隧道建立（上限 20 秒）。

边步骤 MUST 按边类型执行：`probe` 计划边通过源节点 SOCKS5 出口探测目标（调用代理节点 `ProbeForwardTarget`，参数为源节点转发、目标 `目标主机 local_ip:probe_port`、超时 8000ms），成功记录 `rtt_ms`；`worker→worker` 边（若用户显式绘制）通过已存在的互联通道做 SOCKS5 握手探测，代理节点不支持该方法时 MUST 降级为节点连通性 + 互联通道状态检查，MUST NOT 仅因此判失败；`lateral`/`attach` 边 MUST 以真实台账状态呈现，不重复建链。跨 worker 的主机→主机边 MUST 经上游代理链探测，MUST NOT 由执行器自动创建跨 worker 转发。任一步骤的探测失败 MUST 记为失败，MUST NOT 视为成功。

master MUST 提供编排状态查询接口（`POST /api/v1/c2/proxy/top/status`，权限点 `proxy:view`），返回 plan 状态、`progress`（逐节点/逐边状态、`rtt`、错误与已创建资源 id：`forward_id`/`link_id`/`listen_port`）、`error` 与时间字段；前端 MUST 能以轮询方式取得执行进度（建议 1.5 秒），接口 MUST NOT 返回任何凭据。

#### Scenario: 执行成功

- **WHEN** 操作员对合法草稿点击「开始建立」且所有主机在线、能力满足
- **THEN** master 立即返回 `running`，后台按拓扑序串行建链并探测，状态可在 `top/status` 轮询
- **AND** 全部步骤成功后 plan 置 `success`，真实转发与链路在下次拉取图时显示为正式节点/边

#### Scenario: 已建转发只需等待隧道

- **WHEN** 计划节点对应一条已存在但控制隧道未连接的转发
- **THEN** 执行器 MUST 触发重新下发并等待隧道建立（上限 15 秒）
- **AND** MUST NOT 为同一主机重复创建第二条转发

#### Scenario: 计划节点建链失败

- **WHEN** 计划主机不在线、后门缺少 `proxy_socks_v1`，或内网叶子缺少 `proxy_relay_v1`
- **THEN** 该节点步骤 MUST 失败并把可读原因写入 progress
- **AND** 任务 MUST 进入失败终止流程，MUST NOT 静默跳过该节点

#### Scenario: 探测边失败

- **WHEN** `probe` 边经源节点 SOCKS5 出口探测 `目标主机 local_ip:probe_port` 失败或超时 8 秒
- **THEN** 该边 MUST 置 `failed` 并记录错误与目标
- **AND** 任务 MUST 进入失败终止流程

### Requirement: 编排失败终止、中止与恢复

执行中任一步骤失败时 MUST 把该节点/边置 `failed`、plan 置 `failed`，`error` MUST 为第一处失败原因，并 MUST 立即终止：其余尚未执行的步骤 MUST NOT 执行（标记 skipped/cancelled），已创建资源 MUST 保留在 progress 中供恢复。失败信息 MUST NOT 含任何凭据。

master MUST 提供中止接口（`POST /api/v1/c2/proxy/top/abort`，权限点 `proxy:danger`）：把任务置 `aborted`、取消剩余步骤（运行中的步骤 MUST 检查取消信号，网络调用 MUST 带短超时），并 MUST 尽力关闭本次执行已创建的转发与互联通道、把图恢复为执行前快照。master MUST 提供恢复接口（`POST /api/v1/c2/proxy/top/restore`，权限点 `proxy:danger`）：删除本次执行创建的转发与互联通道、图恢复为执行前快照、状态置 `draft`；成功或失败后都 MAY 调用（失败后是主要用途）。清理 MUST 先删除本次创建的转发、再删除本次创建的互联通道，避免删除仍被转发引用的通道被节点拒绝；单条资源清理失败 MUST 记录可读错误并继续清理其余资源，MUST NOT 静默视为成功。

中止与恢复 MUST 写执行日志（`proxy_top_abort`/`proxy_top_restore`，含 plan id 与结果，不含凭据），执行与保存分别写 `proxy_top_run`/`proxy_top_save`。`running` 期间画布 MUST 锁定（前端只读并展示锁定提示），任务结束（`success`/`failed`/`aborted`）后 MUST 解锁。

#### Scenario: 失败立即终止

- **WHEN** 编排执行到第三个步骤时失败
- **THEN** plan MUST 置 `failed`、error 为第一处失败原因，后续步骤 MUST NOT 执行
- **AND** 已创建的转发/通道 MUST 保留在 progress 中，前端可对失败节点/边标红

#### Scenario: 中止运行中的任务

- **WHEN** 操作员在执行中对任务点击「终止任务」
- **THEN** master MUST 把任务置 `aborted`、取消剩余步骤，并尽力关闭本次已创建资源、恢复执行前图
- **AND** 画布 MUST 解锁，可再次保存草稿

#### Scenario: 恢复改动前 TOP

- **WHEN** 任务失败或成功后操作员点击「撤销本次改动」
- **THEN** master MUST 删除本次执行创建的转发与互联通道、把图恢复为执行前快照、状态置 `draft`
- **AND** 单条清理失败 MUST 在结果中给出可读错误，MUST NOT 谎报整体成功

#### Scenario: 执行期画布锁定

- **WHEN** 任务处于 `running`
- **THEN** 画布 MUST 只读（禁止拖入、拖动节点、连线、删除计划边）并展示锁定提示
- **AND** 任务结束后 MUST 恢复可编辑
