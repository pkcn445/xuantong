# BOF API 扩展（bof-api-extension）实机验收记录

- 日期：2026-11-28
- 变更：`openspec/changes/2026-11-28-bof-api-extension`（spec-driven；本地部分 23/30，剩余第 8 组实机验证）
- 类型：新增能力（加载器 8 个 Beacon API + 0x03/0x04 回调 + 前端截图渲染）
- 平台：1 台 Linux 部署机（master + 五类内置 worker）、2 台 Windows 目标机
- 执行：外部 AI agent（DeepSeek Harness），按 `tasks.md` 第 8 组 runbook 逐项执行
- 结论：**8.1–8.3、8.5 全部通过；8.4 首轮失败，定位并修复后复验通过；8.6 兼容性通过（旧二进制只能返回既有泛化错误，新加载器的可读错误另用缺失符号 BOF 端到端验证通过）**。门禁全绿。
- 代码基线：`34fd05f`（同事实现）+ `c076bff`（本次验收修复与证据）；归档提交 `b2ae251`
- 归档状态：已于 2026-11-28 执行 `openspec archive 2026-11-28-bof-api-extension -y`，变更移入 `openspec/changes/archive/2026-11-28-bof-api-extension`，delta 合并回 `openspec/specs/bof-loader/`，`openspec validate --all` 39 passed / 0 failed。

## 0. 环境与构建

| 角色 | 位置 | 说明 |
|---|---|---|
| master | `192.168.178.155:8080` | 控制台 `/:8080/app/#/`，明文 HTTP；前端含截图渲染 chunk |
| 监听器节点 | `192.168.178.155:7910` / `:27001` | `xuantong-http`，`http/v1`，`builder_v1`/`lateral_v1` |
| 文件管理节点 | `192.168.178.155:7920` / `:27002` / `:27003` | `xuantong-file`，`file/v3`，`cred_store_v1` |
| 端口中继 | `192.168.124.2:27001/27003 → 192.168.178.155` | 目标机在 `192.168.124.0/24`，C2 在 VMnet8，用户态 relay 转发 |
| Windows 目标（直连） | `192.168.124.47`（`WIN-1BRV0QGD3AI`，Windows Server 2012） | 新 trojan 以 `Administrator` 启动，pid 1740 |
| Windows 父级（升级前旧后门） | `192.168.124.45`（`dev-PC`，Windows 7） | 28 API 旧后门，SYSTEM，用于 8.6 与 8.5 父级 |
| 横向叶子 | `192.168.124.47`（`WIN-1BRV0QGD3AI`，SYSTEM，pid 2912） | 0xB8 psexec 投递，入口 `lateral` |

构建（VM 上，Go 1.27.4，`CGO_ENABLED=1`，`-trimpath`；sqlite 驱动需要 cgo，不能在 Windows 宿主上交叉编译）：

```bash
cd /opt/xtrel/src-bof
go build -trimpath -o bin-linux/xuantong-master ./cmd/master
go build -trimpath -o bin-linux/xuantong-http-bind-worker ./cmd/http_bind_worker
```

前端先 `npm run build` 覆盖 `internal/master/webui/dist` 再编 master（`go:embed`）。产物摘要：

| 产物 | SHA-256 |
|---|---|
| `xuantong-master` | `4ed797cc581e788bd7dc71fa893a7a6d529cb406d4fc159161f57cadfc42e903` |
| `xuantong-http-bind-worker` | `ac339d4cb2e92fffe8b36e203e0f2d6824e153f3d2a1d41a5a5093cd916f0c99` |
| 新 Windows trojan（`1795867219634778472.exe`） | `07a2aed2faf4ab6e3ce9b33ad33357f06ee78e8a0b1837367d4f25e452c2ea74` |

> 监听器与 BOF 模板树（`beacons/http/{Windows,ShellCode/Windows}/core/bof`）同批更新；只换 master 与监听器两个二进制，fileworker/pty/nc/proxy 保持不变。

