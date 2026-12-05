# Spec Delta

## ADDED Requirements

### Requirement: 插件元数据响应增加 BOF 清单字段

FileWorkerService 的 `ListFileMeta` 响应项 MUST 增加可选 `manifest` 字段，用于承载 BOF 插件的规范化清单（arch/entry/args）；非 BOF 插件与旧记录 MUST 返回空值。该字段 MUST 按非破坏性演进处理：方法签名、既有字段语义与其它服务行为 MUST 保持不变，旧调用方忽略该字段即可。`GetPluginMeta` 的既有契约 MUST 保持现状。

#### Scenario: 列出 BOF 插件时返回 manifest

- **WHEN** master 调用文件节点的 `ListFileMeta` 且类型为插件
- **THEN** BOF 插件项的 `manifest` MUST 包含该插件的架构、入口与参数清单
- **AND** 其 `id`/`key`/`extra` 等既有字段 MUST 与升级前一致

#### Scenario: 旧调用方解析新字段

- **WHEN** 未升级的调用方按既有字段解析 `ListFileMeta` 响应
- **THEN** 解析结果 MUST 与变更前一致
- **AND** 它 MUST 可以安全忽略 `manifest`

#### Scenario: 旧文件节点未返回 manifest

- **WHEN** master 调用未升级的 fileworker 且响应中没有 manifest
- **THEN** master MUST 把该插件视为非 BOF 或缺少清单
- **AND** 对 BOF 下发请求 MUST 明确报“文件节点未提供 manifest，请升级 fileworker”
