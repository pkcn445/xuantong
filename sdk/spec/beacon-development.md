# 玄同 Beacon 开发规范（xt-beacon/v1）

> 状态：`xt-worker-contract/v1` 的规范正文；面向 **beacon（植入体）作者**。
> 与 `sdk/beaconsdk`（Go 契约层）、`sdk/examples/beacon-tcp`（配套示例）同版本演进。
> 本文件中的 MUST / MUST NOT / SHOULD / MAY 与 SDK 规范同义。

---

## 0. 一句话

**beacon 与监听器成对开发：监听器用 `sdk/listenerworker` 接入 master，beacon
经监听器自定的控制通道收任务、回结果；任务内容（type + content）由 master 拼好、
监听器只做不透明中转——解析、执行与平台能力（文件收发、终端、转发、横向、注入、
插件、进程操作）的对接义务全部在 beacon 侧，本规范就是这些契约的唯一收敛入口。**

---

## 1. 范围与角色

```
┌──────────┐  你的控制协议    ┌──────────────┐  ListenerWorkerService  ┌────────┐
│  beacon  │ ◀─────────────▶ │ 监听器节点    │ ◀─────────────────────▶ │ master │
│（你开发） │  （你定义传输/   │（listenerworker│   （gRPC，SDK 承担）      │（编排） │
│          │    加密/握手）    │  SDK 开发）   │                         └────────┘
└────┬─────┘                 └──────────────┘
     │ 一次性凭据直连（字节流不经 master、不经监听器）
     ▼
┌────────────┐  ┌────────────┐  ┌────────────┐
│ fileworker │  │ pty_worker │  │proxy_worker│
│ 文件面      │  │ 终端面      │  │ 代理面      │
└────────────┘  └────────────┘  └────────────┘
```

| 角色 | 定义 | 谁开发 |
|---|---|---|
| **beacon** | 运行在受控主机上的植入体：上线、心跳取任务、执行、回结果、按需直连数据面节点 | **你**（本规范的读者） |
| 监听器节点 | beacon 的回连端点与任务队列；经 `ListenerWorkerService` 被 master 调用 | 你（用 `sdk/listenerworker`）或用内置 http_bind_worker |
| master | 控制台与编排方：拼装任务内容、铸发一次性凭据、权限与审计 | 平台 |
| 数据面节点 | fileworker / pty_worker / proxy_worker：字节流的真正对端，各自按会话 / 按 stream 铸发密钥 | 平台 |

**成对开发模型**：master 不关心监听器与 beacon 怎么通信（传输、加密、上线握手由
你定义）。beacon 对接平台能力的入口有两个——①任务内容段（master 拼好、带一次性
凭据与节点地址），②HostInfoMsg 的 caps 上报（master 据此决定敢不敢下发）。

**与内置 HTTP 监听器的关系**：内置 http_bind_worker 的载荷身份校验要求编译期注入
`PAYLOAD_KEY`（监听器秘密的派生值，只经 builder 进产物）——第三方 beacon **按设计
无法对接内置 HTTP 监听器**。你的 beacon 配你的监听器；平台能力（文件面等）对任何
beacon 开放。

---

## 2. 能力模型与 caps 注册表

caps 经 `HostInfoMsg.caps` 上报（逗号分隔，`sdk/beaconsdk.Caps()` 拼装）。对有
master 门控的能力，master **fail-closed**：未声明对应操作直接拒绝下发，不产生
永久 pending 任务。

**如实声明**：声明了做不到 → 任务下发后失败；做得到不声明 → 操作对 master 不可
见（操作员看不到入口）。两者都算 bug。