## 1. 逐项结果

| # | 项目 | 结果 | 证据 |
|---|---|---|---|
| 8.1 | 环境准备 + 新编译后门上线 | ✅ | [runbook-evidence.txt](verification-artifacts/2026-11-28-bof-api-extension/runbook-evidence.txt) §8.1、[generate.json](verification-artifacts/2026-11-28-bof-api-extension/generate.json) |
| 8.2 | 无参数加载 hostinfo（5 项主机信息） | ✅ | [tasklog-noparam.json](verification-artifacts/2026-11-28-bof-api-extension/tasklog-noparam.json) |
| 8.3 | `selftest=1` 截图/键击回调 + 前端渲染 | ✅ | [tasklog-selftest.json](verification-artifacts/2026-11-28-bof-api-extension/tasklog-selftest.json)、[01-hostinfo-log.png](verification-artifacts/2026-11-28-bof-api-extension/01-hostinfo-log.png)、[02-hostinfo-preview.png](verification-artifacts/2026-11-28-bof-api-extension/02-hostinfo-preview.png)、[ui-report.json](verification-artifacts/2026-11-28-bof-api-extension/ui-report.json) |
| 8.4 | 0xB9 冒充联动（可选） | ✅（修复后复验） | [runbook-evidence.txt](verification-artifacts/2026-11-28-bof-api-extension/runbook-evidence.txt) §8.4、§8.6 补充 |
| 8.5 | 0xB8 SMB 叶子管道名（可选） | ✅ | [runbook-evidence.txt](verification-artifacts/2026-11-28-bof-api-extension/runbook-evidence.txt) §8.5 |
| 8.6 | 升级前旧后门兼容（可选） | ✅（见 §2.6 的口径说明） | [runbook-evidence.txt](verification-artifacts/2026-11-28-bof-api-extension/runbook-evidence.txt) §8.6 |
| 8.7 | 汇报 | ✅ | 本文件 |

## 2. 逐项详情

### 2.1 8.1 环境与上线

- 监听器探活：`version=2.0.0`、`host_count=4`、`features=["builder_v1","console_v1","lateral_v1"]`；master/文件/pty/nc/proxy 均在线。
- 生成器以 `trojan / windows / amd64 / ["nocgo","legacy_windows","file_transport_ws"]` 生成 6.18 MB 产物，经文件节点 `trojan` 桶取回，PE32+ x86-64。
- 目标机放置于 `C:\Windows\Temp\txbof-verify2.exe`，WMI `Win32_Process.Create` 启动；主机 `9a5b3e4d59eb8c4e915b2a154a3b4ef0` 以 `direct` 入口上线，`current_process=1740`、`caps` 含 `token_ops_v1`/`lateral_*`。
- 说明：反沙箱 `TimeSleep()` 固定 180 秒，部署后约 3 分钟才首次心跳，属预期行为。

### 2.2 8.2 无参数 hostinfo

任务 `0xA8`（plugin `hostinfo`，`bof/go`，参数 4 字节）结果：

```text
user   : WIN-1BRV0QGD3AI\Administrator (toWideChar roundtrip 29 wide chars)
host   : WIN-1BRV0QGD3AI
pid    : 1740
session: 0
pipe   : (direct beacon, no lateral pipe)
```

- `pid 1740` 与主机详情 `current_process` 一致；
- 进程快照 v2（`process_json`）中 pid 1740 自身条目为 `session: 0`，与 API 返回一致；
- 用户名/计算机名与主机详情一致；直连后门的 `BeaconGetNamedPipeName` 返回 FALSE（输出 `(direct beacon, no lateral pipe)`）；
- `BeaconDataPtr` 读取 4 字节参数、`BeaconFormatInt` 拼 pid、`toWideChar` 往返（29 wide chars）均工作。

### 2.3 8.3 selftest 截图/键击回调

结果（同一任务）包含：

