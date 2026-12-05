# Spec Delta

## Purpose

定义 Windows x64 后门在进程内加载 Cobalt Strike 风格 BOF（COFF 对象）的行为：对象校验、符号解析与重定位、入口调用、Beacon API 兼容、输出聚合与生命周期边界，使现成 BOF 无需落地即可在授权测试主机上运行。

## ADDED Requirements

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

加载器 MUST 向 BOF 提供 `BeaconData*`、`BeaconFormat*`、`BeaconOutput` 与 `BeaconPrintf`。`BeaconPrintf`/`BeaconFormatPrintf` SHALL 支持整数与指针变参（`%s/%d/%i/%u/%o/%x/%X/%p/%c/%%` 及长度修饰符）；浮点变参 MUST 输出“不支持”标记，`%n` MUST 被拒绝。

#### Scenario: 格式化与输出

- **WHEN** BOF 调用 `BeaconFormatAlloc/Append/Printf/ToString` 后调用 `BeaconOutput`
- **THEN** 加载器 MUST 正确拼接并收集输出
- **AND** BOF 调用 `BeaconFormatFree` 后对应缓冲区 MUST 被释放

#### Scenario: 浮点变参降级

- **WHEN** BOF 使用 `%f` 或 `%g` 格式化浮点参数
- **THEN** 输出 MUST 包含“浮点参数不支持”的标记
- **AND** 后续整数参数 MUST NOT 因浮点参数而错位丢失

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

加载器 MUST 把一次 BOF 任务的输出聚合为单条任务结果：UTF-8 输出原样，GBK/OEM 输出转 UTF-8 并回退，未知二进制输出以十六进制呈现，错误输出带错误前缀；总输出 MUST 不超过 512 KiB，超限 MUST 截断并追加提示。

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

### Requirement: 异步回调生命周期与并发

入口返回前注册的回调 SHALL 使镜像保持常驻；加载器 MUST 等待至多 60 秒聚合异步输出，超时 MUST 返回已收集输出并提示后续输出不再回传。同一后门同一时刻 MUST 只允许一个活跃 BOF，其余 BOF 任务 MUST 立即回报“另一个 BOF 正在执行”。

#### Scenario: 异步输出聚合

- **WHEN** BOF 在入口返回前注册回调，并在另一个线程中延迟输出后注销
- **THEN** 加载器 MUST 在注销前收集输出并在任务结果中返回
- **AND** MUST 保持镜像内存有效直到注销

#### Scenario: 异步超时

- **WHEN** BOF 在 60 秒内未注销回调
- **THEN** 加载器 MUST 返回已收集输出与超时提示
- **AND** MUST 允许后续 BOF 任务继续执行

#### Scenario: 并发 BOF 被拒绝

- **WHEN** 前一个 BOF 仍在执行或等待回调时收到新的 BOF 任务
- **THEN** 新任务 MUST 立即回报“另一个 BOF 正在执行，请稍后重试”
- **AND** MUST NOT 并发执行两个入口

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
