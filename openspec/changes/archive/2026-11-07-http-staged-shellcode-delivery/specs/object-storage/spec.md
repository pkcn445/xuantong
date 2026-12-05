# Spec Delta

## MODIFIED Requirements

### Requirement: trojan 与 shellcode 分区不开放给被控端

被控端拉取方向 MUST NOT 命中 trojan 分区，也 MUST NOT 命中 sync 分区；shellcode 分区 MUST 只放行常驻对象 key（stager 与 windows）或携带有效一次性 PULL 凭证的绑定对象，其余 key MUST 被拒绝；trojan 与 shellcode 分区 MUST NOT 接受被控端推送，产物由编译节点在生成时直接推入。

#### Scenario: stager 拉取常驻载荷

- **WHEN** stager 客户端按固定对象 key 请求 shellcode 分区里的载荷
- **THEN** 文件节点返回该常驻 key 的内容
- **AND** 被控端若请求 shellcode 分区里非白名单的 key，则被拒绝

#### Scenario: 凭 token 拉取 shellcode 对象

- **WHEN** 被控端携带 master 铸造的有效 PULL 凭证请求 shellcode 分区中的绑定对象
- **THEN** 文件节点按凭证绑定的对象返回内容
- **AND** 凭证消费后不可复用，源对象保留

#### Scenario: 无凭证请求非常驻 shellcode

- **WHEN** 被控端不带凭证请求 shellcode 分区中既非 stager 也非 windows 的对象
- **THEN** 文件节点拒绝该请求并返回失败语义

#### Scenario: 被控端推送 shellcode

- **WHEN** 被控端尝试向 shellcode 或 trojan 分区推送对象
- **THEN** 文件节点 MUST 拒绝，对象只能由编译节点在生成时写入
