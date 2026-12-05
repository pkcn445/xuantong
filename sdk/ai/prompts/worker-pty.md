---
id: worker-pty
type: project
title: 终端节点
---

# 项目提示词：终端节点（`kind=pty`，`spec=pty/v1`）

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目与功能包。
- 本项目 RPC 面很小（2 个业务方法），**主要工作量在终端数据面**：读 `ai/packs/terminal-plane.md` 与 [`spec/data-plane-cipher.md`](../../spec/data-plane-cipher.md)。
- 字段/错误语义以 [`spec/rpc/ptyworker.md`](../../spec/rpc/ptyworker.md) 与 [`proto/ptyworker.proto`](../../proto/ptyworker.proto) 为准。
- 动手前向开发者复述：2 个业务方法 + 终端 WebSocket 数据面（浏览器侧 + 被控端侧配对），确认后开始。

## 1. 目标与交付物

实现一个**终端节点**，承载「超级终端」会话：

- master 为某台主机申请终端会话时调用你的 `CreateSession`；
- 你铸发**双侧凭证**（后门侧 32 位 hex 会话密钥 + 操作员侧 token），返回终端 WebSocket 对外地址；
- 浏览器与被控端各自直连你的终端端点，你按会话标识把两条连接对接成双向管道；
- **终端字节流不经过 master，也不经过 RPC 服务**。

交付物：节点二进制（`RunCLI`）+ 终端数据面服务 + 配置说明 + 交付说明（数据面地址/路由、已实现能力、已知限制、验证记录）。

最低合规 L2。

## 2. 开工前必读

