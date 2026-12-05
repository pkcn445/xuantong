# Design

本文件是本次变更的**唯一实现契约**：RPC 字段号、0xB5 六段格式、HTTP 接口、TOP 图 JSON、编排状态机与前端交互都以本文为准。实现与本文冲突时以本文为准并回写本文。

## 1. 端口模型（req 1）

- 节点不再要求部署期给每条转发预留端口：`forward_bind`（默认 `0.0.0.0`）与可选 `port_min/port_max` 只约束「允许绑定的范围」。`port_min/port_max` 缺省 `20000/60000`，配置里显式给出时沿用（存量配置 30000–30009 会沿用，需在部署时放宽）。
- `ProbePort` 语义：
  - `port=0`：从节点内单调游标开始，跳过 `port_min..port_max` 中已被 active 转发表占用的端口、节点自身端口（gRPC/数据面）与「实际 Listen 失败」的端口，返回第一个可绑定端口；游标回绕。**探测即试绑**：在 `forward_bind` 上 `net.Listen("tcp", bind:port)` 成功后立即 `Close`（不启用 SO_REUSEADDR），再关闭；创建转发时仍以真实绑定结果为准（探测与创建之间存在竞态，创建失败仍回 bind_error 可读原因）。
  - `port>0`：检查该端口是否可用：越界、节点保留端口、已有转发占用、试绑失败均 `available=false` + `reason`。**不得**为检查而长期占用端口。
  - 应答带 `port_min/port_max`，前端据此提示区间。
- 前端交互：弹窗选定代理节点后自动调 `recommend` 填端口；用户改动输入框**失焦（blur）时**调 `check`；不可用显示行内红色提示并禁用「创建」；提交前再校验一次。端口输入框旁提供「重新推荐」按钮。

## 2. 转发模式矩阵（req 2 / req 4）

`CreateForwardReq` 新增三个 additive 字段：

| 字段 | 值 | 语义 |
|---|---|---|
| `mode` (12) | `port` / `socks5` | 目标模式：固定目标 / RFC1928 动态目标 |
| `exit_mode` (13) | `beacon` / `worker` / `upstream` | 出口：后门（缺省）/ 代理节点本机 / 上游互联通道 |
| `upstream_link_id` (14) | string | `exit_mode=upstream` 时必填 |
| `relay_transport` (15) | `direct` / `lateral` | 0xB5 数据面传输：后门直拨（缺省）/ 经横向链路中转（仅 `exit_mode=beacon` 且主机为内网叶子时由 master 置位） |

约束（worker 与 master 双侧校验，fail-closed）：
- `mode=socks5` 时 `exit_mode` 可以是 `beacon` / `worker` / `upstream` 三者之一：beacon=每个 CONNECT 经控制帧下发动态目标；worker=代理节点本机拨号；upstream=每个 CONNECT 经上游互联通道的 SOCKS5 出口转发（多级接力）。`mode=socks5` 且 `exit_mode=beacon` 时 0xB5 任务目标段写 `-`（后门不使用固定目标）。
- `exit_mode=worker`：不要求 `host_id`/`listener_worker`，转发完全由代理节点本机拨号（这是跨 worker 接力与 TOP 编排的「节点自身出口」）。
- `exit_mode=upstream`：不要求主机；worker 对每条外部连接建立到上游的 SOCKS5 客户端，`CONNECT` 目标为转发目标（`mode=port`）或客户端 SOCKS5 请求的目标（`mode=socks5`）。
- `relay_transport=lateral` 只允许与 `exit_mode=beacon` 组合；`exit_mode=worker/upstream` 时忽略该字段（数据面不经后门）。
- `mode=port` 且 `exit_mode=beacon`：行为与存量完全一致（4 段 0xB5 兼容路径改写为 6 段后两段缺省）。存量记录迁移时补 `mode=port`、`exit_mode=beacon`。

`ForwardMsg` 新增 additive 字段：`mode`(21)、`exit_mode`(22)、`upstream_link_id`(23)、`upstream_link_name`(24)、`socks5`(25 bool，是否 SOCKS5 监听)。列表不回显任何凭据。

### SOCKS5 监听口细节（mode=socks5，exit_mode=beacon/worker）

