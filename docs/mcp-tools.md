# MCP 工具目录与路由映射

本文列出 master 控制台受保护路由与 MCP 工具的对应关系、风险档与侧重要求。工具目录的
事实来源是 `internal/master/api/mcp_tools_*.go` 的注册代码；`tools/list` 还会按 key 绑定账号
的实时权限与台账里的节点能力清单做二次过滤。

## 概览

- 控制台 `internal/master/console.go` 共注册 **127** 条 `permPost` 受保护路由（另有
  `/login` 无需鉴权、`/user/{info,logout,modpwd}` 只要求登录）。
- 路由与工具**不是一一对应**：数条控制台路由**刻意不注册 MCP 工具**，本文各表不列它们——
  `/c2/host/tree`（只读会话树视图，AI 侧走 `host.list` / `host.topology`）、
  `/c2/plugin/categories`（只读分类目录，AI 侧按 `plugin.list` 的 `category` 过滤）、
  `/c2/nc/credential`、`/c2/proxy/clientkey`。
  另有 `/c2/fakeproc` 是 `/c2/clone` 的旧名别名，与 `host.clone` 同一条工具。
- MCP 目录共 **129** 个工具，分为节点管理、主机管理、文件管理、插件管理、后门生成器、
  代理管理、执行日志、用户管理、角色管理、MCP 服务、仪表盘等分组。工具总数按**注册 id
  去重**统计（`internal/master/api/mcp_tools_*.go` + `internal/master/mcp/server.go` 构造期
  注册的两个 `mcp.approval.*`）；本文各表按**表格行数**计，同一 id 出现在多行（如
  `file.meta.delete` 对应三个路由）只算一个工具。
- 节点依赖工具（`RequiredKinds`）只有在台账中存在所需类型的节点、且该节点的**有效能力
  清单**声明了同一操作 id 时才会出现在 `tools/list`。五类节点的内置清单
  （`sdk/workersdk/capability.go`）已覆盖本文列出的全部节点级操作；旧 worker 无需升级。
- 跨类型工具（`host.terminal.open`、`host.terminal.relay.open`、`plugin.load`、
  `proxy.forward.create`）必须在涉及的每一类节点清单里都有同名声明，否则整组隐藏。

## 风险档与审批

| 风险档 | 含义 | 行为 |
|---|---|---|
| `safe` | 只读 | 直接执行，审计只记操作名 |
| `normal` | 常规变更 | 直接执行，审计记录业务参数（已脱敏） |
| `dangerous` | 不可逆/破坏性 | 不直接执行：落 `pending` 审批记录，返回 `approval_id`，操作员在控制台批准后执行一次 |

`dangerous` 只用于删除、清空、终止、移除与服务关闭；创建用户/key、重置口令、创建转发、
加载插件等追加型操作是 `normal`，避免把一次性凭证持久化进审批结果。

MCP 面**不能批准**自己的危险操作：`mcp.approval.decide` 只接受 `reject`，且只能撤回本 key
发起的记录；批准必须由操作员在控制台 `#/mcp` 完成。

### 按次判定（RiskCheck）

工具级风险档是静态的；命令类工具另挂**按次判定**（`mcp.Op.RiskCheck`）：参数校验通过后、
执行前逐次判定，命中即走同一条拦截路径（落 `pending` 审批记录、返回 `approval_id`、
计一次拦截），未命中直接执行。

| 工具 | 判定内容 |
|---|---|
| `host.cmd` | 待下发命令命中危险命令模式时拦截 |
| `host.command` | 首词为 `shell` / `execute` 时，余下载荷命中危险命令模式则拦截；自定义指令不套 shell 正则 |
| `host.terminal.relay.exec` | 中转里待执行的命令命中危险命令模式时拦截 |
| `nc.relay.exec` | 同上 |
| `worker.console.exec` | 待执行的控制台命令命中危险命令模式时拦截（命令语义由节点开发者定义，按命令行文本判定） |

