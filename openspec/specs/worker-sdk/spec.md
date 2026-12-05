# worker-sdk Specification

## Purpose
面向第三方开发者的五类 worker 节点 SDK：让开发者只实现业务接口，即可得到一个符合
RPC 通讯规范、能被 master 添加并调用的节点。节点的身份声明（kind/spec）、公开端点
（meta_json）、能力清单（capability_json）、接入密钥与单令牌明文鉴权由 SDK
承担，开发者不必重复实现这些容易出错且出错后静默失效的协议细节。

SDK 只覆盖 master 的 RPC 控制面；各节点类型的数据面（终端 WebSocket 端点、裸 TCP
反弹接管、文件直传端点、代理隧道、后门回连接听）按 `docs/rpc-spec.md` 对应章节由
实现者自行提供。

## Requirements

### Requirement: 按节点类型提供五个 SDK 包

平台 MUST 为五类 worker 节点各提供一个可被仓外模块导入的 SDK 包：`sdk/listenerworker`、`sdk/ptyworker`、`sdk/fileworker`、`sdk/ncworker`、`sdk/proxyworker`。每个包 MUST 对应既有 RPC 规范中的一套服务（`ListenerWorkerService` / `PtyWorkerService` / `FileWorkerService` / `NcWorkerService` / `ProxyWorkerService`），并 MUST 复用 SDK 模块内的 `workersdk` 底座包作为公共底座，MUST NOT 复制其配置读写、接入密钥、gRPC 装配或能力清单实现。该底座包 MUST 是全仓唯一一份——平台主仓与 SDK 分发包 MUST NOT 各自持有一份副本。

SDK 包 MUST NOT 依赖平台主仓 `internal/` 下的任何包——仓外模块无法导入 `internal/`，依赖它等于让 SDK 不可用。SDK 模块内部自用的共享脚手架 MUST 置于该模块的 `internal/` 之下：它对使用者不可导入，但 MUST NOT 影响使用者对五个 SDK 包的导入能力。

监听器节点的 SDK 包 MUST 与具体协议无关：协议身份由使用者在装配选项中声明，SDK MUST NOT 内置协议常量表，MUST NOT 要求实现者实现任何协议专属的可选能力。

#### Scenario: 第三方按节点类型选择 SDK 包

- **WHEN** 开发者要实现一个端口转发代理节点
- **THEN** 其只需导入 `xuantong/sdk/proxyworker`，不接触其余四类包的任何代码

#### Scenario: SDK 不复制公共底座逻辑

- **WHEN** 检查 SDK 五个包的实现
- **THEN** 配置装载、接入密钥读写、单令牌明文 gRPC 装配、能力清单与菜单校验均调用 SDK 模块内 `workersdk` 底座包的既有导出函数，无第二份实现

#### Scenario: 底座包在全仓只有一份

- **WHEN** 在全仓检索协议消息类型与 worker 底座包
- **THEN** 每种底座包只存在一处定义，平台主仓与 SDK 分发包引用的是同一份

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

### Requirement: 可选 RPC 未实现时回 UNIMPLEMENTED 并触发既有降级路径

SDK MUST 把可选能力表达为可选接口（而非 `Service` 的必需方法）。当使用者未实现某个可选接口时，SDK MUST 让对应 RPC 返回 gRPC 状态码 `UNIMPLEMENTED`，MUST NOT 返回业务失败（`Ok: false`），MUST NOT 以其他错误码掩盖。

该行为 MUST 与 master 侧既有的「可选能力探测不污染节点离线原因」一致：探测失败 MUST NOT 把节点标记为离线，MUST NOT 写入台账离线原因。

#### Scenario: 未实现分页列举的节点

- **WHEN** master 调用一个未实现分页列举能力的 http 节点的 `ListHostsPaged`
- **THEN** 节点返回 `UNIMPLEMENTED`，master 降级为整表列举并在本地分页，节点在线状态与离线原因不变

#### Scenario: 未实现可选接口不影响其它方法

- **WHEN** 某节点未实现可选接口但实现了全部必需方法
- **THEN** 必需方法正常返回业务结果，节点在 master 台账中保持在线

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

### Requirement: SDK 提供节点进程脚手架与自管装配两层入口

每个 SDK 包 MUST 提供两个装配入口：一个「一把梭」入口（负责本地配置的生成与回写、接入密钥文件的确保、单令牌 gRPC 服务的启动、启动横幅与退出处理），以及一个只负责装配 gRPC 服务端的入口（供自行管理进程生命周期或需把 gRPC 挂入既有监听体系的使用者）。

接入密钥 MUST 存放于配置文件同目录的 `key.txt`，且 MUST 以该文件为唯一事实来源——与配置文件中记录的密钥不一致时以文件为准。密钥 MUST NOT 被写入任何日志、错误信息或启动横幅以外的输出。

SDK MUST NOT 装配进程间传输层加密，MUST NOT 要求部署级共享令牌，MUST NOT 生成或依赖任何进程间证书文件。gRPC 服务端 MUST 只接受本节点自身的接入密钥，明文传输即预期形态。

#### Scenario: 首启生成配置与接入密钥

- **WHEN** 使用者在配置路径不存在时启动节点
- **THEN** SDK 生成一份带缺省值的本地配置并以受限权限回写，生成 `key.txt` 接入密钥，并在启动横幅中输出该密钥与「到 master 前端添加节点」的提示

#### Scenario: 密钥文件是唯一事实来源

- **WHEN** 配置文件记录的密钥与 `key.txt` 中的密钥不一致
- **THEN** 节点以 `key.txt` 为准，配置文件中的过期记录不影响实际鉴权

#### Scenario: 证书缺失时自愈

- **WHEN** 节点进程启动
- **THEN** 节点不依赖任何进程间证书文件，证书目录缺失或为空都不影响启动与鉴权
- **AND** 节点在没有任何证书的情况下正常提供服务

#### Scenario: 装配过程不产生证书与共享令牌

- **WHEN** 使用者以任一装配入口启动节点
- **THEN** 节点不生成进程间证书文件、不要求任何部署级共享令牌
- **AND** 节点只以自身 `key.txt` 的接入密钥作为 gRPC 准入凭据

