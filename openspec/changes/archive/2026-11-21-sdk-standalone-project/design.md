# Design

## 目标形态

```
sdk/                              独立 Go 模块（module xuantong/sdk），整个目录可交付
├── README.md                     项目首页：接入路径、包清单、验证与分发
├── Makefile  VERSION  CHANGELOG  版本与工程入口
├── spec/                         规范标准（本项目的契约事实来源）
│   ├── README.md                 规范体系、版本、阅读顺序
│   ├── rpc-contract.md           固定 RPC 总则与禁止事项
│   ├── rpc/*.md                  五类服务逐方法规范
│   ├── listener-plugin-loading.md 监听器插件加载（0xA8）标准
│   ├── listener-builder.md       监听器载荷生成（builder-menu/v1）标准
│   ├── conformance.md            合规等级与检查方法
│   └── rpc-manifest.json         从 proto 生成的机读契约
├── conformance/                  契约校验实现（启动期自检 + 外部探测）
├── cmd/{specgen,workercheck}/    清单生成与合规检查 CLI
├── examples/listener-tcp/        可运行的 tcp 监听器示例
├── proto/ workersdk/ rpc/ ...    既有共享底座（不变）
├── {listenerworker,ptyworker,fileworker,ncworker,proxyworker}/  五类 SDK 包
└── docs/                         分发副本与安装包规范
```

## 取舍一：proto 是机读事实来源，spec 是语义事实来源

`proto` 定义服务、方法、消息与字段，是 master 与 worker 之间**唯一的机读契约**；`spec/*.md` 解释每个方法的语义、错误边界与调用时序，是开发者**唯一需要通读**的规范。两者不是二选一：

- `rpc-manifest.json` 由 `cmd/specgen` 从编译后的 proto 描述符生成，方法是枚举而不是手抄；
- `conformance` 在启动期把"实际注册的方法集"与 proto 描述符比对，防止 SDK 代码或使用者的注册方式偏离契约；
- 测试断言签入的 `rpc-manifest.json` 与当前 proto 逐字节一致，proto 一改，清单不更新就会失败。

这样既不会出现"文档写了但 proto 没有"的假要求，也不会出现"proto 有但没人知道怎么实现"的黑盒方法。

## 取舍二：启动期自检 + 外部检查，而不是只做文档约束

只在 spec 里写 MUST 不足以让第三方节点"严格按固定 RPC 开发"。两道检查分别覆盖两类风险：

- **启动期自检**（`conformance.CheckServer`）：SDK 自己注册的服务必须与方法表逐项一致。它防的是 SDK 回归（升级 gRPC 生成代码时漏注册）与绕过 SDK 的手工注册；不一致直接拒绝启动，不合规节点根本不会上线。
- **外部检查**（`workercheck`）：对已启动的节点按方法表逐个探测，区分"未实现（UNIMPLEMENTED，可选方法允许）"与"服务/方法缺失（探测失败）"，并校验 `GetStatus` 的 `kind/spec/meta_json/capability_json`。它服务于不使用 SDK、或用别的语言实现节点的开发者。

外部检查**不替代**启动期自检，也不会自动修改节点：它只输出报告与退出码，适合放进第三方 CI。

## 取舍三：监听器对 0xA8 内容只做不透明中转

监听器是协议中立的：它不知道后门支持哪些任务、也不应该知道。0xA8 的五段内容（数据面地址、凭据、文件类型、执行方式、参数）是 **master 与后门之间**的契约，监听器只负责把它原样入队、原样送达、按 `(host_id, token)` 回写结果。因此：

- 规范要求监听器 MUST NOT 解析、重排、截断、补全、转义或替换任务内容；
- SDK 提供的 `ParsePluginLoadTask` / `PluginLoadTask.Content()` 只用于**测试、诊断与 master 侧工具**，不进入 `SendCommand` 的转发路径；包文档明确标注这一点；
- 监听器 MUST NOT 消费第 2 段的文件面凭据（不拿它去连文件节点、不持久化、不打日志）。

这样第三方监听器的实现可以保持极薄：`SendCommand` 入队、通道送达、结果回写，不需要理解 BOF、ELF、memfd 或数据面握手。

## 取舍四：插件加载标准归入 SDK 规范，不新增线上协议

0xA8 的线上格式已经由 `beacon-protocol` 定义，本变更不新增任务类型、不改内容格式。SDK 规范补的是**监听器侧的义务**与**可执行校验**：能力声明（`plugin.load`）、任务标识与结果关联、凭据卫生、测试向量。这样既不触碰 Beacons 模板树，也能让第三方监听器按同一套标准验收。

载荷生成标准同理：`builder-menu/v1` 与 `GetBuilderMenu` / `GeneratePayload` 已在 `builder-menu` 与 `rpc-contract` 中定义，SDK 规范只收敛"实现该可选接口时必须满足的菜单结构、二次校验、`push_grants` 数据面落库与错误语义"。

## 取舍五：模块路径保持不变

SDK 仍是 `module xuantong/sdk`，使用方通过 `replace` / `go.work` 引入。改模块路径（如 `github.com/...`）会同时改动主仓约 200 个 import，收益只是"看起来更像开源项目"，与本次目标无关。

`spec/README.md` 会说明：若 SDK 要发布到独立代码托管，只需改 `go.mod` 的 `module` 一行与全目录 import 前缀，规范与包结构不受影响。

## Non-Goals

- 不改任何 RPC 方法、消息、字段、服务名、proto 包名与 `go_package`。
- 不改后门控制面/数据面路由、任务类型与内容格式、token 传输位置、桶权限、Beacons 模板树。
- 不改 master 与五类内置 worker 的代码与运行行为（SDK 启动期自检除外）。
- 不把内置 worker 迁移到 SDK 包；不重写 `pkg/controlgin`、数据面实现或加密链路。
- 不新增外部依赖，不引入代码生成框架；`rpc-manifest.json` 由标准库 + proto 描述符生成。
- 不做 SDK 的自动发版、签名、SBOM 或供应链工具链。
- 不改前端页面、控制台路由、权限点与 MCP 工具面。
