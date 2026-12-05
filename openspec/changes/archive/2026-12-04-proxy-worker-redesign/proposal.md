# Proposal

## Why

当前代理 worker 的形态只有一种：**部署期先给节点划一段固定端口，操作员手工填一个端口号，转发目标是创建时写死的 host:port，出口只能是一台已上线后门的所在网络**。这条通路在真实红队场景里有四个结构性缺口：

- **端口要人肉管理。** 部署时得先想好 docker 端口映射或防火墙放行区间，创建时还要操作员自己避让占用端口；填错只有提交后才在 worker 侧报 bind_error，操作员要反复试错。节点明明知道自己哪些端口空闲，却没有任何接口把「推荐端口」告诉前端。
- **只有固定目标端口映射，没有 SOCKS5。** 拿到一条转发只能连一个死目标；穿透一个内网时，操作员想用浏览器/扫描器的 SOCKS5 客户端（curl --socks5、proxychains、frp）都不行，等于每次换目标都要重建一条转发，且每条转发都要重启一条后门隧道。
- **不出网后门用不了代理节点。** 横向链路把内网后门拉上线以后，它的 0xB5 代理隧道仍然是**由后门直接拨代理节点**的公网 WebSocket。不出网后门拨不出去，于是「内网主机 → 代理节点 → 外部工具」这条最有价值的链路实际不可用；多级横向（叶子下面再接叶子）更没有代理数据面的中转能力。
- **代理节点之间不能接力。** 两个代理 worker 分别位于两个网络时，操作员没有任何办法让「A 网络里的工具 → 代理节点 A → 代理节点 B → B 网络里的目标」成立；工作区里也没有地方把「现有代理连接关系 + 还没建代理的主机 + 计划中的连接」画成一张图，更谈不上把一张图变成可执行、可中止、可回滚的编排任务。

不做的后果：代理管理页停留在「手工填端口 + 固定映射」的手工作坊形态；SOCKS5、跨网段接力、内网后门代理全部缺失；每新增一条代理链路都要操作员记住一堆 IP/端口/主机归属，且没有任何「先编排、再执行、失败可回滚」的闭环。

## What Changes

