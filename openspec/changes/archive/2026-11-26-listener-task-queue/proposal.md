# Proposal

## Why

监听器节点（http_bind_worker）的指令下发链路目前只有两个内置上限：**单主机** 512 条任务与单主机 16 MiB 内容。没有**节点级**总量上限，也没有任何面向操作员的队列观测与干预手段：

- **节点内存随主机数线性放大**。512 × N 台主机、每台最多 16 MiB，一个节点上几百台主机就能把常驻内存顶到不可控；而这条路径只需要 `host:op` 权限。多个操作员同时向同一节点下发任务时，没有任何一处能回答「这个节点现在积压了多少任务」。
- **队列满的表现不可见**。旧实现在入队失败时把刚写的任务日志行删掉，只回一个 `Ack.ok=false`：操作员看到一次瞬时 toast，主机的「执行日志」窗口里什么都没有，事后也无法从节点侧追溯「这次下发被拒过」。而操作员真正盯着的就是那个窗口。
- **排错的任务无法取消**。任务一旦入队，只能等后门下一次心跳取走执行；下错命令、目标主机卡死、误投插件时，操作员没有撤回手段，只能看着队列里的任务逐条被执行（或永久占着队列）。

不做这件事的后果：节点侧的待执行任务既没有总量硬上界，也没有可操作的「队列」视图；多操作员并发下发时，节点只能靠拒绝（且拒绝不可见）保护自己，操作员只能靠重启节点清空积压——而重启会连带丢掉全部主机会话。

## What Changes

- **节点级任务队列上限（50 条）**：`http_bind_worker` 的内存待执行任务总数有硬上界 50 条（内置常量，不进配置），与主机数量无关；按主机维度的 FIFO 顺序保持不变，一次心跳仍只取走一条。达到上限后新任务 MUST 被拒绝（`Ack.ok=false`），MUST NOT 入队、MUST NOT 影响已排队任务与主机会话。
- **拒绝留痕**：队列满时不再删除已写的任务日志行，而是把失败原因写进该行 `result`（含「任务队列已满」与当前上限），使操作员在主机「执行日志」窗口（4 秒轮询 `c2_task_log`）持续看到提示，并保留追溯。该行没有对应内存任务，MUST NOT 被后门取走执行。
- **控制台队列查询**：监听器节点控制台新增 `queue` 命令，按入队顺序列出节点上全部待执行任务（任务 ID 前缀、主机、类型、操作员、入队时间、内容大小）与当前容量 `n/50`；只读，不改队列状态。
- **控制台取消未执行任务**：`queue cancel <任务ID>` 按任务 ID（支持唯一前缀，至少 8 位）从队列中原子移除一条**尚未被主机取走**的任务，并把该任务日志行的 `result` 置为「已取消」，同样保留行以便追溯；已被取走的任务不可召回。
- **容量可见性**：节点控制台 `status` / `sessions` 两条既有命令把「待取任务」显示为 `n/50`。
- 同步 `docs/rpc-spec.md`（§5.1 节点控制台与任务队列语义）与 OpenSpec 新能力规格 `listener-task-queue`。

## Capabilities

### Added Capabilities

- `listener-task-queue`：监听器节点侧待执行任务队列的容量边界、拒绝留痕，以及控制台的队列查询与取消未执行任务命令。

## Impact

**受影响的进程**：只有 http_bind_worker（`internal/httpworker/hostmgr`、`internal/httpworker/rpcserver`）。master 与前端不改代码：拒绝仍走既有 `Ack.ok=false + message` 透传，拒绝留痕复用既有 `c2_task_log.result` 字段与主机执行日志渲染（`status: result ? 'done' : 'pending'`）。

**受影响的代码/文件**：
- `internal/httpworker/hostmgr/manager.go`（节点级上限、队列快照、取消、pending 计数）、`queue_test.go`、`manager_test.go`。
- `internal/httpworker/rpcserver/server.go`（拒绝时留痕）、`console.go`（`queue` 命令、容量展示、执行器改为实例级）、`hardening_test.go`、`console_test.go`、新增队列相关单测。
- `docs/rpc-spec.md`（§5.1 任务队列语义与节点控制台命令集）。
- `openspec/specs/listener-task-queue/spec.md`（归档后的事实来源）。

**协议面**：**不涉及** RPC 方法、`sdk/proto`、路由下标、任务类型码与 Beacons 后门模板——控制台命令集是节点私属语义，master 只搬运「一行命令 → 文本输出」；`http/v1` 规范标识与 `console_v1` 特征不变。

**兼容性**：旧 master / 旧前端无需升级；新命令对未升级的 master 不可见但不影响任何既有命令。控制台输出仍受 64 KiB 截断、25 秒限时与 panic 恢复护栏；`queue cancel` 是控制台第一条写命令，鉴权仍由 master 的 `worker:danger`（及 MCP 按次危险判定）把守。
