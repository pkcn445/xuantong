# Proposal

## Why

平台目前只能由人工在控制台逐项操作，AI 工具（Claude Code、DeepSeek harness 等）无法感知「这个节点能做什么」、更无法在授权范围内代操作，红队作业中的批量化侦察、取证与整理仍然全靠人手。若把能力直接裸奔给 AI 又缺少准入与人工把关：删除文件、终止进程、注入、移除主机这类不可逆操作一旦被模型误触发，损失无法挽回。

本变更让每个 worker 自描述一份标准、AI 可读的能力说明，由 master 汇总成 MCP 工具目录，AI 凭操作员签发的 16 位 key 调用；删除与破坏类操作一律拦截并等待操作员在控制台人工审批。不做的后果：平台无法被 AI 工具安全地编排，能力只能继续锁在浏览器里，且未来任何第三方自动化接入都将绕过统一的权限、审计与审批面。

## What Changes

- **worker 能力说明（新增，additive）**：`WorkerStatus` 增加 `capability_json`（字段 10），五个内置 worker 在 `GetStatus` 中上报 `xt-caps/v1` 标准能力清单（操作 id、标题、AI 可读描述、参数 schema、风险档 `safe/normal/dangerous`）；旧 worker 为空时 master 回落内置缺省清单。master 台账新增 `capability_json` 列，添加节点与探活时拉取并校验落库。
- **master MCP 服务（新增）**：在同一控制台 Gin 引擎上新增 `POST /mcp`（`/api/v1` 之外，不挂会话鉴权），手写无状态 MCP JSON-RPC 2.0（`initialize` / `ping` / `tools/list` / `tools/call`，通知返回 202），以 `Authorization: Bearer <16 位 MCP key>` 鉴权；工具目录由 master 的 op 注册表与台账中在线节点的能力清单共同组装。
- **危险操作人工审批（新增）**：`dangerous` 档工具调用不执行，落一条审批记录并立即返回 `approval_id`；操作员在控制台批准/拒绝，AI 通过 `mcp.approval.status` 轮询取结果；审批 TTL 默认 10 分钟，超时自动过期。审批人 MUST 同时持有 `mcp:op` 与该操作对应的业务权限点。
- **MCP 调用 key 管理（新增）**：控制台可创建/移除 16 位 MCP key，key 绑定创建者的操作员账号，MCP 调用按该账号当前角色实时解析权限；明文只在创建响应回显一次，落库为 `secure_key` 加密密文。
- **MCP 服务管理页（新增）**：控制台新增第十个一级模块 `#/mcp`，包含服务开关与统计、key 管理、拦截/审批记录三个区块；被拦截的危险操作全部持久化可查。
- **权限模型扩展**：新增 `mcp` 模块三档权限点（`mcp:view` / `mcp:op` / `mcp:danger`），权限点目录 20 → 23、模块 9 → 10；内置 `operator` 获得 `view+op`、`observer` 获得 `view`。
- **协议面同步（additive，非破坏性）**：`pkg/proto/common.proto` 的 `WorkerStatus` 新增字段 10；`docs/rpc-spec.md` 同步补充能力清单与 MCP 面说明。**本变更不触碰**路由下标布局、任务类型与内容格式、token 传输位置、桶权限矩阵，**不涉及 Beacons 后门模板树**；也不新增 gRPC 服务方法，旧 master/旧 worker 可继续互通（`capability_json` 为空即回落）。

## Capabilities

### New Capabilities

- `mcp-service`: 定义 master 的 MCP 接入面——端点与 JSON-RPC 方法、16 位 key 鉴权与账号绑定的实时权限、工具目录组装、危险操作人工审批状态机、服务开关与拦截记录。

### Modified Capabilities

- `worker-registry`: 节点添加与探活时拉取、校验并持久化节点自述的 `capability_json`；校验失败不拒绝节点、只回落内置缺省并记系统日志。
- `rpc-contract`: `WorkerStatus` 增加 additive 字段 10 `capability_json` 与 `xt-caps/v1` 清单格式约束。
- `role-permission`: 权限点目录新增 `mcp` 模块三档，目录点位数与内置角色权限集同步更新。
- `console-webui`: 新增第十个一级模块「MCP 服务管理」，侧栏顺序、页面能力与权限过滤同步更新。

## Impact

- **master**：`pkg/proto/common.proto`（WorkerStatus 字段 10）、`pkg/workersdk/capability.go`（新）、`internal/master/registry/registry.go`（落库能力清单）、`internal/master/mcp/`（新：JSON-RPC、目录、审批、服务装配）、`internal/master/api/`（新 `mcp.go`/`mcp_exec.go`，`perm.go`/`audit.go`/`user.go` 改动）、`internal/master/console.go`（`/api/v1/mcp/*` 路由）、`internal/master/server.go`（挂载 `/mcp` 与审批清理协程）、`pkg/model/`（新 `mcp.go` 三张表，`worker.go` 加列，`audit.go` 新动作）。
- **worker**：五个 `internal/*worker/rpcserver/server.go` 的 `GetStatus` 填充 `CapabilityJson`；worker 本地配置结构不变。
- **协议面**：RPC（`WorkerStatus` additive 字段 10）+ 文档 `docs/rpc-spec.md`。控制面路由下标、数据面 RAPI 下标、任务类型、token 传输位置、桶权限矩阵均不变；**后门模板与 Beacons 源码不需要同步改动**。
- **前端**：`web-client/src/views/mcp/index.vue`（新）、`api/mcp.js`（新）、`router/index.js`、`api/index.js`、`api/normalize.js`；侧栏由路由自动生成。
- **依赖**：不新增 Go 依赖（vendor 模式、Go 1.20，不引 MCP SDK，手写 JSON-RPC 层）。
- **数据**：master.db 新增 `mcp_key` / `mcp_approval` / `mcp_setting` 三张表，`worker` 表加 `capability_json` 列；均为 AutoMigrate 增量，不删旧列。
