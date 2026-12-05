# plugin-sdk Specification

## Purpose
面向第三方插件作者的统一开发面：把 Windows BOF 与 Linux ELF 两套插件的包格式、清单、参数打包、载荷校验与打包流程收敛成 SDK 模块内的一份可导入实现，并要求平台侧只引用这一份实现，使插件包格式有唯一的事实来源。

## Requirements

### Requirement: SDK 提供统一的插件包配置模型

SDK MUST 提供覆盖 `bof`、`elf` 与 `pe` 三类插件的单一 `config.json` 模型，MUST 支持解析、规范化与序列化；平台侧（文件节点加工、master 下发）MUST 使用该模型，MUST NOT 各自维护一份私有结构。平台的接受口径 MUST 保持现状宽松：未知 `filetype` MUST 仍按普通插件受理，`pluginname` MUST 仍可不填。`filetype=pe` 的 `executor` 固定为 `pe`，`entry` 承载入口导出名（缺省 `go`），`args` 与 BOF 共用同一 manifest 模型。

#### Scenario: 平台两侧引用同一份模型

- **WHEN** 检查文件节点加工插件包与 master 解析插件清单的代码路径
- **THEN** 二者 MUST 使用 SDK 提供的同一份配置模型与解析实现
- **AND** 主仓 MUST NOT 存在第二份插件配置结构定义

#### Scenario: 未知文件类型仍按普通插件受理

- **WHEN** 一个插件包声明的 `filetype` 既不是 `bof`、`elf` 也不是 `pe`
- **THEN** 文件节点 MUST 仍按普通插件受理并登记
- **AND** 该插件包 MUST NOT 因此被拒绝

### Requirement: SDK 提供 BOF 清单与 CS bof_pack 参数打包

SDK MUST 提供 BOF 清单模型（`arch`、`entry` 与 `i/s/z/Z/b` 类型参数表）及与 Cobalt Strike `bof_pack` 兼容的参数打包器。master 下发 0xA8 的参数包 MUST 由该实现产出；插件作者 MUST 能用同一实现本地预览参数包字节，以核对 `BeaconDataParse` 的解析结果。

#### Scenario: master 下发的参数包由 SDK 打包器产出

- **WHEN** master 按 BOF 清单把操作员填写的参数打成 0xA8 第五段
- **THEN** 打出的字节 MUST 由 SDK 的打包器产出
- **AND** 主仓 MUST NOT 保留第二份 `bof_pack` 实现

#### Scenario: 参数越界被拒绝

- **WHEN** 缺少必填参数、类型不符、字符串超长或二进制超过声明上限
- **THEN** 打包器 MUST 返回可读错误并指出出错的参数名
- **AND** MUST NOT 产出截断的参数包

#### Scenario: 作者本地预览与平台下发一致

- **WHEN** 插件作者用 SDK 的打包器预览一组参数的字节
- **THEN** 该字节 MUST 与 master 对同一组参数打包的结果逐字节一致

### Requirement: SDK 提供载荷头级校验

SDK MUST 对 BOF 载荷做 COFF 头校验（架构与大小上限），对 `elf` 载荷做 ELF 头校验（magic、`e_type` 属于可执行文件或共享对象、声明架构与 `e_machine` 一致），对 `pe` 载荷做 PE 头级校验（MZ/PE32+、`Machine=0x8664`、导出表含 `entry` 声明的入口、大小不超过 32 MiB）。文件节点加工 MUST 使用该实现，MUST NOT 保留第二份校验。平台侧的校验 MUST 保持现状口径：载荷未声明架构时 MUST 只校验文件头而不据声明拒绝。

#### Scenario: 文件节点与 SDK 的校验口径一致

- **WHEN** 文件节点加工一个 ELF 插件包
- **THEN** 它 MUST 调用 SDK 提供的 ELF 校验
- **AND** 文件节点 MUST NOT 另有一份 ELF 头解析实现

#### Scenario: 声明架构与 ELF 头不符被拒

- **WHEN** 插件声明 `arch=amd64` 而载荷的 `e_machine` 是 AArch64
- **THEN** 校验 MUST 返回说明架构不符的可读错误
- **AND** 该插件 MUST NOT 被登记

#### Scenario: 未声明架构时只校验文件头

- **WHEN** 插件未声明 `arch` 且载荷是合法 ELF 可执行文件
- **THEN** 校验 MUST 通过
- **AND** MUST NOT 因缺少声明而拒绝

#### Scenario: PE 载荷头级校验

