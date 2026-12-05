# bof-loader Specification

## Purpose

定义 Windows x64 后门在进程内加载 Cobalt Strike 风格 BOF（COFF 对象）的行为：对象校验、符号解析与重定位、入口调用、Beacon API 兼容、输出聚合与生命周期边界，使现成 BOF 无需落地即可在授权测试主机上运行。

## Requirements

### Requirement: 仅加载 Windows x64 COFF BOF

加载器 SHALL 只接受 Machine 为 0x8664 的 COFF 对象，入口符号默认 `go`；非 amd64 后门、MZ 头、BigObj、i386、ARM64 与超过大小上限的对象 MUST 在加载前拒绝并给出可读原因，MUST NOT 尝试执行。

#### Scenario: 加载 x64 COFF 并调用入口

- **WHEN** Windows amd64 后门收到一个 Machine=0x8664、入口为 `go` 的 COFF 对象
- **THEN** 加载器 MUST 完成解析、重定位并调用入口
- **AND** MUST NOT 把对象写入目标磁盘

#### Scenario: 拒绝非 x64 对象

- **WHEN** 对象为 i386、ARM64、BigObj 或带 MZ 头
- **THEN** 加载器 MUST 返回包含实际架构或对象类型的中文错误
- **AND** MUST NOT 执行对象中的任何代码

#### Scenario: 拒绝非 amd64 后门

- **WHEN** 386 或 ARM64 后门收到 BOF 任务
- **THEN** 加载器 MUST 回报“仅支持 Windows x64 后门加载 BOF”
- **AND** 后门 MUST 继续按心跳节奏运行

### Requirement: COFF 节、符号与 AMD64 重定位

加载器 SHALL 解析 COFF 头、节头、符号表、aux symbol 与字符串表，支持节符号、ABSOLUTE、DEBUG、COMMON 与 `__imp_` 导入槽；MUST 应用 ADDR64、ADDR32、ADDR32NB、REL32/REL32_1..5、SECTION、SECREL 重定位。未解析符号或未知重定位类型 MUST 报错，MUST NOT 静默写 0。

#### Scenario: 多节对象与导入槽

- **WHEN** BOF 含多个节、一个 COMMON 符号并引用 `__imp_LoadLibraryA`
- **THEN** 加载器 MUST 为 COMMON 分配零初始化内存
- **AND** MUST 为 `__imp_LoadLibraryA` 分配槽位并写入解析出的函数地址

#### Scenario: 应用常见 AMD64 重定位

- **WHEN** BOF 含 REL32、ADDR64、ADDR32NB、SECTION 与 SECREL 重定位
- **THEN** 加载器 MUST 按各自公式写入重定位结果
- **AND** MUST 使用重定位位置现有字节作为 addend

#### Scenario: 未解析符号报错

- **WHEN** BOF 引用既非 Beacon API、也非系统 DLL 导出的符号
- **THEN** 加载器 MUST 返回包含该符号名的错误
- **AND** MUST NOT 执行入口

### Requirement: 入口调用与 BOF 参数

加载器 SHALL 以 `void go(char* args, int len)` 语义调用入口，参数为 master 按 CS bof_pack 规则打包后的原始字节；空参数 MUST 以 0 长度调用。`BeaconData*` MUST 按 `{original,buffer,length,size}` 布局解析 `i/s/z/Z/b` 参数，越界时必须返回安全值而不越界读取。

#### Scenario: 默认与自定义入口

- **WHEN** 任务指定的入口为 `go` 或其它合法符号名
- **THEN** 加载器 MUST 解析该符号并以参数指针与长度调用它
- **AND** 入口不存在时 MUST 返回可读错误

#### Scenario: 解析 bof_pack 参数

- **WHEN** BOF 依次调用 `BeaconDataParse`、`BeaconDataInt`、`BeaconDataShort`、`BeaconDataExtract`
- **THEN** 返回的整数、短整型与字符串 MUST 与 master 打包的字节一致
- **AND** 剩余长度 MUST 随读取正确递减

#### Scenario: 空参数

- **WHEN** master 下发的参数段为空
- **THEN** 加载器 MUST 以参数指针 0、长度 0 调用入口
- **AND** `BeaconDataLength` MUST 返回 0

