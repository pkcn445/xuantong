# Spec Delta

## MODIFIED Requirements

### Requirement: 插件包加工解包并登记

插件加工 MUST 从 temp 分区取出操作员上传的插件包并解包，读取包内配置描述与插件可执行文件，把可执行文件以服务端生成的对象 key 存入 plugin 分区并写入 plugin 表；加工成功后 MUST 删除 temp 分区中的插件包原对象，加工失败时 MUST 回滚已写入 plugin 分区的对象。普通插件 MUST 继续接受 `main` 或 `main.exe`；BOF 插件 MUST 接受 `main.o`、`main.obj`、`main` 或 config.json 中 `binary` 指定的文件，并 MUST 校验 COFF Machine 为 0x8664、拒绝 MZ/BigObj/i386/ARM64 与超过 16 MiB 的对象，同时把 BOF manifest 持久化到插件记录。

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

## ADDED Requirements

### Requirement: 插件元数据透传 BOF 清单

文件节点的插件元数据列举 MUST 在 BOF 插件项上返回规范化 manifest（arch/entry/args）；非 BOF 插件与升级前的旧记录 MUST 返回空 manifest。manifest 字段 MUST 为 additive，旧调用方忽略它时其余字段与行为 MUST 保持不变。

#### Scenario: 列举 BOF 插件返回 manifest

- **WHEN** 操作员列举某文件节点上的插件
- **THEN** BOF 插件项 MUST 携带 arch、entry 与参数清单
- **AND** 非 BOF 插件项的 manifest MUST 为空

#### Scenario: 旧插件记录兼容

- **WHEN** fileworker 升级后列举升级前登记的插件
- **THEN** manifest MUST 为空且其余元数据 MUST 保持不变
- **AND** 该插件 MUST 仍可按原有方式加载

#### Scenario: 旧调用方忽略新字段

- **WHEN** 未升级的 master 读取插件元数据
- **THEN** 它能照常解析 pluginname/filetype/executor 等既有字段
- **AND** 新增 manifest 字段 MUST NOT 改变既有字段的语义