| caps | 语义 | master 门控点 |
|---|---|---|
| `proc_list_v2` | 进程列表走 v2 JSON（§3.0xA2）回报 | 无下发门控；master 据此选择 v2 / 旧格式 `"pid,name "` |
| `proc_kill_v1` | 支持 0xAA 终止进程 | 0xAA 下发前检查 |
| `proc_inject_v1` | 支持 0xB4 注入（Windows x64） | 注入编排（`/c2/inject`） |
| `proc_clone_v1` | 支持 0xA3 进程克隆（Windows x64） | 克隆编排（`/c2/clone`） |
| `linux_memfd_v1` | Linux 插件读入内存经 memfd 执行、不落盘（0xA8） | 无硬门控（执行语义自述；插件架构另有双端比对） |
| `token_ops_v1` | 支持 0xB9 令牌操纵（Windows） | 0xB9 下发、0xB8 的 `token:` 凭据形态 |
| `bof_pe_v1` | 支持 bof-pe——`filetype=pe` 整 PE 映像进程内内存加载（0xA8，Windows x64） | pe 插件下发前检查 |
| `dp_key_v1` | 能接收并使用终端面会话密钥（0xB3 第 2 段 32 位 hex） | 终端编排（超级终端入口） |
| `file_cred_v1` | 支持文件节点凭据握手（§5） | 0xA5 / 0xA6 / 0xA8 下发前检查（主机侧） |
| `file_proto_v2` | 支持文件面协议 v2（统一帧 + 认证加密） | 文件 / 插件 / 注入链路的破坏性切换校验（主机与文件节点**双方**） |
| `proxy_stream_key_v1` | 能接收并使用代理面 per-stream 密钥（0xB5） | 端口转发编排 |
| `proxy_socks_v1` | 能按 0xB5 `mode=socks5` 解析 open 控制帧里的动态目标并即时拨号（**动态目标**） | SOCKS5 转发（`mode=socks5`）创建前检查主机 caps |
| `proxy_relay_v1` | 能用横向链路 `OPEN(connect)` 的字节流承载代理控制/数据 WebSocket（0xB5 `transport=lateral`） | lateral 数据面转发创建前检查主机 caps（且主机必须是内网叶子） |
| `data_cipher_v3` | 数据面支持认证加密格式 v3（§6） | 无 master 门控；终端 / 代理面按能力声明帧协商，声明即承诺 |
| `http_profile_v2` | 控制面走 HTTP profile v2（内置 HTTP 树自述） | 无门控；第三方 beacon 按自有控制面决定是否声明 |
| `sched_v1` | 调度器支持 kill date / working hours（内置树自述） | 无门控 |
| `lateral_parent_v1` | 可作横向链路父级（0xB6 / 0xB8 字节搬运） | 0xB6 建链、0xB8 投递编排 |
| `lateral_leaf_v1` | 横向叶子后门（由监听器在叶子编译 / 上线时写入校验） | 无 master 门控（直连 beacon 不声明） |
| `lateral_tcp_v1` / `lateral_smb_v1` | 横向链路支持 TCP / SMB 传输 | 无 master 门控（0xB6 传输由操作员与父级 OS 约束；SMB 仅 Windows 父级） |
| `lateral_multi_hop_v1` | 支持 `OPEN(relay)` 与作为下层叶子的父级（多级中继：父级自身也是内网叶子时用上行链路 `OPEN(relay, link_id)` 作中继通道） | 无 master 门控；监听器在父级是内网叶子时把 0xB6 内容改为 `stream` 形式 |
| `lateral_relay_v1` | 叶子可经监听器中继 `OPEN(connect)`（数据面直连失败的受控代拨） | 无 master 门控（由监听器白名单与链路协商控制） |
| `lateral_smb_reverse_v1` | 支持 SMB reverse（父级监听、叶子拨管道）；未实现 MUST NOT 声明 | 无 master 门控（链路建立时按传输协商） |
| `lateral_exec_ssh_v1` / `lateral_exec_psexec_v1` | 父级支持 ssh / psexec 投递技术（0xB8） | 0xB8 技术矩阵（ssh=Linux 父级，psexec=Windows 父级） |
| `plugin_ctl_v1` | 支持 0xAB 插件治理：运行中插件登记、列出与操作员终止（§3.5） | 0xAB 下发前检查（插件治理操作面） |

> 标「无 master 门控」的是自述 / 对端协商型能力：master 不会因缺它拒绝操作，
> 但声明不实会让对端按错误能力协商（例如声明 `lateral_smb_v1` 却只实现 TCP）。
> 有门控的能力则必须如实声明——master 按 caps fail-closed，不声明就不会下发。

完整能力推荐集（覆盖命令 + 进程 + 文件收发 + 终端 + 转发；按实现进度逐项累加，
做不到的 MUST NOT 声明）：`proc_list_v2,proc_kill_v1,dp_key_v1,file_cred_v1,proxy_stream_key_v1,proxy_socks_v1,proxy_relay_v1,data_cipher_v3,file_proto_v2`。

---

## 3. 任务契约

任务经你的监听器送达（一次一条；队列语义由监听器定，参考内置实现的节点级 50 条
上限）。`sdk/beaconsdk.Task` 的 JSON 形状：

```json
{"id":"...","type":"0xA1","time":1730000000123456789,"task_content":"id"}
```

**三条硬规矩**：

1. **令牌回带**：结果的 `time` 字段 MUST 原样回带任务的 `time` 令牌（监听器按
   `(host_id, token)` 精确回写；退回秒级时间戳会让同秒多任务互相串写）。
2. **未知类型降级**：不认识的任务类型 MUST 回报「不支持该功能」（常量
   `beaconsdk.UnsupportedNotice`）并继续运行——master 会对旧 beacon 下发新任务
   类型，静默丢弃等于永久 pending。
3. **panic 兜底**：任务体 MUST 在带 recover 的执行单元里运行；单任务崩溃只回执
   一条失败结果，MUST NOT 终止 beacon 进程（§10）。

### 3.1 任务目录