### Requirement: Beacon 数据、格式化与输出 API

加载器 MUST 向 BOF 提供 `BeaconData*`、`BeaconFormat*`、`BeaconOutput` 与 `BeaconPrintf`。`BeaconPrintf`/`BeaconFormatPrintf` SHALL 支持整数与指针变参（`%s/%d/%i/%u/%o/%x/%X/%p/%c/%%` 及长度修饰符）；宽字符串动词 MUST 按 MSVC 窄 printf 语义支持：`%S`、`%ls`、`%ws`（宽字符串，`wchar_t*`，按 UTF-16 解码为 UTF-8 输出）、`%lc`/`%wc`（宽字符），`%hs`/`%hS` MUST 按显式窄字符串处理。浮点变参 MUST 输出“不支持”标记，`%n` MUST 被拒绝。**任何**未知或不支持的转换动词 MUST 消耗一个参数位再输出“不支持”标记，后续参数 MUST NOT 因此错位。

#### Scenario: 格式化与输出

- **WHEN** BOF 调用 `BeaconFormatAlloc/Append/Printf/ToString` 后调用 `BeaconOutput`
- **THEN** 加载器 MUST 正确拼接并收集输出
- **AND** BOF 调用 `BeaconFormatFree` 后对应缓冲区 MUST 被释放

#### Scenario: 浮点变参降级

- **WHEN** BOF 使用 `%f` 或 `%g` 格式化浮点参数
- **THEN** 输出 MUST 包含“浮点参数不支持”的标记
- **AND** 后续整数参数 MUST NOT 因浮点参数而错位丢失

#### Scenario: 宽字符串动词

- **WHEN** BOF 以 `%S`、`%ls` 或 `%ws` 格式化一个 `wchar_t*` 参数（UTF-16 内容）
- **THEN** 输出 MUST 为该宽字符串按 UTF-16 解码后的 UTF-8 文本
- **AND** `%hs` MUST 仍按窄字符串读取；宽字符串动词后随的整数参数 MUST NOT 错位

#### Scenario: 未知动词消耗参数位

- **WHEN** BOF 使用加载器不认识的转换动词（如 `%q`）后跟一个 `%d` 参数
- **THEN** 未知动词处 MUST 输出“不支持”标记并消耗一个参数位
- **AND** 其后的 `%d` MUST 输出与参数顺序一致的值

### Requirement: 令牌、进程与值 API

加载器 MUST 提供 `BeaconUseToken`、`BeaconRevertToken`、`BeaconIsAdmin`、`BeaconGetSpawnTo`、`BeaconSpawnTemporaryProcess`、`BeaconInjectProcess`、`BeaconInjectTemporaryProcess`、`BeaconCleanupProcess` 与 `BeaconAddValue/GetValue/RemoveValue`。令牌冒充 MUST 作用于当前线程；值表 MUST 为进程级并以 BOF 传入的指针为准。

#### Scenario: 令牌与管理员判断

- **WHEN** BOF 调用 `BeaconUseToken`、`BeaconIsAdmin` 后调用 `BeaconRevertToken`
- **THEN** 管理员判断 MUST 基于当前线程有效令牌
- **AND** 还原后 MUST 不再保持冒充状态

#### Scenario: 进程创建与注入

- **WHEN** BOF 调用 `BeaconSpawnTemporaryProcess` 并获得进程信息
- **THEN** 加载器 MUST 创建可注入的挂起进程
- **AND** `BeaconCleanupProcess` MUST 终止进程并关闭句柄

#### Scenario: 值表跨调用保留

- **WHEN** BOF 调用 `BeaconAddValue` 写入一个键，随后在另一次读取中调用 `BeaconGetValue`
- **THEN** 加载器 MUST 返回之前写入的指针
- **AND** `BeaconRemoveValue` 后再次读取 MUST 返回空

### Requirement: 回调 API 与平台降级

加载器 MUST 提供 `BeaconRegisterCallback` 与 `BeaconUnregisterCallback`；对已注册回调的输出类型 MUST 调用回调而不是追加默认输出。平台无交互式 BOF 控制台，`CALLBACK_INTERACT` 类交互输入 MUST 降级为一次性回显，不提供输入通道。

#### Scenario: 注册回调后拦截输出

