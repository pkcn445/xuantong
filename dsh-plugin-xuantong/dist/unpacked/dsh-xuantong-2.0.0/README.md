# 玄同作战台（DSH 插件）

面向 [玄同（Xuantong）C2 平台](../CLAUDE.md) 的 DSH（DeepSeek Harness）插件。v2 在原有「会话视图」之上补齐了**红队场景自动化**：

- **面板**：左侧栏「玄同作战台」，浏览会话/节点/NC/代理/审批/调用统计/MCP 工具，并新增「作战编排」页签跑场景。
- **13 个红队场景 playbook**：侦察、凭据、提权面、横向测绘/投递、权限维持、文件收集、代理隧道、收尾、复盘、综合评估链；Windows / Linux 命令自动选择，任务结果自动轮询，危险操作走人工审批后可续跑。
- **3 个 Agent 工具**：`xuantong`（原始 MCP 桥）、`xuantong_ops`（playbook 编排）、`xuantong_report`（行动报告数据包 + ATT&CK 矩阵 + 报告提示词）。
- **3 个技能**（`ctx.skills` 注册，模型按需加载）：平台操作手册、场景编排手册、ATT&CK 报告手册。
- **可分发**：`npm pack` 出 `.tgz`，另附安装包 zip；其他机器用 Plugin Manager / Plugins 页面即可安装。

插件不经过 `web-client`，只依赖 DSH 的 Host/Client 扩展点与 master 的 MCP 接入面。

- 包名：`@local/dsh-xuantong`（v2.0.0）
- 面板位置：`sidebar.panellist` → `main`（key `xuantong`）
- 数据来源：`POST <master>/mcp`（JSON-RPC 2.0 / Streamable HTTP）+ 插件 Host 同源路由 `/xuantong-agent/*`
- 依赖：仅 `react`（由 DSH 浏览器模块表提供）；无构建步骤、无原生依赖

## 安装

前置：DSH 已运行、目标玄同 master 可从浏览器访问、master 的 MCP 服务已开启并有一把 16 位 MCP key。

### 方式一：本地目录（开发/内网分发）

```text
plugin_manager action=install_bundle target=<绝对路径>\dsh-plugin-xuantong
```

### 方式二：安装包（其他使用者）

发布产物在 `dsh-plugin-xuantong/dist/`：

| 产物 | 用途 |
|---|---|
| `local-dsh-xuantong-2.0.0.tgz` | npm 打包（`npm pack`），用于 Plugin Manager 安装或内部 registry 分发 |
| `dsh-xuantong-2.0.0.zip` | 解压即用的插件目录（含 README/INSTALL），适合离线拷贝 |

安装后刷新 DSH 页面，侧栏出现「玄同作战台」，插件管理页显示标题与图标。升级到 v2 需要**刷新页面**让浏览器半加载新 bundle；Host 半随插件重载生效。

## 连接与 Agent 接入

1. 打开面板，填写 master 端点（默认 `http://127.0.0.1:8080/mcp`，只填 `http://host:8080` 会自动补 `/mcp`）与 MCP key。连接会先 `initialize` 再 `tools/list`，成功才保存。
2. key 保存在当前浏览器 `localStorage`（`dsh.xuantong.connection.v1`）。
3. 要让 **Agent 自动化**可用，在「MCP 工具」页顶部打开「允许 Agent 调用」：Host 半用 `initialize`+`tools/list` 验证凭据，注册 `xuantong` / `xuantong_ops` / `xuantong_report` 三个工具，并把凭据存进 DSH 凭据存储（`xuantong/agent-bridge`）。关闭开关立即注销工具并删除凭据。

## 面板

| 页签 | 内容 |
|---|---|
| 会话 | 按监听器聚合受控主机（搜索/在线/入口过滤），主机详情、命令下发（shell / 后门指令 / 指令帮助）、任务日志 |
| **作战编排** | playbook 目录（按阶段分组、风险徽标）、目标与参数表单、一键运行、步骤时间线、逐主机输出、审批续跑、Markdown 报告、历史运行 |
| 节点 | worker 台账（类型、地址、规范、版本、在线、备注） |
| NC | NC 反弹主机（在线优先、终端占用、备注） |
| 代理 | 端口转发（监听地址、目标、状态、连接数、流量） |
| 调用统计 | MCP 调用量/成功率/趋势/按工具明细 |
| 审批 | 本 key 发起的审批记录（只读；批准仍在玄同控制台 `#/mcp`） |
| MCP 工具 | 实时工具目录（按名称/描述搜索、参数 schema、风险档）、Agent 接入开关 |

