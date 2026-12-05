# Spec Delta

## MODIFIED Requirements

### Requirement: 拓扑视图的聚合查询与数据契约

master MUST 提供只读拓扑聚合查询 `POST /c2/topology/graph`（权限 `host:view`，可选参数限定监听器节点）：对每个监听器节点取全量主机列表与横向链路列表，并按 link_id 关联本机投递台账，输出节点（主机标识、主机名、地址、系统、在线状态、归属节点、横向元数据、**入口分类与入口地址**）、边（link_id、源与目标、传输、方向、technique、状态、深度、最近错误、时间戳、投递终态）与统计摘要。入口分类 MUST 取 `direct`（无横向元数据）、`lateral`（`lateral.link_id` 非空）或 `target`（投递目标伪节点）；MUST NOT 仅以「是否有一条边」让前端推断。内网主机的入口地址 MUST 取链路目标地址（`direction=bind` 取 `parent_addr`，`reverse` 取 `leaf_addr`；SMB 取 UNC 主机部分，TCP 保留 `host:port`），不得把父级出口 NAT 地址或本机管道路径当作目标地址。统计摘要 MUST 至少包含主机数、在线数、离线数、直连数、内网数、孤儿数、最大深度、链路数、活跃链路数、待接入数与投递台账数。子级主机未接入的链路 MUST 以目标地址伪节点呈现（节点种类 target），伪节点标签 MUST 使用上述目标地址而不是 `\\.\pipe\...`。监听器节点不可达或未实现链路方法时 MUST 跳过该节点并在应答中注明，不写台账离线原因、不影响其余节点。聚合规模超过上限时 MUST 置截断标记并提示按节点过滤。叶子主机的横向元数据（link_id、父级、根、深度、传输、方向、状态）MUST 由监听器在主机信息中携带，状态取规范词表（pending/active/offline/closed/expired/orphaned）——实现横向链路可选接口的第三方监听器据此自动进入拓扑视图，无需任何新增 RPC。应答 MUST NOT 含 link_key、relay_key 或任何密钥。

#### Scenario: 链路聚合呈现

- **WHEN** 某监听器上存在父级与叶子主机均已上线的 active 链路
- **THEN** 聚合应答含两个主机节点与一条 active 边，边的源为父级主机、目标为叶子主机，并携带传输、方向、深度与状态
- **AND** 叶子节点 MUST 标记入口分类为 `lateral`，父级节点 MUST 标记为 `direct`

#### Scenario: 入口地址回填

- **WHEN** 叶子主机的 `local_ip` 为空或为未知值
- **THEN** 节点 MUST 携带由链路推导出的入口地址，供前端标签与提示展示
- **AND** MUST NOT 把父级的出口地址作为叶子入口地址

#### Scenario: 未接入投递以伪节点呈现

- **WHEN** 一条链路已创建但子级主机尚未接入（pending）
- **THEN** 该边指向以目标地址标识的 target 伪节点
- **AND** 伪节点标签 MUST 是 SMB 目标主机或 TCP `host:port`，MUST NOT 是本机管道名
- **AND** 若该 link_id 存在投递台账记录，边携带投递终态与结论

#### Scenario: 节点不可达跳过

- **WHEN** 某监听器节点拨号失败或对链路方法回 UNIMPLEMENTED
- **THEN** 聚合应答仍返回其余节点的数据并在应答中注明被跳过的节点
- **AND** 不写该节点的台账离线原因

#### Scenario: 聚合规模截断

- **WHEN** 去重后的节点总数超过聚合上限
- **THEN** 应答置截断标记并提示按监听器节点过滤
- **AND** 返回的数据保持完整一致（不返回半张图）

#### Scenario: 应答无密钥

- **WHEN** 任意持有 `host:view` 的账号调用拓扑聚合查询
- **THEN** 应答的节点、边与统计中不存在 link_key、relay_key、凭据或会话密钥

## ADDED Requirements

### Requirement: 会话树聚合查询