- 认证：支持 RFC 1929 用户名/口令。`username = forward_id`，`password = 该转发的外部客户端凭据`；也接受「无认证」（`0x00`），但仅当来源 IP 已通过既有 `/<route_path>/auth` 换票接口持有有效票据（与固定转发同一套票据机制）。两种方式任一通过即放行；都不过 → 方法选择回 `0xFF` 并关闭。
- 命令：仅 `CONNECT`（0x01）；`BIND`/`UDP ASSOCIATE` 回 `0x07 Command not supported`。地址类型支持 IPv4(0x01)/域名(0x03)/IPv6(0x04)；域名长度 1–255。
- CONNECT 流程（exit_mode=beacon）：登记 pending（含目标串）→ 控制帧 `open|<token>|<stream_key>|<target>` → 等待数据 WS 配对成功（≤10s）→ 回 SOCKS5 成功应答（`VER=5,REP=0,RSV=0,ATYP=1,BND.ADDR=0.0.0.0,BND.PORT=0`）→ 双向转发。后门 `error|token|reason` 或超时 → 回 `REP=0x05`（Connection refused）/`0x06`（TTL expired）并关闭。
- CONNECT 流程（exit_mode=worker）：worker 本机 `net.Dial` 目标（≤10s），成功即回成功应答，失败回 `0x05`。
- CONNECT 流程（exit_mode=upstream）：worker 向上游 SOCKS5 发 CONNECT（带上游凭据），把上游应答的 REP 原样回给客户端后转发。
- 固定转发（mode=port）的监听口仍保持裸 TCP 透明 + 源 IP 票据，不识别 SOCKS5（避免误伤任意 TCP 协议）。

## 3. 0xB5 六段内容与后门协议（req 2 / req 3）

任务内容（master 拼装）：

```
<代理节点控制ws地址>|<16位转发key>|<目标地址或 ->|<转发ID>|<mode:port|socks5>|<transport:direct|lateral>
```

- 第 5/6 段在 `port/direct` 时可省略（旧格式四段）；**master 生成的任务内容统一写满六段**（`port|direct` 也写），旧后门用 `SplitN(...,4)` 解析时第 4 段会变成 `转发ID|mode|transport`，该值只用于进程内去重与日志、不影响行为；旧 worker 的 `GetForwardTask` 仍可能返回四段，master 原样下发。
- `socks5` 时第 3 段为 `-`；后门在收到 `open|<token>|<stream_key>|<target>` 时以第 4 段的目标建立 TCP（动态目标），缺失则回落第 3 段（兼容固定）。控制帧 `open` 的布局：固定模式保持 `open|token|stream_key`（协商 cipher v3 时第 4 段追加 cipherVer）；SOCKS5 模式 `open|token|stream_key|<target>`（协商 v3 时第 5 段追加 cipherVer）——target 恒第 4 段、cipherVer 可选第 5 段，后门按 0xB5 第 5 段 `mode` 解释第 4 段。
- `transport=lateral`：后门用横向链路 `link.OpenStream(PurposeConnect, host:port)` 获得字节流代替 `net.Dial`，控制 WS 与数据 WS 都经该字节流。控制 ws 地址的 host:port 与路径照常；以 gorilla `Dialer.NetDial` 提供连接。每次控制/数据 WS 各开一条 `OPEN(connect)` 流；流打开失败视为该隧道不可用并按既有重连策略处理（经链路的重连间隔 5s，永久错误退出）。
- 后门 caps：`proxy_socks_v1`（能解析动态目标）、`proxy_relay_v1`（能用横向链路 OPEN(connect)）。master 在创建前校验：
  - `mode=socks5` → 主机 caps 必须含 `proxy_socks_v1`；
  - `relay_transport=lateral` → 主机 caps 必须含 `proxy_relay_v1`，且主机必须是内网叶子（`lateral.parent_host_id` 非空）；
  - 代理节点 features 必须含 `proxy_stream_key_v1`。
- 控制帧 `cipher|`、`ready|`、`error|`、`open|`、fin 哨兵与数据帧密钥机制不变。

## 4. 代理 worker 互联通道（req 4）

