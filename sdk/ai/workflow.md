# 与 AI agent 协作开发的工作流

> 读者：使用 AI agent 开发玄同 worker / beacon / 插件的第三方开发者。
> 目标：让 AI 在正确的上下文里工作——只读该读的规范、按可验收的步骤推进、不发明协议。

## 1. 三种接入方式（任选）

### 方式 A：把 SDK 交给 agent（推荐）

让 AI agent 的工作目录包含本 SDK，然后直接说：

> 读 `AGENTS.md`，按它先给我列出可开发的项目与功能包，等我选择。

Agent 会运行 `go run ./cmd/sdkguide`（或读 `ai/menu.md`），给你菜单并等待选择。

### 方式 B：复制首轮提示词

```text
你是玄同 Worker SDK 的第三方开发者助手。请先读本目录的 AGENTS.md，
然后运行 `go run ./cmd/sdkguide`，把「项目」和「功能包」两组菜单列给我
（保留 id、一句话用途、提示词路径），最后问我选哪一个项目、要附加哪些功能包。
在我回答之前不要写任何业务代码，也不要修改 SDK 内部文件。
```

### 方式 C：直接指定，跳过菜单

当你已经明确要做什么：

> 按 `sdk/ai/prompts/worker-listener.md` 实现；附加功能包 `capability-manifest`、`console`、`host-command`；
> 目标平台 Linux amd64，节点 gRPC 监听 0.0.0.0:7970，数据面 0.0.0.0:27001；
> 用已部署的 master `http://10.0.0.5:8080` 联调。每完成一个验收点就停下来汇报。

## 2. 推荐的分阶段提示词

### 阶段 0：菜单与选择

见方式 A/B。这个阶段只允许只读动作：列菜单、问选择、确认环境（Go 版本、目标平台、master 地址）。

### 阶段 1：项目骨架

```text
我已选择项目 <项目 id> 与功能包 <id, id>。请：
1. 复述要实现的必需方法、可选接口、features 与能力操作（以手册为准，不要凭记忆）；
2. 建最小可运行骨架：自己的 Go 模块 + replace 引入 SDK，实现 Service 接口的空实现，能 `go build`；
3. 跑 `go run <包>/examples/...` 之外的最小验证：`go vet ./...` 与启动一次 `--init`；
先不要一次性把所有能力写完，等我确认骨架。
```

### 阶段 2：逐能力实现

```text
现在实现功能包 <id>。要求：
- 先读 ai/packs/<id>.md 与其中引用的规范章节；
- 每实现一个方法/能力，给出对应的验证命令与结果；
- 业务失败用 ok=false + message；未实现的可选方法用 UNIMPLEMENTED；
- 完成后跑 workercheck，把 PASS/DEGRADED 结果贴给我。
```

### 阶段 3：联调

```text
在 master（地址：<url>，账号：<user>）上联调：
1. 添加节点（IP/端口/密钥我从节点输出里给你）；
2. 探活并确认 spec/meta_json/capability_json；
3. 跑一次 <业务>（如 ListHosts / SendCommand / 文件投递），把控制台结果或接口返回贴给我；
4. 抽测错误路径：错误密钥、业务失败保持在线、可选方法 UNIMPLEMENTED。
```

### 阶段 4：验收与交付

```text
按 ai/README.md 的「完成定义」逐条验收：
- go test ./... 全绿；
- workercheck 退出 0（目标等级 L2/L3/L4）；
- 实机联调通过；
- 凭据卫生抽测；
- 输出「已实现/未实现/已知限制/验证记录」到交付说明。
不要为了通过检查而修改 SDK 内部代码。
```

## 3. 上下文策略（避免 AI 越读越乱）

- **一次只做一个项目**：`worker-listener` 与 `beacon` 是成对开发，但应拆成两个会话/阶段；否则 agent 容易把监听器侧与 beacon 侧职责写混。
- **按需读规范**：项目提示词里已列出「必读」；功能包的「规范」字段只读相关章节，不要把 `docs/rpc-spec.md`（150KB）整篇塞进上下文。
- **优先机读**：`spec/rpc-manifest.json` 是方法集的权威来源；`proto/*.proto` 是字段的权威来源。让 agent 用 `go doc` / 读源码确认 SDK 符号，不要背 API。
- **让 agent 引用锚点**：要求每个 MUST 决策附「依据：spec/xxx.md §y」。没有依据的实现视为猜测，需要复核。
- **保留进度文件**：建议在自己的工程里维护 `PROGRESS.md`（已完成 / 待办 / 验证记录），跨会话恢复时先读它。
- **代码审查由人做**：AI 生成的协议实现必须人工复核错误语义、凭据处理与并发路径；`workercheck` 只能验证契约形状。

