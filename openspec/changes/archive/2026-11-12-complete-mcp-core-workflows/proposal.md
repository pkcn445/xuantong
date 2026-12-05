# Proposal

## Why

MCP 首期只交付了工具目录的骨架，几条主干链路在实际使用中走不通或会误导 AI：`host.file.upload` 只声明 `host:op` 但 fileworker 侧按 `file:op` 复核（组合权限工具会被合法调用方撞墙）；`HasCapableMcpNode` 对多类型节点是 ANY 语义（只挂 file 节点时跨节点工具也会暴露并必然执行失败）；命令下发后没有任何稳定任务标识，AI 只能翻任务日志猜"最新一条"（同秒多任务必串）；上传到 file 桶的对象不登记元数据（文件管理页不可见、无法重复投递）；进程 v2 快照字段在 MCP 面被丢弃；生成器没有菜单发现与产物列表工具，AI 无法自主完成"发现菜单 → 生成 → 取回产物"。不做这些修复，MCP 面对外承诺的能力与实际执行不一致，AI 每一步都要人工兜底，审批与审计也无法对齐控制台口径。

## What Changes

- **组合权限**：`Op` 增加附加权限点集合，`tools/list`、`tools/call` 与审批决定统一要求全部权限点成立；`host.file.upload` 声明 `host:op + file:op`。
- **节点依赖 ALL 语义**：`HasCapableMcpNode` 从"任一类型命中"改为按 `RequiredKinds` 逐类型检查；file 内置能力清单补齐 `host.file.upload/download` 声明（否则单改判定会把已部署双节点工具隐藏）。
- **精确任务查询（additive RPC）**：`Ack` 新增 `task_id` 字段（即 `c2_task_log` 已有 UUID，非内部纳秒 Token）；`GetTaskResults` 请求新增可选 `task_id/type/time_from/time_to/limit/offset` 过滤字段；worker 支持时下推过滤，master 必做二次过滤兼容旧 worker。新增 MCP 工具 `host.task.get`。
- **MCP 响应治理**：`callInternal` 增加显式字段白名单包装；`host.proc.list` 透传 `format/process_json/process_at`；任务结果支持 `offset/limit/next_offset/truncated` 分片；`host.dir.list` 增加 `fresh`。
- **参数审计**：normal 工具补齐控制台同级参数审计（命令、PID、路径、节点），`content_base64`/token/凭证类参数一律掩码；审批后的真实执行结果也写审计但不重复计数。
- **文件闭环**：上传 file 桶后调用 `FileRegister` 登记元数据；新增 `file.store.upload`、`file.store.register`、`host.file.dispatch`、`file.object.grant`（复用 GrantOperatorAccess 短 TTL 凭证，字节流仍不经 master）。
- **载荷发现**：新增 `implant.menu`（复用 `GetBuilderMenu`）与 `implant.artifact.list`（复用 `GetAllTrojan`；删除用元数据 ID、下载用对象 key）。
- 受影响进程：**master**（`internal/master/mcp`、`internal/master/api`）、**http_bind_worker**（`internal/httpworker/rpcserver` 返回 task UUID 与查询过滤）、**fileworker**（无代码改动，仅被组合权限工具跨节点调用）。协议面：仅 master↔worker RPC 的 additive 字段；控制面/数据面后门线格式、路由下标、任务类型、token 位置、桶权限矩阵全部不变。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `mcp-service`: 工具目录要求组合权限全部成立、节点依赖按类型 ALL 判定；新增精确任务查询、文件对象直传授权、生成菜单/产物列表工具的 requirements；工具响应白名单/分页与参数审计进入规格。
- `rpc-contract`: `Ack` 增加稳定任务标识、`GetTaskResults` 增加可选过滤字段的 additive 演进 requirement。
- `file-transfer`: 操作员直传凭证的申请入口从"控制台会话"扩展为"控制台会话或 MCP key 绑定账号"，权限矩阵与 worker 侧独立复核不变。

## Impact

- 代码：`internal/master/mcp/{catalog.go,server.go}`、`internal/master/api/{mcp_exec.go,mcp.go,handler.go,filemgr.go}`、`internal/httpworker/rpcserver/server.go`、`pkg/workersdk/capability.go`、`pkg/proto/{common.proto,httpworker.proto}` + 重新生成 pb。
- 文档：`docs/rpc-spec.md`（Ack.task_id 与任务查询过滤字段）；`dsh-plugin-xuantong/` 对 `task_id` 的兼容解析与移除固定工具数文案。
- **协议同步核对**：本变更不涉及路由下标、任务类型、token 位置、桶权限，Beacons 四棵模板树（`internal/httpworker/builder/beacons/http/*`）核对后**无需改动**——`Ack.task_id` 只在 master↔worker RPC 上流动，不进后门线格式；交付说明中写明该核对结论。
- 兼容性：全部 additive。旧 worker 不返回 `task_id` 时 MCP 走原任务日志降级路径；旧 worker 忽略查询过滤字段时由 master 二次过滤；旧审批记录不受影响（ArgsCipher 属后续变更）。
- 数据库：无表结构变更。