### Requirement: SDK 附带可编译示例与契约测试

每个 SDK 包 MUST 附带可编译运行的示例（Example 形式或独立示例目录），展示最小接入路径：实现业务接口 → 装配节点。

每个 SDK 包 MUST 附带契约测试，至少覆盖：节点身份与公开端点的组装正确性、能力清单的合法性与类型一致性、可选接口未实现时的 `UNIMPLEMENTED` 行为、错误令牌被拒绝而正确令牌放行。

#### Scenario: 示例可编译

- **WHEN** 运行 `go vet` 与 `go test` 覆盖 SDK 全部包
- **THEN** 示例作为编译期断言通过，示例中展示的接入路径与实际 API 一致

#### Scenario: 契约测试守住鉴权与降级

- **WHEN** 有人误改 SDK 的 gRPC 装配导致单令牌拦截器未挂上
- **THEN** 契约测试失败（错误令牌被放行），该回归在合并前被拦截

### Requirement: SDK 只覆盖 master RPC 控制面

SDK MUST NOT 承担节点的数据面实现（终端 WebSocket 端点、裸 TCP 反弹接管、文件直传端点、代理控制与数据隧道）。SDK MUST 在包文档中明示这一边界，并指向 RPC 通讯规范中对应章节供使用者参考。

对监听器节点，SDK MUST 进一步明示：监听器与后门之间的交互方式（回连接听、心跳、传输协议、加密封装、上线握手）MUST 完全由实现者定义，SDK MUST NOT 规定或约束该交互；SDK MUST NOT 提供任何 HTTP 专属的可选能力（流量塑形配置的读写）。

SDK MUST NOT 改动任何**既有**协议面：不得删除、重命名或改变既有 RPC 方法与消息字段的语义，不得改变后门路由下标、控制面与数据面路由、既有任务类型、令牌传输位置与桶权限。新增可选方法或 additive 字段 MUST 按 `xt-worker-contract/v1` 的版本规则走 OpenSpec 提案，MUST 保持既有方法/字段/任务类型不变，MUST NOT 提升契约主版本。

#### Scenario: 数据面边界在文档中可见

- **WHEN** 使用者阅读任一 SDK 包的包文档
- **THEN** 文档明示该包只覆盖 master RPC 控制面，数据面协议需按 RPC 通讯规范自行实现

#### Scenario: 监听器节点的后门交互由实现者定义

- **WHEN** 使用者阅读监听器 SDK 的包文档
- **THEN** 文档明示后门交互方式（协议、传输、加密、握手）由实现者自行定义，SDK 不作规定
- **AND** SDK 包内不存在要求实现 HTTP 流量塑形配置的可选接口

#### Scenario: 本次变更不动协议面

- **WHEN** 检查任一 SDK 增量变更的改动范围
- **THEN** 既有方法签名、字段编号与语义、后门路由下标、任务类型、令牌传输位置、桶权限与 Beacons 模板树 MUST 保持不变

#### Scenario: 新增可选方法遵循增量演进

- **WHEN** 一个 OpenSpec 提案为既有服务新增可选方法（如 `HostExec`）
- **THEN** 既有方法签名、既有字段编号与语义、任务类型、路由下标与桶权限 MUST 保持不变
- **AND** 未实现节点 MUST 以 `UNIMPLEMENTED` 可被识别，master MUST 返回可读错误且不写节点离线原因，`xt-worker-contract/v1` 主版本 MUST NOT 提升

### Requirement: SDK 可作为独立源码包分发

SDK MUST 以独立 Go 模块交付，模块目录本身 MUST 自包含——编译 MUST NOT 依赖平台主仓的任何源码文件。SDK 模块 MUST 随包携带第三方依赖的 vendor 目录，使无网络环境可直接构建。SDK 分发包 MUST 附 RPC 通讯规范副本，供实现者离线查阅。协议消息类型与 worker 底座包的导入路径 MUST 随其归属模块一并稳定，使用者改动 MUST 仅限底座包的导入前缀。

#### Scenario: 拿到 SDK 目录即可编译

- **WHEN** 开发者只拿到 SDK 目录（不含平台主仓）并在其中构建
- **THEN** 构建成功，产出可运行的节点程序
- **AND** 构建过程 MUST NOT 需要主仓的源码或依赖目录

#### Scenario: 离线环境构建 SDK

- **WHEN** 开发者在无外网的环境里构建 SDK 模块
- **THEN** 构建成功，MUST NOT 因拉取第三方依赖而失败

#### Scenario: 分发包含协议正文

- **WHEN** 开发者查阅 SDK 分发包
- **THEN** 包内含 RPC 通讯规范文档副本，并标注其事实来源是平台主仓

#### Scenario: 底座导入前缀随模块迁移

- **WHEN** 使用者导入 SDK 的协议消息类型与 worker 底座包
- **THEN** 其导入路径以 `xuantong/sdk/` 为前缀，协议消息类型的包名仍为 `pb`
- **AND** 五个节点包的导入路径保持 `xuantong/sdk/<节点类型>` 不变

### Requirement: 文件节点 SDK 包声明凭据握手能力与固定规范标识

文件节点 SDK 包 MUST 以 `file/v1` 作为节点自述的规范标识（文件节点只有一个规范标识；可选方法的有无不改变它），并 MUST 在 `meta_json.features` 中声明凭据握手能力特征，使 master 能据台账判定该节点支持凭据握手的数据面操作。其直传授权、操作员授权与临时上传授权三个方法 MUST 返回文件节点铸造的 32 位十六进制凭据；SDK MUST NOT 在返回值之外另行保留凭据副本，MUST NOT 对凭据做任何派生。SDK MUST NOT 保留任何由部署级秘密派生的数据面密钥能力。

#### Scenario: 文件节点 SDK 声明固定标识与能力

- **WHEN** 使用者用 `sdk/fileworker` 装配并启动一个文件节点
- **THEN** 节点自述 `kind=file`、`spec=file/v1`
- **AND** 其 `meta_json.features` 含凭据握手能力特征

#### Scenario: 授权方法返回凭据

