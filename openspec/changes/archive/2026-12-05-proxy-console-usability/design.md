# Design

## Context

设计需要的事实（动机见 `proposal.md` 的 Why，行为要求见 `specs/`）：

- 代理管理页由 `web-client/src/views/proxy/` 三个组件组成：列表 `index.vue` 按**单个**代理节点拉 `/c2/proxy/list`；TOP 由 `ProxyTopPanel.vue` + `ProxyTopGraph.vue` 组成，按节点拉 `/c2/proxy/top/graph`，靠拖入/拖线生成计划节点与探测边，再 `plan/save` → `run` → 轮询 `status`。
- 创建链路 `ProxyForwardCreate` → `provisionProxyForward`（`internal/master/api/proxy.go`）已具备端口推荐/校验、主机在线与能力门控（`proxy_socks_v1` / `proxy_relay_v1` / `proxy_stream_key_v1`）、内网叶子自动置 `lateral`，且 `listener_worker` 为空时由 `Registry.Locate` 解析归属——前端不需要先选监听器。
- `ProxyForwardProbe`（`internal/master/api/proxy_probe.go`）已实现但未挂控制台路由；节点侧 `ProbeForwardTarget` 只支持 `mode=socks5`（`internal/proxyworker/forward/probe.go`）。
- 外部客户端换票端点是节点数据面的 `<route_path>/auth`（`internal/proxyworker/server.go`），凭据走请求头 `X-VB-Fwd-Key`；票据绑定来源 IP、60 秒、单次消费（`forward/clientkey.go`）。master 的 `clientKeyHint` 只给占位符模板。
- 代理节点的 `public_addr` 与 `route_path` 已在 `/c2/worker/list` 透出（`internal/master/api/host.go` 的 `workerList`）；`public_addr` 可能自带 `ws://` / `wss://` scheme（节点用同一对字段组装控制 WS 地址）。
- 硬约束：master 不持有数据面密钥材料、字节流不经 master；凭据只在创建响应与经审计的取回接口出现；只读查询不写执行日志；前端门禁为 ESLint + Vitest（涉及路由/表单再跑 Playwright e2e）。

## Goals / Non-Goals

**Goals:**

- 新操作员不读文档即可走完「建代理 → 知道怎么连 → 确认已连通」的闭环。
- 高级能力（节点直出、级联、画布编排）全部保留，但不在主路径上挡路。
- 后端改动保持 additive：阶段 A 不需要升级任何 worker 或重新编译后门。

**Non-Goals:**

- 不做转发编辑（改目标/端口），只提供「复制为新代理」。
- 不改票据语义（单次使用、60 秒、绑定来源 IP）与客户端凭据的铸发、展示、审计口径。
- 不在主机详情内嵌该主机的代理列表；不做批量关闭/删除。
- 不改 TOP 的后端状态机、计划模型与接口；不改 `sdk/proto`、0xB5、路由下标、权限点目录、MCP 工具目录。
- 不做移动端专门重排，沿用既有响应式规则与 `responsive` mixin。

## Decisions

### D1 场景化新建：场景固定映射到（mode, exit_mode），高级项可覆盖

| 场景 | mode | exit_mode | 必填 |
|---|---|---|---|
| 进入主机内网 | `socks5` | `beacon` | 主机 |
| 访问指定服务 | `port` | `beacon` | 主机、目标 `host:port` |
| 代理节点直出 | `port` / `socks5` | `worker` | 目标（`port` 时） |
| 多节点级联 | `port` / `socks5` | `upstream` | 互联通道、目标（`port` 时） |

- 高级项展开后可覆盖出口方式与传输方式；传输方式缺省 `direct`，内网叶子由 master 自动置 `lateral`，前端不预判。弹窗底部实时显示最终生效的组合，提交仍带完整 `mode`/`exit_mode`/`relay_transport`，master 侧校验与回滚不变。
- 备选：保留原矩阵、把不常用项折叠。否决理由：仍要求操作员先理解「目标模式」「出口方式」两个正交概念才能开始。

### D2 主机选择：前端按在线监听器并行拉既有接口，不新增聚合接口

- `Promise.allSettled(在线监听器.map(listAllHosts))`，按监听器分组、只列在线主机，一次选定。
- 能力提示（置灰 + 原因）：场景①需 `proxy_socks_v1`；`beacon` 出口需 `proxy_stream_key_v1`；内网叶子需 `proxy_relay_v1`，缺失时提示重新编译后门。前端只做提示，最终以 master 校验为准。
- 某个监听器不可达 → 该分组显示「读取失败」，其余分组可用。
- 备选：新增 `POST /c2/proxy/hosts` 聚合接口。否决理由：阶段 A 的目标是后端零新接口；监听器数量个位数，master 创建时本就要做归属扫描。

