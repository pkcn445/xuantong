# 对象存储与元数据

## Purpose

本能力负责文件管理节点（fileworker）的对象存储与元数据：把后门产物、插件二进制、操作员上传的中转文件、操作员上传的持久文件与被控端回传文件统一收敛到 temp / sync / plugin / trojan / shellcode / file 六个逻辑分区，提供分片写入、分片读取、对象运维、元数据记账与插件加工等能力。边界在于：直传授权（一次性凭证与操作员临时访问凭证）的签发与消费由"文件直传"能力负责，本能力只约束分区内的对象存储语义、元数据模型以及元数据与对象 key 的绑定关系；用户、角色与会话域归 master 独占，文件节点不持有用户概念。

## Requirements

### Requirement: 本地存储驱动按桶分子目录落盘

本地存储驱动 MUST 把每个分区落盘为存储根目录下的同名子目录，即 `<root>/<bucket>/<key>`，存储根目录缺省为 `./data`；节点启动时 MUST 预先创建七个分区目录。

#### Scenario: 节点首次启动创建分区目录

- **WHEN** 文件节点以本地驱动启动，且存储根目录尚未创建
- **THEN** 节点在存储根目录下创建 temp、sync、plugin、trojan、shellcode、file、cred 七个子目录
- **AND** 之后写入的对象落在其所属分区的子目录内，文件名为对象 key

### Requirement: 对象 key 由服务端生成并受白名单约束

对象 key MUST 由服务端生成（UUID 或时间戳形式），不得由客户端指定；存储层 MUST 对 key 做白名单校验（首字符为字母数字，其余仅允许字母数字与点、下划线、连字符，总长不超过 128），非法 key MUST 拒绝访问，从而杜绝路径穿越。

#### Scenario: 请求携带非法对象 key

- **WHEN** 任意请求携带的对象 key 含有斜杠、空格等白名单之外的字符
- **THEN** 文件节点拒绝该请求并返回非法对象 key 的错误
- **AND** 存储根目录之外的文件不被创建或读取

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

### Requirement: 分片写入按偏移落盘并在收尾截断

对象写入 MUST 以分片流的方式接收，每个分片携带自己的偏移量；写入 MUST 按该偏移量随机落盘，允许分片乱序到达；流结束后 MUST 把对象长度精确截断到实际写入的最大偏移加长度，并回带对象所在分区、对象 key 与实际大小。

#### Scenario: 编译产物分片推送

- **WHEN** 编译节点把一个数十 MB 的后门产物按 512KB 分片推送到文件节点
- **THEN** 文件节点按各分片自带偏移写入对象，全部写入完成后把对象长度截断为实际内容长度
- **AND** 返回的对象信息中大小字段等于实际内容长度

### Requirement: 分片读取按偏移流式返回

对象读取 MUST 以分片流的方式返回：每块数据不超过 512KB，并携带其在对象中的起始偏移，末尾 MUST 标记该对象已读完；对象不存在时 MUST 返回未找到错误。

#### Scenario: 控制面取回小对象

- **WHEN** 调用方按分区与对象 key 读取一个已存在的对象
- **THEN** 文件节点连续返回多块不超过 512KB 的数据块，每块带正确的偏移
- **AND** 最后一块带读完标记，拼接后的内容与对象原始字节完全一致

### Requirement: 对象运维接口与分区用量

文件节点 MUST 提供按分区与对象 key 的对象信息查询、对象删除、分区对象列举三类运维能力，并 MUST 在节点状态中汇总七个分区的对象个数与字节数；删除 MUST 幂等（对象不存在时视为删除成功），列举 MUST 支持按前缀过滤并返回对象 key 与大小。

#### Scenario: 运维删除一个已不存在的对象

- **WHEN** 运维调用删除接口，目标对象在存储中已不存在
- **THEN** 文件节点返回删除成功，不产生错误告警
- **AND** 同分区其他对象不受影响

#### Scenario: 控制台查看文件节点状态

- **WHEN** 控制台查询文件节点状态
- **THEN** 返回的状态信息中包含七个分区各自的对象个数与字节数统计

### Requirement: temp 分区中转文件取完即删

被控端从 temp 分区拉取中转文件时 MUST 以数据面握手校验其一次性拉取凭据，凭据在握手通过时即被消费；投递完成（数据全部送达被控端）后 MUST 删除该中转对象；操作员直传面凭临时访问凭证下载 temp 对象时 MUST NOT 触发删除，删除动作统一走元数据删除接口。

