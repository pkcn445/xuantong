# Spec Delta

## ADDED Requirements

### Requirement: 横向链路任务 0xB6 与 0xB7

`0xB6`（`LATERAL_LINK`）MUST 由 master 在操作员「启动链路/重新下发」时下发，内容 MUST 为以下两种之一：

```
xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
xtl1|stream|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
```

`0xB7`（`LATERAL_UNLINK`）内容 MUST 仅为 `link_id`。`0xB6` 的 `relay_key` MUST 为 64 位十六进制（32 字节）per-link 密钥；`link_id` MUST 为 32 位十六进制；`transport` MUST 为 `smb`/`tcp`；`direction` MUST 为 `bind`/`reverse`；`connect_timeout`/`retry_interval` 为秒，缺省 600/5。`http_bind_worker` MUST 只排队与送达，MUST NOT 解析、改写或消费其中任何字段。

`0xB6`/`0xB7` 的内容由监听器节点在 `GetLateralTask` 中拼装（因为含 per-link `relay_key`），master MUST 原样 `SendCommand`、MUST NOT 解析或改写。这是既有 `GetForwardTask`（0xB5 重新下发）模式的延续，不改变「0xA1–0xB5 由 master 拼装」的语义。

父级后门收到 0xB6 后 MUST 校验内容、以 `link_id` 去重、先建立中继（`ws` 或 `stream`）再拨/听叶子传输，并只做字节 copy；MUST NOT 解析 `xt-lateral/v1` 帧、MUST NOT 持有 `link_key`。收到 0xB7 MUST 关闭中继与叶子传输并幂等清理。结果 MUST NOT 含 `relay_key`。

未声明 `lateral_parent_v1` 的存量后门收到 0xB6/0xB7 MUST 回报「不支持该功能」并继续按心跳运行；master MUST 只向声明该能力的在线父级下发。

#### Scenario: 下发 ws 形式

- **WHEN** master 向声明 `lateral_parent_v1` 的父级下发 `xtl1|ws|…` 的 0xB6
- **THEN** `http_bind_worker` MUST 原样入队并送达
- **AND** 父级 MUST 先连中继、再拨/听叶子地址、再开始字节 copy

#### Scenario: 下发 stream 形式

- **WHEN** 父级本身是内网叶子且声明 `lateral_multi_hop_v1`，master 下发 `xtl1|stream|…` 的 0xB6
- **THEN** 父级 MUST 在自己上行链路上 `OPEN(relay, link_id)` 并等待 `OPEN_OK`
- **AND** MUST NOT 要求 `relay_key` 或建立新的监听端口

#### Scenario: 重复任务去重

- **WHEN** 同一 `link_id` 的中继已在父级运行，又收到一条 0xB6
- **THEN** 父级 MUST 回报「链路任务已在运行」
- **AND** MUST NOT 建立第二条中继

#### Scenario: 旧后门降级

- **WHEN** 未声明 `lateral_parent_v1` 的旧后门收到 0xB6 或 0xB7
- **THEN** 它 MUST 回报「不支持该功能」并继续心跳
- **AND** MUST NOT 关闭进程或中断已有任务

### Requirement: 横向能力标识与下发门控

后门 MUST 在上报的 `caps` 中使用以下横向能力标识：

| 标识 | 含义 |
|---|---|
| `lateral_parent_v1` | 能执行 0xB6/0xB7 中继（含 `ws` 载体） |
| `lateral_leaf_v1` | 能作为内网叶子运行（链路客户端） |
| `lateral_smb_v1` | 支持 SMB 命名管道 `bind` |
| `lateral_smb_reverse_v1` | 支持 SMB `reverse`（可选） |
| `lateral_tcp_v1` | 支持 TCP `bind`/`reverse` |
| `lateral_relay_v1` | 支持 `OPEN(connect)` 数据面中转 |
| `lateral_multi_hop_v1` | 支持 `OPEN(relay)` 与作为下层父级 |

master MUST 只向同时在线且 `caps` 含 `lateral_parent_v1` 与对应传输标识的主机下发 0xB6；MUST 只对声明 `lateral_leaf_v1` 的载荷创建链路。未上报 `caps` 的旧后门 MUST 视为不具备全部横向能力。节点 MUST 把 `caps` 落库并经 `GetHostInfo` 透出；旧 worker 未上报时 master MUST NOT 据此下发 0xB6。

#### Scenario: 能力齐全才可作父级

- **WHEN** 主机在线且 `caps` 同时含 `lateral_parent_v1` 与 `lateral_smb_v1`
- **THEN** master MUST 允许对其创建 SMB 父级链路
- **AND** MUST 在创建前校验目标平台为 Windows

#### Scenario: 缺少传输能力

- **WHEN** 父级只声明 `lateral_parent_v1` 而没有 `lateral_smb_v1`
- **THEN** master MUST 拒绝 `transport=smb` 的创建请求
- **AND** MUST 允许其声明支持的 TCP 传输（若能力齐全）

#### Scenario: 旧后门无 caps

- **WHEN** 未上报 `caps` 的旧后门在线
- **THEN** master MUST NOT 向其下发 0xB6/0xB7
- **AND** MUST 在创建入口给出「需重新编译部署」原因

### Requirement: 横向链路不改变控制面与数据面路由形状

横向链路 MUST NOT 改变控制面 6 条路由的条数、下标语义或数据面 7 条路由的条数、下标语义。本要求所说的「控制面路由」指后门编译配置里的 `API[6]` 数组；监听器节点自身的运维/中继 HTTP 端点不属于后门控制面路由，MUST NOT 写入 `API[]`。链路中继端点 MUST 是监听器节点控制面 HTTP(S) 服务上的独立随机路径，MUST NOT 占用 `API[]` 的任何下标，MUST NOT 复用 `API[4]` 预留槽位，MUST NOT 出现在后门编译配置的 `API[6]`/`RAPI[7]` 数组中。叶子载荷 MUST 继续使用与直连载荷相同的 `API[6]` 与 `RAPI[7]`；控制面请求 MUST 继续走 `API[0..5]`，数据面继续走 `RAPI[0..6]`。

`0xA1`–`0xB5` 的内容格式、任务结果 `(host_id, token)` 匹配、路由前缀与路由条数校验 MUST 保持不变；新增 `0xB6`/`0xB7` MUST NOT 改变既有任务类型的任何语义。

#### Scenario: 叶子载荷路由不变

- **WHEN** 监听器节点编译一份横向叶子载荷
- **THEN** 产物配置中的 `API` MUST 仍为 6 项、`RAPI` MUST 仍为 7 项
- **AND** 下标含义 MUST 与直连载荷一致

#### Scenario: 中继端点不占下标

- **WHEN** 监听器节点挂载横向中继端点
- **THEN** 该端点 MUST 使用独立随机路径
- **AND** `API[4]` MUST 仍为未挂载的预留槽位
- **AND** 控制面路由条数 MUST 仍为 6

#### Scenario: 既有任务不受影响

- **WHEN** master 在支持横向链路的节点上下发 0xA1/0xA5/0xB3/0xB5
- **THEN** 内容格式与结果匹配 MUST 与升级前一致
- **AND** MUST NOT 因横向能力改变任务类型码或队列顺序