| 类型 | 内容格式 | 所需 caps | 结果期望 |
|---|---|---|---|
| 0x001 下线 | 空 | — | 回报后退出进程 |
| 0x002 调 sleep | 新的心跳秒数（≥1） | — | 成功文案 + 结果携带新 sleep（`Result.Sleep`） |
| 0xA1 命令 | 命令串 | — | 多行回显 stdout/stderr + 退出码 |
| 0xA2 进程列表 | 空 | `proc_list_v2`（v2 格式） | 先回执一条结果，再经进程回报通道发快照（§3.2） |
| 0xA3 进程克隆 | 五段（同 0xB4，PID=克隆模板） | `proc_clone_v1` | Win 专属；Linux 回报不支持 |
| 0xA4 列目录 | 目录路径 | — | 目录清单；同时经目录回报通道上报 |
| 0xA5 投递文件 | `数据面地址\|拉取凭据\|落地名\|目标目录` | `file_cred_v1` + `file_proto_v2` | 落地成功 / 失败原因；凭据不回显 |
| 0xA6 回传文件 | `数据面地址\|推送凭据\|目标文件路径` | `file_cred_v1` + `file_proto_v2` | 同上；空文件先拒绝 |
| 0xA7 删文件 | 文件路径 | — | 成功 / 失败原因 |
| 0xA8 加载插件 | 五段（§3.3） | `file_cred_v1` + `file_proto_v2`（+ 平台匹配） | 按命令类完整多行回显；参数 base64 不回显 |
| 0xA9 压缩 | `路径,新名`（逗号分隔） | — | 成功 / 失败原因 |
| 0xAA 终止进程 | 十进制 PID | `proc_kill_v1` | 成功 / 失败；自保护 PID 见 §10 |
| 0xB0 重命名 | `路径,新路径`（逗号分隔） | — | 成功 / 失败原因 |
| 0xB1 建目录 | 目录路径 | — | 成功 / 失败原因 |
| 0xB2 执行程序 | `路径\|参数` | — | 执行结果 |
| 0xB3 超级终端 | `终端ws地址\|32hex会话密钥\|可执行路径` | `dp_key_v1` | 见 §7；结果只报会话建立成败 |
| 0xB4 注入 | `数据面地址\|HTTP拉取路由\|凭据\|PID\|sha256` | `proc_inject_v1` | 见 §3.4；Linux 回报不支持 |
| 0xB5 端口转发 | `控制ws地址\|16位转发key\|目标地址或 -\|转发ID\|模式\|传输`（第 5/6 段可缺省） | `proxy_stream_key_v1`（+`proxy_socks_v1` / `proxy_relay_v1`） | 见 §8；长驻任务，受理即回执 |
| 0xB6 建横向中继 | `xtl1\|ws\|中继ws\|relay_key\|link_id\|传输\|方向\|父级地址\|超时\|重试` 或 `xtl1\|stream\|-\|link_id\|传输\|方向\|父级地址\|超时\|重试` | `lateral_parent_v1`（stream 形式还需多跳能力） | 父级字节泵，见 §9 |
| 0xB7 断中继 | link_id | — | 停止对应中继 |
| 0xB8 横向投递 | `xtle1\|技术\|目标\|凭据\|数据面地址\|拉取路由\|PULL凭据\|文件名\|sha256\|目标侧名\|cleanup\|link_id\|extra` | `lateral_parent_v1` + 技术项 | 多行步骤回报；凭据 / 口令绝不回显 |
| 0xB9 令牌操纵 | `steal\|PID` / `make\|b64用户\|b64口令\|登录类型` / `revert` / `status` | `token_ops_v1` | 仅 Windows；结果只含身份与 PID |
| 0xAB 插件治理 | `list` / `kill\|<十进制插件编号>` | `plugin_ctl_v1` | list 回 JSON、kill 回人读文案；见 §3.5 |

### 3.2 0xA2 的双格式

- **v2（声明 `proc_list_v2`）**：先回执一条任务结果（「进程获取成功！」），再经
  监听器的进程回报通道发 `beaconsdk.ProcListV2` JSON：`version=2`、条目封顶
  2048、序列化封顶 512 KiB，超限置 `truncated` 裁剪条目。
- **v1（未声明）**：`"pid,name "` 拼接串，同通道上报。
- 进程通道是控制面的一部分（内置 HTTP 树为 API[3]），在你的协议里对应「带外
  上报」路径——监听器实现 §12 的对接义务时会消费它。

### 3.3 0xA8 的五段细节

```
数据面地址|一次性拉取凭据|文件类型|执行方式|参数
```

- `文件类型=bof`：第 4 段为入口符号（缺省 `go`）、第 5 段为 base64(bof_pack)，
  Windows x64 内存加载、不落盘。参数段 MAY 包含 `|`——解析 MUST 按前 4 段切分、
  第 5 段整段保留（`beaconsdk.ParsePluginLoad` 的口径）。
- `文件类型=pe`（bof-pe，声明 `bof_pe_v1` 时）：载荷是 **x64 PE32+ 映像**（EXE 或
  DLL），第 4 段同样是入口**导出名**（缺省 `go`）、第 5 段同样是 base64(bof_pack)；
  beacon MUST 在进程内内存加载（不落盘）并按导出名找到 `void go(char *args, int len)`
  入口调用，`DllMain` 不调用。Beacon API 注入支持两条路径：导出占位覆写（静态占位
  函数被改写为跳转）与 `beacon_compatibility.dll` 影子导入；不导出 Beacon 名字、
  只用系统 API 的 PE 照常加载。映像上限 32 MiB；加载失败（非 x64 PE32+、无入口导出、
  重定位不支持等）回报具体原因，MUST NOT 回落落盘执行。
- `文件类型=elf`：Linux 插件。声明 `linux_memfd_v1` 的 beacon 读入内存经
  `memfd_create` + `/proc/self/fd` 执行、不落盘（失败回报具体原因，MUST NOT 回落
  落盘）；未声明者允许落盘执行。执行前 MUST 比对插件 ELF 头机器架构与自身架构。
- 执行期约束（beacon 侧 MUST）：插件**不设固定执行时限**——生命周期由操作员经
  0xAB 治理（§3.5）；stdout/stderr 各封顶 512 KiB（BOF 入口同值）；插件挂死
  MUST NOT 拖住心跳与其它任务（独立执行单元）。