#### Scenario: 被控端拉取中转文件

- **WHEN** 被控端凭有效的一次性凭证经 WebSocket 拉取 temp 分区的一个中转文件并完成全部数据接收
- **THEN** 文件节点删除 temp 分区中的该对象
- **AND** 该一次性凭证在握手通过时即失效，同一凭证再次使用被拒绝

### Requirement: sync 分区只接受被控端推送与临时上传直传

被控端推送回传文件时 MUST 强制写入 sync 分区并忽略帧内自带的分区名；推送前 MUST 校验一次性推送凭证，凭证在握手通过时即失效；对象 key MUST 由服务端生成；文件接收完整后 MUST 在 file_sync 表登记回传记录，传输不完整时 MUST 丢弃残留分片。

经临时上传凭证发起的外部直传同样 MUST 写入 sync 分区：文件节点 MUST 忽略客户端声明的分区名与对象 key，MUST 在接收完整后登记同构的 file_sync 记录（记录主键与对象 key 为两个独立标识），MUST NOT 因直传来源而为该分区另立一套元数据或另设可见性规则；两类来源的文件在回传分区列表中 MUST 完全同构，可照常下载、删除与投递到其它主机。

#### Scenario: 被控端回传主机文件

- **WHEN** 被控端凭有效的一次性推送凭证推送主机上的一个文件，且帧内声明的分区名不是 sync
- **THEN** 文件节点仍把对象写入 sync 分区
- **AND** 接收完毕后 file_sync 表新增一条回传记录，其路径字段为服务端生成的对象 key

#### Scenario: 临时上传直传落回传分区

- **WHEN** 外部目标机凭有效临时上传凭证上传一个文件，并声明了其它分区名与自定义对象 key
- **THEN** 文件节点仍把对象写入 sync 分区，路径字段为服务端生成的对象 key
- **AND** file_sync 表新增一条与被控端回传同构的回传记录，该记录在控制台回传文件列表中可照常下载、删除与投递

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

### Requirement: 存储文件分区持久化操作员上传的任意文件

文件节点 SHALL 维护 `file` 逻辑分区用于持久存放操作员上传的任意文件：该分区内的对象 SHALL 不参与「取完即删」语义，被控端凭凭证取走内容后源对象 SHALL 保留，可凭新凭证反复投递给不同主机。操作员 SHALL 能向该分区上传文件、列出该分区文件、按对象 key 下载文件；上传 SHALL 由浏览器直连文件节点完成，字节流 SHALL NOT 经过控制台。文件节点 SHALL 在该分区上维护独立的元数据，记录对象 key、展示文件名、大小、上传者与上传时间。

#### Scenario: 操作员上传任意文件到存储文件分区

- **WHEN** 操作员在控制台选择一个文件节点并上传一个文件
- **THEN** 控制台向该文件节点申请上传凭证，浏览器凭该凭证直连文件节点分片上传，文件内容不经过控制台
- **AND** 上传完成后控制台登记一条元数据，记录含对象 key、展示文件名与上传者

#### Scenario: 列出节点上的存储文件

- **WHEN** 操作员在控制台选择一个文件节点并浏览存储文件
- **THEN** 该节点返回该分区内的文件列表，含文件名、大小、上传者与上传时间
- **AND** 列表中的每一项都携带可直接用于下载与投递的对象 key

#### Scenario: 存储文件被取走后源对象保留

- **WHEN** 被控端凭有效凭证从存储文件分区取走一个文件
- **THEN** 文件节点消费该凭证，但源对象仍然保留在存储文件分区
- **AND** 同一文件可再次被投递给其他主机

#### Scenario: 删除存储文件

- **WHEN** 管理员删除存储文件分区中的一条记录
- **THEN** 文件节点删除该记录对应的存储对象与元数据记录
- **AND** 非管理员的删除请求被拒绝，对象与记录均保持不变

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

### Requirement: 元数据查询、登记与删除统一走文件节点

插件按名查询、按类型列举、元数据登记与元数据删除 MUST 由文件节点实现并经控制台代理调用；列举 MUST 覆盖回传文件、后门产物、插件与存储文件四类；列举结果 MUST 携带每条记录的对象 key，使控制台能区分记录主键与对象 key；元数据登记 SHALL 支持存储文件类型，由控制台在操作员直传完成后发起；删除元数据 MUST 连带删除其在存储中的对象；元数据删除与插件加工 MUST 统一限定管理员角色，列举对所有已登录操作员开放；后门源码包等受保护产物 MUST 拒绝删除。