- **WHEN** BOF 为某输出类型注册回调并随后调用 `BeaconOutput`
- **THEN** 加载器 MUST 调用该回调并传入类型、数据、长度与上下文
- **AND** MUST NOT 再把该输出追加到默认结果

#### Scenario: 交互输入降级

- **WHEN** BOF 期望通过交互类型接收操作员输入
- **THEN** 加载器 MUST 不阻塞等待输入
- **AND** MUST 以一次性输出方式回报，不建立交互通道

### Requirement: 输出聚合、编码与上限

加载器 MUST 把一次 BOF 任务的输出聚合为单条任务结果：UTF-8 输出原样，GBK/OEM 输出转 UTF-8 并回退，未知二进制输出以十六进制呈现，错误输出带错误前缀；总输出 MUST 不超过 512 KiB，超限 MUST 截断并追加提示。截图回调（`CALLBACK_SCREENSHOT` 0x03）MUST 以带标记的 base64 块呈现（含字节长度，绕过文本编码转换），键击回调（`CALLBACK_KEYSTROKES` 0x04）MUST 按文本呈现；两者计入同一输出上限。

#### Scenario: 多段输出聚合

- **WHEN** BOF 连续多次调用 `BeaconOutput` 或 `BeaconPrintf`
- **THEN** 加载器 MUST 按调用顺序聚合成一条结果
- **AND** 任务 MUST 只回写一次结果

#### Scenario: 编码转换

- **WHEN** BOF 输出 GBK 中文或非 UTF-8 二进制
- **THEN** 加载器 MUST 尝试 GBK 转 UTF-8
- **AND** 无法转换时 MUST 以十六进制呈现而不是丢弃

#### Scenario: 输出超限

- **WHEN** 聚合输出超过 512 KiB
- **THEN** 加载器 MUST 截断并追加“输出超过上限”的提示
- **AND** MUST NOT 因超限导致任务无结果

#### Scenario: 截图回调呈现为 base64 标记块

- **WHEN** BOF 以 `CALLBACK_SCREENSHOT` 类型输出图片字节（PNG/JPEG）
- **THEN** 任务结果 MUST 包含 `[VB-SCREENSHOT:png-base64]` 起止标记的 base64 块并注明字节长度
- **AND** 该块 MUST 不经过 GBK/十六进制等文本转换，解码后与 BOF 输出的原始字节一致

#### Scenario: 键击回调按文本呈现

- **WHEN** BOF 以 `CALLBACK_KEYSTROKES` 类型输出击键文本
- **THEN** 加载器 MUST 按输出文本的编码规则（UTF-8 直通、GBK 回退）呈现
- **AND** MUST NOT 被当作未知二进制以十六进制呈现

### Requirement: 失败边界与信任模型

解析、内存分配、符号解析或重定位失败时，加载器 MUST 返回阶段与原因可读的错误；BOF 是操作员提供的原生代码，越界访问或坏指针导致的崩溃 MUST NOT 被承诺隔离。加载器 MUST NOT 把插件对象落盘，也 MUST NOT 在失败时回写部分执行结果。

#### Scenario: 损坏对象

- **WHEN** 对象截断、节偏移越界或符号表非法
- **THEN** 加载器 MUST 返回“BOF 加载失败：阶段：原因”
- **AND** MUST NOT 调用入口

#### Scenario: 原生崩溃不隔离

- **WHEN** BOF 访问非法地址导致进程崩溃
- **THEN** 后门进程可能直接退出
- **AND** 系统 MUST NOT 声称提供了沙箱隔离

### Requirement: 主机信息与工具 Beacon API

加载器 MUST 向 BOF 提供主机信息 API：`BeaconGetUserName`、`BeaconGetComputerName`、`BeaconGetProcessId`、`BeaconGetSessionId`、`BeaconGetNamedPipeName`，以及工具 API：`toWideChar`、`BeaconFormatInt`、`BeaconDataPtr`。签名按玄同头文件约定：字符串类 API 为 `(char *buffer, int length)` 写入调用方缓冲区并按长度截断补 NUL。BOF 引用加载器未提供的 Beacon API 符号时，MUST 返回提示需重新编译部署后门的可读错误。

#### Scenario: 直连后门读取主机信息