面板每 20 秒刷新数据；「作战编排」在有运行中的 run 时每 2 秒轮询。

## 作战编排（Playbooks）

playbook 定义在插件包 `playbooks/*.json`，事实来源只有这一份。每个 playbook 是「多条 MCP 调用 + 任务轮询 + 输出聚合 + 报告」的声明式编排，由 Host 半的引擎执行：

- `cmd`：在目标主机执行 shell 命令（按 `os_type` 自动选 Windows/Linux 命令变体），自动用 `host.task.get` 轮询任务结果；
- `tool`：直接调用任意 MCP 工具（支持 `$param`、`$target`、`$steps.<id>.task_id` 模板）；
- `poll`：周期调用工具直到条件命中（等链路生效、等回传完成）；
- `note`：只展示说明；
- `if_param`：参数为空时跳过该步骤（可选清理动作）。

内置 13 个场景：

| id | 场景 | 风险 | 目标 |
|---|---|---|---|
| `engagement-ready` | 行动准备核查（节点/主机/编译/文件节点就绪度） | safe | 平台 |
| `host-triage` | 主机基础画像（系统/账户/网络/会话/进程/服务/防护/端口/补丁） | safe | 单主机 |
| `credential-discovery` | 凭据发现（本地账户/已保存凭据/历史/env/SSH/浏览器/凭据本） | safe | 单主机 |
| `privesc-check` | 提权面梳理（特权/补丁/服务路径/SUID/capabilities/计划任务/sudo） | safe | 单主机 |
| `lateral-map` | 横向测绘（主机/链路/拓扑/候选目标） | safe | 平台 |
| `lateral-jump` | 横向投递（psexec/SMB 或 ssh/TCP，建链并验证） | dangerous | 单主机 |
| `persistence-setup` | 权限维持（Windows 计划任务 / Linux crontab） | normal | 单主机 |
| `file-collection` | 文件收集回传（列目录 → 0xA6 回传 → 核对） | normal | 单主机 |
| `proxy-tunnel` | 代理与隧道（proxy 端口转发） | normal | 单主机 |
| `cleanup` | 行动收尾（删维持项/落地文件/任务日志，列转发） | dangerous | 单主机 |
| `ir-report` | 行动复盘（审计/系统日志/统计/主机/拓扑数据底稿） | safe | 平台 |
| `plugin-run` | 插件加载与执行（BOF/PE/ELF） | normal | 单主机 |
| `full-chain` | 综合评估链（多主机一次跑完只读采集） | safe | 多主机 |

### 参数约定

- 单主机场景必填 `host_id`（32 位 hex，从会话页或 `xuantong action=list_hosts` 取）。
- 多主机场景用 `targets`：`"online"` 或主机 id 数组。
- 其余参数（`path`、`target_host`、`task_name`、`command` 等）见 `xuantong_ops action=show playbook=<id>`。
- 凭据类参数（`password` 等）只在 Host 内存执行时使用，run 快照与报告里自动打码。

### 运行与审批

```text
xuantong_ops action=recommend                     # 看当前平台可用场景与建议参数
xuantong_ops action=run playbook=host-triage params={"host_id":"<id>"}
xuantong_ops action=status run_id=run_xxx         # 轮询进度（含逐主机输出）
xuantong_ops action=resume run_id=run_xxx         # 审批通过后续跑
xuantong_ops action=report run_id=run_xxx         # 取 Markdown 报告
xuantong_ops action=abort run_id=run_xxx
```

