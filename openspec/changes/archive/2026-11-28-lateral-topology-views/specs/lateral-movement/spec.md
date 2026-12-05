# Spec Delta

## ADDED Requirements

### Requirement: master 维护一键投递的结构化投递台账

一键横向投递（`/c2/lateral/exec`）的终态此前只写执行日志文本，视图与 AI 无法可靠消费。master MUST 在本地维护结构化投递台账：受理成功即落一条 `accepted` 记录（link_id、监听器节点、父级主机、目标、technique、操作人、auto_start、受理时间）；后台投递管线的每个终态（投递成功、投递失败、等待结果超时）MUST 回写终态、脱敏结论与完成时间，且同一 link_id 只以最终写入的终态为准。台账字段与结论 MUST NOT 含明文口令、PULL 凭据、数据面路由或载荷摘要——结论取结果中的失败原因行（首条含「失败」的非空行，缺省回落末行），与执行日志同口径。technique=manual 的链路创建不产生台账记录。执行日志审计照旧双轨，台账是投递视图的权威终态来源。

#### Scenario: 受理即落 accepted

- **WHEN** 操作员提交一键投递且预检、链路创建与 0xB8 下发全部受理成功
- **THEN** master 台账出现该 link_id 的 `accepted` 记录，含节点、父级、目标、technique、操作人与受理时间
- **AND** 接口响应不因台账写入失败而改变受理结果语义（台账失败只记系统日志）

#### Scenario: 终态回写

- **WHEN** 后台管线轮询到 0xB8 的非空结果或等待超时
- **THEN** 该 link_id 的台账状态分别回写为 `succeeded` / `failed` / `timeout` 并记录完成时间
- **AND** `failed` / `timeout` 的结论只含可读原因（结果中的失败原因行，非投递序言），不含凭据、路由或摘要

#### Scenario: 台账不含凭据

- **WHEN** 任意接口读取投递台账
- **THEN** 记录里不存在明文口令、PULL 凭据、数据面地址或载荷 sha256

### Requirement: 拓扑视图的聚合查询与数据契约

master MUST 提供只读拓扑聚合查询 `POST /c2/topology/graph`（权限 `host:view`，可选参数限定监听器节点）：对每个监听器节点取全量主机列表与横向链路列表，并按 link_id 关联本机投递台账，输出节点（主机标识、主机名、地址、系统、在线状态、归属节点、横向元数据）、边（link_id、源与目标、传输、方向、technique、状态、深度、最近错误、时间戳、投递终态）与统计摘要。子级主机未接入的链路 MUST 以目标地址伪节点呈现（节点种类 target）。监听器节点不可达或未实现链路方法时 MUST 跳过该节点并在应答中注明，不写台账离线原因、不影响其余节点。聚合规模超过上限时 MUST 置截断标记并提示按节点过滤。叶子主机的横向元数据（link_id、父级、根、深度、传输、方向、状态）MUST 由监听器在主机信息中携带，状态取规范词表（pending/active/offline/closed/expired/orphaned）——实现横向链路可选接口的第三方监听器据此自动进入拓扑视图，无需任何新增 RPC。应答 MUST NOT 含 link_key、relay_key 或任何密钥。

#### Scenario: 链路聚合呈现

- **WHEN** 某监听器上存在父级与叶子主机均已上线的 active 链路
- **THEN** 聚合应答含两个主机节点与一条 active 边，边的源为父级主机、目标为叶子主机，并携带传输、方向、深度与状态

#### Scenario: 未接入投递以伪节点呈现

- **WHEN** 一条链路已创建但子级主机尚未接入（pending）
- **THEN** 该边指向以目标地址标识的 target 伪节点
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
