# Spec Delta

## ADDED Requirements

### Requirement: 主机列表按需分页列举

`HttpWorkerService` MUST 提供按需分页列举主机的方法 `ListHostsPaged(ListHostsReq) → ListHostsRsp`，供 master 在主机管理列表中只取当前页。既有 `ListHosts` MUST 保留，其语义与 wire 格式 MUST NOT 改变。

分页请求 MUST 支持四个可选参数：`limit`（每页条数，缺省 20、上限 200）、`offset`（跳过的条数，小于 0 时按 0 处理）、`keyword`（对本地 IP、出口 IP、主机名、运行账户与备注的模糊匹配，空值表示不过滤）、`status`（`online` / `offline`，空值或未知取值表示不过滤）。应答 MUST 返回当页主机，并给出四个计数：`total`（关键字与状态共同命中的条数，作为分页总数）、`all`（关键字过滤后的条数）、`online` 与 `offline`（关键字过滤后的在线与离线条数）。

节点 MUST 以自身的权威口径判定在线（内存会话与 `sleep + sleep * jitter_percent / 100 + 60` 的余量），MUST NOT 用数据库里可能过期的字段近似。列表排序 MUST 保持最近心跳倒序。

master MUST 优先调用该分页方法；节点返回 `UNIMPLEMENTED` 时 MUST 降级为「整表列举后由 master 本地过滤与分页」，降级路径 MUST 以节点返回的在线布尔值判定状态，MUST NOT 在 master 侧重算在线状态。探测该可选方法失败 MUST NOT 把错误写进节点台账的离线原因，MUST NOT 改变节点的在线状态。分页方法属可选能力，节点规范标识 `http/v1` MUST NOT 因此提升，旧节点 MUST 免升级、免重新探活。

#### Scenario: 只返回当前页主机

- **WHEN** master 以 `limit=20`、`offset=40` 调用分页列举方法
- **THEN** 应答只包含该节点排序后的第 41 至 60 台主机
- **AND** 应答同时给出 `total`（命中总数）与 `all`/`online`/`offline` 三个统计计数

#### Scenario: 关键字与状态过滤在节点侧完成

- **WHEN** master 以关键字「10.0.0」与状态 `offline` 调用分页列举方法
- **THEN** 节点只返回匹配关键字且判定为离线的主机
- **AND** 统计计数按关键字过滤后的集合给出

#### Scenario: 旧节点降级为本地分页

- **WHEN** master 调用分页列举方法收到 `UNIMPLEMENTED`
- **THEN** master 改用整表列举并在本地完成过滤与分页，返回页大小与统计口径与新节点一致
- **AND** 节点台账的离线原因 MUST NOT 出现该错误，节点在线状态 MUST NOT 改变

#### Scenario: 单次请求不得退化为整表拉取

- **WHEN** master 以超过上限的 `limit` 调用分页列举方法
- **THEN** 节点按上限截断该页条数，MUST NOT 因此返回该节点的全部主机