- **WHEN** master 调用文件节点 SDK 装配的节点申请直传授权
- **THEN** 返回的凭据为 32 位十六进制字符串
- **AND** 该凭据由节点铸造并只保存在节点内存

### Requirement: SDK 以独立项目形态交付

`sdk/` 目录 MUST 同时是一个可独立交付的 Go 模块与一个自描述的项目，MUST 至少包含：`README.md`、`Makefile`、`VERSION`、`CHANGELOG.md`、`spec/`、`conformance/`、`examples/` 与 `vendor/`。`VERSION` MUST 使用语义化版本；`CHANGELOG.md` MUST 记录每个对外版本的契约变化。`README.md` MUST 说明五类 SDK 包、三步接入路径、构建与测试命令、规范入口、合规检查方式与分发方式。

`Makefile` MUST 提供格式化、静态检查、测试、契约检查、构建与打包入口。SDK 目录 MUST 在**只有该目录**（不含平台主仓）的环境里离线完成 `go build ./...` 与 `go test ./...`。`examples/` 下的示例 MUST 可编译；至少一个监听器示例 MUST 可独立运行并打印 16 位接入密钥。

#### Scenario: 只拿到 SDK 目录即可开发与验证

- **WHEN** 开发者只拿到 `sdk/` 目录（不含平台主仓）并执行 `make test`
- **THEN** 构建与测试全部成功，MUST NOT 需要联网拉取依赖或读取主仓源码
- **AND** `README.md` 能把开发者引导到 `spec/`、五类 SDK 包与示例

#### Scenario: 示例可独立运行

- **WHEN** 开发者执行 `go run ./examples/listener-tcp`
- **THEN** 节点启动并打印 16 位接入密钥与「到 master 前端添加节点」提示
- **AND** 示例代码只依赖 SDK 模块内的包

#### Scenario: 版本与变更可追溯

- **WHEN** 检查 SDK 交付物
- **THEN** `VERSION` 有语义化版本，`CHANGELOG.md` 有对应条目
- **AND** 每个对外版本的 RPC 契约变化都能在 `CHANGELOG.md` 中找到

### Requirement: SDK 提供固定 RPC 契约的机读清单

SDK MUST 提供 `spec/rpc-manifest.json`，逐项列出五套服务（`ListenerWorkerService`、`PtyWorkerService`、`FileWorkerService`、`NcWorkerService`、`ProxyWorkerService`）的：服务名、每个方法的名称、请求消息、应答消息、是否流式、是否可选。清单 MUST 由 proto 服务描述符生成，MUST NOT 手工维护方法名。

服务名 MUST 与 proto 完全一致且不带版本号；方法集 MUST 与 proto 完全一致，SDK MUST NOT 增加、删除或重命名任何方法。可选方法 MUST 在清单中显式标记，且其未实现行为 MUST 是 gRPC `UNIMPLEMENTED`。

SDK MUST 提供生成入口（`cmd/specgen`）与漂移测试：proto 方法集变化而 `rpc-manifest.json` 未同步时，测试 MUST 失败。

#### Scenario: 清单与 proto 不漂移

- **WHEN** 有人修改 `sdk/proto/*.proto` 的服务或方法但未更新 `spec/rpc-manifest.json`
- **THEN** `go test ./conformance/` 失败并指出缺失或多余的方法
- **AND** 生成入口重新生成的清单与签入文件逐字节一致

#### Scenario: 可选方法被显式标记

- **WHEN** 检查 `ListenerWorkerService` 的清单条目
- **THEN** `ListHostsPaged`、`GetBuilderMenu`、`GeneratePayload` 标记为可选
- **AND** 其余方法标记为必需

#### Scenario: 服务名不带版本号

- **WHEN** 检查五套服务的清单
- **THEN** 服务名为 `vb.ListenerWorkerService` 等固定名称，不带 `v1` / `v2` 后缀
- **AND** 版本身份由 `WorkerStatus.spec` 承担

### Requirement: SDK 在启动期校验固定 RPC 方法集

五类 SDK 包的装配入口 MUST 在 gRPC 服务注册完成后、开始监听前校验该服务实际注册的方法集与 `spec/rpc-manifest.json` 完全一致。缺失方法或出现清单之外的方法 MUST 导致装配失败并返回可读错误，节点 MUST NOT 以不合规方法集上线。

校验 MUST 是纯本地的（不拨号、不依赖 master），且 MUST NOT 因网络、配置或使用者业务实现而误报。五类包 MUST 使用同一份校验实现，MUST NOT 各自维护方法名常量表。

#### Scenario: 服务注册缺失方法时拒绝启动

- **WHEN** 某 SDK 包的注册逻辑漏掉一个必需方法
- **THEN** 装配入口返回错误并指明缺失的方法
- **AND** 节点不会进入监听状态

#### Scenario: 注册了清单之外的方法时拒绝启动

- **WHEN** 使用者在同一服务名下额外注册了未在 proto 中定义的方法
- **THEN** 装配入口返回错误并指明多余的方法

#### Scenario: 合规节点启动无额外网络依赖

- **WHEN** 合规节点在完全离线的环境启动
- **THEN** 启动期契约校验通过，无需联系 master 或任何外部服务

### Requirement: SDK 提供外部节点合规检查工具

SDK MUST 提供 `workercheck` 命令，接受目标地址、16 位接入密钥与节点类别，按固定 RPC 方法表拨号检查任意节点（包括不使用 SDK 实现的节点）。检查 MUST 至少覆盖：错误密钥被拒绝（`UNAUTHENTICATED`）、`GetStatus` 返回的 `kind` 与 `spec` 符合类别、`meta_json` 可解析、`capability_json` 通过 `xt-caps/v1` 校验、全部必需方法可调用、可选方法返回业务结果或 `UNIMPLEMENTED`。

必需方法调用失败（`UNIMPLEMENTED`、`UNKNOWN`、连接失败）MUST 判定为不合规并以非 0 退出；可选方法返回 `UNIMPLEMENTED` MUST 判定为合规降级。输出 MUST 逐项列出方法、结果与结论，MUST NOT 回显接入密钥、会话凭证或任务内容中的凭据字段。

