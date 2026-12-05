---
id: lateral
type: project
title: 横向链路扩展
---

# 项目提示词：横向链路扩展（`xt-lateral/v1`）

> 前置：本项目是**在监听器节点上增加能力**，不是从零实现一套 RPC。开始前应已完成（或并行完成）`worker-listener` 项目，且实现 `Builder`（叶子载荷必须由本节点编译）。

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目；确认监听器项目已具备 `builder` 功能包。
- 横向链路横跨「监听器节点 + 叶子 beacon + SDK 协议包」，**建议拆成两个阶段**：先监听器侧 RPC/中继/台账，再叶子 beacon 的链路接入。
- 规范以 [`spec/lateral-movement.md`](../../spec/lateral-movement.md)（15 章）为准；本文件只给实施路径与验收清单。
- 动手前向开发者复述：4 个可选 RPC、中继端点、密钥派生、叶子载荷、拓扑元数据、投递自动化是否在范围内；确认后开始。

## 1. 目标与交付物

为监听器节点增加横向链路能力：

- 实现 `listenerworker.LateralProvider`（4 个可选方法）并声明 `lateral_v1`（同时必须实现 `Builder`，声明 `builder_v1`）；
- 在本节点控制面挂载随机路径的中继端点，把父级后门的中继 WS 与叶子链路字节流对接；
- 创建链路时编译**叶子载荷**（内嵌 per-link `link_key`、本节点公钥/beacon salt），经 `push_grants` 推文件节点；
- 维护链路台账，并把叶子主机的 `HostInfoMsg.lateral` 填好，让 master 的会话树/拓扑图正确呈现；
- 叶子侧用 [`sdk/lateral`](../../lateral/) 的 `Link.OpenStream` 把控制面协议跑在链路上。

交付物：监听器节点新增能力（源码/二进制）+ 叶子 beacon 构建产物 + 配置说明 + 验证记录（链路建立、叶子上线、拓扑边）。

## 2. 开工前必读

1. [`ai/master-contract.md`](../master-contract.md) —— master 如何编排 0xB6/0xB8、如何消费拓扑数据。
2. [`spec/lateral-movement.md`](../../spec/lateral-movement.md) —— 必读章节：
   - §5 链路协议（握手、密钥派生、帧、流控）；
   - §7 父级中继 0xB6/0xB7；
   - **§8 监听器节点行为**（中继端点、链路会话、密钥、配置）；
   - §9 master 编排契约；
   - **§10 SDK 契约**（`LateralProvider`、`sdk/lateral`）；
   - §13 一致性检查清单；
   - §14 投递自动化（0xB8，按需）；
   - §15 拓扑与投递视图。
3. [`spec/rpc/listenerworker.md`](../../spec/rpc/listenerworker.md) §4.5/§4.6。
4. [`spec/beacon-development.md`](../../spec/beacon-development.md) §9（beacon 侧义务）。
5. 功能包：`builder`（前置）。

## 3. 必须实现的契约

### 3.1 可选 RPC（`LateralProvider`）

| 方法 | 要点 |
|---|---|
| `CreateLateralLink` | 校验父级/参数 → 接收 `link_id` 并派生密钥 → 编译叶子载荷 → 经 `push_grants` 推文件节点 → 落 link（pending）→ 返回产物元数据与地址；请求必须带文件节点信息与 `push_grants` |
| `RevokeLateralLink` | 关闭中继与链路会话、link 置 closed、幂等；`purge=true` 且已 closed/expired 才删除记录；对 active/pending 拒绝 purge |
| `ListLateralLinks` | 按父级/状态列举；**不得返回任何密钥**（`link_key`/`relay_key`/凭据） |
| `GetLateralTask` | 对 pending/offline 的 link 返回 0xB6 内容（含 relay_key）；已连接/closed/expired 返回业务失败 |

未实现时 4 个方法必须回 `UNIMPLEMENTED`；实现后 `features` 必须含 `lateral_v1`，且 `meta_json.extra.lateral.protocol = "xt-lateral/v1"`。开启 `lateral.relay` 白名单中继时还必须声明 `lateral_relay_v1`（见 §3.6）。

### 3.2 中继端点（§8.1）

- 在控制面同一 HTTP(S) 服务上挂载**随机路径**的 GET 端点（如 `/<随机前缀>/<uuid>`），不得占用或改变既有控制面路由。
- 请求头 `X-XT-Relay-Key` 与 `X-XT-Edge-Id`；常数时间比较 `relay_key`，并校验：link 存在、状态允许、`parent_host_id == edge_id`、该 link 没有已连接活跃中继（有则替换并回 4006 superseded）。
- 鉴权失败返回与未匹配路由相同的伪装响应（或 404），不得暴露「路径存在但 key 错」。
- WS 升级后清除 HTTP 继承的读写 deadline，改用链路 PING/PONG 与 90 秒空闲超时；单帧 ≤64 KiB、单链路缓冲 ≤1 MiB。
- 关闭码：4001 revoked / 4002 expired / 4003 mismatch / 4004 protocol·backpressure / 4005 shutting_down（可重试）/ 4006 superseded（永久退出）。

