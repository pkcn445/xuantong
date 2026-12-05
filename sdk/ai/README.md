# SDK 的 AI 文档体系（给开发者和维护者）

本目录把「第三方开发者用 AI agent 基于 SDK 开发」流程化：**菜单 → 选择 → 提示词 → 验收**。目标是在拿不到 master 源码的前提下，也能做出行为完整适配 master 的节点 / beacon / 插件 / 安装包。

## 1. 组成

| 文件 | 作用 | 谁读 |
|---|---|---|
| [`../AGENTS.md`](../AGENTS.md) | AI agent 总入口：强制「先列菜单再开发」；事实来源、硬规矩 | AI（首读） |
| [`catalog.json`](catalog.json) | 菜单唯一事实来源：项目、功能包、规范、示例、验收命令 | 工具 / 维护者 |
| [`menu.md`](menu.md) | 由 catalog 生成的菜单（只读） | AI / 开发者（不能执行 Go 时） |
| [`prompts/`](prompts/) | 每个项目的完整 AI 提示词 | AI（选定项目后） |
| [`packs/`](packs/) | 每个功能包的完整 AI 提示词 | AI（选定功能包后） |
| [`master-contract.md`](master-contract.md) | 没有 master 源码时的行为契约摘要（发现/错误/降级/门控/任务/数据面/升级） | AI 与开发者 |
| [`workflow.md`](workflow.md) | 与 AI 协作的分阶段提示词、上下文策略、常见失败模式 | 开发者 |

## 2. 怎么用（开发者视角）

把整个 `sdk/` 交给你的 AI agent，然后说：

> 读 `AGENTS.md`，先列出可开发的项目与功能包，等我选。

Agent 应当：

1. 运行 `go run ./cmd/sdkguide`（或读 `ai/menu.md`），展示项目与功能包；
2. 询问你选哪个项目、要哪些功能包；
3. 在你选择后读取 `ai/prompts/<项目>.md` 与 `ai/packs/<功能包>.md`，按提示词逐步实现并逐项验收。

你也可以自己先看菜单：

```bash
cd sdk
go run ./cmd/sdkguide                 # 终端菜单
go run ./cmd/sdkguide -json           # 机读目录
go run ./cmd/sdkguide show worker-listener
go run ./cmd/sdkguide pack builder
```

## 3. 菜单与提示词的关系

- **项目（project）**：一种交付形态，例如「监听器节点」「beacon」「插件」「安装包」。选定一个作为当前开发目标。
- **功能包（pack）**：可附加的能力，例如「分页列举」「载荷生成」「文件数据面」「凭据本」。项目提示词会列出它支持的功能包；功能包提示词只描述该能力，不重复项目骨架。
- 项目提示词负责：目标、必读文档、骨架搭建、必需方法、验收顺序、常见错误。
- 功能包提示词负责：该能力的 SDK 接口、features / 能力操作、规范锚点、实现步骤与验收。

跨项目能力（例如「文件数据面」同时涉及文件节点与 beacon）在功能包里按「节点侧 / beacon 侧」分节，AI 应只实现与当前项目匹配的一侧。

## 4. 完成定义（Definition of Done）

一个项目完成的最低标准：

- [ ] 项目提示词列出的必需方法/接口全部实现，`go build ./...` 通过；
- [ ] `cd sdk && go test ./...` 全绿；
- [ ] `workercheck` 退出 0，达到项目要求的最低合规等级（见菜单：L2 / L3 / L4）；
- [ ] 已选功能包的验收项逐条通过；
- [ ] 在真实 master 上完成一次端到端业务；
- [ ] 交付说明包含：版本、配置字段、已实现/未实现能力、已知限制、验证记录。

## 5. 维护规则（SDK 维护者）

- **只改 `catalog.json` 决定菜单**：增删项目/功能包时，先改 catalog，再新增/删除对应提示词文件，最后生成菜单并校验：

  ```bash
  cd sdk
  go run ./cmd/sdkguide -write-menu   # 重新生成 ai/menu.md
  go run ./cmd/sdkguide -check        # 校验 id、路径、方法覆盖、menu 一致性
  ```

- `-check` 会做这些机器校验：
  - catalog schema / 契约版本 / 文件路径；
  - 项目与功能包 id 唯一、`prompt` 路径规范、提示词 YAML 头匹配；
  - 每个固定服务的方法数与 `spec/rpc-manifest.json` 一致；
  - `rpc-manifest.json` 里的每个可选方法都有项目或功能包覆盖（防止菜单漏能力）；
  - `workersdk` 里每个 `Feature*` 常量都有功能包覆盖；
  - `AGENTS.md` 保留 AI 入口标记；
  - `ai/menu.md` 与 catalog 生成结果逐字节一致。
- 测试：`cd sdk && go test ./cmd/sdkguide`（`make check` 也会跑）。
- 新增契约行为（方法/字段/任务格式）仍按仓库根 `CLAUDE.md` 的 OpenSpec 流程；本目录只负责把已有契约组织成 AI 可用的提示词，不创造契约。
- 不要在提示词里手写「方法总数」这类会漂移的数字；以 `spec/rpc-manifest.json` 为准，菜单里的数字由 catalog 经 `-check` 校验。

## 6. 文档语言与风格

- 中文为主，标识符/代码/规范术语保留英文原文。
- 每个提示词开头有 YAML 头（`id` / `type` / `title`），由 `-check` 校验。
- 提示词写给 AI 看：用命令式、可验收的句子；列出「MUST / MUST NOT / 验收命令 / 反例」，避免空泛描述。
- 不在提示词里复制大段规范正文；用「必读章节 + 关键约束」引用 `spec/`，保持单一事实来源。