`UpstreamLink`（proxy_worker.db 新表 `proxy_upstream`）字段：`id`(master UUID)、`name`、`peer_addr`、`peer_forward_id`、`username`、`password_cipher`（AES，用节点 `keys.local_key` 加密）、`status`(active/error)、`last_error`、`created_by`、`created_at`、`remark`、累计流量（运行期）。

- 创建流程由 master 编排：
  1. 在**上游** worker B 上创建一条 `mode=socks5, exit_mode=worker` 的转发（端口由 B 的 `ProbePort` 推荐；`listener_worker`/`host_id` 空；目标段 `-`），拿到 `public_addr`、`forward_id` 与一次性 `client_key`。
  2. 在**下游** worker A 上 `CreateUpstreamLink`，携带 `peer_addr=B 的 public_addr`、`peer_forward_id`、`username=forward_id`、`password=client_key`。A 加密落库，并用一次 SOCKS5 握手 + CONNECT 到一个探测目标验证可用（失败则回滚：删除 B 上的转发与 A 的链路记录）。
  3. 返回链路元数据；**凭据不出现在任何响应/日志里**。
- 删除流程：A `RemoveUpstreamLink` 后 master 再删除 B 上的转发（失败可人工清理，错误信息给出 forward_id）。
- 数据面：A 对 `exit_mode=upstream` 的每条外部连接（或每个 SOCKS5 CONNECT）建立到 `peer_addr` 的 SOCKS5 客户端，完成认证后 `CONNECT` 目标；把上游应答原样回报给本地客户端（fixed 转发时上游失败即关闭本地连接）。多级接力 = 上游转发本身也配置了 `exit_mode=upstream`（B→C）。链路带简单健康状态：最近一次成功/失败时间、last_error。
- 列表：`ListUpstreamLinks` 返回元数据与状态，**不返回密码/username 以外的凭据明文**；username 可展示（即 peer_forward_id），password 永不回显。

## 5. 横向中继接入代理（req 3，补齐既有横向规格）

- `sdk/lateral`：
  - `Link` 新增 `SetConnectHandler(func(target string) (io.ReadWriteCloser, error))` 与 `SetRelayHandler(func(linkID string) (io.ReadWriteCloser, error))`；`dispatch` 的 `frameOpen` 按 purpose 分派：`PurposeControl` 走既有 accept 队列；`PurposeConnect` 调 connect handler；`PurposeRelay` 调 relay handler。处理器返回 nil/err → 回 `OPEN_ERR`（`CodeTargetDenied` 或可读原因），不回 PROTOCOL_ERROR。
  - `OPEN_OK` 必须在 handler 返回后发送；relay 的 handler 返回后由监听器侧继续跑子链路握手。
- 监听器 `internal/httpworker/lateral`：
  - `attachRelay`（ws 形态，既有）后给 link 设置 `SetConnectHandler`：仅当 `lateral.relay.enabled=true` 且目标命中 `allow` 白名单（`CIDR`、`CIDR:port范围`、`host:port`、`host:port范围`）时 `net.DialTimeout(10s)`，成功后双向 `io.Copy`；同时执行 `max_streams` 与 `max_bytes_per_stream` 上限（超限回 OPEN_ERR 并审计）。目标必须是白名单命中地址，不做任意 CONNECT/SOCKS/UDP。
  - `streamListener.Accept` 识别 `PurposeRelay`：把 stream 从 HTTP 控制面剥离，交给 `attachRelayStream(linkID, stream)` → 以该 stream 为字节流起 `sdklateral.NewServer` 子链路会话（语义同 attachRelay，状态机/台账/HTTP handler 复用）。HTTP 控制面只接收 `PurposeControl` 流。
  - `GetTask`：父级主机自身是内网叶子（其台账 `lateral_json.parent_host_id` 非空）时返回 `stream` 形式：`xtl1|stream|-|<child_link_id>|<transport>|<direction>|<parent_addr>|<timeout>|<retry>`（第 3 段 relay_ws 占位 `-`，不含 relay_key）；否则维持既有 ws 形式。
