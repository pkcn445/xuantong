# 玄同 Worker SDK 规范（xt-worker-contract/v1）

本目录是 SDK 的**规范标准**：第三方开发者按这里的约束实现节点，master 才能稳定地发现、添加与调用它。规范与代码同仓、同版本演进；`spec/rpc-manifest.json` 是从 `proto/` 生成的机读契约，`conformance/` 把它变成可执行的检查。

> 一句话：**`proto/` 是线上格式的事实来源，本目录是语义与义务的事实来源，`conformance/` 是判定是否合规的唯一标准。**

## 1. 契约版本

| 项 | 值 |
|---|---|
| 契约版本 | `xt-worker-contract/v1` |
| 适用 SDK 版本 | 见 [`../VERSION`](../VERSION) |
| proto 包 | `vb` |
| 服务名 | 固定、不带版本号（`vb.ListenerWorkerService` 等五套） |
| 节点规范标识 | `WorkerStatus.spec`（如 `pty/v1`、`file/v1`、`tcp/v1`） |

`xt-worker-contract/v1` 覆盖：五套固定 RPC 服务、单令牌鉴权、错误语义、`GetStatus` 身份与能力声明、监听器插件加载与载荷生成标准。**新增可选方法、additive 字段不改变契约主版本**；删除方法、改变字段语义、改变令牌位置或任务内容格式属于破坏性变更，必须提升主版本并走 OpenSpec 变更流程。

## 2. 术语

| 关键字 | 含义 |
|---|---|
| **MUST / MUST NOT** | 强制要求。违反即不合规，`workercheck` 应判定失败。 |
| **SHOULD / SHOULD NOT** | 推荐要求。违反需要在实现说明里给出理由。 |
| **MAY** | 可选实现。 |
| **业务失败** | 请求被节点正常处理但业务上不成立，用 `ok=false` + `message` 表达。 |
| **节点故障** | 传输失败、鉴权失败、panic、内部错误等，用 gRPC 状态码表达。 |
| **可选方法** | proto 中存在、但允许节点返回 `UNIMPLEMENTED` 的方法；master 有对应降级路径。 |

## 3. 阅读顺序

> 如果你是被 AI agent 读取：先读 [`../AGENTS.md`](../AGENTS.md)（它要求先列菜单再开发），再按选定项目/功能包的提示词读本目录对应章节，不要整篇加载。

| 顺序 | 文档 | 读它是为了 |
|---|---|---|
| 0 | [`../AGENTS.md`](../AGENTS.md) 与 [`../ai/catalog.json`](../ai/catalog.json) | 选项目 / 选功能包 / 找到对应提示词 |
| 1 | [`rpc-contract.md`](rpc-contract.md) | 五套服务共同的总则：服务名、方法集、鉴权、错误语义、GetStatus、禁止事项 |
| 2 | [`rpc/`](rpc/) 下对应节点类型的文档 | 逐方法签名、请求/应答语义、可选方法与降级 |
| 3 | [`listener-plugin-loading.md`](listener-plugin-loading.md) | 监听器如何中转 `0xA8` 插件加载任务（协议中立节点必读） |
| 4 | [`listener-builder.md`](listener-builder.md) | 监听器如何实现 `builder-menu/v1` 载荷生成（可选能力） |
| 5 | [`data-plane-cipher.md`](data-plane-cipher.md) | 数据面密文格式与能力声明（实现文件/终端/代理数据面必读） |
| 6 | [`plugin-development.md`](plugin-development.md) | **插件作者**如何产出插件包：包结构、`config.json`、参数打包、入口与导入解析、Beacon API、`bofcheck` 黑盒检查 |
| 7 | [`lateral-movement.md`](lateral-movement.md) | **横向链路作者**如何实现 `xt-lateral/v1`：传输、握手、帧、stream、0xB6/0xB7 |
| 8 | [`beacon-development.md`](beacon-development.md) | **beacon（植入体）作者**如何对接平台完整能力：任务目录、caps 注册表、文件/终端/代理/横向面、护栏；配套 `sdk/beaconsdk` 契约层与 `examples/beacon-tcp` 示例 |
| 9 | [`conformance.md`](conformance.md) | 合规等级、检查清单与 `workercheck` 用法 |

## 4. 与其它文档的关系

| 文档 | 关系 |
|---|---|
| [`../proto/*.proto`](../proto/) | **机读事实来源**。服务、方法、消息、字段以 proto 为准；本目录解释语义，不重复定义字段号。 |
| [`rpc-manifest.json`](rpc-manifest.json) | 从 proto 生成的机读方法表；`conformance` 与 `workercheck` 直接消费它。监听器的 `spec` 字段为 `*`，表示协议标识由节点在 `Options.Protocol` 中声明；其余四类为固定值。 |
| [`../docs/rpc-spec.md`](../docs/rpc-spec.md) | 主仓 RPC 通讯规范的分发副本，覆盖 master/内置 worker 的完整语义；本目录是面向第三方开发者的收敛版。两者冲突时以 proto 与本目录的强制要求为准，并应提 issue/变更修正。 |
| [`../docs/worker-package.md`](../docs/worker-package.md) | `xt-package/1` 安装包规范（包结构与 `install.sh` 契约）。 |
| [`beacon-development.md`](beacon-development.md) | 本目录的 beacon 侧收敛规范；其事实来源是 `openspec/specs/beacon-protocol/` 与主仓 `docs/rpc-spec.md` §6/§7，冲突时以事实来源为准。 |

## 5. 合规与变更流程

- 节点的合规等级见 [`conformance.md`](conformance.md)。**要能被 master 添加并调用，至少达到 L2。**
- 本地自检：`make check`（格式化、静态检查、单测、契约漂移）。
- 外部检查：`go run ./cmd/workercheck -addr <host:port> -key <16位密钥> -kind <listener|pty|file|nc|proxy>`。
- 插件侧检查：`go run ./cmd/bofcheck -src <插件目录>`（BOF 入口、Beacon API 导入、回调类型、系统导入）。
- 修改规范：任何改变 RPC 方法集、可选性、字段语义、任务内容格式或鉴权位置的想法，先提 OpenSpec 变更；同一次变更必须同步 proto（如涉及）、本目录、`rpc-manifest.json` 与 `CHANGELOG.md`。

## 6. 安全边界

- 进程间 gRPC **明文**，节点身份只由 16 位 `access_key` 承担。管理端口默认只绑回环；跨机部署必须走内网 / VPN / SSH 隧道。
- `access_key`、会话凭证、转发 key、一次性凭据 **MUST NOT** 出现在日志、列表应答、错误信息或浏览器可读内容中（规范另有明确允许的一次性回显除外）。
- 数据面（终端 WebSocket、文件直传、代理隧道、裸 TCP 反弹）不在本规范内，按 `docs/rpc-spec.md` 对应章节实现；监听器与后门之间的协议完全由实现者定义。
