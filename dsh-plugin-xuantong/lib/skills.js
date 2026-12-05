/**
 * 玄同作战编排技能（通过 ctx.skills 注册给 Agent）。
 *
 * 技能是「按需加载的操作手册」：工具描述只讲怎么调用，技能讲什么时候用、
 * 按什么顺序用、有哪些边界。两个技能分别覆盖平台操作与红队场景编排。
 */

export const SKILLS = [
  {
    name: 'xuantong-c2-operations',
    description: '玄同 C2 平台操作手册：MCP 桥工具、受控主机模型、异步任务/审批/文件/终端/凭据面的正确用法。',
    whenToUse:
      '需要用玄同平台查看节点、下发命令、取回任务结果、传文件、开终端、处理危险操作审批时加载；也是排查「工具不存在/主机不在线/任务没结果」的第一手资料。',
    content: `# 玄同 C2 平台操作手册

玄同是授权红队演练用的 C2 管控平台。你正在通过 DSH 插件的两个 Host 工具操作它：

- \`xuantong\`：原始 MCP 桥。\`action=list_tools\` 发现当前 key 可见的全部工具，\`action=call tool=<名字> arguments=<JSON 对象>\` 调用任意工具；另有常用便捷 action（overview/list_hosts/host_detail/tasklog/cmd/command/task_get/lateral/topology/stats/nc_hosts/proxy_forwards/approvals/approval_status）。
- \`xuantong_ops\`：作战编排。用预置 playbook 一次完成多步侦察/收集/横向等场景，自动轮询任务结果、聚合输出、生成报告。

## 连接与前置条件

- Agent 接入未开启时两个工具都不可用：让操作员在「玄同会话」面板 →「MCP 工具」页打开开关。
- 工具是否可见由**绑定账号的权限点**与**节点能力清单**共同决定：\`tools/list\` 里没有 \`host.cmd\` 说明没有在线监听器节点或账号缺 host:op；没有 \`file.cred.*\` 说明文件节点未升级或未探活。
- 平台有 6 类节点：listener（监听器+后门编译）、file（文件管理/凭据本）、pty（超级终端）、nc（NC 反弹）、proxy（端口转发）。缺哪类节点，对应工具就整体不出现。

## 受控主机模型

- 主机标识是 32 位 hex（\`host_id\`），一次流程里始终用它，不要用主机名猜。
- 关键字段：\`hostname\`、\`username\`（后门运行账户）、\`os_type\`（windows/linux）、\`cpu\`、\`local_ip\`、\`online\`、\`alive_time\`（最后心跳秒）、\`caps\`（后门能力：token_ops_v1、plugin_ctl_v1、proc_list_v2、file_cred_v1…）、\`entry\`（direct 直连 / internal 内网）、\`lateral\`（父级链路）。
- \`host.list\` 按监听器节点分页（page_size 上限 200）；多监听器时先用 \`platform.worker.list\` 拿节点名，逐个 \`host.list worker=<名>\` 聚合。
- \`host.detail\` 给单台主机详情；\`host.topology\` 给拓扑图（nodes/edges/stats）；\`host.lateral.list\` 给横向链路状态。

## 命令是异步的（最重要）

1. \`host.cmd\`（等价后门指令 \`shell <命令>\`）与 \`host.command\`（整行后门指令：shell/execute/help/扩展指令）只返回**受理结果**，例如 \`{"task_id":"..."}\`。
2. 后门按 sleep 周期取任务，执行完把结果写回任务日志。用 \`host.task.get {host_id, task_id}\` 轮询：\`result\` 非空即完成；记录存在但 result 为空表示还在执行。\`host.tasklog\` 可以按 task_id/type 过滤、按时间倒序查看历史。
3. 任务超时不是失败：先看主机是否在线（heartbeat），再看任务是否还在队列；必要时缩小命令输出。
4. 命令必须契合目标平台：Windows 用 cmd 语法（\`whoami /priv\`、\`ipconfig /all\`），Linux 用 sh 语法（\`id\`、\`ip a\`）。\`host.command help\` 可看当前监听器支持的指令集。

## 危险操作与审批

- 风险档为 dangerous 的工具（删文件、杀进程/插件、注入 shellcode、进程克隆、移除主机、清任务日志、移除节点、删用户角色、清日志、关闭 MCP 等）**不会直接执行**：返回 \`approval_id\`，等操作员在玄同控制台 \`#/mcp\` 人工批准。
- 命令类工具还有**按次危险判定**：命令命中内置/追加的危险模式（rm -rf、format、shutdown、taskkill、net user delete…）时同样落审批，返回 approval_id。
- 你的处理方式：用 \`xuantong action=approval_status approval_id=...\` 或 \`mcp.approval.status\` 轮询；批准后结果在审批记录里。MCP 面只能撤回（\`mcp.approval.decide reject\`），不能自批。
- 用 playbook 跑时遇到审批：run 会停在 \`awaiting_approval\`，操作员批准后 \`xuantong_ops action=resume run_id=...\` 继续，不要重跑整个 playbook。

## 文件面

- \`file.sync.list\` 查回传文件（sync 桶）；\`file.store.list\` 查文件库（file 桶）；\`plugin.list\` 查插件（可按 category 过滤）；\`implant.artifact.list\` 查后门产物。
- 投递文件到主机：\`host.file.dispatch\`（从 file 桶对象按 object_key 投递）或 \`host.file.upload\`（内联 Base64，≤3 MiB）。回传：\`host.file.download\`。
- 只有 curl 的目标机：\`file.curlkey.create\` 申请一次性上传凭证（只回显一次），用它执行 curl。
- 平台凭据本：\`file.cred.list/put/get/del\`；\`get\` 需要 host:danger，明文只在当次结果里出现，不要落到报告/日志里。

## 终端与网络面

- AI 终端：\`host.terminal.relay.open → exec → read → close\`（pty 节点），\`nc.relay.*\`（nc 节点）。只回 \`relay_id\`，字节流经 master；不能把 relay_id 当永久句柄，空闲 20 分钟回收。
- 端口转发：\`proxy.forward.create/close/remove/list\`；创建需要在线主机 + 监听器 + 代理节点。
- 横向投递：\`host.lateral.exec\` 一键创建链路 + 投递；\`host.lateral.create/start/close/remove\` 分步控制。危险档，走审批。
- 令牌操纵（仅 Windows，caps 含 token_ops_v1）：\`host.token.steal/make/status/revert\`。

## 边界

- 只在授权范围内操作；不碰与演练目标无关的主机与数据。
- 危险/不可逆操作必须走人工审批；不要尝试绕过、拆分或重试以规避审批。
- 凭据、access_key、会话 token、终端凭证、明文口令不写进报告与外部文件；报告里用掩码。
- 操作失败先查「工具是否存在 → 节点是否在线 → 权限点 → 任务是否仍在执行」，不要盲目重试。`,
  },
  {
    name: 'xuantong-redteam-playbooks',
    description: '玄同红队场景编排目录与执行方法：13 个常见攻防场景 playbook 的选择、参数、运行/审批/续跑与复盘报告格式。',
    whenToUse:
      '接到红队/攻防演练任务、需要对一批受控主机做侦察、提权面梳理、凭据发现、横向测绘、维持、收集、收尾或复盘时加载；先用 xuantong_ops action=recommend 看当前平台能跑哪些。',
    content: `# 玄同红队场景编排（Playbooks）

插件包内 \`playbooks/*.json\` 定义了 13 个场景编排。每个 playbook 把「多条 MCP 调用 + 任务轮询 + 输出聚合」固化下来，你只需选场景、给目标主机，执行与取结果由 \`xuantong_ops\` 完成。

## 目录（按攻防阶段）

| id | 场景 | 风险 | 目标 | 说明 |
|---|---|---|---|---|
| engagement-ready | 行动准备核查 | safe | 平台 | 节点/主机/编译能力/文件节点就绪度，输出可跑场景与缺口 |
| host-triage | 主机基础画像 | safe | 单/多主机 | 系统、账户、网络、权限、进程、服务、防护、端口、补丁 |
| credential-discovery | 凭据发现 | safe | 单/多主机 | 命令行凭据、已保存会话、SSH/历史/env + 平台凭据本 |
| privesc-check | 提权面梳理 | safe | 单/多主机 | 权限/补丁/服务路径/计划任务/SUID/capabilities/cron |
| lateral-map | 横向测绘 | safe | 平台 | 拓扑、直连/内网主机、链路状态、候选横移目标 |
| lateral-jump | 横向投递 | dangerous | 主机 | host.lateral.exec 一键投递（需审批），并验证链路/子主机 |
| persistence-setup | 权限维持 | normal | 单主机 | Windows 计划任务 / Linux cron 落地，并验证 |
| file-collection | 文件收集回传 | normal | 单主机 | 列目录 + 按路径回传 + 文件库核对 |
| proxy-tunnel | 代理与隧道 | normal | 主机 | 用 proxy 节点建立到目标的转发，输出可用地址 |
| cleanup | 行动收尾 | dangerous | 单/多主机 | 关转发、删计划任务/落地文件、清任务日志（逐项审批） |
| ir-report | 行动复盘 | safe | 平台 | 审计日志 + 调用统计 + 任务日志，汇总时间线 |
| full-chain | 综合评估链 | safe | 多主机 | 准备核查→画像→提权面→凭据→横向测绘 一次跑完 |

## 标准流程

1. **先看环境**：\`xuantong_ops action=recommend\`（列出在线主机、节点能力、可跑场景与建议参数），或 \`action=catalog\` 看全量目录。
2. **选场景**：\`action=show playbook=<id>\` 看步骤与参数；不熟参数时先用 \`action=run dry_run\`（dry_run 在 run 参数里）验证解析。
3. **跑**：\`action=run playbook=host-triage params={"host_id":"<32位hex>"}\`；多主机场景传 \`params={"targets":"online"}\` 或主机 id 数组。run 默认最多等 90 秒，没结束就返回 running + run_id，用 \`action=status run_id=...\` 轮询。
4. **遇到审批**：run 状态 \`awaiting_approval\` 时告诉操作员去玄同控制台 \`#/mcp\` 批准，然后 \`action=resume run_id=...\`；不要重跑。
5. **取结果**：\`action=report run_id=...\` 拿 Markdown 报告；需要细节时 \`action=status\` 看逐步骤输出，或用 \`xuantong action=task_get\` 精确取单条任务。
6. **收尾**：需要清理时跑 cleanup（危险步骤逐条走审批），再用 ir-report 生成复盘。

## 参数约定

- \`targets: "host"\` 的场景必填 \`host_id\`（用 xuantong action=list_hosts 取）。
- \`targets: "hosts"\` 的场景用 \`targets\`：\`"online"\` 或主机 id 数组；单台也传数组。
- Windows 与 Linux 命令由引擎按主机 \`os_type\` 自动选择；同一 playbook 两种平台通用。
- 可选参数（如 \`path\`、\`target\`、\`technique\`）在 \`action=show\` 里看说明。

## 组合建议

- **演练开局**：engagement-ready → full-chain（或 host-triage + privesc-check + credential-discovery + lateral-map 分步跑，便于逐步看结果）。
- **拿到入口后**：host-triage → privesc-check → credential-discovery → lateral-map → lateral-jump → persistence-setup。
- **权限维持后收集**：file-collection + proxy-tunnel。
- **撤离/复盘**：cleanup → ir-report。

## 报告格式（交给指挥/客户）

在每个场景报告基础上整理为：

1. 行动概述：时间、目标范围、授权依据、执行人/Agent。
2. 资产清单表：hostname / IP / os / 账户 / 权限 / 入口（直连/内网）/ 关键 caps。
3. 发现（按严重度）：问题、证据（命令/输出摘要，凭据打码）、影响、建议。
4. 攻击路径：入口 → 提权/凭据 → 横向 → 维持，用链式图或列表。
5. 已执行动作与审批记录：动作、时间、审批人（危险操作）。
6. 清理与遗留：已清理项、未清理项、风险。
7. 附件：playbook run_id、任务 id、回传文件清单。

## 纪律

- 只在授权目标上执行；不扫非授权网段。
- 危险动作（投递、维持、清理、删文件）先得到操作员明确批准；审批由人在控制台完成。
- 凭据明文只用于本次演练的后续步骤，不写报告、不落外部文件；报告里用掩码（如 \`ad***n:Abc***\`）。
- 失败步骤看 \`status\` 的 error 与逐主机输出，先判断是平台能力缺失还是目标环境限制，再决定是否换 playbook。`,
  },
  {
    name: 'xuantong-attack-report',
    description: '按 ATT&CK 矩阵生成 Cobalt Strike 风格红队行动报告：数据采集、技术映射、报告结构、证据与打码规范。',
    whenToUse:
      '需要输出演练/红队行动报告、复盘报告、交付给客户或指挥层时加载；也可用于中途检查「已执行动作覆盖了哪些 ATT&CK 技术」。',
    content: `# 红队行动报告（ATT&CK 矩阵版）

插件提供报告能力的两个入口：

- \`xuantong_report\` 工具（推荐）：从平台采集主机清单、任务日志、执行日志、回传文件、后门产物、拓扑、playbook 运行与调用统计，按内置规则映射成 ATT&CK 技战术矩阵，并附上一份报告生成提示词。\`format=markdown\` 给可读底稿（含提示词），\`format=json\` 给结构化数据。
- \`xuantong_ops action=report run_id=...\`：取单个 playbook 运行的 Markdown 报告（场景级报告）。

## 标准流程

1. **采集数据包**：\`xuantong_report\`（可选参数：\`days\` 时间窗、\`task_limit\` 每主机任务数、\`host_ids\` 限定主机、\`format\`）。数据包内已包含：主机清单、ATT&CK 覆盖矩阵、时间线（最近 200 条）、自动发现、统计与报告提示词。
2. **核对矩阵**：矩阵按战术顺序给出「技术 ID / 名称 / 命中次数 / 涉及主机 / 证据摘要」。命中来自任务类型码（0xA1 命令、0xA5 上传、0xA8 插件、0xB8 横向…）与命令文本规则（whoami/systeminfo/cmdkey/schtasks/sudo -l 等）。证据不足的技术在报告里标「疑似」或删除。
3. **补齐事实**：数据包覆盖不到的内容（例如某主机的完整命令回显）用 \`xuantong action=task_get\` 或 \`tasklog\` 精确补查；不要臆造。
4. **写报告**：严格按数据包末尾提示词的结构输出 Markdown（见下）。
5. **质量检查**：对照检查清单自检后交付；需要落盘时把 Markdown 写到工作区文件并 present。

## 报告结构（CS 风格，必须按顺序）

1. 行动摘要（Executive Summary）：目标、时间窗、涉及主机、最高影响、3-6 条要点。
2. 授权与范围：授权依据、覆盖主机/节点、数据来源（任务日志/执行日志/文件/产物/拓扑）。
3. 攻击路径：入口 → 执行 → 提权/凭据 → 横向 → 持久化 → 收集/外传，链式描述并标注证据（主机 + 任务/事件）。
4. 资产与战果清单：hostname / IP / OS / 账户权限 / 入口（直连/内网）/ caps / 在线状态。
5. ATT&CK 技战术矩阵：只用数据包 matrix 中的 tactic/technique；每行：技术 ID、名称、次数、主机、证据摘要；按战术顺序。
6. 关键发现：严重度（高/中/低）、主机、现象、证据（命令/输出摘要，打码）、影响、修复建议。
7. 时间线：时间正序，关键动作（时间、主机、动作、操作者、结果）。
8. 防御建议：按矩阵给检测/阻断优先级（如 T1059 命令行日志、T1021.002 管理共享、T1053.005 计划任务），并与未覆盖战术做差距分析。
9. 清理与遗留：已清理/未清理项，仍在的转发/链路/持久化/回传文件。
10. 附录：任务 ID、playbook run_id、回传文件清单、数据来源说明。

## 写作硬要求

- **只写数据包里有的**：主机、时间、技术编号、数量都必须来自数据包；缺失标注「未采集/不可用」。
- **凭据打码**：口令、哈希、token、key、私钥一律打码（\`ad***n:Abc***\`、\`Bearer ***\`），报告任何位置不得出现明文。
- **事实与推断分离**：已执行动作写「已确认」，影响面/动机写「推断」。
- **量化**：在线主机 x/y、事件 N 条、覆盖战术 N 个、技术 N 个。
- **可执行建议**：每条发现对应具体修复/检测动作，不要只写「加强防护」。
- 输出完整 Markdown 正文（含标题、目录、表格），不加解释性前后缀。

## 常见坑

- 数据包窗口内任务日志为空：可能任务已被清理（\`cleanup\` 场景/清日志），或时间窗太短；说明覆盖范围并延长 \`days\`。
- 执行日志最多取 200 条：超长行动分多次采集（不同 \`days\` 或 \`host_ids\`），报告里注明数据边界。
- 内网主机出现在矩阵中但没有 task：说明来自拓扑/链路，不是本机执行；在报告里区分「执行证据」与「拓扑证据」。
- 报告不是 playbook 运行报告的堆砌：以 ATT&CK 矩阵为主线重组证据，playbook 报告放附录。`,
  },
];
