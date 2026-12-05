# Spec Delta

## ADDED Requirements

### Requirement: 台账透出节点能力特征供前端判定

worker 台账 MUST 随 meta_json 保存节点自述的 `features` 能力特征,并在节点列表接口对 http 节点透出 `features` 字段;刷新口径与 spec/capability_json 一致,仅在添加与探活时更新。节点列表 MUST NOT 因 features 缺失把节点判为异常;master 对依赖 features 的调用 MUST 先查台账声明,未声明时 fail-closed 并提示未升级,不发起对节点的无效调用。

#### Scenario: 探活刷新声明

- **WHEN** http 节点升级后操作员点一次探活
- **THEN** 台账 features 更新为新上报值,节点列表接口随之透出
- **AND** 前端在该节点上出现塑形配置编辑入口

#### Scenario: 未声明节点不发起调用

- **WHEN** 台账中某 http 节点的 meta_json 不含 profile_push
- **THEN** 节点列表不透出该能力,前端只展示只读摘要
- **AND** master 侧塑形接口对该节点直接返回未升级提示而不拨号
