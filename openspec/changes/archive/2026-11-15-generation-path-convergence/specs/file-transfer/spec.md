# Spec Delta

## REMOVED Requirements

### Requirement: 生成类产物随响应返回下载凭证

删除理由：legacy 生成接口（旧 `GenerateShellcode` 等）随 `generation-path-convergence` 移除，「旧接口继续携带下载凭证」失去载体；仍成立的部分（通用生成不签发凭证）由下方 ADDED requirement 以正向表述承接。

## ADDED Requirements

### Requirement: 生成响应不签发下载凭证

任何载荷生成接口 MUST NOT 在响应中返回或签发下载凭证；产物下载 SHALL 统一经文件管理与后门产物历史的 `GrantOperatorAccess` 进行，master SHALL NOT 中转产物字节流。

#### Scenario: 通用生成不返回凭证

- **WHEN** 操作员通过 `/c2/builder/generate` 生成任一载荷
- **THEN** 响应体 MUST NOT 包含 token、操作员面地址或过期时间
- **AND** master MUST NOT 在生成链路中调用 `GrantOperatorAccess`

#### Scenario: 生成失败

- **WHEN** 通用生成失败
- **THEN** master 返回失败信息且不签发任何下载凭证

#### Scenario: 产物经文件管理下载

- **WHEN** 操作员需要取回生成产物
- **THEN** 经文件管理或后门产物历史按 `GrantOperatorAccess` 签发的临时凭证直连文件节点下载
- **AND** 产物字节流不经 master
