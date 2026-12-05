# bof-pe-loader Specification

## Purpose
定义 Windows x64 后门对 `filetype=pe` 插件（bof-pe：整 PE 映像，EXE 或 DLL）的进程内内存加载行为：映像校验、节映射与基址重定位、导入表解析、Beacon API 导出表覆盖、入口调用与执行治理，使 CS beacon_compatibility 形态的产物无需落盘即可在授权测试主机上运行。

## Requirements

### Requirement: 仅加载 x64 PE32+ 映像且必须导出入口

后门 MUST 只接受 Machine 为 `0x8664`、`Magic` 为 PE32+（`0x20b`）的 PE 映像（EXE 或 DLL），大小 MUST NOT 超过 32 MiB；映像 MUST 导出入口函数（缺省 `go`，0xA8 第 4 段承载该导出名）。入口签名 MUST 与 BOF 一致：`void entry(char *args, int len)`，参数为 bof_pack 打包字节。头校验失败、导出入口缺失或映像损坏时 MUST 返回阶段与原因可读的错误，MUST NOT 执行映像内任何代码，MUST NOT 落盘。

#### Scenario: 加载 PE 并调用入口

- **WHEN** Windows amd64 后门收到一个导出 `go` 的 x64 PE32+ 映像
- **THEN** 加载器 MUST 完成校验、映射、导入解析与重定位并调用 `go`
- **AND** MUST NOT 把映像写入目标磁盘

#### Scenario: 拒绝不合规映像

- **WHEN** 映像为 i386/ARM64、非 PE32+、超过 32 MiB、导出表不含指定入口或结构损坏
- **THEN** 加载 MUST 失败并返回包含实际形态或缺失项的中文错误
- **AND** MUST NOT 执行映像中的任何代码

### Requirement: 节映射、导入解析与基址重定位

加载器 MUST 按节表把各节映射到新分配的内存映像（节内存属性按 Characteristics 收紧为最小权限）、应用基址重定位表全部表项；导入表解析 MUST 复用 BOF 加载器的符号解析面（系统 DLL、`DLL$Symbol` 限定名、CRT 别名与缓存），解析失败 MUST 点名 DLL 与导出并中止加载。

#### Scenario: 映像加载后系统 API 可用

- **WHEN** PE 的导入表引用 kernel32/ntdll 等系统导出与 `KERNEL32$` 限定写法
- **THEN** 加载器 MUST 解析出正确地址并完成 IAT 填充
- **AND** 入口执行时经由 IAT 的调用 MUST 正常工作

#### Scenario: 导入解析失败中止

- **WHEN** 导入表引用不存在的 DLL 或导出
- **THEN** 加载 MUST 失败并返回点名 DLL 与导出的错误
- **AND** MUST NOT 调用入口

### Requirement: Beacon API 经导出表覆盖注入

对映像导出表中与加载器 Beacon API 同名（`Beacon*`、`toWideChar`）的导出，加载器 MUST 把该导出的地址改写为自己的实现（导出表覆盖，对齐 CS beacon_compatibility 产物形态）；未导出这些名字的映像 MUST 正常加载运行。覆盖后 BOF 侧 API 语义（数据解析、格式化、输出、回调）MUST 与 COFF BOF 完全一致。

#### Scenario: beacon_compatibility 产物直接运行

- **WHEN** PE 按 CS beacon_compatibility 模板导出 `BeaconPrintf`、`BeaconDataParse` 等占位并调用它们
- **THEN** 加载器 MUST 把这些导出覆盖为自己的实现
- **AND** 输出 MUST 经正常输出通道聚合为任务结果

#### Scenario: 不导出 Beacon API 的映像照常运行

- **WHEN** PE 只使用系统 API、不导出任何 Beacon 名字
- **THEN** 加载器 MUST 不做覆盖并正常加载执行
- **AND** MUST NOT 因缺少这些导出而拒绝加载

### Requirement: 执行治理复用 BOF 会话模型

PE 入口 MUST 在独立线程上调用并受 300 秒上限约束（超时尽力强制终止线程、失败回落放弃等待）；异步回调窗口 60 秒、输出上限 512 KiB、单后门同一时刻一个活跃插件会话、输出聚合与编码规则 MUST 与 COFF BOF 完全一致。映像内存 MUST 保持不回收（与 BOF 镜像同一设计）。

#### Scenario: PE 与 BOF 会话互斥

- **WHEN** 一个 PE 插件仍在执行时收到新的 BOF 或 PE 插件任务
- **THEN** 新任务 MUST 立即回报「另一个 BOF 正在执行，请稍后重试」
- **AND** MUST NOT 并发执行两个入口

#### Scenario: PE 入口超时被终止

- **WHEN** PE 入口 300 秒内未返回
- **THEN** 加载器 MUST 按与 BOF 相同的语义强制终止或放弃等待并回报
- **AND** 后续插件任务 MUST 仍可执行

### Requirement: 平台门控 fail-closed

master MUST 只向 `caps` 含 `bof_pe_v1` 且 `cpu=amd64` 的在线 Windows 主机下发 `filetype=pe`；主机无该 caps 时 MUST 拒绝并提示需重新编译部署后门，MUST NOT 下发任务。文件节点加工 `filetype=pe` 插件包时 MUST 按 SDK 的 PE 头级校验受理。

#### Scenario: 旧后门被拒绝

- **WHEN** 对 `caps` 不含 `bof_pe_v1` 的主机加载 pe 插件
- **THEN** master MUST 返回提示重新编译部署后门的错误
- **AND** MUST NOT 铸发凭据、MUST NOT 下发 0xA8

#### Scenario: 加工 pe 插件包

- **WHEN** 文件节点收到 `filetype=pe` 的插件包
- **THEN** 加工 MUST 按 SDK 共享实现完成 PE 头级校验并登记元数据与 manifest
- **AND** 校验失败的包 MUST 被拒绝
