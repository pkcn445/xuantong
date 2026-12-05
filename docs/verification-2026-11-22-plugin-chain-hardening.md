# 插件加载链路执行期加固实机验收（plugin-chain-hardening）

- 日期：2026-11-22
- 变更：`openspec/changes/2026-11-22-plugin-chain-hardening`
  （0xA8 插件加载补齐执行期护栏：Linux 插件超时/输出上限/架构校验、BOF 入口超时、
  Windows 非 BOF 插件落盘路径加固、监听器节点任务日志凭据脱敏；0xA8 五段内容格式、
  路由下标、proto 与 SDK RPC 契约均不变）
- 平台形态：master + http_bind_worker + fileworker + pty/nc/proxy 跑在本机
  `/tmp/xt-run`（节点配置与库沿用既有联调目录）；被控端是本机 Linux amd64 后门
  （由监听器现场编译，含本次改动后的模板）。

## 1. 前置条件

| 项 | 要求 / 实测 |
|---|---|
| 监听器节点 | `http_bind_worker-phone`，`spec=http/v1`，gRPC `127.0.0.1:7910` |
| 文件管理节点 | `file-phone`，`spec=file/v3`，`features=["cred_handshake_v1"]` |
| 目标主机 | `60ac034abd894eab220ec27db26641cc`（Linux amd64，在线，`caps` 含 `file_cred_v1` 与 `linux_memfd_v1`） |
| 被控端 | 监听器现场编译的 Linux trojan（`payload=trojan os=linux arch=amd64`） |

> 后门上线有 **180 秒反沙箱延时**：编译后启动的进程要等满 180 秒才发起第一次握手，
> 观察「后门是否上线」时必须留足这个窗口（本机联调时曾因只等 30 秒误判为后门不上线）。

## 2. 实机结果

### 2.1 正常 ELF 插件（链路贯通 + 落库脱敏）

加工并下发 `hello` 插件（静态链接 Go 程序，`filetype=elf`，`arch=amd64`）：

```
POST /api/v1/c2/loadplugin
{"hostid":"60ac034...","pluginid":"fc19384e-...","fileworker":"file-phone","params":""}
→ {"code":200,"message":"下达任务成功！请耐心等待任务执行！","task_id":"aefff5a0-..."}
```

监听器节点任务日志落库值（`sqlite3 http_bind_worker.db "select task_content from c2_task_log where type='0xA8'"`）：

```
192.168.124.19:27003|***|elf||
```

**凭据段是 `***`**：一次性 PULL 凭据不再明文留在节点库文件里；其余段位（数据面地址、
文件类型、执行方式、参数）原样保留。

控制台侧展示（`POST /api/v1/c2/gettasklog`，`id` 为主机标识）：

```
type=0xA8 | action=加载插件 | summary=插件（elf）
task_content=192.168.124.19:27003|***|elf||
result=hello-plugin: 输出正常
```

展示与改造前逐字一致（凭据同样打码），插件输出正常回显。

### 2.2 架构不符在 master 侧被前置拒绝

`arm64host` 插件（真实 arm64 ELF，声明 `arch=arm64`）登记成功，下发到 amd64 主机时：

```
→ {"code":400,"message":"插件架构(arm64)与目标主机(amd64)不符"}
```

拒绝发生在铸发凭据之前：监听器节点 `c2_task_log` 中 `type='0xA8'` 的行数为 **0**，
文件节点的凭据表未被占用。

另一侧（文件节点加工期）也拦得住：把 amd64 的 ELF 声明成 `arch=arm64` 提交加工时，
文件节点返回「ELF 插件校验失败：ELF 架构与声明的 arm64 不一致（e_machine=62）」，
不登记插件。

### 2.2b 未声明架构时由后端按真实字节兜底

`noarch` 插件（真实 arm64 ELF，`config.json` **不声明** `arch`）登记成功——文件节点只校验
ELF 头，master 因插件没声明架构而**跳过**前置校验并正常下发：

```
→ {"code":200,"message":"下达任务成功！请耐心等待任务执行！","task_id":"14f7b2c1-..."}
```

后端按插件真实字节校验后回报：

```
插件架构校验失败：插件架构(arm64)与目标主机(amd64)不符
```