危险命令模式 = **内置清单**（`internal/master/api/execrisk.go`，Linux 与 Windows 双侧不可逆
模式：rm/rmdir/unlink/mkfs/dd/shutdown/reboot/init 0|6/kill 族/userdel/del/erase/rd /s/
format/diskpart/taskkill/net user delete 等，按 shell 分隔符逐段判定并剥离 sudo/env 等包装）
+ **控制台追加清单**（`#/mcp` 的「危险命令模式」页签，以清单形式逐条增删，要 `mcp:danger`；
非法正则、条数超限、单条过长都会被拒绝保存）。追加清单只扩大拦截范围，不能关闭内置清单。

追加清单的**正文**只有 `mcp:danger` 能读（`/mcp/danger/list`），`/mcp/status` 只回条数；
内置清单是代码常量，`mcp:view` 即可读（`/mcp/danger/builtin`）。按条增删由服务端在事务里
读出既有清单再变更并写回，两个操作员并发改动不会后写覆盖先写；整表覆盖（`/mcp/danger/save`）
是批量编辑与损坏清单的修复通道。清空清单（既有清单非空 + 提交空数组）需显式确认标志。

判定失败（追加清单读不出来、正则非法）一律 **fail-closed**：拒绝该次调用并报错，不创建
审批记录。**批准后不再重新判定**——审批人看到并批准的就是那一条命令。

### 前置门控（Precheck）

`mcp.Op.Precheck` 在参数校验通过后、判定风险档之前跑一次：门控不过就**拒绝调用且不创建
审批记录**。它解决的是「条件不满足的调用不该占住审批队列」——条件不满足时批准后也只会失败。

`mcp.Op.Precheck` 是通用门控钩子，当前没有工具注册它：原先唯一的注册方是塑形配置下发
（按节点 `features` 声明 fail-closed），该能力已随塑形配置回归监听器本地配置而下线。

### 审批记录的完整参数

`mcp_approval` 同时保存两份参数：`args_json` 是脱敏摘要（凭证掩码、512 字符截断，供列表与
审计展示），`args_exec_json` 是完整业务参数（凭证类仍掩码，业务参数不截断），**批准后按
`args_exec_json` 忠实重放**——长命令不会被截断后执行（旧记录没有该列时回落 `args_json`）。
控制台 `#/mcp` 的审批详情抽屉同时展示「参数摘要」与「完整参数」两段。

## 凭证与敏感字段

- 初始口令（`user.add` / `user.password.reset`）、MCP key 明文（`mcp.key.add`）、终端凭证
  （`nc.host.session` / `host.terminal.open`）、文件直传凭证（`file.object.grant`）、
  临时上传凭证本体（`file.curlkey.create`）只出现在当次工具响应；执行日志、系统日志、
  审批参数摘要与调用统计都不记录。
- `worker.add` 的接入密钥以 `access_key` 参数名传入，审计与审批摘要按参数名掩码。
- `user.list` 会剔除控制台响应里的 `password` 字段，AI 拿不到口令密文。
- `plugin.load` 的 BOF 参数正文不写审计，只记录主机标识、插件 id 与所选文件节点；`file_node` 为必填参数（插件对象取件来源），缺参返回可读错误且不执行任何动作。
- `plugin.list` 的每条记录带 `category` / `category_label`；可选参数 `category` 接受规范 ID
  （如 `credential_access`）或中文别名（如 `凭据获取`），非法值返回可读错误，不返回未过滤列表。
- `file.curlkey.*` 的参数只有 `file_node` / `ttl_seconds` / `key_id`（标识，非秘密），
  审计与审批摘要里不出现凭证本体；`file.curlkey.list` 只回元数据。
- **AI 终端中转**（`host.terminal.relay.*` / `nc.relay.*`）的凭证只存在 master 进程内存：
  工具结果只回 `relay_id`，不回终端 ws 地址与操作员 token；`relay_id` 只能由发起该中转的
  那把 key 使用，别的 key 取不到。

## 路由映射

