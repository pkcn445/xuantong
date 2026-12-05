# Spec Delta

## MODIFIED Requirements

### Requirement: 生成产物推送到文件节点分区且响应只带对象 key

http_bind_worker 的 legacy 生成接口 MUST 保持原语义：植入端二进制推送 trojan 分区并登记木马元数据，shellcode 与加载器推送 shellcode 分区。通用 `GeneratePayload` MUST 把所有产物推送 trojan 分区并登记后门产物元数据，Windows shellcode 与 stager MUST 额外推送 shellcode 分区的常驻 key。两类响应 MUST 只携带对象 key、文件名、大小与摘要，MUST NOT 回传产物内容。

#### Scenario: 生成 shellcode 并推送

- **WHEN** master 通过旧 `GenerateShellcode` 发起 shellcode 生成且文件节点可达
- **THEN** 产物被写入所选文件节点的 shellcode 分区
- **AND** 响应中只有生成结果、文件名与对象 key，不含产物字节

#### Scenario: 生成植入端二进制并推送

- **WHEN** master 通过旧 `GenerateTrojan` 发起植入端生成且文件节点可达
- **THEN** 产物被写入所选文件节点的 trojan 分区并登记木马元数据
- **AND** 响应中只有对象 key、文件名与体积，推送成功后本地产物文件被删除

#### Scenario: 通用生成 Windows shellcode

- **WHEN** master 通过 `GeneratePayload` 生成 Windows shellcode
- **THEN** 产物写入 trojan 分区并登记后门产物元数据
- **AND** 同一内容写入 shellcode 分区的 `windows` 常驻 key
- **AND** 响应只含对象 key、文件名、大小与摘要，不含下载凭证

#### Scenario: 通用生成 Linux 加载器

- **WHEN** master 通过 `GeneratePayload` 生成 Linux 加载器
- **THEN** 产物只写入 trojan 分区并登记后门产物元数据
- **AND** 不写入 shellcode 分区

## ADDED Requirements

### Requirement: http_bind_worker 按标准菜单键分派内置载荷

http_bind_worker MUST 按 `payload` 菜单键分派内置生成能力：`trojan` 走模板编译，`windows_shellcode`/`stager`/`linux_loader` 走对应 shellcode/加载器构建；目标系统/架构与载荷不匹配时 MUST 返回失败且不产生产物。编译仍 MUST 串行化，并按请求临时写入控制面/数据面配置后还原。

#### Scenario: 生成内置木马

- **WHEN** 请求 payload=`trojan` 且 os/arch 合法
- **THEN** 按既有模板编译流程产出可执行文件

#### Scenario: 生成不匹配的载荷

- **WHEN** 请求 payload=`linux_loader` 但目标系统为 windows
- **THEN** 请求以失败返回且不产生任何产物

### Requirement: 可注入载荷响应必须带摘要与常驻 key

通用生成返回 `artifact_role` 非空的载荷（`windows`/`stager`）时，响应 MUST 同时携带 `shellcode_object_key`、`size_bytes` 与非空 `sha256`。master MUST 仅在三者齐全且常驻 key 合法时登记可注入产物台账；任一缺失或非法 MUST NOT 登记为可注入产物，0xB4 注入 MUST 继续 fail-closed。

#### Scenario: Windows shellcode 返回可注入元信息

- **WHEN** 通用生成成功产出 Windows shellcode
- **THEN** 响应包含 `artifact_role=windows`、`shellcode_object_key=windows`、字节数与非空 SHA256

#### Scenario: 摘要缺失

- **WHEN** 响应声明了 `artifact_role` 但缺少 SHA256 或常驻 key
- **THEN** master MUST NOT 登记可注入台账
- **AND** 后续 0xB4 注入 MUST 拒绝该监听器