- **取件路由固定 WS RAPI[1]**（不随文件传输的编译期选择变）；`sdk/beaconsdk` 的
  HTTP 客户端不覆盖它——按 §5 的帧规范自行实现 WS 承载（帧格式完全相同）。

### 3.4 0xA3 / 0xB4 的拉取-校验-注入链

- 拉取 MUST 走**任务第 2 段路由**（随机 HTTP 拉取路由，不是任何编译期配置），
  对原始 **hex 文本** 计算 SHA-256 与第 5 段比对，通过才解码为二进制
  （`beaconsdk.FSClient.PullVerifiedHex`）。
- **0xB4 注入目标是第 4 段 PID 的进程本身**：`OpenProcess`（`PROCESS_CREATE_THREAD|
  PROCESS_QUERY_INFORMATION|PROCESS_VM_OPERATION|PROCESS_VM_WRITE|PROCESS_VM_READ`）
  → `VirtualAllocEx` → `WriteProcessMemory` → `CreateRemoteThread`；MUST NOT 新建
  同名进程承载载荷；`OpenProcess` 失败 MUST 回报具体 Win32 错误。
- **0xA3 克隆以第 4 段 PID 为模板**：取其完整映像路径（
  `QueryFullProcessImageName`）启动同名新进程，再把同一份载荷注入这个新进程；
  克隆必然新增一个同名进程条目。
- 失败回报只描述原因，MUST NOT 回显凭据 / 路由 / sha256（错误文本过
  `redactPullError` 式的抹除）。

### 3.5 0xAB 插件治理（运行中插件 list / kill）

0xA8 插件**不设固定执行时限**：键击记录、截图轮询等长跑插件运行到自然结束，
或被操作员经 0xAB 终止。0xAB 内容是子动作风格（与 0xB9 一致）：

```
list                # 列出运行中插件
kill|<十进制编号>    # 终止指定编号的插件
```

**运行中插件登记表（声明 `plugin_ctl_v1` 的 beacon MUST 维护）**：

- 每次 0xA8 插件任务受理并开始执行时登记一条，任务结束（正常 / 失败 / 被终止）
  时注销；
- 编号是 beacon 进程内**单调递增**的正十进制整数（从 1 起、进程重启归零）；操作
  员据此把 0xA8 结果（附「（插件编号 #N）」）与 list 条目对上号；
- 条目至少记录：编号、文件类型（0xA8 第 3 段原样）、入口符号或执行方式、启动
  Unix 秒、执行阶段、已收集输出字节数；
- `kill` 指向刚结束的编号 MUST 回报「无此插件或已结束」（幂等，MUST NOT 报错重试）。

**结果格式**：

- `list` 结果 MUST 为 JSON：`{"running":[{"id":1,"kind":"bof","entry":"go",
  "started_at":1730000000,"phase":"entry","output_bytes":123,"pid":456}]}`；无运行中
  插件时 `running` 为空数组。`phase` 在 Windows BOF/PE 上为 `entry`（入口执行中）
  或 `async`（入口已返回、回调未注销），Linux 子进程为 `running`；`pid` 可选（Linux
  子进程携带）。
- `kill` 结果 MUST 为人读文案（`终止信号已发出（插件编号 #N）` / `无此插件或已结束
  （插件编号 #N）` / 失败原因）；被终止插件的原 0xA8 任务结果 MUST 包含「已被操作员
  强制终止」与插件编号，并回带终止前已收集的输出（受 512 KiB 上限约束）。

**各平台终止语义**：

| 平台 / 阶段 | 终止动作 | 已知限制（MUST 如实写入文档） |
|---|---|---|
| Windows 入口执行中 | 会话过期 + 尽力 `TerminateThread`（真实线程句柄）；失败回落放弃等待，镜像不回收 | 被终止线程若持有 loader lock / 堆锁，后门可能不稳定，必要时重启后门 |
| Windows 异步回调阶段 | 会话过期：后续输出丢弃、会话位释放 | BOF 自建线程无句柄可终止，MAY 继续运行至后门退出；beacon MUST NOT 声称已终止它们 |
| Windows 落盘插件（exe 等） | 取消执行上下文，终止子进程 | 子进程可能已派生子进程，不被连带终止 |
| Linux 子进程 | 向插件**进程组**发 SIGKILL（`sh`/`bash` 下插件是孙进程），等待退出有兜底上限 | 插件自身的孙进程若另建进程组，不被连带终止 |

**单会话位**：Windows BOF/PE 共用同一会话位——长跑插件占用期间新的 BOF/PE 任务
MUST 立即回报「另一个 BOF 正在执行」；`kill` 释放会话位后 MUST 接受新任务。多会话
并发不在 v1 范围内。Linux 不做单会话位，可并发多个插件。

**未声明 `plugin_ctl_v1` 的 beacon**：收到 0xAB MAY 回报「不支持该功能」并继续运行；
master 经 caps 门控本不应向它下发。

---

## 4. 主机身份与上线