### 平台与节点（13）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/sysinfo` | `dashboard:view` | `platform.sysinfo` | safe | /proc 资源采样（CPU/内存/磁盘/负载/运行时长） |
| `/c2/dashboard/overview` | `dashboard:view` | `platform.dashboard` | safe | 节点/主机/任务/产物统计与 7 日趋势 |
| `/c2/worker/list` | `worker:view` | `platform.worker.list` | safe | 可选 `kind` 过滤 |
| `/c2/worker/add` | `worker:danger` | `worker.add` | normal | 按 IP/端口/接入密钥现场探活后入台账 |
| `/c2/worker/probe` | `worker:view` | `worker.probe` | safe | 按需探活并写回台账 |
| `/c2/worker/remove` | `worker:danger` | `worker.remove` | dangerous | 只删台账，不通知对端 |
| `/c2/worker/console` | `worker:danger` | `worker.console.exec` | normal* | 监听器节点控制台命令；*按次危险判定（同 `host.cmd` 的内置 + 追加模式），命中走审批；先跑 `help` 发现命令集 |
| `/c2/getendpoints` | `worker:view` | `platform.worker.list(kind=listener)` | safe | 旧路径兼容映射，不另注册重复工具 |
| `/c2/getresources` | `worker:view` | `platform.worker.list(kind=file)` | safe | 同上 |
| `/c2/getserverip` | `worker:view` | `worker.server.get` | safe | 监听器回连地址/端口/路由 |
| `/c2/modserverip` | `worker:op` | `worker.server.set` | normal | 修改回连地址（只影响之后编译的载荷） |
| `/c2/getyunfunc` | `worker:view` | `worker.yunfunc.get` | safe | 云函数回连地址 |
| `/c2/updateyunfunc` | `worker:op` | `worker.yunfunc.set` | normal | 运行时修改，重启回配置值 |

### 受控主机（37）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/gethostinfo` | `host:view` | `host.list` | safe | 服务端分页：可指定监听器节点、关键字与在线状态 |
| `/c2/gethostinfobyid` | `host:view` | `host.detail` | safe | 单台主机详情 |
| `/c2/hostremove` | `host:danger` | `host.remove` | dangerous | 删台账与会话 |
| `/c2/hostexit` | `host:op` | `host.exit` | dangerous | 0x001，后门退出、主机离线 |
| `/c2/setremark` | `host:op` | `host.remark` | normal | 备注不能为空 |
| `/c2/settime` | `host:op` | `host.settime` | normal | 0x002，单位秒 |
| `/c2/cmd` | `host:op` | `host.cmd` | normal | shell 命令，内部拼 `shell <command>`，返回 `task_id`；命中危险命令模式被拦截 |
| `/c2/cmd` | `host:op` | `host.command` | normal | 整行后门指令（`shell` / `execute` / `help` / 扩展指令）；shell/execute 载荷按次判定，自定义指令不套 shell 正则 |
| `/c2/cmd` | `host:view` | `host.command.help` | safe | 列出当前监听器支持的后门指令；不产生任务 |
| `/c2/getproc` | `host:view` | `host.proc.list` | safe | 0xA2 快照/刷新 |
| `/c2/killproc` | `host:danger` | `host.proc.kill` | dangerous | 0xAA |
| `/c2/plugin/list` | `host:view` | `host.plugin.list` | safe | 0xAB `list`：列出运行中插件（结果经任务日志读取；要求 `plugin_ctl_v1`） |
| `/c2/plugin/kill` | `host:danger` | `host.plugin.kill` | dangerous | 0xAB `kill\|<编号>`：终止运行中插件 |
| `/c2/clone`（旧名 `/c2/fakeproc`） | `host:danger` | `host.clone` | dangerous | 0xA3 进程克隆：以目标 PID 的映像克隆新进程并注入载荷 |
| `/c2/inject` | `host:danger` | `host.inject` | dangerous | 0xB4 |
| `/c2/executefile` | `host:op` | `host.exec` | normal | 0xB2，`路径\|参数` |
| `/c2/getfilelist` | `host:view` | `host.dir.list` | safe | 0xA4，缓存/刷新 |
| `/c2/zipfile` | `host:op` | `host.file.zip` | normal | 0xA9 |
| `/c2/createdir` | `host:op` | `host.dir.create` | normal | 0xB1，父目录 + 目录名 |
| `/c2/renamefile` | `host:op` | `host.file.rename` | normal | 0xB0 |
| `/c2/delfileonhost` | `host:op` | `host.file.delete` | dangerous | 0xA7 |
| `/c2/uploadtohost` | `host:op` | `host.file.upload` / `host.file.dispatch` | normal | 内联上传或复用 file 桶对象，0xA5 |
| `/c2/downfileonhost` | `host:op` | `host.file.download` | normal | 0xA6 |
| `/c2/gettasklog` | `host:view` | `host.tasklog` | safe | 可按 `task_id`/类型过滤 |
| `/c2/cleartasklog` | `host:danger` | `host.tasklog.clear` | dangerous | 只清 worker 任务日志 |
| `/c2/pty` | `host:op` | `host.terminal.open` | normal | 0xB3 + 终端节点一次性凭证 |
| `/c2/lateral/list` | `host:view` | `host.lateral.list` | safe | 聚合各监听器链路 |
| `/c2/lateral/create` | `host:danger` | `host.lateral.create` | dangerous | 创建链路 + 编译叶子载荷 |
| `/c2/lateral/start` | `host:danger` | `host.lateral.start` | normal | 下发 0xB6（重新下发同入口） |
| `/c2/lateral/close` | `host:danger` | `host.lateral.close` | normal | 撤销 + 尽力 0xB7 |
| `/c2/lateral/remove` | `host:danger` | `host.lateral.remove` | dangerous | 删除 closed/expired 记录 |
| `/c2/lateral/exec` | `host:danger` | `host.lateral.exec` | dangerous | 一键投递：创建 + 0xB8 投递 + 可选自动 0xB6 |
| `/c2/token/steal` | `host:op` | `host.token.steal` | normal | 0xB9 窃取 PID 令牌并模拟 |
| `/c2/token/make` | `host:op` | `host.token.make` | normal | 0xB9 铸造网络凭据令牌（口令掩码） |
| `/c2/token/revert` | `host:op` | `host.token.revert` | normal | 0xB9 恢复进程身份 |
| `/c2/token/status` | `host:op` | `host.token.status` | normal | 0xB9 查询当前身份 |
| `/c2/topology/graph` | `host:view` | `host.topology` | safe | 聚合主机 + 横向链路 + 投递终态 |