- **端口动态探测（req 1）**：`ProxyWorkerService` 新增 `ProbePort`（`port=0` 推荐空闲端口；`port>0` 检查占用）。代理节点在自身 `forward_bind` 上真实 Listen 探测，避开节点自身端口与 active 转发；前端「新建转发」弹窗改为「选代理节点 → 自动推荐端口 → 用户可改 → 失焦即校验」，占用/越界即时提示并禁止提交。部署期不再需要为每条转发预留固定端口。
- **SOCKS5 动态代理（req 2）**：转发新增 `mode`：`port`（固定目标，兼容存量）/ `socks5`（RFC 1928 CONNECT 动态目标）。SOCKS5 监听口按转发独立绑定；外部客户端用「用户名=转发 ID、口令=客户端凭据」认证（也允许先换源 IP 票据后无认证接入）；每个 CONNECT 经控制帧把目标下发给后门，后门动态拨号后开数据通道。后门新增 caps `proxy_socks_v1`，旧后门不可承载 SOCKS5（master 前置拦截）。
- **后门代理中转与多级链路（req 3）**：0xB5 内容扩展为 6 段 `控制ws|key|target|转发ID|mode|transport`；`transport=lateral` 时后门不再直接拨代理节点，而是用横向链路的 `OPEN(connect, 代理节点host:port)` 打开一条字节流，再把代理协议跑在这条流上。监听器节点实现 `lateral.relay`（默认关闭、目标白名单、并发/字节上限），并新增 `OPEN(relay, link_id)` 与 0xB6 `stream` 形式，使**父级自身也是内网叶子**时仍能用自己的上行链路中转子树，从而支持多级。后门新增 caps `proxy_relay_v1`。
- **代理 worker 互联（req 4）**：代理节点新增「互联通道」（upstream link）：A 保存到上游代理节点 B 的 SOCKS5 公网地址与凭据；A 的转发可声明 `exit_mode=upstream`，A 收到外部连接后以 SOCKS5 客户端连到 B 并对目标发 CONNECT，字节流在 A↔B 之间透明中转；B 的转发本身也可以是 `upstream`，从而形成多级接力。新增 RPC `CreateUpstreamLink` / `ListUpstreamLinks` / `RemoveUpstreamLink`；凭据只在 A 本地加密落库，列表与日志绝不回显。
- **代理 TOP 主机管理 Tab（req 5）**：代理管理页拆为「端口转发」与「代理 TOP」两个 Tab。TOP 展示代理 worker 节点、已建代理主机的出口 IP/本地 IP/监听端口/转发状态、横向下级主机；左侧列出当前没有任何代理转发的在线主机。
- **拖拽编排任务（req 6）**：TOP 支持从左侧拖入未建代理主机、从节点端口拖线建立连接、保存为编排草稿；「执行编排」按节点/边逐个建链并探测连通性。执行中 TOP 锁定（只读），成功则落为正式代理链路；任一条边失败 → 该边变红并抖动，任务终止，其余未执行步骤取消，操作员可「修改编排」或「恢复改动前 TOP」（删除本次新建的转发/互联通道并回滚图）。全流程有状态机与执行进度。
- **3D 可视化（req 7）**：TOP 画布使用内联 SVG 等距 3D 图标（代理节点=信号塔/机柜、上线主机=显示器/服务器、SOCKS5 出口=传送门、横向下级=小机柜、失败=红色告警态），边为带流动光效的贝塞尔曲线，节点展示主机名、本地 IP、出口 IP、监听口与状态徽标；执行中/失败/成功的边有不同动画。
- **契约与文档同步**：`sdk/proto/proxyworker.proto`（additive）、`sdk/spec/**`（含 regenerated `rpc-manifest.json`）、`sdk/workersdk`（meta/features/capability）、`sdk/beaconsdk`（0xB5 解析、caps）、四棵 Beacons 模板树、`sdk/lateral`、`docs/rpc-spec.md`、`docs/mcp-tools.md`、`openspec/specs/**`。

## Capabilities

### New Capabilities

- `proxy-socks5`：代理节点的 SOCKS5 动态目标接入（认证、CONNECT、控制帧目标下发、失败语义、并发上限）。
- `proxy-upstream-link`：代理 worker 之间的互联通道（创建/列举/删除、凭据卫生、经通道建立 SOCKS5 客户端、多级接力）。
- `proxy-top`：代理 TOP 数据模型、只读关系图、拖拽编排草稿、编排执行状态机、失败终止与快照恢复、执行期锁定。
- `lateral-relay`（补齐既有横向规格中已声明但未实现的部分）：`OPEN(connect)` 白名单中继、`OPEN(relay)` 与 0xB6 `stream` 形式的多级中继。

### Modified Capabilities

- `proxy-forward`：端口动态探测、转发模式矩阵（mode/exit/transport）、0xB5 六段内容、互联通道出口、top 编排创建的转发、审计与凭据卫生。
- `beacon-protocol`：0xB5 内容由四段扩展为六段（第 5/6 段可缺省）、SOCKS5 动态目标控制帧、经横向链路的代理传输、caps `proxy_socks_v1` / `proxy_relay_v1`。
- `rpc-contract`：ProxyWorkerService 新增 `ProbePort`、`ProbeForwardTarget`、`CreateUpstreamLink`、`ListUpstreamLinks`、`RemoveUpstreamLink`；`CreateForward`/`ForwardMsg` 新增模式字段（additive）。
- `lateral-movement`：`lateral.relay.allow` 的 `CIDR[:port范围]` 语义、`OPEN(connect)` 与 `OPEN(relay)` 的监听器行为、多级中继的 0xB6 `stream` 形式。
- `console-webui`：代理管理页 Tab 化、新建转发端口推荐/校验交互、TOP 画布与编排交互、执行锁定与动画。
- `mcp-service`：新增代理端口探测、互联通道、TOP 编排只读/执行工具；危险操作不变式沿用。

## Impact

