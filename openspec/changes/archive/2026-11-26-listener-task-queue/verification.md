# Verification

## 环境

- 本机：Windows x64，Go 1.27.4，仓库工作副本（含既有未提交改动）。
- 测试虚拟机：`root@192.168.178.155`，Ubuntu 26.04 LTS x86_64，gcc 15.2；Go 1.27.4 在 `/opt/go1.27.4`。
- 本机没有 Linux cgo 交叉工具链（`CGO_ENABLED=0` 下 go-sqlite3 是 stub），因此验证用二进制在 VM 上就地编译：源码打包上传到 `/root/xt-src`，`CGO_ENABLED=1 /opt/go1.27.4/bin/go build -mod=vendor`，产物 `/root/xt-qtest/xt-hbw`。
- 为不影响 VM 上既有的 `xuantong-xuantong-*` systemd 部署，测试实例使用独立目录与端口：控制面 `:27011`、gRPC `:7911`。

## 自动化检查

| 命令 | 结果 |
|---|---|
| `go test ./internal/httpworker/hostmgr/ ./internal/httpworker/rpcserver/ -count=1` | ok |
| `go vet ./internal/httpworker/hostmgr/ ./internal/httpworker/rpcserver/` | 无输出 |
| `go build ./...` | 通过 |
| `openspec validate --all` | 36/36 通过（仅有仓库既有的 requirement 长度警告） |
| `go test ./internal/httpworker/...` | 除 `internal/httpworker/builder` 的 `TestBOFLoaderTemplatesStayInSync` 外全部通过——该失败是本机工作副本 CRLF/LF 混排所致（`core.autocrlf=true`：`sdk/bof/*.go` 检出为 CRLF、模板树为 LF；按 LF 归一后两份文件逐字节相同），与本次改动无关 |

## 单测覆盖

`internal/httpworker/hostmgr/queue_test.go`：

- `TestQueueRejectsWhenNodeFull`：50 条上限跨两台主机生效、第 51 条返回 `ErrQueueFull`、message 含「任务队列已满」与「50」、已入队任务不受影响。
- `TestQueueKeepsPerHostFIFO`：节点级上限没有破坏按主机 FIFO（a1→a2→a3、b1→b2 互不串序）。
- `TestQueueRejectsOversizedContent`：每主机 16 MiB 内容上限仍独立生效，且不会被误判为 `ErrQueueFull`。
- `TestPendingOrderedByEnqueueSeq`：`Pending()` 跨主机按入队顺序返回，且快照是副本。
- `TestCancelRemovesOnlyTarget` / `TestCancelMisses` / `TestForgetDropsPendingCount`：取消只移除目标任务、其余顺序不变；未命中/空 ID/已被取走都不改队列；移除主机时计数同步回收。

`internal/httpworker/rpcserver/`：

- `TestSendCommandRejectsWhenQueueFull`：51 次下发后第 51 条 `ok=false`；`c2_task_log` 共 51 行，恰好一行 `result` 含「任务队列已满」；取走 50 条后队列为空（被拒任务未入队）。
- `TestConsoleQueueListsPending`：跨主机列表、`n/50` 容量、任务 ID 前缀、主机名、类型、操作员、入队顺序；**输出不含任务内容正文**；`queue list` 与 `queue` 等价。
- `TestConsoleQueueEmpty` / `TestConsoleQueueUsageErrors` / `TestConsoleHelpQueueUsage`：空队列提示、非法子命令与缺参用法、`help queue` 用法行。
- `TestConsoleQueueCancel`：唯一前缀取消成功、节点计数减一、其余任务顺序不变、任务日志行保留且 `result` 为「已取消」、行数不变（不删行）。
- `TestConsoleQueueCancelAmbiguous` / `TestConsoleQueueCancelMisses`：前缀歧义拒绝、已被取走/不存在/前缀过短的失败原因。
- `TestConsoleStatusShowsQueueCapacity`：`status` / `sessions` 输出「待取任务：0/50」。
- `TestQueueEndToEndOverGRPC`：起真实 gRPC 服务端（单令牌鉴权 + proto 编解码），经 `SendCommand` 打满 50 条、第 51 条被拒且含「任务队列已满」；再经 `ConsoleExec` 执行 `queue`（显示 50/50 与任务前缀）与 `queue cancel`（取消后 49/50）。证明装配层没有吃掉拒绝结果或控制台命令。

## 虚拟机实测（控制台）

节点：`qtest-listener`（`http/v1`，v2.0.0），无主机会话，队列为空。

```
name=qtest-listener spec=http/v1 version=2.0.0 hosts=0 tasks=0 uptime=7s

> help
可用命令（6 条，help <命令名> 查看单条用法）：
  help            显示命令列表或单条命令用法
  hosts           主机台账计数（在线/离线/总计）
  queue           查询节点待执行任务队列，或取消其中一条未执行任务
  sessions        数据面会话摘要（活跃会话/上限/待确认握手）
  status          节点运行状态摘要（协议/版本/uptime/任务队列与内存）
  version         节点版本与运行时信息

> queue
节点任务队列：0/50 条（按入队顺序；每台主机一次心跳取走一条）
队列为空：当前没有待执行任务。
取消未执行任务：queue cancel <任务ID>（支持唯一前缀，至少 8 位）

> status
节点名称：qtest-listener
协议标识：http/v1
版本：2.0.0
运行时长：7s
在线主机：0
待取任务：0/50
待确认握手：0
goroutine：11
堆内存：1.9 MiB

> sessions
会话总数（含离线）：0
会话上限：4096
待确认握手：0
待取任务：0/50
```

取消命令的错误路径（均为 `ok=false`，不谎报成功）：

| 命令 | 返回 |
|---|---|
| `help queue` | `queue — 查询节点待执行任务队列，或取消其中一条未执行任务` / `用法：queue [list] \| queue cancel <任务ID>` |
| `queue cancel` | `用法：queue cancel <任务ID>（可先用 queue 查看队列）` |
| `queue cancel abc` | `任务ID 前缀至少 8 位（先执行 queue 查看队列）` |
| `queue cancel deadbeef` | `未找到待执行任务：deadbeef（可能已被主机取走或已取消；用 queue 查看当前队列）` |
| `queue bogus` | `未知子命令：bogus（用法：queue [list] \| queue cancel <任务ID>）` |

**为什么没有在 VM 上做队列满的端到端验证**：`SendCommand` 要求目标主机当前在线（节点内存里有活跃会话），而该测试实例没有后门载荷上线；要造出真实会话需要重新生成并运行一个后门，超出本次验证范围。队列满、拒绝留痕与取消后的日志行由上面的单测覆盖（直接走 `Server.SendCommand` / `ConsoleExec` 真实代码路径）。VM 侧重在验证控制台命令在真实进程与 gRPC 链路上的行为。

## 测试实例的保留物

- `/root/xt-qtest/`：`xt-hbw`（本次构建）、`config.json`、`key.txt`、`qtest.db`、`run.log`、`start.sh`。进程已停止（端口 7911/27011 已释放），需要复查时执行 `sh /root/xt-qtest/start.sh`。
- 构建源码目录 `/root/xt-src` 已删除；VM 上既有 `xuantong-xuantong-*` 服务未受影响。
