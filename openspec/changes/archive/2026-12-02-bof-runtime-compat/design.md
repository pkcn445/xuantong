# Design

## 取舍与约束

### 1. printf 动词按 MSVC 窄 printf 语义

选 MSVC 而不是 C99/POSIX：BOF 在 Windows 上以 mingw/MSVC 编译，`%S` 在 MSVC 窄函数里的含义就是宽字符串、`%hs` 是显式窄串——CS 生态 BOF 按 MSVCRT 行为写代码。具体映射：`s`（无/`h`/`hh` 修饰）窄串、（`l`/`w`/`ll`）宽串；`S` 与 `s` 相反（默认宽、`h` 显式窄）；`c` 带 `l`/`w` 为宽字符。长度修饰解析新增 `w`（MS 扩展，`%ws`/`%wc`），它现在不是修饰符、会被当成动词落进 default 分支。

**未知动词消耗参数位**与浮点分支同策略（`format.go` 注释已写明理由）：varargs 没有类型信息，不消耗一个槽位，后续参数全体错位——错位的整数/指针比一个“不支持”标记有害得多。

**宽串读取走新回调参数**：`FormatPrintf` 增加 `readWide func(uintptr, int) string`。备选是改成 Reader 接口——为一个参数引入接口是过度设计；直接加参最直白。代价是 SDK 公开 API 签名变更（Breaking，`sdk/CHANGELOG.md` 记录），调用方只有两棵模板树的 `cbPrintf`/`cbFormatPrintf` 与测试。Windows 侧 `wString` 读 UTF-16LE NUL 结尾、`utf16.Decode` 转 UTF-8；宽度/精度语义沿用现有 `%s` 处理（按字节计、上限钳制）。输出通道无需改动：UTF-8 文本在 `Output.Render` 里直通。

### 2. 超时线程回收：DuplicateHandle + TerminateThread，而非原生线程蹦床

现状入口跑在 Go 锁定线程（goroutine + `LockOSThread`）上。两个候选：

- **A（采纳）**：goroutine 内 `DuplicateHandle(GetCurrentThread())` 拿真实句柄交给等待方；超时方 `TerminateThread`。改动最小；冒充（`applyImpersonation`）与 TLS 绑定逻辑原样保留。
- **B（否决）**：`CreateThread` 起原生线程 + 手写蹦床（`mov rcx,[rdx]; mov rdx,[rdx+8]; jmp entry`）再原生实现 SetThreadToken/TlsSetValue——蹦床要把冒充与 TLS 都在汇编里做，复杂度高一个数量级，且换来的是同等级的终止风险。

**风险如实入档**：`TerminateThread` 杀的是 Go 运行时线程——该线程处于 `SyscallN` 阻塞态（等价 blocked-in-syscall 的 M），运行时通常可容忍其消失；被杀线程持有的 loader lock/堆锁**不会被释放**，该极端场景仍需重启后门。这与 CS 生态同类实现（Sliver/BRut 的 thread kill）风险同级，回报文案必须写明。终止失败（句柄无效等罕见路径）回落现行「放弃等待」，不重试。

**会话占用后移**：`beginSession` 从 Run 开头移到绑定/重定位完成后。可观察的差异：加载阶段（解析/分配/绑定）不再占用会话位，两个 BOF 任务紧邻下发时，第二个的「另一个 BOF 正在执行」错误会晚一拍出现（在入口前才判）——行为更准确，不是回归。加载阶段自身死锁（理论上 `LoadLibraryA` 卡 loader lock）无法自救，但 `loadDLL` 改 `GetModuleHandleA` 优先后，系统 DLL 命中路径完全不取 loader lock，把暴露面压到「首次加载表外 DLL」。

镜像内存维持不回收（既有设计：BOF 自建线程可能仍引用镜像）。超时终止成功后同样不释放镜像——无法确认没有幸存线程引用它。

### 3. DLL$ 限定名：首 `$` 切分、不回落

- **切分取首个 `$`**：模块名（`KERNEL32`、`WTSAPI32`）不含 `$`，导出名理论上可含但实际不会；多 `$` 取首个保证模块段干净。
- **不回落裸名搜索**：CS 语义就是限定解析；回落会把 `NOSUCHDLL$Foo` 这种拼写错误伪装成「系统 DLL 里也找不到」的模糊错误，且额外付出 32 个 DLL 的 GetProcAddress 试探。错误信息必须点名 `模块加载失败` 还是 `导出不存在`。
- **解析顺序插在 Beacon API 表之后**：限定名是显式意图，优先于 chkstk/CRT 别名/顺序搜索；`Beacon*` 仍最先（加载器自有命名空间）。
- **纯函数 `SplitQualified` 放 `sdk/bof`**（而非 Windows 专属文件）：bofcheck 在 Linux 上要复用它做限定导入预检，且纯逻辑可单测；作为 shared 文件加入 `bof_sync_test` 清单、三处逐字节同步。
- **模块探测**：`GetModuleHandleA` 优先、未命中再 `LoadLibraryA`——对已加载 DLL 零 loader lock；DLL$ 分支与既有 32-DLL 顺序搜索共用这一路径与缓存表。

### 4. 副本同步是硬约束

`sdk/bof` 的 5 个 shared 文件 + 新增 `qualname.go` 必须逐字节同步到两棵 Windows 树；Windows 专属文件两树逐字节一致。`bof_sync_test.go` 的 shared 清单要加新文件；`plugin.go` 的 BOF 分支断言不受影响。纯逻辑测试只放 `sdk/bof`（模板树不带 `_test`）。

## Non-Goals

- 浮点变参（XMM 寄存器取不到，保留标记降级）。
- i386/ARM64 BOF 支持。
- `TerminateThread` 后系统锁残留的自愈或检测（无法可靠实现，回报文案兜底）。
- BOF 镜像/参数缓冲的主动释放（维持既有设计）。
- 按 `#序号` 导入（`GetProcAddress` 序数形态）——CS 生态 BOF 不用。
- PE 整映像加载（bof-pe）——独立变更 `plugin-pe-load` 处理。
