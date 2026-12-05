# beacon-sdk Specification

## Purpose
面向第三方 beacon（植入体）作者的开发 SDK 交付面：收敛规范文档、Go 契约层包（任务编解码 / caps 注册表 / 结果信封 / hostinfo 模型 / 文件面帧与密文副本 / 最小文件面客户端）与配套示例，使第三方能开发直接对接平台完整能力、与自研监听器成对接入 master 的 beacon。

## Requirements

### Requirement: 交付 beacon 侧收敛规范文档

SDK MUST 在 `sdk/spec/beacon-development.md` 提供 beacon 作者视角的收敛规范，章节 MUST 至少覆盖：角色与「beacon+监听器成对开发」模型、caps 能力注册表、任务目录逐类型契约（内容段格式 / 所需 caps / 结果期望 / 平台降级口径）、主机身份与上线、文件面对接（RAPI 下标 / 凭据握手 / 文件面帧协议）、密文格式（引用 `data-plane-cipher.md`）、终端面 / 代理面 / 横向面对接、运行时护栏、Go 契约层 API 索引、监听器侧对接义务、开发路径与自检清单、与其它文档的关系。文档 MUST 使用 MUST / SHOULD / MAY 表达约束，并 MUST 声明所对应的契约版本（`xt-worker-contract/v1`）。

#### Scenario: 文档章节齐备

- **WHEN** 读者打开 `sdk/spec/beacon-development.md` 寻找任一平台能力（文件收发、终端、端口转发、横向、注入/克隆/令牌、插件、进程操作）的对接方式
- **THEN** 文档给出该能力的任务内容段格式、所需 caps、结果期望与运行时护栏，并指向对应的平台规范章节

#### Scenario: 与事实来源的层级关系

- **WHEN** 本文与 `openspec/specs/beacon-protocol/`、`sdk/proto/` 或 `docs/rpc-spec.md` 出现措辞冲突
- **THEN** 以事实来源为准，且文档自身 MUST 载明这一层级关系

### Requirement: caps 注册表与 master 门控一致

规范文档 MUST 收录全部已定义的植入端能力标识（caps），每个 caps MUST 给出：常量名、语义、master 侧门控点（哪个操作在何种条件下要求它）。`sdk/beaconsdk` MUST 为每个 caps 提供同名 Go 常量。文档 MUST 载明「如实声明」原则：声明了做不到会导致任务失败，做得到不声明则对应操作对 master 不可见（fail-closed 拒绝下发，不产生永久 pending 任务）。

#### Scenario: 注册表与 master 门控核对

- **WHEN** 按注册表逐项核对 master 各编排 handler 的 caps 检查（如 `proc_inject_v1` 对应注入编排、`dp_key_v1` 对应终端编排）
- **THEN** 注册表描述的门控点与 master 实际检查一一对应，无缺失与多余

#### Scenario: 新增 caps 的同步

- **WHEN** 后续变更为植入端引入新 caps 或改变既有门控
- **THEN** 同一变更 MUST 同步注册表与 `sdk/beaconsdk` 常量，否则视为规范漂移

### Requirement: 任务契约的编解码契约层

`sdk/beaconsdk` MUST 提供全量任务类型常量（`0x001`/`0x002`、`0xA1`–`0xB9` 与 `0xAB`）与逐类型的内容解析函数：以 `|` 或多段分隔的任务（0xA3/0xA5/0xA6/0xA8/0xA9/0xB0/0xB2/0xB3/0xB4/0xB5/0xB6/0xB8/0xB9）MUST 解析为带名字段的结构体，段语义与事实来源的内容格式逐段一致；子动作风格的任务（0xB9 与 0xAB）MUST 解析出动作与子参数——0xAB MUST 提供 `ParsePluginControl`，把 `list` 解析为列表动作、`kill|<十进制编号>` 解析为终止动作与编号，非法内容（空、未知动作、非正十进制编号）MUST 返回可读错误；单值任务（0x002 心跳秒数、0xAA PID、0xB7 link_id）MUST 提供校验入口；直接承载原始内容的任务（0xA1 命令串、0xA4/0xA7/0xB1 路径）由调用方直接使用内容。所有解析失败 MUST 返回可读错误、MUST NOT panic。0xA8 的第 5 段参数 MUST 允许包含 `|`（按前缀段数切分，末段不再切分）。

