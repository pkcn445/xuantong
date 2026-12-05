# Proposal

## Why

凭据本（平台级凭据资产层）在控制台只列条目、不回显明文，落到实际使用上是一道自找的障碍：

- **作战时拿不回凭据**。凭据本里的口令/私钥是横向投递（0xB8）的作战资产，投递前操作员往往要确认「这条凭据到底是哪个口令」——现在只能看到用户名、类型、备注与使用次数，想核对内容只能删掉重录，或去别的机器上翻当初的输入记录。
- **替换即盲**。替换凭据时表单要求重新输入明文，但界面上无从对照旧值，填错就静默覆盖掉一条有效凭据。
- **跨节点资产无法自查**。凭据不绑定监听器、各监听器通用，是跨节点复用的资产；列表不给明文，操作员就没法在控制台里盘清手上到底有哪些可用口令。

不做这件事的后果：凭据本只当「密文仓库」用，明文仍散落在操作员的输入历史、终端回滚与聊天记录里——风险没有降低，只是从平台里挪到了平台外。

## What Changes

- **新增**：master 路由 `POST /api/v1/c2/cred/get`（需 `host:danger`），按需回显**一条**凭据的明文。请求体携带目标文件节点与凭据 id（与既有凭据本路由同构）；响应回 `id`/`username`/`kind`/`secret`。明文只在这一次响应里出现——master 不落库、不缓存、不进日志。
- **审计**：新增动作 `cred_get`，只记凭据 id、用户名、节点名与操作人；明文正文绝不进任何持久化记录。
- **前端**：文件管理页「凭据本」分区新增「凭据材料」列与「明文」按钮（列表默认不带明文，点击才取回，可复制、可再次隐藏）；页面刷新即清空已取回的明文。
- **前端**：凭据本分区**去掉「文件名」列**——凭据不是文件对象，那一列在该分区恒为空，属于分区语义错配。
- **复用既有通道**：回显走 `FileWorkerService.GetCredential`（该方法本就返回明文，原先只被 0xB8 编排使用），因此不新增 proto 方法、不改消息形状、不改节点侧实现；节点侧照旧审计每次读取并累计 `use_count`/`last_used_at`。
- **spec 冲突与取舍**：`credential-store` 现行要求「任何接口（含列表与 MCP 工具结果）MUST NOT 提供该凭据的明文查询」，`console-webui` 现行要求凭据本分区「MUST NOT 回显明文」，与本提案直接冲突。取舍是**保留「列表不带明文」的存储与展示口径，只放开一条显式的按需查询接口**：列表、日志、审计与 MCP 工具仍不携带明文。

## Capabilities

### Modified Capabilities

- `credential-store`：新增明文回显路由与权限档位；存储模型、桶权限与投递消费边界不变。
- `console-webui`：凭据本分区新增明文查看入口、去掉「文件名」列。

## Impact

**受影响的进程**：master（新增一条控制台路由与一个审计动作）、fileworker（**代码不变**——`GetCredential` 早已返回明文，只是新增了一个调用方）、web-client（凭据本分区表格与脚本）。

**受影响的代码/文件**：

- `internal/master/api/cred.go`（新增 `CredGet`）、`internal/master/console.go`（注册路由）、`pkg/model/audit.go`（`cred_get` 动作）。
- `internal/master/api/cred_test.go`（新增用例）。
- `web-client/src/api/files.js`（`getCredentialSecret`）、`web-client/src/views/file/index.vue`（凭据材料列、明文按钮、文案）。
- 文档：`docs/rpc-spec.md`（`GetCredential` 语义行）、`sdk/spec/rpc/fileworker.md`（同）、`sdk/CHANGELOG.md`、`CLAUDE.md`。

**协议面**：**不涉及 proto 变更**——`GetCredential` 早已存在且返回明文，只是新增调用方；`sdk/proto`、Beacons 模板树、`sdk/spec/rpc-manifest.json` 均不变（方法集与消息形状未动）。

**兼容性**：旧文件节点（未实现 `GetCredential`）回 `UNIMPLEMENTED`，master 提示「文件节点未升级」；`cred_store_v1` 能力探测口径不变。