### AI 终端中转（10）

`host.terminal.open` / `nc.host.session` 只回一次性终端凭证与 ws 地址，浏览器能凭它直连
节点，纯 HTTP 的 AI 客户端却持不住 WebSocket。中转工具由 master 自己持凭证直连终端节点，
把终端会话变成「打开 → 执行 → 读输出 → 关闭」。

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/pty` | `host:op` | `host.terminal.relay.open` | normal | 复用超级终端编排，master 自持凭证接入；只回 `relay_id` |
| `/c2/pty` | `host:op` | `host.terminal.relay.exec` | normal | 执行命令并回传采集窗口内的输出；命中危险命令模式被拦截 |
| `/c2/pty` | `host:view` | `host.terminal.relay.read` | safe | 只读尚未取走的输出 |
| `/c2/pty` | `host:op` | `host.terminal.relay.close` | normal | 断开连接并通知节点释放会话 |
| `/c2/pty` | `host:view` | `host.terminal.relay.list` | safe | 列出本 key 名下的中转 |
| `/c2/nc/session` | `host:op` | `nc.relay.open` | normal | 挂载 NC 终端并回放历史输出；占用冲突透传节点提示 |
| `/c2/nc/session` | `host:op` | `nc.relay.exec` | normal | 同超级终端 exec，命中危险命令模式被拦截 |
| `/c2/nc/session` | `host:view` | `nc.relay.read` | safe | 只读尚未取走的输出 |
| `/c2/nc/session` | `host:op` | `nc.relay.close` | normal | 断开连接并释放主机占用 |
| `/c2/nc/session` | `host:view` | `nc.relay.list` | safe | 列出本 key 名下的中转 |

中转只存在 master 进程内存：单 key 最多 4 条、全进程最多 32 条，空闲 20 分钟被回收，
master 重启后全部 `relay_id` 失效。**AI 路径的终端字节流经过 master**（AI 侧固有属性），
浏览器路径不变（仍直连节点，字节流不经 master）。

### 文件与插件（17）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/filegrant` | `file:op` | `file.object.grant` | normal | 短 TTL 直传凭证（按桶/方向预过滤） |
| —（MCP 专有） | `file:op` | `file.store.upload` | normal | Base64 内联上传小文件（≤3 MiB）到 file 分区并登记元数据；上传后可经 `host.file.dispatch` 重复投递 |
| `/c2/syncfilelist` | `file:view` | `file.sync.list` | safe | sync 桶元数据 |
| `/c2/syncfiledel` | `file:danger` | `file.meta.delete(bucket=sync)` | dangerous | 删元数据与对象 |
| `/c2/filelist` | `file:view` | `file.store.list` | safe | file 桶元数据 |
| `/c2/fileinfo` | `file:op` | `file.store.register` | normal | 登记已直传对象 |
| `/c2/filedel` | `file:danger` | `file.meta.delete(bucket=file)` | dangerous | |
| `/c2/getallplugin` | `file:view` | `plugin.list` | safe | 插件元数据与 manifest；返回 `category` / `category_label`，可按 `category` 过滤 |
| `/c2/plugininfo` | `file:danger` | `plugin.info` | normal | temp zip 解包登记 |
| `/c2/delplugin` | `file:danger` | `file.meta.delete(bucket=plugin)` | dangerous | |
| `/c2/loadplugin` | `host:op` | `plugin.load` | normal | 0xA8，BOF/PE/普通插件 |
| `/c2/curlkey/create` | `file:op` | `file.curlkey.create` | normal | 16 位一次性上传凭证（面向只有 curl 的目标机） |
| `/c2/curlkey/list` | `file:view` | `file.curlkey.list` | safe | 只回凭证元数据，永不回显凭证本体 |
| `/c2/curlkey/revoke` | `file:op` | `file.curlkey.revoke` | normal | 按标识撤销一把未使用的凭证 |
| `/c2/cred/list` | `host:view` | `file.cred.list` | safe | 平台级凭据本元数据（无明文/密文） |
| `/c2/cred/get` | `host:danger` | `file.cred.get` | normal | 按需回显**一条**凭据明文（明文只在响应里出现，不入日志与审批记录） |
| `/c2/cred/put` | `host:danger` | `file.cred.put` | dangerous | 凭据密文落文件节点 cred 桶，响应只回 id |
| `/c2/cred/del` | `host:danger` | `file.cred.del` | dangerous | 幂等删除 |

