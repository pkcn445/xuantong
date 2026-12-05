# Design

## 取舍

### 为什么风险档是 normal 而不是 dangerous

MCP 的 dangerous 档会把工具的**执行结果**写进 `mcp_approval.result_json`（`internal/master/mcp/server.go` 的 `UpdateMcpApprovalResult`），并在控制台审批详情里展示。凭据明文一旦走这条路径就会**落库**——正好违反「明文不落任何持久化记录」的设计不变量。

因此 `file.cred.get` 取 normal 档：直接执行、不建审批记录，明文只在本次工具结果里出现一次，审计（`mcp_tool_call` 与 `cred_get`）只记 id、用户名与节点名。

代价是这条工具没有人工审批这道闸。取舍理由：它的权限档是 `host:danger`（与凭据本的录入/替换同档），绑定账号本来就持有删主机文件、注入、清日志等破坏性操作；读一条凭据的明文在这些能力面前不是新的暴露面。用审批换持久化风险，是更差的交换。

### 为什么复用控制台的 `CredGet` handler

`callInternal` 机制本来就是 MCP 工具复用控制台 handler 的既定做法（`file.cred.list` / `put` / `del` 都走这条）。复用带来三件事：权限判定与审计口径完全一致（同一个 handler、同一套 `requirePerm` 与 `h.audit`）、不新增 RPC、不新增节点侧实现。

### 为什么要在 SDK 的能力清单里声明这个操作

master 组装 MCP 工具目录时按「节点自述优先」过滤：`tools/list` 只列出**至少一个**对应类型的节点在其有效能力清单里声明过的操作。能力清单是「节点支持哪些业务操作」的如实声明——文件节点实现了 `GetCredential`，就该声明它。

因此：

- `sdk/workersdk/capability.go` 的文件节点内置清单新增 `file.cred.get`；
- `sdk/fileworker/run.go` 的 `CredentialStore` 能力门把这个操作 id 纳入——未实现凭据本可选接口的第三方文件节点 MUST NOT 声明它，否则 master 会把工具暴露给一个调用必回 `UNIMPLEMENTED` 的节点。

代价是**可见性有升级门槛**：老文件节点的自述清单里没有这一项，工具对它们不出现（fail-closed）；文件节点升级到含该声明的版本并在节点管理**探活一次**（刷新台账里的 `capability_json`）后才出现。这是平台既有的能力声明口径，不是本次引入的新机制。

## 非目标（Non-Goals）

- **不改存储模型与桶权限**：`file_cred` 表仍无明文列，`cred` 桶对数据面仍一律拒绝。
- **不给 MCP 面开批量导出**：一次只回一条。
- **不改其它凭据本工具的风险档**：`put` / `del` 仍走审批，`list` 仍只给元数据。
- **不改 proto 与节点 RPC**：不新增方法、不改消息形状。
- **不做凭据轮换/有效期**：与本次改动无关。

## 风险

- **明文进入 AI 上下文**：这是本提案的目的。它落在 AI 侧的对话记录与日志里，风险面比人工点击大——因此权限档挂在 `host:danger` 而不是 `host:view`，并写审计可追溯「谁在什么时候取走了哪条凭据」。
- **管理网络被嗅探**：明文经 master→节点 gRPC 的边界与 `relay_key` 相同（管理网络必须受信），与控制台回显同等待遇。