| 事项 | 契约 |
|---|---|
| beacon_id | 稳定主机标识（`HostInfo.Id` = `BeaconId`）。派生方式由监听器定义（内置 HTTP 参考为 `beacon_salt + 主机指纹`）；同一主机的标识 MUST 跨进程重启稳定，否则每次上线都被当成新主机 |
| HostInfo | 上报模型见 `beaconsdk.HostInfo`（JSON 字段与内置后门逐字一致）；`Caps` 用 `Caps()` 拼装、`SleepTime` / `JitterPercent` 如实上报——监听器按 `clamp(sleep+sleep×jitter/100+60, 120s, 1800s)` 推导在线窗口 |
| 会话恢复 | beacon 进程重启后短暂显示离线属预期：监听器保留旧会话至存活期到期。同一 beacon_id 的重复握手由监听器裁决 |
| 进程快照 | 0xA2 的缓存归属监听器；双格式见 §3.2 |
| 横向元数据 | 内网叶子主机经监听器写入 `lateral`（parent/root/depth 等），普通 beacon 不需要填 |

---

## 5. 文件面对接（fileworker）

### 5.1 路由与下标

数据面路由共 7 条（`RAPI[7]`，随机形状 `/<前缀>/<uuid>`），beacon 侧相关：

| 下标 | 用途 | 承载 |
|---|---|---|
| 0 | 拉取对象（0xA5 落地文件、shellcode 产物） | WS |
| 1 | 拉取插件（0xA8 固定走这里） | WS |
| 2 | 推送回传文件（0xA6） | WS |
| 3 | HTTP 拉取（0xA5 的 HTTP 形态、**0xA3/0xB4 任务第 2 段**） | HTTP |
| 4 | HTTP 推送（0xA6 的 HTTP 形态） | HTTP |
| 5 | stage 分段拉取（C stager，CRC32 链；与 Go beacon 无关） | HTTP |

路由由监听器 / 操作员在接入时提供给你（内置树写在编译期配置）。0xA5/0xA6 的
任务内容只带**地址与凭据**，路由是你自己的配置；WS 与 HTTP 二选一（内置树在编译
期定死，第三方 beacon 自行决定并在 0xA3/0xB4 之外的场景保持一致）。

### 5.2 凭据握手

```
beacon ── hello（以一次性凭据 AES-128-GCM 加密，AAD="vb2fs|req|"）──▶ 文件节点
       ◀─ helloack（同凭据加密；回带会话标识 + 一次性会话密钥 + 对象总长）──
```

- 凭据是 32 位十六进制（16 字节 = AES-128 密钥长度）、单次使用、TTL 默认 600 秒，
  握手即消费；凭据 **MUST NOT** 出现在 URL、请求头、请求体明文或错误信息里。
- 会话密钥同样是 16 字节；握手后的所有帧以会话密钥加密，HTTP 通道每请求携带
  `X-VB-Session: <会话标识>`（公开标识，不是秘密）。
- 握手被拒时节点明文回 `{"code":"400","message":"..."}`——把它带出来，操作员
  才知道是凭据无效还是分区不开放。

### 5.3 帧协议（fsproto v2）

包 = `AES-128-GCM(nonce12 ‖ enc(明文) ‖ tag16)`，明文 = `[4B 大端帧头长][帧头
JSON][原始数据]`——**帧头整体加密**，链路上不暴露文件名与偏移。AAD =
`vb2fs|<方向>|<会话标识>`（握手阶段会话标识为空串；命名空间与终端 / 代理面的
`vb3|` 隔离）。

帧类型：`hello` / `helloack` / `open` / `openok` / `get` / `chunk` / `chunkok` /
`end` / `endok` / `err`。

| 硬约束 | 值 |
|---|---|
| 线上包上限 | HTTP 512 KiB / WS 1 MiB，超限服务端直接拒绝 |
| 分片块长 | 「包上限 − 32 字节协议开销 − 1 KiB 帧头预算」（常量 `FSHTTPChunkSize` / `FSWSChunkSize`） |
| 写入定位 | 按帧内 `offset` 定位（不依赖分片长度恒等），同偏移重传幂等 |
| 拉取序列 | 循环 `get(offset)` → `chunk`（或 `end` 结束） |
| 推送序列 | `open` → `chunk`×N（每片回 `chunkok`）→ `end` → `endok` |

实现直接用 `sdk/beaconsdk` 的 `fsproto.go`（与平台单一来源逐字节一致的副本）与
`FSClient`（HTTP 形态）；WS 形态按本节帧规范自实现，帧编解码与 HTTP 完全相同。

### 5.4 桶策略速览

temp（中转，取完即删）/ sync（回传）/ plugin / trojan / shellcode / file——对
beacon 的可见性只有「凭据绑定的那个对象」：凭据绑定 pull 就是拉、绑定 push 就是
推，beacon 无需也不能感知桶的存在。

---

## 6. 密文格式

完整规范见 [`data-plane-cipher.md`](data-plane-cipher.md)。beacon 侧要点：

- 三格式自动判别（只看 ASCII 前缀 `v2:` / `v3:`，MUST NOT 按长度判别）：v1 旧 CBC
  固定 IV、v2 随机 IV CBC、**v3 = AES-128-GCM 认证加密**（nonce12‖ct‖tag16）。
- v3 的 AAD 绑方向与内容标识：终端面 = 会话密钥指纹、代理面 = stream token、
  文件面 = 会话标识（§5.3 的 `vb2fs|` 独立命名空间）。
- **声明即承诺**：终端 / 代理面连上后经受保护通道声明 v3（§7/§8），声明后收到
  更弱格式 MUST 拒收（fail-closed）；未声明能力的存量互通不受影响。
