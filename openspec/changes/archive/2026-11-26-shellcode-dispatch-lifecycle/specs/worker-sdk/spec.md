# Spec Delta

## ADDED Requirements

### Requirement: SDK 规范载明注入分发物的生命周期与落点

`sdk/spec/rpc/fileworker.md` 的桶语义章节 MUST 载明 temp 分区注入分发物的识别前缀、30 分钟自动失效、100 MiB 合计上限与最老优先淘汰规则，与平台主仓的对象存储能力保持一致。`sdk/spec/listener-builder.md` 的产物推送语义 MUST 载明：`shellcode_credential` 绑定非常驻对象 key（注入或克隆流程）时产物 MUST 落在该绑定 key 下，`shellcode_object_key` MUST 回填本次实际落地的对象 key；该文档 MUST NOT 再把常驻对象 key 表述为注入或克隆链路的取件地址。上述规范变化 MUST 同步记录到 `sdk/CHANGELOG.md`。

#### Scenario: 文件节点 SDK 规范载明分发物生命周期

- **WHEN** 第三方实现者阅读 `sdk/spec/rpc/fileworker.md`
- **THEN** 文档 MUST 说明 temp 分区注入分发物的识别前缀、失效时长、容量上限与淘汰顺序
- **AND** 该描述 MUST 与平台主仓的对象存储能力一致

#### Scenario: 监听器 SDK 规范载明绑定 key 的落点

- **WHEN** 第三方实现者阅读 `sdk/spec/listener-builder.md` 的产物推送语义
- **THEN** 文档 MUST 说明 `shellcode_credential` 绑定非常驻 key 时产物落在该绑定 key 下
- **AND** MUST 说明响应中的 `shellcode_object_key` 回填本次实际落地的对象 key

#### Scenario: 常驻 key 不再被表述为注入取件地址

- **WHEN** 检索 `sdk/spec/listener-builder.md` 中关于常驻对象 key 的表述
- **THEN** 该文档 MUST NOT 把常驻对象 key 说成注入或克隆链路的取件地址
- **AND** 该表述 MUST 与平台主仓「注入 MUST NOT 取用常驻对象 key」的既有要求一致

#### Scenario: SDK 规范变化同步 CHANGELOG

- **WHEN** 本次规范内容落定
- **THEN** `sdk/CHANGELOG.md` MUST 记录该规范变化
- **AND** 该条目 MUST NOT 声称 RPC 方法集或 manifest 发生变化
