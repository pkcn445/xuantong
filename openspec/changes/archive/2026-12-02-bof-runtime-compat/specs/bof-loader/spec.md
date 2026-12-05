# Spec Delta

## MODIFIED Requirements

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

### Requirement: BOF 入口调用必须有时间上限

加载器 MUST 在调用 BOF 入口时设置时间上限（默认 300 秒），并在独立于主流程的线程上调用入口。超过上限时加载器 MUST 丢弃该 BOF 后续产生的输出、MUST 回报包含超时原因与上限值的结果，MUST NOT 让任务永久挂起。超时后加载器 MUST 尽力**强制终止**入口线程（持有真实线程句柄执行终止并关闭句柄），使线程不再占用进程资源；终止失败时 MUST 回落“放弃等待”语义。镜像内存 MUST 保持不回收，与「镜像不主动释放」的既有设计一致。终止入口线程的回报 MUST 如实说明：被终止线程若持有系统锁（loader lock、堆锁），后门进程可能不稳定，必要时需重启后门。会话占用 MUST 在符号绑定与重定位全部完成后才建立，加载阶段的任何失败或卡死 MUST NOT 长期占用「另一个 BOF 正在执行」的会话位。

#### Scenario: 入口超时被放弃

- **WHEN** BOF 入口在时间上限内未返回
- **THEN** 加载器 MUST 结束该任务并回报包含超时原因与上限值的结果
- **AND** MUST 尽力强制终止入口线程；无法终止时 MUST 回落放弃等待并在结果中如实说明
- **AND** 该 BOF 之后产生的输出 MUST 被丢弃，MUST NOT 计入后续任务的结果

#### Scenario: 超时后仍可执行后续 BOF

- **WHEN** 某个 BOF 入口超时被终止或放弃后收到新的 BOF 任务
- **THEN** 加载器 MUST 接受并执行新的 BOF 任务
- **AND** MUST NOT 继续以「另一个 BOF 正在执行」拒绝后续任务

## ADDED Requirements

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
