# Proposal

## Why

0xA8 插件加载链路在编排期已经很严谨（显式选文件节点、先校验后铸凭据、对象存在性确认，见 `plugin-load` 能力），但执行期几乎没有约束：Linux 插件用 `cmd.Output()` 执行，既无超时也无输出上限，插件挂死会让任务协程永久阻塞、memfd 描述符泄漏、子进程变孤儿，插件吐海量输出则能直接撑爆后门内存——BOF 侧有 512 KiB 封顶而 Linux 侧没有，两条链路不对称；ELF 插件与目标主机架构不匹配时只表现为一句 `exec format error`，操作员无从判断；Windows 侧遗留的 exe 插件仍走落盘执行，文件名来自 `math/rand`、目录是公共可写的 `C:\Windows\Temp`，且下载失败时残文件留在磁盘；一次性数据面凭据则被原样写进监听器节点的 `c2_task_log.task_content`，master 展示层脱敏管不到节点自己的库文件。

不做的后果：一条操作员上传的插件就能让被控端失联（任务永不返回）、让监听器节点内存无界增长；架构错配与落盘执行留下的痕迹无法自解释；凭据在节点库文件里明文可取，拿到库的读权限即可在 TTL 内换取凭据绑定的对象。

## What Changes

- **Linux 插件执行护栏**：后端改用带超时的 `exec.CommandContext`（300 秒），进程组方式终止（`sh`/`bash` 执行方式下插件是孙进程，只杀直接子进程收不干净），标准输出与标准错误各自封顶 512 KiB（超出丢弃并追加截断提示，不打断子进程），并区分正常退出、非零退出与超时三种结果文案。
- **插件架构校验双层落地**：后端解析插件 ELF 头的 `e_machine` 与本机 `runtime.GOARCH` 比对，不符即回报「插件架构(x)与目标主机(y)不符」，不建 memfd、不起子进程；文件节点在插件记录中保存 `config.json` 声明的架构并经元数据列举的第 7 段回传，master 在铸凭据前用它与主机 `cpu` 比对，不符即拒绝下发。插件未声明架构时 master 跳过前置校验，落到后端权威校验。
- **Windows exe 插件落盘路径加固（保留该能力）**：落地目录改为后端进程可写的临时目录，文件名改用 `crypto/rand` 生成，创建时独占且权限收紧，无论下载成功还是失败都清理残留文件。exe 插件的执行语义不变。
- **BOF 入口超时**：入口调用移入独立线程执行并设 300 秒上限；超时则丢弃该 BOF 的后续输出、给出可读结果、释放会话占用，使该主机后续 BOF 任务仍可下发。被放弃的线程与镜像内存不回收，与既有「镜像不主动释放」的设计一致。
- **任务日志不再明文存凭据**：监听器节点落库时把任务内容里的凭据段替换为 `***`，内存队列保留原文供后门执行；master 的展示脱敏逻辑下沉为共享包，控制台与 MCP 展示的 `task_content` 逐字不变。

0xA8 五段内容格式、路由下标、任务类型、proto 与 SDK RPC 契约均不变；不新增能力标识、配置项与跨进程共享密钥。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `linux-plugin-loader`: 补齐执行超时与输出上限；新增插件架构必须匹配目标主机的权威校验与回报语义。
- `bof-loader`: 新增 BOF 入口调用超时、放弃等待后的输出丢弃与占用释放语义。
- `object-storage`: 插件记录新增保存 `config.json` 声明的架构，元数据列举经 `extra` 第 7 段回传（additive）。
- `plugin-load`: master 下发前新增插件声明架构与目标主机架构的前置比对。
- `beacon-protocol`: 新增插件任务的执行期约束（Windows 非 BOF 插件的落地路径要求、插件任务不得拖住后门心跳的通则）。

## Impact

- **受影响进程**：master（编排前置校验与展示脱敏委托）、http_bind_worker（任务日志落库脱敏）、fileworker（插件加工时保存架构、元数据列举回传）。
- **后门模板树**（必须成对同步，由 parity 测试守护）：`internal/httpworker/builder/beacons/http/{Linux,ShellCode/Linux}/core/memfd_exec.go`、`{Linux,ShellCode/Linux}/core/plugin.go`、新增 `{Linux,ShellCode/Linux}/core/plugin_exec.go`、`{Windows,ShellCode/Windows}/core/plugin.go`、`{Windows,ShellCode/Windows}/core/bof/loader_windows.go`。
- **新增共享包**：`pkg/taskredact`（任务内容脱敏）、`pkg/pluginarch`（插件架构别名归一化）。
- **受影响文件**：`internal/master/api/{plugin.go,cmd.go,tasksummary.go}`、`internal/httpworker/rpcserver/server.go`、`internal/fileworker/rpcserver/{plugin.go,server.go}`、`internal/fileworker/meta/meta.go`、`pkg/model/c2.go`（plugin 表加 `arch` 列，由 GORM AutoMigrate 自动加列）。
- **不受影响**：`sdk/proto/*.proto`、`sdk/spec/rpc-manifest.json`（`extra` 是自由格式，追加段位不算契约变更）、控制台前端页面与路由、0xA8 五段内容格式、路由下标、任务类型码。
- **文档**：`docs/bof-plugin.md`、`docs/linux-plugin.md`、`docs/rpc-spec.md`、`CLAUDE.md`、`sdk/spec/rpc/fileworker.md`、`sdk/CHANGELOG.md`。
- **实机限制**：Windows 侧改动（BOF 入口超时、exe 落盘加固）本机只能编译不能实跑，按既有做法记录待验项交用户实机补验。