- **WHEN** `filetype=pe` 的载荷不是 x64 PE32+ 映像、超过 32 MiB 或导出表不含声明的 `entry`
- **THEN** 校验 MUST 返回点名问题（形态/大小/缺失入口）的可读错误
- **AND** 该插件 MUST NOT 被登记

### Requirement: 插件包布局与打包能力

插件包 MUST 是只含一个顶层目录的 zip，顶层目录内 MUST 含 `config.json` 与插件载荷。SDK MUST 提供把源码目录打成该布局的打包能力，MUST 与文件节点的解包约定一致：顶层目录在解包时被剥离、条目分隔符归一化为 `/`。

#### Scenario: SDK 产出的包能被文件节点加工

- **WHEN** 用 SDK 打包能力产出的插件包被文件节点加工
- **THEN** 文件节点 MUST 能在剥离顶层目录后读到 `config.json` 与载荷
- **AND** 加工 MUST 成功

#### Scenario: 载荷缺失时拒绝出包

- **WHEN** 源码目录内既没有 BOF 对象也没有可执行文件
- **THEN** 打包 MUST 返回说明缺少载荷的可读错误
- **AND** MUST NOT 产出一个会被平台拒绝的包

### Requirement: SDK 提供插件构建 CLI

SDK MUST 提供插件构建命令，接受源码目录与输出路径，校验配置与载荷后产出插件包；校验不通过 MUST 拒绝出包并给出可读原因。该命令 MUST 另提供 BOF 参数打包预览，供 C 作者核对参数字节布局。

#### Scenario: 校验失败拒绝出包

- **WHEN** 配置声明 BOF 但载荷不是合法 COFF 对象，或声明的架构与 ELF 头不符
- **THEN** 命令 MUST 以非 0 退出并说明失败原因
- **AND** MUST NOT 产出插件包

#### Scenario: 参数预览给出字节

- **WHEN** 对一组 BOF 参数执行预览
- **THEN** 命令 MUST 输出打包后的字节（十六进制）
- **AND** 该字节 MUST 与平台对同一组参数的打包结果一致

### Requirement: SDK 提供 Beacon API 头文件

SDK MUST 为 C 语言的 BOF 作者提供声明受支持 Beacon API 的头文件，含解析器数据结构、函数声明与输出回调常量。头文件声明的 API 集合 MUST 与后门加载器实际提供的集合一致，且该一致性 MUST 有可执行的校验手段守护。

#### Scenario: C 插件可直接包含头文件编译

- **WHEN** C 作者在 BOF 源码中包含 SDK 提供的头文件并用 mingw 编译
- **THEN** 编译 MUST 通过
- **AND** 作者 MUST NOT 需要手写 `__declspec(dllimport)` 声明

#### Scenario: 头文件与加载器实际提供的 API 一致

- **WHEN** 加载器增减了对外提供的 Beacon API
- **THEN** 校验 MUST 失败并指出头文件与加载器的差异
- **AND** MUST NOT 出现头文件声明了加载器不提供的函数

### Requirement: COFF 解析在全仓只有一份实现

COFF 解析（头校验、节与符号解析、重定位、数据与格式化辅助）MUST 只存在一份实现，且该实现 MUST 位于 SDK 模块内。主仓 MUST NOT 保留第二份；后门模板树中的副本 MUST 与该实现逐字节一致，并有测试守护。

#### Scenario: 主仓不再有第二份 COFF 实现

- **WHEN** 在全仓检索 COFF 解析代码
- **THEN** 主仓的共享包目录 MUST NOT 存在第二份 COFF 解析实现
- **AND** 平台侧引用 MUST 指向 SDK 内的实现

#### Scenario: 模板树副本与 SDK 实现逐字节一致

- **WHEN** 有人修改了 SDK 内的 COFF 解析实现
- **THEN** 后门模板树中未被同步的副本 MUST 被一致性测试检出
- **AND** 该测试 MUST 比较 SDK 实现与两棵 Windows 模板树的副本

### Requirement: 插件开发 SDK 可离线构建

插件开发 SDK MUST 只依赖 Go 标准库，MUST NOT 引入新的第三方依赖；MUST 在只含 SDK 目录（不含平台主仓）的环境里完成构建与测试。

#### Scenario: 离线环境构建 SDK

- **WHEN** 开发者只拿到 SDK 目录并执行构建与测试
- **THEN** 构建与测试 MUST 全部成功
- **AND** MUST NOT 需要联网拉取依赖或读取主仓源码

### Requirement: SDK 交付插件开发示例

