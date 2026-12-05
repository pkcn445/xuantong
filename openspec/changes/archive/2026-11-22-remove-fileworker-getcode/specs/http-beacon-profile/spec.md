# Spec Delta

## MODIFIED Requirements

### Requirement: profile 在编译期写入后门配置

Builder MUST 在编译期把 profile、RSA 公钥、beacon salt 与 TLS pin 写入后门配置。所有写入 Go 源码的字符串 MUST 使用安全转义。四棵 Go 模板树 MUST 保持 profile、加密与控制面共享文件一致；C stager MUST NOT 读取或应用控制面 profile，其载荷拉取 MUST 只使用 fileworker 数据面的 RAPI[5] 路由，MUST NOT 依赖任何固定路径回退。

#### Scenario: 生成配置安全转义

- **WHEN** profile 的 User-Agent 或请求头包含引号、反斜杠或换行
- **THEN** 生成的 `config/conf.go` MUST 仍是合法 Go 源码
- **AND** 编译 MUST 不因字符串注入失败

#### Scenario: 四棵模板树一致

- **WHEN** 比较 Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵树
- **THEN** 新增的 profile/加密共享文件 MUST 按约定逐字节一致
- **AND** profile 配置字段与默认值 MUST 保持同形

#### Scenario: C stager 不应用控制面 profile

- **WHEN** 控制面 profile 启用 TLS 或自定义前缀
- **THEN** C stager 生成 MUST 仍使用 fileworker 数据面地址与 RAPI[5] 路由
- **AND** MUST NOT 把控制面 profile 写入 C 源码
- **AND** MUST NOT 内置任何固定路径的载荷拉取回退
