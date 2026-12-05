# Spec Delta

## MODIFIED Requirements

### Requirement: 生成类产物随响应返回下载凭证

legacy 生成接口（旧 `GenerateShellcode` 等）SHALL 继续在响应中携带文件节点签发的下载凭证，浏览器凭该凭证直连文件节点取回，master SHALL NOT 中转产物字节流。通用 `GeneratePayload` MUST NOT 在生成响应中返回或签发任何下载凭证，其产物 SHALL 通过文件管理与后门产物历史的 `GrantOperatorAccess` 下载。

#### Scenario: 生成 shellcode 产物

- **WHEN** admin 通过旧接口请求生成 shellcode 产物
- **THEN** 响应体携带文件名、下载凭证、文件节点操作员面地址与过期时间
- **AND** 浏览器凭该凭证直连文件节点取回产物

#### Scenario: 通用生成不返回凭证

- **WHEN** 操作员通过 `/c2/builder/generate` 生成任一载荷
- **THEN** 响应体 MUST NOT 包含 token、操作员面地址或过期时间
- **AND** master MUST NOT 在生成链路中调用 `GrantOperatorAccess`

#### Scenario: 生成失败

- **WHEN** 通用生成失败
- **THEN** master 返回失败信息且不签发任何下载凭证
