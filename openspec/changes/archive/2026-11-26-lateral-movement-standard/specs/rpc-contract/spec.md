# Spec Delta

## ADDED Requirements

### Requirement: ListenerWorkerService 增加横向链路可选方法

`ListenerWorkerService` MUST 增加四个可选方法：

| 方法 | 请求 → 应答 | 语义 |
|---|---|---|
| `CreateLateralLink` | `CreateLateralLinkReq → CreateLateralLinkRsp` | 校验父级与参数、接收 `link_id` 并派生密钥、编译叶子载荷、经 `push_grants` 推文件节点、落 pending 链路、返回产物与地址 |
| `RevokeLateralLink` | `LateralLinkReq → Ack` | 关闭中继与链路会话、置 closed；幂等 |
| `ListLateralLinks` | `ListLateralLinksReq → LateralLinkList` | 按父级/状态列举；不含任何密钥 |
| `GetLateralTask` | `LateralLinkReq → LateralTaskRsp` | 仅对 pending/offline 且中继未连接的 link 返回 0xB6 内容 |

未实现时四个方法 MUST 回 `codes.Unimplemented`。master MUST 经可选调用路径调用，MUST NOT 把 `UNIMPLEMENTED` 写成节点台账的 `last_error`，MUST NOT 改变节点在线状态。

`CreateLateralLink` 的业务失败 MUST 以 `ok=false + message` 表达（父级离线、无 `lateral_parent_v1`、传输/平台不匹配、地址非法、超过 `max_links`/`max_depth`、编译工具链缺失、所选文件节点不可用），MUST NOT 用 gRPC 错误码。请求 MUST 携带所选文件节点的 `fileworker`/`file_rpc_addr`/`file_meta_json`（与 `GeneratePayload` 同构）与 `push_grants`；缺少时 MUST 以业务失败拒绝，MUST NOT 产出静默失联的载荷。成功时 MUST 返回非空 `link_id`、`object_key`、`filename`、`sha256`、`parent_addr`、`leaf_addr`、`transport`、`direction`；MUST NOT 返回 `link_key`/`relay_key`。`link_id` MUST 在节点内唯一；重复创建同一 `link_id` MUST 幂等失败并说明。

`ListLateralLinks` 返回的 `LateralLinkMsg` SHOULD 含 `object_key`/`filename`/`sha256`/`size_bytes` 供载荷下载与溯源；MUST NOT 含任何密钥。`lateral_link` 表 MUST 持久化这些产物元数据与 `link_id`/父级/子级/传输/方向/地址/状态/深度/备注，MUST NOT 持久化 `link_key`/`relay_key` 明文。

`GetLateralTask` 对 `active`、`closed`、`expired` 或中继已连接的 link MUST 返回业务失败并给出可读原因；返回的 `content` MUST 含 `relay_key`（`ws` 形式），MUST NOT 被节点持久化（任务日志只存掩码后的副本）。`RevokeLateralLink` 的 `purge=true` 时，若 link 已 `closed`/`expired`，节点 MUST 删除该记录并返回成功；对 active/pending 记录 MUST 拒绝 purge（先撤销）。`ListLateralLinks` 与 `RevokeLateralLink` MUST NOT 回显 `link_key`/`relay_key`。

#### Scenario: 创建链路返回产物

- **WHEN** master 对在线父级调用 `CreateLateralLink` 且参数合法
- **THEN** 应答 MUST `ok=true`，并含 `link_id`、`object_key`、`sha256`、`parent_addr`、`leaf_addr`
- **AND** MUST NOT 含任何密钥

#### Scenario: 非法父级

- **WHEN** 父级不在本节点、已离线或 `caps` 不含 `lateral_parent_v1`
- **THEN** 应答 MUST `ok=false` 且 message 指明具体原因
- **AND** MUST NOT 编译载荷、MUST NOT 落链路

#### Scenario: 已连接时取任务失败

