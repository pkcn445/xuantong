# Design

## Context

见 proposal.md 的 Why。当前加载器（两棵 Windows 模板树 `core/bof`，`bof_sync_test` 守护逐字节一致）
提供 28 个 Beacon API，符号经 `winResolver` 解析：先查 `beaconAPI` 表、再按 31 个系统 DLL 兜底。
任务结果是文本通道（`c2_task_log.task_result`），单结果独占一个控制面信封（`MaxEnvelopeSize` 1 MiB）。
已核对官方 CS `bof_template/beacon.h`：5 个主机信息 API 不在官方公开头文件里（社区/新版生态扩展），
签名由本设计定义；`toWideChar`/`BeaconFormatInt`/`BeaconDataPtr` 是官方头文件既有函数。

## Goals / Non-Goals

Goals：

- 第三方 BOF 引用这 8 个 API 时能直接编译加载，无需源码改造；
- 截图/键击两类回调从 BOF 到操作员界面的端到端链路可用；
- 旧后门遇到新符号时操作员能看懂失败原因。

Non-Goals：

- 不实现真实截屏/键盘记录 BOF（GDI/WIC 截屏与 hook 是插件作者的事，本轮只打通 API 与呈现链路）；
- 不做长驻键盘记录会话模型（BOF 生命周期仍为 300 秒入口 + 60 秒异步窗口，键击回调适合有限时段采集）；
- 不引入 CS syscall 套件（`BeaconVirtualAlloc` 等）、`BeaconInformation`、DataStore、UDRL——它们绑定
  CS 加载器内部机制（sleep mask、反射加载器），与玄同的加载模型不匹配；
- 不做 `CALLBACK_CUSTOM`(0x1000–0x13ff) 段——未知类型维持现状十六进制呈现；
- 不加 caps 值、不改 master 侧门控——新 API 只影响加载器符号面，master 的 0xA8 编排路径无感知；
- Linux 树不动（BOF 仅 Windows x64）。

## Decisions

### D1：主机信息 API 的签名与取值来源

- `BeaconGetUserName(char*, int)`：`secur32!GetUserNameExW(NameSamCompatible)`。选它而非
  `os/user.Current()`：前者取**当前线程有效令牌**身份，`BeaconUseToken`/0xB9 冒充后自然跟随变化
  （与 CS getuid 语义一致）；后者只反映进程令牌。UTF-16 → UTF-8 后写入。
- `BeaconGetComputerName(char*, int)`：`os.Hostname()`（与上线报文 `GetHostInfo` 同源，口径一致）。
- `BeaconGetProcessId(void)`：`os.Getpid()`（即 `c2_hostinfo.current_process` 同源）。
- `BeaconGetSessionId(void)`：`kernel32!ProcessIdToSessionId(当前进程)`（`core/process.go` 进程快照
  同款调用，直连/服务态后门通常为 0 或 1，交互会话非 0）。
- `BeaconGetNamedPipeName(char*, int)`：玄同没有 CS 的常驻 SMB Beacon 管道——管道只存在于横向
  SMB 叶子（`config.LATERAL`，builder 编译期写入）。因此语义定为：叶子（`Enabled && Transport=="smb"`）
  返回 `LATERAL.Address`，直连后门返回 FALSE。差异写进头文件「与 CS 差异」段，避免作者误用。

备选：把 5 个 API 全部塞进 `values_windows.go` 式的进程级缓存表——否决：用户名要反映线程令牌，
缓存会过期；每次现算的开销（一次系统调用）可忽略。

实机验证修正（2026-11-28）：0xB9 的 `ImpersonateLoggedOnUser` 发生在后门专用令牌线程上，
而 BOF 入口在另一条 `runtime.LockOSThread` 的线程执行，直接调 `GetUserNameExW` 只能看到进程
身份——首轮 8.4 验证因此失败。修复方式是在加载器与 core 之间加一个窄钩子（两树
`core/bof/impersonation_windows.go` 的 `SetImpersonationHook`）：`core/token.go` 在 steal/make
成功时保留一份共享令牌副本，BOF 入口线程启动后复制并应用该令牌，退出时 `RevertToSelf`。
`BeaconGetUserName` 仍是 `GetUserNameExW` 的线程语义，但 BOF 整段执行都处于被冒充身份下；
steal 的任务结果同时记录实际 SAM 身份（如 `WORKGROUP\WIN-1BRV0QGD3AI$`）便于核对。