## 4. 常见 AI 失败模式与拦截方式

| 失败模式 | 后果 | 拦截 |
|---|---|---|
| 发明 RPC 方法/字段/任务类型 | 编译或运行期失败，契约漂移 | 只允许从 `rpc-manifest.json` 与 proto 取方法；要求引用来源 |
| 用 `Unavailable`/`Internal` 表达业务失败 | master 把活节点误标离线 | 项目提示词的错误语义清单 + workercheck 抽测 |
| 声明没实现的能力 / 实现了没声明 | 操作员看到点不动的入口，或能力被隐藏 | `capability-manifest` 功能包 + SDK 启动期校验 |
| 解析并「修正」0xA8 内容 | 插件加载链路破坏、凭据泄漏风险 | `plugin-relay` 功能包的 MUST NOT 清单 |
| 把凭据写进日志/错误/列表 | 凭据泄漏 | 交付前 grep 日志与响应；抽测 `GetTaskResults` |
| 忘记 `UNIMPLEMENTED` 降级 | master 报节点故障 | workercheck 的 DEGRADED 项 + 错误路径抽测 |
| 改 SDK 内部实现让代码通过 | 共享契约被破坏，升级即冲突 | AGENTS.md 硬规矩；review diff 只允许改自己的工程 |
| 一次性写完全部代码才验证 | 问题定位成本高 | 提示词要求逐能力验收、每步汇报 |

## 5. 双人/双 agent 拆分建议

- **成对开发**：监听器 agent 与 beacon agent 各一个，共享一份「控制协议约定」（消息格式、令牌、caps 清单），约定先落成一个小文档再动手。
- **插件作者**与**节点作者**分离：插件只依赖 `spec/plugin-development.md` 与 `pluginsdk`，不要读节点实现。
- **验证 agent**：单独让一个 agent 扮演「挑错者」，按 `spec/conformance.md` 与项目提示词的「反例」逐条审查，比让实现者自检更有效。

## 6. 离线 / 内网开发

SDK 自带 `vendor/`，但只在 SDK 作为主模块时生效。第三方工程引入 SDK 后建议：

```bash
# 1) 把 SDK 的校验和并入自己的 go.sum
cat sdk/go.sum >> go.sum

# 2) 离线构建
GOFLAGS=-mod=mod GOPROXY=off GOSUMDB=off go build ./...
```

或者用 `go.work` 引用本地 SDK 目录；不要只删 `vendor/` 而不补 `go.sum`（会报 `missing go.sum entry`）。

## 7. 交付前完成定义（Definition of Done）

一个项目只有在以下全部满足时才算完成：

- [ ] 项目提示词里列出的必需方法/接口全部实现，`go build ./...` 通过；
- [ ] `cd sdk && go test ./...` 全绿（含契约漂移）；
- [ ] `workercheck` 退出码 0，达到项目要求的最低合规等级；
- [ ] 每个已选功能包的验收项逐条通过（见功能包提示词）；
- [ ] 正确密钥可调用、错误密钥被拒、业务失败保持在线、可选方法正确降级；
- [ ] 凭据卫生抽测通过（应答/日志/列表无密钥与凭据正文）；
- [ ] 在真实 master 上完成一次端到端业务；
- [ ] 交付说明写清版本、配置字段、已实现/未实现能力、已知限制与验证记录。

## 8. 目标系统与工具链（实测注意）

- 本 SDK 模块 `go.mod` 要求 **Go 1.27**；节点侧（监听器/文件/终端/NC/代理）按此构建即可。
- **Go 1.21 起不再支持 Windows 7 / 8 / Server 2012**：用本 SDK 直接构建的 Go beacon 在 Win7 上会启动即退出。若目标系统是 Win7/2012，可选：
  - 只复制 `sdk/beaconsdk`（纯标准库）到 `go 1.20` 模块自写控制循环（已实测可在 Win7 上线并执行 `0xA1`）；
  - 或改用 C/Rust 等仍支持 Win7 的工具链实现 beacon；
  - 节点的 spec/meta/caps 契约不变，只是构建工具链不同。
- 交付说明里写清「目标系统 + 构建工具链版本 + 已验证项」，不要把「在 Win10 验证」写成「支持所有 Windows」。

## 9. 安全边界

- 只在取得明确书面授权的资产与隔离测试环境中使用本 SDK 与联调环境。
- `access_key`、会话密钥、一次性凭据、转发 key **不要**贴进 AI 对话、工单或日志；联调时用占位符，真实值通过安全通道传递。
- master 的进程间 gRPC 是明文单令牌；管理端口默认只绑回环，跨机部署走内网 / VPN / SSH 隧道。