### 3.3 链路会话与虚连接（§8.2）

- 为每个 link 维护握手、AEAD、stream 表、窗口、状态机。
- stream 0 与每个 `OPEN(control)` stream 还原为 `net.Conn` 交给既有控制面协议 handler（Read/Write/Close/SetDeadline）。
- `alive` 首次成功时把 host 绑定 link；`HostInfoMsg.lateral` 按本地链路台账计算（不要让后门自报 parent/root/depth）。
- 虚拟连接 `RemoteAddr` 必须可区分（父级出口地址或 `lateral:<link_id>`）；按 IP 的握手限速要用它或对链路单独限速。
- 级联：host 移除、父级移除、链路撤销时关闭子链路，后代置 `orphaned`/离线，**不要静默删除后代 host 行**。
- 链路状态变化写本地 `lateral_link` 表；任何表/应答/日志都不得出现 `link_key`/`relay_key`。

### 3.4 密钥（§8.3）

```
link_key  = HMAC-SHA256(node_secret, "xt-lateral/v1/link-key"  || link_id)
relay_key = HMAC-SHA256(node_secret, "xt-lateral/v1/relay-key" || link_id)
```

- `node_secret` 是节点本地 32 字节秘密，不离开节点（内置实现复用 `keys.payload_secret`）。
- `link_key` 只出现在叶子载荷与节点内存/本地库；父级与 master 拿不到。
- `relay_key` 只给父级与 master（master 仅内存经手）；叶子拿不到。
- 轮换 `node_secret` 会使未撤销链路失效——必须在文档中声明。

### 3.5 配置（§8.4）

`config.json` 的 `lateral` 段（additive）：`enabled`、`route`（随机、重启复用）、`max_links`、`max_depth`、`max_streams`、`pending_ttl_seconds`、`offline_ttl_seconds`、`relay{enabled,allow,max_streams,max_bytes_per_stream}`。`relay.allow` 为空表示拒绝全部；超限以业务失败拒绝，不驱逐已有链路。

### 3.6 中继处理器与多级中继（§8.5）

- 监听器侧用 `sdk/lateral` 的 `Link.SetConnectHandler(func(target string) (io.ReadWriteCloser, error))` 实现叶子发起的 `OPEN(connect, target)` 数据面代拨；用 `SetRelayHandler(func(childLinkID string) (io.ReadWriteCloser, error))` 实现「父级自身也是内网叶子」时经 `OPEN(relay, child_link_id)` 的多级中继。
- 未设置处理器时 SDK 对 `OPEN(connect)` / `OPEN(relay)` 回 `OPEN_ERR(code=8)`（目标拒绝），链路本身继续可用——不要用协议错误代替。
- `relay.enabled=true` 时 `meta_json.features` 必须含 `lateral_relay_v1`；`relay.allow` 支持 `CIDR` / `CIDR:port` / `host:port` / `host:portStart-portEnd`，为空表示拒绝全部；非法条目必须在节点启动期被拒绝。
- 每个 `OPEN(connect)` 的放行/拒绝结果（目标、命中规则或原因）必须写节点本地审计；`OPEN(relay)` 流从 HTTP 控制面剥离后当作子链路会话（多级中继），不拨数据面目标、不设字节上限。

### 3.7 拓扑与投递视图（§15）

- 叶子主机上线时携带 `HostInfoMsg.lateral`（`sdk/lateral.HostLateral` 字段形状：link_id/parent_host_id/root_host_id/depth/transport/direction/parent_addr/state）。
- `state` 必须取 `sdk/lateral` 状态词表（`pending`/`active`/`offline`/`closed`/`expired`/`orphaned`），不得自造同义词。
- 不引入新 RPC：拓扑数据来自既有 `ListHosts` + `ListLateralLinks`。

## 4. 叶子 beacon 侧