#### Scenario: 操作员删除一条回传文件元数据

- **WHEN** 管理员在控制台删除一条 sync 类型的回传文件元数据记录
- **THEN** 控制台校验管理员身份后调用文件节点的元数据删除接口
- **AND** 文件节点按该记录的路径字段删除 sync 分区中的对应对象，并删除该条元数据记录
- **AND** 若操作员不是管理员，则请求被拒绝且对象与记录均保持不变

#### Scenario: 删除受保护的后门产物

- **WHEN** 管理员请求删除一份后门源码包产物
- **THEN** 文件节点拒绝该删除请求并返回不允许删除的提示
- **AND** 该产物对象与元数据记录均保持不变

#### Scenario: 列举回传文件元数据

- **WHEN** 操作员在控制台列举回传文件元数据
- **THEN** 文件节点返回的每条记录同时携带记录主键与该记录的对象 key
- **AND** 对象 key 取自该记录存放对象 key 的路径字段，不被置空

#### Scenario: 登记存储文件元数据

- **WHEN** 操作员的文件直传完成后，控制台发起存储文件元数据登记
- **THEN** 文件节点按控制台提交的对象 key 写入一条存储文件记录
- **AND** 若该对象 key 在存储中不存在，则登记被拒绝

### Requirement: 插件包加工解包并登记

插件加工 MUST 从 temp 分区取出操作员上传的插件包并解包，读取包内配置描述与插件可执行文件，把可执行文件以服务端生成的对象 key 存入 plugin 分区并写入 plugin 表；加工成功后 MUST 删除 temp 分区中的插件包原对象，加工失败时 MUST 回滚已写入 plugin 分区的对象。普通插件 MUST 继续接受 `main` 或 `main.exe`；BOF 插件 MUST 接受 `main.o`、`main.obj`、`main` 或 config.json 中 `binary` 指定的文件，并 MUST 校验 COFF Machine 为 0x8664、拒绝 MZ/BigObj/i386/ARM64 与超过 16 MiB 的对象，同时把 BOF manifest 持久化到插件记录。

当普通插件的 config.json 声明 `filetype="elf"` 时，加工 MUST 校验二进制头：MUST 含 ELF magic（`\x7fELF`），`e_type` MUST 为 `ET_EXEC` 或 `ET_DYN`（可执行文件或共享对象/PIE），MUST 拒绝 `ET_REL`、`ET_CORE` 与任何非 ELF 内容。config.json 可选声明 `arch`：为 `amd64` 时 `e_machine` MUST 为 EM_X86_64（62），为 `arm64` 时 MUST 为 EM_AARCH64（183），其它取值 MUST 拒绝加工；未声明 `arch` 时只校验 ELF 头。校验失败 MUST 返回包含具体原因的中文错误，MUST NOT 在 plugin 分区留下对象或 plugin 表记录，MUST NOT 删除 temp 分区中的插件包原对象。

#### Scenario: 管理员加工插件包

- **WHEN** 管理员上传插件包到 temp 分区后发起加工
- **THEN** 文件节点解包读取配置与可执行文件，把可执行文件存入 plugin 分区并新增一条 plugin 表记录
- **AND** temp 分区中的插件包原对象被删除

#### Scenario: 加工 BOF 插件包

- **WHEN** 管理员上传的插件包中 config.json 声明 `filetype="bof"`、`arch="x64"`，并含 `main.o`
- **THEN** 文件节点 MUST 校验 COFF 头 Machine=0x8664 后把对象存入 plugin 分区
- **AND** MUST 把 arch/entry/args 清单写入插件记录
- **AND** MUST 删除 temp 分区中的插件包原对象

#### Scenario: 拒绝非 x64 BOF 对象

- **WHEN** BOF 插件包中的对象为 i386、ARM64、BigObj、MZ 头或超过 16 MiB
- **THEN** 文件节点 MUST 拒绝加工并返回包含实际架构或对象类型的中文错误
- **AND** MUST NOT 在 plugin 分区留下对象或 plugin 表记录

#### Scenario: 加工合法 ELF 插件包

