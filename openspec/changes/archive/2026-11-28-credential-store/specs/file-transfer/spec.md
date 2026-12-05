# file-transfer Specification（Delta）

## MODIFIED Requirements

### Requirement: 被控端拉取按桶白名单放行

被控端拉取 SHALL 受桶白名单约束而非由帧内容任意指定：中转分区、存储文件分区与插件分区 SHALL 必须携带有效的拉取方向一次性凭证，shellcode 分区 SHALL 只允许携带有效 PULL 凭证的绑定对象，回传分区、trojan 产物分区与凭据分区（cred）SHALL 拒绝被控端拉取——cred 分区不存在任何面向被控端的拉取路径，也不存在可签发给被控端的凭证形态。凭据绑定的分区 SHALL 优先于帧内声明的分区。常驻对象 key（stager 与 windows）SHALL NOT 在 WebSocket 与 HTTP 数据面被无凭据直取。

#### Scenario: 无凭证拉取中转文件

- **WHEN** 被控端不带有效一次性凭证请求拉取中转分区的文件
- **THEN** 文件节点拒绝该请求，不返回任何文件内容

#### Scenario: 拉取非常驻 shellcode

- **WHEN** 被控端不带有效凭证请求拉取 shellcode 分区中既非 stager 也非 windows 的对象
- **THEN** 文件节点拒绝该请求

#### Scenario: 凭 token 拉取 shellcode 对象

- **WHEN** 被控端携带 master 铸造的 shellcode PULL 凭证请求拉取绑定对象
- **THEN** 文件节点按凭据绑定的分区与对象返回内容
- **AND** 凭证被消费后不可复用

#### Scenario: 按对象 key 拉取插件

- **WHEN** 被控端凭插件加载任务中下发的凭据请求拉取插件分区
- **THEN** 文件节点按凭据绑定的分区与对象返回该插件二进制
- **AND** 该路径不再允许仅凭对象 key 直取

#### Scenario: 常驻 key 直取被关闭

- **WHEN** 被控端不带有效凭证仅凭 shellcode 常驻对象 key 请求拉取
- **THEN** 文件节点拒绝该请求
- **AND** 该行为 MUST NOT 影响 stage 分段拉取通道

#### Scenario: 帧内声明的分区与凭证绑定的分区不一致

- **WHEN** 拉取帧声明的分区与凭证所绑定的分区不一致
- **THEN** 文件节点按凭证绑定的分区与对象取用，帧内声明被忽略

#### Scenario: 被控端请求凭据分区对象

- **WHEN** 被控端以任何方式（含伪造帧内分区声明）请求 cred 分区中的凭据对象
- **THEN** 文件节点拒绝该请求，不返回任何内容
- **AND** 不存在可绑定 cred 分区对象的被控端拉取凭证

### Requirement: 操作员直传权限矩阵双端复核

操作员直传的分区权限 SHALL 由 master 在申请时预过滤，并由文件节点在签发时独立复核：回传分区仅开放下载、中转分区双向开放、存储文件分区双向开放、插件分区上传需持有文件管理的危险操作权限、后门产物分区与 shellcode 分区下载需持有后门生成器的危险操作权限且不开放上传、凭据分区（cred）任何方向对任何角色一律不开放——凭据本不经操作员直传面收发，唯一读写路径是控制面 RPC（见 `credential-store` 能力）。master 的预过滤 SHALL NOT 成为唯一防线——即使 master 被攻破并伪造越权申请，文件节点 SHALL 独立拒绝。文件节点的复核 SHALL 依据 master 随请求下发的调用方能力清单执行，能力清单缺失时 SHALL 回落到按角色名判定的既有规则。

面向外部目标机的临时上传凭证 SHALL 同样实行双端复核：调用方 SHALL 持有文件管理的操作权限点，master SHALL 在申请时预过滤，文件节点 SHALL 依据随请求下发的能力清单独立复核并拒绝不具备该权限点的调用方；该类凭证的签发参数 SHALL NOT 包含分区、对象 key 或方向字段，其目标分区由文件节点固定为回传分区。

#### Scenario: 非 admin 申请插件上传凭证

- **WHEN** 不具备文件管理危险操作权限的操作员申请插件分区的上传凭证
- **THEN** master 预过滤即拒绝该请求，返回无权访问

#### Scenario: 非 admin 申请 shellcode 下载凭证

- **WHEN** 不具备后门生成器危险操作权限的操作员申请 shellcode 分区的下载凭证
- **THEN** 授权被拒绝，文件节点不下发凭证

#### Scenario: master 被攻破后越权申请

- **WHEN** 被攻破的 master 以不具备相应权限的能力清单直接向文件节点申请插件分区的上传凭证
- **THEN** 文件节点按能力清单独立复核并拒绝签发

#### Scenario: 向只开放下载的分区申请上传凭证

- **WHEN** 操作员申请向回传分区、后门产物分区或 shellcode 分区上传文件
- **THEN** 授权被拒绝，文件节点不下发上传凭证

#### Scenario: 缺少操作权限的调用方申请临时上传凭证

- **WHEN** 不具备文件管理操作权限的调用方申请临时上传凭证
- **THEN** master 预过滤即拒绝该请求，文件节点不下发凭证
- **AND** 即使 master 被攻破并放行申请，文件节点按能力清单独立复核后同样拒绝签发

#### Scenario: 申请凭据分区直传凭证被拒

- **WHEN** 任意角色（含 admin）经 master 或直接向文件节点申请 cred 分区的下载或上传凭证
- **THEN** master 预过滤与文件节点独立复核双双拒绝
- **AND** 不存在目标分区为 cred 的已签发操作员凭证
