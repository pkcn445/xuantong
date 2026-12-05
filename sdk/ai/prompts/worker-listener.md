---
id: worker-listener
type: project
title: 监听器节点（协议中立）
---

# 项目提示词：监听器节点（协议中立）

## 0. 使用方式（AI 必读）

- 本文件是「项目提示词」；开工前先读根目录 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目。
- 开发者选择的**功能包**见菜单；每选一个，就读对应 `ai/packs/<id>.md` 并按其验收。
- 本文件不重复协议字段定义；遇到字段/错误语义，以 [`spec/rpc-contract.md`](../../spec/rpc-contract.md)、[`spec/rpc/listenerworker.md`](../../spec/rpc/listenerworker.md) 与 [`proto/listenerworker.proto`](../../proto/listenerworker.proto) 为准。
- 动手前先向开发者复述：本项目要实现 10 个必需方法、哪些可选接口/features/能力操作；确认后开始。

## 1. 目标与交付物

实现一个 **`kind=listener` 的监听器节点**，能被已部署的 master 通过 `vb.ListenerWorkerService` 添加、探活、管理主机、下发任务、取回结果。

监听器是**协议中立**的：master 不关心你与后门之间怎么通信。你需要自己定义并实现：

- 与后门的控制协议（传输、加密、上线握手、心跳、取任务、回结果）；
- 主机台账/会话状态（在线判定、进程与目录缓存、任务队列）；
- 任务队列与结果回写（`(host_id, token)` 精确匹配）。

你**不需要**也不应该实现：文件面/终端面/代理面/横向链路的数据面（它们由后门直连对应节点），以及 master 侧的权限、审计、MCP。

交付物：

1. 可运行的节点二进制（`main.go` + `RunCLI`）；
2. 一份 `config.json` 示例（或说明 `--init` 生成）；
3. README/交付说明：协议标识、已实现能力、未实现能力、已知限制、验证记录；
4. 可选：`xt-package/1` 安装包（另读 `ai/prompts/package.md`）。

**最低合规等级 L2**；暴露可选能力需 L3；交付安装包需 L4（见 [`spec/conformance.md`](../../spec/conformance.md)）。

## 2. 开工前必读（按顺序）

1. [`ai/master-contract.md`](../master-contract.md) —— master 如何发现、调用、降级、门控你。
2. [`spec/rpc-contract.md`](../../spec/rpc-contract.md) —— 五套服务共同规则：鉴权、错误语义、GetStatus、凭据卫生、禁止事项。
3. [`spec/rpc/listenerworker.md`](../../spec/rpc/listenerworker.md) —— 19 个方法的逐方法语义（必需 10 + 可选 9）。
4. [`spec/conformance.md`](../../spec/conformance.md) —— 合规等级与 `workercheck`。
5. 按功能包补读：`capability-manifest`、`paged-list`、`builder`、`console`、`host-command`、`plugin-relay`。
6. 参考实现：[`examples/listener-tcp`](../../examples/listener-tcp/)（可运行的 `tcp/v1` 监听器 + 协议级测试）。

## 3. 必须实现的契约

### 3.1 `Service` 接口（10 个必需方法）

实现 `listenerworker.Service`，方法名/签名必须与 proto 逐字一致：

| 方法 | 要点 |
|---|---|
| `ListHosts` | 返回本节点全部主机（在线 + 离线历史）；`HostInfoMsg.id` 是稳定主机标识（如 beacon_id），非空且节点内唯一 |
| `GetHostInfo` | 按 `host_id` 返回单主机；不存在返回空消息（由调用方判空），不要用节点故障表达 |
| `RemoveHost` | 移除主机记录；不存在可幂等 `ok=true` |
| `SetHostRemark` | 备注为空串表示清空 |
| `SendCommand` | **核心**：校验 host 存在 → 把 `content` 原样入本地队列 → 返回稳定非空 `task_id`；不解析、不改写、不截断 |
| `GetTaskResults` | 按 `host_id` + 可选 `task_id`/`type`/时间过滤；排序 `task_time` 倒序、同秒按 `id` 倒序 |
| `ClearTaskResults` | 清空该主机任务结果，行为可审计 |
| `GetFileDir` | 返回目录缓存（0xA4 结果）；缓存不存在返回 `ok=false` + 可读原因，不伪造空目录 |
| `ModConfig` | 校验 `host:port`，更新并持久化 `public_addr`，后续编译/下发使用新值 |
| `GetStatus` | **由 SDK 组装，不要自己实现**；身份字段来自 `Options` 与配置 |