#### Scenario: 多段任务解析

- **WHEN** 以 `地址|凭据|落地名|目录` 四段内容解析 0xA5 投递任务
- **THEN** 得到含数据面地址、拉取凭据、落地文件名、目标目录四个具名字段的结构体

#### Scenario: 段数不足报错

- **WHEN** 内容段数少于该类型规定的最少段数（如 0xA6 只有一段）
- **THEN** 解析返回指明类型与期望段数的错误，调用方可据此回报任务失败

#### Scenario: 0xA8 参数段保留管道符

- **WHEN** 0xA8 第 5 段参数内包含 `|` 字符
- **THEN** 解析结果保留完整参数段，不因管道符被截断

#### Scenario: 0xAB 子动作解析

- **WHEN** 以 `list` 与 `kill|3` 解析 0xAB 插件治理任务
- **THEN** 分别得到列表动作，与终止动作及编号 3
- **AND** 以空内容、`stop` 或 `kill|abc` 解析时 MUST 返回可读错误而非 panic

### Requirement: 结果信封与护栏常量

`sdk/beaconsdk` MUST 提供任务结果模型（任务标识、任务令牌、结果正文、可选 sleep 附加字段）与丢失回执正文常量；丢失回执正文 MUST 与内置后门逐字一致（「结果丢失：本地结果队列已满，该任务的结果未能上报」）。规范文档 MUST 把以下护栏列为 beacon 的 MUST 义务：结果原样回带任务令牌、待发结果队列有界（64）且溢出时为被丢结果补带原令牌的丢失回执、任务体在带 recover 的执行单元里运行（单任务崩溃 MUST NOT 终止 beacon 进程）、凭据 / 会话密钥 / 路由 / 摘要 MUST NOT 出现在结果正文与日志中。

#### Scenario: 令牌回带

- **WHEN** beacon 用契约层结果模型回报任一任务的结果
- **THEN** 结果携带下发任务的原 `time` 令牌，使监听器可按 `(host_id, token)` 精确回写

#### Scenario: 丢失回执文案一致

- **WHEN** 比对 `sdk/beaconsdk` 的丢失回执常量与内置后门模板树中的常量
- **THEN** 两者逐字一致

### Requirement: 文件面帧协议与密文格式的 SDK 副本逐字节一致

`sdk/beaconsdk` 持有的文件面帧协议副本与数据面 v3 认证加密副本 MUST 与平台主仓单一来源（`pkg/beacondp` 的帧协议、`pkg/crypto` 的密文实现）除包名与必要的导入前缀外逐字节一致，并 MUST 纳入既有 parity 守护链（主仓测试读文件比对，覆盖主仓单一来源、SDK 副本与四棵模板树副本三方）。平台主仓 MUST NOT import `sdk/beaconsdk`（避免 vendor 同步负担），一致性仅由测试守护。

#### Scenario: 单一来源变更未同步副本

- **WHEN** 主仓修改 `pkg/beacondp` 帧协议或 `pkg/crypto` 密文实现而未同步 SDK 副本
- **THEN** parity 测试失败并指明不一致的副本

#### Scenario: 四方一致

- **WHEN** 运行主仓 builder 下的 parity 测试
- **THEN** 主仓单一来源、`sdk/beaconsdk` 副本与四棵模板树副本（除包名外）全部逐字节一致

### Requirement: 最小文件面客户端

`sdk/beaconsdk` MUST 提供参数化的最小文件面客户端，能力至少包含：以一次性凭据加密握手首帧（凭据只作为加密密钥使用、不出现在任何明文通道）、消费节点签发的一次性会话密钥、HTTP 传输的拉取（check/work/end 三段与 `X-VB-Session` 会话标识）与回传、按「线上包上限减 1 KiB」分片并按帧内偏移幂等写入。客户端 MUST NOT 依赖平台主仓与模板树的任何包；其线上行为 MUST 与内置后门的文件面客户端帧级一致（由针对假节点的测试守护）。WebSocket 传输 MUST NOT 在本契约层提供，规范文档 MUST 言明该缺口与自实现指引。

