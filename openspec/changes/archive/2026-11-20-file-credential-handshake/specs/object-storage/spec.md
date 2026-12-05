# Spec Delta

## MODIFIED Requirements

### Requirement: temp 分区中转文件取完即删

被控端从 temp 分区拉取中转文件时 MUST 以数据面握手校验其一次性拉取凭据，凭据在握手通过时即被消费；投递完成（数据全部送达被控端）后 MUST 删除该中转对象；操作员直传面凭临时访问凭证下载 temp 对象时 MUST NOT 触发删除，删除动作统一走元数据删除接口。

#### Scenario: 被控端拉取中转文件

- **WHEN** 被控端凭有效的一次性凭证经 WebSocket 拉取 temp 分区的一个中转文件并完成全部数据接收
- **THEN** 文件节点删除 temp 分区中的该对象
- **AND** 该一次性凭证在握手通过时即失效，同一凭证再次使用被拒绝

### Requirement: trojan 与 shellcode 分区不开放给被控端

被控端拉取方向 MUST NOT 命中 trojan 分区，也 MUST NOT 命中 sync 分区；shellcode 分区 MUST 只放行携带有效一次性 PULL 凭证的绑定对象，其余 key MUST 被拒绝；trojan 与 shellcode 分区 MUST NOT 接受被控端推送，产物由编译节点在生成时直接推入。常驻对象 key（stager 与 windows）的无凭据直取 MUST 只保留在 stage 分段拉取通道，MUST NOT 在 WebSocket 与 HTTP 数据面继续放行。

#### Scenario: stager 拉取常驻载荷

- **WHEN** stager 客户端经 stage 分段拉取通道按固定对象 key 请求 shellcode 分区里的载荷
- **THEN** 文件节点返回该常驻 key 的内容
- **AND** 被控端若请求 shellcode 分区里非白名单的 key，则被拒绝

#### Scenario: 凭 token 拉取 shellcode 对象

- **WHEN** 被控端携带 master 铸造的有效 PULL 凭证请求 shellcode 分区中的绑定对象
- **THEN** 文件节点按凭证绑定的对象返回内容
- **AND** 凭证消费后不可复用，源对象保留

#### Scenario: 无凭证请求非常驻 shellcode

- **WHEN** 被控端不带凭证请求 shellcode 分区中既非 stager 也非 windows 的对象
- **THEN** 文件节点拒绝该请求并返回失败语义

#### Scenario: 数据面关闭常驻 key 直取

- **WHEN** 被控端在 WebSocket 或 HTTP 数据面仅凭常驻对象 key 请求 shellcode 分区内容
- **THEN** 文件节点拒绝该请求
- **AND** 该行为 MUST NOT 影响 stage 分段拉取通道

#### Scenario: 被控端推送 shellcode

- **WHEN** 被控端尝试向 shellcode 或 trojan 分区推送对象
- **THEN** 文件节点 MUST 拒绝，对象只能由编译节点在生成时写入

## ADDED Requirements

### Requirement: plugin 分区只允许凭有效拉取凭据取用

被控端拉取插件二进制时 MUST 凭有效的拉取方向一次性凭证精确取用该凭证绑定的对象，凭证绑定的对象 MUST 由授权时确定，MUST NOT 由被控端在帧内任意指定。plugin 分区 MUST NOT 接受被控端推送；操作员向 plugin 分区上传仅限管理员角色。插件对象在被控端取走后 MUST 保持常驻，MUST NOT 随取走而删除。

#### Scenario: 凭拉取凭据取插件

- **WHEN** 管理员在控制台选择某个插件并下发加载插件任务，任务内容携带该插件的拉取凭据
- **THEN** 被控端凭该凭据完成握手后从 plugin 分区拉取到插件二进制
- **AND** 插件对象在拉取后仍然常驻

#### Scenario: 无凭据不得取插件

- **WHEN** 被控端不带有效拉取凭据请求 plugin 分区的对象
- **THEN** 文件节点拒绝该请求
- **AND** MUST NOT 按被控端声明的对象 key 直接返回内容

## REMOVED Requirements

### Requirement: plugin 分区只允许按对象 key 拉取

**Reason**: 插件拉取此前不需要任何授权凭据，只要知道对象 key 即可取用——这是文件数据面上唯一一条完全无凭据的读取路径。凭据体系统一后插件拉取纳入同一套凭据与握手规则，按对象 key 直取的路径随之取消。

**Migration**: master 编排插件加载任务前先向目标文件节点申请 plugin 分区的 PULL 凭据，并把凭据随任务内容下发；被控端凭该凭据完成握手后取用绑定的插件对象。插件对象在拉取后仍保持常驻，被控端侧无落盘要求的变化。
