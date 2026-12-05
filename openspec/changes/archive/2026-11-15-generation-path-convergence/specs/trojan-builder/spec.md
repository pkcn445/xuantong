# Spec Delta

## MODIFIED Requirements

### Requirement: 生成产物推送到文件节点分区且响应只带对象 key

通用 `GeneratePayload` MUST 把所有产物推送 trojan 分区并登记后门产物元数据，Windows shellcode 与 stager MUST 额外推送 shellcode 分区的常驻 key。响应 MUST 只携带对象 key、文件名、大小与摘要，MUST NOT 回传产物内容。legacy 生成接口（`GenerateTrojan`/`GenerateShellcode`）随本变更移除，MUST NOT 再作为产物来源存在。

#### Scenario: 生成 shellcode 并推送

- **WHEN** master 通过 `GeneratePayload` 发起 shellcode 生成且文件节点可达
- **THEN** 产物被写入所选文件节点的 trojan 分区并登记后门产物元数据
- **AND** 同一内容写入 shellcode 分区的 `windows` 常驻 key
- **AND** 响应中只有对象 key、文件名、大小与摘要，不含产物字节与下载凭证

#### Scenario: 生成植入端二进制并推送

- **WHEN** master 通过 `GeneratePayload` 发起植入端生成且文件节点可达
- **THEN** 产物被写入所选文件节点的 trojan 分区并登记后门产物元数据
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

### Requirement: 编译能力的可观测与提示

编译能力以 `builder_v1` 特征进入台账后，控制台 MUST 在节点列表为声明该特征的监听器节点展示标识，并在后门生成器页的监听器选择处标注；生成菜单 MUST 仍是编译可用性的权威探测——特征声明只用于提前提示，MUST NOT 作为生成调用的前置阻断条件。MCP 生成类工具的描述 MUST 说明依赖具备编译能力的监听器节点。

#### Scenario: 节点列表展示编译能力

- **WHEN** 台账中某监听器节点的 features 含 `builder_v1`
- **THEN** 节点列表与后门生成器页的监听器选择处展示编译能力标识

#### Scenario: 未声明节点不阻断生成

- **WHEN** 操作员对未声明 `builder_v1` 的监听器节点拉取菜单
- **THEN** 页面照常展示菜单（缺工具链时为全禁用菜单及原因）
- **AND** 不因缺少声明而禁止选择该节点或调用生成