#### Scenario: 合规节点通过检查

- **WHEN** 对用 SDK 装配的监听器节点执行 `workercheck -addr <addr> -key <key> -kind listener`
- **THEN** 全部必需方法通过，可选方法按实际实现通过或标记为降级
- **AND** 命令以 0 退出

#### Scenario: 错误密钥被拒绝

- **WHEN** 使用错误的接入密钥执行检查
- **THEN** 所有调用返回 `UNAUTHENTICATED`，工具报告鉴权失败并以非 0 退出
- **AND** 输出中不出现所使用的密钥

#### Scenario: 缺少必需方法的节点被判不合规

- **WHEN** 目标节点没有实现某个必需方法（返回 `UNIMPLEMENTED`）
- **THEN** 工具把该项标记为不合规并以非 0 退出

### Requirement: SDK 规范文档版本化且与实现同步

SDK MUST 在 `spec/` 下提供带版本标识的规范文档：RPC 总则、五类服务的逐方法规范、监听器插件加载标准、监听器载荷生成标准、插件开发标准与合规等级说明。规范 MUST 使用 `MUST` / `MUST NOT` / `SHOULD` / `MAY` 表达约束，并 MUST 声明所对应的契约版本（`xt-worker-contract/v1`）。

RPC 语义、方法可选性、错误语义或任务内容格式变化时，同一变更 MUST 同时更新：`sdk/proto/*.proto`（若涉及消息）、`sdk/spec/` 对应文档、`spec/rpc-manifest.json` 与 `CHANGELOG.md`。SDK MUST NOT 在 `README.md` 或 `docs/` 中保留与当前架构不一致的鉴权描述（部署级共享令牌、进程间 TLS、双令牌、`cert_dir`、`rpc_token`）。

`docs/rpc-spec.md` 是主仓规范的**分发副本**，MUST 在文件头声明事实来源；副本 MUST 与主仓正文保持同步，仅允许模块内路径前缀改写。

#### Scenario: 规范变更与实现同步

- **WHEN** 有人改变某个 RPC 的可选性或错误语义
- **THEN** 同一变更包含 spec 文档、manifest 与 CHANGELOG 的更新
- **AND** `go test ./conformance/` 能检出 manifest 与 proto 的漂移

#### Scenario: 文档不再描述已下线的鉴权方式

- **WHEN** 检索 SDK 的 `README.md` 与 `docs/`
- **THEN** 不出现 `rpc_token`、`XT_RPC_TOKEN`、进程间 TLS、双令牌鉴权或 `cert_dir` 作为节点配置项的描述
- **AND** 进程间通讯只描述为「明文 gRPC + 本节点 16 位 access_key」

#### Scenario: 分发副本标注来源

- **WHEN** 开发者打开 `sdk/docs/rpc-spec.md`
- **THEN** 文件头声明事实来源是平台主仓的 `docs/rpc-spec.md`
- **AND** 正文与主仓规范语义一致

#### Scenario: 插件开发标准随 SDK 交付

- **WHEN** 第三方插件作者查阅 SDK 的 `spec/` 目录
- **THEN** 其中 MUST 有插件开发标准文档，覆盖插件包结构、配置字段、参数类型与打包、载荷校验与打包流程
- **AND** 该文档 MUST 与插件开发包的实际行为一致

### Requirement: 监听器 SDK 提供插件加载规范与辅助类型

`sdk/listenerworker` MUST 提供监听器侧的插件加载（任务类型 `0xA8`）规范与辅助类型，至少包含：任务类型常量、五段内容格式说明、监听器的转发义务、任务标识与结果关联、能力声明要求与测试向量。

规范 MUST 声明 `0xA8` 的五段内容格式为 `文件节点数据面地址|一次性拉取凭据|文件类型|执行方式|参数`，参数段在最后且允许包含 `|`；监听器 MUST NOT 按 `|` 重新切分或截断参数段（转发路径根本不解析内容）。

SDK MUST 提供 `PluginLoadTask` 的编解码与校验，供测试、诊断与工具使用；该能力 MUST NOT 被 SDK 的 `SendCommand` 转发路径调用。包文档 MUST 明确标注「不得用于改写转发内容」。

#### Scenario: 辅助类型不进入转发路径

- **WHEN** 检查 `listenerworker` 的 `SendCommand` 实现
- **THEN** 它不调用 `ParsePluginLoadTask` / `Content()` / `ValidatePluginLoadTask`
- **AND** 原始 `content` 被原样入队

#### Scenario: 参数段允许分隔符

- **WHEN** 0xA8 内容为 `addr|32hex|elf|sh|a | b`
- **THEN** 解析结果的第 5 段为 `a | b`
- **AND** 校验通过

#### Scenario: 凭据形状非法时校验失败

- **WHEN** 第 2 段不是 32 位十六进制
- **THEN** `ValidatePluginLoadTask` 返回可读错误
- **AND** 错误信息不回显凭据本体

### Requirement: 监听器对 0xA8 内容只做不透明中转

监听器 MUST 把 `SendCommand` 的 `content` 视为不透明字节串：原样入队、原样送达，MUST NOT 解析、重排、截断、补全、转义或替换其中任何字段。

监听器 MUST NOT 消费、持久化或记录第 2 段的文件面凭据，MUST NOT 代替后门访问文件节点，MUST NOT 解析 BOF 参数、文件类型或执行方式并据此改变任务行为。任务日志、`GetTaskResults` 与错误信息中的凭据段 MUST 脱敏。任务日志的持久化副本 MUST NOT 保留 BOF 插件第 5 段的参数正文，MUST 只保留其字节数；该脱敏 MUST 只作用于持久化副本，MUST NOT 影响入队与送达的内容。

#### Scenario: 监听器原样中转插件加载任务

- **WHEN** master 下发 `0xA8` 且内容含 `|` 分隔的五段
- **THEN** 监听器入队与送达的内容与请求逐字节一致
- **AND** 监听器不解析 base64、不校验插件类型、不改写参数段

#### Scenario: 凭据不回显