### D3 「连接方式」：命令由前端纯函数生成，换票地址由 master 组装

- master 在创建与凭据展示响应新增 `client_key_auth_url`（不含凭据）：由台账 `meta_json` 的 `public_addr` + `route_path` 组成，scheme 归一（`ws://`→`http://`、`wss://`→`https://`、无 scheme→`http://`），任一缺失则空串。
- 前端新增纯函数模块 `web-client/src/views/proxy/connect.js`：`socks5Usage()` / `fixedUsage()`，输入 `{forwardId, clientKey, accessAddr, authUrl}`，输出命令与说明文案，Vitest 单测覆盖。
- 面板状态只在组件内存：不写 localStorage / sessionStorage、不进 URL、关闭即清空；再次查看须经审计的取回接口。
- 面板固定写明票据约束：60 秒内有效、只放行一次连接、换票与连接须来自同一来源地址。SOCKS5 场景同时给出「用户名/口令」与「先换票再无认证」两种用法，并提示不支持 SOCKS5 认证的客户端（如 proxychains）走换票路径、需要多次连接就多次换票；固定目标场景提示浏览器等多连接客户端更适合「进入主机内网」。
- 为什么不让前端自己拼 `/auth`：路由布局是节点实现细节、`public_addr` 可能带 scheme，master 已有台账 meta；前端不拼数据面地址。

### D4 「测试连通」：注册既有 handler；固定目标转发分两阶段

- 阶段 A：`console.go` 增加 `permPost(c2, "/proxy/probe", api.PermProxyView, h, h.ProxyForwardProbe)`；前端只对 `mode=socks5` 启用按钮，`mode=port` 置灰并提示需升级代理节点。
- 阶段 B：节点侧支持 `mode=port`（D7），前端对全部模式启用；未升级节点回「不是 SOCKS5 转发」的可读原因，前端追加「需升级代理节点」提示。
- 不新增节点 feature 标志：旧节点的拒绝原因已可读，新增 feature 会牵动 rpc-contract 的 features 清单与 SDK 规范，收益不足以抵消面。

### D5 列表：前端按代理节点并行聚合，保留单节点筛选

- 「全部代理节点」= 对每个已添加的代理节点调 `/c2/proxy/list`（行内 `worker` 字段区分），`allSettled` 合并；单节点失败 → 按节点名给出可读提示，不清空其它节点的数据。
- 自动刷新：页面可见且无弹窗打开时每 5 秒静默刷新；聚合视图下节点数超过 5 时降到 10 秒。
- 列收敛为「状态 / 访问入口 / 通向 / 主机 / 流量 / 备注 / 操作」；创建时间、最近错误、转发标识移入行内详情；主机单元格可跳主机详情。
- 备选：master 侧聚合接口。否决理由同 D2。

### D6 状态解释与诊断：前端只读组合，不落库不审计

- 输入：列表行（状态、最近错误、连接/断开时间）、`getHost(id, listenerWorker)`（在线与 caps）、`getTaskLog(id)` 中最近一条 `type === '0xB5'`（结果与时间）、代理节点在线状态（store）。
- 新增纯函数 `diagnoseForward()`（与 `connect.js` 同模块），输出 `{conclusion, checks[], actions[]}`；缺任一输入时输出「缺少 X，无法判断」，不给确定性结论。
- 结论模板：主机离线 / 后门回报失败（展示 result 与时间）/ 0xB5 已下发但无结果（后门尚未连回：出网可达、是否经横向中继、进程是否重启）/ 转发中（建议测试连通）/ 端口异常（展示最近错误，建议删除）。
- 只调用既有只读接口，不写执行日志；展示任务内容时沿用既有脱敏视图。

### D7 阶段 B：节点自探测固定目标转发

- `mode=port` + `exit_mode=beacon`：节点为自身回连地址（`localDialHost(bind)`）签发一张票据 → 连接本机监听口 → 以「数据通道配对成功」为可达；后门 `error` 帧、等待数据通道超时、控制连接缺失（连接被立即关闭）均为不可达。
- `mode=port` + `worker` / `upstream`：以 `handleFixedDirect` 拨号成功为可达、连接被关闭为不可达。
- 实现取向：在 `Forward` 上登记「探测观察者」（按探测连接索引），`handleExternal` / `handleData` / `handleFixedDirect` 在配对成功或失败时通知，`ProbeForwardTarget` 等待通知或超时。不改 `pendingClient` 既有的 `ready` / `fail` 语义，不改控制帧与数据帧。
- 探测 MUST NOT 改变转发记录与状态；自签票据只被探测连接消费；探测流按普通 stream 计入连接数（字节数近似 0）。
- master 侧 `ProxyForwardProbe` 不变：前端对 `mode=port` 传该转发的目标地址。

