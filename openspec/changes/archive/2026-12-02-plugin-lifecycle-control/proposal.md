# Proposal

## Why

插件执行现在是「固定 300 秒一刀切」：Windows BOF/PE 入口 300 秒上限、异步回调注销等待 60 秒上限、Linux ELF 子进程 300 秒上限。这把长跑型插件判了死刑——键击记录、截图轮询这类 BOF（Beacon API 已支持对应回调）在入口返回后最多活 60 秒就被断掉回传，操作员拿到的是残缺结果；同时操作员对后门上正在运行的插件**既看不见也停不掉**：后门内没有运行中插件登记表，唯一的可见状态是「另一个 BOF 正在执行」这一句拒绝文案，唯一的手段是等超时或重启后门进程。

不做的后果：长跑插件能力形同虚设（60/300 秒 cap 使键击/截图类 BOF 无法实际使用）；死循环插件只能靠超时兜底回收，超时后 TerminateThread 失败的场景依然无解且不可观测；操作员对目标机上插件造成的资源占用（进程、线程、内存、外联）没有任何治理手段，红队作业里的「最小扰动」原则无法执行。

## What Changes

两项行为级变更，落在**后门模板树（四棵全改）、beaconsdk 契约层、master 编排、监听器主机指令、MCP 工具面与前端**：

1. **插件执行不限时，生命周期交操作员**（后门模板树 + bof-loader/linux-plugin-loader/beacon-protocol 语义）：
   - 删除 `bofEntryTimeout`（300 秒）、`bofAsyncTimeout`（60 秒）、`pluginExecTimeout`（300 秒）三个固定上限；BOF 入口、异步回调聚合、Linux 子进程均运行到自然结束或被操作员终止；
   - 保留全部既有护栏：512 KiB 输出上限、Windows 单会话位、Linux 进程组隔离、任务独立执行单元（挂死插件不拖心跳）、TerminateThread 尽力终止语义（从「超时触发」改为「操作员触发」）；Windows exe 落盘插件路径补齐同值输出上限并纳入登记。

2. **新增任务类型 0xAB「插件治理」**（内容 `list` / `kill|<十进制id>`，子动作风格仿 0xB9）：
   - 后门维护**运行中插件登记表**（单调递增编号、类型、入口/执行方式、启动时间、阶段、已收输出字节数），每次 0xA8 受理执行时登记、结束时注销；
   - `list` 结果为 JSON（无凭据、不脱敏）；`kill` 结果为人读文案；被终止插件的原 0xA8 任务回报「已被操作员强制终止」+ 已收集的部分输出；正常结束的 0xA8 结果附插件编号；
   - 新 caps `plugin_ctl_v1` 门控（旧后门回「不支持该功能」属预期，master fail-closed 不下发）；
   - 平台操作面全链路：master 路由 `/c2/plugin/list`（`host:view`）与 `/c2/plugin/kill`（`host:danger`，审计 `plugin_kill`）、主机指令 `plugin list` / `plugin kill <id>`、MCP 工具 `host.plugin.list`（safe）与 `host.plugin.kill`（dangerous，进审批）、主机详情「运行中插件」面板（仿进程浏览器：下发 list → 轮询任务日志渲染 JSON → 行内终止）。

## Capabilities

### New Capabilities

（无——0xAB 是 beacon-protocol 既有任务目录的扩展，运行时语义落在既有插件能力内）

### Modified Capabilities

- `beacon-protocol`:
  - **ADDED** `插件治理任务 0xAB`：内容/结果格式、登记表义务、旧后门降级与 master 门控；
  - **MODIFIED** `植入端任务能力上报`：新增 `plugin_ctl_v1` 标识与下发门控；
  - **MODIFIED** `插件任务的执行期约束`：去掉「MUST NOT 永久挂起」的固定超时口径，改为「不设时限 + 操作员 0xAB 终止 + 不拖心跳不漏内存」。
