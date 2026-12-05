# Spec Delta

## ADDED Requirements

### Requirement: 节点管理提供监听器塑形配置编辑

节点管理页对 meta_json 声明 `profile_push` 的 http 节点 MUST 提供塑形配置编辑入口:表单按影响分组(监听器响应/新载荷形态/路由形状/对称字段/策略)组织,读取走 `worker:view`、保存需要 `worker:op`。保存前前端 MUST 比对变更并把 wire_break 分组的变更以强确认弹窗列明「存量载荷将失联、需重新生成部署载荷、可回推旧值恢复」;未确认 MUST NOT 发送。保存成功 MUST 展示 worker 回执的影响分类摘要;未声明 `profile_push` 的 http 节点 MUST 只展示只读摘要与「节点未升级」提示,不下发任何请求。

#### Scenario: 编辑并保存监听器侧字段

- **WHEN** 持 worker:op 的操作员修改响应头并保存
- **THEN** 页面调用下发接口并展示「已热生效」的影响摘要
- **AND** 探活后节点摘要按新配置刷新

#### Scenario: 对称字段强确认

- **WHEN** 修改挂载前缀或信封字段并点保存
- **THEN** 页面先弹强确认,列明存量载荷失联后果
- **AND** 操作员取消时不产生任何请求

#### Scenario: 未升级节点只读

- **WHEN** 打开未声明 profile_push 的 http 节点详情
- **THEN** 只展示既有只读摘要与未升级提示
- **AND** 不出现编辑入口
