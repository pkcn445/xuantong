# AGENTS.md — 玄同 Worker SDK 的 AI 开发入口

> 读者：**读取本 SDK 的 AI 编码代理**（Claude Code、Codex、Cursor、Cline、自研 agent 等）。
> 作用：把「第三方开发者只用 SDK 就能开发出完整适配 master 的节点 / beacon / 插件 / 安装包」这件事，变成一条可执行、可验收的路径。
>
> 项目性质：授权红队 / 安全教学工具的一部分，只应在取得明确书面授权的资产与隔离环境中使用。

## 0. 你先做这一件事：列菜单，等选择（强制）

> 例外：如果你是在**维护 SDK 本身**（修改本仓库的代码/文档/规范），跳过本节，直接按仓库根 `CLAUDE.md` 的 OpenSpec 流程执行；维护者规则见本文件第 5 节。本节针对的是「用 SDK 开发第三方节点 / beacon / 插件」的任务。

**在写任何业务代码之前，你必须先向开发者列出「可开发的项目」与「可附加的功能包」，并等开发者选择。** 这是本 SDK 的固定协作契约，不是建议。

按以下顺序执行：

1. 运行菜单工具（在 SDK 根目录，即本文件所在目录）：

   ```bash
   go run ./cmd/sdkguide
   ```

   如果环境无法执行 Go（没有工具链 / 沙箱禁止执行），直接读 [`ai/menu.md`](ai/menu.md)（与工具输出同源，由 `ai/catalog.json` 生成）。

2. 把菜单整理成两组展示给开发者，**保留 id 与提示词路径**：
   - **项目**（选一个，或按需组合）：`worker-listener` / `worker-file` / `worker-pty` / `worker-nc` / `worker-proxy` / `beacon` / `plugin` / `lateral` / `package`
   - **功能包**（在项目上按需附加，可多选）：`capability-manifest` / `paged-list` / `builder` / `console` / `host-command` / `plugin-relay` / `file-data-plane` / `curl-upload` / `credential-store` / `terminal-plane` / `nc-ops` / `proxy-tunnel` / `beacon-caps`

3. 用一句话问开发者：

   > 请选择要开发的项目（一个）与要附加的功能包（可多选）；我会按对应的 AI 提示词实现并逐项验收。

4. **选择前不要写业务代码**。可以先做只读动作：读文档、检查 Go/编译工具链、确认目标平台、确认是否已有 master 部署地址。

5. 选择后，按顺序读取并执行：

   ```bash
   go run ./cmd/sdkguide show worker-listener     # 项目提示词（会打印文件路径与内容）
   go run ./cmd/sdkguide pack capability-manifest # 功能包提示词
   ```

   也可以直接用文件：[`ai/prompts/`](ai/prompts/) 与 [`ai/packs/`](ai/packs/)。

> 如果开发者一次给了多个不相关项目（例如同时要 listener 和 file 节点），拆成多个阶段逐个完成；同一阶段只保持一个「当前项目」。

## 1. 事实来源与「没有 master 源码」的前提

第三方开发者通常只拿到 **SDK 源码** 与 **已部署的 master 程序**，拿不到 master 仓库源码。因此：

| 优先级 | 事实来源 | 用途 |
|---|---|---|
| 1 | `proto/*.proto` | 线上格式：服务名、方法、消息字段号。冲突时以 proto 为准。 |
| 2 | `spec/rpc-contract.md` + `spec/rpc/*.md` | 每个方法的语义与义务（错误语义、可选方法、GetStatus、凭据卫生）。 |
| 3 | `spec/` 下其余规范 | 插件、beacon、横向链路、载荷生成、数据面密文、合规等级。 |
| 4 | `docs/rpc-spec.md` | 平台完整 RPC 规范的分发副本（master / 内置 worker 行为细节）。 |
| 5 | `ai/master-contract.md` | 把「master 会怎么调用你、怎么降级、怎么门控」压缩成可执行的摘要。 |
| 6 | 本文件与各提示词 | 工作流与验收方式，不重新定义协议。 |

硬规矩：

- **禁止发明 RPC 方法、字段、任务类型或能力标识**。要扩展先查 `spec/rpc-manifest.json` 与对应 proto；确实要改契约，先向 SDK 维护者提变更，不要在本仓库里私改。
- **禁止假设 master 源码里的实现细节**。你只需要满足规范里写明的外部行为；规范没写的，按 `docs/rpc-spec.md` 的公开语义理解。
- **禁止修改 SDK 内部实现**（`workersdk/`、`proto/`、`conformance/` 等）来让自己的代码通过。SDK 是共享底座；如有 bug，记录并绕开，不要改共享契约。
- **能力必须如实声明**：实现了才声明、声明了必须实现。master 对可选能力 `fail-closed`，声明不实只会让操作员看到点不动的入口。

