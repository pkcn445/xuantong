# Spec Delta

## ADDED Requirements

### Requirement: profile 与握手材料在编译期写入

http_bind_worker MUST 在每次生成时把 profile、RSA 公钥、beacon salt 与 TLS pin 写入后门配置。所有写入 Go 源码的字符串 MUST 使用安全转义。数据面地址与路由 MUST 仍按请求临时写入并在编译后还原。profile 缺失或非法时 MUST 中止生成，MUST NOT 产出会在运行期静默失联的植入物。

#### Scenario: 写入完整 profile

- **WHEN** worker 使用有效 profile 生成后门
- **THEN** 生成的 `config/conf.go` MUST 包含 mount prefix、method、UA/headers、信封字段、编码、padding、状态码、TLS、RSA 公钥、beacon salt 与调度参数
- **AND** 编译产物 MUST 能使用这些字段连接控制面

#### Scenario: 字符串安全转义

- **WHEN** profile 的 UA 或请求头包含引号、反斜杠或换行
- **THEN** 生成的配置 MUST 仍是合法 Go 源码
- **AND** 编译 MUST 不因字符串注入失败

#### Scenario: 非法 profile 中止生成

- **WHEN** profile 缺少 RSA 公钥、salt、TLS pin，或字段校验失败
- **THEN** 生成请求 MUST 以失败返回并指出原因
- **AND** 产物目录中 MUST NOT 产生任何文件

#### Scenario: 数据面仍按请求切换

- **WHEN** master 先后为不同文件节点生成后门
- **THEN** 数据面地址与 RAPI[7] MUST 分别对应各自请求选择的文件节点
- **AND** 编译结束后 MUST 还原为改写前的值