- 文件面例外：只有 v3（统一帧内嵌认证加密），没有协商。

---

## 7. 终端面（pty_worker，0xB3）

```
内容三段：终端节点ws地址 | 32位hex会话密钥 | 可执行路径
```

1. beacon 主动出站连接第 1 段的终端 WebSocket（**直连 pty_worker，字节流不经
   master、不经监听器**；HTTP 轮询的 beacon 一样能发起出站 WS）。
2. 连上后**先发一条加密的能力声明帧**：明文 `XVB3CAP|3`，以第 2 段会话密钥做
   v3 GCM，AAD = `vb3|req|<SHA-256(会话密钥)[:8] hex>`——声明不可伪造（攻击者
   没有会话密钥），旧服务端解不开就按旧格式数据帧处理。
3. 之后双向终端字节流：v3 帧（AAD 同上，方向 req/rsp），浏览器侧的另一半连接由
   pty_worker 对接。
4. 会话密钥**单次使用、TTL 10 分钟**——0xB3 下发后尽快接入；接入失败回报原因
   （如 `vm.` 类错误不适用，这里是网络 / 凭据类错误），成功后按需回报一条结果。

---

## 8. 代理面（proxy_worker，0xB5）

```
内容六段：控制ws地址 | 16位转发key | 目标地址或 - | 转发ID | 模式(port|socks5) | 传输(direct|lateral)
第 5/6 段在 port/direct 时可省略（旧四段格式），缺省 mode=port、transport=direct。
```

解析 MUST 同时接受四段与六段内容（旧四段按 `port`/`direct` 归一；`beaconsdk.ParseForward`
已按此口径实现，且会校验未知 mode/transport 并报错）。旧后门用 `SplitN(...,4)` 解析六段
内容时第 4 段会变成 `转发ID|mode|transport`——它只用于进程内去重，不影响行为；新后门
按六段完整解析、以 `ForwardID` 去重。

1. beacon 出站连接控制 WS，首帧 MUST 发送**精确的** `hello|proxyv1`——不要追加
   版本段（旧服务端要求精确匹配；新版服务端虽兼容 `hello|proxyv1|<版本>` 作为
   前向扩展，但 v3 能力声明不走 hello）。服务端回
   `ready|<forward_id>|<listen_port>[|<节点密文格式版本>]`；第 4 段是服务端支持的
   密文格式版本（`3` = v3）。beacon 收到 ≥3 的声明后 MUST 回发
   `cipher|<自身支持的最高版本>` 帧；两端都声明 v3 后该连接才使用 v3 格式，
   否则回落旧格式。能力声明走 `access_key` 鉴权的控制隧道，链路攻击者无法伪造。
2. 外部客户端接入转发端口时，节点发 open 控制帧（段数随模式与上述协商结果变化）：
   - `mode=port`：`open|<stream_token>|<stream_key>`，协商为 v3 时第 4 段为密文格式版本；
   - `mode=socks5`：`open|<stream_token>|<stream_key>|<动态目标>`，协商为 v3 时
     第 5 段为密文格式版本；beacon **先按第 4 段动态目标拨号**（缺失/为空回落 0xB5
     第 3 段固定目标，兼容固定目标转发），再开数据 WebSocket。
   段数必须严格按 `0xB5` 第 5 段 `mode` 解释：固定模式的多余段不是目标；未协商
   v3 的固定转发只收到三段，不能按带目标段解析。
3. 数据帧按流加密：`stream_key`（32 位 hex，节点按 stream 铸发、单流单钥）；
   v3 用 AAD `vb3|<方向>|<stream_token>`，双方声明 v3 后 MUST 拒收更弱格式；
   未声明时回落 AES-128-CBC（v1/v2 形态）。
4. 半关闭传播：任一方向 EOF 发 `vbfwd1:fin` 文本帧。
5. 生命周期：控制断开保持监听并 **5 秒重试同一 key**；`4001/4002/4003` 或握手
   `401` **永久退出**（转发已被撤销 / key 已换）。
6. `transport=lateral`（需 `proxy_relay_v1`）：beacon 自身 MUST 是内网叶子后门
   （编译期已写入横向链路配置），控制 WS 与每条数据 WS 都经横向链路
   `link.OpenStream(PurposeConnect, 代理节点host:port)` 的字节流承载（gorilla
   `Dialer.NetDial` 返回该 stream，每条 WS 一条独立 stream）；`wss` 地址直接回报
   不支持。流打开失败按 5 秒重试，永久错误退出。直连后门（无横向链路配置）收到
   lateral 任务 MUST 回报「不支持该功能：当前后门未配置横向链路」并继续运行；
   目标地址还须命中监听器 `lateral.relay.allow` 白名单，否则由监听器拒绝代拨。
7. 0xB5 是长驻任务：受理即回执一条结果，后续成败经监听器的任务通道补充。

---

## 9. 横向移动

横向链路（`xt-lateral/v1`）的完整规范见 [`lateral-movement.md`](lateral-movement.md)
——帧、握手、stream、SMB/TCP 传输、父级 / 叶子能力（`lateral_parent_v1` /
`lateral_leaf_v1`）都在那里，本节只列 beacon 侧义务：