- `bof-loader`:
  - **REMOVED** `BOF 入口调用必须有时间上限`（由生命周期治理取代）；
  - **REMOVED** `异步回调生命周期与并发` → **ADDED** `异步回调生命周期与插件占用治理`（60 秒注销等待改为无限期，占用由 kill 释放）；
  - **ADDED** `BOF 插件运行登记与操作员终止`：登记表、kill 语义（入口阶段 TerminateThread 尽力终止 / 异步阶段 expire 断回传、孤儿线程如实声明）、部分输出随原任务回带。
- `linux-plugin-loader`:
  - **REMOVED** `插件执行必须受时间上限约束` → **ADDED** `插件生命周期由操作员治理`：不限时、登记表（含 pid）、多插件并发、kill = 进程组 SIGKILL、被杀任务回带部分输出。
- `plugin-load`:
  - **ADDED** `插件治理编排 0xAB`：路由与权限、caps fail-closed、受理即回 + task_id、结果经任务日志回流、kill 审计。
- `beacon-sdk`:
  - **MODIFIED** `任务契约的编解码契约层`：任务常量目录与解析函数纳入 0xAB。
- `host-command`（该能力由在途变更 `2026-11-29-host-command-dispatch` 引入，本变更为其追加指令，ADDED 与其归档顺序无关）:
  - **ADDED** `插件治理主机指令 plugin`：`plugin list` / `plugin kill <id>` 映射到 0xAB。
- `console-webui`:
  - **ADDED** `主机详情提供运行中插件面板`：list 下发 + 任务日志轮询渲染 + 行内终止（`host:danger` + caps 门控）。
- `mcp-service`:
  - **MODIFIED** `MCP 暴露插件、日志、用户与角色管理`：新增 `host.plugin.list`（safe）与 `host.plugin.kill`（dangerous）。

## Impact

- **受影响进程**：四棵后门模板树（行为变更，**需重新编译部署后门才生效**）；master（新路由/审计/MCP）；http_bind_worker（主机指令注册表）；前端（新面板）。fileworker/pty/nc/proxy 零改动。
- **协议面**：新增任务类型 0xAB 与 caps `plugin_ctl_v1`。**`sdk/proto` 零改动**（`SendCommandReq.type` 为字符串任务类型码，`rpc-manifest.json` 不变，`cd sdk && make spec` 产出无差异即可证明）；三处同步义务落在 `docs/rpc-spec.md` §7.5 任务类型表、Beacons 四棵模板树与 `sdk/beaconsdk` 任务常量。
- **SDK 对外契约**：`sdk/beaconsdk` 新增 0xAB 常量与解析函数、caps 常量——同步 `sdk/spec/beacon-development.md`（任务目录、新 §3.5、§3.3/§10 生命周期表述、§2 caps 表、§11 导出表、§12 主机指令映射）、`sdk/spec/plugin-development.md`（作者侧：不限时运行、可能被非协作式强杀、长跑插件应周期性输出）、`sdk/CHANGELOG.md`；`cd sdk && make check` 保持通过。
- **主仓文档**：`docs/plugin.md`（超时表述改生命周期 + 0xAB 编排章节）、`docs/rpc-spec.md`（§7.5 任务表加 0xAB、0xA8 执行期约束段、主机指令映射）、`docs/mcp-tools.md`（新工具两行）、`CLAUDE.md`（任务类型表与插件治理描述）。
- **归档顺序硬约束**：在途变更 `bof-runtime-compat`（已实施完毕、待归档）的 delta 修改了 `bof-loader` 的「BOF 入口调用必须有时间上限」requirement，本变更将其 REMOVED——**必须先归档 `bof-runtime-compat` 再归档本变更**，顺序颠倒会使对方 delta 失配。与 `plugin-pe-load`、`2026-11-29-host-command-dispatch` 的 delta 无 requirement 重叠（本变更均为 ADDED 不同名 requirement 或不相关 requirement），归档顺序无关。
- **升级兼容**：0xAB 为新增任务类型，非破坏性；去掉超时是后门侧行为变化，旧后门维持 300/60 秒行为；旧 master 配新后门无影响（caps 未消费、0xAB 不下发）；新 master 配旧后门 fail-closed（无 `plugin_ctl_v1` 即拒绝下发 0xAB，操作面提示需重编译后门）。
