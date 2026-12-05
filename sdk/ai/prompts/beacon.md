---
id: beacon
type: project
title: 植入体（beacon）
---

# 项目提示词：植入体（beacon）

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目与功能包。
- beacon **必须与一个监听器成对工作**：内置 `http_bind_worker` 的载荷身份校验要求编译期注入 `PAYLOAD_KEY`（只经内置 builder 进产物），**第三方 beacon 按设计无法对接内置 HTTP 监听器**。你需要用 `sdk/listenerworker` 开发自己的监听器（另开 `worker-listener` 项目），或对接已有的第三方监听器。
- 字段/任务语义以 [`spec/beacon-development.md`](../../spec/beacon-development.md) 与 [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §7 为准；本文件只给实施路径。
- 动手前向开发者复述：控制协议、要声明的 caps、要实现的数据面能力；确认后开始。

## 1. 目标与交付物

实现一个运行在受控主机上的 **beacon（植入体）**：

- 通过你与监听器约定的控制协议上线、周期心跳取任务、执行、回结果；
- 按任务内容直连文件节点 / 终端节点 / 代理节点 / 横向链路等数据面（字节流不经 master、不经监听器）；
- 通过 `HostInfoMsg.caps` 如实上报能力，master 据此门控下发；
- 结果必须回带原任务令牌；未知任务类型回报「不支持该功能」并继续运行。

交付物：beacon 二进制（按目标平台编译）+ 控制协议说明 + caps 清单 + 已实现任务类型/数据面清单 + 已知限制 + 联调记录。

验收：主机在 master 上线；`0xA1` 命令可执行；至少一个数据面能力（文件/终端/代理/横向）实机通过。

## 2. 开工前必读

1. [`ai/master-contract.md`](../master-contract.md) —— master 只看监听器台账与 caps，不直接连你。
2. [`spec/beacon-development.md`](../../spec/beacon-development.md) —— **主规范**：角色模型、caps 注册表、任务目录、文件面、终端/代理/横向、护栏、自检清单。
3. [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §7 —— 任务类型与内容格式的完整定义（含内置参考）。
4. [`spec/data-plane-cipher.md`](../../spec/data-plane-cipher.md) —— v1/v2/v3 密文与能力声明（终端/代理面必读）。
5. 成对示例：[`examples/beacon-tcp`](../../examples/beacon-tcp/) 与 [`examples/listener-tcp`](../../examples/listener-tcp/)。
6. 功能包：`beacon-caps`（必读）、`file-data-plane`、`terminal-plane`、`proxy-tunnel`；横向另读项目 `lateral`。

## 3. 必须实现的契约（`xt-beacon/v1`）

### 3.1 控制循环

- 上线：向你的监听器发起 hello（协议由你定义），上报 `beaconsdk.HostInfo`（id/beacon_id 稳定、主机名、用户、OS、CPU、IP、sleep/jitter、caps 等）。
- 心跳：周期取任务（一次一条）；任务 JSON 形状 `{"id","type","time","task_content"}`（`beaconsdk.Task`）。
- 结果：`beaconsdk.Result{ID, Time, Result, Sleep?}`；`Time` 必须**原样回带任务的 `time` 令牌**（监听器按 `(host_id, token)` 精确回写；退回秒级时间戳会让同秒任务串写）。
- `beacon_id` 必须跨进程重启稳定，否则每次上线都被当成新主机。

### 3.2 任务目录（按需实现，未实现必须降级）

必须支持的最小集合：`0x001` 下线、`0x002` 调 sleep、`0xA1` 命令；其余按功能包实现：

| 任务 | 内容 | 所需 caps | 说明 |
|---|---|---|---|
| `0xA2` 进程列表 | 空 | `proc_list_v2`（v2） | 先回执一条结果，再经带外进程通道上报 v2 JSON |
| `0xA4` 列目录 | 路径 | — | 目录清单 + 目录回报通道 |
| `0xA5` 投递 / `0xA6` 回传 | `数据面地址\|凭据\|...` | `file_cred_v1` + `file_proto_v2` | 用 `beaconsdk.FSClient` 直连文件节点 |
| `0xA7` 删文件 / `0xA9` 压缩 / `0xB0` 重命名 / `0xB1` 建目录 / `0xB2` 执行 | 各自格式 | — | 见规范 §3.1 |
| `0xA8` 加载插件 | 五段 | `file_cred_v1` + `file_proto_v2`（+平台） | BOF/PE/ELF 执行；参数 base64 不回显 |
| `0xAA` 终止进程 | PID | `proc_kill_v1` | 自保护 PID 必须拦截 |
| `0xB3` 超级终端 | 三段 | `dp_key_v1` | 直连终端节点（功能包 `terminal-plane`） |
| `0xB4` 注入 / `0xA3` 克隆 | 五段 | `proc_inject_v1` / `proc_clone_v1` | Windows x64；拉取→sha256 校验→注入 |
| `0xB5` 端口转发 | 六段（兼容旧四段） | `proxy_stream_key_v1`（`mode=socks5` 另需 `proxy_socks_v1`，`transport=lateral` 另需 `proxy_relay_v1`） | 长驻任务，受理即回执（功能包 `proxy-tunnel`） |
| `0xB6`/`0xB7`/`0xB8` 横向 | 见规范 | `lateral_parent_v1` 等 | 另读项目 `lateral` |
| `0xB9` 令牌操纵 | 子动作 | `token_ops_v1` | 仅 Windows |
| `0xAB` 插件治理 | `list` / `kill\|<id>` | `plugin_ctl_v1` | 维护运行中插件登记表 |

**未知任务类型必须回报 `beaconsdk.UnsupportedNotice`（「不支持该功能」）并继续运行**；静默丢弃等于任务永久 pending。

### 3.3 caps：如实声明，master fail-closed

- 用 `beaconsdk.Caps(...)` 拼装（去重、拒未知标识），经 `HostInfo.Caps` 上报。
- 有 master 门控的能力（`proc_kill_v1`、`proc_inject_v1`、`proc_clone_v1`、`bof_pe_v1`、`dp_key_v1`、`file_cred_v1`、`file_proto_v2`、`proxy_stream_key_v1`、`proxy_socks_v1`、`proxy_relay_v1`、`lateral_parent_v1`、`plugin_ctl_v1` 等）**不声明就不会下发**；声明了做不到会导致任务失败。
- 完整注册表与门控点见 `spec/beacon-development.md` §2；推荐最小集：`proc_list_v2,proc_kill_v1,dp_key_v1,file_cred_v1,proxy_stream_key_v1,data_cipher_v3,file_proto_v2`（按实现进度逐项累加）。

### 3.4 运行时护栏（MUST）

- **结果队列有界**：上限 64；溢出丢最老一条并为该条补发丢失回执（`beaconsdk.LostResultNotice`，带原令牌）。
- **panic 兜底**：任务体在带 recover 的执行单元里运行；单任务崩溃只回执失败结果，不得退出进程。
- **凭据不回显**：一次性凭据、会话密钥、转发 key、路由、sha256 不得出现在结果/日志/错误信息里。
- **自保护 PID**：`0xAA` 拒绝自身 PID、Windows 0/4、Linux 1。
- **心跳语义**：`0x002` 后结果携带新 sleep（`Result.Sleep`），否则监听器按旧窗口误判离线。
- **退出条件**：只有 `0x001`（或你自定的 kill date）允许正常退出。

## 4. 实施步骤（每步可验收）

1. **控制面骨架**：定义你的控制协议，实现 hello / poll / result 循环；caps 先报空或最小集；启动不崩。
   - 验收：用你的监听器（或 `examples/listener-tcp`）联调，主机能在监听器 `ListHosts` 中出现。
2. **`0xA1` 命令**：`os/exec` 执行，stdout/stderr + 退出码回显；结果带令牌。
   - 验收：master 下发一条命令，主机任务日志出现结果。
3. **caps 与任务分发**：按已实现能力拼 caps；未知类型降级；`0x002` 带新 sleep；panic recover。
   - 验收：caps 逐项对照实现；故意下发未实现类型，回报「不支持该功能」且进程存活。
4. **数据面（按选择的功能包）**：
   - `file-data-plane`：0xA5/0xA6 用 `beaconsdk.FSClient` 对接真实文件节点；
   - `terminal-plane`：0xB3 直连 pty 节点，先发 v3 能力声明帧；
   - `proxy-tunnel`：0xB5 控制 WS + 数据 WS；
   - 横向：见 `ai/prompts/lateral.md`。
   - 验收：每个能力实机跑一次并留存结果。
5. **插件与治理**（如选）：0xA8 五段解析、按类型执行、参数不回显；`plugin_ctl_v1` 维护登记表与 0xAB。
   - 验收：加载一个 `pluginbuild` 产物成功；kill 一个长跑插件并回带终止前输出。
6. **收尾**：自检清单逐项过；写交付说明（协议、caps、任务、限制、联调记录）。

## 5. 平台差异

- **Windows x64**：`0xB4` 注入（OpenProcess→VirtualAllocEx→WriteProcessMemory→CreateRemoteThread）、`0xA3` 克隆（取模板映像路径启动新进程再注入）、`0xB9` 令牌操纵；BOF/PE 内存加载；`plugin_ctl_v1` 单会话位。
- **Linux**：ELF 插件可经 `linux_memfd_v1` 内存执行（`memfd_create` + `/proc/self/fd`），失败明确回报、**不得回落落盘**；无注入/克隆/令牌操纵。
- 数据面 v3 协商：终端/代理面看能力声明帧；文件面只有 v3（统一帧内嵌认证加密），没有协商。
- **Windows 7 / 8 / Server 2012 工具链限制（实测）**：Go 1.21 起 `windows/amd64` 最低要求 Windows 10；本 SDK 模块要求 Go 1.27，**直接构建出的 Go beacon 无法在 Win7 上运行**（进程启动即退出，无日志）。若必须支持 Win7/2012：
  - 只复制 `sdk/beaconsdk`（纯标准库、无第三方依赖）到 `go 1.20` 模块，自行实现控制循环（`examples/beacon-tcp/main.go` 可作为起点）——该组合已在 Win7 实机验证可上线并执行 `0xA1`；
  - 或使用 C/Rust 等仍支持 Win7 的工具链实现 beacon；
  - 监听器/文件/终端/代理等 **Linux 节点侧不受影响**（Go 1.27 正常构建）。
  - 在交付说明里如实写明目标系统与构建工具链版本。

## 6. 验收清单（发布前逐项过）

- [ ] caps 逐项实测：声明的每个 cap 都有实现，每个实现都进了 caps；
- [ ] 结果一律带原令牌；队列溢出补丢失回执；
- [ ] 任务体 recover 兜底；未知类型回报「不支持该功能」且进程不退出；
- [ ] 凭据/会话密钥/路由/sha256 不出现在任何回显与日志；
- [ ] `beacon_id` 跨重启稳定；sleep/jitter 如实上报；`0x002` 后结果带新 sleep；
- [ ] 自保护 PID 拦截生效；
- [ ] master 联调：上线、`0xA1`、至少一个数据面能力成功；
- [ ] 交付说明写清控制协议、caps、任务清单、平台差异与已知限制。

## 7. 常见错误

- 结果不带令牌或退化成秒级时间戳 → 同秒多任务串写。
- 未实现的任务类型静默丢弃 → master 永久 pending。
- 声明了没实现的 caps → master 下发后失败；实现了不声明 → 入口不出现。
- 把一次性凭据/会话密钥写进结果或日志。
- 任务体没有 recover，一次 panic 带走整个 beacon。
- 尝试对接内置 HTTP 监听器（载荷身份校验不通过）——第三方 beacon 应配自己的监听器。
- 插件执行阻塞心跳（长跑插件必须独立执行单元）。
