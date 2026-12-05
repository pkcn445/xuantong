# Proposal

## Why

超级终端是渗透测试中主机操控的基础能力，但当前架构里它是缺失的：原规划把终端通道绑在 websocket_bind_worker（ws 传输控制面）上，而该进程至今只是空骨架，终端能力落地无期。同时终端通道与后门**传输方式**本质无关——HTTP 轮询的后门完全可以对一台独立终端节点发起出站 WebSocket 连接，不需要后门自身迁移到 ws 传输。不做的后果：超级终端入口永远是「该主机所属节点类型暂不支持超级终端」的拒绝桩，主机详情缺少实时交互能力，ws 骨架进程持续空转占用一套进程/配置/构建产物。

## What Changes

- **新增 pty_worker 进程**（`cmd/pty_worker`，worker 类型 `pty`、规范标识 `pty/v1`）：提供终端 WebSocket 数据面（默认 `:27004`，随机路由）与 gRPC（默认 `:7930`）；`internal/wsworker/pty` 中继包搬入 `internal/ptyworker` 并接线（会话预建、浏览器与后门两条 WS 对接、后门侧载荷 AES 用 `keys.key`）。
- **新增 PtyWorkerService**（`pkg/proto/ptyworker.proto`）：`GetStatus` / `CreateSession`（返回会话 ID、对外 ws 地址、后门侧 16 位会话密钥、操作员侧凭证）/ `CloseSession`。**BREAKING**：删除 `WebSocketWorkerService` 与 `cmd/websocket_bind_worker`、`internal/wsworker`；master 台账 `kind='ws'` 记录启动时一次性清理。
- **会话凭证按会话铸发**：后门连接凭证是 16 位随机密钥，由 pty_worker 在 `CreateSession` 时生成、绑定会话、短 TTL、先到先配对后失效——与 fileworker 一次性 token 同风格；节点 access_key 不下发给任何被控端。
- **0xB3 任务激活**：内容格式从预留的 `会话凭证|可执行路径` 改为 `pty节点ws地址|16位会话密钥|可执行路径`。master 编排：解析主机归属 http 节点 → 操作员选定的 pty 节点 `CreateSession` → 经归属节点 `SendCommand` 下发 0xB3 → 把操作员凭证与 ws 地址返回浏览器。存量后门收到 0xB3 仍回报「不支持」并继续运行，天然并存。
- **控制面下标 4 转为纯预留**：路由布局 API[6]/RAPI[7] 不变；下标 4 不再描述为「保留给 ws 控制面挂载」，四棵后门模板树下标注释同步改写。
- **后门模板**：四棵树（Linux / Windows / ShellCode/Linux / ShellCode/Windows）移植旧版 `core/pty.go`（Linux 用 creack/pty，Windows 隐藏管道），按新内容格式解析、直连 pty 节点；删除「该传输暂不支持超级终端」回报分支。
- **前端**：主机详情新增超级终端入口（选择可用 pty 节点 + 可选可执行路径，默认按主机平台）；新增 xterm.js 终端面板，浏览器凭操作员凭证直连 pty 节点 ws；节点管理类型映射 `ws`→`pty`（终端节点，仍三类）。
- **配置/构建/文档**：新增 `pty_worker.json`（首启自动生成，`keys.key` 加入四进程一致性约束）；删除 `websocket_bind_worker.json`；`docs/rpc-spec.md`、CLAUDE.md、build 脚本、mise 任务、docker/compose 同步。

## Capabilities

### New Capabilities

- `pty-terminal`: 超级终端会话能力——pty_worker 节点行为、会话铸发与双端凭证配对、终端 WS 中继的加密与生命周期、master 跨节点编排（归属节点下发任务 + pty 节点建会话）的端到端契约。

### Modified Capabilities

- `beacon-protocol`: 0xB3 从预留转为正式任务，内容格式改为 `pty节点ws地址|16位会话密钥|可执行路径`，http 族后门 MUST 直连 pty 节点而不是回报不支持；控制面下标 4 的语义改为纯预留槽位。
- `rpc-contract`: 四套服务划分调整——WebSocketWorkerService（ws 骨架）移除，新增 PtyWorkerService；「终端会话请求按节点类型拒绝」整条 requirement 移除，由 pty-terminal 的编排契约取代。
- `worker-registry`: 移除「websocket_bind_worker 以最小骨架接入纳管」；新增 pty 类型节点纳管要求与存量 `kind='ws'` 台账记录的一次性清理。
- `console-webui`: 节点类型映射 ws→pty（仍三类节点）；主机详情新增超级终端入口与终端面板 requirement。

## Impact

- **新进程/包**：`cmd/pty_worker`、`internal/ptyworker/{server,rpcserver,pty,localcfg}`、`pkg/proto/ptyworker.proto`（重新生成 pb）；`pkg/workersdk` 配置模式扩展。
- **删除**：`cmd/websocket_bind_worker`、`internal/wsworker`、`pkg/proto/wsworker.proto` 及生成代码、`Config/websocket_bind_worker.json` 生成逻辑。
- **master**：`internal/master/api/pty.go` 由拒绝桩改为编排实现（`POST /c2/pty`）；`internal/master/registry` 增加 `KindPty`、删除 `KindWs`、ws 台账迁移；`pkg/model` 数据库清单调整（pty_worker.db 仅 system_log）。
- **协议三处同步（硬规矩）**：`pkg/proto/ptyworker.proto` + `docs/rpc-spec.md`（§3.4 重写为 PtyWorkerService）+ 后门模板树 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Linux,Windows}}`——四棵树新增 `core/pty.go`、恢复 creack/pty vendor（Linux 两棵）、`config/conf.go` 下标 4 注释改写、`send.go` 0xB3 分支重写。存量 http 控制面行为不变（下标 4 仍不挂载、未匹配路由仍回伪装页）。
- **前端**：`web-client` 新增 xterm 依赖；`views/host/detail.vue` 终端面板；`views/worker/index.vue` 类型映射；`api/hosts.js` 增加终端接口。
- **构建/部署**：`build.sh`、`build/scripts/*`、`build/docker/*`、`deploy/*`、`mise.toml` 四处 ws 目标改为 pty；单机默认端口 pty 数据面 `:27004`、gRPC 复用 `:7930`。
- **兼容性**：API[6]/RAPI[7] 布局不变，存量后门不失联；存量后门对 0xB3 的「不支持」回报成为新旧并存的优雅降级路径；ws 骨架从未承载业务，删除无数据迁移负担。