- **WHEN** 链路 `active` 且中继在线，master 调 `GetLateralTask`
- **THEN** 应答 MUST `ok=false` 并提示中继已建立
- **AND** MUST NOT 返回 0xB6 内容

#### Scenario: 旧节点未实现

- **WHEN** 目标节点未实现四个方法
- **THEN** 四个调用 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示节点未升级，不写离线原因

### Requirement: HostInfoMsg 增加横向元数据字段

`HostInfoMsg` MUST 增加 additive 字段 `LateralInfo lateral = 20`，包含：`link_id`、`parent_host_id`、`root_host_id`、`depth`（根为 0，直接子级为 1）、`transport`、`direction`、`parent_addr`、`state`（`pending`/`active`/`offline`/`closed`/`expired`/`orphaned`）。直连主机的 `lateral` MUST 为空消息或空字段；旧 worker 未设置时 master MUST 按直连主机展示。

节点 MUST 在 `ListHosts`、`ListHostsPaged`、`GetHostInfo` 中一致返回该字段；MUST NOT 返回 `link_key`/`relay_key`/会话密钥。master MUST 在主机列表/详情展示父级、根、深度、传输、方向与状态，并据此显示「内网」标识与「断开链路」入口。

#### Scenario: 内网主机带链路元数据

- **WHEN** 叶子经链路完成 alive
- **THEN** `GetHostInfo` 的 `lateral.link_id`/`parent_host_id`/`root_host_id`/`depth`/`transport`/`direction`/`state` MUST 非空
- **AND** master MUST 把它显示为内网主机并挂在父级下

#### Scenario: 直连主机为空

- **WHEN** 主机通过直连控制面上线
- **THEN** `lateral` MUST 为空
- **AND** master MUST 不显示「内网」标识或「断开链路」

#### Scenario: 旧 worker 兼容

- **WHEN** 旧 worker 不认识 `lateral` 字段
- **THEN** 它 MUST 返回字段 0 值（空）
- **AND** 新 master MUST 按直连主机正常展示

### Requirement: 节点状态增加横向能力特征与清单

监听器节点实现横向能力时 MUST 在 `GetStatus` 的 `meta_json.features` 中声明 `lateral_v1`；实现数据面中转时 MUST 额外声明 `lateral_relay_v1`。`meta_json.extra.lateral` SHOULD 暴露 `protocol`（`xt-lateral/v1`）、`transports`、`max_links`、`max_depth`、`relay`（布尔）供展示；MUST NOT 放任何密钥。

`capability_json` SHOULD 声明 `host.lateral.list` / `host.lateral.create` / `host.lateral.close` / `host.lateral.remove` 四个操作；未实现对应方法时 MUST NOT 声明。`host.lateral.start` 是 master 编排动作（取任务内容后 `SendCommand`），不属于 worker 能力清单。master MUST 以 `features` 作为硬门控（未声明 `lateral_v1` 的节点不进入可创建集合），`extra` 只作展示、MUST NOT 据此做权限或安全判断。

#### Scenario: 新节点自述横向能力

- **WHEN** 支持横向的 listener 节点被添加/探活
- **THEN** `meta_json.features` MUST 含 `lateral_v1`
- **AND** `extra.lateral.protocol` MUST 为 `xt-lateral/v1`
- **AND** 台账 MUST 保存该特征供前端判定

#### Scenario: 旧节点无特征

- **WHEN** 旧 listener 节点未声明 `lateral_v1`
- **THEN** master MUST 在创建入口提示节点未升级
- **AND** MUST NOT 调用四个可选方法以外的编排路径

#### Scenario: 特征与清单一致

- **WHEN** 节点声明 `lateral_v1` 但能力清单声明了 `host.lateral.create`
- **THEN** 清单校验 MUST 要求节点实际实现 `CreateLateralLink`
- **AND** 声明与实现不一致时 SDK MUST 拒绝启动
