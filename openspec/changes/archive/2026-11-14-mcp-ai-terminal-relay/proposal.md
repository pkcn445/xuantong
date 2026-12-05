# Proposal

## Why

MCP 面是 AI 操作员操作平台的唯一入口，但终端会话类工具（`host.terminal.open` / `nc.host.session`）只把一次性凭证与 ws 地址回给调用方——浏览器能凭凭证直连 worker，AI（无状态 HTTP 的 JSON-RPC 客户端）无法持有 WebSocket，终端与 NC 反弹 shell 对 AI 等于完全不可用（`dsh-plugin-xuantong/README.md` 的「对接边界」已明确点名该缺口）。

同时存在两个既有的安全/正确性缺口：

1. **危险命令不经审批**：MCP 风险档是工具级静态的，`host.cmd`（0xA1）为 normal 档直接执行，`rm -rf`、`shutdown`、`format` 等不可逆命令与普通命令同样直达被控端，违背「破坏性操作需人工把关」的平台原则。
2. **审批参数被截断后重放**：`mcp_approval.ArgsJSON` 存的是脱敏摘要（字符串截 512 字符、凭证掩码），批准后 `ExecuteApproved` 按这份摘要重新执行——一旦出现长参数工具（终端命令正是此类），批准后执行的会是**被截断的命令**，既不忠实也不安全。

不做此变更，AI 操作员在渗透作业中无法接管终端会话（交互式工具、需要 tty 的命令、NC 反弹 shell 全部不可达），只能退回异步 0xA1 盲打；破坏性命令持续绕过审批；审批重放的截断隐患随参数长度暴露。

## What Changes

- **master 新增 AI 终端中转（`internal/master/termrelay`）**：master 以「又一个操作员客户端」的身份直连 pty / nc 节点的既有终端 WebSocket 端点，进程内维护中转会话——PTY / NC 两类、每会话输出滚动缓冲、归属 MCP key 校验、单会话命令串行、空闲 TTL 与数量上限的后台回收。终端凭证（操作员 token、ws 地址）只留 master 内存。
- **MCP 新增两组终端中转工具族**：`host.terminal.relay.{open,exec,read,close,list}`（open 复用既有 CreateSession → 0xB3 编排，master 自己拨 ws、不把凭证回给调用方，返回 `relay_id`；exec 写入命令并在采集窗口内回读新输出）与 `nc.relay.{open,exec,read,close,list}`（open 铸发一次性凭证并挂载、占用语义与人工终端一致、挂载即回放 scrollback）。代理转发工具族（`proxy.forward.*`）**已存在，本次不新增**。
- **MCP 注册表支持按次风险判定（`RiskCheck`）**：`tools/call` 在参数校验后调用工具声明的按次判定；命中 dangerous 即走既有拦截路径（落 pending 审批、返回 `approval_id`、按拦截计数），批准后按存储的完整参数执行一次、不重判。
- **危险命令分类器**：内置正则清单（Linux + Windows 双侧的删除/格式化/关机重启/终止进程/删用户等不可逆模式，代码常量、常开）+ `mcp_setting` 追加模式清单（控制台「MCP 服务管理」页编辑，要 `mcp:danger`，非法正则拒绝保存）；作用于 `host.cmd`、`host.terminal.relay.exec`、`nc.relay.exec` 三个命令入口。
- **审批记录增完整参数列（`mcp_approval.args_exec_json`）**：拦截时同步持久化完整业务参数，批准后按它忠实重放（旧行无此列回落摘要参数，兼容存量）；控制台审批详情展示完整业务参数（命令全文）供审批人决策，凭证类参数仍掩码。
- **能力清单**：`pkg/workersdk/capability.go` 的 pty / nc / http 内置清单追加中转操作 id（`host.terminal.relay.open` 跨类型声明进 http 与 pty，同 `host.terminal.open` 先例）。**不提升规范标识**：中转不依赖任何新 worker RPC，并集规则下旧节点升级 master 后即得可用工具（与 `file/v2` 因新 RPC 而提升的场景不同）。
- **文档**：`docs/mcp-tools.md`（工具目录与计数口径）、`CLAUDE.md`（MCP 章节）、`dsh-plugin-xuantong/README.md`（「没有 NC / PTY / 代理会话工具」的边界表述更正）。`docs/rpc-spec.md` 与 `pkg/proto` **无协议变更**。

## Capabilities

### New Capabilities

- `mcp-terminal-relay`: AI 终端中转——master 侧中转会话架构与浏览器路径的边界、PTY / NC 两组工具族语义（配对不等待、占用互斥、回放）、中转会话生命周期（归属、TTL、上限、串行）、凭证只留内存与审计口径。

### Modified Capabilities

- `mcp-service`: 「危险操作拦截并等待人工审批」引入按次风险判定入口；「拦截与审批记录持久化并可查询」增加完整参数持久化、忠实重放与控制台全文展示；「MCP 调用按口径计数」的拦截口径覆盖按次判定命中；新增「危险命令按调用参数动态判定」requirement（分类器规则、配置面与作用入口）。
- `console-webui`: 「控制台提供 MCP 服务管理模块」增加审批详情的完整业务参数展示与「危险命令追加模式」配置区块。

## Impact

- **协议面**：`pkg/proto` **不变**（不新增/修改任何 RPC、任务类型、路由下标、token 位置、桶权限）；后门模板与 Beacons 源码**零改动**（0xB3 / 0xA1 / 终端 WS 端点协议均原样复用）；规范标识（spec）不变。
- **进程**：仅 master——`internal/master/termrelay/`（新包）、`internal/master/mcp/`（`Op.RiskCheck`、server 拦截分支、完整参数重放）、`internal/master/api/`（`mcp_tools_terminal_relay.go` 新文件、审批列表接口、分类器）、`pkg/model/mcp.go`（`mcp_approval` 增列 + `mcp_setting` 增列，GORM 自动迁移）、`pkg/workersdk/capability.go`（内置清单追加操作声明，master 与 worker 共用常量、worker 侧无行为变化）；前端 `web-client` 的 #/mcp 页（审批详情全文 + 追加模式编辑）。
- **兼容性**：非破坏。存量 MCP 工具行为不变（`host.cmd` 仅在命中危险模式时从直接执行变为拦截审批，属预期收紧）；存量审批记录无完整参数列，批准执行回落既有摘要参数路径；旧 worker 无需升级、无需探活。
- **运维注意**：AI 中转路径的终端字节流经过 master（AI 只有 MCP HTTP 面，无直连能力）；浏览器终端路径的「字节流不经 master」保持不变。升级 master 后 AI 即可用中转工具，无需任何节点操作。
- **范围外**：见 design.md 的 Non-Goals（不改 proto、不做 worker 侧 gRPC exec、不新增代理转发工具、不覆盖 `host.exec`、不做命令语义解析、中转会话不跨 master 重启持久化）。