SDK MUST 附带 BOF 与 ELF 两类插件的示例；BOF 示例 MUST 给出可复现的编译命令与产物说明，ELF 示例 MUST 给出静态编译建议。

#### Scenario: 示例可编译

- **WHEN** 在具备 mingw 的环境里构建 BOF 示例
- **THEN** MUST 产出可被平台受理的 COFF 对象与插件包
- **AND** 示例的构建参数 MUST 与规范文档一致

#### Scenario: 示例指向规范入口

- **WHEN** 插件作者阅读任一示例
- **THEN** 示例 MUST 指向 SDK 的插件开发规范文档与构建命令

### Requirement: SDK 配置模型支持插件分类声明

SDK 的统一 `config.json` 模型 MUST 增加 `category` 字段，MUST 支持解析、别名归一化与序列化；平台侧（文件节点加工、master 列表）MUST 使用 SDK 的归一化结果，MUST NOT 各自维护分类映射。平台的接受口径 MUST 保持宽松：缺分类或未知分类的插件包 MUST 仍被受理并归入 `other`，MUST NOT 因此被拒绝。

SDK 的作者侧严格校验（`pluginbuild` 出包前调用的 `Validate`）MUST 要求 `category` 显式声明且属于分类目录；缺失或非法时 MUST 拒绝出包，错误信息 MUST 列出六个规范 ID。`category` 的展示字段 MUST NOT 改变既有 `pluginname` / `filetype` / `arch` / `entry` / `args` 的语义。

#### Scenario: 平台解析与登记分类

- **WHEN** 文件节点加工一个 `category=credential_access` 的插件包
- **THEN** 文件节点 MUST 用 SDK 的解析与归一化结果登记该分类
- **AND** 主仓 MUST NOT 存在第二份分类别名映射

#### Scenario: 作者侧缺分类拒绝出包

- **WHEN** 插件作者对一个未声明 `category` 的源码目录执行 `pluginbuild build`
- **THEN** 构建 MUST 失败并提示必须声明分类
- **AND** MUST NOT 产出插件包

#### Scenario: 平台侧宽松受理

- **WHEN** 一个缺少 `category` 或声明了未知分类的存量插件包被加工
- **THEN** 文件节点 MUST 受理并登记为 `other`
- **AND** MUST NOT 返回分类相关的拒绝错误

### Requirement: SDK 提供插件分类目录与别名归一化

SDK MUST 提供分类目录与归一化函数，目录 MUST 固定为 `privilege_escalation`、`lateral_movement`、`credential_access`、`persistence`、`proxy`、`other` 六项，顺序 MUST 与《插件分类目录固定为六个互斥主分类》一致。归一化 MUST 不区分大小写、忽略首尾空白，并把 `-` / `_` / 空白分隔的写法与中文别名映射到规范 ID；无法识别时 MUST 返回空串，由调用方决定兜底为 `other`。

SDK MUST 提供按规范 ID 取中文名与目录项的访问方法，供 master 的分类目录接口与前端兜底使用。

#### Scenario: 别名归一化

- **WHEN** 传入 `PrivEsc`、`privilege-escalation`、`提权` 或 `权限提升`
- **THEN** 归一化结果 MUST 为 `privilege_escalation`

#### Scenario: 未知分类返回空串

- **WHEN** 传入目录之外的值
- **THEN** 归一化 MUST 返回空串
- **AND** 调用方 MUST 能把空串按 `other` 兜底

### Requirement: SDK 的 PE 载荷定位与构建校验

`FindPayload` 对 `filetype=pe` MUST 按声明的 `binary` → `main.dll` → `main.exe`（仅当文件头为 MZ）的顺序定位载荷。作者侧严格校验（`pluginbuild`）对 `pe` MUST 要求：插件名必填、`executor` 为 `pe`、`arch` 为 `x64` 且 manifest 合法；不满足时 MUST 拒绝出包。

#### Scenario: PE 载荷查找顺序

- **WHEN** pe 插件目录里同时存在 `main.dll` 与 COFF 对象文件
- **THEN** `FindPayload` MUST 选出 `main.dll`
- **AND** MUST NOT 把 COFF 对象当作 PE 载荷

#### Scenario: PE 出包严格校验

- **WHEN** 作者对 `filetype=pe` 但 `executor` 不为 `pe` 或 `arch` 不为 `x64` 的目录执行 pluginbuild
- **THEN** 构建 MUST 拒绝出包并给出可读原因
- **AND** MUST NOT 产出插件包
