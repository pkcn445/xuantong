# 主机后门指令（HostExec）验证记录

日期：2026-11-29
环境：`root@192.168.178.155`（Ubuntu，Go 1.27.4）；控制台 `http://192.168.178.155:8081/app/`。
隔离端口：master `:8081`、监听器 `:27011/:7911`、文件节点 `:27012/:27013/:7921`。

## 1. 构建与单测

| 项目 | 命令 | 结果 |
|---|---|---|
| SDK 格式化/单测 | `cd sdk && go run ./cmd/fmtcheck && go test ./...` | 通过（`go vet` 仅 `sdk/bof` 既有 unsafe.Pointer 提示） |
| 主仓构建 | `go build -mod=vendor ./...` | 通过 |
| 主仓相关单测 | `go test ./internal/master/... ./internal/httpworker/... ./pkg/...` | 相关包通过；`pkg/model` 的 `TestCheckpointTruncatesWAL` 在 Windows 上因 SQLite 文件清理锁失败（既有平台问题），`internal/master/registry` 的 `TestLocateScanMarksUnreachableNodeOffline` 偶发、单独重跑通过 |
| 前端 | `cd web-client && npm run lint && npm run test && npm run build` | lint 通过；191 个单测通过；构建在把 `TEMP` 指到工作区后成功（默认临时目录有 esbuild 删除锁） |
| OpenSpec | `openspec validate --all` | 41 passed / 0 failed（长 requirement 警告） |

## 2. 虚拟机部署

- 在 `192.168.178.155` 源码构建并启动 `xuantong-master`、`xuantong-http-bind-worker`、`xuantong-fileworker`。
- 节点添加成功：监听器 `host_command_v1`、`console_v1`、`builder_v1`、`lateral_v1`；能力清单含 `host.command` / `host.command.help`。
- 生成并运行 Linux/amd64 后门，主机 ID `64c6a5e3a9646ee2ae693b13529ebc1d`，状态在线。

## 3. 端到端指令（Linux 后门）

`help`（本地输出、无任务行、无 task_id）：

```text
可用后门指令（4 条，help <指令名> 查看单条用法）：
  help            显示指令列表或单条指令用法
  execute         直接执行程序（不经 shell）
  shell           在目标系统 shell 中执行命令
  sleep           调整目标主机的心跳间隔（秒）
```

`/c2/cmd` 响应（节选）：

```json
{"code":200,"message":"指令执行成功","output":"可用后门指令（4 条…）","queued":false}
```

| 指令 | 受理响应 | 任务日志结果 |
|---|---|---|
| `shell id` | `queued=true`、`type=0xA1`、`task_id=77c6bcd9…` | `uid=0(root) gid=0(root) groups=0(root)` |
| `execute /bin/echo hello` | `queued=true`、`type=0xB2`、`task_id=37e5c275…` | `执行成功!\nhello`；任务内容 `/bin/echo|hello` |
| `sleep 15` | `queued=true`、`type=0x002`、`task_id=38d475fc…` | 当前睡眠时间 15 秒；主机 `sleep_time` 变为 `15` |
| `nosuch` | `code=400`，`message=未知指令：nosuch（输入 help 查看当前监听器支持的后门指令）` | 不产生任务 |

任务日志（`c2_task_log`）只有 `0xA1`、`0xB2`、`0x002` 三行，**没有 `help` 行**；`help` 输出不落任务日志。

审计（`/user/optlog`，`action=cmd`）标签为「后门指令」，内容为整行指令（`shell id` / `execute /bin/echo hello` / `sleep 15` / `help` / `nosuch`），不含 `help` 输出正文。

## 4. 未实现 HostExec 的节点

master 单测 `TestExecCommandUnimplemented` 覆盖：只实现 `GetStatus` 的节点返回
`code=400`、`message=节点未实现主机指令`，台账 `last_error` 为空，**不回落 shell 任务**。

## 5. Windows 7 补充验证（临时关闭反沙箱）