master MUST 提供只读会话树聚合查询 `POST /api/v1/c2/host/tree`（权限 `host:view`），按监听器节点返回「入口根 → 内网子级」的森林，供控制台在受控主机视图还原横向父子关系。请求 MUST 支持监听器节点、页码、每页根入口数、关键字、在线状态与入口类型（`all`/`direct`/`lateral`）过滤。实现 MUST 使用监听器既有必选方法 `ListHosts` 与可选方法 `ListLateralLinks`：MUST NOT 要求监听器升级、MUST NOT 新增 RPC 方法、MUST NOT 调用只返回单页的 `ListHostsPaged` 来拼树。链路方法回 `UNIMPLEMENTED` 或读取失败 MUST 降级为仅用 `HostInfoMsg.lateral` 建树并在应答标记降级，MUST NOT 把该失败写成节点离线原因。

应答 MUST 以根入口数组为主体，每个节点 MUST 携带既有的主机字段，并追加：`entry`（`direct`/`lateral`）、`entry_addr`（链路目标地址）、`lateral_parent`（父级主机摘要：id、hostname、local_ip、online）、`lateral_root`（根摘要）、`lateral_link`（technique、transport、direction、state、target_addr、last_error、created_at）、`matched`（是否直接命中过滤）与 `context`（是否为表明路径而保留的祖先行）；子级 MUST 挂在父级的 `children` 数组中。应答 MUST 同时返回命中根数（分页器总数）、命中主机数、在线/离线数、直连/内网数、最大深度、`degraded` 与 `truncated` 标记。MUST NOT 含 link_key、relay_key、0xB6 正文、凭据或会话密钥。

过滤语义 MUST 为：节点自身命中 = 关键字命中 AND 状态命中 AND 入口类型命中；根入口保留 = 自身命中或子树任一节点命中；保留范围 = 命中节点、其祖先链（标记 `context`）与命中节点的后代；未命中的兄弟 MUST NOT 返回。分页 MUST 以根入口为单位：同一根入口的后代 MUST 与该根一起返回，MUST NOT 跨页拆分父子。父级不在当前监听器数据集中时 MUST 把该节点提升为根并保留 `lateral` 元数据，MUST NOT 丢弃该主机。

会话树的节点总数超过 1000 时 master MUST 置 `truncated` 并返回空森林与可读提示，MUST NOT 返回半棵树；前端据此回退到按主机分页的平铺视图。实现 MUST 使用单次 `ListHosts` 全量采集并在 master 侧建树，MUST NOT 让浏览器逐页拉取后自行拼树。查询为只读，不写执行日志审计。

#### Scenario: 父子关系还原

- **WHEN** 某监听器上存在一台直连父级与两台经链路接入的内网主机
- **THEN** 应答包含两个根入口（父级与另一台直连主机，若存在）且父级的 `children` 含两台内网主机
- **AND** 每台内网主机 MUST 携带父级摘要、根摘要、深度与链路摘要

#### Scenario: 根入口分页

- **WHEN** 操作员请求第 2 页且每页 10 个根入口
- **THEN** 应答只返回第 11–20 个命中根入口及其全部后代
- **AND** 分页器总数 MUST 为命中根入口数，而不是主机数

#### Scenario: 过滤保留路径

- **WHEN** 关键字只命中某台内网叶子主机
- **THEN** 应答 MUST 包含该叶子、它的祖先链（标记 `context`）以及它自己的后代
- **AND** MUST NOT 包含未命中的兄弟分支

#### Scenario: 父级缺失

- **WHEN** 内网主机的 `parent_host_id` 不在监听器返回的主机集合中
- **THEN** 该主机 MUST 作为根入口返回并保留 `lateral` 元数据
- **AND** 状态照常展示，MUST NOT 因父级缺失而失败

#### Scenario: 旧节点降级

- **WHEN** 监听器未实现 `ListLateralLinks` 或调用失败
- **THEN** 应答 MUST 仍按 `HostInfoMsg.lateral` 建树并置 `degraded=true`
- **AND** MUST NOT 写该节点的台账离线原因

#### Scenario: 规模截断

- **WHEN** 监听器返回的主机数超过 1000
- **THEN** 应答置 `truncated=true` 并返回空森林与切换平铺视图的提示
- **AND** MUST NOT 返回不完整的森林

#### Scenario: 应答无密钥

- **WHEN** 任意持有 `host:view` 的账号调用会话树查询
- **THEN** 应答的节点、链路摘要与统计中不存在 link_key、relay_key、0xB6 正文或任何凭据