### 后门生成器（4）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/getalltrojan` | `implant:view` | `implant.artifact.list` | safe | 同时给删除 id 与下载 object_key |
| `/c2/deltrojan` | `file:danger` | `implant.artifact.delete` | dangerous | 受保护源码包会被拒绝 |
| `/c2/builder/menu` | `implant:view` | `implant.menu` | safe | 五段式菜单与禁用原因；依赖具备编译能力（`builder_v1`）的监听器节点 |
| `/c2/builder/generate` | `implant:op` | `implant.generate` | normal | 通用生成（唯一生成入口）；敏感载荷在 handler 内二次校验 `implant:danger` |

### NC 反弹主机（5）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/nc/hosts` | `host:view` | `nc.host.list` | safe | 在线优先，支持分页 |
| `/c2/nc/setremark` | `host:op` | `nc.host.remark` | normal | 空字符串清空 |
| `/c2/nc/close` | `host:op` | `nc.host.close` | normal | 断开操作员连接并置离线 |
| `/c2/nc/remove` | `host:op` | `nc.host.remove` | dangerous | 删除离线历史记录 |
| `/c2/nc/session` | `host:op` | `nc.host.session` | normal | 一次性终端凭证 |

### 代理管理（18）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/proxy/list` | `proxy:view` | `proxy.forward.list` | safe | 不回显转发 key/控制地址/客户端凭据 |
| `/c2/proxy/create` | `proxy:danger` | `proxy.forward.create` | normal | 支持 port/socks5 与 beacon/worker/upstream 出口；失败回收 |
| `/c2/proxy/close` | `proxy:op` | `proxy.forward.close` | normal | 记录保留 |
| `/c2/proxy/remove` | `proxy:danger` | `proxy.forward.remove` | dangerous | 删除记录并关停 |
| `/c2/proxy/setremark` | `proxy:op` | `proxy.forward.remark` | normal | |
| `/c2/proxy/redispatch` | `proxy:danger` | `proxy.forward.redispatch` | normal | 重发 0xB5（六段），不回显凭据 |
| `/c2/proxy/port/recommend` | `proxy:view` | `proxy.port.recommend` | safe | 节点试绑探测，返回推荐空闲端口 |
| `/c2/proxy/port/check` | `proxy:view` | `proxy.port.check` | safe | 越界/保留/占用/试绑失败均返回原因 |
| `/c2/proxy/probe` | `proxy:view` | `proxy.forward.probe` | safe | 经转发探测目标连通性（控制台「测试连通」与 TOP 编排共用，只读不审计） |
| `/c2/proxy/link/list` | `proxy:view` | `proxy.link.list` | safe | 互联通道列表，不含口令 |
| `/c2/proxy/link/create` | `proxy:danger` | `proxy.link.create` | normal | 上游建 socks5/worker 转发 + 下游建通道，失败双段回滚 |
| `/c2/proxy/link/remove` | `proxy:danger` | `proxy.link.remove` | normal | 先删下游通道再清理上游转发 |
| `/c2/proxy/top/graph` | `proxy:view` | `proxy.top.graph` | safe | 代理 TOP 图（真实链路 + 草稿合并） |
| `/c2/proxy/top/status` | `proxy:view` | `proxy.top.status` | safe | 执行进度与失败原因 |
| `/c2/proxy/top/plan/save` | `proxy:op` | `proxy.top.save` | normal | 执行中拒绝保存 |
| `/c2/proxy/top/run` | `proxy:danger` | `proxy.top.run` | dangerous | 走审批；串行建链并探测 |
| `/c2/proxy/top/abort` | `proxy:danger` | `proxy.top.abort` | dangerous | 走审批；终止并清理本次新建资源 |
| `/c2/proxy/top/restore` | `proxy:danger` | `proxy.top.restore` | dangerous | 走审批；回滚到执行前快照 |

