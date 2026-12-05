# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