**受影响的进程**：master、proxy_worker、http_bind_worker（横向中继与模板编译）、web-client、SDK；pty/file/nc 不改。

**协议面**：
- `sdk/proto/proxyworker.proto`：新增 5 个 RPC 与若干 message/字段（additive，字段号只增不改）；`sdk/spec/rpc-manifest.json` 重新生成。
- 后门任务内容：0xB5 由四段扩展为六段（第 5/6 段缺省时语义与旧版一致 → 旧后门、旧节点互通不破坏；新功能需新后门 caps，fail-closed）。`pkg/taskredact` 同步六段脱敏口径。
- 横向链路：`sdk/lateral` 新增 relay 处理器钩子与 purpose 路由；0xB6 内容新增 `xtl1|stream|...` 形式（旧父级不识别 `stream` 时回不支持，旧链路不受影响）。
- 控制面路由下标、数据面 RAPI 下标、token 位置、桶权限**零改动**。
- 四棵 Beacons 模板树（Linux / Windows / ShellCode/{Windows,Linux}）同步改动 `core/proxy.go`、`core/relay.go`、`core/lateral/link.go`、caps 声明。

**代码/文件**：
- proxy_worker：`internal/proxyworker/**`（端口探测、SOCKS5、上游通道、调试探测、restore）、`cmd/proxy_worker/main.go`、`pkg/model/proxy_forward.go` + 新增 `pkg/model/proxy_upstream.go`。
- master：`internal/master/api/proxy*.go`（扩展）、新增 `internal/master/api/proxytop.go`、`internal/master/api/proxyplan.go`、`internal/master/api/testdata/**`、`internal/master/console.go`、`pkg/model/proxy_top.go`、`pkg/model/proxy_upstream.go`（若需 master 侧引入状态，仅内存）。
- SDK：`sdk/proto/proxyworker.proto`、`sdk/proxyworker/sdk.go`、`sdk/workersdk/{meta.go,capability.go}`、`sdk/beaconsdk/{task.go,caps.go}`、`sdk/lateral/**`、`sdk/spec/**`、`sdk/CHANGELOG.md`、`sdk/docs/rpc-spec.md`。
- 监听器：`internal/httpworker/lateral/**`、`internal/httpworker/rpcserver/**`、`internal/httpworker/localcfg/**`、`internal/master/api/lateral.go`（task stream 形式）。
- 前端：`web-client/src/views/proxy/**`、新增 `ProxyTopPanel.vue` / `ProxyTopGraph.vue` / `proxyTopIcons.js`、`web-client/src/api/{proxy,normalize}.js`、单测。
- 主仓 `vendor/xuantong/sdk/**` 随 SDK 重新 vendor。

**兼容性**：additive 为主，无数据库破坏性迁移（仅新增列/表）。旧代理节点未实现新 RPC 时 master 按可选调用降级返回可读错误；旧后门缺 `proxy_socks_v1` / `proxy_relay_v1` 时 master 在创建前拦截并提示重新编译；旧监听器未实现横向中继时 leaf 代理创建被拦截。**本次变更随整套节点重建发布，不保留旧节点与新 master 的代理新功能互通**（旧转发/旧 0xB5 四段路径仍兼容）。

**验证环境**：`root@192.168.178.155`（部署替换六节点）、`admin@192.168.178.162` Windows 7（重新生成并运行新版后门）、以及 .155 上的 Linux 叶子后门用于验证「不出网/经父级中继」与多级中转。

## Non-Goals

- 不实现 SOCKS5 UDP ASSOCIATE / BIND，不做 UDP 代理；仅 TCP CONNECT。
- 不做自动网络拓扑发现：TOP 的链路依然来自真实转发台账与操作员编排，不主动扫描。
- 不做代理节点间的自动路由计算（由操作员在 TOP 上编排/显式选择出口链）；不做负载均衡与故障自动切换。
- 不改变现有控制面 API 路由下标、数据面 RAPI 下标、任务类型码；不引入新的部署级共享密钥。
- 不把 TOP 做成通用流程图引擎：仅支持「worker/host 节点 + host 连接边」两种节点与一类连接边。