- **0xB6 父级是笨管道**：中继通道（`ws` 形式的监听器中继 WebSocket，或
  `stream` 形式在自身上行链路 `OPEN(relay, link_id)` 得到的字节流）与叶子传输
  之间双向 copy 字节，MUST NOT 解析 xt-lateral 帧、MUST NOT 持有 `link_key`；
  同 link_id 只跑一条中继，0xB7 停止。`stream` 形式没有中继 ws 与 relay_key，
  内容第 3 段为占位 `-`。
- **0xB8 父级侧执行**：凭据段（`pw:` / `token:`）与 PULL 凭据只在线程存活期内
  使用，结果 MUST NOT 回显口令 / 凭据 / 路由 / 摘要；cleanup 语义（full /
  service / none）见 `lateral-movement.md` 第 14 章（投递自动化）。
- **叶子后门**由你的监听器编译产出（内嵌链路密钥），beacon 侧实现「把原控制面
  协议跑在链路 stream 上」即可——`sdk/lateral` 的 `Link.OpenStream` 返回
  `net.Conn`，可直接交给任意 HTTP 客户端。

---

## 10. 运行时护栏（MUST 级）

| 护栏 | 契约 |
|---|---|
| 有界待发队列 | 结果待发队列上限 64；溢出丢最老一条，并为**该条**补发丢失回执（`beaconsdk.LostResultNotice`，带原令牌）——任务记录要么有结果要么有失败标记，MUST NOT 永远空着；回执队列自身上限 64 |
| panic 兜底 | 任务体在带 recover 的执行单元里运行；崩溃只回执「任务执行异常」失败结果，MUST NOT 退出进程（进程退出＝会话丢失，主机要等 TTL 过期才重新上线） |
| 凭据不回显 | 一次性凭据、会话密钥、转发 key、路由、sha256 MUST NOT 出现在结果正文、日志或错误信息里；失败回报只描述原因 |
| 自保护 PID | 0xAA 拒绝：后门自身 PID、Windows 0/4、Linux 1；master 侧另有快照比对，beacon 侧 MUST 再拦一道 |
| 心跳语义 | 任务经心跳领取（一次一条）；0x002 调大 sleep 后结果携带新值，否则监听器按旧窗口误判离线 |
| 插件生命周期 | 插件执行不设固定时限；声明 `plugin_ctl_v1` 的 beacon MUST 维护运行中插件登记表并响应 0xAB（§3.5）。死循环插件不再自动回收，由操作员经 kill 治理——登记表是操作员唯一的观测与控制手段 |
| 退出条件 | 只有 0x001（或你自定的 kill date）允许正常退出 |

---

## 11. Go 契约层参考（`sdk/beaconsdk`）

零第三方依赖（纯标准库），导入路径 `xuantong/sdk/beaconsdk`。

| 模块 | 导出 |
|---|---|
| 任务契约 | `TaskType` 常量（`TaskExit`…`TaskTokenOps`、`TaskPluginControl`）、`Task`、`UnsupportedNotice`、`ParseDeliver` / `ParseExfil` / `ParsePluginLoad` / `ParsePayloadFetch`（+`PIDInt`）/ `ParseTerminal` / `ParseForward`（+`ForwardModePort` / `ForwardModeSOCKS5` / `ForwardTransportDirect` / `ForwardTransportLateral`）/ `ParseForwardOpen`（+`ForwardOpen`）/ `ParseRelay`（+`RelayFormWS` / `RelayFormStream`）/ `ParseRelayClose` / `ParseLateralExec` / `ParseTokenAction`（+子动作常量）/ `ParsePluginControl`（+`PluginControlList` / `PluginControlKill`）/ `ParseExecFile` / `ParseCompress` / `ParseRename` / `ParseSleepSeconds` / `ParsePID` |
| caps | `Cap*` 常量全集、`Caps(...string) (string, error)`（去重 + 拒未知）、`HasCaps(caps, cap)` |
| 结果 | `Result`（含 `Sleep`）、`LostResultNotice`、`MaxPendingResults` / `MaxLostResults` |
| 主机与进程 | `HostInfo`、`ProcListV2` / `ProcEntry`、`ProcSnapshotVersion` / `ProcMaxEntries` / `ProcMaxBytes` |
| 文件面 | `FSClient`（`NewFSClient(addr, route)` → `Handshake(cred, op)` → `TotalSize` / `PullObject` / `PullVerifiedHex` / `PushObject` / `Close`）；帧层 `FSFrame` / `EncodeFrame` / `DecodeFrame` / `NewHelloFrame` / `FSKey` / `FSAAD` / 常量（`FSHTTPChunkSize` / `FSWSChunkSize` / `SessionHeader`…） |
| 密文原语 | `SealV3Raw` / `OpenV3Raw` / `AESEncryptV3` / `AESDecryptV3` / `CipherAAD` / `CipherCapabilityFrame` / `ParseCipherCapabilityFrame` / `CipherSubjectFromKey`…（与 `pkg/crypto` 逐字节一致的副本，parity 由平台测试守护） |

**边界**：终端 / 代理 / 横向客户端、任务执行体、调度循环、WS 传输的文件面客户端
不在包内——按 §7/§8/§9/§5 的线格式自行实现。

---

## 12. 与监听器的对接义务（成对开发）

你的监听器（`sdk/listenerworker.Service` 实现）必须为 beacon 侧做到：

1. **任务送达**：`SendCommand` 入队的任务按主机 FIFO 送达（一次一条）；内容
   MUST 不透明中转（不解析、不截断、不改写——尤其 0xA8 的参数段）。
