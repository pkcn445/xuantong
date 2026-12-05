---
id: host-command
type: pack
title: 主机后门指令
---

# 功能包：主机后门指令（`HostExec`）

## 适用项目

`worker-listener`。

## 它解决什么

操作员在主机详情直接输入**整行后门指令**（而不是走图形化任务），master 把这一行原样透传给监听器，由监听器解析并翻译成至多一条任务，或立即返回文本输出：

- 固定指令：`shell <命令>`、`execute <路径> [参数...]`、`help`；
- 扩展指令：由你注册（例如 `plugin list` / `plugin kill <id>`、`sleep <秒>`）。

它让「后门支持什么指令」由监听器决定，master 不需要理解每条扩展指令。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 方法语义 | `spec/rpc/listenerworker.md` §4.4 |
| 主机指令与任务映射 | `spec/beacon-development.md` §12 末节（「主机指令与任务映射」） |
| SDK 接口 | `listenerworker.HostCommandProvider`（返回 `[]workersdk.HostCommand`） |
| 指令定义/注册/执行护栏 | `workersdk.HostCommand` / `HostCommandRegistry` / `HostCommandExecutor` / `HostView` / `HostTask` / `TaskQueuer` |
| feature | `workersdk.FeatureHostCommandV1`（`host_command_v1`） |
| 能力操作（SHOULD 声明） | `host.command`、`host.command.help` |

## 实现步骤

1. 在 `Options.Features` 声明 `host_command_v1`。
2. 实现 `HostCommandProvider`：

```go
func (s *myService) HostCommands() []workersdk.HostCommand {
    return []workersdk.HostCommand{
        {
            Name:    "shell",
            Summary: "在主机执行 shell 命令",
            Usage:   "shell <命令>",
            RawArgs: true, // 指令名之后的余下原文透传
            Run: func(ctx context.Context, req workersdk.HostCommandRequest) (workersdk.HostCommandResult, error) {
                return workersdk.HostCommandResult{
                    Task: &workersdk.HostTask{Type: "0xA1", Content: req.Raw},
                }, nil
            },
        },
        {
            Name:    "execute",
            Summary: "在主机直接执行程序",
            Usage:   "execute <路径> [参数...]",
            RawArgs: false, // 引号感知分词
            Run: func(ctx context.Context, req workersdk.HostCommandRequest) (workersdk.HostCommandResult, error) {
                content := req.Args[0]
                if len(req.Args) > 1 { content += "|" + strings.Join(req.Args[1:], " ") }
                return workersdk.HostCommandResult{Task: &workersdk.HostTask{Type: "0xB2", Content: content}}, nil
            },
        },
    }
}
```

3. 固定规则（SDK 启动期强制校验，任何一条不满足直接拒绝启动）：
   - 必须注册 `shell` 与 `execute`；
   - `shell` 必须 `RawArgs=true`，`execute` 必须 `RawArgs=false`；
   - **不得注册 `help`**（SDK 固定渲染）；
   - 摘要非空且单行（≤120 字）、`Run` 非空、名称形状合法、不重名。
4. 任务类指令**必须**经 SDK 适配层调用 `Service.SendCommand` 入队（`TaskQueuer`），沿用既有任务日志、队列上限、结果 `(host_id, token)` 匹配；**执行器不得自建队列**。
5. `help`/本地输出不写任务日志；节点系统日志只记录操作员与命令行，**不记录输出正文**。

## 任务映射（建议）

| 指令 | 任务类型 | 内容 |
|---|---|---|
| `shell <命令>` | `0xA1` | 命令串 |
| `execute <路径> [参数]` | `0xB2` | `路径|参数` |
| `plugin list`（扩展） | `0xAB` | `list` |
| `plugin kill <id>`（扩展） | `0xAB` | `kill|<id>` |
| `sleep <秒>`（扩展） | `0x002` | 秒数字符串 |
| `help` / 未知指令 | — | 本地文本输出（未知指令返回可读错误并列出帮助） |

扩展指令映射到任意既有任务类型，或返回纯本地文本；`help` 永远不进入后门任务。

## 行为要求

- 请求 `HostExecReq{host_id, command, operator}`；`command` 上限 64 KiB。
- 应答 `HostExecRsp{ok, message, output, task_id, queued, task_type}`：
  - 任务类：`ok=true`、`task_id` 非空、`queued=true`、`task_type` 为任务码；
  - 本地输出：`ok=true`、`output` 非空、`queued=false`；
  - 业务失败：`ok=false + message`（空指令、超长、未知指令、参数非法、主机离线、队列满、执行超时、panic）。
- 只有**完全未实现** `HostExec` 时才返回 `UNIMPLEMENTED`；业务失败一律 `ok=false`，不用 gRPC 错误码，也不得回落成 shell。
- 执行预算 ≤10 秒；输出按 64 KiB 截断；节点侧限时先于调用方 deadline 到期。
- 单条指令 panic 不得终止节点（SDK 执行器已 recover）。

## 验收

- [ ] `workercheck` 对 `HostExec` 报 `PASS`（不实现时 `DEGRADED` 合规）；
- [ ] 控制台主机详情执行 `help`，列出固定与扩展指令；
- [ ] `shell uname -a`、`execute /bin/echo hello` 各执行一次，任务日志出现对应任务；
- [ ] 未知指令返回可读错误并提示 `help`，节点不判故障；
- [ ] 主机离线/队列满返回 `ok=false`；
- [ ] 系统日志无指令输出正文；能力清单声明了 `host.command`/`host.command.help`（如使用完整清单）。

## 常见错误

- 注册 `help` 或漏注册固定指令 → SDK 启动失败。
- `shell` 用了 `RawArgs=false`（把命令按空格切开），导致引号/管道语义丢失。
- 执行器自建任务队列，结果与 `SendCommand` 任务日志脱节。
- 业务失败返回 `Unavailable`/`Internal` → master 把节点误判离线。
- 把整行指令或输出正文写进系统日志（可能含凭据）。
- 未知指令回落成 shell 执行（危险且不符合规范）。