危险工具（`host.lateral.exec`、`host.file.delete`、`host.tasklog.clear`、`host.exit`…）与命中危险命令模式的命令不会直接执行：master 落一条 `pending` 审批并返回 `approval_id`，run 停在 `awaiting_approval`；操作员在玄同控制台 `#/mcp` 批准后执行 `resume`，插件用 `mcp.approval.status` 取回真实结果继续。**MCP 面不能自批**，插件也不绕过审批。

### 面板同源路由（Host 半）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/xuantong-agent/status` | 接入状态（含 `playbook_count`） |
| POST | `/xuantong-agent/enable` / `disable` | 开关 Agent 接入 |
| GET | `/xuantong-agent/playbooks` | playbook 目录（`?locale=en` 英文分类） |
| GET | `/xuantong-agent/playbooks/<id>` | playbook 详情（步骤/参数） |
| GET | `/xuantong-agent/runs` | 最近运行（最多 20 条） |
| POST | `/xuantong-agent/runs` | `{playbook, params, wait_ms}` 启动运行 |
| GET | `/xuantong-agent/runs/<run_id>` | 运行详情（状态/步骤/输出/报告） |
| POST | `/xuantong-agent/runs/<run_id>/abort` | 中止 |
| POST | `/xuantong-agent/runs/<run_id>/resume` | 审批后续跑 |

run 只存 Host 内存：插件重载或进程重启即清空。

## 行动报告（ATT&CK 矩阵）

`xuantong_report` 工具把「报告生成」拆成程序化事实 + AI 叙述两部分：

1. **采集**：主机清单（全部监听器）、每主机最近任务日志、执行日志（时间窗内最多 200 条）、回传文件、后门产物、拓扑、链路、MCP 调用统计、playbook 运行记录。
2. **映射**：内置规则把任务类型码（0xA1/0xA5/0xA8/0xB8…）与命令文本（`whoami`、`systeminfo`、`cmdkey`、`schtasks`、`sudo -l`、`psexec`、`find / -perm -4000`…）映射到 ATT&CK 技术，按 14 个战术顺序聚合成覆盖矩阵（技术/次数/主机/证据）。**保守匹配**：宁可少标，证据不足的技术标「疑似」。
3. **打码**：口令、token、key、Bearer、长密钥在进入数据包前统一打码；报告里不允许出现明文。
4. **提示词**：数据包末尾附一份 Cobalt Strike 风格报告生成提示词（结构：行动摘要 → 授权范围 → 攻击路径 → 资产战果 → ATT&CK 矩阵 → 关键发现 → 时间线 → 防御建议 → 清理遗留 → 附录），要求 AI 只依据数据包撰写、不得编造。

```json
{"days": 7, "task_limit": 40, "host_ids": ["<id>"], "format": "markdown", "include_prompt": true}
```

`format=json` 返回结构化数据包（stats/hosts/events/matrix/findings/prompt），便于外部工具二次加工。报告写作规范见技能 `xuantong-attack-report`。

## Agent 工具与技能

### `xuantong`（原始 MCP 桥）

`action=list_tools` / `action=call tool=<name> arguments=<JSON>` 覆盖全部 MCP 能力；便捷 action：`overview`、`list_hosts`、`host_detail`、`tasklog`、`cmd`、`command`、`command_help`、`task_get`、`lateral`、`topology`、`console`、`stats`、`nc_hosts`、`proxy_forwards`、`approvals`、`approval_status`。

### `xuantong_ops`（场景编排）

`catalog` / `show` / `run` / `status` / `runs` / `report` / `resume` / `abort` / `recommend`。`run` 缺省最多等 90 秒（可传 `wait_ms`），未结束返回 `running` + `run_id`。

### `xuantong_report`（报告数据包）

参数 `days` / `task_limit` / `host_ids` / `format` / `include_prompt`；返回带 ATT&CK 矩阵与报告提示词的数据包。

### 技能

| 技能 | 何时加载 | 内容 |
|---|---|---|
| `xuantong-c2-operations` | 需要操作平台、排查工具/节点/任务问题时 | 工具面、异步任务模型、审批、文件/终端/凭据边界 |
| `xuantong-redteam-playbooks` | 收到红队/攻防演练任务时 | 13 个场景目录、选择矩阵、运行/审批/续跑、报告格式 |
| `xuantong-attack-report` | 需要出报告/复盘时 | ATT&CK 矩阵使用、CS 风格报告结构、证据与打码规范 |