- **WHEN** 监听器记录任务日志或返回错误
- **THEN** 日志与错误信息 MUST NOT 包含第 2 段凭据
- **AND** 监听器 MUST NOT 把凭据保存到磁盘或长期内存表

#### Scenario: 未知任务类型不被丢弃

- **WHEN** master 下发一个监听器不认识的任务类型
- **THEN** 监听器仍原样入队与送达
- **AND** 由后门回报「不支持」，监听器不会因类型未知而拒收

#### Scenario: 任务日志不保留 BOF 参数正文

- **WHEN** 监听器把 BOF 插件的 `0xA8` 任务写入任务日志
- **THEN** 落库的持久化副本 MUST NOT 包含第 5 段的参数正文，只保留其字节数
- **AND** 监听器入队的内容 MUST 仍与请求逐字节一致，后门据此完成数据面握手

### Requirement: 监听器插件加载的能力声明与任务关联

监听器 MUST 仅在自身通道能够把 `0xA8` 原样送达后门时，才在 `capability_json` 中声明 `plugin.load`；SDK MUST NOT 为监听器强制补上该操作。

`SendCommand` 成功入队后 MUST 在 `Ack.task_id` 回传稳定任务标识；`GetTaskResults` MUST 能按该标识取回结果。`task_id` MUST NOT 使用后门回报用的内部纳秒令牌，MUST NOT 每次查询变化。

#### Scenario: 能力声明与实际通道一致

- **WHEN** 监听器声明 `plugin.load` 能力
- **THEN** 它的通道必须能把 `0xA8` 原样送达后门
- **AND** 不支持该任务的监听器 MUST NOT 声明 `plugin.load`

#### Scenario: 稳定任务标识

- **WHEN** 同一个任务被多次查询
- **THEN** 返回的 `task_id` 保持一致
- **AND** 可按该 `task_id` 精确取回对应结果

### Requirement: 监听器 SDK 提供载荷生成规范

`sdk/listenerworker` 的 `Builder` 可选接口 MUST 按 `builder-menu/v1` 实现：`GetBuilderMenu` 返回固定五段菜单（目标系统、系统架构、编译选项、载荷生成、特殊参数），`GeneratePayload` 按菜单键生成产物并二次校验 payload/os/arch/编译选项。菜单结构 MUST 通过 `workersdk.ValidateBuilderMenu` 的约束。

未实现 `Builder` 时对应 RPC MUST 返回 `UNIMPLEMENTED`，且能力清单 MUST NOT 声明 `implant.menu` / `implant.generate`。实现 `Builder` 的节点 MUST 在 `Options.Features` 声明 `builder_v1`；声明与实现不一致时 SDK MUST 拒绝启动。

#### Scenario: 未实现 Builder 的节点正确降级

- **WHEN** 监听器未实现 `Builder`
- **THEN** `GetBuilderMenu` / `GeneratePayload` 返回 `UNIMPLEMENTED`
- **AND** 能力清单不含 `implant.menu` / `implant.generate`

#### Scenario: 实现 Builder 必须声明特征

- **WHEN** 监听器实现了 `Builder` 但未声明 `builder_v1`
- **THEN** SDK 拒绝启动并指出特征与实现不一致

#### Scenario: 非法生成请求不产生产物

- **WHEN** `GeneratePayload` 的 `payload` 不在菜单中，或选中的编译选项被禁用
- **THEN** 返回 `ok=false` 且不产生产物
- **AND** MUST NOT 返回 `UNIMPLEMENTED`

### Requirement: 监听器载荷生成的产物落库

实现 `Builder` 的节点 MUST 经 `GeneratePayloadReq.push_grants` 的一次性凭据把产物写入文件节点数据面：通用产物落 `trojan` 分区，`windows_shellcode` / `stager` 另写 `shellcode` 常驻 key。

监听器 MUST NOT 要求或持有文件节点接入密钥，MUST NOT 回退到控制面对象写入。成功响应 MUST 只含产物元信息（对象 key、文件名、大小、sha256、产物角色），MUST NOT 含下载凭证、数据面地址、产物字节或推送凭据。

#### Scenario: 产物经数据面凭据落库

- **WHEN** 监听器生成产物并收到 `push_grants`
- **THEN** 它用一次性凭据把产物推到文件节点数据面
- **AND** 应答不含下载凭证、数据面地址、产物字节或推送凭据

#### Scenario: 缺推送凭据时失败

- **WHEN** `GeneratePayload` 请求缺少 `push_grants`
- **THEN** 节点返回 `ok=false` + 可读原因
- **AND** MUST NOT 回退到控制面写入或本地留存产物

### Requirement: SDK 提供节点控制台命令注册与固定 help 命令

`sdk/workersdk` 底座包 MUST 提供节点控制台的命令注册与执行设施：`ConsoleCommand`（名称、摘要、用法、执行函数）、`ConsoleRegistry`（启动期校验后不可变）与 `ConsoleExecutor`（统一执行护栏）。注册校验 MUST 拒绝：名称不匹配 `^[a-z0-9_-]{1,32}$`、与保留名 `help` 冲突、重名、摘要为空、执行函数为 nil——任一不符 MUST 在节点启动期失败，MUST NOT 带病运行。

`ConsoleExecutor.Exec` MUST 依次提供：命令行长度上限（4096 字节）与空命令校验、引号感知的行解析（支持单/双引号与双引号内转义，未闭合报错）、固定 `help` 渲染（不占执行预算）、执行时长预算（取调用方剩余 deadline 减安全余量与绝对上限 25 秒的较小值）、执行期 panic 恢复（转为业务失败，节点进程存活）、输出 64KiB 截断。执行前 MUST 经装配方注入的日志回调记录命令行与操作员，MUST NOT 记录输出正文。

`sdk/listenerworker` MUST 以可选接口 `ConsoleProvider`（返回命令集）暴露该能力：未实现时 `ConsoleExec` 回 `UNIMPLEMENTED`；实现时 MUST 同时在 `Options.Features` 声明 `workersdk.FeatureConsoleV1`，启动期一致性校验对「实现未声明」与「声明未实现」两个方向都 MUST 拒绝启动。该特征进入 `meta_json.features` 供前端提示，MUST NOT 作为入口显隐的硬性依据。