错误语义（强制）：

- 业务失败 → `ok=false` + 可读 `message`，gRPC error 为 nil；
- 可选方法未实现 → `codes.Unimplemented`；
- 令牌错误 → `codes.Unauthenticated`；
- **禁止**用 `Unavailable`/`Internal`/`Unknown` 表达业务失败。

### 3.2 GetStatus 与三份 JSON

通过 `listenerworker.Options` 提供，SDK 负责组装：

```go
opts := listenerworker.Options{
    ConfigPath: "./listener_sdk.json",
    Name:       "my-tcp-listener",
    Protocol:   "tcp/v1",             // 必填，格式 ^[a-z][a-z0-9-]{1,15}/v[0-9]{1,3}$
    PublicAddr: "10.0.0.5:27001",     // 后门回连地址 -> meta_json.public_addr
    Listen:     ":27001",             // 数据面本地监听（SDK 不启动服务，供你绑定）
    ExtraMeta:  map[string]any{"port": 4444}, // -> meta_json.extra，master 只展示
    Features:   []string{"console_v1"},       // 必须与实现的可选接口一致
    Capability: nil,                  // nil = 最小缺省清单；完整清单见 capability-manifest 功能包
    Stats:      func() listenerworker.Stats { ... }, // 可选
}
err := listenerworker.RunCLI(context.Background(), myService{}, opts)
```

- `meta_json.protocol` 必须等于 `spec`（SDK 保证）。
- `meta_json` 不得含 `access_key`、私钥、会话密钥、凭据。
- 能力清单是**整体采用**语义：给了就是完整清单；不要声明未实现的操作（见 `capability-manifest` 功能包）。

### 3.3 可选接口（按功能包选择，不要全上）

| 可选接口 | 功能包 | 必须声明的 feature |
|---|---|---|
| `PagedLister` | `paged-list` | 无（分页不是业务操作） |
| `Builder` | `builder` | `builder_v1` |
| `ConsoleProvider` | `console` | `console_v1` |
| `HostCommandProvider` | `host-command` | `host_command_v1` |
| `LateralProvider` | 另开项目 `lateral` | `lateral_v1`（且必须同时实现 `Builder`）；开启 `lateral.relay` 白名单中继时另声明 `lateral_relay_v1` |

规则：实现了可选接口就必须声明对应 feature；声明了就必须实现。SDK 启动期会校验，不一致直接失败。

### 3.4 你自己的控制协议（本 SDK 不约束）

- 传输/加密/握手/心跳/任务取送由你定义；建议参照 `docs/rpc-spec.md` §7 的公开语义（任务类型、内容格式是 master 与后门的契约，监听器只搬运）。
- 主机在线判定用节点侧内存会话状态；不要把「master 能拨通节点」当成主机在线。
- 结果必须带原任务令牌回写（内置参考用纳秒时间戳作为 token，按 `(host_id, token)` 精确匹配；不要按"最新一条"猜）。
- 未知任务类型必须原样送达后门，由后门回报「不支持该功能」；不要维护会拒收新类型的白名单。

## 4. 实施步骤（每步都可验收）

1. **工程骨架**
   - 新建 Go 模块；`go.mod` 加 `require xuantong/sdk v0.0.0` + `replace xuantong/sdk => <SDK 路径>`（或 `go work use`）。
   - `go build ./...` 通过；`import "xuantong/sdk/listenerworker"` 与 `pb "xuantong/sdk/proto"` 可解析。
   - 验收：`go vet ./...` 无输出。