两层校验的分工得到验证：master 能在铸凭据前拒绝的（前置拒绝），后端兜底其余情况。

### 2.3 输出超限被截断

`big` 插件（输出 1 MiB）下发后，任务结果长度 **524310 字节**（= 512 KiB + 提示），
结果末尾为：

```
[输出超过 512 KiB 上限，已截断]
```

子进程未被打断，结果可读。

### 2.4 挂死插件被超时终止

`hang` 插件（`for { time.Sleep }`）下发后，任务在 300 秒上限处结束，结果为：

```
插件执行超时（超过 5m0s，已终止插件进程组）
```

超时期间后门心跳未中断（另有一条架构校验任务在同一时段正常回报）；超时之后同一主机
再次下发正常插件仍成功执行（结果 `hello-plugin: 输出正常`），说明超时释放了任务占用，
没有把主机卡在「插件执行中」。

> 后门上线有 180 秒反沙箱延时，编译后需等满该窗口才发起第一次握手；判断「后门是否
> 上线」时必须留足这个时间（本机联调时曾因只等 30 秒误判为后门不上线）。

## 3. 本机质量门禁

| 项 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go test ./internal/... ./pkg/...` | 除 `internal/master/deploy` 的两个 SSH 上传用例外全部通过；这两个用例在**未含本变更**的基线上同样失败（本机 SSH 测试服务端环境问题，与本变更无关） |
| 两棵 Linux 模板树 `go build -mod=vendor ./...` + `go test ./core/` | 通过（超时、封顶、架构校验用例全绿） |
| 两棵 Windows 模板树 `GOOS=windows go build -mod=vendor ./...` | 通过；`go vet` 告警数与基线一致（30 条，均为 BOF 加载器既有的 `unsafe.Pointer` 告警） |
| `cd sdk && make check` | 通过 |
| `openspec validate --all` | 33 项通过，0 失败 |
| `openspec validate 2026-11-22-plugin-chain-hardening --strict` | 通过 |

## 4. Windows 实机补验结果（2026-11-22）

- **平台**：master + http_bind_worker + fileworker 部署在 Linux 测试机 `192.168.178.155`
  （`/APP/xuantong`）。按 HEAD `d81db92` 重建这三个二进制，并把
  `internal/httpworker/builder/beacons/http` 模板树同步到节点的 `beacons/http` 后重启、探活。
- **被控端**：Windows 11 `DESKTOP-1AM242Q`（amd64）。用监听器按本变更模板树现场编译的
  Windows trojan（`payload_salt=945d95a09934666761df5d52ac56178e`、
  `sha256=09b58d47accb484a82c76583af36de0f9824056dc039fb4c037920977f9122a0`，
  7.73 MB）投放；主机标识 `6fdae08467d3fe3b77c97a7260dcb8e0`、`current_process=8408`、
  `caps` 含 `file_cred_v1`。

### 4.1 正常 BOF 加载（回归）

| 项 | 实测 |
|---|---|
| 任务 | `154a8096-be56-4720-a7be-0389e2e5e3b0`（插件 `hello`，`filetype=bof`，`entry=go`） |
| 结果 | `hello-bof: 加载链路 OK（args=0）` |
| 展示的 `task_content` | `192.168.178.155:27003\|***\|bof\|go\|<已隐藏 0 字节>` |
| 节点库同一条 `c2_task_log.task_content` | 同上（凭据段为 `***`） |

### 4.2 Windows 非 BOF（exe）插件落地与清理

插件 `pathtest`（`filetype=exe`、`executor=exec`，1.68 MB）带参数 `alpha beta` 下发：

| 项 | 实测 |
|---|---|
| 任务 | `ddbc3e07-6407-4f04-b87b-8e39fc0b8006` |
| 落地路径 | `C:\Users\15277\AppData\Local\Temp\89d6abd7da1c6ff2.exe`（`os.TempDir()` + 16 位十六进制 + `.exe`） |
| 参数 | 插件自报 `args=["alpha beta"]` |
| 执行期文件 | 存在（创建时间 15:37:45，任务返回前 `Test-Path=True`） |
| 执行后文件 | 已清理（15:38:13 `Test-Path=False`） |
| 结果 | `plugin-exe: exe=... args=["alpha beta"]` / `plugin-exe: slept 20s, exit` |

下载失败分支与成功分支共用同一个 `defer os.Remove(tempname)`：本次成功路径的清理即由
该 defer 完成；失败发生在建文件之前时（如 §4.5 的 `Access is denied`）磁盘上不会产生文件。

### 4.3 BOF 入口 300 秒超时与占用释放

`loop` BOF（入口为 `for(;;) Sleep(1000)`，真实 COFF，`arch=x64`）：

| 项 | 实测 |
|---|---|
| 任务 | `6574b36d-4589-42fd-aab1-8ac6f329a6e4`（15:38:19 下发） |
| 结果（15:43:43 取回） | `[!] BOF 入口未在 5m0s 内返回，已放弃等待；该 BOF 后续输出不再回传` |
| 超时期间心跳/任务 | 15:39:08 下发 `whoami`（`ff73dba7-6d4c-48a1-92bb-59ac8248d6bb`），15:39:24 正常返回 `desktop-1am242q\15277` |
| 超时后新 BOF | `54a55877-a26e-44f1-a055-f27915896993` 正常加载，结果 `hello-bof: 加载链路 OK（args=0）`，未被「另一个 BOF 正在执行」拒绝 |
| 主机状态 | 全程 online，`current_process` 未变 |

### 4.4 监听器节点落库脱敏

节点库 `c2_task_log` 中，本次部署后的 0xA8 行凭据段均为 `***`：

```
5ecbf198-9fb1-4fad-bbc9-00deb421aabc|0xA8|192.168.178.155:27003|***|bof|go||hello-bof: 加载链路 OK（args=0）
ddbc3e07-6407-4f04-b87b-8e39fc0b8006|0xA8|192.168.178.155:27003|***|exe|exec|alpha beta|...
6574b36d-4589-42fd-aab1-8ac6f329a6e4|0xA8|192.168.178.155:27003|***|bof|go||[!] BOF 入口未在 5m0s 内返回...
```

部署前的历史行仍是明文（脱敏只作用于新写入；`c2_task_log` 共 12 条 0xA8，其中 6 条为
本次新行，凭据段均为 `***`）。控制台 / MCP 展示的 `task_content` 与节点库一致。

### 4.5 测试环境注意（非产品缺陷）

测试机最初经 WMI / 工作区路径启动后门时，进程被降到 **Low 完整性**（`whoami /groups`
显示 `Mandatory Label\Low Mandatory Level`），exe 插件写 `%LOCALAPPDATA%\Temp` 被系统
拒绝，回报 `文件传输失败\nopen C:\Users\...\Temp\<16hex>.exe: Access is denied.`；
把后门放到 `%TEMP%` 以 Medium 完整性启动后，同一插件恢复正常。该现象由测试机的启动
方式（低完整性令牌）造成，不是插件链路缺陷；但它同时说明：**后门自身权限不足以写临时
目录时，exe 插件会明确回报可读错误，且不会留下残留文件**。

## 5. 已知限制

- **后端护栏需重新编译部署载荷才生效**：本次的超时、输出上限、架构校验与落盘路径加固
  都在后端模板树里，存量已部署的后门仍是旧行为（无超时、无上限、无架构校验）。
- **架构前置校验依赖插件声明**：插件未在 `config.json` 声明 `arch` 时 master 跳过前置
  校验，由后端按插件真实字节兜底；存量插件记录没有该段，需前置拒绝时重新加工一次。
- **后门侧不回收被放弃的 BOF 线程与镜像内存**：与既有「镜像不主动释放」设计一致，
  需重启后门才会彻底释放。
- **Windows 常见 zip 打包工具的条目分隔符（2026-11-22 已修复）**：Windows 的
  PowerShell `Compress-Archive` / 资源管理器把条目名写成反斜杠
  （`exe-plugin\config.json`），修复前 `util.Unzip` 只按正斜杠剥离顶层目录，这类插件包
  会报「读取插件配置文件失败」。现已改为先归一化再剥离，Windows 压缩包可直接加工；
  实机复验见 `docs/verification-2026-11-22-plugin-zip-separator.md`。