#### Scenario: 非法注册拒绝启动

- **WHEN** 使用者注册名为 `help`、含大写、超长或与既有命令重名的命令
- **THEN** 注册表构建返回可读错误，节点启动失败
- **AND** 错误信息点名不合法的命令名

#### Scenario: 未实现可选接口回 UNIMPLEMENTED

- **WHEN** 使用者的 Service 只实现必需方法，master 调用 `ConsoleExec`
- **THEN** SDK 的 gRPC 适配层返回 `UNIMPLEMENTED`
- **AND** 其余必需方法行为不变

#### Scenario: 特征与实现的一致性校验

- **WHEN** 使用者实现了 `ConsoleProvider` 但未声明 `console_v1`，或声明了 `console_v1` 但未实现
- **THEN** 装配在启动期失败并给出一致性错误
- **AND** 节点不会以「行为与声明不符」的状态上线

#### Scenario: help 列出全部命令

- **WHEN** 操作员执行 `help`
- **THEN** 输出按名称字典序列出全部已注册命令（含 help 自身）与一行摘要
- **AND** `help <命令名>` 返回该命令的摘要与用法两行，未知名报错

#### Scenario: 超时以业务失败回报

- **WHEN** 某命令执行超过节点侧预算
- **THEN** `Exec` 返回 `ok=false` 的超时结果
- **AND** 不产生 gRPC 错误码，master 侧 deadline 不会到期

### Requirement: SDK 规范载明注入分发物的生命周期与落点

`sdk/spec/rpc/fileworker.md` 的桶语义章节 MUST 载明 temp 分区注入分发物的识别前缀、30 分钟自动失效、100 MiB 合计上限与最老优先淘汰规则，与平台主仓的对象存储能力保持一致。`sdk/spec/listener-builder.md` 的产物推送语义 MUST 载明：`shellcode_credential` 绑定非常驻对象 key（注入或克隆流程）时产物 MUST 落在该绑定 key 下，`shellcode_object_key` MUST 回填本次实际落地的对象 key；该文档 MUST NOT 再把常驻对象 key 表述为注入或克隆链路的取件地址。上述规范变化 MUST 同步记录到 `sdk/CHANGELOG.md`。

#### Scenario: 文件节点 SDK 规范载明分发物生命周期

- **WHEN** 第三方实现者阅读 `sdk/spec/rpc/fileworker.md`
- **THEN** 文档 MUST 说明 temp 分区注入分发物的识别前缀、失效时长、容量上限与淘汰顺序
- **AND** 该描述 MUST 与平台主仓的对象存储能力一致

#### Scenario: 监听器 SDK 规范载明绑定 key 的落点

- **WHEN** 第三方实现者阅读 `sdk/spec/listener-builder.md` 的产物推送语义
- **THEN** 文档 MUST 说明 `shellcode_credential` 绑定非常驻 key 时产物落在该绑定 key 下
- **AND** MUST 说明响应中的 `shellcode_object_key` 回填本次实际落地的对象 key

#### Scenario: 常驻 key 不再被表述为注入取件地址

- **WHEN** 检索 `sdk/spec/listener-builder.md` 中关于常驻对象 key 的表述
- **THEN** 该文档 MUST NOT 把常驻对象 key 说成注入或克隆链路的取件地址
- **AND** 该表述 MUST 与平台主仓「注入 MUST NOT 取用常驻对象 key」的既有要求一致

#### Scenario: SDK 规范变化同步 CHANGELOG

- **WHEN** 本次规范内容落定
- **THEN** `sdk/CHANGELOG.md` MUST 记录该规范变化
- **AND** 该条目 MUST NOT 声称 RPC 方法集或 manifest 发生变化

### Requirement: SDK 交付插件开发包

SDK 模块 MUST 交付一个面向第三方插件作者的插件开发包，MUST 包含：统一的插件包配置模型与清单、参数打包、载荷校验、插件包打包能力、插件构建命令、Beacon API 头文件，以及 BOF 与 ELF 两类示例。该包 MUST 以可被仓外模块导入的公开包形式提供，MUST NOT 依赖平台主仓 `internal/` 下的任何包。SDK 的 `README.md` MUST 列出该包与其构建命令，SDK 的 `Makefile` MUST 提供构建该包与命令的入口。

#### Scenario: 仓外模块可导入插件开发包

- **WHEN** 仓外模块导入插件开发包
- **THEN** 导入 MUST 成功
- **AND** MUST NOT 需要平台主仓的源码

#### Scenario: SDK 文档与构建入口覆盖插件开发包

- **WHEN** 开发者阅读 SDK 的 `README.md` 与 `Makefile`
- **THEN** 两者 MUST 指出插件开发包的导入路径、示例位置与插件构建命令的用法

#### Scenario: 插件构建命令随 SDK 分发

- **WHEN** 开发者只拿到 SDK 目录
- **THEN** 其 MUST 能构建并运行插件构建命令以产出插件包
- **AND** MUST NOT 需要平台主仓或任何额外依赖

### Requirement: 监听器 SDK 提供横向链路可选接口

`listenerworker` MUST 提供可选接口 `LateralProvider`，方法与 `ListenerWorkerService` 的四个可选 RPC 逐字对应：

```go
type LateralProvider interface {
    CreateLateralLink(ctx context.Context, req *pb.CreateLateralLinkReq) (*pb.CreateLateralLinkRsp, error)
    RevokeLateralLink(ctx context.Context, req *pb.LateralLinkReq) (*pb.Ack, error)
    ListLateralLinks(ctx context.Context, req *pb.ListLateralLinksReq) (*pb.LateralLinkList, error)
    GetLateralTask(ctx context.Context, req *pb.LateralLinkReq) (*pb.LateralTaskRsp, error)
}
```

实现它 MUST 在 `Options.Features` 声明 `workersdk.FeatureLateralV1`（`lateral_v1`）；声明与实现不一致时 SDK MUST 拒绝启动并给出可读原因。未实现时四个 RPC MUST 由 SDK 回 `codes.Unimplemented`，master 走既有可选能力降级。实现 `lateral_v1` 的节点 MUST 同时实现 `Builder`（叶子载荷由本节点编译）；SDK SHOULD 在启动期校验 `lateral_v1 ⇒ builder_v1`，不满足时拒绝启动。