- 后门 `relay.go`：解析 `xtl1|<form>`；`form=stream` 时用 `ensureLateralLink().OpenStream(PurposeRelay, childLinkID)` 作为中继通道，再拨/听叶子传输并双向 copy（不做解析/AEAD）。`form=ws` 保持现状。
- 多级：叶子 L2 的父级 L1 也是叶子时，L1 用自己的上行 link `OPEN(relay, L2_link_id)`；监听器在 L1 的 link 上接受该 relay 流并为 L2 建立子链路会话。L2 的 HTTP 与 `OPEN(connect)` 因此可达监听器，代理隧道经 L2→L1→监听器→代理节点（链路上每个父级只搬字节）。
- 配置：`lateral.relay.allow` 为字符串数组；解析支持 `CIDR`、`CIDR:port`、`host:port`、`host:portStart-portEnd`、`*:port`。部署时把代理节点 `public_addr` 的 host:port 加入 allow；master 创建 lateral 传输入口时，若上游中继能力不可判断则照常下发，由后门回报失败（可读原因），不静默改直连。

## 6. TOP 数据模型与 HTTP API（req 5 / req 6）

### 6.1 图数据（只读视图 + 草稿）

`POST /api/v1/c2/proxy/top/graph`（`proxy:view`，body `{worker}` 可空=全部在线代理节点）

```json
{
  "workers": [{"name":"proxy-final","public_addr":"192.168.178.155:27006","online":true}],
  "nodes": [
    {"id":"w:proxy-final","kind":"worker","worker":"proxy-final","name":"proxy-final",
     "x":100,"y":200,"meta":{"public_addr":"192.168.178.155:27006","port_min":20000,"port_max":60000}},
    {"id":"h:<host_id>","kind":"host","host_id":"...","worker":"proxy-final","name":"WIN7-TEST",
     "x":420,"y":120,
     "meta":{"os":"windows","local_ip":"192.168.178.162","egress_ip":"192.168.178.162",
             "listener":"http-final","forward_id":"...","listen_port":30001,"mode":"port",
             "exit_mode":"beacon","status":"forwarding","relay":"direct","lateral_depth":1}},
    {"id":"h:<child_host_id>","kind":"host",...,"meta":{"lateral_parent":"<host_id>","lateral_depth":2}},
    {"id":"plan:<uuid>","kind":"host",...,"meta":{"planned":true}}
  ],
  "edges": [
    {"id":"e:...","from":"w:proxy-final","to":"h:<host_id>","kind":"attach",
     "status":"active","label":"30001 → 127.0.0.1:3389"},
    {"id":"e:...","from":"h:<parent>","to":"h:<child>","kind":"lateral","status":"active"},
    {"id":"e:...","from":"h:A","to":"h:B","kind":"probe","planned":true,
     "probe_target":"192.168.178.162:445","status":"pending"}
  ],
  "unproxied_hosts": [{"host_id":"...","hostname":"...","local_ip":"...","remote_ip":"...",
                       "os":"windows","listener":"http-final","online":true,"lateral_parent":""}],
  "plan": {"id":"...","status":"draft","graph":{...},"progress":{...},"error":""},
  "stats": {"workers":1,"hosts":2,"proxied":1,"unproxied":3,"socks5":1}
}
```

- 已建立代理的主机节点与边来自**真实台账**：每个 active/forwarding 转发生成一条 `worker→host` 的 `attach` 边（label 展示监听口与目标/模式）；内网叶子与其父级生成 `lateral` 边。
- 草稿节点（从左侧拖入但还未建转发的）`meta.planned=true`，x/y 来自草稿；用户建立的计划边 `kind=probe`，带 `probe_target`（默认取两端主机本地 IP + 平台默认端口：windows 445、linux 22、其他 445）。
- 左侧 `unproxied_hosts`：所有在线且没有 active 转发、也不是内网叶子子级（可选显示）的主机。
- **计划元素的执行态来自 plan.progress**：草稿节点/边本身不带运行结果，`/c2/proxy/top/graph`
  合并时按 step 的 `ref` 把节点的 `meta.status`、边的 `status/error` 填充（failed → 红色失败边，running →
  流动动画，success → 成功色）。执行成功后同一台主机的 planned 节点若已有真实 `h:<host_id>`
  节点，则去重合并并把计划边端点重映射到真实节点，失败原因必须保留（否则失败红边会消失）。
  边状态词表：`active`（真实链路在线）/ `pending` / `running` / `success` / `failed` / `closed`；
  真实 attach 边的状态由代理节点上报的 `forwarding|waiting` 与 `control_connected` 归一。