- **WHEN** 管理员上传的插件包中 config.json 声明 `filetype="elf"`，`main` 为合法 ELF 可执行文件，且可选 `arch="amd64"` 与对象架构一致
- **THEN** 文件节点 MUST 校验 ELF magic、`e_type` 与 `e_machine` 后把对象存入 plugin 分区并登记插件记录
- **AND** MUST 删除 temp 分区中的插件包原对象

#### Scenario: 拒绝非 ELF 或架构不符的插件包

- **WHEN** `filetype="elf"` 的插件包中二进制缺少 ELF magic、`e_type` 为可重定位/核心文件，或 `e_machine` 与声明的 `arch` 不一致
- **THEN** 文件节点 MUST 拒绝加工并返回包含具体原因的中文错误
- **AND** MUST NOT 在 plugin 分区留下对象或 plugin 表记录，temp 分区中的插件包原对象 MUST 保留以便操作员修正后重传

### Requirement: 插件元数据透传 BOF 清单

文件节点的插件元数据列举 MUST 在 BOF 插件项上返回规范化 manifest（arch/entry/args）；非 BOF 插件与升级前的旧记录 MUST 返回空 manifest。manifest 字段 MUST 为 additive，旧调用方忽略它时其余字段与行为 MUST 保持不变。

#### Scenario: 列举 BOF 插件返回 manifest

- **WHEN** 操作员列举某文件节点上的插件
- **THEN** BOF 插件项 MUST 携带 arch、entry 与参数清单
- **AND** 非 BOF 插件项的 manifest MUST 为空

#### Scenario: 旧插件记录兼容

- **WHEN** fileworker 升级后列举升级前登记的插件
- **THEN** manifest MUST 为空且其余元数据 MUST 保持不变
- **AND** 该插件 MUST 仍可按原有方式加载

#### Scenario: 旧调用方忽略新字段

- **WHEN** 未升级的 master 读取插件元数据
- **THEN** 它能照常解析 pluginname/filetype/executor 等既有字段
- **AND** 新增 manifest 字段 MUST NOT 改变既有字段的语义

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

### Requirement: 插件记录保存声明架构并经元数据回传

文件节点加工插件包时 MUST 把 `config.json` 中声明的架构与分类写入插件记录，并在插件元数据列举结果的 `extra` 第 7 段回传架构、第 8 段回传分类。`extra` 的既有段位顺序 MUST 保持不变（`pluginname|filetype|executor|version|author|descript`），新段位 MUST 为 additive：未声明架构时第 7 段 MUST 为空串，未声明分类或分类未知时第 8 段 MUST 为 `other`；升级前的存量插件记录缺少第 7/8 段时列举 MUST NOT 报错。

#### Scenario: 登记时回传声明架构

- **WHEN** 管理员加工的插件包 `config.json` 声明了 `arch` 与 `category`
- **THEN** 文件节点 MUST 把架构与归一后的分类写入插件记录
- **AND** 插件元数据列举结果 `extra` 的第 7 段 MUST 为该架构、第 8 段 MUST 为该分类的规范 ID
- **AND** `extra` 的前 6 段 MUST 与既有格式一致

#### Scenario: 未声明架构时该段为空

- **WHEN** 管理员加工的插件包 `config.json` 未声明 `arch`
- **THEN** 插件记录与 `extra` 第 7 段 MUST 为空串
- **AND** 加工 MUST NOT 因此失败

#### Scenario: 未声明分类时归入 other

- **WHEN** 管理员加工的插件包 `config.json` 未声明 `category` 或声明了未知分类
- **THEN** 文件节点 MUST 受理并登记该插件
- **AND** 插件记录与 `extra` 第 8 段 MUST 为 `other`

#### Scenario: 存量插件记录缺少该段

- **WHEN** 插件元数据列举命中升级前登记的存量插件记录
- **THEN** 列举 MUST 正常返回
- **AND** `extra` 第 7 段 MUST 为空串、消费方 MUST 把第 8 段按 `other` 处理

### Requirement: 注入分发物按固定前缀识别

文件节点 MUST 以对象 key 前缀 `vb-inject-` 识别注入分发物：temp 分区中 key 以该前缀开头的对象即为分发物，其余 temp 对象（插件包 staging 等）MUST NOT 被当作分发物处理。分发物的识别 MUST 只依赖对象 key，MUST NOT 依赖进程内状态或数据库记录，节点重启后 MUST 仍能识别存量分发物。

#### Scenario: 分发物与其它中转对象区分识别