`LateralProvider` MUST NOT 承担 master 侧编排（payload 下载、权限、审计、MCP）；它只实现节点本地的链路铸造、载荷编译、链路会话与台账。

#### Scenario: 实现并声明

- **WHEN** 第三方 listener 实现 `LateralProvider` 并在 `Features` 中声明 `lateral_v1`
- **THEN** SDK MUST 正常启动并注册四个 RPC
- **AND** `GetStatus.meta_json.features` MUST 含 `lateral_v1`

#### Scenario: 声明但未实现

- **WHEN** 节点声明 `lateral_v1` 但服务类型没有实现 `LateralProvider`
- **THEN** SDK MUST 拒绝启动
- **AND** MUST NOT 留到运行期再回 `UNIMPLEMENTED`

#### Scenario: 未声明但实现

- **WHEN** 节点实现了 `LateralProvider` 但未声明 `lateral_v1`
- **THEN** SDK MUST 拒绝启动或要求显式声明（二者取其一并保持一致）
- **AND** MUST NOT 出现「能力可用但 master 看不到特征」的状态

#### Scenario: 未实现时降级

- **WHEN** 旧节点未实现 `LateralProvider`
- **THEN** 四个 RPC MUST 回 `UNIMPLEMENTED`
- **AND** 其余必需方法与可选方法（分页/Builder/控制台）MUST 不受影响

### Requirement: SDK 提供 xt-lateral/v1 链路实现包

SDK MUST 新增 `sdk/lateral` 包，作为链路协议的可复用实现，至少包含：

- `Config`：`LinkID`、`LinkKey`、`Transport`、`Direction`、`Address`、`ConnectTimeout`、`RetryInterval`、`MaxFrameBytes`；
- `Dial(ctx, cfg) (*Link, error)`：建立传输、完成 `xt-lateral/v1` 握手；
- `Link.OpenStream(purpose) (net.Conn, error)`：打开控制面/数据面 stream；
- `Link.Close()`、`Link.State()`；
- `Transport` 接口与内置 TCP 传输；SMB 传输由 Windows 构建标签的实现者提供，MUST NOT 破坏非 Windows 构建。

`Link` 的 stream MUST 实现 `net.Conn`，使叶子可以把它直接交给既有 HTTP 客户端或任意控制面协议。`sdk/lateral` MUST NOT 包含主机台账、任务队列、master RPC、链路编排、载荷编译或 UI；MUST NOT 读取 worker 的 `node_secret`。`sdk/lateral/task` MAY 提供 `0xB6`/`0xB7` 内容编解码，但 MUST 仅用于测试、诊断与工具，MUST NOT 进入 worker 的原样转发路径。

#### Scenario: 叶子用 TCP bind 建立链路

- **WHEN** 叶子使用 `sdk/lateral` 的 TCP bind 配置启动
- **THEN** 它 MUST 在 `Address` 上监听并接受父级连接
- **AND** 在连接上完成握手后返回可用 `Link`
- **AND** `OpenStream(control)` MUST 返回一个可读写的 `net.Conn`

#### Scenario: 多 stream 复用

- **WHEN** 叶子需要第二条控制连接
- **THEN** 它 MUST 调用 `OpenStream(control)` 而不是重新 `Dial`
- **AND** 两条 stream MUST 复用同一条链路握手与密钥

#### Scenario: 非 Windows 构建

- **WHEN** 在 Linux 上编译 `sdk/lateral`
- **THEN** SMB 相关代码 MUST 被构建标签排除
- **AND** TCP 传输与协议核心 MUST 正常编译、测试通过

### Requirement: 横向标准随 SDK 规范交付并纳入合规检查

SDK MUST 新增 `sdk/spec/lateral-movement.md` 作为 `xt-lateral/v1` 的规范正文，并同步更新：

- `sdk/spec/README.md` 的阅读顺序与文档关系；
- `sdk/spec/rpc/listenerworker.md` 的方法表（4 个可选方法）与语义；
- `sdk/spec/rpc-manifest.json`（`cd sdk && make spec` 重新生成）；
- `sdk/CHANGELOG.md`（版本与变更条目）；
- `sdk/docs/rpc-spec.md`（主仓规范副本）。

`sdk/conformance` MUST 把四个方法列为可选方法并校验：实现 `lateral_v1` 的节点必须四个方法都存在；未实现的节点必须回 `UNIMPLEMENTED`。`sdk/cmd/workercheck` SHOULD 对声明 `lateral_v1` 的节点调用 `ListLateralLinks`（空列表通过），方法缺失判不合规；MUST NOT 在检查中创建/撤销真实链路。

#### Scenario: 规范与实现同步

- **WHEN** 修改 `sdk/proto/listenerworker.proto` 的横向方法或字段
- **THEN** `sdk/spec/rpc-manifest.json` MUST 由 `make spec` 重新生成且无漂移
- **AND** `sdk/spec/rpc/listenerworker.md` 与 `sdk/spec/lateral-movement.md` MUST 同步更新
- **AND** `sdk/CHANGELOG.md` MUST 记录该变更

#### Scenario: 合规节点通过检查

- **WHEN** 对声明 `lateral_v1` 的节点运行 `workercheck`
- **THEN** 检查 MUST 调通 `ListLateralLinks`
- **AND** 四个方法缺失任一 MUST 判不合规

#### Scenario: 未实现节点不被误判

- **WHEN** 节点未声明 `lateral_v1`
- **THEN** `workercheck` MUST NOT 要求四个方法存在
- **AND** MUST NOT 因可选方法缺失判不合规

### Requirement: 规范文档与清单同步

`sdk/spec/lateral-movement.md` MUST 新增「投递自动化」章节（technique 矩阵、0xB8 内容格式、清理语义、temp 桶二次推送、失败回滚）；`sdk/spec/` MUST 同步凭据本契约（并入 lateral 章节或独立文档）；`cd sdk && make spec` 重生成 `rpc-manifest.json`；`sdk/CHANGELOG.md` 记录新增能力；`cd sdk && make check` MUST 保持通过。

