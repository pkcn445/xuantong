# Tasks

## 1. 审批完整参数与按次判定基础设施

- [x] 1.1 `pkg/model/mcp.go`：`McpApproval` 增 `ArgsExecJSON` 列（完整业务参数，凭证类参数沿用掩码规则、业务参数不截断）；`McpSetting` 增 `DangerPatterns` 列（JSON 字符串数组）。新增追加模式的读写与校验助手（每条合法正则、数量与单条长度上限、非法返回具体条目错误），`SaveMcpSetting` 扩展为可同时保存追加清单，非法清单 MUST 拒绝保存。验证：`go test ./pkg/model/ -run Mcp` 新增用例（新列读写、非法正则拒绝、上限裁剪、旧行无完整参数可正常读取）。
- [x] 1.2 `internal/master/mcp/catalog.go`：`Op` 增 `RiskCheck func(args Args) (dangerous bool, hit string, err error)` 字段与注释（按次判定、返回命中原因、err 为参数级错误）。验证：编译通过；`catalog_test.go` 补注册校验不因新字段破坏。
- [x] 1.3 `internal/master/mcp/server.go`：`handleToolsCall` 在 `validateArgs` 后调用 `RiskCheck`——err 返回参数错误；dangerous 走既有拦截分支（拦截响应文本附 `hit` 命中原因，审计内容同样带上）。`createApproval` 同时落 `ArgsJSON`（既有脱敏摘要）与 `ArgsExecJSON`（完整参数）；`ExecuteApproved` 优先按 `ArgsExecJSON` 重放，空则回落 `ArgsJSON`。验证：`server_test.go` 新增用例——按次命中被拦截且带原因、未命中直执、RiskCheck 入参错误不建审批、批准后超长命令（>512 字符）完整重放不截断。

## 2. 危险命令分类器

- [x] 2.1 新增 `internal/master/api/execrisk.go`：内置正则清单常量（Linux+Windows 双侧不可逆模式：rm/rmdir/unlink/mkfs/dd/shutdown/reboot/halt/poweroff/init 0|6/kill 族/userdel/del/erase/rd /s/format/diskpart/taskkill/net user delete 等，词边界锚定避免误伤文件名）与 `matchDangerousCommand(command string, extra []string) (hit string, invalid error)`（extra 预编译失败返回错误）。验证：`execrisk_test.go` 覆盖双侧命中、`cat shutdown.txt` 类不命中、追加模式命中、多行命令逐段判定、内置清单不可被空 extra 关闭。
- [x] 2.2 `internal/master/api/mcp_tools_host.go`：`host.cmd` 挂 `RiskCheck`（读 `mcp_setting` 追加清单合并内置），描述补「命中危险命令模式会被拦截等待人工审批」。验证：`mcp_exec_test.go`/`mcp_task_test.go` 补 host.cmd 拦截与直执两态；快照测试更新描述断言。

## 3. AI 终端中转核心包

- [x] 3.1 新增 `internal/master/termrelay` 包：`Manager`（中转表、归属 key+账号、每 key/全局并发上限、空闲 TTL janitor）与 `Relay`（kind=pty|nc、gorilla WS 客户端连接、读循环进 256 KiB ring、写接口、状态机 attached/waiting/closed）。`Dial(kind, wsURL, meta)` 负责拨号与握手（`?type=c&key=<token>`），凭证只存于 Relay 对象。验证：httptest + gorilla upgrader 伪终端端点单测——pty 帧语义（文本入、二进制出）、nc 挂载回放帧入 ring、拨号失败返回错误。
- [x] 3.2 `Relay` 的 `Exec(command string, waitMs, maxBytes int)`（单会话互斥锁串行：写 command+`\n`、采集窗口内按序取新输出、窗口上限钳制）与 `Read(waitMs, maxBytes)`（只采集不写入）。验证：伪端点回显用例——窗口内输出完整返回、窗口外迟到输出留存缓冲供下次读取、并发 exec 串行不交错、relay 已关闭时报中转不存在。
- [x] 3.3 `Close`（pty 侧先发 "exit" 再关连接并 best-effort CloseSession 回收；nc 侧关连接释放占用）与 `List(keyID)`（本人中转条目）、janitor 空闲回收（回收时同样走 Close 语义）。验证：单测——close 后 relay_id 失效、nc 占用释放（伪端点观察挂载断开）、空闲超时回收、超每 key 上限拒绝。

## 4. MCP 工具族与能力清单

