# Spec Delta

## MODIFIED Requirements

### Requirement: 按节点类型提供五个 SDK 包

平台 MUST 为五类 worker 节点各提供一个可被仓外模块导入的 SDK 包：`sdk/listenerworker`、`sdk/ptyworker`、`sdk/fileworker`、`sdk/ncworker`、`sdk/proxyworker`。每个包 MUST 对应既有 RPC 规范中的一套服务（`ListenerWorkerService` / `PtyWorkerService` / `FileWorkerService` / `NcWorkerService` / `ProxyWorkerService`），并 MUST 复用 `pkg/workersdk` 作为公共底座，MUST NOT 复制其配置读写、接入密钥、gRPC 装配或能力清单实现。

SDK 包 MUST NOT 依赖 `internal/` 下的任何包——仓外模块无法导入 `internal/`，依赖它等于让 SDK 不可用。

监听器节点的 SDK 包 MUST 与具体协议无关：协议身份由使用者在装配选项中声明，SDK MUST NOT 内置协议常量表，MUST NOT 要求实现者实现任何协议专属的可选能力。

#### Scenario: 第三方按节点类型选择 SDK 包

- **WHEN** 开发者要实现一个端口转发代理节点
- **THEN** 其只需导入 `xuantong/sdk/proxyworker`，不接触其余四类包的任何代码

#### Scenario: SDK 不复制公共底座逻辑

- **WHEN** 检查 SDK 五个包的实现
- **THEN** 配置装载、接入密钥读写、双令牌 gRPC 装配、能力清单与菜单校验均调用 `pkg/workersdk` 的既有导出函数，无第二份实现

#### Scenario: 监听器 SDK 不绑定具体协议

- **WHEN** 开发者用 `sdk/listenerworker` 实现一个 tcp 协议的监听器
- **THEN** 其无需引用任何 HTTP 专属的概念（控制面路由、流量塑形配置、HTTP 信封）
- **AND** 该 SDK 包内不存在 `http` 命名的协议常量或类型

### Requirement: 使用者只实现业务接口，身份与端点由 SDK 声明

每个 SDK 包 MUST 定义一个业务接口（`Service`），其方法与该类型 RPC 规范的方法逐字对应（同名同参同返）。使用者 MUST NOT 需要自行实现 `GetStatus`——节点身份（`kind`、`spec`）、运行时长、平台资源摘要、公开端点信息（`meta_json`）与能力清单（`capability_json`）MUST 由 SDK 组装。

`kind` MUST 取该类型的既有类别标识（监听器节点为 `listener`，其余为 `pty`/`file`/`nc`/`proxy`），MUST NOT 由使用者自由填写——错误标识会导致 master 按类别路由时找不到对应服务。

监听器节点的 `spec` MUST 由使用者在装配选项中声明协议标识（形如 `<协议名>/v<主版本>`），SDK MUST 在启动期校验其格式合法且非空；SDK MUST NOT 提供内置协议常量表，协议集合 MUST 可扩展。监听器 SDK MUST NOT 允许使用者填写 `kind`。

#### Scenario: 使用者实现最小接口即成为合规节点

- **WHEN** 开发者实现 `ptyworker.Service` 的两个方法并调用 SDK 的装配入口
- **THEN** 节点启动后可被 master 添加，`GetStatus` 返回正确的 `kind=pty`、`spec=pty/v1` 与含公开端点的 `meta_json`

#### Scenario: 身份标识不由使用者填写

- **WHEN** 检查任一 SDK 包的 `Service` 接口
- **THEN** 其中不含 `GetStatus`，使用者无法把 `kind` 或 `pty`/`file`/`nc`/`proxy` 类的 `spec` 写成非法值

#### Scenario: 监听器节点的自定义协议标识

- **WHEN** 开发者以 `Options.Protocol = "tcp/v1"` 装配一个监听器节点
- **THEN** 节点自述 `kind=listener`、`spec=tcp/v1`
- **AND** master 按监听器节点类别纳管该节点，其协议身份体现在规范标识上

#### Scenario: 协议标识缺失或非法时拒绝启动

- **WHEN** 使用者未声明协议标识，或声明了不符合 `<协议名>/v<主版本>` 形式的值
- **THEN** SDK 拒绝启动并给出可读原因，指明格式要求与示例
- **AND** 该节点 MUST NOT 以空规范标识上线

### Requirement: 能力声明由实现范围与显式声明共同决定

节点对 master 声明的能力 MUST 由三部分共同构成：实现了哪些可选接口、显式声明的行为特征（features）、以及显式的能力清单。SDK MUST 在启动前校验三者的一致性：声明了某项能力特征却未实现对应接口（或反之）MUST 导致启动失败，MUST NOT 静默放行。

