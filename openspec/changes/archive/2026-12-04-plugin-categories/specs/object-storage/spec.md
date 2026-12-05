# Spec Delta

## MODIFIED Requirements

### Requirement: 插件记录保存声明架构并经元数据回传

文件节点加工插件包时 MUST 把 `config.json` 中声明的架构与分类写入插件记录，并在插件元数据列举结果的 `extra` 第 7 段回传架构、第 8 段回传分类。`extra` 的既有段位顺序 MUST 保持不变（`pluginname|filetype|executor|version|author|descript`），新段位 MUST 为 additive：未声明架构时第 7 段 MUST 为空串，未声明分类或分类未知时第 8 段 MUST 为 `other`；升级前的存量插件记录缺少第 7/8 段时列举 MUST NOT 报错。

#### Scenario: 登记时回传声明架构

- **WHEN** 管理员加工的插件包 `config.json` 声明了 `arch` 与 `category`
- **THEN** 文件节点 MUST 把架构与归一后的分类写入插件记录
- **AND** 插件元数据列举结果 `extra` 的第 7 段 MUST 为该架构、第 8 段 MUST 为该分类的规范 ID
- **AND** `extra` 的前 6 段 MUST 与既有格式一致

#### Scenario: 未声明架构时该段为空

- **WHEN** 管理员加工的插件包 `config.json` 未声明 `arch`
- **THEN** 插件记录与 `extra` 第 7 段 MUST 为空串
- **AND** 加工 MUST NOT 因此失败

#### Scenario: 未声明分类时归入 other

- **WHEN** 管理员加工的插件包 `config.json` 未声明 `category` 或声明了未知分类
- **THEN** 文件节点 MUST 受理并登记该插件
- **AND** 插件记录与 `extra` 第 8 段 MUST 为 `other`

#### Scenario: 存量插件记录缺少该段

- **WHEN** 插件元数据列举命中升级前登记的存量插件记录
- **THEN** 列举 MUST 正常返回
- **AND** `extra` 第 7 段 MUST 为空串、消费方 MUST 把第 8 段按 `other` 处理