- [x] 4.1 新增 `internal/master/api/mcp_tools_terminal_relay.go`：`host.terminal.relay.open`（`callInternal` 复用 `h.PTYTask` 取 ws 地址与操作员凭证 → `termrelay.Dial`，工具结果只回 relay_id/状态/主机，凭证不出现在结果）与 `exec/read/close/list`；参数含 `relay_id`、`command`、`wait_ms`（钳制）、`max_bytes`。exec 挂 `RiskCheck`（同 2.1 分类器）。open 的业务审计走 `pty_open`（内容注明「AI 中转」+ relay 标识）。验证：`mcp_tools_business_test.go` 补用例（open 不回显凭证、exec 危险命中拦截、close 失效）。
- [x] 4.2 同文件补 `nc.relay.open`（`callInternal` 复用 `h.NcSession` → 挂载并回放进 ring；占用失败透传可读提示）与 `exec/read/close/list`；exec 挂 `RiskCheck`；open 业务审计走 `nc_open`（注明 AI 中转）。验证：同上补用例（占用互斥提示、挂载回放可读）。
- [x] 4.3 `pkg/workersdk/capability.go`：`builtinPtyCapability` 增 `host.terminal.relay.{open,exec,read,close,list}`、`builtinNcCapability` 增 `nc.relay.{...}`、`builtinHTTPCapability` 增 `host.terminal.relay.open`（跨类型声明，同 `host.terminal.open` 先例）；exec 描述注明按次拦截可能。**不改动各清单的 spec 值**。验证：`go test ./pkg/workersdk/`；`mcp_exec.go` 的 `HasCapableMcpNode` 并集路径单测（旧 spec 节点 + 内置清单含新操作 → 工具可见）。
- [x] 4.4 `internal/master/api/mcp_exec.go`：`RegisterMcpTools` 分组挂入 `h.terminalRelayMcpTools()`，头部注释补工具面说明。验证：`mcp_tools_snapshot_test.go` 更新工具清单断言（+10 个工具）；全量 `go test ./internal/master/...` 通过。

## 5. 控制台接口与前端

- [x] 5.1 `internal/master/api/mcp.go`：`McpApprovalList` 每条记录回带 `args_exec`（完整业务参数解析值，凭证类仍为掩码）；`McpStatus` 回带追加模式清单与生效模式数；`McpSettingUpdate` 接受追加清单参数并经 model 校验（要 `mcp:danger` 的既有路由不变，仅扩展请求体）。验证：`mcp_approval_perm_test.go`/新增 api 单测——详情含命令全文、非法清单 400 且清单不变。
- [x] 5.2 `web-client/src/views/mcp/index.vue`（按实际文件名）：审批记录详情弹窗增「完整参数」区块（`args_exec`，等宽展示命令全文）；新增「危险命令追加模式」区块——textarea 编辑 + 保存（错误条目行内提示）、无 `mcp:danger` 时只读、显示生效模式数。验证：`npm --prefix web-client run build` 通过；无头浏览器 DOM 断言（区块存在、非法正则提示、只读态）——模板改动后必须跑 DOM 断言（防 Edit 静默损坏模板）。
- [x] 5.3 `web-client/src/api/` 相应模块补 `args_exec`/`danger_patterns` 字段透传。验证：`npm --prefix web-client test` 全绿。

## 6. 文档同步

- [x] 6.1 **proto 不变确认**：`pkg/proto`、Beacons 模板树、`pkg/routes` 零改动；未运行 protogen。验证：`git status` 无上述目录改动；全量编译通过。
- [x] 6.2 `docs/mcp-tools.md`：工具目录补 10 个中转工具与按次判定说明、审批完整参数列说明、`host.cmd` 风险口径变化；工具总数更新。验证：与注册表快照测试输出对照一致。
- [x] 6.3 `CLAUDE.md`：MCP 章节补「AI 终端中转」小节（架构边界：AI 路径字节流经 master、浏览器路径不变；按次 RiskCheck 与分类器；mcp_approval/mcp_setting 新列）。验证：逐句与 delta requirement 对照无冲突。
- [x] 6.4 `dsh-plugin-xuantong/README.md`：「对接时的边界」更正——代理转发工具已存在、终端中转工具族已提供（`host.terminal.relay.*` / `nc.relay.*`），并注明危险命令经 master 按次拦截。验证：文中不再有「没有 NC / PTY / 代理会话工具」的过时表述。

## 7. 回归、E2E 与收尾

- [x] 7.1 回归：`go test ./internal/master/... ./pkg/model/... ./pkg/workersdk/...` 全绿；`gofmt -l` 无输出；`npm --prefix web-client test` 全绿。验证：命令输出。
- [x] 7.2 `/tmp/xt-run` 真机（master + http + pty + nc）：创建 MCP key → `tools/list` 含 10 个新工具（旧节点不升级不探活即可见）；PTY 链路：`relay.open` → 等后门接入 → `exec` 回显命令输出；NC 链路：`nc 127.0.0.1 4444` 伪反弹 → `nc.relay.open`（回放可读）→ `exec` 回显；占用互斥（open 第二把 key 被拒）→ `close` 释放。验证：每步响应/终端输出符合预期。
- [x] 7.3 审批与分类器 E2E：`host.cmd` 传 `rm -rf` 类命令 → 返回 `approval_id` 与命中原因 → 控制台详情见命令全文 → 批准 → `host.task.get` 查到按完整命令执行的任务；普通命令直执；#/mcp 追加一条自定义模式并验证命中拦截、非法正则保存被拒。验证：审批记录状态流 `pending→approved`、执行日志两条（拦截 + 批准执行）、统计各计一次拦截。
- [x] 7.4 生命周期 E2E：中转空闲超时被回收（临时把 TTL 调短或以单测为准）后 `exec` 返回中转不存在；master 重启后 relay_id 全部失效；每 key 打开第 5 条被拒。验证：响应与日志。
- [x] 7.5 `openspec validate --all` 通过（既有 5 个 spec 的 strict 超长基线失败不算回归，见记忆 `openspec-strict-baseline-failures`）。

## Workflow follow-up

- 评审通过后运行 `/opsx:apply "mcp-ai-terminal-relay"` 实施本清单。
- 实施完成、tasks 全部勾选并完成 7.2–7.4 手工 E2E 后，按项目流程归档变更。
