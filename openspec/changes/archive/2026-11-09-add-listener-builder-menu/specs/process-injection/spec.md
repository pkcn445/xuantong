# Spec Delta

## ADDED Requirements

### Requirement: 通用生成路径按 artifact_role 登记产物台账

master MUST 在通用 `GeneratePayload` 成功且响应 `artifact_role` 非空时登记一条 `payload_artifact`，记录监听器、文件节点、产物类型、`shellcode_object_key` 作为对象 key、文件名、字节数、SHA256、生成人与时间。`artifact_role` 为空时 MUST NOT 登记可注入台账；role 非空但常驻 key 或 SHA256 缺失/非法时 MUST NOT 登记，并 MUST 保持 0xB4 注入 fail-closed。

#### Scenario: 通用生成 Windows shellcode 后登记

- **WHEN** master 通过通用生成成功获得 `artifact_role=windows` 的 shellcode
- **THEN** 台账写入以 `shellcode_object_key` 为对象 key 的 `windows` 记录
- **AND** 后续 0xB4 注入按监听器取到该最新记录

#### Scenario: 通用生成 stager 后登记

- **WHEN** master 通过通用生成成功获得 `artifact_role=stager` 的加载器
- **THEN** 台账写入以 `stager` 常驻 key 为对象 key 的 `stager` 记录

#### Scenario: 可注入元信息缺失

- **WHEN** 通用生成响应声明 `artifact_role` 但缺少 `shellcode_object_key` 或 SHA256
- **THEN** master MUST NOT 写入可注入台账
- **AND** 0xB4 注入 MUST 拒绝使用该次生成结果
