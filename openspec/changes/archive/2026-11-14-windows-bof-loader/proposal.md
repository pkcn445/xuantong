# Proposal

## Why

现有 0xA8 插件链路只能把插件下载到目标磁盘后用 `exec.Command` 或解释器执行，无法运行 Cobalt Strike 生态的 BOF（COFF 对象）。这意味着大量现成的 Windows 信息收集、凭据操作与横向 BOF 无法在玄同复用，Windows x64 主机缺少进程内扩展能力；同时控制台至今没有插件加载入口，插件功能实际上处于半成品状态。不做此变更，Windows 插件只能继续以独立进程落地执行，既不兼容 CS 插件格式，也失去内存加载与 Beacon API 语义。

## What Changes

- **Windows 后门模板（http/Windows 与 ShellCode/Windows）**：新增 `core/bof` 加载器与 Beacon API 兼容层；0xA8 在 `filetype=="bof"` 时改为内存拉取、COFF 解析、AMD64 重定位、`go` 入口调用与输出聚合，不落临时文件；非 BOF 的 exe/cmd/powershell 路径完全不变。
- **Linux 模板（Linux 与 ShellCode/Linux）**：识别 `filetype=="bof"` 后在下载前明确回报“当前平台不支持 BOF 插件”，不改变其余插件行为。
- **任务内容语义（0xA8）**：BOF 任务复用现有五段格式，语义扩展为 `文件节点数据面地址|对象key|bof|入口符号|base64(bof_pack 参数)`；不改任务类型码、控制面/数据面路由下标、token 传输位置与桶权限。非 BOF 的 0xA8 语义不变。
- **文件节点（fileworker）**：插件包加工支持 `main.o`/`main.obj`/`main`（或 config.json 的 `binary` 指定）与 BOF manifest；校验 COFF Machine=0x8664、拒绝 MZ/BigObj/i386/ARM64 与超过 16 MiB 的对象；新增 `plugin.manifest` 列持久化清单，`ListFileMeta` 透传 manifest。
- **接口契约**：`FileMetaMsg` 增加 `manifest` 字段（additive，非破坏性），重新生成 pb；`GetPluginMeta` 保持现状。
- **控制台（master）**：`/c2/loadplugin` 接受对象形式参数，按 manifest 校验并打包 `i/s/z/Z/b`；下发前校验目标主机为 Windows x64；任务摘要与 `echoTaskList` 对 BOF 参数脱敏。
- **前端**：主机详情新增“加载插件”入口与 BOF 动态表单；BOF 任务按多行完整回显；文件管理页展示 BOF 架构/入口/参数数量。
- **文档**：同步 `docs/rpc-spec.md`、新增 `docs/bof-plugin.md`（包格式、manifest、bof_pack、Beacon API 支持矩阵与限制）、更新 `CLAUDE.md`。

## Capabilities

### New Capabilities

- `bof-loader`: Windows x64 COFF/BOF 加载器的行为契约——架构与对象校验、节/符号/AMD64 重定位、入口调用、Beacon API 兼容范围、输出聚合与上限、异步回调生命周期、平台降级与失败边界。

### Modified Capabilities

- `beacon-protocol`: 「文件与插件类任务的内容格式」增加 0xA8 的 BOF 语义；「各平台后门模板树保持一致」补充 Windows 两棵树包含一致的 `core/bof`、Linux 两棵树明确拒绝 BOF。
- `object-storage`: 「插件包加工解包并登记」支持 BOF 对象、manifest 校验与持久化；「元数据查询、登记与删除统一走文件节点」要求插件元数据透传 manifest。
- `rpc-contract`: `FileMetaMsg` 新增 `manifest` 字段，属于非破坏性字段演进，旧调用方忽略即可。
- `console-webui`: 主机详情新增 BOF 插件加载入口、参数表单与完整回显；文件管理页展示插件 manifest 摘要。

## Impact

- **协议面**：控制面 0xA8 内容语义扩展（BOF），控制面 API[6] 与数据面 RAPI[7] 下标不变；`plugin` 桶仍按对象 key 拉取、不走一次性 token、拉取不删源，桶权限不变；新增“0xA8 第四段=BOF 入口符号、第五段=base64 参数”的约定。
- **进程**：master（`internal/master/api/plugin.go`、`filemgr.go`、`tasksummary.go`、`cmd.go`）、fileworker（`internal/fileworker/rpcserver/plugin.go`、`server.go`、`internal/fileworker/meta/meta.go`、`pkg/model/c2.go`）、http_bind_worker 的后门模板（`internal/httpworker/builder/beacons/http/{Windows,ShellCode/Windows,Linux,ShellCode/Linux}/core/`）。
- **proto / 文档**：`pkg/proto/fileworker.proto` 与 `pkg/proto/protogen.sh`、`docs/rpc-spec.md`、新增 `docs/bof-plugin.md`、`CLAUDE.md`。
- **后门模板与 Beacons 源码同步**：Windows 两棵树新增同一份 `core/bof` 纯逻辑副本与各自的 Windows 实现，新增 `core/plugin_bof.go`、修改 `core/plugin.go`；Linux 两棵树只加明确的 BOF 拒绝分支；不触及 `config/conf.go` 的 API/RAPI 数组。
- **数据库**：fileworker `plugin` 表新增 `manifest` 列，AutoMigrate 自动加列，旧行为空。
- **前端**：`web-client/src/api/files.js`、`normalize.js`、新增 `components/BofLoadDialog.vue`、`views/host/detail.vue`、`views/file/index.vue`。
- **兼容性**：无破坏性变更；非 BOF 插件路径、旧 plugin 数据、旧 fileworker/旧后门均按“不支持 BOF 但继续运行”降级；新后门收到旧格式非 BOF 任务行为不变。
- **范围外**：x86/ARM64/BigObj、C++ BOF/完整 SEH、交互式 BOF 控制台、浮点变参、服务端编译 BOF 源码、多 BOF 并发。
