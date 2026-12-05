# Proposal

## Why

`sdk/` 已经是一个独立 Go 模块，也能被仓外工程用 `replace` 引入，但它还不是一个**可以交给第三方开发的独立项目**：没有版本号、没有变更记录、没有规范目录、没有机器可读的契约清单、没有合规检查工具。五套 RPC 到底"必须实现哪些方法、每个方法返回什么、什么算业务失败、什么算节点故障"仍散落在主仓 `docs/rpc-spec.md`、proto 注释和 SDK 代码注释里，第三方只能靠通读与试错。

更具体的问题：

1. **分发副本已经滞后**。`sdk/docs/rpc-spec.md` 与主仓正文不一致（缺了若干段，且仍大量出现 `sdk/` 前缀），`sdk/README.md` 与 `sdk/docs/worker-package.md` 还在讲已经下线的 `rpc_token`、进程间 TLS、双令牌与 `cert_dir`。第三方照着做会直接撞上"节点起不来 / master 拨不通"。
2. **没有强制约束**。SDK 的 `Service` 接口能保证必需方法在编译期实现，但"服务名是否正确、可选方法是否按 `UNIMPLEMENTED` 降级、`GetStatus` 是否声明了正确的 `kind/spec/meta_json/capability_json`、能力清单是否与实际实现一致"这些只能在 master 添加节点或调用时才暴露，失败表现往往是"节点离线""工具不可见"这类静默故障。
3. **监听器缺少插件加载标准**。监听器是唯一协议中立的可插拔节点，0xA8 插件加载与 `builder-menu/v1` 载荷生成是它最容易实现错的两块：任务内容必须原样中转，节点一旦解析、改写或丢弃字段，master 与后门之间的契约就断了；而 SDK 目前只在 `SendCommand` 注释里写了一句"内容由 master 拼好"，没有可执行的标准、常量与检查。
4. **项目化要素缺失**。没有 `Makefile`、`VERSION`、`CHANGELOG`、`.gitignore`、示例目录与合规检查入口，第三方拿到目录后不知道"从哪开始、怎么验证、怎么交付"。

不做的后果：每接入一个第三方节点，仍要重复踩同一批协议坑；监听器插件加载会因实现者各自解释 0xA8 内容而出现"任务下发成功、后门收不到/执行错"的不可观测故障；SDK 也无法作为一个独立项目对外发版与演进。

## What Changes

- **把 `sdk/` 整理为独立项目形态**：补齐 `README.md`（项目首页）、`Makefile`、`VERSION`、`CHANGELOG.md`、`.gitignore`、`examples/`，明确版本、构建、测试、合规检查与分发方式。
- **新增 `sdk/spec/` 规范标准（SDK 的事实来源之一）**：
  - `rpc-contract.md`：固定 RPC 总则（服务名、必需/可选方法、鉴权、错误语义、GetStatus 身份与能力声明、禁止事项）；
  - `rpc/{listenerworker,ptyworker,fileworker,ncworker,proxyworker}.md`：逐服务方法表、请求/应答语义、可选方法降级、业务错误与节点故障边界；
  - `listener-plugin-loading.md`：**监听器插件加载标准**——0xA8 五段内容、监听器的不透明中转义务、任务标识与结果关联、凭据卫生、能力声明与测试向量；
  - `listener-builder.md`：监听器载荷生成标准（`builder-menu/v1`、`GeneratePayload`、`push_grants` 数据面落库）；
  - `conformance.md`：合规等级（L0–L4）、检查清单与 `workercheck` 用法；
  - `rpc-manifest.json`：从 proto 生成的机读契约（服务、方法、请求/应答消息、必需/可选标记）。
- **新增 `sdk/conformance` 与 `sdk/cmd/workercheck`**：
  - 启动期自检：SDK 装配 gRPC 服务端后，校验已注册服务的方法集与 proto 契约逐项一致；不一致拒绝启动（防止 SDK 回归或使用者手工改注册）。
  - 外部合规检查：`workercheck` 按固定方法表拨号探测任意节点，校验鉴权 fail-closed、`GetStatus` 身份、必需方法与可选方法的行为，输出可读报告。
  - `sdk/cmd/specgen` 从 proto 描述符生成 `rpc-manifest.json`；测试断言清单与 proto 不漂移。