能力清单 MUST 通过既有的清单校验（`xt-caps/v1` 约束）后才可上报；不合规的清单 MUST 导致启动失败，MUST NOT 上报为「已声明但实际无效」的状态。

监听器节点的能力清单 MUST 采用**整体采用**语义而非并集语义：使用者在装配选项中提供的清单 MUST 是该节点上报的完整清单，MUST NOT 与任何内置清单合并——不同协议的监听器 MUST 能通过裁剪声明表达自身后门不支持的能力（如注入、进程克隆、终端会话）。

使用者在装配选项中提供的清单 MUST 校验其 `kind` 为监听器节点类别、`spec` 与其声明的协议标识一致，且通过 `xt-caps/v1` 约束；任一项不符 MUST 导致启动失败。未提供清单时，SDK MUST 使用监听器节点的基础清单（`kind` 为监听器节点类别、`spec` 取使用者声明的协议标识）。

#### Scenario: 声明了能力特征但未实现对应接口

- **WHEN** 使用者声明了载荷编译的能力特征但未实现对应的可选接口
- **THEN** SDK 拒绝启动并指明错配项，而不是让节点在前端里表现成「有声明但无入口」

#### Scenario: 额外能力清单不合规

- **WHEN** 使用者提供的额外能力清单不满足 `xt-caps/v1` 约束（未知 schema、非法操作 id、超出数量或文本上限）
- **THEN** SDK 拒绝启动并给出可读原因，该清单 MUST NOT 被上报

#### Scenario: 额外能力与内置清单合并

- **WHEN** 使用者提供了额外的操作声明
- **THEN** 节点上报的能力清单包含该类型的内置操作与追加操作，按操作标识合并

#### Scenario: 追加操作与内置操作同 id 时拒绝启动

- **WHEN** 使用者追加的操作标识与该类型的内置操作标识相同
- **THEN** SDK 拒绝启动并指明冲突的操作标识——合并时内置清单优先，追加项会被整条丢弃，静默通过等于让使用者的声明失效

#### Scenario: 监听器节点的能力清单按整体采用上报

- **WHEN** 使用者提供一份只包含其协议实际支持的操作的能力清单
- **THEN** 节点上报的能力清单恰为该清单，不含任何内置操作
- **AND** master 侧的工具目录组装 MUST NOT 把内置操作补回该清单

#### Scenario: 能力清单的类别与协议标识一致性

- **WHEN** 使用者提供的清单自述的 `kind` 不是监听器节点类别，或 `spec` 与其声明的协议标识不一致
- **THEN** SDK 拒绝启动并指明不一致项

#### Scenario: 未提供清单时使用基础清单

- **WHEN** 使用者未提供能力清单
- **THEN** 节点上报监听器节点的基础清单，其 `spec` 取使用者声明的协议标识
- **AND** 该清单 MUST 通过 `xt-caps/v1` 校验

### Requirement: SDK 只覆盖 master RPC 控制面

SDK MUST NOT 承担节点的数据面实现（终端 WebSocket 端点、裸 TCP 反弹接管、文件直传端点、代理控制与数据隧道）。SDK MUST 在包文档中明示这一边界，并指向 RPC 通讯规范中对应章节供使用者参考。

对监听器节点，SDK MUST 进一步明示：监听器与后门之间的交互方式（回连接听、心跳、传输协议、加密封装、上线握手）MUST 完全由实现者定义，SDK MUST NOT 规定或约束该交互；SDK MUST NOT 提供任何 HTTP 专属的可选能力（流量塑形配置的读写）。

SDK MUST NOT 改动任何既有协议面：RPC 方法与消息、后门路由下标、控制面与数据面路由、任务类型、令牌传输位置、桶权限均保持不变。

#### Scenario: 数据面边界在文档中可见

- **WHEN** 使用者阅读任一 SDK 包的包文档
- **THEN** 文档明示该包只覆盖 master RPC 控制面，数据面协议需按 RPC 通讯规范自行实现

#### Scenario: 监听器节点的后门交互由实现者定义

- **WHEN** 使用者阅读监听器 SDK 的包文档
- **THEN** 文档明示后门交互方式（协议、传输、加密、握手）由实现者自行定义，SDK 不作规定
- **AND** SDK 包内不存在要求实现 HTTP 流量塑形配置的可选接口

#### Scenario: 本次变更不动协议面

- **WHEN** 检查本次变更的改动范围
- **THEN** `pkg/proto` 的消息与方法集、后门路由下标、任务类型、令牌传输位置、桶权限与 Beacons 模板树均无改动
