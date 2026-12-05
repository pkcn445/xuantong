---
id: beacon-caps
type: pack
title: beacon 能力与任务契约
---

# 功能包：beacon 能力与任务契约（`xt-beacon/v1`）

## 适用项目

`beacon`（必读，不是可选）。

## 它解决什么

master 不直接连 beacon，只通过监听器台账里的 `HostInfoMsg.caps` 决定**敢不敢下发**任务。caps 与任务契约错一个，结果就是「任务永远 pending」「操作员看不到入口」或「下发即失败」。本功能包把 caps 注册表、任务目录、结果信封与运行时护栏收敛成可执行实现。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 完整规范（主） | `spec/beacon-development.md` |
| 任务内容格式（完整定义） | `docs/rpc-spec.md` §7 |
| SDK 契约层 | `sdk/beaconsdk`（零第三方依赖） |
| 成对示例 | `examples/beacon-tcp` + `examples/listener-tcp` |

## 1. 能力模型与 caps（如实声明）

caps 经 `HostInfoMsg.caps` 上报（逗号分隔，`beaconsdk.Caps()` 拼装，去重且拒未知标识）。**有 master 门控的能力未声明即不下发；声明不实会导致任务失败。**

| caps | 语义 | master 门控点 |
|---|---|---|
| `proc_list_v2` | 0xA2 用 v2 JSON 回报 | 无门控（master 据此选格式） |
| `proc_kill_v1` | 支持 0xAA | 0xAA 下发前 |
| `proc_inject_v1` | 支持 0xB4 注入（Win x64） | 注入编排 |
| `proc_clone_v1` | 支持 0xA3 克隆（Win x64） | 克隆编排 |
| `linux_memfd_v1` | Linux 插件 memfd 内存执行 | 无硬门控（执行语义自述） |
| `token_ops_v1` | 支持 0xB9 令牌操纵 | 0xB9 / 0xB8 的 `token:` |
| `bof_pe_v1` | 支持 bof-pe 整 PE 内存加载 | pe 插件下发前 |
| `dp_key_v1` | 支持终端面会话密钥（0xB3） | 超级终端编排 |
| `file_cred_v1` | 支持文件节点凭据握手 | 0xA5/0xA6/0xA8 下发前 |
| `file_proto_v2` | 支持文件面协议 v2 | 文件/插件/注入链路双侧校验 |
| `proxy_stream_key_v1` | 支持代理面 stream 密钥（0xB5） | 端口转发编排 |
| `proxy_socks_v1` | 0xB5 `mode=socks5`：解析 open 控制帧动态目标并即时拨号 | SOCKS5 转发（`mode=socks5`）创建前检查 |
| `proxy_relay_v1` | 0xB5 `transport=lateral`：用横向链路 `OPEN(connect)` 字节流承载控制/数据 WS | lateral 传输创建前检查（主机须为内网叶子） |
| `data_cipher_v3` | 数据面支持 v3 认证加密 | 无门控（对端协商） |
| `http_profile_v2` / `sched_v1` | 内置 HTTP 树自述 | 无门控（第三方按需） |
| `lateral_parent_v1` | 可作横向父级（0xB6/0xB8） | 0xB6/0xB8 编排 |
| `lateral_leaf_v1` | 横向叶子后门 | 无门控（直连不声明） |
| `lateral_tcp_v1` / `lateral_smb_v1` | 横向传输 | 无门控（按 OS 约束） |
| `lateral_multi_hop_v1` | 可作下一层父级（预留） | v1 无入口 |
| `lateral_relay_v1` | 叶子可经监听器中继 `OPEN(connect)` | 无门控（白名单控制） |
| `lateral_smb_reverse_v1` | SMB reverse | 无门控（协商） |
| `lateral_exec_ssh_v1` / `lateral_exec_psexec_v1` | 0xB8 投递技术 | 技术矩阵校验 |
| `plugin_ctl_v1` | 0xAB 插件治理 | 0xAB 下发前 |

推荐最小集（按实现进度逐项累加）：`proc_list_v2,proc_kill_v1,dp_key_v1,file_cred_v1,proxy_stream_key_v1,data_cipher_v3,file_proto_v2`。

## 2. 任务目录（按需实现，未实现必须降级）

任务形状 `{"id","type","time","task_content"}`（`beaconsdk.Task`）：