## 玄同 MCP 能力分析（对接依据）

MCP 服务由 `internal/master/mcp` 实现，挂在控制台根路径 `/mcp`，不在 `/api/v1` 下：

- 传输：无状态 Streamable HTTP，仅 `POST`；`GET` 返回 405；通知返回 202；不支持批量请求。
- 方法：`initialize` / `ping` / `tools/list` / `tools/call`，协议版本 `2025-06-18`。
- 鉴权：`Authorization: Bearer <16 位 key>`；key 绑定创建者账号，按该账号**当前**角色实时解析权限（fail-closed）。
- 请求体上限 4 MiB；工具结果文本上限 64K 字符；`tools/list` 与 `tools/call` 均按权限点与节点能力清单过滤。
- 危险档工具不直接执行：落 `pending` 审批并返回 `approval_id`，用 `mcp.approval.status` 轮询；审批 TTL 默认 600 秒（控制台可配）。
- 命令类工具另有**按次危险判定**（`host.cmd`、`host.command` 的 shell/execute 载荷、终端中转 exec、`worker.console.exec`）：命中内置+追加危险命令模式同样落审批。

工具目录共 **129 个**（master 注册表口径，按注册 id 去重），覆盖平台/节点、受控主机、终端（含 AI 中转）、文件与插件、后门生成器、NC、代理、执行日志、用户与角色、MCP 服务。完整路由 → 工具映射、风险档与参数见 [docs/mcp-tools.md](../docs/mcp-tools.md)。

> `tools/list` 会按 key 权限、节点能力清单与 master 版本二次过滤，因此实际看到的数量通常少于注册总数：缺 `host.terminal.relay.*` / `nc.relay.*` 说明没有 pty/nc 节点或节点未声明能力；缺 `file.curlkey.*` / `file.cred.*` 说明文件节点未升级。节点升级后需在「节点管理」点一次**探活**刷新台账里的能力清单。本插件按 `tools/list` 的实时结果决定页签与按钮的可用性，不硬编码「某个工具一定存在」。

### 对接边界

- 命令异步：`host.cmd` / `host.command` 返回受理结果（`task_id`），回显要等后门下次心跳，用 `host.task.get` / `host.tasklog` 取；playbook 引擎已内置轮询。
- 终端仍走 AI 中转：`host.terminal.relay.*` / `nc.relay.*` 只回 `relay_id`（不回 ws 地址与 token），AI 路径的终端字节流经过 master。
- 审批不是 MCP 工具：批准是控制台接口（需 `mcp:op` + 业务权限点）；MCP 只提供状态轮询、本人记录列表与撤回（仅 reject）。
- 凭据本明文只在 `file.cred.get` 的当次响应出现（需 `host:danger`、风险档 normal），不入日志与审批记录；插件在报告里统一打码。
- 工具依赖节点组合：`host.file.*` 需监听器+文件节点；`implant.*` 需具备编译能力的监听器；`nc.*` / `proxy.*` / `host.terminal.*` 需对应节点，缺节点时工具整体不出现。

## 打包与分发

```bash
cd dsh-plugin-xuantong
npm run pack        # 产出 dist/local-dsh-xuantong-2.0.0.tgz 与 dist/dsh-xuantong-2.0.0.zip
```

`npm run pack` 会先校验 playbook 定义、跑 `node --check` 与单测，再调用 `npm pack` 并组装 zip。分发后其他使用者：

1. 解压 zip，把 `dsh-xuantong-2.0.0/` 放到任意目录；在 DSH 的 Plugins 页面选择「Add plugin」指向该目录，或执行 `plugin_manager action=install_bundle target=<目录或 tgz>`。
2. 打开面板连接自己的 master、创建 MCP key（玄同控制台「MCP 服务管理」）、打开 Agent 接入开关。
3. 先跑 `xuantong_ops action=recommend` 确认节点与主机就绪，再选场景。

## 安全与边界

