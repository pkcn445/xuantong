# Proposal

## Why

主机管理页的「受控主机」列表是**整表拉取**：master 调 `HttpWorkerService.ListHosts`（无参数）把该监听器节点上**全部**主机一次性取回，在 master 内存里排序后再整份 JSON 交给前端，前端再在浏览器里做关键字过滤与切片分页。

这条路径在三处同时失控：

1. **传输量与耗时随主机数线性增长**：单个监听器节点承载上千台主机时，一次列表刷新就是一份完整的 `HostInfoMsg` 数组过 gRPC（每条约 150–200 字节，上千台即数百 KB 到数 MB），master 侧还要把它整份反序列化、整份编码成 JSON。真正要看的往往只有当前这一页。
2. **超时是硬编码的 8 秒**（`internal/master/api/host.go` 的 `collectHosts`）：主机数一多，全量拉取很容易撞上这个上限，接口直接失败——而失败原因在界面上只表现为「列表空」，操作员无法区分「节点没有主机」和「拉超时了」。
3. **在线判定被重复做**：master 侧 `collectHosts` 对取回的主机重新按 `AliveTime` 排序，前端再按自己的规则过滤一遍在线状态——同一份判定口径散落在三处，节点返回的权威 `online` 布尔值反而被绕开。

不做的后果：监听器节点规模上去之后，主机管理页会先变慢、再变卡、最后直接超时打不开——而这是操作员最常用的入口。同时，分页缺失让「搜索 IP / 主机名 / 账户 / 备注」只能在前端做，无法与后端统计口径统一。

## What Changes

- **RPC 面（新增方法，向后兼容）**：`HttpWorkerService` 增加 `ListHostsPaged(ListHostsReq) → ListHostsRsp`，按 `limit`/`offset` 分页，并支持 `keyword`（模糊匹配 IP / 主机名 / 账户 / 备注）与 `status`（online / offline）过滤；应答同时给出分页总数与节点级统计（总数 / 在线 / 离线）。既有 `ListHosts` **保留不动**，语义与 wire 格式均不变。
- **http_bind_worker 侧**：实现分页查询——排序沿用 `alive_time desc`，在线判定沿用 worker 权威口径（内存会话 + `sleep + sleep*jitter/100 + 60` 余量），关键字过滤与状态过滤在**服务端**完成，页内主机才走 `toProto` 转换。
- **master 侧**：`/c2/gethostinfo` 接受 `page` / `page_size` / `keyword` / `status` 查询参数，优先走新方法；旧节点回 `UNIMPLEMENTED` 时**降级**为旧的全量 `ListHosts` + master 侧本地过滤分页，行为与口径不变，且按既有约定**不污染节点台账离线原因**。响应在保持 `data` 仍为主机数组（兼容旧前端）的前提下，追加 `total` / `all` / `online` / `offline` / `page` / `page_size` 字段。
- **超时**：主机列表这条链路的 RPC 超时从硬编码 8 秒改为**可配置**（master 配置新增 `master.rpc_timeout_seconds`，缺省 30 秒），并按「分页拉取只取一页」的形态给出合理缺省。
- **前端**：主机管理页改为**服务端分页**——分页器总数取服务端 `total`，搜索与状态筛选直接下推到服务端，表格只渲染当前页；统计条取服务端返回的节点级统计。
- **MCP**：`host.list` 工具增加可选的 `page` / `page_size` / `keyword` / `status` 参数，并透出分页与统计字段。

## Capabilities

### New Capabilities

（无——本变更不引入新的能力边界，只在既有 `rpc-contract` 与 `console-webui` 两项能力内扩展行为。）

### Modified Capabilities

- `rpc-contract`: 新增「主机列表按需分页」的要求——`HttpWorkerService` MUST 提供分页列举主机的可选方法，master MUST 优先使用并在旧节点上降级，节点 MUST NOT 因 master 调用分页方法失败而被标记为不可用。
- `console-webui`: 「主机管理按监听器节点筛选并展示真实状态」追加分页与筛选的服务端口径——列表 MUST 按需分页拉取，MUST NOT 整表拉取；分页总数与在线/离线统计 MUST 以服务端返回为准。

## Impact

- **协议面**：仅 **RPC（master ↔ http_bind_worker 管理面）**。
  - `pkg/proto/httpworker.proto`：新增 `ListHostsPaged` 方法与 `ListHostsReq` / `ListHostsRsp` 两条消息；既有 `ListHosts` 与 `HostList` 不改；
  - `pkg/proto/httpworker.pb.go`、`pkg/proto/httpworker_grpc.pb.go`：由 `pkg/proto/protogen.sh` 重新生成。
  - `docs/rpc-spec.md` §3.1：新增方法行、分页与降级语义。
- **后门控制面 / 数据面：不变**。路由下标（`pkg/routes/layout.go`）、控制面 `API[6]`、数据面 `RAPI[7]`、任务类型 `0xA1–0xB5`、token 传输位置与桶权限均不涉及；**Beacons 四棵模板树（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}`）与 C stager 源码树不需要改动**——本次只改 master 与 http_bind_worker 之间的管理面 RPC，不触碰后门协议。tasks 里有一项显式核对这一点。
- **进程**：http_bind_worker（`internal/httpworker/rpcserver`）、master（`internal/master/api`、`internal/master/registry`、前端 `web-client`）。
- **兼容与发布**：旧 http_bind_worker 未实现新方法 → master 调用得 `UNIMPLEMENTED` → 按可选能力降级：master 侧本地过滤分页、**不写台账离线原因、不改变节点在线状态**，旧节点免升级、免重新探活。`http/v1` 标识不变。
- **配置**：master 配置新增 `master.rpc_timeout_seconds`（缺省 30，作用于主机列表这条链路）。
- **文档**：`docs/rpc-spec.md` §3.1；`CLAUDE.md` 的 Web UI 主机管理一行与配置一段。
