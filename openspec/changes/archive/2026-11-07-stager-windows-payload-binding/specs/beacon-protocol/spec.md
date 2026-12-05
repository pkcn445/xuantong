# Spec Delta

## ADDED Requirements

### Requirement: stager 拉取常驻 Windows 载荷

文件节点的固定路径 `/api/v1/getcode` MUST 返回 `shellcode` 分区常驻 key `windows` 的内容，MUST NOT 返回常驻 key `stager`；响应 MUST 显式携带 `Content-Length` 且 MUST NOT 使用 `Transfer-Encoding: chunked`。`windows` 缺失或内容不是偶数长度 hex 时 MUST 返回伪装响应（HTTP 200 + `{code:401, message:"认证失效"}`）。`stager` 常驻 key MUST 仅保存 stager 加载器产物本身。

#### Scenario: stager 拉取全量载荷

- **WHEN** stager 以伪装 Host 请求文件节点的 `/api/v1/getcode`
- **THEN** 文件节点 MUST 返回 `shellcode/windows` 的内容
- **AND** MUST NOT 返回 `shellcode/stager` 的内容
- **AND** 响应 MUST 带 `Content-Length` 且 MUST NOT 使用 chunked

#### Scenario: windows 载荷尚未生成

- **WHEN** `shellcode/windows` 不存在或内容不是偶数长度 hex
- **THEN** 文件节点 MUST 返回 HTTP 200 与 `{code:401, message:"认证失效"}`
- **AND** MUST NOT 回退返回 `stager` key 的内容

#### Scenario: 大载荷响应

- **WHEN** `shellcode/windows` 的 hex 内容超过 2048 字节
- **THEN** 响应 MUST 仍为带 `Content-Length` 的定长响应
- **AND** stager 从响应体解析出的 hex MUST 与对象内容一致

#### Scenario: 非伪装 Host

- **WHEN** 请求的 Host 不是 `360.net`、`360.net:80` 或 `360.net:443`
- **THEN** 文件节点 MUST 返回与缺载荷相同的伪装 401 响应
- **AND** MUST NOT 读取或返回任何 shellcode 对象