- **WHEN** 直连后门上的 BOF 依次调用 `BeaconGetUserName`、`BeaconGetComputerName`、`BeaconGetProcessId`、`BeaconGetSessionId`
- **THEN** 四个 API MUST 返回与该后门进程一致的用户名（SAM 风格 `域\用户`）、计算机名、PID 与会话 ID
- **AND** 缓冲区不足时 MUST 截断补 NUL，失败时返回 FALSE

#### Scenario: 冒充后用户名跟随变化

- **WHEN** 后门经 `BeaconUseToken` 或 0xB9 冒充其它身份后调用 `BeaconGetUserName`
- **THEN** 返回的 MUST 是当前线程有效令牌对应的被冒充身份
- **AND** 还原（revert）后再次调用 MUST 恢复为原进程身份

#### Scenario: 管道名按横向角色返回

- **WHEN** 横向 SMB 叶子后门调用 `BeaconGetNamedPipeName`
- **THEN** MUST 返回该叶子配置的管道地址（如 `\\.\pipe\...`）
- **AND** 直连后门调用时 MUST 返回 FALSE 且不写缓冲区

#### Scenario: 工具 API 行为

- **WHEN** BOF 调用 `BeaconDataPtr` 取指定长度原始指针、`BeaconFormatInt` 追加整数、`toWideChar` 转换 UTF-8 字符串
- **THEN** `BeaconDataPtr` MUST 返回解析器缓冲区内指针并推进游标（不拷贝）
- **AND** `BeaconFormatInt` MUST 以十进制追加；`toWideChar` MUST 按 UTF-8 口径转换并保证 NUL 结尾

#### Scenario: 旧后门加载新 BOF 的可读错误

- **WHEN** 不含新 API 的存量后门收到引用 `BeaconGetUserName` 等新符号的 BOF
- **THEN** 加载 MUST 失败并返回包含符号名与「需重新编译部署后门」提示的错误
- **AND** 后门 MUST 继续按心跳节奏运行

### Requirement: DLL$ 限定导入解析

加载器 SHALL 按 Cobalt Strike 生态约定解析 `模块名$导出名` 形态的未定义外部符号（如 `KERNEL32$CreateFileA`、`WS2_32$socket`，含 `__imp_` 前缀剥除后的形态）：模块名 MUST 大小写不敏感并自动补 `.dll` 后缀，经 `LoadLibrary` 加载后按 `GetProcAddress(导出名)` 解析；解析命中 MUST 使用与既有符号解析相同的缓存。解析顺序为：加载器内置符号 → Beacon API 表 → **DLL$ 限定名** → 栈探测/CRT 别名 → 系统 DLL 顺序搜索。限定名解析失败 MUST 返回点名模块与导出的可读错误（模块加载失败或导出不存在），MUST NOT 回落到把整串当裸符号搜索。模块加载 MUST 优先探测已加载模块（`GetModuleHandle`），未命中再 `LoadLibrary`，以缩小后续 BOF 在 loader lock 上的死锁暴露面。

#### Scenario: 加载 DLL$ 限定导入的公开 BOF

- **WHEN** BOF 引用 `KERNEL32$CreateFileA` 与 `WS2_32$socket` 等限定符号（直接引用或 `__imp_` 前缀形态）
- **THEN** 加载器 MUST 按各自模块解析出正确地址并完成重定位
- **AND** 入口 MUST 被正常调用执行

#### Scenario: 限定名解析失败点名模块

- **WHEN** BOF 引用 `NOSUCHDLL$Foo` 或 `KERNEL32$NoSuchExport`
- **THEN** 加载 MUST 失败并返回包含模块名与导出名、说明加载失败或导出不存在的错误
- **AND** MUST NOT 把 `NOSUCHDLL$Foo` 整串当裸符号在系统 DLL 顺序表里搜索

### Requirement: BOF 插件运行登记与操作员终止

加载器 MUST 维护当前 BOF/PE 插件任务的运行登记（插件编号、类型、入口符号、启动时间、执行阶段），并提供给 0xAB 插件治理任务使用：同一时刻登记条目 MUST 至多一条（单会话位），任务结束（入口正常返回且回调全部注销、失败、或被操作员终止）时 MUST 注销。