- 面板只做只读浏览 + `host.cmd` / `host.command`；删除、终止、注入、移除等危险操作统一留在玄同控制台审批，插件不提供绕过入口。
- Agent 工具受同一套 RBAC、节点能力清单与危险操作审批约束；审批只能由人在控制台完成。
- 凭据：MCP key 存浏览器 `localStorage`；Agent 接入另存 DSH 凭据存储；playbook 运行参数中的凭据类字段在快照/报告中打码；报告数据包在生成前对命令与结果做打码。
- 插件不写 DSH profile 配置、不改会话日志；只在开关开启时注册 Host 工具，关闭即注销。
- 跨域直连依赖 master 现有的 CORS；若 master 开启 `ssl.enabled`，浏览器对自签证书的处理由浏览器信任库决定，插件不绕过证书校验。
- 仅用于授权的安全测试（红队演练/教学/受控评估）。

## 与玄同项目同步

插件里跟着项目走的内容集中在这几处，项目更新后按表核对：

| 内容 | 事实来源 | 插件位置 |
|---|---|---|
| 工具风险档 | `internal/master/api/mcp_tools_*.go` 的 `Risk` + `internal/master/mcp/server.go` 的两个 `mcp.approval.*` | `client.js` 的 `TOOL_RISK` |
| 监听器节点 kind | 台账 `listener`（旧 `http` 兼容展示） | `isListenerKind` / `kind.listener` |
| 命令类工具 | `host.cmd` / `host.command` / `host.command.help` | `sendCommand` / `loadCommandHelp` |
| Agent 便捷 action | 上表底层工具 | `index.js` 的 `runAction` |
| ATT&CK 映射规则 | ATT&CK Enterprise 战术顺序（内置规则表） | `lib/attack-map.js` 的 `COMMAND_RULES` / `TASK_TYPE_RULES` |
| playbook 定义 | 插件包 `playbooks/*.json` | `lib/playbooks.js` 加载与校验 |

`test/sync.test.mjs` 会把 `TOOL_RISK` 与 master 注册代码逐项比对；`test/playbook.test.mjs` 校验 playbook 定义与模板引用；`test/attack-map.test.mjs` 锁定 ATT&CK 映射、打码与矩阵聚合行为。

## 验证

```bash
cd dsh-plugin-xuantong
node --check index.js
node --check client.js
npm test                       # 全部 node --test（25 项）
npm run pack                   # 出包（同时做语法/单测/playbook 校验）
```

- 安装后用 `cordis_inspect_query` 确认 `main` / `sidebar.panellist` 注册与 `xuantong` / `xuantong_ops` / `xuantong_report` 工具可见。
- 面板数据与运行状态需要 master 运行 + MCP key 有效；本仓库内只能验证语法、单测、注册可见性与安装流程，最终视觉状态需刷新页面确认。

### 本次交付实测（2026-12-03，受控实验环境）

| 项 | 结果 |
|---|---|
| 玄同平台 | `/opt/xt-final` 原地替换为 HEAD 构建（Go 1.27.4 + trimpath），6 个 systemd 单元 active、13 个端口监听，节点 6 个探活在线 |
| 后门上线 | Windows 7 RTM（go1.20 legacy/PE 子系统 6.1）与 Ubuntu 26.04（root）beacon 均上线，`host.cmd` 端到端往返成功 |
| 场景编排 | `host-triage`（Win7 11/11 · 111 秒、Linux 11/11）、`credential-discovery` 7/7、`privesc-check` 7/7（含一次危险命令拦截 → 控制台批准 → `resume` 续跑）、`lateral-map` 5/5、`ir-report` 5/5、`engagement-ready` 6/6 |
| 报告能力 | `xuantong_report(days=1)` 采集 3 主机 / 57 任务 / 200 审计 → 25 个 ATT&CK 技术、6 个战术，并据此产出 CS 风格报告 |
| 打包安装 | `npm run pack` 产出 `dist/local-dsh-xuantong-2.0.0.tgz` + `dist/dsh-xuantong-2.0.0.zip`；解压安装到 DSH profile 成功（`2.0.0`），三个工具与三个技能随安装注册 |