#### Scenario: 契约漂移检查

- **WHEN** 运行 `cd sdk && make check`
- **THEN** 契约漂移检查 MUST 通过（manifest 与 proto 一致）
- **AND** 单测与 vet MUST 全绿

### Requirement: SDK 提供主机后门指令注册、固定命令与 help 渲染

`sdk/workersdk` 底座包 MUST 提供主机后门指令的注册与执行设施：`HostCommand`（名称、摘要、用法、参数模式、主机可用性函数、执行函数）、`HostTask`（任务类型与内容）、`HostCommandRegistry`（启动期校验后不可变）、`HostCommandExecutor`（统一执行护栏）、`HostView`（主机平台/架构/能力视图）与 `TaskQueuer`（入队回调）。

注册校验 MUST 拒绝：名称不匹配 `^[a-z0-9_-]{1,32}$`、与保留名 `help` 冲突、重名、摘要为空/含换行/超过 120 字、执行函数为 nil、缺少固定指令 `shell` 或 `execute`、`shell` 未声明 `RawArgs=true`、`execute` 未声明 `RawArgs=false`——任一不符 MUST 在节点启动期失败，MUST NOT 带病运行。

`HostCommandExecutor.Exec` MUST 依次提供：指令行长度上限（64 KiB）与空指令校验、指令名大小写不敏感匹配、引号感知的参数解析（`shell` 按原文透传、不解析）、固定指令必填参数校验（`shell` 余下原文非空、`execute` 至少一个路径参数，否则以业务失败回报用法错误）、按主机可用性标注的固定 `help` 渲染（不占执行预算；`Usage` 为空时回退为指令名）、执行时长预算（取调用方剩余 deadline 减安全余量与绝对上限 10 秒的较小值）、执行期 panic 恢复（转为业务失败，节点进程存活）、输出 64 KiB 截断、任务类型非空校验。执行器 MUST 通过装配方提供的 `TaskQueuer` 回调和既有 `SendCommand` 入队，MUST NOT 自行建队列。执行前 MUST 经装配方注入的日志回调记录操作员与命令行，MUST NOT 记录输出正文。

`HostCommandResult` 的 `Output` 与 `Task` MUST 至多一个非空；两者同时给出 MUST 视为指令实现错误并以业务失败拒绝，MUST NOT 静默丢弃其中一个。

`HostCommand.Run` 与 `Available` 的并发安全 MUST 由实现者保证（执行器允许多条指令并发执行）；`HostCommandExecutor` 本身 MUST 并发安全。

`help` MUST 接受零个或一个参数；多个参数 MUST 以业务失败回报 `用法：help [指令名]`。

`sdk/listenerworker` MUST 以可选接口 `HostCommandProvider`（返回命令集）暴露该能力：未实现时 `HostExec` 回 `UNIMPLEMENTED`；实现时 MUST 同时在 `Options.Features` 声明 `workersdk.FeatureHostCommandV1`（`host_command_v1`），启动期一致性校验对「实现未声明」与「声明未实现」两个方向都 MUST 拒绝启动。SDK 的 `HostExec` 适配层 MUST 用 `GetHostInfo` 构造主机视图，并把 `TaskQueuer` 接到使用者的 `Service.SendCommand`；该特征进入 `meta_json.features` 供前端提示，MUST NOT 作为入口显隐的硬性依据。

#### Scenario: 非法注册拒绝启动

- **WHEN** 使用者注册缺少 `shell` 或 `execute` 的命令集、注册 `help`、使用大写/超长名称或让 `shell` 声明非原文参数
- **THEN** 注册表构建返回可读错误，节点启动失败
- **AND** 错误信息点名不合法的指令或缺失项

#### Scenario: shell 原文透传

- **WHEN** 使用者把 `shell` 注册为 `RawArgs=true`，操作员输入 `shell echo "a b"`
- **THEN** 执行器 MUST 把 `Raw` 设为 `echo "a b"`（保留引号）
- **AND** `shell` 的执行函数 SHOULD 以该原文生成任务内容

#### Scenario: execute 引号分词

- **WHEN** 使用者把 `execute` 注册为 `RawArgs=false`，操作员输入 `execute "C:\Program Files\a.exe" -x`
- **THEN** 执行器 MUST 解析出参数 `["C:\Program Files\a.exe", "-x"]`

#### Scenario: 未实现可选接口回 UNIMPLEMENTED

- **WHEN** 使用者的 Service 只实现必需方法，master 调用 `HostExec`
- **THEN** SDK 的 gRPC 适配层 MUST 返回 `UNIMPLEMENTED`
- **AND** 其余必需方法行为不变

#### Scenario: 特征与实现的一致性校验

- **WHEN** 使用者实现了 `HostCommandProvider` 但未声明 `host_command_v1`，或声明了却未实现
- **THEN** 装配 MUST 在启动期失败并给出一致性错误
- **AND** 节点 MUST NOT 以「行为与声明不符」的状态上线

#### Scenario: 队列回调失败转为业务失败

- **WHEN** 指令执行函数返回任务，但 `TaskQueuer`（`SendCommand`）返回主机离线/队列满
- **THEN** 执行器 MUST 返回 `ok=false` 与该可读原因
- **AND** MUST NOT 返回 gRPC 错误码

#### Scenario: help 标注主机不可用

- **WHEN** 某条自定义指令的 `Available(host)` 对当前主机返回 false
- **THEN** 无参数 `help` MUST 仍列出该指令并标注「当前主机不可用」
- **AND** 直接下发该指令 MUST 以业务失败回报「当前主机不可用」

#### Scenario: 超时以业务失败回报

- **WHEN** 某指令执行超过节点侧预算
- **THEN** `Exec` MUST 返回 `ok=false` 的超时结果
- **AND** MUST NOT 产生 gRPC 错误码，master 侧 deadline 不会到期

#### Scenario: 输出正文不落日志

- **WHEN** 任一指令执行完成
- **THEN** 注入的日志回调 MUST 只收到操作员与命令行
- **AND** MUST NOT 收到指令输出正文