0xAB `kill` 触发终止时加载器 MUST 按执行阶段分治：

- **入口执行阶段**（入口线程未返回）：MUST 使会话过期（丢弃后续输出）并尽力**强制终止**入口线程（持有真实线程句柄执行 `TerminateThread` 并关闭句柄），终止失败 MUST 回落「放弃等待」语义；镜像内存 MUST 保持不回收，与「镜像不主动释放」的既有设计一致；回报 MUST 如实说明被终止线程若持有系统锁（loader lock、堆锁）后门可能不稳定，必要时需重启后门；
- **异步回调阶段**（入口已返回、回调未注销）：MUST 使会话过期——后续输出不再回传、会话位立即释放；BOF 自建线程没有可终止的句柄，MAY 继续运行直至后门进程退出，加载器 MUST NOT 声称能终止它们（已知限制，如实写入规范文档）。

终止后原 0xA8 任务的结果 MUST 回带终止前已收集的输出（受 512 KiB 上限约束）与「已被操作员强制终止」说明；插件正常结束时结果 SHOULD 附插件编号。终止 MUST 立即释放会话位，使后续 BOF 任务可加载。

#### Scenario: 入口阶段被操作员终止

- **WHEN** 一个 BOF 入口线程长时间未返回（如死循环），操作员下发 0xAB `kill|<编号>`
- **THEN** 加载器 MUST 使会话过期并尽力强制终止入口线程
- **AND** 原 0xA8 任务结果 MUST 回带已收集输出与终止说明，会话位 MUST 释放，后续 BOF 可加载

#### Scenario: 异步阶段被操作员终止

- **WHEN** 一个键击类 BOF 入口已返回、回调未注销并持续输出，操作员下发 0xAB `kill|<编号>`
- **THEN** 加载器 MUST 使会话过期：后续输出不再回传、会话位立即释放
- **AND** 原 0xA8 任务结果 MUST 回带终止前收集的输出
- **AND** BOF 自建线程 MAY 继续运行直至后门退出，加载器 MUST NOT 声称已终止它们

#### Scenario: 终止后可加载后续 BOF

- **WHEN** 前一个 BOF 被操作员终止（入口或异步阶段）后收到新的 BOF 任务
- **THEN** 新任务 MUST 被接受并执行
- **AND** MUST NOT 以「另一个 BOF 正在执行」拒绝

### Requirement: 异步回调生命周期与插件占用治理

入口返回前注册的回调 SHALL 使镜像保持常驻；入口正常返回且仍有回调未注销时，加载器 MUST **无限期**聚合异步输出，直到回调全部注销或该插件被 0xAB 终止——MUST NOT 设置固定注销时限。异步等待期间会话位保持占用，其余 BOF 任务 MUST 立即回报「另一个 BOF 正在执行」。同一后门同一时刻 MUST 只允许一个活跃 BOF，MUST NOT 并发执行两个入口。会话过期（被终止）后被放弃 BOF 产生的输出 MUST NOT 计入任何任务结果。

#### Scenario: 异步输出聚合

- **WHEN** BOF 在入口返回前注册回调，并在另一个线程中延迟输出后注销
- **THEN** 加载器 MUST 在注销前收集输出并在任务结果中返回
- **AND** MUST 保持镜像内存有效直到注销

#### Scenario: 异步回调不限时

- **WHEN** BOF 的回调注册后持续输出超过任意固定时长（如键击记录运行整个作业期）仍未注销
- **THEN** 加载器 MUST 继续聚合输出并保持登记，MUST NOT 因超时断掉回传
- **AND** 操作员经 0xAB 终止时才结束该任务的回传

#### Scenario: 并发 BOF 被拒绝

- **WHEN** 前一个 BOF 仍在执行或等待回调时收到新的 BOF 任务
- **THEN** 新任务 MUST 立即回报“另一个 BOF 正在执行，请稍后重试”
- **AND** MUST NOT 并发执行两个入口

#### Scenario: 操作员终止释放占用

- **WHEN** 前一个 BOF 被操作员经 0xAB 终止后收到新的 BOF 任务
- **THEN** 新任务 MUST 被接受并执行
- **AND** 被终止 BOF 的后续输出 MUST NOT 进入新任务的结果
