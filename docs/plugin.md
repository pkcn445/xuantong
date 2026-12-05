# 插件规范（平台侧）

本文说明玄同平台侧如何**加工、登记与加载**插件包。

插件的**开发**侧（包结构、`config.json` 字段、参数类型与打包、编译方式、
Beacon API）见 SDK 的插件开发规范 [`../sdk/spec/plugin-development.md`](../sdk/spec/plugin-development.md)；
平台与作者共用同一份实现（`xuantong/sdk/pluginsdk`），因此两边对格式的理解不会漂移。

## 1. 插件包与登记

插件包是一个 zip，**只允许一个顶层目录**（服务端解包时剥离首个条目名）。
条目分隔符可用 `/` 或 `\`（Windows 资源管理器与 PowerShell `Compress-Archive`
生成的包同样可以直接加工，服务端会把 `\` 归一化为 `/` 再剥离顶层目录）。
顶层目录内必须包含 `config.json` 与插件载荷：

```
whoami.zip
└── whoami/
    ├── config.json
    └── main.o          # 也接受 main.obj / main，或由 config.json 的 binary 指定
```

对象查找顺序：`binary`（若声明）→ `main.o` → `main.obj` → `main`。
`main.exe` 仅在文件头为合法 COFF 时才会被当作 BOF 接受；普通插件仍使用 `main` /
`main.exe`。

管理员在「文件管理 → 插件」上传 zip 到 temp 分区并触发加工；文件节点校验通过后
把对象存入 `plugin` 分区并登记 manifest，temp zip 删除。登记时会把
`config.json` 声明的 `arch` 与 `category` 存进插件记录，并经插件元数据列举的
`extra` 回传（`extra` 格式为
`pluginname|filetype|executor|version|author|descript|arch|category`，
前 6 段顺序不变，第 7 段是可选声明架构，第 8 段是插件分类）。

**插件分类**是插件开发标准的一部分，固定为六个互斥主分类：权限提升
（`privilege_escalation`）、横向移动（`lateral_movement`）、凭据获取
（`credential_access`）、权限维持（`persistence`）、代理（`proxy`）、其他
（`other`）。作者在 `config.json` 里声明；控制台按分类展示与筛选，加载插件弹窗
按「分类栏 + 清单」选取。分类只用于归档、展示与检索，不进入 0xA8，不改变后门行为。

**平台的接受口径是宽松的**：未知 `filetype` 仍按普通插件受理，`pluginname` 仍可不填，
缺分类或未知分类的存量插件包仍被受理并归入 `other`；严格校验只发生在插件作者
出包前（SDK 的 `pluginbuild` 要求显式声明分类）。分类目录由插件 SDK 提供唯一实现，
master 只经 `POST /api/v1/c2/plugin/categories` 透传给控制台。

## 2. 加载编排（master 侧）

编排口径与注入链路一致：操作员显式选择文件管理节点 → master 先完成全部前置校验
（节点、插件元数据、主机、参数）→ 确认插件对象存在 → 铸发绑定该对象的单次 PULL 凭据
→ 下发 0xA8。

浏览器提交给 master 的请求体：

```json
{"hostid":"<主机标识>","pluginid":"<插件元数据 id>","fileworker":"<文件管理节点名>",
 "params":{"target":"cmd.exe","pid":1234,"payload":"9090c3"}}
