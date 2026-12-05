# Spec Delta

## ADDED Requirements

### Requirement: 文件面使用统一帧协议且两种传输共用同一编解码

文件节点与被控端之间的文件收发 MUST 使用同一套帧协议：帧由长度前缀、加密载荷与被加密的帧头组成，帧头承载帧类型、分片序号、字节偏移、分片长度、总长度与展示名。HTTP 与 WebSocket 两种传输 MUST 复用同一套帧编解码与同一套帧类型词汇，MUST NOT 各自维护一份帧结构或一份握手实现。帧头 MUST 与分片数据一同被加密，MUST NOT 在链路上以明文暴露偏移、长度或文件名。

#### Scenario: 两种传输的帧结构一致

- **WHEN** 操作员分别用 HTTP 与 WebSocket 传输投递同一个文件
- **THEN** 两条链路上的帧 MUST 由同一套编解码产出与解析
- **AND** MUST NOT 存在两套并行的帧结构定义

#### Scenario: 帧头被加密

- **WHEN** 一条携带文件名的数据帧出现在链路上
- **THEN** 帧头内容 MUST 不可从密文外直接读出
- **AND** 接收端 MUST 在解密后才能得到偏移、长度与文件名

#### Scenario: 旧帧结构不再被接受

- **WHEN** 一条按旧帧结构编码的请求到达文件节点
- **THEN** 文件节点 MUST 拒绝该请求并给出可读原因
- **AND** MUST NOT 按旧帧结构解析继续处理

### Requirement: 文件面线上包大小按传输分别设限

文件面的线上包大小 MUST 有上限：HTTP 传输的每个包 MUST NOT 超过 512 KiB，WebSocket 传输的每条消息 MUST NOT 超过 1 MiB。发送方 MUST 按上限减去协议开销后的块长切分原始数据。接收端 MUST 拒绝超过上限的包并给出可读原因，MUST NOT 接收超限数据。

#### Scenario: HTTP 包超限被拒

- **WHEN** 一个超过 512 KiB 的 HTTP 数据面请求到达文件节点
- **THEN** 文件节点 MUST 拒绝该请求并回报体积超限
- **AND** MUST NOT 读取或写入其内容

#### Scenario: WebSocket 消息超限被断连

- **WHEN** 被控端在文件通道上发送超过 1 MiB 的消息
- **THEN** 文件节点 MUST 终止该连接
- **AND** MUST NOT 把超限消息当作有效数据帧处理

#### Scenario: 分片按传输块长切分

- **WHEN** 被控端推送一个大于单个分片的文件
- **THEN** 每一片 MUST 不超过该传输的包大小上限
- **AND** 全部字节 MUST 无重复、无遗漏地送达

### Requirement: 文件面写入按帧内偏移定位且重传幂等

文件节点写入对象时 MUST 按帧内声明的字节偏移定位，MUST NOT 依赖「发送方分片长度等于某个固定常量」的隐含约定。同一偏移的分片被重传时 MUST 覆盖同一段字节且 MUST NOT 重复累加已收字节数。接收端 MUST 能依据分片序号检出缺片。

#### Scenario: 重传同一分片幂等

- **WHEN** 发送方因未收到确认而重发同一偏移的分片
- **THEN** 文件节点 MUST 覆盖同一段字节
- **AND** 对象总长度 MUST NOT 因此翻倍

#### Scenario: 偏移定位不依赖固定块长

- **WHEN** 发送方以与本地默认值不同的块长切分并推送
- **THEN** 文件节点 MUST 按帧内偏移写入且内容 MUST 完整正确

#### Scenario: 缺片被检出

- **WHEN** 一批分片的序号出现跳变
- **THEN** 接收端 MUST 能检出该缺口
- **AND** MUST NOT 把不完整的数据当作完整对象登记

### Requirement: 文件收发传输在编译期由生成菜单选定

后门的文件上传下载传输方式 MUST 在编译期确定，由生成菜单的编译选项中的一个互斥单选组给出（HTTP 或 WebSocket）。被控端 MUST 只实现所选传输的文件收发路径，MUST NOT 在同一产物里保留两套并存的实现靠运行时分支切换。同一互斥组内 MUST 至多选中一项，master 与监听器节点 MUST 在受理生成请求时双向校验。

#### Scenario: 选择 HTTP 编译出的后门只走 HTTP 通道

- **WHEN** 操作员在生成菜单选择 HTTP 传输并生成后门
- **THEN** 该产物的文件上传下载 MUST 只使用 HTTP 数据面路由
- **AND** MUST NOT 内含另一套传输的文件收发实现

#### Scenario: 选择 WebSocket 编译出的后门只走 WebSocket 通道

- **WHEN** 操作员在生成菜单选择 WebSocket 传输并生成后门
- **THEN** 该产物的文件上传下载 MUST 只使用 WebSocket 数据面路由
- **AND** MUST NOT 内含另一套传输的文件收发实现

#### Scenario: 同组多选被拒

- **WHEN** 生成请求同时携带同一互斥组的两个选项
- **THEN** 请求 MUST 被拒绝并说明同组只能选一项
- **AND** MUST NOT 产生任何产物

#### Scenario: 未选时按菜单默认

- **WHEN** 生成请求未携带该互斥组的任何选项
- **THEN** 监听器节点 MUST 按菜单声明的默认项确定传输
- **AND** 该默认项 MUST 与菜单中标记的默认选择一致

### Requirement: 文件面协议升级为破坏性切换并按能力位拦截

文件面协议 MUST 采用破坏性切换：新版文件节点 MUST NOT 接受旧协议的被控端请求，新版被控端 MUST NOT 回落旧协议。被控端 MUST 在其能力标识中声明所支持的文件面协议版本，文件节点 MUST 在其行为特征中声明所支持的文件面协议版本。master MUST 在编排文件上下传、插件加载与进程注入任务之前校验双方能力，不匹配时 MUST 明确报错并 MUST NOT 下发必然失败的任务。

#### Scenario: 旧被控端连新文件节点被拒

- **WHEN** 旧协议的被控端向新版文件节点发起数据面连接
- **THEN** 文件节点 MUST 拒绝该连接并给出可读原因
- **AND** MUST NOT 按旧协议解析继续处理

#### Scenario: master 能力校验拦截

- **WHEN** master 为不具备文件面协议能力的主机或文件节点编排文件类任务
- **THEN** master MUST 返回可读错误，指明需重新编译部署后门或升级文件节点
- **AND** MUST NOT 下发必然失败的任务

#### Scenario: 双方能力匹配才编排

- **WHEN** 主机与文件节点都声明支持当前文件面协议版本
- **THEN** master MUST 正常编排并铸发一次性凭据
