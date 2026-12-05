# Proposal

## Why

控制台已经能按需回显凭据明文（`2026-11-28-cred-plaintext-reveal`），但 MCP 面仍只有元数据：AI 能看到「有哪条凭据、用户名是什么」，却拿不到内容，于是横向投递只能走「现用现弃的内联凭据」——每次投递都要人把口令再敲一遍，凭据本在这个场景下等于没上线。

- **AI 编排断了链**。凭据本是横向投递的作战资产，AI 侧最自然的用法是「取凭据 → 引用/投递 → 回收结果」，现在中间那一步断了。
- **人肉转录是新的泄露点**。操作员为了喂 AI，把口令从控制台复制到聊天框——明文从平台内挪到了平台外，和平台刻意不落库的设计正好相反。
- **同一份凭据两套口径**。控制台能看、MCP 不能看，两边的能力模型不一致。

不做这件事的后果：AI 侧要么放弃用凭据本（回到每次手输），要么继续走人肉转录——两条路都比「一条工具」更慢、更不安全。

## What Changes

- **新增**：MCP 工具 `file.cred.get`（标题「读取凭据明文」），参数 `file_node`（文件管理节点名）+ `id`（凭据 id），按需回显**一条**凭据的明文与元数据。执行器复用控制台既有的 `CredGet` handler（`POST /c2/cred/get`），不改协议、不新增节点方法。
- **权限**：工具要求 `host:danger`（与控制台明文回显接口同档），按 key 绑定账号的**实时**权限解析。
- **风险档 normal（直接执行，不走人工审批）**：这是本提案的关键取舍——危险档会把工具**执行结果**写进 `mcp_approval.result_json`，明文就会落库。normal 档不建审批记录，明文只在本次工具结果里出现一次。
- **可见性**：工具是否出现在 `tools/list` 取决于文件节点的能力清单是否声明 `file.cred.get`（master 按「节点自述优先」组装工具目录）。因此 `sdk/workersdk/capability.go` 的**文件节点内置能力清单**新增该操作，SDK 的 `fileworker` 能力门（`CredentialStore` 可选接口）同步纳入该操作 id——未实现凭据本的文件节点 MUST NOT 声明它。
- **凭据本其它工具语义不变**：`file.cred.list` 仍只列元数据，`file.cred.put` 仍走审批且只回 id，`file.cred.del` 仍走审批。
- **spec 冲突与取舍**：`mcp-service` 现行要求「工具参数与返回 MUST NOT 含明文口令、哈希、私钥」，`credential-store` 现行要求「MCP 工具结果 MUST NOT 携带明文」，与本提案直接冲突。取舍是**只放开这一条显式的按需工具**：列举类工具与审批快照仍不得携带明文。

## Capabilities

### Modified Capabilities

- `mcp-service`：凭据本工具集新增 `file.cred.get`（normal 档、需 `host:danger`、不进审批队列）。
- `credential-store`：明文的暴露面从「控制台路由」扩到「控制台路由 + 这一条 MCP 工具」，其余口径不变。

## Impact

**受影响的进程**：master（新增一个 MCP 工具注册项）、fileworker（**节点侧无新代码**——`GetCredential` 早已实现；但自述能力清单需随 SDK 升级，升级后要在节点管理**探活一次**才会出现在 `tools/list`）、第三方文件节点实现者（SDK 的能力门新增一个操作 id）。

**受影响的代码/文件**：

- `internal/master/api/mcp_tools_file.go`（注册 `file.cred.get`）。
- `sdk/workersdk/capability.go`（文件节点内置能力清单新增该操作）、`sdk/fileworker/run.go`（`CredentialStore` 能力门纳入该操作 id）、`sdk/fileworker/sdk.go`（`GetCredential` 注释口径）。
- `vendor/xuantong/sdk/workersdk/capability.go`（主仓 vendor 同步，用 `go mod vendor -o` 预检后落盘）。
- `internal/master/api/mcp_tools_cred_test.go`（新增用例）、`internal/master/api/testdata/mcp_tools_list.snapshot.json`（工具目录快照）。
- 文档：`docs/mcp-tools.md`（工具数与路由映射）、`sdk/CHANGELOG.md`、`CLAUDE.md`。

**协议面**：**不涉及 proto 变更**——`FileWorkerService.GetCredential` 早已存在；`sdk/proto`、Beacons 模板树、`sdk/spec/rpc-manifest.json` 均不变。

**兼容性**：未升级的文件节点按自述清单判定，`file.cred.get` 不出现在 `tools/list`（fail-closed）；升级并探活后出现。老 key 不受影响（权限按绑定账号实时解析）。
