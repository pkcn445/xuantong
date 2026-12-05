# Spec Delta

## ADDED Requirements

### Requirement: 节点台账持久化并透出状态详情

master MUST 在添加节点或按需探活成功时，把该节点 `GetStatus` 返回的 `detail_json` 一并持久化到台账；节点列表 MUST 返回最近一次持久化的 `detail_json`，从未取得时 MUST 返回空对象；master MUST 把 `detail_json` 作为不透明 JSON 原样透出，MUST NOT 依赖其内部字段做调度或路由决策。

#### Scenario: 添加节点时保存状态详情

- **WHEN** 操作员添加一个节点且该节点在 `GetStatus` 中返回了 `detail_json`
- **THEN** master 把该 JSON 与节点台账一并保存，节点列表可返回同一内容

#### Scenario: 探活刷新状态详情

- **WHEN** 操作员对已添加节点执行按需探活且节点返回了新的 `detail_json`
- **THEN** master 用新内容覆盖台账中的旧状态详情

#### Scenario: 旧台账缺少状态详情

- **WHEN** 节点列表读取一条在本能力上线前添加、没有 `detail_json` 的台账记录
- **THEN** master 返回空对象而不是报错，节点仍可正常展示与调用

### Requirement: 添加节点可携带备注

添加节点请求 MAY 携带备注；master MUST 在校验通过后把非空备注写入台账；对同一类型与实例名的节点重新添加时，非空备注 MUST 覆盖旧备注，空备注 MUST 保留台账中已有备注，MUST NOT 因重新添加而清空人工标注。

#### Scenario: 添加节点时填写备注

- **WHEN** 操作员添加节点并填写备注
- **THEN** master 在台账中保存该备注，节点列表返回同一内容

#### Scenario: 重新添加节点未填写备注

- **WHEN** 操作员对已存在节点重新添加且未填写备注
- **THEN** 台账中的原备注保持不变

#### Scenario: 重新添加节点填写新备注

- **WHEN** 操作员对已存在节点重新添加并填写了新备注
- **THEN** 台账中的备注被更新为新内容

### Requirement: 节点列表不回显接入密钥

节点列表、探活与节点详情响应 MUST NOT 以明文、掩码或片段形式返回接入密钥；接入密钥 MUST 只在 master 内部解密后用于拨号，MUST NOT 出现在任何面向浏览器的响应中。

#### Scenario: 查询节点列表

- **WHEN** 操作员请求节点列表
- **THEN** 响应只包含节点名、类型、地址、规范标识、版本、在线状态、时间与备注等字段，不包含接入密钥

#### Scenario: 探活节点

- **WHEN** 操作员请求对某节点执行按需探活
- **THEN** 响应返回节点自述状态，不包含接入密钥或其片段