- 叶子载荷由**父级所属的 listener worker** 编译（内嵌该节点的 RSA 公钥、beacon salt、per-link `link_key`）；master 不自行编译或跨节点拼装。
- 叶子用 `sdk/lateral`：`lateral.Dial` / `lateral.Listen` 建链路，`Link.OpenStream(purpose)` 返回 `net.Conn`，把原控制面协议跑在 stream 上即可。
- 父级后门 0xB6 是**笨管道**：中继 WS 与叶子传输之间双向 copy 字节，不解析 xt-lateral 帧、不持有 `link_key`；0xB7 停止对应中继。
- 叶子主机需要 `caps`：`lateral_leaf_v1`、`lateral_tcp_v1`/`lateral_smb_v1`（按传输）；父级需要 `lateral_parent_v1`。
- 投递自动化 0xB8（可选）：psexec（Windows 父级→Windows 目标）/ ssh（Linux 父级→Linux 目标）；凭据段 `pw:`/`token:`，结果绝不回显凭据/路由/sha256。

## 5. 实施步骤（每步可验收）

1. **RPC 骨架**：实现 `LateralProvider` 四个方法（先返回业务失败或空），声明 features，`workercheck` 不判缺失。
   - 验收：`workercheck` 对声明 `lateral_v1` 的节点调用 `ListLateralLinks` 返回空列表也算通过；方法缺失判不合规。
2. **密钥与台账**：`link_id` 解析、`link_key`/`relay_key` 派生、`lateral_link` 表、状态机、TTL。
   - 验收：单测覆盖派生、状态迁移、密钥不落日志。
3. **中继端点**：随机路径、双头鉴权、伪装响应、WS 升级、关闭码、帧/缓冲上限。
   - 验收：无 key/错 key 同形响应；正确 key + 错误 edge_id 被拒；同一 link 新中继替换旧连接。
4. **链路会话**：握手/AEAD/stream/窗口、stream0 虚连接、alive 绑定、RemoteAddr、级联。
   - 验收：用 `sdk/lateral` 叶子模拟器建立链路并通过 stream 跑一次控制面请求。
5. **叶子载荷编译**：CreateLateralLink 编译叶子（内嵌 link_key）→ push_grants 推送 → 返回产物元数据。
   - 验收：文件节点出现叶子产物；sha256 正确；manual 投递后叶子经链路回连。
6. **拓扑**：叶子主机 `lateral` 元数据、`ListLateralLinks`、状态词表、孤儿处理。
   - 验收：master 会话树显示内网层级；拓扑图出现边（pending 虚线 → active 实线）。
7. **（可选）投递自动化 0xB8**：技术矩阵、凭据解析、cleanup、结果脱敏。
   - 验收：Linux ssh 实机投递一次；Windows psexec 实机投递一次（或明确记录未验证原因）。
8. **收尾**：`go test ./lateral/ ./listenerworker/`、`workercheck`、§13 清单逐项、验证记录。

## 6. 验收清单（对应规范 §13）

- [ ] `features` 含 `lateral_v1`，`extra.lateral.protocol = xt-lateral/v1`；开通中继时含 `lateral_relay_v1`；
- [ ] `CreateLateralLink` 对非法 transport/direction/address/平台返回 `ok=false`；
- [ ] `GetLateralTask` 只对 pending/offline 返回内容；已连接/closed 返回业务失败；
- [ ] `ListLateralLinks` 不含 `link_key`/`relay_key`；
- [ ] 中继端点无 key/错 key 伪装响应；正确 key + 错误 edge_id 被拒；
- [ ] 叶子载荷含 link_id/link_key，控制面 scheme 与直连一致，直连回落关闭；
- [ ] 父级 0xB6 只做字节泵，结果不含敏感材料；
- [ ] host 的 `lateral` 字段重连后保持不变；父级移除后后代变 `orphaned`；
- [ ] 0xB6 落库/展示的 `relay_key` 为 `***`；
- [ ] 数据面中转默认拒绝，白名单外目标返回 `OPEN_ERR` code=8（如实现 relay）；
- [ ] 未设置 `SetConnectHandler`/`SetRelayHandler` 时 `OPEN(connect)`/`OPEN(relay)` 回 code=8 而不是协议错误；`OPEN(relay)` 多级中继可用（父级本身是内网叶子时）；
- [ ] `cd sdk && make check` 通过。

## 7. 常见错误

- 未实现 `Builder` 就想声明 `lateral_v1`（SDK 启动期应拒绝：叶子载荷必须由本节点编译）。
- `link_key` 出现在 master 可见的应答/日志/任务内容里；父级或 master 能拿到 `link_key`。
- 中继端点路径固定、可枚举，或错误 key 返回可区分状态码。
- 同一 link 允许两条活跃中继且不替换、不审计。
- 叶子主机 `parent_host_id`/`root_host_id`/`depth` 由后门自报，而不是节点按台账计算。
- 状态自造同义词（如 `disconnected`），导致拓扑无法归类。
- 父级移除后静默删除后代主机行（应保留并标 orphaned/离线）。
- 把 0xB6 的 relay_key 或 0xB8 的凭据明文写进任务结果/日志。
