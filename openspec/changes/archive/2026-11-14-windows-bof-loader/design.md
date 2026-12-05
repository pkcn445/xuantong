# Design

## Context

现有插件链路（见 proposal.md）是“下载到磁盘 → `exec.Command` 执行”，后端 0xA8 内容格式固定为 `地址|key|filetype|executor|params`，fileworker 的 `ProcessPlugin` 只认 `main/main.exe`，前端没有加载入口。Go 标准库没有 `debug/coff`（只有 `debug/pe`），后门模板默认 `CGO_ENABLED=0` 且可能经 garble/UPX/Mangle 处理，因此 COFF 解析与执行必须用纯 Go 实现并保持交叉编译兼容。后门结果通道是单条字符串、worker 按 token 覆盖写，不能流式多次回报。

## Goals / Non-Goals

**Goals:**

- Windows x64 后门在进程内加载 CS 风格 BOF，不落盘，输出随一次 0xA8 任务返回。
- 兼容 CS BOF 的核心 ABI：COFF 符号/重定位、`__imp_` 导入槽、Beacon Data/Format/Output/Token/Process/Value/Callback API。
- 参数由插件包 manifest 声明，master 按 bof_pack 规则打包，前端自动生成表单。
- 复用现有 0xA8、`plugin` 桶与 RAPI[1]，不新增任务类型、不改路由下标、不动 token 位置与桶权限。
- 保持非 BOF 插件、旧后门、旧 fileworker 的可运行性。

**Non-Goals:**

- 不支持 x86/ARM64/BigObj、C++ BOF、完整 SEH 展开（`.pdata` 仅尽力注册）。
- 不提供交互式 BOF 控制台；`CALLBACK_INTERACT` 降级为一次性回显。
- 不支持浮点变参格式化；不实现 BOF 沙箱或崩溃隔离。
- 不在服务端编译 BOF 源码；不引入新的插件 HTTP 拉取通道。
- 不允许多个 BOF 并发执行；不迁移旧插件包格式；不为旧后门做能力协商。
- 不重做文件管理页或主机详情页的既有布局。

## Decisions

### D1 自研纯 Go COFF 解析器，而非第三方库或 cgo

标准库无 `debug/coff`，`debug/pe` 无法解析 COFF 对象；引入第三方 COFF loader 会扩大四棵模板树的 vendor 并引入 cgo/garble 兼容风险。解析、布局、符号绑定与重定位放在根模块 `pkg/bof`（纯标准库，Linux 可单测），再逐字节复制到两棵 Windows 模板树；`internal/httpworker/builder/bof_sync_test.go` 校验三处一致。备选“只在模板树维护”会失去根模块的跨平台测试入口，备选“单一模块被模板 import”受独立 module/vendor 限制。

### D2 复用 0xA8，而不是新增任务类型

新增 0xB4 会扩大任务类型契约并迫使旧 worker/后端同步；BOF 仍属于“加载插件”，只是文件类型为 bof。故 0xA8 在 `filetype=="bof"` 时把第四段解释为入口符号、第五段解释为 base64 参数，其余语义不变。旧后门会把 bof 当普通插件落盘执行失败，但不崩溃；这比新增任务类型更容易降级。控制面/数据面路由、token 位置与桶权限均不变，因此本变更不是破坏性协议演进，无需并行服务版本。

### D3 BOF 在 g0（OS 线程栈）上通过 `syscall.SyscallN` 执行

`syscall.SyscallN` 经 `asmcgocall/asmstdcall` 在 m 的 g0 上调用目标函数；Windows 线程默认保留约 1 MiB 栈，足够绝大多数 BOF。备选自建 CreateThread + 机器码 thunk 会显著增加复杂度和 garble/Mangle 风险。执行前 `runtime.LockOSThread()`，便于 TLS 会话路由与线程令牌语义。`__chkstk`/`_chkstk`/`__chkstk_ms` 优先从 ntdll/kernel32 解析 `_chkstk`；仍未解析的符号明确报错。

### D4 全局回调表 + 单活跃会话

`syscall.NewCallback` 的全局回调表上限约 2000，不能每会话新建一整套回调。Beacon API 回调在 `sync.Once` 中全局注册一次；同一后门同一时刻只允许一个活跃 BOF，其余任务立即回报“另一个 BOF 正在执行”。这同时简化输出归属与全局 Value 表语义。备选“每会话注册回调”会在数十次加载后触发 runtime `throw`，不可取。

### D5 BOF 镜像不主动释放