- **新增监听器插件加载标准代码**：`sdk/listenerworker/plugin.go` 提供 0xA8 任务类型常量、`PluginLoadTask` 五段内容的编解码与校验（明确标注**只供测试/工具使用，监听器转发路径 MUST 原样透传**），并附测试向量。
- **修正过时文档**：`sdk/README.md` 重写；`sdk/docs/rpc-spec.md` 与主仓同步并做模块内路径改写；`sdk/docs/worker-package.md` 删除 `rpc_token`/TLS/`cert_dir` 描述；五类 SDK 包文档去掉"进程间证书、双令牌"的残留表述。
- **示例目录**：`sdk/listenerworker/demo_tcp` 迁到 `sdk/examples/listener-tcp`，并演示插件加载任务能力声明与任务排队；新增 `sdk/examples/README.md`。

**不动**的协议面：`sdk/proto/*.proto` 的消息、字段、服务与方法集；后门路由下标、控制面 API[6]/数据面 RAPI[7]、任务类型（0x001–0xB5）与内容格式；`master` 与五类内置 worker 的运行行为；控制台前端。

## Capabilities

### New Capabilities

（无——本变更不新增系统能力，监听器插件加载标准归入 `worker-sdk` 的 SDK 规范要求，0xA8 的线上格式仍由 `beacon-protocol` 定义。）

### Modified Capabilities

- `worker-sdk`：新增「SDK 以独立项目形态交付」「SDK 提供固定 RPC 契约的机读清单与启动期校验」「SDK 提供外部合规检查工具」「SDK 规范文档版本化且与 proto/主仓规范同步」「监听器 SDK 提供插件加载与载荷生成标准」五项要求；并修正既有文档中与当前单令牌明文架构不一致的描述。

## Impact

- **协议面：零改动**。
  - `sdk/proto/*.proto` 与 `*.pb.go`：消息、字段、服务、方法集全部不变；
  - `docs/rpc-spec.md`：正文不变（SDK 副本同步与路径改写，不改变规范语义）；
  - Beacons 后门模板树（`internal/httpworker/builder/beacons/http/*/config/conf.go` 与 C stager 源码树）：零改动；
  - 路由下标、任务类型、token 传输位置、桶权限：零改动。
- **进程**：master 与五类内置 worker 行为不变。SDK 装配入口在启动期增加一次方法集自检：自检失败直接拒绝启动（把"注册错方法"挡在节点上线之前），合规节点无感知。
- **目录**：`sdk/` 新增 `spec/`、`conformance/`、`cmd/specgen`、`cmd/workercheck`、`examples/`、`VERSION`、`CHANGELOG.md`、`Makefile`、`.gitignore`；`listenerworker/demo_tcp` 迁到 `examples/listener-tcp`；新增 `listenerworker/plugin.go`。
- **文档**：`sdk/README.md`、`sdk/docs/rpc-spec.md`、`sdk/docs/worker-package.md`、`sdk/{listenerworker,ptyworker,fileworker,ncworker,proxyworker}/*.go` 包注释、`CLAUDE.md` 的 SDK 段、`docs/architecture.md` 的示例路径。
- **依赖**：不新增任何外部依赖；`conformance` 只依赖 SDK 现有的 `grpc` + `protobuf` + `proto`。
- **构建与分发**：`sdk/` 仍是独立 Go 模块，`vendor/` 继续随包；新增文件随目录整体分发。主仓通过 `replace` 引用 SDK，新增包不被主仓导入，主仓构建不强制重新 vendor；若执行 `go mod vendor` 则 SDK 新增包会同步进主仓 vendor。
- **兼容性**：第三方包路径与 `Service` 接口不变。已合规的节点无需改代码；本来就缺少方法、`kind/spec` 错误或能力清单不合规的实现会在启动期得到明确报错（此前是运行期静默失效）。
