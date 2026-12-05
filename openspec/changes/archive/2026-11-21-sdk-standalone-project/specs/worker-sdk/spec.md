# Spec Delta

## Purpose

把 `sdk/` 从"能单独编译的模块"提升为"可交给第三方独立开发的 worker 项目"：项目化骨架、固定 RPC 规范标准、机读契约、启动期与外部合规检查，以及监听器插件加载与载荷生成的可执行标准。本能力仍只覆盖节点进程的装配、身份与 RPC 控制面；节点纳管属 `worker-registry`，进程间通讯契约属 `rpc-contract`，被控端数据面属 `file-transfer` / `beacon-protocol`。

## ADDED Requirements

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

SDK MUST 在 `spec/` 下提供带版本标识的规范文档：RPC 总则、五类服务的逐方法规范、监听器插件加载标准、监听器载荷生成标准与合规等级说明。规范 MUST 使用 `MUST` / `MUST NOT` / `SHOULD` / `MAY` 表达约束，并 MUST 声明所对应的契约版本（`xt-worker-contract/v1`）。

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

监听器 MUST 把 `SendCommand` 的 `content` 视为不透明字节串：原样入队、原样送达、原样写回任务日志，MUST NOT 解析、重排、截断、补全、转义或替换其中任何字段。

监听器 MUST NOT 消费、持久化或记录第 2 段的文件面凭据，MUST NOT 代替后门访问文件节点，MUST NOT 解析 BOF 参数、文件类型或执行方式并据此改变任务行为。任务日志、`GetTaskResults` 与错误信息中的凭据段 MUST 脱敏。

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
