# Design

## Context

见 proposal.md 的 Why。当前约束：控制面路由下标是三方硬契约（`pkg/routes/layout.go` + Beacons 模板 + worker 配置），路由一变存量木马全部失联；master registry 按 Kind（`c2`/`file`）拨号路由，spec 标识只落库展示；PTY 是「浏览器与被控端各自直连 worker」的 WS 中继（`internal/c2worker/pty`），master 只透传 ws_url；本项目单仓协调发版，无外部 RPC 消费者。

## Goals / Non-Goals

**Goals:**

- http_bind_worker 与 websocket_bind_worker 按「传输类型」划分 bind worker 家族，命名一致、可扩展（后续再加传输只加进程）。
- 存量已生成木马在升级后继续正常回连（路由、密钥、端口全部不变）。
- 升级部署零手工数据操作：旧配置/库文件自动迁移，master 台账 kind 一次性改写。
- PTY 代码不丢失：整体搬到 websocket_bind_worker 名下保留，等实时通道落地复用。

**Non-Goals:**

- 不实现 websocket 控制面协议与 PTY 会话（后续提案，含 0xB3 在 ws 通道的语义细化）。
- 不动数据库表名与 `c2_*` 前缀（`c2_hostinfo`/`c2_hostfile`/`c2_task_log` 保留）。
- 不改 master 控制台 API 前缀 `/api/v1/c2`（前端除 PTY 提示外零改动）。
- 不动 `beacons/websocket`、`beacons/tcp` 占位模板树。
- 不为旧规范提供并存期与并行旧服务（见决策 6）。

## Decisions

### 1. 命名映射（全量改名，代码层用 Go 惯用短名）

| 层面 | 旧 | 新 |
|---|---|---|
| 进程 / 二进制 | c2worker / vermilion-bird-c2worker | http_bind_worker / vermilion-bird-http-bind-worker |
| cmd 目录 | `cmd/c2worker` | `cmd/http_bind_worker`（包 `main`，无下划线问题） |
| internal 目录 | `internal/c2worker`（包 c2worker） | `internal/httpworker`（包 httpworker） |
| proto 服务 | `C2WorkerService`（c2worker.proto） | `HttpWorkerService`（httpworker.proto） |
| Kind | `c2`（WORKER_C2） | `http`（WORKER_HTTP） |
| spec 标识 | `c2/v1` | `http/v1` |
| 配置 / 库文件 | c2worker.json / c2worker.db | http_bind_worker.json / http_bind_worker.db |
| 新进程 | — | websocket_bind_worker（`cmd/websocket_bind_worker` + `internal/wsworker`，Kind `ws`、spec `ws/v1`、服务 `WebSocketWorkerService`） |

internal 目录取 `httpworker`/`wsworker` 而非带下划线的全名：对齐 `internal/fileworker`（包 fileworker）的既有先例，Go 包名不带下划线；进程名、工件名（配置/库/Dockerfile/容器）用全名保持用户可见一致性。备选「目录也叫 http_bind_worker」被否：根包名将带下划线，全仓 import 处处别扭。

### 2. 控制面下标 4 保留语义、http 控制面不挂载（不收缩条数）

收缩 6→5 会让全部存量木马失联，收益只是"契约更紧凑"。保留槽位与数据面下标 5/6 预留的做法一致；http_bind_worker 不注册该路由的 handler，未匹配路由自然回落安全狗伪装页（既有行为，零新代码）。Beacons 模板的 `API[4]` 槽位与注释保留，ws 控制面落地时直接挂载同一下标。

### 3. PTY 摘除的双层防护

- master 预检提示（操作员体验层）：`PTYTask` 解析主机归属节点，Kind 为 `http`（或任何无终端服务的类型）直接返回可读提示，不发起 RPC、不下发 0xB3。
- 后门兜底（契约健壮性层）：http 族模板收到 0xB3 回报「不支持该功能」并继续运行——对齐 0xA3 在不支持平台的既有模式，防手工拼任务穿透。
- 存量旧木马体内的 PTY 客户端代码永不触发（master 不再下发 0xB3），无需处理。

### 4. pty 包整体搬迁而非删除

`internal/c2worker/pty` 的 Manager/会话凭证/浏览器-被控端双 WS 模型与传输无关，ws 实时通道落地时可复用；搬到 `internal/wsworker/pty` 暂不接线（不注册路由、不暴露 RPC），编译期保持在依赖树内防止腐化。

### 5. 升级迁移三件事，全部自动化

- 配置：http_bind_worker 首启若 `http_bind_worker.json` 不存在而 `c2worker.json` 存在 → 更名加载（防路由重新生成导致木马失联，这是迁移里唯一的致命风险点）。
- 库文件：`c2worker.db`（含 `-wal`/`-shm`）同理一次性更名；表名不动，GORM 迁移零改动。
- master 台账：启动迁移把 `kind='c2'` 改写 `http`、spec 同步改写（联合键 kind+name 不变，避免新旧两条记录并存）。

### 6. 破坏性演进不设并存期

通用规则（破坏性演进新增并行服务、按 spec 标识路由、旧规范保留过渡期）不变，但本次**不适用**：C2WorkerService 更名与 Kind 改枚举的消费者只有本仓 master，无已部署的外部调用方；单仓整体发版、三进程同版本替换是既有部署模式，并存期没有服务对象。旧 spec（`c2/v1`）随发版直接消亡，master 拒绝未知 Kind 的既有规则天然挡住旧 worker 注册。

### 7. ws 骨架的服务面只含 GetStatus

master 探活按 Kind 拨对应服务的状态查询，空服务会让 ws 节点永远显示不可探活。`WebSocketWorkerService` 现阶段只有 `GetStatus`，PTY/主机面方法由后续提案按非破坏性演进追加。

## Risks / Trade-offs

- [自动更名迁移在旧进程未停时执行，可能搬运半写状态的 db] → 迁移仅在新文件不存在且旧文件存在时执行一次并打日志；部署文档要求先停旧进程再起新进程（与既有升级流程一致）。
- [场景标题里的 c2worker 字样无法随 delta 改名（校验器禁止 MODIFIED 丢场景标题）] → 归档时直接编辑主 spec 清理标题与 Purpose 中的旧名，已在归档注意事项记录。
- [master 侧 `PTYTask` 保留但永远走拒绝分支，容易在 ws 落地前被误当死代码删掉] → rpc-contract delta 已把「终端入口保留 + 按类型提示」定为要求；ws 提案落地时把该分支切换为真实调用。
- [Kind 字符串变更导致前端节点列表若硬编码 kind 映射会显示异常] → 实施时排查 `web-client` 对 kind 的展示映射，统一改为透传后端文本。

## Migration Plan

1. 停三个旧进程 → 替换二进制与配置目录 → 先起 master（台账自动迁移）→ 再起 http_bind_worker（配置/库自动更名）与 fileworker → 按需起 websocket_bind_worker。
2. 验证：节点列表三条记录（http 迁移而来、file、ws）；存量木马心跳正常；点超级终端得到可读提示。
3. 回滚：换回旧二进制即可——配置与库文件已被更名，需手工改回旧名（迁移是双向可逆的文件更名，无 schema 变更）。