#### Scenario: 对接真实文件节点

- **WHEN** beacon 用该客户端凭 0xA5 任务内容段中的地址与凭据拉取对象
- **THEN** 握手、分片、校验流程与内置后门一致，文件落到任务指定的目标目录

#### Scenario: 凭据不落明文

- **WHEN** 检查客户端发起的全部请求（URL、请求头、请求体）与错误信息
- **THEN** 一次性凭据不出现在任何明文位置

### Requirement: 契约层包的依赖与协议边界

`sdk/beaconsdk` MUST NOT 依赖平台主仓 `internal/` 下的任何包，MUST NOT 复制模板树的业务实现（终端 / 代理 / 横向客户端、任务执行体、调度循环），MUST NOT 引入新的第三方依赖。本变更 MUST NOT 改动任何协议面：RPC 方法与消息、后门路由下标、控制面与数据面路由、任务类型、令牌传输位置、桶权限均保持不变。终端 / 代理 / 横向三面的对接在规范文档中给全线格式，代码实现留待后续变更。

#### Scenario: 离线独立构建

- **WHEN** 在只含 `sdk/` 目录（不含平台主仓）的环境执行 `go build ./...` 与 `go test ./...`
- **THEN** 构建与测试全部通过，含 `sdk/beaconsdk` 与两个示例

#### Scenario: 协议面零改动

- **WHEN** 比对本变更前后的 `sdk/proto/`、路由下标布局、任务类型常量与桶权限
- **THEN** 无任何差异，`make spec` 生成的 `rpc-manifest.json` 不变

### Requirement: 配套示例成对闭环

`sdk/examples/listener-tcp` MUST 补后门回连接入循环（示例私有的行分隔 JSON 协议：上线 hello 携带主机信息、周期 poll 领取任务、result 回写结果），使 SendCommand 入队的任务经 poll 送达 beacon、结果按 `(host_id, token)` 回写任务行；既有 0xA8 不透明中转演示 MUST 保持。`sdk/examples/beacon-tcp` MUST 基于 `sdk/beaconsdk` 实现最小能力集 beacon：如实上报 caps、处理 0xA1 命令与 0xA5/0xA6 文件收发、未知任务类型统一回报「不支持该功能」并继续运行、结果回带令牌、任务体带 recover 兜底。两个示例 MUST 可编译运行。

#### Scenario: 双示例联跑

- **WHEN** 同机先后启动 listener-tcp 与 beacon-tcp，经 master 或示例控制台向该主机下发 0xA1 命令
- **THEN** 主机出现在 listener 台账，命令结果按令牌回写到对应任务行

#### Scenario: 未知任务类型的降级

- **WHEN** 向 beacon-tcp 下发其 caps 未声明支持的任务类型
- **THEN** beacon 回报「不支持该功能」并继续按节奏运行，进程不退出

### Requirement: 规范与文档同步义务

`sdk/spec/README.md` 的阅读顺序与文档关系 MUST 收录 `beacon-development.md`；主仓 `docs/rpc-spec.md` 的文档关系表与监听器-后门协议章节开头 MUST 交叉引用该收敛版；`sdk/CHANGELOG.md` MUST 记录本变更。后续任务内容格式、caps 门控或文件面帧协议变化时，同一变更 MUST 同步 `beacon-development.md`（及涉及的常量与解析函数），`cd sdk && make check` MUST 保持通过。

#### Scenario: 阅读顺序收录

- **WHEN** 读者从 `sdk/spec/README.md` 的阅读顺序表查找 beacon 开发入口
- **THEN** 表中列有 `beacon-development.md` 及其定位说明

#### Scenario: 后续协议变更的同步核对

- **WHEN** 后续提案改动任一任务内容格式（如 0xA8 段语义）
- **THEN** 该提案的同步清单 MUST 包含 `beacon-development.md` 与 `sdk/beaconsdk` 对应常量 / 解析函数，否则评审不通过
