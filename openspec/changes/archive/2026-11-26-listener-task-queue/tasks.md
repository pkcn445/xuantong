# Tasks

## 1. 队列容量与队列操作（hostmgr）

- [x] 1.1 `internal/httpworker/hostmgr/manager.go`：把「单主机 512 条」改为**节点级** `MaxPendingTasks = 50`，`Queue` 超限返回 `ErrQueueFull` 包装的可读错误；保留每主机 16 MiB 内容上限。验证：`go test ./internal/httpworker/hostmgr/ -run TestQueue`
- [x] 1.2 同上：维护 `pendingTotal` 计数（`Queue`/`Take`/`Forget` 同步），`TaskCount` 改为 O(1) 返回节点待执行总数。验证：`go test ./internal/httpworker/hostmgr/`
- [x] 1.3 同上：新增 `Pending()`（按入队序号排序的节点级快照）、`Cancel(taskID)`（原子移除并返回任务）、`Task.Seq`（内部排序用，不发给后门）。验证：`go test ./internal/httpworker/hostmgr/ -run 'TestPending|TestCancel'`
- [x] 1.4 `internal/httpworker/hostmgr/queue_test.go` / `manager_test.go`：覆盖节点级上限（跨主机共 50 条）、按主机 FIFO 不串序、取消只移除目标且不影响其余顺序、体积上限仍生效。验证：`go test ./internal/httpworker/hostmgr/`（已通过）

## 2. 下发拒绝留痕（rpcserver）

- [x] 2.1 `internal/httpworker/rpcserver/server.go`：`SendCommand` 入队失败时把失败原因写进任务日志行 `result`（不再删行），`Ack.ok=false` 的 message 同步为同一原因。验证：`go test ./internal/httpworker/rpcserver/ -run TestSendCommand`
- [x] 2.2 单测：填满 50 条后第 51 条被拒、message 含「任务队列已满」与「50」、`c2_task_log` 中该行 `result` 含同一提示、队列长度仍为 50。验证：`go test ./internal/httpworker/rpcserver/`（已通过）

## 3. 控制台命令（rpcserver/console.go）

- [x] 3.1 `queue` 命令：`queue` / `queue list` 列出节点待执行任务（序号、任务 ID 前缀、主机、类型、操作员、入队时间、大小）与 `n/50` 容量、取消用法；空队列给出提示。验证：`go test ./internal/httpworker/rpcserver/ -run TestConsoleQueue`
- [x] 3.2 `queue cancel <任务ID>`：唯一前缀解析、未命中/歧义/已被取走的可读失败、成功时原子移除并把任务日志行 `result` 置为「已取消」。验证：`go test ./internal/httpworker/rpcserver/ -run TestConsoleQueueCancel`
- [x] 3.3 `status` / `sessions` 输出改为 `待取任务：n/50`；控制台执行器改为 Server 实例级（不再用包级单例）。验证：`go test ./internal/httpworker/rpcserver/ -run TestConsole`
- [x] 3.4 更新 `console_test.go` 的 help 命令清单断言，新增 `queue` 命令的可执行性断言。验证：`go test ./internal/httpworker/rpcserver/`（已通过）

## 4. 文档

- [x] 4.1 `docs/rpc-spec.md` §5.1：补「节点级 50 条上限、拒绝留痕、`queue`/`queue cancel` 语义与审计边界」；README 提及的 worker 职责同步（`CLAUDE.md`）。验证：人工核对与实现一致
- [x] 4.2 `openspec validate --all` 通过。验证：36/36 通过（仅既有长度警告）

## 5. 验证

- [x] 5.1 `go build ./...`、`go vet ./internal/httpworker/... ./pkg/...`、`go test ./internal/httpworker/... ./pkg/...` 全绿。验证：见 `verification.md`（`internal/httpworker/builder` 的模板同步测试为既有 CRLF/LF 环境问题，与本改动无关）
- [x] 5.2 交叉编译 linux/amd64 二进制部署到测试虚拟机，控制台执行 `help`、`status`、`queue`、`queue cancel`（空队列/非法参数路径）并核对输出。验证：gRPC 客户端回显，见 `verification.md`（受限于 VM 无真实后门会话，二进制在 VM 上以 cgo 就地编译）
- [x] 5.3 收尾复核 diff 仅含本提案范围，`verification.md` 记录实测结果。