BOF 可能自建线程并在入口返回后继续访问代码/参数/COMMON 内存；立即 `VirtualFree` 会造成 use-after-free。设计选择是镜像、参数与导入槽常驻至后门进程退出，`BeaconFormatFree` 只释放 BOF 显式申请的 format buffer。代价是每个 BOF 泄漏少量内存，换取稳定性；备选“无回调即释放”在真实 BOF 上风险过高。

### D6 异步输出聚合为单条结果

worker 的 `RstTask` 按 token `Update`，重复回报会覆盖而非追加，因此加载器在入口返回后等待至多 60 秒收集回调输出，再单次 `TaskRetInfo`。超时返回已收集输出并提示后续输出不再回传，同时释放活跃会话允许后续 BOF。备选“多次回报/伪造新 token”会污染任务记录或绕过令牌匹配，不采用。

### D7 manifest 驱动参数，而不是 CS Aggressor 格式串

插件包 config.json 声明 `arch/entry/args`（`i/s/z/Z/b`），前端按顺序生成表单，master 负责类型校验与打包；操作员无需手写 `bof_pack` 格式串。备选“原始 pack 串”实现简单但前端体验差且易错；备选“解析 .cna”超出范围。manifest 存新增的 `plugin.manifest` 列，经 `FileMetaMsg.manifest` 透传；没有塞进 `Extra` 管道字符串，避免现有 `|` 拼接问题。

### D8 主机平台门禁前置在 master，beacon 再做一次架构校验

master 下发前用 `GetHostInfo` 校验 `os_type` 含 windows 且 `cpu=="amd64"`，空/386/arm64 一律 fail-closed；beacon 再检查 `runtime.GOARCH=="amd64"` 与 COFF Machine，形成双保险。备选“让 beacon 自己报错”会让错误延迟到任务执行阶段且浪费一次下发。

### D9 前端最小改动

不新增一级路由：主机详情工具栏加入口，新增独立 `BofLoadDialog` 组件；文件管理页只加一列 manifest 摘要；BOF 任务复用现有日志区域并按命令类渲染。备选重做插件页会扩大前端改动面且与本次能力无关。

## Risks / Trade-offs

- [BeaconRegisterCallback 的确切签名] → 实施时以目标 BOF 头文件核对；回调统一按 `(int, char*, int, void*)` 四参调用，多传参数对三参回调在 x64 ABI 下无害。
- [garble `-literals -tiny` 与 `syscall.NewCallback`/`unsafe` 的兼容性] → 用 garble=yes/no 两条完整生成链路实测；若失败，调整 garble 参数或对该模板禁用 `-tiny`。
- [Mangle 处理新增代码] → 以 `Mangle -I -M -O` 后的产物实测加载，Mangle 只处理 PE 结构，预期不影响运行时回调。
- [g0 栈约 1 MiB] → 文档标注超大栈帧 BOF 可能失败；栈探测符号从 ntdll 解析；不做栈切换。
- [原生崩溃不可隔离] → 明确信任模型：BOF 是操作员上传的原生代码；COFF 校验只防损坏对象，不是沙箱。
- [异步超时后的迟到输出] → 超时后释放活跃会话，迟到输出丢弃或可能归入后续会话；文档写明要求 BOF 及时注销回调。
- [参数落库] → base64 参数仍进入 worker `c2_task_log.task_content`；本变更只做 API/摘要脱敏，不改变存储模型。
- [旧后门无能力协商] → 新 master 无法区分新旧后门，BOF 到旧后门会运行期失败；文档要求重新生成 Windows 后门。

## Migration Plan

1. 先升级 fileworker（新增 `plugin.manifest` 列与加工/列举能力），再升级 master（读取 manifest、打包参数），最后重新生成 Windows 后门；前端与 master 同批部署。
2. 旧插件数据 manifest 为空，非 BOF 行为不变；旧后门收到 BOF 任务失败但继续运行；旧 fileworker 不返回 manifest 时 master 明确拒绝 BOF 下发。
3. 回滚：旧二进制忽略 `plugin.manifest` 列与 `FileMetaMsg.manifest` 字段；回滚后 BOF 加载不可用，非 BOF 插件不受影响。数据库新增列保留即可，无需降级迁移。

## Open Questions

- `BeaconRegisterCallback`/`BeaconUnregisterCallback` 在不同 CS 版本头文件中的签名是否一致；实施时用目标 BOF 头文件核对，不影响当前 spec 与任务拆分。
- garble `-tiny` 是否需要为 BOF 模板单独关闭；由完整生成链路实测决定，不影响架构选择。
