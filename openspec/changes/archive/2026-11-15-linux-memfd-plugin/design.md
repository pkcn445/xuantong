# Design

## Context

Linux 后门的 0xA8 非 BOF 插件链路目前是“经 RAPI[1] 下载到磁盘 → `exec.Command`/解释器执行”。两棵 Linux 模板树默认以 `CGO_ENABLED=0` 静态编译（builder 菜单的 `nocgo` 默认选中），没有 libc，因此进程内 `dlopen` 不可用；Go 标准库也没有插件 ABI 语义。数据面拉取已有成熟的纯内存范式（Windows 树的 `DownPluginBytes`）可直接移植。两棵 Linux 树的 vendor 已包含 `golang.org/x/sys`，`unix.MemfdCreate` 可直接使用，无需新增依赖。

## Goals / Non-Goals

**Goals:**

- Linux 后门加载 0xA8 插件时目标机零文件落地：内存拉取 → memfd 承载 → fd 路径子进程执行。
- 保持 0xA8 五段内容格式、任务类型码、路由下标、token 位置与 plugin 桶权限不变。
- 静态（`CGO_ENABLED=0`）后门即可用，不引入 cgo 或双模式构建。
- 失败可见：内核策略拒绝、写入失败、exec 失败都回报具体原因，绝不静默回落落盘。
- 文件节点在加工阶段拒绝明显错误的 ELF，前端按平台提供可用入口。

**Non-Goals:**

- 不做进程内 `dlopen`/`.so` 加载，不引入 Beaver/插件 ABI、不要求后门动态链接。
- 不做 memfd sealing（`MFD_ALLOW_SEALING` + `F_SEAL_*`）或反调试加固。
- 不改变 Windows 两棵模板树、C stager 模板与 0xB2 执行程序链路。
- 不改变 0xA8 内容格式、任务类型码、结果匹配方式或 plugin 桶权限。
- 不做插件签名/完整性校验（沿用文件节点对象存储的信任边界）。
- 不保证 glibc/musl 版本兼容；插件由操作员自行静态编译或匹配目标环境。
- 不为旧后门提供能力协商回退路径；旧后门继续按原落盘实现执行。

## Decisions

### D1 用 memfd + exec 子进程，而不是 cgo/dlopen

后门默认静态编译，`dlopen` 需要动态链接与 cgo，会把构建矩阵从“纯静态”变成“双模式”，并让 garble/UPX/Mangle 链路复杂化。`memfd_create` + `execve("/proc/self/fd/3")` 是纯 Go（`x/sys/unix`）即可实现的零落盘执行，插件可以是任意 Linux ELF（静态、动态、PIE、带 shebang 的脚本）。代价是插件在独立子进程中运行、不能直接回调后门内存，这与现有“插件是独立程序”的语义一致——现有实现本来就用 `exec.Command` 启动独立进程。

### D2 用 `ExtraFiles` 把 memfd 固定为 fd 3

`exec.Cmd.ExtraFiles` 会把传入文件复制到子进程的 3、4… 号描述符，且子进程继承时不带 `CLOEXEC`。因此可执行路径固定为 `/proc/self/fd/3`，不依赖父进程里随机分配到的 fd 号，也不会因 `MFD_CLOEXEC` 在 exec 时被提前关闭（路径解析发生在 exec 前，且 ExtraFiles 的副本在子进程中保持打开）。解释器执行方式（`sh -c`）同样继承 fd 3。备选“按父进程实际 fd 号拼路径”在并发或 fd 复用下不稳定；备选“用 `/proc/<pid>/fd/<n>`”多一层进程依赖。

### D3 复用 Windows 树的纯内存拉取范式

`DownPluginBytes` 已有：WS 拨 RAPI[1]、`cipherCapabilityHeader` 能力通告、`CipherState` 协商、16 MiB 上限、分片下标/长度越界校验。Linux 树直接复制该逻辑（按 Linux 树的工具函数命名调整），删除旧的逐片 `os.OpenFile/Seek/io.Copy` 写盘代码。备选“先写匿名临时文件再 mmap”仍是文件系统对象，不符合目标。