```

`fileworker` 是本次插件对象的取件来源，必填。master 按固定顺序完成编排：

1. 校验所选节点已添加、类别为 file、`features` 含 `cred_handshake_v1`、上报了数据面地址；
2. 校验插件元数据存在且属于该节点；
3. 校验主机在线、平台匹配（BOF 仅 Windows amd64、ELF 仅 Linux）、`caps` 含 `file_cred_v1`；
4. 解析 manifest 并按 CS `bof_pack` 打包参数；
5. 对 `plugin` 分区 `StatObject` 确认插件对象存在且非空；
6. 铸发绑定该对象的单次 PULL 凭据，下发五段内容。

任一步不通过都会直接返回可读错误，**不会铸发凭据、不会下发任务**。插件对象保持
登记时的 UUID key，不复制到中转分区；本次请求的「现场生成」部分是入口与参数包，
插件字节仍由后门凭数据面凭据直连文件节点拉取，不经 master。

0xA8 任务内容格式（Beacons 按此解析）：

```
<文件节点数据面地址>|<临时拉取凭据>|<文件类型>|<执行方式>|<参数>
```

- 第 2 段是文件节点铸造的单次 PULL 凭据（不是 plugin 对象 key）：后门以它完成
  数据面握手，文件节点按凭据绑定的对象返回插件二进制。
- `filetype=bof` 时第 4 段是入口符号（默认 `go`）、第 5 段是
  `base64(bof_pack 字节)`。
- `filetype=pe`（bof-pe）时第 4 段是入口导出名（默认 `go`）、第 5 段同样是
  `base64(bof_pack 字节)`——与 BOF 完全同构，只是载荷是整 PE 映像
  （见 §3.2 PE / bof-pe）。
- 其余 filetype 的第 5 段仍是操作员填写的参数字符串。

### 插件声明的架构

master 下发前把插件声明的架构与目标主机架构比对，不一致时在铸凭据前拒绝。
取值归一化到主机上报的架构口径（`x64`/`x86_64`/`amd64` 视为同一架构，
`aarch64`/`arm64` 视为同一架构）。BOF 插件的架构固定为 `x64`，master 对 BOF 的
门禁是「Windows 且 amd64」，不依赖这段声明；插件未声明架构时 master 跳过该前置
校验，由后端按插件真实字节兜底。

## 3. 执行语义

### 3.1 BOF（Windows x64）

BOF 是 COFF 目标文件（`.o` / `.obj`），由后门在进程内解析、重定位并调用入口，
不落地执行文件。**BOF 不设固定执行上限**：运行到自然结束，或被操作员经 0xAB
`kill|<编号>` 终止（见 §3.4）。终止时加载器**尽力强制终止**入口线程（持有真实
线程句柄执行 `TerminateThread`）并回报「已强制终止执行线程」；终止失败时回落
放弃等待。被终止线程持有的系统锁（loader lock、堆锁）不会被释放，极端场景下
后门可能不稳定、需重启后门——回报文案如实说明。无论哪种收场，该 BOF 后续输出都被
丢弃、会话占用被释放，该主机后续的 BOF 任务仍可下发；原任务结果回带终止前已收集
的输出。镜像内存保持不回收。

入口返回后**无限期**收集已注册回调的异步输出，直到回调全部注销或该插件被 0xAB
终止（异步阶段只能断回传——BOF 自建的异步线程没有句柄可终止，可能继续运行至后门
退出，这是已知限制）。

入口签名固定为 `void go(char *args, int len)`（`entry` 可改名），导入符号的解析面
（CS 约定的 `DLL$Symbol` 限定写法、32 个系统 DLL 顺序、CRT 别名、加载器内置符号）
见 SDK 规范
[`../sdk/spec/plugin-development.md`](../sdk/spec/plugin-development.md) 第 7 章。
作者侧可在出包前用 `go run ./cmd/bofcheck -src <插件目录>`（目录内含
`config.json` 与已编译的 `main.o`）预检入口、Beacon API 导入与回调类型；它只做
静态检查，不替代一次真实加载。

BOF 是操作员上传的原生代码，加载器**不做沙箱隔离**，越界访问或坏指针会直接导致
后门进程崩溃。

### 3.2 PE / bof-pe（Windows x64）

`filetype=pe` 是**整 PE 映像**（EXE 或 DLL）的进程内内存加载形态，对齐 CS 4.9+
的 BOF PE：载荷必须是 x64 PE32+ 映像（≤32 MiB）并**导出入口函数**
`void go(char *args, int len)`（`entry` 可改名）；参数与 BOF 共用 bof_pack 打包
和 `BeaconData*` 解析。加载流程：映射节 → **Beacon API 注入** → 导入表解析 →
基址重定位 → 收紧节权限 → 独立线程调用入口。

Beacon API 注入有两条路径，覆盖 CS beacon_compatibility 的两种产物形态：

- **导出占位覆写**：PE 导出 `BeaconPrintf` 等占位函数时（静态编入
  beacon_compatibility 的形态），加载器把占位函数体改写为跳转自己实现的蹦床
  ——内部调用与外部取址都被重定向；
- **影子导入**：PE 的导入表引用 `beacon_compatibility.dll` 时（按 .lib 链接的
  形态），这些导入直接解析到加载器实现，不加载任何真实 DLL。

不导出 Beacon 名字、只使用系统 API 的 PE 照常加载运行。`DllMain` **不会被调用**
（不是 LoadLibrary）——初始化逻辑必须放进入口函数。TLS 回调、CFG 与 .NET 映像
不支持（TLS 目录被跳过）。执行治理与 BOF 完全一致：同一会话位互斥（互斥提示
同为「另一个 BOF 正在执行」）、**不限时运行**（由 0xAB kill 治理，终止语义同 BOF：
入口阶段尽力 `TerminateThread`、异步阶段只能断回传）、512 KiB 输出上限；映像内存
与 BOF 镜像一样不回收。

平台门控 **fail-closed**：master 只向 `caps` 含 `bof_pe_v1` 的在线 Windows amd64
主机下发 pe 插件；旧后门在 master 侧即被拒绝并提示重新编译部署载荷。

### 3.3 ELF（Linux）

具备 `linux_memfd_v1` 能力的 Linux 后门会把插件对象读入内存，用 `memfd_create`
创建匿名文件承载，再以 `/proc/self/fd/3` 为可执行路径在子进程中执行——**插件不在
目标机文件系统留下任何文件**。

- 插件在**独立子进程**中运行，崩溃或非零退出不会影响后门心跳。
- 后门捕获插件的标准输出；子进程非零退出时附加标准错误。不支持交互式 stdin。
- 参数由操作员在下发时以字符串填写，作为单个 `argv` 传给插件；`sh`/`bash` 执行
  方式由解释器解析该字符串，其余执行方式原样传入。
- **不设固定执行上限**：插件运行到自然结束，或被操作员经 0xAB `kill|<编号>` 终止；
  kill 向插件**进程组**发 SIGKILL（`sh`/`bash` 方式下插件是孙进程，只终止直接
  子进程收不干净），原任务结果回带「已被操作员强制终止」与已收集输出。多个插件
  可并发运行（Linux 无单会话位），各自独立登记与终止。
- **输出上限 512 KiB**：标准输出与标准错误各自封顶，超出部分被丢弃（不打断子进程），
  结果末尾追加「[输出超过 512 KiB 上限，已截断]」。上限与 BOF 加载器的输出上限同值。
- **架构必须匹配**：后门执行前解析插件 ELF 头的机器架构并与自身架构比对，不一致时
  回报「插件架构校验失败：插件架构(amd64)与目标主机(arm64)不符」，不建 memfd、
  不起子进程。判定依据是插件的真实字节，不依赖插件包内声明的架构。

### 3.3 普通插件（历史 exe）

Windows 后门对非 BOF 插件走落盘执行，落地点已加固：

- 落在后端进程自己的临时目录（`os.TempDir()`），不再用公共可写的 `C:\Windows\Temp`；
- 文件名由 `crypto/rand` 生成 16 位十六进制串，不可预测；
- 建文件用独占方式（`O_EXCL`）与收紧的权限，避免被预置文件抢位；
- 无论下载成功还是失败都清理落地文件；
- 输出受 512 KiB 上限约束（stdout/stderr 分别封顶，超限追加截断提示）；
- 运行不限时并纳入运行中插件登记，0xAB `kill` 经进程句柄终止子进程。

控制台的「加载插件」入口对 Windows 主机只列 BOF 插件；exe 插件仍可经 REST / MCP
接口下发，执行语义与登记/终止治理同上。

### 3.4 插件治理（0xAB）

插件不限时运行后，操作员需要观测与终止手段——由任务类型 **0xAB**（caps
`plugin_ctl_v1`）承担。后门维护**运行中插件登记表**：每次 0xA8 插件任务开始执行时
登记一条（单调递增编号、进程重启归零），结束时注销；条目含编号、文件类型、入口
符号或执行方式、启动时间、执行阶段与已收输出字节数。

- 内容：`list` / `kill|<十进制编号>`（子动作风格与 0xB9 一致，内容无凭据）。
- `list` 结果：`{"running":[{"id","kind","entry","started_at","phase","output_bytes","pid"?}]}`
  JSON；Windows 条目至多一条（BOF/PE 单会话位），Linux 可多条。
- `kill` 结果：人读文案；被终止插件的原 0xA8 任务结果回带已收集输出与「已被操作员
  强制终止」；正常结束的 0xA8 结果附「（插件编号 #N）」。
- 平台差异：Windows 入口阶段尽力 `TerminateThread`、异步阶段只能断回传；Linux 按
  进程组 `SIGKILL`。刚结束的编号 kill 回报「无此插件或已结束」（幂等）。
- 操作面（全链路）：
  - 控制台 `POST /c2/plugin/list`（`host:view`）与 `POST /c2/plugin/kill`
    （`host:danger`，审计 `plugin_kill`）；受理即回 `task_id`，结果经任务日志读取
    （与进程浏览器同一模式）；主机详情「运行中插件」弹窗。
  - 主机指令 `plugin list` / `plugin kill <id>`（`HostExec` 翻译成 0xAB）。
  - MCP `host.plugin.list`（safe）与 `host.plugin.kill`（dangerous，进审批队列）。
- 门控：master 只向 `caps` 含 `plugin_ctl_v1` 的在线主机下发 0xAB（fail-closed，
  旧后门提示重新生成）；未声明该能力的后门收到 0xAB 回报「不支持该功能」。

## 4. 输出与回显

- `CALLBACK_OUTPUT_UTF8` 按 UTF-8；`CALLBACK_OUTPUT/OEM/ERROR` 先尝试 UTF-8，再尝试
  GBK，仍失败则十六进制；错误输出带 `[!]` 前缀。
- 单次任务输出上限 512 KiB，超限截断并追加提示。
- 任务结果仍走 0xA8 的单条字符串与纳秒 token 精确回写；主机详情对 BOF 任务按命令类
  完整多行展示，任务摘要只显示 key、bof/entry 与参数字节数。

## 5. 兼容与降级

| 场景 | 行为 |
|---|---|
| 旧后门（不支持 BOF） | 按普通插件落盘执行失败，回报错误并继续心跳 |
| Linux 后门 | 下载前明确回报「当前平台不支持 BOF 插件（仅支持 Windows x64）」 |
| 旧 fileworker（无 manifest） | master 明确拒绝 BOF 下发并提示升级 fileworker |
| 请求未带文件管理节点 | master 返回「请先选择文件管理节点」，不铸凭据、不下发 |
| 所选节点未自述 `cred_handshake_v1` | master 返回「不支持凭据握手，请升级节点并探活」，不下发 |
| 插件元数据在、对象已被清理 | master 返回「插件对象不存在或已删除，请重新上传并加工插件」，不下发 |
| 386/ARM64 主机 | master 前置拒绝；beacon 再做一次架构校验 |
| PE 插件下发到无 `bof_pe_v1` 的后门 | master 铸凭据前拒绝并提示重新编译部署载荷，不下发 |
| PE 载荷不合规（非 x64 PE32+ / 超 32 MiB / 导出表无入口） | 文件节点加工时即拒绝登记 |
| 0xAB 下发到无 `plugin_ctl_v1` 的后门 | master 拒绝并提示重新生成后门；旧后门直接收到 0xAB 时回报「不支持该功能」 |
| 操作员 kill 运行中插件 | Windows 入口阶段尽力强制终止入口线程（失败回落放弃等待）、异步阶段断开回传并释放会话位；Linux 终止插件进程组；被杀插件的原 0xA8 任务回带已收集输出 |
| 插件不限时占住会话位（Windows BOF/PE） | 运行中插件面板可见（`phase` 为入口/异步），由操作员 kill 释放；死循环插件不再自动回收 |
| `vm.memfd_noexec`（内核 6.3+） | Linux 插件执行失败并回报包含该策略提示的错误，**不回落落盘执行** |
| 非 BOF 插件 | 路径、临时文件与 executor 行为完全不变；落地路径改为后端临时目录 + 随机名，失败也清理 |
| 插件声明架构与主机不符 | master 铸凭据前拒绝，说明插件架构与目标主机架构 |
| 插件包未声明 `category` / 未知分类 | 平台按 `other` 登记，不拒绝；作者侧 `pluginbuild` 拒绝出包 |
| 旧文件节点（`extra` 7 段） | master 把分类按 `other` 展示，不报错 |
| 旧 master + 新文件节点（`extra` 8 段） | 旧 master 按前 6/7 段取用，忽略新增的分类段 |

## 6. 已知痕迹

- Linux 插件依赖 `/proc` 已挂载（`/proc/self/fd/3`）。部分加固环境隐藏 `/proc` 时
  同样会失败。
- 目标机可在 `/proc/<pid>/fd/3` 看到指向 `/memfd:cache.bin (deleted)` 的描述符，
  进程命令行会显示 `/proc/self/fd/3`。这是 memfd 方案的固有痕迹，加载器不做进一步伪装。
- 不提供插件签名或沙箱：插件是操作员上传的原生代码，信任边界与文件节点对象存储一致。