1. [`ai/master-contract.md`](../master-contract.md)。
2. [`spec/rpc-contract.md`](../../spec/rpc-contract.md) —— 通用规则；终端字节流不得走 RPC。
3. [`spec/rpc/ptyworker.md`](../../spec/rpc/ptyworker.md) —— `CreateSession` / `CloseSession` 字段语义。
4. [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §5.3 —— 终端面数据协议（配对、鉴权、帧）。
5. [`spec/data-plane-cipher.md`](../../spec/data-plane-cipher.md) —— v3（AES-128-GCM）与能力声明。
6. [`spec/beacon-development.md`](../../spec/beacon-development.md) §7 —— 后门侧 0xB3 对接义务。
7. 功能包：`capability-manifest`（必读）、`terminal-plane`（数据面，必做）。

## 3. 必须实现的 RPC（`ptyworker.Service`，全部必需）

| 方法 | 要点 |
|---|---|
| `CreateSession` | 请求含 `host_id`/`username`/`role`/`ttl_seconds`；预建会话并铸发双侧凭证；应答含 `session_id`、`ws_addr`、`beacon_key`（32 位 hex）、`operator_token`、`expires` |
| `CloseSession` | 结束会话、关闭已接入连接、使未消费凭证失效；会话不存在可幂等 `ok=true` |
| `GetStatus` | 由 SDK 组装；`meta_json` 必须含 `public_addr`、`route_path`、`features`（必须含 `dp_key_v1`） |

强制要求（详见规范）：

- `ws_addr` 必须是**浏览器与被控端都能直接拨号的绝对地址**（含 scheme 与主机端口），不能是相对路径或回环地址。
- `beacon_key` 与 `operator_token` 必须由密码学随机源**按会话新铸**，不得复用、不得由部署级秘密派生、不得等于节点 `access_key`。
- 两侧凭证各自单次使用、先到先配；凭证消费后立即失效；`beacon_key` 只允许出现在本次 `CreateSession` 应答中。
- 会话 TTL 到期、任一端断开、`CloseSession` 都会结束会话，并应回收另一侧凭证。
- 业务失败（主机不支持、凭证容量满等）用 `ok=false` + 原因，不用 gRPC 错误码。

## 4. 装配方式

```go
opts := ptyworker.Options{
    ConfigPath: "./pty_sdk.json",
    Name:       "my-pty",
    PublicAddr: "10.0.0.5:27004",  // 终端数据面对外地址 -> meta_json.public_addr
    Listen:     ":27004",          // 本地监听（SDK 不启动服务，供你绑定）
    RoutePath:  "/pty/8f3c1d2e",   // 终端端点随机路径，重启复用
    Features:   []string{workersdk.FeatureDPKeyV1}, // 必须声明 dp_key_v1
}
err := ptyworker.RunCLI(context.Background(), myService{}, opts)
```

- `--init` / `--set` / `--regen-key` / `-c` 契约由 `RunCLI` 实现（安装包需要）。
- 配置文件字段：`name`、`rpc_listen`、`rpc_addr`、`public_addr`、`listen`、`route_path`、`keys.access_key`。
- 不声明 `dp_key_v1` 时 master **fail-closed，不编排超级终端**；节点白做。

## 5. 数据面实现要点（必做）

读 `ai/packs/terminal-plane.md` 后实现：

1. 终端 WebSocket 端点挂在 `public_addr` + `route_path`（如 `ws://10.0.0.5:27004/pty/8f3c1d2e`）。
2. 两类客户端：
   - 浏览器：带操作员凭证（master 铸发的一次性 token）；
   - 被控端后门：带 0xB3 任务第 2 段的 32 位 hex 会话密钥。
3. 任一端先到先挂起，两端到齐后按会话标识配对成双向管道；凭证消费即失效。
4. 帧协议与密文按 `docs/rpc-spec.md` §5.3 与 `spec/data-plane-cipher.md`：v3 = `"v3:" + hex(nonce12 ‖ ct ‖ tag16)`，AAD = `vb3|req|rsp|<SHA-256(会话密钥) 前 8 字节 hex>`；双方都声明 v3 才用 v3，声明后拒绝弱格式。
5. 被控端 0xB3 内容为 `终端ws地址|32hex会话密钥|可执行路径`；终端进程由后门在目标机拉起，节点只负责中继字节流。
6. 会话的创建/关闭与 RPC 的 `CreateSession`/`CloseSession` 对应；`CloseSession` 要能让未接入凭证失效。

## 6. 实施步骤（逐步验收）

1. **骨架**：Go 模块 + `replace xuantong/sdk`；实现 `ptyworker.Service` 空实现；`RunCLI` 启动并打印密钥。
   - 验收：`workercheck -kind pty` 退出 0（L1/L2 形状）。
2. **会话与凭证**：实现会话表、TTL 回收、双侧凭证铸发（`crypto/rand`）、`CloseSession` 回收。
   - 验收：单测覆盖：凭证不重复、`beacon_key` 32 位 hex、`operator_token` 单次、`CloseSession` 幂等。
3. **数据面端点**：WebSocket 服务 + 路由 + 两类客户端鉴权 + 配对 + 字节转发。
   - 验收：模拟浏览器端 + 模拟被控端，两端连通后互发字节；断开一侧另一侧收到 EOF。
4. **v3 密文**：实现能力声明帧与 v3 帧；旧端回落 v2/v1 的兼容按规范。
   - 验收：双端 v3 时弱格式被拒；单端旧格式仍可通信。
5. **联调 master**：添加节点、探活；在在线主机详情打开「超级终端」。
   - 验收：终端能执行命令并回显；关闭后会话凭证失效；`CreateSession`/`CloseSession` 在任务日志可见。
6. **收尾**：`go test ./...`、`workercheck`、交付说明。

## 7. 验收清单

- [ ] `go build ./...` / `go vet ./...` / `go test ./...` 通过；
- [ ] `workercheck -kind pty` 退出码 0；
- [ ] `meta_json` 含 `public_addr`/`route_path`，`features` 含 `dp_key_v1`；
- [ ] `CreateSession` 返回 `beacon_key` 32 位 hex、`operator_token` 非空、`ws_addr` 绝对地址；
- [ ] 凭证单次使用、不落库/不日志；`CloseSession` 回收；
- [ ] 数据面配对成功、断开正确传播；v3 协商与 fail-closed 生效；
- [ ] master 控制台打开超级终端并交互成功。

## 8. 常见错误

- `ws_addr` 返回相对路径或 `127.0.0.1`，浏览器/后门拨不到。
- `beacon_key` 固定、复用或直接用 `access_key` 充当。
- 未声明 `dp_key_v1` 却实现会话密钥（master 不编排）。
- 把终端字节流塞进 gRPC 服务，或让字节流经过 master。
- 同一会话允许两台浏览器/两个后门重复接入，凭证不失效。
- `CloseSession` 不做任何事，导致 master 编排失败时凭证长时间残留。