- **WHEN** temp 分区中同时存在 key 以 `vb-inject-` 开头的分发物与插件包等其它中转对象
- **THEN** 文件节点 MUST 只把 `vb-inject-` 前缀的对象当作分发物
- **AND** 其它中转对象 MUST NOT 被分发物的失效或容量规则波及

#### Scenario: 节点重启后仍能识别存量分发物

- **WHEN** 文件节点重启后 temp 分区中留有上一次运行期写入的分发物
- **THEN** 文件节点 MUST 依据对象 key 前缀识别出这些分发物
- **AND** MUST 对其执行失效与容量规则

### Requirement: 注入分发物满三十分钟自动失效

temp 分区中的注入分发物自其最后修改时间起满 **30 分钟** MUST 自动失效并被清理；文件节点 MUST 以不超过 5 分钟的周期执行清扫，使实际清理时刻距失效时刻不超过该周期。分发物被取走的既有语义 MUST 保持不变：被控端取走即删，该删除 MUST 优先于时效清理。被控端仍可能持有的取件凭据 MUST NOT 因分发物被清理而成为永久挂起的任务。

#### Scenario: 未被取走的分发物到期被清理

- **WHEN** 一个注入分发物写入后满 30 分钟仍未被任何被控端取走
- **THEN** 文件节点 MUST 在清扫周期内删除该对象
- **AND** 该删除 MUST NOT 影响同分区的其它分发物

#### Scenario: 被取走的分发物立即消失

- **WHEN** 被控端凭有效凭据取走一个注入分发物并完成全部数据接收
- **THEN** 文件节点 MUST 立即删除该对象
- **AND** MUST NOT 等到 30 分钟时效清理

#### Scenario: 失效清理的日志留痕

- **WHEN** 清扫因时效到期删除一个注入分发物
- **THEN** 文件节点 MUST 在系统日志中记录该对象的 key、字节数与最后修改时间
- **AND** 该记录 MUST NOT 包含任何凭据、密钥或路由

### Requirement: 注入分发物总量封顶并从最老开始淘汰

temp 分区中的注入分发物合计字节数 MUST 不超过 **100 MiB**。新分发物落地后文件节点 MUST 重新核算该合计，超限时 MUST 按最后修改时间从最老开始淘汰分发物，直至合计回到上限以内。单份分发物自身超过上限时 MUST 照常落地并清空全部更老的分发物，节点 MUST 在系统日志中留痕。淘汰 MUST NOT 因对象仍被有效凭据绑定而跳过——被淘汰的分发物其绑定凭据 MUST 随之失效，取件 MUST 得到明确失败原因而非永久等待。

#### Scenario: 超限后淘汰最老的分发物

- **WHEN** temp 分区中的分发物合计字节数达到 100 MiB 且又有一个新分发物落地
- **THEN** 文件节点 MUST 在该分发物落地时立即重新核算合计，并从最后修改时间最老的分发物开始淘汰
- **AND** 淘汰至合计回到上限以内为止

#### Scenario: 单份分发物自身超过上限

- **WHEN** 一个新落地分发物的字节数本身已超过 100 MiB
- **THEN** 文件节点 MUST 保留该新分发物并清空全部更老的分发物
- **AND** MUST 在系统日志中记录该情况

#### Scenario: 被淘汰分发物的取件明确失败

- **WHEN** 被控端凭仍有效的凭据取一个已被容量淘汰的分发物
- **THEN** 文件节点 MUST 返回可读的失败原因
- **AND** MUST NOT 长时间挂起等待该对象出现

### Requirement: 文件节点维护七个固定逻辑分区

文件节点 MUST 维护 temp、sync、plugin、trojan、shellcode、file、cred 七个固定逻辑分区作为全部合法分区名，任何不在该清单内的分区名 MUST 被拒绝；temp 用于操作员投递给被控端的中转文件，sync 用于被控端回传文件，plugin 用于插件二进制，trojan 用于后门产物，shellcode 用于 shellcode 产物，file 用于操作员上传的任意文件，cred 用于平台级凭据本的凭据密文对象（只经控制面 RPC 读写，见 `credential-store` 能力）。

#### Scenario: 编译产物推送到 trojan 分区

- **WHEN** 编译节点把生成的后门二进制推送到文件节点
- **THEN** 文件节点把对象存入 trojan 分区，并把产物元数据登记进 trojan 表
- **AND** 若推送请求携带的分区名不在七个合法分区清单内，则请求被拒绝并返回非法分区错误
