---
id: console
type: pack
title: 节点控制台
---

# 功能包：节点控制台（`ConsoleExec`）

## 适用项目

`worker-listener`。

## 它解决什么

给操作员一个节点运维入口：master 节点管理页的「控制台」把一行命令发给本节点、取回文本输出。命令集由你注册，`help` 由 SDK 固定渲染。

它是**节点运维面**，不是对主机的业务操作——不映射成能力清单里的操作，也不需要主机在线。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 方法语义 | `spec/rpc/listenerworker.md` §4.3 |
| SDK 接口 | `listenerworker.ConsoleProvider`（返回 `[]workersdk.ConsoleCommand`） |
| 命令定义/注册/执行护栏 | `workersdk.ConsoleCommand` / `ConsoleRegistry` / `ConsoleExecutor` |
| feature | `workersdk.FeatureConsoleV1`（`console_v1`） |

## 实现步骤

1. 在 `Options.Features` 声明 `console_v1`。
2. 实现 `listenerworker.ConsoleProvider`：

```go
func (s *myService) ConsoleCommands() []workersdk.ConsoleCommand {
    return []workersdk.ConsoleCommand{
        {
            Name:    "peers",
            Summary: "列出当前接入的后门连接",
            Usage:   "peers",
            Run: func(ctx context.Context, args []string) (string, error) {
                // 只读运维信息；输出上限 64 KiB；不要返回凭据
                return s.renderPeers(), nil
            },
        },
    }
}
```

3. 把 `ConsoleProvider` 加进 `Service` 实现类型；SDK 启动期会：
   - 校验命令名（1–32 位小写字母/数字/`_`/`-`）；
   - 拒绝保留名 `help`、重名、空摘要（≤120 字）、空执行函数；
   - 把命令集交给 `ConsoleExecutor` 统一执行（引号感知解析、单命令限时、panic 恢复、输出 64 KiB 截断）。
4. 不要自己解析参数列表；SDK 已按 shell 风格切词后把 `args` 传给你的 `Run`。
5. 执行时间预算由调用方 ctx 控制（SDK 预算 25 秒、留 1 秒 margin）；超时/panic 返回业务失败，不影响节点进程。

## 行为要求

- 业务失败（空命令、超长、引号未闭合、未知命令、执行出错、超时、panic）一律 `ok=false + message`，不返回 gRPC 错误码。
- 命令行上限 4096 字节；输出按 64 KiB 截断并加尾标。
- `help` 列出全部命令与摘要（含 help 自身）；`help <命令名>` 返回单条用法；help 渲染不占执行预算。
- 节点系统日志只记录命令行与操作员，**不记录输出正文**（输出内容由命令决定，可能含敏感信息）。
- 并发执行由你负责保证安全（允许并发）；单条命令崩溃不得终止节点。

## 验收

- [ ] `workercheck` 对 `ConsoleExec` 报 `PASS`；
- [ ] 控制台执行 `help` 列出全部命令；
- [ ] 未知命令/空命令/超长命令返回可读业务失败，节点保持在线；
- [ ] 输出超过 64 KiB 时被截断并带提示；
- [ ] 命令 panic 只影响该次执行；
- [ ] 系统日志无输出正文、无凭据。

## 常见错误

- 注册了 `help`（保留名）或命令名大写/带空格 → 启动失败。
- 把权限判断写进命令（master 已做鉴权；节点只需执行）。
- 在日志里打印命令输出正文。
- 命令阻塞不返回（应尊重 ctx 超时）。
- 把控制台命令实现成对主机的任务下发（那属于 `host-command` 功能包）。
