# Spec Delta

## ADDED Requirements

### Requirement: 文件节点 SDK 包声明凭据握手能力与新版规范标识

文件节点 SDK 包 MUST 以 `file/v3` 作为节点自述的规范标识，并 MUST 在 `meta_json.features` 中声明凭据握手能力特征，使 master 能据台账判定该节点支持凭据握手的数据面操作。其直传授权、操作员授权与临时上传授权三个方法 MUST 返回文件节点铸造的 32 位十六进制凭据；SDK MUST NOT 在返回值之外另行保留凭据副本，MUST NOT 对凭据做任何派生。SDK MUST NOT 保留任何由部署级秘密派生的数据面密钥能力。

#### Scenario: 文件节点 SDK 声明新版标识与能力

- **WHEN** 使用者用 `sdk/fileworker` 装配并启动一个文件节点
- **THEN** 节点自述 `kind=file`、`spec=file/v3`
- **AND** 其 `meta_json.features` 含凭据握手能力特征

#### Scenario: 授权方法返回凭据

- **WHEN** master 调用文件节点 SDK 装配的节点申请直传授权
- **THEN** 返回的凭据为 32 位十六进制字符串
- **AND** 该凭据由节点铸造并只保存在节点内存