### D4 失败必须显式，禁止回落

`vm.memfd_noexec`（内核 6.3+ 的 sysctl，取值 0/1/2）可能禁止执行 memfd。后门无法预判，只能在 `memfd_create`/`fexecve` 失败时把 errno 与策略提示写进任务结果。任何情况都不回落到“写 /tmp 再执行”，否则该变更为“尽力而为”，会静默破坏 OPSEC 承诺；操作员看到失败后可以显式改用 0xB2 或调整目标。

### D5 `linux_memfd_v1` 是能力标识，不是下发门禁

旧 Linux 后门仍能执行 elf 插件（落盘方式），master 不能因为缺少该 cap 就拒绝 0xA8，否则会破坏存量后门。该 cap 仅用于识别实现方式：前端提示、MCP 描述、后续可能的展示。文件节点与 master 的下发路径都不做该 cap 的硬判断。

### D6 ELF 校验放在插件加工阶段

把校验放在 fileworker 的 `ProcessPlugin`，一次上传只校验一次，目标机不会反复失败；校验只做头级检查（magic、`e_type`、可选 `e_machine`），不做完整解析或签名。校验失败保留 temp 对象，操作员修正 `config.json`/二进制后可重传，避免反复直传大文件。

### D7 前端按平台分派，不新增页面

复用现有 `BofLoadDialog` 与主机详情入口：Windows x64 走 BOF manifest 表单；Linux 走 elf 插件列表 + 单字符串参数。参数以字符串提交，master 既有代码（`plugin.go` 的 `json.Unmarshal` 到 string）无需改动。备选“新增独立 Linux 插件对话框”会重复节点选择与列表逻辑。

### D8 两棵 Linux 树逐字节一致的加载器文件

新增 `core/memfd_exec.go` 为纯逻辑、无平台标签，两棵树逐字节一致；`internal/httpworker/builder/linux_plugin_sync_test.go` 守护该一致性。`plugin.go` 因两棵树既有文案差异（`shellcode` 分支）保持各自文件，但下载与执行路径必须同构。Windows 两棵树与 C 模板不参与本次同步检查。

## Risks / Trade-offs

- [内核禁用 memfd 执行] → 失败信息明确提示 `vm.memfd_noexec`；文档说明这是环境限制而非后门缺陷。
- [插件动态链接与目标 glibc/musl 不匹配] → 文档推荐 `CGO_ENABLED=0`/`-static` 编译；加载器本身不解决 ABI 兼容。
- [`/proc` 未挂载或被隐藏] → `/proc/self/fd/N` 不可用，exec 失败并回报；不做 `/dev/fd` 等备选路径以免扩大攻击面。
- [子进程生命周期] → 使用 `Cmd.Output()`/`CombinedOutput()` 同步等待，与现有实现一致；不引入后台进程跟踪。
- [参数经 shell 拼接] → `sh`/`bash` 执行方式沿用现有字符串拼接语义，属操作员显式选择；默认执行方式用参数数组，不经 shell。
- [旧后门行为不一致] → 同一插件在旧后门落盘执行、新后门内存执行；`caps` 仅供展示，文档说明需要重新生成后门才能获得零落盘语义。
- [fd 泄漏] → 执行结束与所有错误路径都关闭 memfd；树内单测覆盖关闭语义。

## Migration Plan

1. 升级 fileworker（新增 ELF 校验），再升级前端与 master（平台分派与文案），最后重新生成 Linux 后门以获得 `linux_memfd_v1` 与零落盘加载。
2. 旧 fileworker 不校验 ELF，仍可登记；旧后门仍落盘执行；新后门对旧 fileworker 无额外要求（只依赖 RAPI[1] 现有行为）。
3. 回滚：旧后门/旧 master/旧前端均按 0xA8 原语义工作；`caps` 中的新标识被旧代码忽略；无数据库或 proto 变更需要降级。

## Open Questions

- 是否需要把 memfd 的显示名做成可配置项（当前用固定低调名称）；不影响规格与任务拆分。
- 是否需要为后台长生命周期插件提供异步跟踪；当前与既有实现一致，暂不引入。
