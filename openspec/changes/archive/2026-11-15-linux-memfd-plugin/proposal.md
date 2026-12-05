# Proposal

## Why

Linux 后门当前的 0xA8 插件链路把插件对象从文件节点下载后**先写磁盘再执行**：`filetype=elf` 落到 `/tmp/<随机名>`（权限 0777），其它 filetype 落到当前工作目录的 `a`，执行完再删除。文件创建与可执行权限这两步对 EDR、审计与完整性监控完全可见，插件加载因此成为整条链路里最容易被发现的动作；同时 Linux 主机的插件加载入口在前端被整体关闭，操作员只能改用 0xB2 落盘执行任意程序，能力与可观测性都更差。

不做此变更，Linux 插件仍必须经过磁盘，无法满足“植入物与插件都不落盘”的基本 OPSEC 要求；控制台也继续无法为 Linux 主机下发插件，插件加工侧对 Linux 二进制没有任何校验，传错文件要等到目标机执行时才失败。

## What Changes

- **Linux 后门模板（http/Linux 与 ShellCode/Linux）**：0xA8 的非 BOF 插件改为**全内存加载**——经数据面 RAPI[1] 把插件对象读入内存（上限 16 MiB），用 `memfd_create` 创建匿名文件承载字节，再以 `/proc/self/fd/N` 为可执行路径在子进程中执行；全程不创建任何文件系统文件。`sh`/`bash` 执行方式改为对该 fd 路径调用解释器，默认执行方式直接 exec 该 fd；`shellcode` 执行方式维持“不支持”文案；`filetype=="bof"` 的拒绝分支不变。执行失败（memfd 创建被内核策略拒绝、写入失败、exec 失败）MUST 回报具体原因，**不得回落到磁盘执行**。
- **后门能力上报**：两棵 Linux 树在主机的 `caps` 串中新增 `linux_memfd_v1`，供 master 与前端识别具备无文件加载能力的后门。
- **文件节点（fileworker）**：插件包加工的普通插件分支新增 ELF 校验——`filetype=elf` 时校验 ELF magic、`e_type` 为 `ET_EXEC`/`ET_DYN`，并按 config.json 可选的 `arch`（`amd64`/`arm64`）校验 `e_machine`；校验失败拒绝登记并返回可读原因，不在 plugin 分区留下对象或记录。
- **控制台（master）**：`/c2/loadplugin` 的下发逻辑不变（0xA8 五段内容格式与平台门禁均不变）；仅更新 MCP 工具 `plugin.load` 的描述，说明 Linux 新后门为内存执行、旧后门仍落盘。
- **前端**：主机详情的「加载插件」入口按平台分派——Windows x64 主机保留 BOF 表单；在线 Linux 主机改为列出 `filetype=elf` 插件并接收字符串参数，提交时 `params` 为字符串；插件任务结果对 Linux 插件同样完整多行回显。
- **文档**：更新 `docs/rpc-spec.md` 的 0xA8 段与 Linux 模板说明；新增 `docs/linux-plugin.md`（插件包结构、静态编译建议、`vm.memfd_noexec` 限制与痕迹说明）；更新 `CLAUDE.md` 的 0xA8 行与插件入口描述。

## Capabilities

### New Capabilities

- `linux-plugin-loader`: Linux 后门的插件无文件加载契约——内存拉取与上限、`memfd_create` 承载、`/proc/self/fd` 子进程执行、执行方式语义、失败可见且不回落、`linux_memfd_v1` 能力上报、两棵 Linux 模板树一致性与旧后门降级。

### Modified Capabilities

- `beacon-protocol`: 「文件与插件类任务的内容格式」补充 Linux 非 BOF 插件的内存执行语义；「各平台后门模板树保持一致」补充两棵 Linux 树包含逐字节一致的 `core/memfd_exec.go`；「植入端任务能力上报」新增 `linux_memfd_v1`。
- `object-storage`: 「插件包加工解包并登记」新增 `filetype=elf` 的 ELF 头与架构校验。
- `console-webui`: 「主机详情提供 BOF 插件加载入口」改为按平台分派（Windows BOF 表单 / Linux ELF 字符串参数）；「主机详情对 BOF 任务提供完整回显」扩展到 Linux 插件任务。

## Impact

- **协议面**：`pkg/proto` **不变**（0xA8 五段内容格式、任务类型码、控制面 API[6] 与数据面 RAPI[7] 下标、token 传输位置、plugin 桶权限均不变）；新增的 `linux_memfd_v1` 只是既有 `caps` 字符串中的能力标识，不涉及 proto 字段。`docs/rpc-spec.md` 的 0xA8 段需同步补充 Linux 行为。
- **进程**：http_bind_worker 的后门模板（`internal/httpworker/builder/beacons/http/{Linux,ShellCode/Linux}/core/`）、fileworker（`internal/fileworker/rpcserver/plugin.go`）、master（`internal/master/api/mcp_tools_plugin.go` 描述）、前端（`web-client/src/views/host/detail.vue`、`components/BofLoadDialog.vue`、`api/normalize.js`）。
- **后门模板与 Beacons 源码同步**：两棵 Linux 树新增同一份 `core/memfd_exec.go` 并改写 `core/plugin.go` 的下载/执行路径；两棵树的 `core/send.go` 的 `caps` 串同步追加 `linux_memfd_v1`。两棵 Windows 树与 C stager 模板**不改动**；`bof` 拒绝分支保持。
- **依赖**：两棵 Linux 树 vendor 已含 `golang.org/x/sys`（`unix.MemfdCreate`），`go.mod` 无需变更。
- **兼容性**：非破坏性。旧 Linux 后门收到 elf 插件仍按原逻辑落盘执行（协议未变）；新后门由 `caps` 标识能力，master 不据此拒绝任何现有请求；旧 fileworker 不校验 ELF，新 fileworker 只拒绝明显非 ELF 的 `filetype=elf` 包。
- **范围外**：见 design.md 的 Non-Goals（dlopen 进程内加载、memfd sealing、Windows 改动、0xA8 格式变更、插件签名）。