> 代理类工具的可见性依赖台账中存在在线代理节点，且该节点的能力清单声明了对应操作 id
> （`socks5_v1` / `upstream_v1` / `port_probe_v1` 对应的 `proxy.port.*`、`proxy.link.*`、
> `proxy.top.*`）；未升级的旧代理节点只在 `tools/list` 中暴露既有的 6 个转发工具。

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/c2/proxy/list` | `proxy:view` | `proxy.forward.list` | safe | 不回显转发 key/控制地址 |
| `/c2/proxy/create` | `proxy:danger` | `proxy.forward.create` | normal | 依赖 proxy + http，失败回收 |
| `/c2/proxy/close` | `proxy:op` | `proxy.forward.close` | normal | 记录保留 |
| `/c2/proxy/remove` | `proxy:danger` | `proxy.forward.remove` | dangerous | 删除记录并关停 |
| `/c2/proxy/setremark` | `proxy:op` | `proxy.forward.remark` | normal | |
| `/c2/proxy/redispatch` | `proxy:danger` | `proxy.forward.redispatch` | normal | 重发 0xB5，不回显凭据 |

### 执行日志（3）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/getsyslog` | `log:view` | `log.system.list` | safe | master 系统日志 |
| `/user/optlog` | `log:view` | `log.audit.list` | safe | 全局执行日志分页/筛选 |
| `/user/optlog/clear` | `log:danger` | `log.audit.clear` | dangerous | 留 `log_clear` 墓碑 |

