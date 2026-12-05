# credential-store Specification（Delta）

## MODIFIED Requirements

### Requirement: 控制台路由、权限与审计

master MUST 提供 `POST /api/v1/c2/cred/{list,get,put,del}`：list 需 `host:view`，get/put/del 需 `host:danger`；请求体 MUST 携带目标文件节点选择（模式对齐注入编排的显式选节点）。put/del MUST 写审计（动作 `cred_put` / `cred_del`，只记 id、username、节点名与操作人，MUST NOT 记明文或密文）；get MUST 写审计（动作 `cred_get`，只记 id、username、节点名与操作人，MUST NOT 记明文）。创建与替换凭据的响应 MUST 只回 id 与元数据。列表接口 MUST NOT 携带明文；明文 MUST 只经显式的按需查询接口提供——控制台路由 `get` 与 MCP 工具 `file.cred.get` 都一次只回一条，MUST 在该次应答后即失效（master MUST NOT 缓存、落库或写日志）。MCP 面除 `file.cred.get` 外的凭据本工具结果 MUST NOT 携带明文。

#### Scenario: 创建不回显

- **WHEN** 操作员新增凭据成功
- **THEN** 响应 MUST 只含 id 与元数据
- **AND** 列表接口与除 `file.cred.get` 外的 MCP 工具 MUST NOT 再携带该凭据的明文；明文只经显式明文查询接口按需取回

#### Scenario: 按需回显明文

- **WHEN** 具备 `host:danger` 的操作员请求显式明文查询接口并指定凭据 id
- **THEN** 接口 MUST 返回该条凭据的明文与元数据
- **AND** MUST 只返回这一条，MUST NOT 批量返回
- **AND** 审计 MUST 出现 `cred_get` 动作，内容只含 id、username、节点名，MUST NOT 含明文

#### Scenario: 缺权限不回显

- **WHEN** 不具备 `host:danger` 的账号请求显式明文查询接口
- **THEN** 接口 MUST 回权限不足（业务码 403）
- **AND** MUST NOT 触达文件节点

#### Scenario: 审计不含秘密

- **WHEN** 操作员新增或删除一条凭据
- **THEN** 执行日志 MUST 出现 `cred_put` / `cred_del` 动作，content 只含 id、用户名、节点名
- **AND** 明文与密文 MUST NOT 出现在任何持久化记录
