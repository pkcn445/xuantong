# Spec Delta

## MODIFIED Requirements

### Requirement: 生成产物推送到文件节点分区且响应只带对象 key

通用 `GeneratePayload` MUST 把所有产物推送 trojan 分区并登记后门产物元数据，Windows shellcode 与 stager MUST 额外推送 shellcode 分区的常驻 key。响应 MUST 只携带对象 key、文件名、大小与摘要，MUST NOT 回传产物内容。legacy 生成接口（`GenerateTrojan`/`GenerateShellcode`）随本变更移除，MUST NOT 再作为产物来源存在。

当调用方为该次推送绑定了**非常驻**的对象 key（如注入流程绑定中转分区下的本次请求独立 key）时，产物 MUST 落在凭据绑定的那个 key 下，MUST NOT 落回常驻 key；响应中的 `shellcode_object_key` MUST 回填**本次实际落地的对象 key**，MUST NOT 回填与实际落点不符的常驻 key。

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

#### Scenario: 绑定非常驻 key 时落绑定 key 并如实回填

- **WHEN** 调用方为常驻载荷那次推送绑定了中转分区下的本次请求独立对象 key
- **THEN** 该份载荷 MUST 写入绑定的独立 key 下，MUST NOT 写入 shellcode 分区的常驻 key
- **AND** 响应中的 `shellcode_object_key` MUST 等于该独立 key

### Requirement: stager 与 windows 载荷使用固定常驻对象 key

stager 与 windows 两类载荷 MUST 使用固定的对象 key 常驻在文件节点的 shellcode 分区，其余类型 MUST 每次生成使用新的对象 key。`windows` 常驻 key MUST 保存 Windows 全量载荷，供 stager 经 `/api/v1/getcode` 拉取与 RAPI[5] 分段拉取取用；进程注入（0xB4）与进程克隆（0xA3）MUST NOT 以无凭证的 key 取用路径获得该载荷，MUST 使用本次请求专属的、绑定到中转分区独立对象 key 的一次性 PULL 凭证取用；MUST NOT 按产物台账解析常驻对象 key。`stager` 常驻 key MUST 保存 stager 加载器产物本身，MUST NOT 被 `/api/v1/getcode` 提供。stager 的可用性依赖 `windows` 常驻载荷已生成。

#### Scenario: 连续两次生成 windows 载荷

- **WHEN** master 连续两次发起 windows 类型的载荷生成请求
- **THEN** 两次响应返回同一个固定对象 key
- **AND** 第二次生成把该固定 key 下的内容替换为新的产物
- **AND** 生成 linux 类型加载器时，响应返回的是每次都不同的新对象 key

#### Scenario: 两类固定 key 的职责

- **WHEN** master 分别生成 windows 类型载荷与 stager 类型载荷
- **THEN** windows 产物 MUST 写入 `windows` 常驻 key
- **AND** stager 加载器 MUST 写入 `stager` 常驻 key
- **AND** `/api/v1/getcode` MUST 只把 `windows` 的内容交给 stager

#### Scenario: 先生成 stager 后补 windows 载荷

- **WHEN** 操作员先生成 stager、尚未生成 windows 载荷
- **THEN** stager 加载器 MUST 仍写入 `stager` 常驻 key 并可按对象 key 下载
- **AND** 在 windows 载荷生成前，`/api/v1/getcode` MUST 返回伪装 401
- **AND** 生成 windows 载荷后，同一 stager MUST 能拉取到该载荷

#### Scenario: 注入与克隆不借用常驻 key 取用

- **WHEN** master 编排进程注入或进程克隆
- **THEN** 载荷 MUST 经一次性 PULL 凭证取用
- **AND** MUST NOT 通过无凭证的常驻 key 路径取用
- **AND** MUST NOT 取用 shellcode 分区的常驻对象 key，注入 MUST NOT 覆盖 stager 的常驻载荷

### Requirement: 可注入载荷响应必须带摘要与常驻 key

通用生成返回 `artifact_role` 非空的载荷（`windows`/`stager`）时，响应 MUST 同时携带 `shellcode_object_key`、`size_bytes` 与非空 `sha256`。`shellcode_object_key` MUST 为本次实际落地的对象 key。master MUST 仅在三者齐全且该 key 合法时登记可注入产物台账；任一缺失或非法 MUST NOT 登记为可注入产物。

#### Scenario: Windows shellcode 返回可注入元信息

- **WHEN** 通用生成成功产出 Windows shellcode
- **THEN** 响应包含 `artifact_role=windows`、`shellcode_object_key=windows`、字节数与非空 SHA256

#### Scenario: 摘要缺失

- **WHEN** 响应声明了 `artifact_role` 但缺少 SHA256 或常驻 key
- **THEN** master MUST NOT 登记可注入台账