### 用户与角色（13）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/user/list` | `user:manage` | `user.list` | safe | 不含口令字段 |
| `/user/add` | `user:manage` | `user.add` | normal | 回显一次性初始口令 |
| `/user/modusername` | `user:manage` | `user.rename` | normal | 旧会话立即失效 |
| `/user/modrole` | `user:manage` | `user.role.set` | normal | 下次请求即按新权限 |
| `/user/reset` | `user:manage` | `user.password.reset` | normal | 回显一次性口令 |
| `/user/deluser` | `user:manage` | `user.delete` | dangerous | 名下 MCP key 一并禁用 |
| `/user/loginlog` | `user:manage` | `user.loginlog` | safe | 分页 |
| `/user/roles` | `user:manage` | `user.role.options` | safe | 角色下拉 |
| `/role/list` | `role:manage` | `role.list` | safe | 含权限集与引用数 |
| `/role/add` | `role:manage` | `role.add` | normal | 权限点必须存在 |
| `/role/modperms` | `role:manage` | `role.perms.set` | normal | 整体替换，内置角色拒绝 |
| `/role/del` | `role:manage` | `role.delete` | dangerous | 仍被引用时拒绝 |
| `/role/perms` | `role:manage` | `role.perm.catalog` | safe | 23 个权限点/10 模块 |

### MCP 服务自身（10）

| 控制台路由 | 权限点 | MCP 工具 | 风险 | 说明 |
|---|---|---|---|---|
| `/mcp/status` | `mcp:view` | `mcp.status` | safe | 开关、TTL、key 数、待审批数、危险命令模式数（**不含追加清单正文**） |
| —（MCP 专有） | `mcp:view` | `mcp.approval.status` | safe | 按 `approval_id` 查审批状态（pending/approved/rejected/expired）与执行结果；只查本 key 发起的记录 |
| `/mcp/stats` | `mcp:view` | `mcp.stats` | safe | 调用计数、成功率、趋势、按工具明细 |
| `/mcp/setting` | `mcp:danger` | `mcp.setting` | dangerous | 关闭后所有 MCP 调用立即被拒；整表维护危险命令追加模式（覆盖前先用 `mcp.danger.list` 读现状） |
| `/mcp/key/list` | `mcp:view` | `mcp.key.list` | safe | 不回显明文/密文 |
| `/mcp/key/add` | `mcp:danger` | `mcp.key.add` | normal | 绑定当前账号，明文只回显一次 |
| `/mcp/key/del` | `mcp:danger` | `mcp.key.del` | dangerous | 立即失效 |
| `/mcp/approval/list` | `mcp:view` | `mcp.approval.list` | safe | **只列本 key 发起的记录**，不暴露全局队列 |
| `/mcp/approval/decide` | `mcp:op` | `mcp.approval.decide` | normal | **只允许 reject**，且限本 key 记录 |
| `/mcp/danger/list` | `mcp:danger` | `mcp.danger.list` | safe | 追加清单（逐条 + 校验结论）与内置清单；整表覆盖前先读现状 |
| `/mcp/danger/builtin` | `mcp:view` | — | — | 内置危险模式清单只读（无 MCP 工具） |
| `/mcp/danger/add` | `mcp:danger` | — | — | 按条追加；服务端事务内读-改-写 |
| `/mcp/danger/del` | `mcp:danger` | — | — | 按正则原文删除一条 |
| `/mcp/danger/save` | `mcp:danger` | — | — | 整表替换（批量编辑 / 修复损坏清单） |

## 兼容与差异

- **生成只有一条路径**：`/c2/builder/menu` + `/c2/builder/generate` 是唯一的生成入口，
  旧生成路由（`/c2/createtrojan`、`/c2/shellcode`、`/c2/stagershellcode`、
  `/c2/linuxshellcode`）已随 `generation-path-convergence` 变更移除。
- **`getendpoints`/`getresources`**：本质是按类型过滤的节点列表，映射为
  `platform.worker.list(kind=listener|file)`，不注册重复工具。