```text
selftest: emitting screenshot (68 bytes) and keystrokes
[VB-SCREENSHOT:png-base64 len=68]iVBORw0KGgo…CYII=[/VB-SCREENSHOT]
notepad.exe
selftest-keystrokes-123
```

解码核验：68 字节、PNG 魔数 `89504e470d0a1a0a`、md5 `c5af1d0eb19ee8b9d16078c7a855efe5`，与 `sdk/examples/plugin-bof/hostinfo/README.md` 记录一致。键击两行按文本呈现，未被当作未知二进制。

前端（Playwright + Chrome，`/app/#/host/9a5b…` → 命令执行 → 其他）：

- 任务日志渲染出 3 个截图组件（三次 selftest 任务），图片可点击放大，预览层 `naturalWidth/Height = 1×1`；
- 文本区出现 `截图 68 字节 · 点击放大`、`selftest: emitting screenshot` 与两行键击；
- **DOM 中无 base64 字面量**（`log_has_base64_literal=false`），图片走标记块解析；
- 页面无 JS 错误（`page_errors=[]`），加载的是新构建的 `detail-C9Lm05j_.js`。

### 2.4 8.4 0xB9 冒充联动：首轮失败与修复

**首轮结果（失败）**：`token/steal 428` 返回成功，但随后 hostinfo 仍返回 `WIN-1BRV0QGD3AI\Administrator`，与 steal 前相同。

**根因**：0xB9 的 `ImpersonateLoggedOnUser` 在 core 的专用令牌线程上执行（该线程用于 SMB/SCM 远程操作）；BOF 入口在另一条 `runtime.LockOSThread` 的线程执行。`BeaconGetUserName` 调 `GetUserNameExW` 取的是**调用线程**的有效令牌，因此看不到令牌线程上的模拟。规范场景「冒充后用户名跟随变化」因此不成立。

**修复**（两棵 Windows 树同步，逐字节一致）：

| 文件 | 变更 |
|---|---|
| `core/bof/impersonation_windows.go`（新增） | `SetImpersonationHook` / `applyImpersonation`：加载器侧窄钩子，不反向依赖 core |
| `core/bof/loader_windows.go` | BOF 入口协程 `LockOSThread` 后应用活跃模拟，退出时 `RevertToSelf` |
| `core/token.go` | 保留共享令牌副本；`activeImpersonation` 复制并应用；`tokenSteal` 记录实际 SAM 身份 |

`BeaconGetUserName` 仍是 `GetUserNameExW` 的线程语义；区别是 BOF 整段执行现在都处于被冒充令牌下（对文件/注册表等其它线程级 API 同样成立）。

**复验**：

```text
1795867492 | steal|428 | 已窃取并模拟 PID 428 的令牌：WORKGROUP\WIN-1BRV0QGD3AI$（前一个模拟已替换）
1795867495 | status     | 当前身份：WORKGROUP\WIN-1BRV0QGD3AI$（steal）
hostinfo   → user   : WORKGROUP\WIN-1BRV0QGD3AI$ (toWideChar roundtrip 26 wide chars)
1795867529 | revert     | 已恢复进程自身身份
hostinfo   → user   : WIN-1BRV0QGD3AI\Administrator (toWideChar roundtrip 29 wide chars)
```

（`winlogon.exe` 的 SYSTEM 令牌经 `NameSamCompatible` 解析为机器账户 `WORKGROUP\WIN-1BRV0QGD3AI$`，属 Windows 语义；关键是 steal 后跟随变化、revert 后恢复。）

### 2.5 8.5 横向 SMB 叶子

以升级前旧后门 `dev-PC`（`192.168.124.45`，含 `lateral_exec_psexec_v1`）为父级，`0xB8` 投递到 `192.168.124.47`（凭据 `192.168.124.47\Administrator`，`cleanup=full`，`auto_start=true`）：

