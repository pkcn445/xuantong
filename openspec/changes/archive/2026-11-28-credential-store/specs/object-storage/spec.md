# object-storage Specification（Delta）

## REMOVED Requirements

### Requirement: 文件节点维护六个固定逻辑分区

（桶集合扩为七个：`cred` 凭据分区加入。原「六个固定逻辑分区」由「七个固定逻辑分区」接管，行为语义见 ADDED。）

## ADDED Requirements

### Requirement: 文件节点维护七个固定逻辑分区

文件节点 MUST 维护 temp、sync、plugin、trojan、shellcode、file、cred 七个固定逻辑分区作为全部合法分区名，任何不在该清单内的分区名 MUST 被拒绝；temp 用于操作员投递给被控端的中转文件，sync 用于被控端回传文件，plugin 用于插件二进制，trojan 用于后门产物，shellcode 用于 shellcode 产物，file 用于操作员上传的任意文件，cred 用于平台级凭据本的凭据密文对象（只经控制面 RPC 读写，见 `credential-store` 能力）。

#### Scenario: 编译产物推送到 trojan 分区

- **WHEN** 编译节点把生成的后门二进制推送到文件节点
- **THEN** 文件节点把对象存入 trojan 分区，并把产物元数据登记进 trojan 表
- **AND** 若推送请求携带的分区名不在七个合法分区清单内，则请求被拒绝并返回非法分区错误

## MODIFIED Requirements

### Requirement: 本地存储驱动按桶分子目录落盘

本地存储驱动 MUST 把每个分区落盘为存储根目录下的同名子目录，即 `<root>/<bucket>/<key>`，存储根目录缺省为 `./data`；节点启动时 MUST 预先创建七个分区目录。

#### Scenario: 节点首次启动创建分区目录

- **WHEN** 文件节点以本地驱动启动，且存储根目录尚未创建
- **THEN** 节点在存储根目录下创建 temp、sync、plugin、trojan、shellcode、file、cred 七个子目录
- **AND** 之后写入的对象落在其所属分区的子目录内，文件名为对象 key

### Requirement: 元数据以对象 key 记账并落在文件节点自有库

回传文件、插件、后门产物、存储文件与凭据本的元数据 MUST 落在文件节点自有数据库 fileworker.db 中，该库 MUST 具备 file_sync、plugin、trojan、file_store、file_cred 与 system_log 六张表；回传文件记录的路径字段、插件记录与后门产物记录的主键 MUST 存对象 key 而不是文件系统路径，因此更换对象存储后端时元数据记录无需变动。回传文件记录的记录主键与对象 key MUST 是两个相互独立的标识，记录主键 MUST NOT 被当作对象 key 用于存储寻址或凭证签发。凭据本元数据表 `file_cred` MUST NOT 存任何明文秘密或密文列——凭据密文只存在于 `cred` 桶对象（见 `credential-store` 能力）。

#### Scenario: 被控端回传文件落库

- **WHEN** 一个被控端回传文件接收完毕
- **THEN** 文件节点在 file_sync 表中写入一条记录，其路径字段存放该对象在存储中的对象 key
- **AND** 该记录不包含任何本地文件系统路径

#### Scenario: 回传文件记录的主键与对象 key 相互独立

- **WHEN** 文件节点写入一条回传文件元数据记录
- **THEN** 该记录的记录主键与存放对象 key 的路径字段是两个不同的标识
- **AND** 以记录主键去存储中查找该对象将得到不存在的结果

#### Scenario: 存储文件元数据落库

- **WHEN** 操作员上传的文件直传完成并登记元数据
- **THEN** 文件节点在 file_store 表中写入一条记录，其主键为该对象的对象 key
- **AND** 该记录同时保存展示文件名、大小、上传者与上传时间

#### Scenario: 凭据本元数据不含密文

- **WHEN** 一条凭据完成录入
- **THEN** file_cred 表中该行只含元数据字段
- **AND** 密文只存在于 cred 分区中该凭据 id 对应的对象内

### Requirement: 对象运维接口与分区用量

文件节点 MUST 提供按分区与对象 key 的对象信息查询、对象删除、分区对象列举三类运维能力，并 MUST 在节点状态中汇总七个分区的对象个数与字节数；删除 MUST 幂等（对象不存在时视为删除成功），列举 MUST 支持按前缀过滤并返回对象 key 与大小。

#### Scenario: 运维删除一个已不存在的对象

- **WHEN** 运维调用删除接口，目标对象在存储中已不存在
- **THEN** 文件节点返回删除成功，不产生错误告警
- **AND** 同分区其他对象不受影响

#### Scenario: 控制台查看文件节点状态

- **WHEN** 控制台查询文件节点状态
- **THEN** 返回的状态信息中包含七个分区各自的对象个数与字节数统计

### Requirement: 操作员直传按分区与方向执行权限矩阵

文件节点签发操作员直传凭证时 MUST 按分区与方向复核权限：sync 只允许下载、temp 允许下载与上传、file 允许下载与上传、plugin 允许下载且上传需持有文件管理的危险操作权限、trojan 与 shellcode 只允许持有后门生成器危险操作权限的调用方下载且一律不开放上传、cred 一律拒绝（任何方向、任何角色都不开放——凭据本不经数据面收发）；控制台在申请阶段 MUST 做同规则预过滤，文件节点 MUST 独立复核，越权申请 MUST 被拒绝。文件节点的复核 MUST 基于控制台随请求下发的调用方能力清单，MUST NOT 仅依据调用方自述的角色名字符串判定。

面向外部目标机的临时上传凭证不属于本矩阵：它是第三类凭证，MUST 固定只写 sync 分区，其签发方 MUST NOT 指定分区、对象 key 或方向，MUST NOT 借该凭证写入 temp、file、plugin、trojan、shellcode 或 cred 分区；其权限复核为「持有文件管理的操作权限」，与本矩阵的分区×方向判定相互独立。

#### Scenario: 非管理员申请向 plugin 分区上传

- **WHEN** 不具备文件管理危险操作权限的操作员向控制台申请向 plugin 分区上传文件的直传凭证
- **THEN** 控制台在预过滤阶段直接拒绝该请求
- **AND** 即使控制台被攻破而放行申请，文件节点的独立复核同样拒绝该凭证

#### Scenario: 操作员向存储文件分区上传

- **WHEN** 具备文件管理操作权限的操作员申请向存储文件分区上传文件的直传凭证
- **THEN** 授权被签发，文件节点按该凭证绑定的分区与对象 key 落盘
- **AND** 客户端无法借该凭证指定其他分区或其他对象 key

#### Scenario: 文件节点按能力清单而非角色名复核

- **WHEN** 文件节点收到一份随请求下发的调用方能力清单
- **THEN** 文件节点按该清单判定分区与方向的权限
- **AND** 能力清单为空时回落到按角色名判定的既有规则

#### Scenario: 临时上传凭证不开放其它分区

- **WHEN** 调用方持有临时上传凭证并尝试把对象写入 sync 以外的分区，或自行指定对象 key
- **THEN** 文件节点忽略该指定，只写入 sync 分区中服务端生成的对象 key

#### Scenario: 申请 cred 分区直传凭证被拒

- **WHEN** 任意角色的操作员申请 cred 分区的下载或上传直传凭证
- **THEN** 控制台预过滤阶段直接拒绝该请求
- **AND** 即使控制台被攻破而放行申请，文件节点的独立复核同样拒绝签发