### 6.2 草稿保存 / 执行 / 状态 / 中止 / 恢复

- `POST /c2/proxy/top/plan/save`（`proxy:op`）：body `{worker, name, graph:{nodes,edges}}` → 落草稿（仅允许状态 `draft|failed|aborted`；`running` 时拒绝）。保存前校验节点/边形状、x/y、目标格式、无重复 id、边两端存在于目标图。
- `POST /c2/proxy/top/run`（`proxy:danger`）：校验草稿非空、主机在线、无环（有向图按边方向允许 A→B 与 B→A 吗？**禁止同向重复与自环**，允许双向两条不同边）。生成 run 快照（执行前图 + 将创建资源清单）→ 状态 `running` → 后台 goroutine 按拓扑序串行执行。立即返回 `{plan_id,status:"running"}`。
- `POST /c2/proxy/top/status`（`proxy:view`）：返回 plan 状态、progress（每节点/边状态、rtt、错误、资源 id）、error。前端 1.5s 轮询。
- `POST /c2/proxy/top/abort`（`proxy:danger`）：把任务置 `aborted`，取消剩余步骤，关闭本次已创建的转发/互联通道（尽力），恢复执行前图（与 restore 语义相同）。运行中的步骤检查取消信号；网络调用带短超时。
- `POST /c2/proxy/top/restore`（`proxy:danger`）：删除本次执行创建的转发与互联通道，图恢复为执行前快照，状态 `draft`。成功/失败后都可调用（失败后主要用途）。
- 执行中（`running`）`plan/save`、`graph` 的编辑类操作一律业务失败「编排任务执行中，不可修改（请先终止任务）」。

### 6.3 执行语义（固定顺序）

1. **规划**：按图节点分区：
   - worker 节点：代理节点，执行前必在线；
   - host 节点（已建代理，`meta.forward_id` 非空，状态 forwarding/waiting）：只需等待隧道（waiting 则下发重发/等待，超时 15s）；
   - host 节点（planned）：在上游/所属 worker 上创建 `mode=socks5, exit_mode=beacon`（内网叶子自动 `relay_transport=lateral`；平台/能力不满足则失败）转发，端口用推荐值，`listener_worker`/`host_id` 来自主机台账，下发 0xB5，等待 `control_connected`（≤20s）；
   - 边的 `probe`/`lateral`/`attach` 见下。
2. **建链**（拓扑序）：`worker→planned host` 边与 host 创建绑定（host 的 worker 归属由节点决定；若边指向的 worker 与节点所属 worker 不同，用互联通道：先建立两 worker 间 upstream link 再在目标 worker 上建 host 转发 —— 本期简化为：**host 节点归属由其现有转发/台账推断，跨 worker 的 host→host 边通过上游代理链探测**，不自动建跨 worker 转发）。
3. **探测边**：`host→host` 计划边通过源节点的 SOCKS5 出口探测目标（worker 调 `ProbeForwardTarget`：`forward_id=源节点转发`、`target=目标主机 local_ip:probe_port`、`timeout_ms=8000`）；`worker→worker` 边（若用户显式画）通过已存在的 upstream link 做 SOCKS5 握手探测（`ProbeForwardTarget` 不允许时降级为 gRPC GetStatus 连通性 + upstream link 状态，不视为失败依据）。成功记录 rtt，失败 → 边 `failed` + 可读 error。
4. **失败处理**：任一步失败 → 该节点/边 `failed`，任务状态 `failed`，error 为第一处失败原因；**立即终止**（不执行剩余步骤），已建资源保留在 progress 里供 restore；前端该边红色 + 抖动动画。
5. **成功**：全部步骤成功 → `success`，保留资源；图进入正式态（下一次 graph 拉取会把建成的转发显示为真实链路）。
6. **并发**：串行执行，避免端口/隧道竞争；每步有超时；任务 goroutine 与请求 handler 解耦，状态落 master.db。

## 7. 前端交互与视觉规范（req 5 / 6 / 7）