- **全局审批列表**：`/mcp/approval/list` 能看到所有账号的拦截记录；MCP 面只提供
  `mcp.approval.list`（本 key 范围），避免把其他操作员的待审批操作暴露给 AI。
- **审批决定**：控制台可批准/拒绝；MCP 面只能撤回，批准必须人工完成。
- **建目录语义修正**：`/c2/createdir` 的 `target_path` 现在按「父目录」解释，新目录拼在其下；
  原实现会取父目录的父目录。Linux 远端路径改用 `path` 拼接，Windows master 不再生成反斜杠路径。

## 分页与结果约定

- 列表类工具（NC 主机、转发、插件、系统日志、登录日志）支持 `offset`/`limit`，缺省每页
  100 条，响应回带 `next_offset` 与 `truncated`；未传分页参数时也返回这两个字段。
- 任务类工具返回 `task_id`；旧监听器不回传时给出降级说明，改用 `host.tasklog`。
- 长结果按 64 KiB（rune）截断并提示缩小查询范围；`host.task.get` 支持按字符分片。

## 横向链路

| 工具 | 权限 | 风险档 | 说明 |
|---|---|---|---|
| `host.lateral.list` | `host:view` | safe | 列链路；不含 `link_key`/`relay_key` |
| `host.lateral.create` | `host:danger` | dangerous | 创建链路 + 编译叶子载荷；走审批 |
| `host.lateral.start` | `host:danger` | normal | 取 0xB6 内容并下发父级 |
| `host.lateral.close` | `host:danger` | normal | 撤销链路并尽力下发 0xB7 |
| `host.lateral.remove` | `host:danger` | dangerous | 删除 closed/expired 记录 |
| `host.lateral.exec` | `host:danger` | dangerous | 一键投递（0xB8）；受理即返回，走审批 |
| `host.topology` | `host:view` | safe | 聚合拓扑（节点/边/统计）；不含任何密钥 |

`create` 返回 object key/filename/sha256/size，不返回任何密钥；`start` 只返回受理结果，
0xB6 正文不进入工具结果、审计或审批记录。`exec` 的口令参数在审批快照与日志里按凭据类
字段掩码，返回只含 link_id 与产物元数据；凭据本的**列表**工具不携带明文，只有
`file.cred.get` 这条显式工具会回显单条明文。

凭据本工具在**文件管理**分组（`file.cred.list` / `file.cred.get` / `file.cred.put` /
`file.cred.del`）：凭据本是平台级资产，持有方是文件节点（`cred` 桶），不再绑定监听器节点。
`file.cred.get` 需 `host:danger`，风险档 **normal**（直接执行、不走审批）——走审批会把
工具结果写进 `mcp_approval.result_json`，明文就会落库；因此它不进审批队列，明文只在本次
响应里出现，审计（`mcp_tool_call` 与 `cred_get`）只记 id 与节点名。工具**是否可见**取决于
文件节点的能力清单是否声明 `file.cred.get`——文件节点升级到含该声明的版本并在节点管理
探活一次后才会出现（老节点按自述清单判定，fail-closed）。

## 令牌操纵（0xB9）

| 工具 | 权限 | 风险档 | 说明 |
|---|---|---|---|
| `host.token.steal` | `host:op` | normal | 从 PID 窃取令牌并模拟（替换单一活跃槽） |
| `host.token.make` | `host:op` | normal | 铸造网络凭据令牌（缺省 netonly，仅网络凭据） |
| `host.token.revert` | `host:op` | normal | 恢复后门进程自身身份 |
| `host.token.status` | `host:op` | normal | 回报当前有效身份 |

仅 Windows 后门（`caps` 含 `token_ops_v1`）；`make` 的口令参数与审计记录均掩码。配合
`host.lateral.exec` 的 `cred_kind=token` 形成 steal-token → jump 作业流。

## 相关文档

- 审批与调用统计口径：`openspec/specs/mcp-service/spec.md`
- 能力清单格式：`docs/rpc-spec.md` §3.1.3
- BOF 插件参数与 manifest：`docs/plugin.md`（平台侧）与 `sdk/spec/plugin-development.md`（开发侧）
