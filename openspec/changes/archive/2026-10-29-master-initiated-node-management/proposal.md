# Proposal

## Why

当前 master 的节点台账只能由 worker 启动时主动注册写入。这个模型带来三个实际问题：

1. **部署方向被锁死**：worker 必须配置可达的 `master_rpc` 并在启动时连上 master 才能被纳管；而更常见的隔离网络只保证 master 能单向访问 worker，此时注册永远失败，master 无法纳管节点。
2. **纳管缺少人工确认**：任何持有部署级 `rpc_token` 的进程都能自报类型、名称、地址与公开端点进入台账，操作员无法在 master 侧显式批准，也无法用“持有该节点 16 位接入密钥”作为纳管凭据完成身份确认。
3. **注册信息只能靠 worker 自述、且仅启动时上报一次**：节点地址、公开端点或版本变化后台账不会自动纠正；排障时分不清是节点离线还是台账过期。

改为 master 主动发起通讯：worker 启动后只负责监听并在终端输出 16 位接入密钥；操作员在前端输入 IP、端口、密钥添加节点，master 现场拨号、用该密钥鉴权并自动发现节点类型/名称/规范标识/公开端点后落台账。不做的后果：上述部署方向限制与隐式信任继续存在，“独立运行模式”只能作为注册流程的特例长期保留，节点管理也无法从界面上完成。

## What Changes

- **BREAKING** 删除 worker 主动注册链路：移除 `pkg/workersdk/register.go`、`pkg/rpcclient/master.go` 的 `RegisterWorker`，以及 http_bind_worker / websocket_bind_worker / fileworker 启动时的注册调用。`MasterService.RegisterWorker` 保留为废弃方法：收到旧 worker 的注册请求时返回可读的失败说明，MUST NOT 再写台账；旧 worker 二进制必须升级。
- **worker 启动输出密钥**：三个 worker 在 gRPC 监听建立成功后，每次启动都在终端输出完整的 16 位接入密钥（复用现有 `key.txt` 的 `access_key`，不新增凭据类型）、gRPC 监听地址与“在 master 前端添加节点”的提示。密钥跨重启保持不变，只有显式 `-regen-key` 才轮换；轮换后必须在前端重新添加该节点。
- **节点发现契约**：`WorkerStatus` 增加 `meta_json` 字段（字段号 9）；三个 worker 的 `GetStatus` 返回自身 name/kind/spec/version 与公开端点信息（http：`public_addr` + `routes`；file：`api_addr`/`public_addr_api`/`public_addr_beacon` + `routes`；ws：`{}`）。master 用它完成添加节点时的自动发现。
- **master 添加节点接口**：新增 `POST /api/v1/c2/worker/add`（仅 admin），入参仅节点 IP、端口、16 位接入密钥。master 依次拨号 `HttpWorkerService` / `WebSocketWorkerService` / `FileWorkerService` 的 `GetStatus`，按实际应答的服务确定 kind，用入参密钥完成鉴权，校验自述 kind/name；随后把密钥用 `secure_key` 加密并按 `(kind, name)` upsert 台账。节点不可达或密钥错误时返回可读失败，且 MUST NOT 写台账。
- **台账写入路径收敛**：台账的唯一新增/更新入口变为“操作员添加节点”；移除节点后不再因对端重启而自动回册，必须重新添加。探活成功时同步刷新 `version` / `spec` / `meta_json` / `last_seen`，避免公开端点长期过期。
- **前端节点管理**：新增“节点管理”页面（RAT 管理菜单下），展示全部类型节点（名称、类型、地址、规范标识、版本、在线状态、最近在线、离线原因、备注），提供“添加节点”对话框（IP、端口、16 位密钥）与删除入口，并复用既有探活接口。
- **配置与文档**：worker 的 `master_rpc` 与 `standalone` 字段/启动参数保留解析但标记废弃（本变更后不再产生任何注册行为）；同步更新 `docs/rpc-spec.md`、`CLAUDE.md`、`openspec/config.yaml` 的连接模型描述与部署脚本注释。
- **协议面边界**：只改 master↔worker 的状态消息（`WorkerStatus.meta_json`）与 MasterService 语义；后门控制面/数据面路由下标、任务类型与内容格式、一次性 token 传输位置、桶权限、四棵 Beacons 模板树**全部不动**。
- **重叠变更提示**：未归档变更 `add-httpworker-standalone-mode` 与本变更冲突（它给注册流程增加 standalone 例外）。本变更落地后该例外失去意义；建议先归档或放弃该变更，再实施本变更。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `worker-registry`：注册模型整体替换为 master 主动纳管；新增节点添加、密钥验证、类型自动发现、台账 upsert、移除后不回册、启动输出密钥等要求。
- `rpc-contract`：MasterService 不再承担注册职责；新增 `WorkerStatus.meta_json` 作为节点发现契约；令牌归属与版本路由描述同步调整。

## Impact

- **进程与代码**：
  - worker：`pkg/workersdk/{register.go（删除）, key.go, meta.go, server.go}`、`pkg/rpcclient/master.go`、`internal/httpworker/server.go`、`internal/wsworker/server.go`、`internal/fileworker/server.go`、三个 `internal/*/rpcserver/server.go` 的 `GetStatus`、三个 `cmd/*/main.go` 的启动日志与 `-regen-key` 文案。
  - master：`internal/master/registry/registry.go`（发现 + 添加 + upsert）、`internal/master/api/host.go`（`WorkerAdd`）、`internal/master/console.go`（路由）、`internal/master/rpcserver/server.go`（注册方法废弃）、`internal/master/server.go`。
  - 配置：三个 worker 的 localcfg 注释与废弃字段说明；`pkg/model/worker.go` 注释。
- **协议面**：`pkg/proto/common.proto`（`WorkerStatus.meta_json`，字段号 9）；`pkg/proto/master.proto`（`RegisterWorker` 标注废弃）；执行 `pkg/proto/protogen.sh` 重新生成 `pkg/proto/*.pb.go`；`docs/rpc-spec.md` §1/§2/§3.1/§3.2/§7。后门模板四棵树与 Beacons 源码**零改动**（本次不涉及路由下标、任务类型、token 传输位置、桶权限）。
- **前端**：`web-client/src/views/C2/NodeManager.vue`（新增）、`web-client/src/router/index.js`、`web-client/src/api/c2.js`。
- **数据**：`worker` 表结构不变，存量台账记录继续可用；master 重启不丢台账。台账被删除或被清空后，节点必须重新添加（不再自动回册）。
- **兼容性**：**BREAKING**。旧 worker 二进制的注册请求被拒绝并提示升级；升级后的 worker 不再自动出现在 master，需操作员添加一次。已存在台账的节点无需重新添加（地址与密钥密文仍有效）。`standalone` / `master_rpc` 字段保留解析但废弃，旧配置文件可继续加载。