- 代理管理页 Tab：「端口转发」（现有列表 + SOCKS5/固定目标/出口列 + 新建弹窗）、「代理 TOP」。TOP Tab 页头工具条：代理节点筛选（全部/单节点）、刷新、自动刷新、保存草稿、执行编排、终止任务、恢复改动前 TOP；统计徽标（节点/主机/已代理/未代理/SOCKS5/链路）。
- TOP 布局：左侧 300px「未建代理主机」列表（搜索、平台标签、本地/出口 IP、悬停「拖入画布」提示）；右侧画布铺满。画布支持：拖入（HTML5 DnD）、节点自由拖动（pointer events，网格吸附 8px）、从节点右侧输出端口拖线到目标节点左侧输入端口建边（拖线时显示虚线），点击边选中后 Delete 删除（计划边才可删）、画布空白处双击取消选中、滚轮缩放/空格拖拽平移（可选，先做适配视图）。
- 节点渲染：内联 SVG 等距 3D 图标 + 名称 + 主 IP 徽标（`local_ip`）+ 出口 IP + 状态角标；worker 节点显示 public_addr 与端口区间；SOCKS5 出口显示 `SOCKS5` 标签；失败节点红色描边 + 抖动。
- 边渲染：SVG 贝塞尔；状态色：active 绿（带流动 dash 动画）、pending 灰虚线、running 蓝流动、failed 红（加粗 + 抖动 + 端点脉冲）、success 绿常亮；边中部标签展示端口/目标/模式；hover 显示详情 tooltip。
- 执行态：running 时画布只读（cursor not-allowed、拖拽/连线禁用、显示锁定横幅）；顶部进度条与步骤列表（节点/边逐条状态）；失败弹出结果面板（失败边、原因、「修改编排」「恢复改动前 TOP」「关闭」）；`aborted/success` 后解锁。
- 视觉沿用深色控制台变量（`--c2-*`）；图标与动画全部内联 SVG/CSS，不引新依赖。

## 8. 安全、审计与凭据卫生

- 新路由权限：`top/graph`、`link/list`、`top/status`、`port/recommend`、`port/check` = `proxy:view`；`top/plan/save` = `proxy:op`；`top/run`、`top/abort`、`top/restore`、`link/create`、`link/remove`、`create/remove/redispatch` = `proxy:danger`。
- 审计 action 复用/新增：`proxy_forward_create/close/remove/remark/redispatch` 沿用；新增 `proxy_link_create`、`proxy_link_remove`、`proxy_top_save`、`proxy_top_run`、`proxy_top_abort`、`proxy_top_restore`。审计只记节点/主机/端口/目标/链路 id，绝不记 client_key/password/access_key/控制 WS。
- 0xB5 六段脱敏：`pkg/taskredact` 对 0xB5 保持「前两段 ws/key 掩码，第 3–6 段保留」（第 5/6 段是枚举值）；新增任务内容不含凭据。
- `ProbePort`/`ProbeForwardTarget`/`ListUpstreamLinks` 的应答不得含凭据；`CreateUpstreamLink` 请求中的 password 不落审计、不写系统日志；proxy_worker 系统日志只记链路 id 与状态。
- 前端不持久化 password/client_key；创建互联通道后不展示凭据（一次性下发、只在 worker 与上游节点之间流转）。

## 9. 兼容性与迁移

- proto 只增不改；旧 master 调新 worker 正常，新 master 调旧 worker 时新 RPC 走 `CallProxyOptional`，`UNIMPLEMENTED` → 可读错误「代理节点未升级」。
- DB 迁移：`proxy_forward` 新增列 `mode`、`exit_mode`、`upstream_link_id`、`relay_transport`（缺省 `port/beacon//direct`）；新增表 `proxy_upstream`（worker 库）与 `proxy_top_plan`（master 库）。GORM AutoMigrate 幂等。
- 旧四段 0xB5 任务：新后门按缺省 `port/direct` 解析；旧后门收到六段时忽略第 5/6 段（其解析沿用 `SplitN(...,4)` 后的 target/id 不变）——新 master 对无新 caps 的旧后门仍只下发四段。

## 10. Non-Goals

见 proposal.md。另：不做编排的 DAG 并行调度、不做执行历史列表（只保留当前 plan）、不做多用户协同编辑（后保存者覆盖，执行中锁定）。
