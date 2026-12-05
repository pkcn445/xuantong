# Spec Delta

## MODIFIED Requirements

### Requirement: 插件包加工解包并登记

插件加工 MUST 从 temp 分区取出操作员上传的插件包并解包，读取包内配置描述与插件可执行文件，把可执行文件以服务端生成的对象 key 存入 plugin 分区并写入 plugin 表；加工成功后 MUST 删除 temp 分区中的插件包原对象，加工失败时 MUST 回滚已写入 plugin 分区的对象。普通插件 MUST 继续接受 `main` 或 `main.exe`；BOF 插件 MUST 接受 `main.o`、`main.obj`、`main` 或 config.json 中 `binary` 指定的文件，并 MUST 校验 COFF Machine 为 0x8664、拒绝 MZ/BigObj/i386/ARM64 与超过 16 MiB 的对象，同时把 BOF manifest 持久化到插件记录。

当普通插件的 config.json 声明 `filetype="elf"` 时，加工 MUST 校验二进制头：MUST 含 ELF magic（`\x7fELF`），`e_type` MUST 为 `ET_EXEC` 或 `ET_DYN`（可执行文件或共享对象/PIE），MUST 拒绝 `ET_REL`、`ET_CORE` 与任何非 ELF 内容。config.json 可选声明 `arch`：为 `amd64` 时 `e_machine` MUST 为 EM_X86_64（62），为 `arm64` 时 MUST 为 EM_AARCH64（183），其它取值 MUST 拒绝加工；未声明 `arch` 时只校验 ELF 头。校验失败 MUST 返回包含具体原因的中文错误，MUST NOT 在 plugin 分区留下对象或 plugin 表记录，MUST NOT 删除 temp 分区中的插件包原对象。

#### Scenario: 管理员加工插件包

- **WHEN** 管理员上传插件包到 temp 分区后发起加工
- **THEN** 文件节点解包读取配置与可执行文件，把可执行文件存入 plugin 分区并新增一条 plugin 表记录
- **AND** temp 分区中的插件包原对象被删除

#### Scenario: 加工 BOF 插件包

- **WHEN** 管理员上传的插件包中 config.json 声明 `filetype="bof"`、`arch="x64"`，并含 `main.o`
- **THEN** 文件节点 MUST 校验 COFF 头 Machine=0x8664 后把对象存入 plugin 分区
- **AND** MUST 把 arch/entry/args 清单写入插件记录
- **AND** MUST 删除 temp 分区中的插件包原对象

#### Scenario: 拒绝非 x64 BOF 对象

- **WHEN** BOF 插件包中的对象为 i386、ARM64、BigObj、MZ 头或超过 16 MiB
- **THEN** 文件节点 MUST 拒绝加工并返回包含实际架构或对象类型的中文错误
- **AND** MUST NOT 在 plugin 分区留下对象或 plugin 表记录

#### Scenario: 加工合法 ELF 插件包

- **WHEN** 管理员上传的插件包中 config.json 声明 `filetype="elf"`，`main` 为合法 ELF 可执行文件，且可选 `arch="amd64"` 与对象架构一致
- **THEN** 文件节点 MUST 校验 ELF magic、`e_type` 与 `e_machine` 后把对象存入 plugin 分区并登记插件记录
- **AND** MUST 删除 temp 分区中的插件包原对象

#### Scenario: 拒绝非 ELF 或架构不符的插件包

- **WHEN** `filetype="elf"` 的插件包中二进制缺少 ELF magic、`e_type` 为可重定位/核心文件，或 `e_machine` 与声明的 `arch` 不一致
- **THEN** 文件节点 MUST 拒绝加工并返回包含具体原因的中文错误
- **AND** MUST NOT 在 plugin 分区留下对象或 plugin 表记录，temp 分区中的插件包原对象 MUST 保留以便操作员修正后重传