| 类型 | 内容 | 结果期望 |
|---|---|---|
| `0x001` 下线 | 空 | 回报后退出进程 |
| `0x002` 调 sleep | 新秒数（≥1） | 成功文案 + `Result.Sleep` 新值 |
| `0xA1` 命令 | 命令串 | 多行 stdout/stderr + 退出码 |
| `0xA2` 进程列表 | 空 | 先回执，再带外上报 v2/v1 快照 |
| `0xA3` 克隆 / `0xB4` 注入 | 五段（PID/sha256） | 拉取→校验→注入；Linux 回报不支持 |
| `0xA4` 列目录 | 路径 | 目录清单 + 目录回报通道 |
| `0xA5` 投递 / `0xA6` 回传 | 地址\|凭据\|… | 用 `FSClient`；凭据不回显 |
| `0xA7` 删文件 / `0xA9` 压缩 / `0xB0` 重命名 / `0xB1` 建目录 / `0xB2` 执行 | 各自格式 | 成功/失败原因 |
| `0xA8` 加载插件 | 五段 | BOF/PE/ELF 执行；参数 base64 不回显 |
| `0xAA` 终止进程 | PID | 自保护 PID 拦截 |
| `0xB3` 终端 / `0xB5` 转发 / `0xB6`·`0xB7`·`0xB8` 横向 / `0xB9` 令牌 | 见规范 | 对应功能包 |
| `0xAB` 插件治理 | `list` / `kill\|<id>` | 运行中插件登记表 |

**未知类型必须回报 `beaconsdk.UnsupportedNotice`（「不支持该功能」）并继续运行**；静默丢弃 = 任务永久 pending。

## 3. 结果信封

- `beaconsdk.Result{ID, Time, Result, Sleep?}`；`Time` **CRITICAL**：原样回带任务的 `time` 令牌。监听器按 `(host_id, token)` 精确回写；退回秒级时间戳会让同秒多任务串写。
- 待发队列上限 64；溢出丢最老一条并为**该条**补发丢失回执（`LostResultNotice`，带原令牌），保证任务记录要么有结果要么有失败标记；回执队列自身上限 64。
- `0x002` 的结果必须携带新 sleep，否则监听器按旧在线窗口误判离线。

## 4. 主机身份与上线

- `HostInfo`（`beaconsdk.HostInfo`）字段与内置后门逐字一致；`Id`=`BeaconId` 必须跨进程重启稳定（同一主机重复上线不能变新主机）。
- `Caps` 用 `Caps()` 拼装；`SleepTime`/`JitterPercent` 如实上报（监听器按 `clamp(sleep+sleep×jitter/100+60, 120s, 1800s)` 推导在线窗口）。
- 进程/目录快照走带外通道；普通 beacon 不需要填 `lateral` 元数据。

## 5. 运行时护栏（MUST）

| 护栏 | 契约 |
|---|---|
| 有界队列 | 结果队列 64、丢失回执队列 64 |
| panic 兜底 | 任务体在带 recover 的执行单元里运行；崩溃只回执失败，不退出进程 |
| 凭据不回显 | 一次性凭据、会话密钥、转发 key、路由、sha256 不出现在结果/日志/错误 |
| 自保护 PID | 0xAA 拒绝自身 PID、Windows 0/4、Linux 1 |
| 心跳语义 | 任务经心跳领取（一次一条）；0x002 后结果带新 sleep |
| 插件生命周期 | 不设固定时限；声明 `plugin_ctl_v1` 必须维护登记表并响应 0xAB |
| 退出条件 | 只有 0x001（或自定 kill date）允许正常退出 |

## 6. 实现步骤

1. 在控制循环里接入 `beaconsdk`：`Task` 解析、`Result` 回传、caps 拼装。
2. 实现 `0x001`/`0x002`/`0xA1`，跑通「上线→下发→结果」。
3. 按已选功能包逐项实现任务类型；每加一个 cap 前先确认实现已实测。
4. 加护栏：有界队列 + 丢失回执、panic recover、令牌回带、凭据脱敏、自保护 PID。
5. 按项目提示词的自检清单逐项过；实机联调 master。

## 验收

- [ ] caps 逐项实测：声明的每个 cap 都有实现，每个实现都进了 caps；
- [ ] 结果一律带原令牌；队列溢出补丢失回执；
- [ ] 未知任务类型回报「不支持该功能」且进程存活；
- [ ] 任务 panic 只回执失败结果；
- [ ] 凭据/会话密钥/路由/sha256 不出现在任何回显与日志；
- [ ] `beacon_id` 跨重启稳定；`0x002` 结果携带新 sleep；
- [ ] 自保护 PID 拦截生效；
- [ ] master 实机：主机上线、`0xA1`、至少一个门控能力（文件/终端/转发）成功。

## 常见错误

- 结果不带令牌或退化成秒级时间戳 → 同秒任务串写。
- 未知类型静默丢弃 → 永久 pending。
- 声明了没实现的 caps（下发即失败）或实现不声明（入口不出现）。
- 任务体没有 recover，一次 panic 带走整个 beacon。
- 用 caps 表达「节点支持的操作」以外的语义（caps 是**主机能力**，不是 RPC 能力清单）。
- 插件执行阻塞心跳（长跑插件必须独立执行单元）。