Windows 7 虚拟机只有 **2 个逻辑 CPU**，内置反沙箱要求 `GetCPUInfo` 至少 4 个逻辑 CPU，
正常后门会启动即退出。为完成主机指令真机验证，临时修改
`internal/httpworker/builder/beacons/http/Windows/main.go`：跳过
`GetDiskInfo+GetCPUInfo+GetMemoryInfo < 2` 与 `TimeSleep()==0` 两项检查；仅用于本次
验证，**验证后已恢复，当前仓库无 Beacons 模板 diff**。

生成 Windows/amd64 `legacy_windows` 后门并投递到 `admin@192.168.124.45`。第一次
`Start-Process` 启动后进程存活，但 SSH 会话结束即退出；OpenSSH 的 job object 会回收
子进程，不是后门崩溃。改为“启动后保持 SSH 会话 300 秒”后稳定在线（主机 `dev-PC`，
PID 3880），完成以下验证：

| 指令 | 受理响应 | 任务日志结果 |
|---|---|---|
| `shell whoami` | `queued=true`、`type=0xA1`、`task_id=ba419c60…` | `dev-pc\dev` |
| `execute C:\Windows\System32\whoami.exe` | `queued=true`、`type=0xB2`、`task_id=667e7808…` | `执行成功!\ndev-pc\dev`；任务内容 `C:\Windows\System32\whoami.exe|` |
| `sleep 15` | `queued=true`、`type=0x002`、`task_id=9dd133a3…` | 当前睡眠时间 15 秒；主机 `sleep_time=15` |
| `nosuch` | `code=400`，`message=未知指令：nosuch（…）` | 不产生任务 |
| 停止后门后 `sleep 15` | `code=400`，`message=主机非存活` | 不产生新任务 |

Windows 任务日志包含 `0xA1`、`0xB2`、`0x002`，**没有 `help` 行**；审计
`action=cmd` 记录整行指令，标签为「后门指令」，不含 `help` 输出正文。

## 6. 环境限制

- `admin@192.168.124.47`（Server 2012）：当前网络不可达（ping
  `Destination host unreachable`，22/445 均关闭），未做真机验证。
- 正常（未临时关闭反沙箱）的 Windows 7 后门仍会因 2 逻辑 CPU 退出；本次 Windows
  结果对应临时验证构建，交付代码中的反沙箱检查保持原样。

## 7. 实际开发平台更新（192.168.178.155:8080）

之前截图中仍是「命令执行」旧面板，原因是**运行中的 master 二进制构建于 11 月 28 日**，
内嵌的前端资源是旧版本；源码虽然已改，但未重新编译/替换运行中的 master。

- 在虚拟机按当前源码重新构建并替换：
  - `/opt/xtrel/deploy/master/xuantong-master`
  - `/opt/xtrel/deploy/http_bind_worker/xuantong-http-bind-worker`
- 旧二进制备份：
  - `xuantong-master.bak-hostcmd-20261129-053859`
  - `xuantong-http-bind-worker.bak-hostcmd-20261129-053859`
- master 通过 `start.sh --daemon` 重启；监听器此前有一个手工启动的旧进程占用
  `:27001`，同时 systemd 单元在自动重启失败循环中；已停止旧进程并由
  `xuantong-xuantong-http.service` 接管（当前 active）。
- 新前端入口：`/app/assets/index-CyIw1Eod.js`，懒加载块
  `/app/assets/detail-3lIrasRK.js`（含「指令执行」「shell whoami」「可用指令」）。
- 在真实平台对在线主机 `dev-PC` 复测 `help`（本地输出）与 `shell whoami`
  （`0xA1`，回显 `nt authority\system`）成功；旧后门无需重编译，因为 `HostExec`
  只在监听器侧翻译为既有 `0xA1`/`0xB2`。
- 浏览器需**强制刷新**（Ctrl+F5）以加载新的 hash 资源；master 重启后原会话失效，
  需重新登录。