## 2. 每个项目的固定工作流

按提示词执行时，保持以下节奏（提示词里有逐项细节）：

1. **定契约**：读项目提示词里的「必读文档」与接口表，列出要实现的方法/可选接口/能力操作，先向开发者复述一遍。
2. **搭骨架**：新建自己的 Go 模块，`require xuantong/sdk v0.0.0` + 本地 `replace`（或 `go.work`）引入 SDK；实现 `Service` 接口，先用最小返回跑通 `Run` / `RunCLI`。
3. **逐能力实现**：每完成一个功能包就单独验证，不要把所有能力堆到最后一起调。
4. **自检**：`cd sdk && go test ./...`；对运行中的节点跑 `go run ./cmd/workercheck ...`。至少达到 L2，暴露可选能力要 L3，交付安装包要 L4。
5. **联调**：在 master 控制台「节点管理」按 IP + gRPC 端口 + 16 位接入密钥添加节点；跑一次真实业务并确认结果。
6. **交付**：二进制 + 配置说明 +（可选）`xt-package/1` 安装包；把「已实现 / 未实现 / 已知限制」如实写进 README 或交付说明。

每完成一步，向开发者报告：做了什么、验证命令与结果、下一步是什么。不要静默跳过验收。

## 3. 质量与安全底线（会被判不合规）

- 业务失败一律 `ok=false` + 可读 `message`；**不要**用 `Unavailable` / `Internal` / `Unknown` 表达业务失败（master 会把活节点误标离线）。
- 可选方法未实现一律返回 `codes.Unimplemented`；**不要**用 `ok=false` 伪装业务失败。
- 本节点 `access_key`、会话密钥、操作员 token、转发 key、一次性凭据 **不得** 出现在应答、列表、`meta_json`、`capability_json`、日志或错误信息中（规范明确允许的一次性回显字段除外）。
- 监听器对任务内容只做**不透明中转**：不解析 0xA8 五段、不消费第 2 段凭据、不改写参数段。
- 数据面字节流（终端 / 文件 / 代理 / 裸 TCP）不得经过 RPC 服务，也不得经过 master。
- 明文 gRPC 管理端口默认只绑回环；跨机部署走内网 / VPN / SSH 隧道。

## 4. 文档地图

| 你要做什么 | 先读 |
|---|---|
| 看可选项目 / 功能包 | 运行 `go run ./cmd/sdkguide` 或读 [`ai/menu.md`](ai/menu.md) |
| 理解 master 如何发现、调用、降级、门控 | [`ai/master-contract.md`](ai/master-contract.md) |
| 和 AI 协作的提示词模板与上下文策略 | [`ai/workflow.md`](ai/workflow.md) |
| 选项目后照着做 | [`ai/prompts/`](ai/prompts/) |
| 加可选能力 | [`ai/packs/`](ai/packs/) |
| 查方法/字段/错误语义 | [`spec/`](spec/README.md) 与 [`proto/`](proto/) |
| 查合规等级与检查工具 | [`spec/conformance.md`](spec/conformance.md) |
| 打安装包 | [`docs/worker-package.md`](docs/worker-package.md) |
| 了解 SDK 版本与契约变化 | [`VERSION`](VERSION) / [`CHANGELOG.md`](CHANGELOG.md) |

## 5. 维护者注意（不是给第三方开发者的任务）

- `ai/catalog.json` 是菜单的唯一事实来源；改菜单只改它，然后运行：

  ```bash
  go run ./cmd/sdkguide -write-menu   # 重新生成 ai/menu.md
  go run ./cmd/sdkguide -check        # 校验 id/路径/方法覆盖/menu 一致性
  ```

- 新增/删除项目或功能包时，必须同步新增 `ai/prompts/<id>.md` / `ai/packs/<id>.md` 并让 `-check` 通过。
- `sdk/spec/rpc-manifest.json` 更新后（`make spec`），`-check` 会校验菜单里的方法数与 proto 是否一致；不要让文档手写方法总数。
- 与平台行为相关的改动仍按仓库根 `CLAUDE.md` 的 OpenSpec 流程执行；AI 文档层不允许成为绕过提案的通道。