2. **令牌生成与回写**：下发时生成唯一令牌（内置实现用纳秒时间戳）放进 `time`
   字段；结果按 `(host_id, token)` 精确回写任务行。
3. **HostInfoMsg 透传**：beacon 上报的主机信息（含 `caps`）经 `ListHosts` /
   `GetHostInfo` 原样透传 master——caps 被监听器改写等于破坏 master 的门控。
4. **带外通道**：进程回报（0xA2）与目录回报（0xA4）是独立于任务结果的上报路径，
   监听器要提供对应通道并写入主机缓存（`GetHostInfo` / `GetFileDir` 消费）。
5. **凭据脱敏**：任务日志与 `GetTaskResults` 的摘要 MUST NOT 含凭据段
   （参考 `spec/listener-plugin-loading.md` 的 0xA8 口径，推广到全部带凭据任务）。

最小参考实现：`sdk/examples/listener-tcp`（TCP 行协议接入循环）与
`sdk/examples/beacon-tcp`（成对 beacon）。

---

### 主机指令与任务映射（监听器侧）

实现 `HostCommandProvider` 的监听器应把固定指令映射到后门认识的任务码：标准
beacon 监听器用 `shell` → `0xA1`（命令串）、`execute` → `0xB2`（`路径|参数`）；
内置 `http/v1` 实现另有 `plugin list` → `0xAB`（内容 `list`）与
`plugin kill <id>` → `0xAB`（内容 `kill|<id>`）。扩展指令可映射到任意既有任务
类型，或返回纯本地文本。`help` 由监听器侧 SDK
渲染，不进入后门任务。自定义指令若需要回显/结果，仍复用 `SendCommand` 的
任务日志与 `(host_id, token)` 回写语义。

---

## 13. 开发路径与示例

推荐顺序（每步都可独立验证）：

1. **跑通控制面**：实现你的协议的上线 / 心跳 / 取任务 / 回结果，caps 上报最小集；
   未知任务类型先统一回「不支持该功能」。
2. **命令与文件**：0xA1 命令执行；0xA5/0xA6 经 `FSClient` 对接真实 fileworker
   （起一个 fileworker、操作员在文件页上传对象、经 master 下发投递）。
3. **进程与终端**：0xA2 v2 快照；0xB3 直连 pty_worker（先实现 v3 能力声明帧）。
4. **转发与横向**：0xB5 控制隧道；`lateral_parent_v1` 字节泵（可直接用 `sdk/lateral`）。
5. **Windows 专项**：0xB4/0xA3/0xB9 按平台编译标签接入。

**示例走读**（`sdk/examples/beacon-tcp`，与 `examples/listener-tcp` 成对）：

- `main.go`：行分隔 JSON 的 TCP 协议（hello → 周期 poll → result）——**示例私有
  协议，不是平台契约**；换成你的传输只需替换 `runLoop` 的帧收发。
- caps 只声明 `file_cred_v1,file_proto_v2`（示例只实现 0xA5/0xA6；0xA1 不需要
  caps）——**如实声明**的正面示范：未声明的 `proc_inject_v1` 等能力，master
  直接拒绝下发，不会产生永久 pending；
- 0xA1 用 `os/exec`；0xA5/0xA6 用 `beaconsdk.FSClient`；0x002 结果带新 sleep；
- 全部任务体包 `runGuarded`（recover + 令牌回执）；未知类型统一降级回报。

**自检清单**（发布前过一遍）：

- [ ] caps 逐项实测过（声明的每个 cap 都有对应实现；每个实现都进了 caps）
- [ ] 结果一律带令牌；队列溢出补丢失回执；任务体 recover 兜底
- [ ] 凭据 / 会话密钥 / 路由 / sha256 不出现在任何回显与日志
- [ ] 未实现的任务类型回报「不支持该功能」且进程存活
- [ ] beacon_id 跨重启稳定；sleep/jitter 如实上报
- [ ] 0x002 后结果携带新 sleep；自保护 PID 拦截生效

---

## 14. 与其它文档的关系

| 文档 | 关系 |
|---|---|
| `openspec/specs/beacon-protocol/`、`sdk/proto/`、`docs/rpc-spec.md` §6/§7 | **事实来源**。本文是 beacon 作者视角的收敛转述；冲突时以事实来源为准并提变更修正本文 |
| [`rpc-contract.md`](rpc-contract.md) 与 `rpc/` | 监听器侧的 RPC 契约（你的成对监听器要实现的九个方法在那里） |
| [`data-plane-cipher.md`](data-plane-cipher.md) | 密文格式与能力声明的完整规范（§6 引用） |
| [`lateral-movement.md`](lateral-movement.md) | 横向链路完整规范（§9 引用） |
| [`listener-plugin-loading.md`](listener-plugin-loading.md) | 0xA8 的监听器侧中转义务（§12 引用） |
| [`plugin-development.md`](plugin-development.md) | 插件作者规范——若你还要为平台写 BOF/ELF 插件 |
| `sdk/listenerworker` / `sdk/lateral` / `sdk/beaconsdk` | 成对开发的三个 Go 包 |

修改任务内容格式、caps 门控或文件面帧协议的提案 MUST 同步本文与
`sdk/beaconsdk` 的常量 / 解析函数，并记入 `sdk/CHANGELOG.md`。