### D2：截图回调走带标记 base64 块，不另开传输通道

备选一是给 0xA8 铸发 PUSH 凭据让 BOF 直传文件节点——否决：改动 0xA8 编排、master 校验链与桶语义，
把「补 API」膨胀成协议变更，且 BOF 拿到 PUSH 凭据扩大了凭证暴露面。备选二是维持十六进制呈现——
否决：操作员无法直接使用。

选定：`Output.Render()` 对 `CallbackScreenshot`(0x03) 块特判，输出
`[VB-SCREENSHOT:png-base64 len=N]` + base64 + `[/VB-SCREENSHOT]`。容量核算：原始上限 512 KiB →
base64 ≈ 683 KB < 1 MiB 信封上限（单结果独占信封），不放宽任何上限；超限截断沿用既有提示。
格式字段只写 `png-base64` 一种标签（JPEG 也是 base64，解码由前端嗅探魔数决定 `image/png` 或
`image/jpeg`，避免 BOF 侧声明编码形式的额外参数）。

### D3：键击回调按文本呈现

0x04 与 0x00 同为文本语义，进 `DefaultConvert`/`GBKConvert` 的文本分支即可，无需新渲染路径。
CS 侧键击是事件流（team server 聚合展示）；玄同聚合进单条任务结果，配合 60 秒异步窗口，
定位为「有限时段采集」——写进头文件与规范的限制说明，不假装支持长驻。

### D4：符号解析错误可读化

`winResolver.Resolve` 对 `Beacon` 前缀与 `toWideChar` 这类**加载器自有命名空间**的未命中，
在走完系统 DLL 兜底后返回「后门加载器未提供 <符号>，旧版后门需重新编译部署」；系统 API 名
（如 `CreateFileW`）维持原错误。旧后门 + 新 BOF 的失败路径就此可诊断。

### D5：一致性测试纳入非 Beacon 前缀名

`beacon_api_header_test` 的 provided 集合提取现在按 `Beacon` 前缀过滤，`toWideChar` 会被漏掉——
改为「`Beacon` 前缀 + 显式白名单（`toWideChar`）」。`pluginsdk.BeaconAPIFunctions` 名单 28→36
驱动该测试，头文件、名单、加载器符号表三方继续逐项比对。

### D6：示例 BOF 兼作实机验证载体

`sdk/examples/plugin-bof/hostinfo/`（照 msgbox 结构）：默认打印 5 项主机信息（内部用
`BeaconFormatInt` 拼 PID、`toWideChar` 往返验证用户名、`BeaconDataPtr` 读参数），可选参数
`selftest`（i 型，缺省 0）置 1 时额外发出内嵌 1×1 PNG（走 0x03）与两行合成键击（走 0x04）。
一次加载即可覆盖全部新链路，外部 agent 的 runbook 以它为准。

## Risks / Trade-offs

- [截图超 512 KiB 被截断] → BOF 侧须压缩（JPEG/PNG）；规范与头文件写明上限，截断时标记块注明。
- [base64 块被旧前端当普通文本展示] → 前端同步渲染；解码核验路径（runbook 给 base64 -d 命令）
  保证 UI 之外也可验证。
- [`GetUserNameExW` 在冒充线程上的行为依赖 Windows 语义] → runbook 含 0xB9 联动验证项；
  若异常仍返回进程身份（不失败，仅语义弱化），不阻断发布。
- [旧后门报错可读化只覆盖加载器命名空间] → 系统 API 未命中维持原错误，不影响既有诊断习惯。
- [新增符号占 `syscall.NewCallback` 槽位] → 每进程 callback 槽有限（约 2000），本次仅 +8，
  且 `beaconAPI` 表进程级只建一次，无泄漏路径。

## Migration Plan

1. 先升级监听器节点与文件节点（无契约变化，正常滚动）；重新编译部署 Windows 后门后新 API 生效。
2. 存量后门无需主动替换：遇到新 BOF 得到可读错误，主机与心跳不受影响；按需重编译即可。
3. 回滚：模板树回退即恢复 28 API 面；SDK 名单与头文件随之回退（一致性测试强制同步，不会出现
   半回滚状态）。

## Open Questions

（无）