- 受理返回 `link_id=353994d30831e5d618015ac47e888357`、`parent_addr=\\192.168.124.47\pipe\xtbof8x519628`；
- 叶子 `31d45f991f65e1e7f101f4d60f901339` 以 `entry=lateral` 上线，`current_process=2912`、`username=NT AUTHORITY\SYSTEM`；
- 叶子 hostinfo 输出 `pipe   : \\.\pipe\xtbof8x519628`（非空），与投递管道名一致。

说明：0xB8 投递的叶子仍是新模板编译，`config.LATERAL` 由 builder 编译期写入，`BeaconGetNamedPipeName` 走该配置。

### 2.6 8.6 旧后门兼容与可读错误

升级前的 `dev-PC` 旧后门（28 API，无新加载器文案）加载 `hostinfo.zip`：

```text
BOF 加载失败：符号：未解析符号 "__imp_BeaconGetUserName": 未在系统 DLL 中找到符号
```

- 主机未死：`online=true`，`alive_time` 从 `1795867606` 前进到 `1795867639`（25 秒后仍在心跳）；
- **口径说明**：runbook 期望的「需重新编译部署」文案由新加载器的 `symbols_windows.go` 产生，升级前编译的二进制里不存在这段代码，因此旧二进制只能返回既有泛化错误。这是旧产物的固有限制，不是本次实现回归。
- 为验证新加载器的可读错误，另编译一个引用不存在符号的 BOF（`BeaconDefinitelyMissing`）加载到新后门：

```text
BOF 加载失败：符号：未解析符号 "BeaconDefinitelyMissing": 后门加载器未提供 BeaconDefinitelyMissing，旧版后门需重新编译部署
```

该用例端到端覆盖了「加载器命名空间未命中 → 可读错误」路径，且主机保持在线（随后同一主机仍能执行 8.4 的 hostinfo）。

## 3. 修复与门禁

### 3.1 代码变更

- `internal/httpworker/builder/beacons/http/Windows/core/bof/{loader,impersonation}_windows.go`
- `internal/httpworker/builder/beacons/http/Windows/core/token.go`
- `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/bof/{loader,impersonation}_windows.go`
- `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/token.go`

两棵树对应文件逐字节一致（`TestBOFLoaderTemplatesStayInSync` 守护）；`BeaconGetUserName` 未改签名/语义，SDK 契约面（`pluginsdk/api.go`、`xuantong_beacon.h`、`rpc-manifest.json`）零漂移。

### 3.2 门禁

| 门禁 | 结果 |
|---|---|
| 主仓 `go build ./...` | ✅ |
| `go test ./internal/httpworker/builder/...` | ✅（含模板同步、API 头文件、可读错误源码断言） |
| 两棵 Windows 树 `GOOS=windows GOARCH=amd64 go build ./...` | ✅ |
| `cd sdk && make check` | ✅（格式化 / vet / 全量单测 / 契约漂移） |
| `cd web-client && npm run lint` | ✅ |
| `cd web-client && npm run test` | ✅ 28 files / 183 tests |
| `cd web-client && npm run test:e2e` | ✅ 32 passed（含「主机详情把插件任务的截图标记块渲染成图片」用例） |
| `openspec validate --all` | ✅ 40 passed / 0 failed（归档前）；归档后 39 passed / 0 failed |

> 备注：Windows 开发机 `core.autocrlf=true` 会让 `sdk/` 与模板树出现混合换行，模板逐字节对比测试在本地可能误报；验收在统一 LF 的源码树上执行（提交内容由 Git 归一化为 LF，不受影响）。

## 4. 结论

- 8.1–8.3、8.5、8.6 按 runbook 通过；8.4 首轮暴露的令牌联动缺口已修复并复验通过，属于本次变更范围内的必要修复。
- 新增 8 个 Beacon API、0x03/0x04 回调、前端截图渲染、旧后门可读错误路径均在实机得到验证；旧后门的「文案」限制已在 §2.6 说明，不影响新版本行为。
- 变更已归档：`openspec/changes/archive/2026-11-28-bof-api-extension`，delta 合并回 `openspec/specs/bof-loader/`。
