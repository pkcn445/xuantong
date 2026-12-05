# Proposal

## Why

红队行动中经常需要把被控主机侧的内网服务（RDP、SSH、Web 管理面等）临时暴露到代理节点的公网端口。当前平台没有统一的端口转发节点：操作员只能在目标上手工起端口转发工具，或在代理节点上临时跑 socat/nginx，转发条目不在节点台账、不在控制台、没有备注与审计，主机掉线后也无法统一恢复。不做的后果是转发能力游离于平台之外，端口占用与目标地址靠人工记，多人协作时容易冲突，且转发数据在公网段缺乏统一加密。

## What Changes

- **新增 proxy_worker 进程**（`cmd/proxy_worker`，worker 类型 `proxy`、规范标识 `proxy/v1`）：统一管理多条固定目标端口转发；每条转发绑定一个操作员手工指定的监听端口与一个 `target`（host:port）。gRPC 默认 `:7950`，操作员/隧道数据面默认 `:27006`（随机路由），本地库 `proxy_worker.db`。
- **新增 ProxyWorkerService**（`pkg/proto/proxyworker.proto`）：`GetStatus` / `CreateForward` / `CloseForward` / `RemoveForward` / `ListForwards` / `SetForwardRemark` / `GetForwardTask`。创建时由 worker 校验并绑定监听端口、生成 16 位转发 key；`forward_id` 由 master 生成以保证幂等与失败回滚。
- **新增任务类型 0xB5（端口转发）**：master 组 `控制WS地址|16位转发key|目标地址|转发ID` 经主机所属 http_bind_worker 下发；后门主动出站连接代理节点建立控制隧道，收到 `open` 后拨目标并开数据 WebSocket，双向 AES-128-CBC 加密转发；四棵 Beacons 模板树同步实现，旧后门继续回「不支持该功能」。
- **转发生命周期**：后门断线后代理节点保持监听，后门用同一 key 自动重连；控制/数据 WS 带 generation 与一次性 stream token；关闭转发关闭监听器与全部连接（4001），删除仅清理记录；后门进程重启后由代理管理页「重新下发」恢复。
- **master 编排与 API**：`registry.KindProxy`、Discover 增加 Proxy 探针、`CallProxy`/`ProbeProxy`/`ProxyMetaOf`；新增 `/api/v1/c2/proxy/{list,create,close,remove,setremark,redispatch}`；创建失败自动 `RemoveForward` 回收；创建/删除仅 admin。
- **前端**：左侧新增「代理管理」一级模块，按主机管理风格展示转发列表（代理节点下拉、状态筛选、搜索、统计、备注、关闭/删除、重新下发）与「新建转发」弹窗；节点管理与仪表盘的节点类别口径由 `nc-listener-independent-type` 统一为五类（代理节点独立成类），本变更只新增代理管理模块。
- **构建/部署/文档**：build 脚本、Dockerfile/compose（转发端口区间映射）、deploy、mise、`docs/rpc-spec.md`、`CLAUDE.md`、`openspec/config.yaml` 同步六进程架构。

**破坏性说明**：新增任务类型 0xB5、新增 `WorkerKind.WORKER_PROXY=6`、新增一套 gRPC 服务与代理节点能力；节点类别展示口径由 `nc-listener-independent-type` 统一为五类。控制面 API[6]、数据面 RAPI[7]、既有任务类型、token 传输位置与桶权限均不变。

## Capabilities

### New Capabilities

- `proxy-forward`: 代理节点的转发创建/关闭/删除/备注/重新下发、手工端口校验与持久化、控制/数据双 WebSocket、16 位转发凭证、AES 数据帧、断线重连、半关闭、资源上限、失败回滚与密钥脱敏。

### Modified Capabilities

- `worker-registry`: 节点类型集合增加 `proxy`；Discover 探针、AddNode 白名单、FindByName、探活与详情 meta 覆盖代理节点；proxy 节点自述 `proxy/v1` 与 `public_addr/route_path/forward_bind/forward_public_host/port_min/port_max`。
- `rpc-contract`: gRPC 服务由五套改为六套，新增 ProxyWorkerService 与 `proxy/v1`；补充转发申请/回收/重新下发的调用超时与 meta_json 契约。
- `beacon-protocol`: 新增任务类型 0xB5 的格式、控制握手、重连/关闭语义、AES 帧与半关闭；四棵模板树同步；旧后门优雅降级。
- `console-webui`: 一级模块由六个改为七个，新增代理管理页；节点类型与仪表盘的类别口径统一由 `nc-listener-independent-type` 负责（五类节点），本变更不再修改该 requirement。
- `auth-session`: 执行日志动作增加代理转发创建/关闭/删除/备注/重新下发；日志不得包含 16 位转发 key、控制 WS 地址。
- `deployment-bootstrap`: 五进程改为六进程；五类 worker 的 `--init`/`--rpc-token`/`--beacon-key` 约定覆盖 proxy_worker。

## Impact

- **新进程/包**：`cmd/proxy_worker`、`internal/proxyworker/{localcfg,forward,rpcserver,server}`、`pkg/proto/proxyworker.proto`（重新生成 pb）、`pkg/model/proxy_forward.go`。
- **master**：`internal/master/registry`、`internal/master/api/proxy.go`（新）、`host.go`（workerList/WorkerProbe）、`dashboard.go`、`tasksummary.go`、`cmd.go`（脱敏）、`audit.go`、`console.go`、`pkg/model/audit.go`。
- **协议面（三处同步）**：`pkg/proto/*.proto` + `docs/rpc-spec.md` + `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Linux,ShellCode/Windows}/{core/send.go,core/proxy.go,tools/aestools.go}`；`pkg/proto/protogen.sh` 重新生成；`internal/httpworker/builder/beacon_parity_test.go` 增加一致性守护。
- **数据库**：新增 `proxy_worker.db`（`proxy_forward` + `system_log`）；master 台账复用 `worker` 表，无新表。
- **前端**：新增 `views/proxy/index.vue`、`api/proxy.js`；修改 `router/index.js`、`api/normalize.js`、`utils/format.js`、`store/index.js`、`views/worker/index.vue`、`views/dashboard/index.vue`。
- **构建/部署**：`build/scripts/common.sh`、`build/docker/{Dockerfile,docker-compose.yml,.env.example}`、`deploy/{start,Monitor}.sh`、`mise.toml`、`.gitignore`、`.dockerignore`。
- **文档**：`docs/rpc-spec.md`、`docs/deployment.md`、`build/README.md`、`README.md`、`CLAUDE.md`、`openspec/config.yaml`。
- **风险边界**：转发监听端口对任何来源开放（仅控制隧道有 16 位 key 认证，外部客户端无认证）；AES-CBC 无 MAC，只防被动嗅探；控制/数据面默认明文 ws，需可信网络或 wss 反代；转发 key 与任务内容会进入 http_bind_worker 任务日志，属受控基础设施内的敏感数据。
