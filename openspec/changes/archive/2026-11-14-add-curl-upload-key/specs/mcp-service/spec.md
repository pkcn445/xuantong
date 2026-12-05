# Spec Delta

## ADDED Requirements

### Requirement: MCP 面可申请临时上传凭证

master MUST 提供 `file.curlkey.create`、`file.curlkey.list`、`file.curlkey.revoke` 三个工具，用于把文件节点的临时上传凭证签发给 AI 并交由目标机用 curl 直传文件。三个工具 MUST 依赖文件管理节点类型，并 MUST 只在台账中存在声明了对应操作的文件节点时出现在 `tools/list` 中。

`file.curlkey.create` 与 `file.curlkey.revoke` MUST 为常规风险档并直接执行，MUST NOT 走危险操作审批流程；`file.curlkey.list` MUST 为只读风险档。申请工具 MUST 复用控制台的权限点判定与文件节点选择口径。

凭证本体 MUST 只出现在申请工具的本次响应中，MUST NOT 写入审批记录、调用统计、执行日志或任何持久化载体；工具入参 MUST NOT 使用承载凭证本体的参数名，撤销工具 MUST 只接受非秘密的凭证标识。工具 MUST NOT 把携带凭证的完整上传地址写入执行日志。

#### Scenario: AI 申请临时上传凭证

- **WHEN** AI 以绑定账号持文件管理操作权限点的 MCP key 调用 `file.curlkey.create`
- **THEN** master 按权限点预过滤后向文件节点申请，响应携带凭证本体、凭证标识、数据面上传地址与过期时间
- **AND** 该调用不产生任何危险操作审批记录

#### Scenario: 列举凭证

- **WHEN** AI 调用 `file.curlkey.list`
- **THEN** 返回结果包含凭证标识、申请人、创建时间、过期时间与状态
- **AND** 返回结果 MUST NOT 包含凭证本体

#### Scenario: 按标识撤销凭证

- **WHEN** AI 以凭证标识调用 `file.curlkey.revoke`
- **THEN** 该凭证立即不可用，响应明确表示撤销结果
- **AND** 该调用不产生任何危险操作审批记录

#### Scenario: 节点未声明该操作时工具不出现

- **WHEN** 台账中的文件节点均未声明临时上传凭证相关操作
- **THEN** 三个工具不出现在 `tools/list` 中，直接调用返回不支持错误