2. **最小节点**
   - 实现 `Service` 全部 10 个方法的最小返回（`ok=true` 或空列表；先不做真实业务）。
   - `main` 调 `listenerworker.RunCLI`；启动后终端打印 16 位接入密钥，`key.txt` 生成。
   - 验收：`go run ./cmd/workercheck -addr 127.0.0.1:7970 -key <key> -kind listener` 退出码 0（此时至少 L1/L2 形状）。

3. **真实主机台账与任务队列**
   - 实现你的协议：后门上线 → 写主机会话；心跳续期；离线判定；任务 FIFO；结果回写。
   - 进程/目录缓存通道（0xA2/0xA4）写入 `HostInfoMsg.process/process_json/process_at` 与 `GetFileDir`。
   - 验收：模拟一台后门主机上线，`ListHosts` 能看到；`SendCommand` 下发一条 `0xA1`，后门回结果后 `GetTaskResults` 能按 `task_id` 取回。

4. **功能包逐个实现**
   - 每选一个功能包，读 `ai/packs/<id>.md`，实现后单独跑验收，再进入下一个。
   - 验收：`workercheck` 对应方法显示 PASS（能力实现）或 DEGRADED（明确不实现）。

5. **联调 master**
   - 在控制台「节点管理」添加节点（IP + gRPC 端口 + 16 位密钥），点探活。
   - 验收：节点列表显示 `kind=listener`、`spec=<你的协议>`、`features`/能力与实现一致；至少跑一次 `ListHosts`/`SendCommand`。

6. **收尾**
   - `go test ./...`；`go vet ./...`；`workercheck` 退出 0。
   - 写交付说明（协议、能力、限制、验证记录）。
   - 需要安装包时转 `ai/prompts/package.md`。

## 5. 网络与部署

- `rpc_listen` 缺省只绑回环；跨机部署显式改 `0.0.0.0:<端口>` 或具体网卡，并配置 `rpc_addr` 为 master 可达地址。
- `public_addr` 是后门回连地址，必须真实可达；不要填回环。
- 管理端口不得直接暴露公网；跨机走内网 / VPN / SSH 隧道。
- 节点启动不联系 master；master 按需拨号。启动顺序无关。

## 6. 验收清单

- [ ] `go build ./...`、`go vet ./...`、`go test ./...` 通过；
- [ ] `workercheck -kind listener` 退出码 0，目标等级达到项目要求；
- [ ] 正确密钥可调用、错误密钥返回 `UNAUTHENTICATED`；
- [ ] 业务失败 `ok=false` 且节点保持在线；可选方法未实现回 `UNIMPLEMENTED`；
- [ ] `SendCommand` 返回稳定 `task_id`，`GetTaskResults` 可按它取回；
- [ ] `GetStatus` 的 `kind/spec/meta_json/capability_json` 正确；
- [ ] 能力清单不包含未实现的操作，features 与实现一致；
- [ ] 应答/日志/任务摘要中不出现 `access_key`、会话密钥、凭据正文；
- [ ] master 控制台完成一次真实业务并取回结果。

## 7. 常见错误（反例，会被判不合规）

- `SendCommand` 解析 `0xA8` 内容并「修正」成自己的格式；或未入队就返回 `ok=true`。
- `task_id` 为空或每次查询都变化。
- 用 `codes.Unavailable` 表示「主机离线」；用 `ok=false` 伪装可选方法未实现。
- `meta_json` 里放 `access_key` 或 payload secret；能力清单声明 `host.inject` 但通道根本不支持 `0xB4`。
- 实现 `Builder` 却没声明 `builder_v1`（master 看不到入口），或声明了却没实现（master 下发必然失败）。
- `ListHostsPaged` 未实现却返回全量结果伪装分页。
- 把主机在线判定写成「master 能拨通我」而不是「后门会话还活着」。