### D8 拓扑编排：左侧面板产出与画布等价的计划图

- 勾选主机 → `proxyPlanNode(host, x, y, id)`（自动布局）；表单（源主机 → 目标主机:端口）→ `proxyPlanEdge(from, to, id)`，`probeTarget` 默认按平台（Windows 445 / Linux 22 / 其它 445），可改。
- 两条路径写同一份本地图并复用去重规则（同一主机一个计划节点、同向不重复边）；保存与执行仍走 `plan/save` + `run`，后端状态机不动。
- 画布保留拖入/拖线/删除作为高级编辑；未选单个代理节点时编排控件禁用并提示。
- UI 文案与代码标识分离：界面用「待建主机 / 连通性验证 / 开始建立 / 撤销本次改动」，代码与接口字段仍为 `planned` / `probe` / `run` / `restore`。

### D9 节点级联入口收敛

- 列表页工具条「高级」下拉放「节点级联」；新建弹窗场景④在没有通道时给出同一入口。TOP 工具条移除该按钮。
- 弹窗组件复用，只改标题与文案（下游/上游 → 本节点/上游节点），接口不变。

### D10 主机详情入口

- `web-client/src/views/host/detail.vue` 顶部工具条加「建立代理」（`proxy:danger`），`router.push({ path: '/proxy', query: { host: id, create: '1' } })`。
- 代理页 `created` 读取 query：等节点与主机列表就绪后打开弹窗、预选主机与场景①，随后 `router.replace` 清掉 query，避免刷新重复打开；主机离线 → 弹窗提示并允许改选。

## Risks / Trade-offs

- [前端并行拉取在监听器/代理节点多时放大 RPC 与 master 负载] → 只查在线节点；聚合轮询按节点数降频；单节点失败不阻塞其余；规模上来再另开提案提聚合接口。
- [凭据在浏览器内存中驻留] → 不落任何存储、不进 URL、面板关闭即清空；再次查看须经审计的取回接口。
- [场景化表单可能掩盖高级组合] → 高级项可覆盖且弹窗显示最终生效组合；master 侧校验与回滚不变。
- [诊断结论可能误导] → 缺数据不给结论，只给检查项；「重新下发」等动作仍由操作员确认。
- [阶段 B 在节点内新增票据签发路径] → 仅节点进程内、需持有客户端凭据、票据仍单次且 60 秒；不改变外部客户端路径；单测覆盖自签票据不被其它连接消费。
- [阶段 B 探测会产生一次真实的目标连接] → 与 SOCKS5 探测同性质，仅在操作员点击时触发，失败不改转发状态。
- [TOP 双路径可能产生重复计划节点/边] → 两条路径写同一份本地图并复用去重；保存前仍由 master 校验图结构。
- [既有单测改写量大] → 按组件分任务提交，每步跑 `npm run lint && npm run test`。

## Migration Plan

- **阶段 A**（前端 + master 路由与响应字段）：不需要升级 proxy_worker、不需要重新编译后门、无库迁移；前端资源内嵌在 master 二进制，master 与前端同批发布。回滚：回退 master 二进制即可，无数据面状态。
- **阶段 B**（proxy_worker 探测扩展）：升级 proxy_worker 后固定目标探测可用；未升级节点回可读原因，前端降级提示。回滚：节点回退，无库迁移。`sdk/spec/`、`sdk/CHANGELOG.md`、`docs/rpc-spec.md` 与 `sdk/docs/rpc-spec.md` 随阶段 B 同步。
- **验证环境**：本机 `/tmp/xt-run` 六节点联调 + Vite dev + 无头 Chrome 冒烟；实机用 kali（`172.16.234.132`）跑平台与 Linux 后门、win7（`172.16.234.134`）跑 Windows 后门，覆盖 SOCKS5 与固定目标两条链路（win7 无 scp，传文件走 `certutil`）。

## Open Questions

- 自动刷新间隔（5 秒；聚合且节点数超过 5 时 10 秒）是否需要做成可配置；默认写死。
- 「复制为新代理」是否连同备注一起复制；默认复制主机、目标与模式，备注留空。
