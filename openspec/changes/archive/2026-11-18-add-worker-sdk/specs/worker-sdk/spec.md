# Spec Delta

## ADDED Requirements

### Requirement: 按节点类型提供五个 SDK 包

平台 MUST 为五类 worker 节点各提供一个可被仓外模块导入的 SDK 包：`sdk/httpworker`、`sdk/ptyworker`、`sdk/fileworker`、`sdk/ncworker`、`sdk/proxyworker`。每个包 MUST 对应既有 RPC 规范中的一套服务（`HttpWorkerService` / `PtyWorkerService` / `FileWorkerService` / `NcWorkerService` / `ProxyWorkerService`），并 MUST 复用 `pkg/workersdk` 作为公共底座，MUST NOT 复制其配置读写、接入密钥、gRPC 装配或能力清单实现。

SDK 包 MUST NOT 依赖 `internal/` 下的任何包——仓外模块无法导入 `internal/`，依赖它等于让 SDK 不可用。

#### Scenario: 第三方按节点类型选择 SDK 包

- **WHEN** 开发者要实现一个端口转发代理节点
- **THEN** 其只需导入 `xuantong/sdk/proxyworker`，不接触其余四类包的任何代码

#### Scenario: SDK 不复制公共底座逻辑

- **WHEN** 检查 SDK 五个包的实现
- **THEN** 配置装载、接入密钥读写、双令牌 gRPC 装配、能力清单与菜单校验均调用 `pkg/workersdk` 的既有导出函数，无第二份实现

### Requirement: 使用者只实现业务接口，身份与端点由 SDK 声明

每个 SDK 包 MUST 定义一个业务接口（`Service`），其方法与该类型 RPC 规范的方法逐字对应（同名同参同返）。使用者 MUST NOT 需要自行实现 `GetStatus`——节点身份（`kind`、`spec`）、运行时长、平台资源摘要、公开端点信息（`meta_json`）与能力清单（`capability_json`）MUST 由 SDK 组装。

`kind` 与 `spec` MUST 取该类型的既有规范标识（`http`/`http/v1`、`pty`/`pty/v1`、`file`/`file/v2`、`nc`/`nc/v1`、`proxy`/`proxy/v1`），MUST NOT 由使用者自由填写——错误标识会导致 master 按规范标识路由时找不到对应服务。

#### Scenario: 使用者实现最小接口即成为合规节点

- **WHEN** 开发者实现 `ptyworker.Service` 的两个方法并调用 SDK 的装配入口
- **THEN** 节点启动后可被 master 添加，`GetStatus` 返回正确的 `kind=pty`、`spec=pty/v1` 与含公开端点的 `meta_json`

#### Scenario: 身份标识不由使用者填写

- **WHEN** 检查任一 SDK 包的 `Service` 接口
- **THEN** 其中不含 `GetStatus`，使用者无法把 `kind` 或 `spec` 写成非法值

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

节点对 master 声明的能力 MUST 由三部分共同构成：实现了哪些可选接口、显式声明的行为特征（features）、以及显式的额外能力清单。SDK MUST 在启动前校验三者的一致性：声明了某项能力特征却未实现对应接口（或反之）MUST 导致启动失败，MUST NOT 静默放行。

能力清单 MUST 通过既有的清单校验（`xt-caps/v1` 约束）后才可上报；不合规的清单 MUST 导致启动失败，MUST NOT 上报为「已声明但实际无效」的状态。

#### Scenario: 声明了能力特征但未实现对应接口

- **WHEN** 使用者声明了塑形配置下发的能力特征但未实现对应的可选接口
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

### Requirement: SDK 提供节点进程脚手架与自管装配两层入口

每个 SDK 包 MUST 提供两个装配入口：一个「一把梭」入口（负责本地配置的生成与回写、接入密钥文件的确保、进程间证书的确保与自愈、双令牌 gRPC 服务的启动、启动横幅与退出处理），以及一个只负责装配 gRPC 服务端的入口（供自行管理进程生命周期或需把 gRPC 挂入既有监听体系的使用者）。

接入密钥 MUST 存放于配置文件同目录的 `key.txt`，且 MUST 以该文件为唯一事实来源——与配置文件中记录的密钥不一致时以文件为准。密钥 MUST NOT 被写入任何日志、错误信息或启动横幅以外的输出。

进程间证书 MUST 由部署级共享令牌派生，缺失或不匹配时 MUST 自签自愈；MUST NOT 依赖分发证书文件。

#### Scenario: 首启生成配置与接入密钥

- **WHEN** 使用者在配置路径不存在时启动节点
- **THEN** SDK 生成一份带缺省值的本地配置并以受限权限回写，生成 `key.txt` 接入密钥，并在启动横幅中输出该密钥与「到 master 前端添加节点」的提示

#### Scenario: 密钥文件是唯一事实来源

- **WHEN** 配置文件记录的密钥与 `key.txt` 中的密钥不一致
- **THEN** 节点以 `key.txt` 为准，配置文件中的过期记录不影响实际鉴权

#### Scenario: 证书缺失时自愈

- **WHEN** 证书目录中缺少叶证书或叶证书与当前派生 CA 不匹配
- **THEN** SDK 重新签发并写入，节点正常启动

### Requirement: SDK 附带可编译示例与契约测试

每个 SDK 包 MUST 附带可编译运行的示例（Example 形式或独立示例目录），展示最小接入路径：实现业务接口 → 装配节点。

每个 SDK 包 MUST 附带契约测试，至少覆盖：节点身份与公开端点的组装正确性、能力清单的合法性与类型一致性、可选接口未实现时的 `UNIMPLEMENTED` 行为、错误令牌被拒绝而正确令牌放行。

#### Scenario: 示例可编译

- **WHEN** 运行 `go vet` 与 `go test` 覆盖 SDK 全部包
- **THEN** 示例作为编译期断言通过，示例中展示的接入路径与实际 API 一致

#### Scenario: 契约测试守住鉴权与降级

- **WHEN** 有人误改 SDK 的 gRPC 装配导致双令牌拦截器未挂上
- **THEN** 契约测试失败（错误令牌被放行），该回归在合并前被拦截

### Requirement: SDK 只覆盖 master RPC 控制面

SDK MUST NOT 承担节点的数据面实现（终端 WebSocket 端点、裸 TCP 反弹接管、文件直传端点、代理控制与数据隧道）。SDK MUST 在包文档中明示这一边界，并指向 RPC 通讯规范中对应章节供使用者参考。

SDK MUST NOT 改动任何既有协议面：RPC 方法与消息、后门路由下标、控制面与数据面路由、任务类型、令牌传输位置、桶权限均保持不变。

#### Scenario: 数据面边界在文档中可见

- **WHEN** 使用者阅读任一 SDK 包的包文档
- **THEN** 文档明示该包只覆盖 master RPC 控制面，数据面协议需按 RPC 通讯规范自行实现

#### Scenario: 本次变更不动协议面

- **WHEN** 检查本次变更的改动范围
- **THEN** `pkg/proto`、RPC 通讯规范文档与后门模板树均无改动，既有六进程代码与规范标识均未变化
