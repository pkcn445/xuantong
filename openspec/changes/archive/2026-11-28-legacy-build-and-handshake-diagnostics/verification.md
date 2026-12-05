# Verification

## 环境

- C2：192.168.178.155（Ubuntu，master v2.0.0 + http_bind_worker）
- 靶机：Windows 7 SP1 x64（192.168.124.45）、Server 2012 R2 x64（192.168.124.47）
- 构建工具链：默认 Go 1.27.4；旧系统 Go 1.20.14（`/opt/xtrel/toolchains/go1.20-xt`）

## 1. 旧系统构建通道

| 检查 | 结果 |
|---|---|
| 菜单 `legacy_windows` | `enabled=True default=True`（节点 `legacy_windows=true`） |
| 未显式传选项的生成请求 | 产物 2,428,416 字节，PE `OS 6.1 / Subsystem 6.1` |
| 默认工具链对照（修复前） | 3,100,160 字节，PE `10.0`，Win7 报「不是有效的 Win32 应用程序」 |
| 两台靶机上线 | Win7 `NT AUTHORITY\SYSTEM`（服务）、2012 `NT AUTHORITY\SYSTEM`，心跳 10s 正常 |
| 单测 | `go test ./internal/httpworker/{builder,rpcserver,localcfg}` 全绿 |

**兜底校验**：`checkLegacyPE()` 在子系统 >6.1 时返回
`旧系统兼容构建失败：产物子系统版本为 10.0…（请检查 go_legacy…）`。代码路径由
`useLegacyWindows()` 触发，仅在显式选择旧工具链时执行。

## 2. 横向链路（跨主机）

修复前：链路 `active`、管道 `ERROR_PIPE_BUSY`（已连上）、中继 600 秒无错误，
但叶子始终不接入。

修复后（两棵 Windows 树的 `core/pipe_windows.go`）：

| 方向 | 链路 ID | 叶子主机 | 结果 |
|---|---|---|---|
| Win7 → 2012 | `9333342f16fe…` | `27752d7b148f…` | 叶子接入，`whoami`=`nt authority\system`，执行成功 |
| 2012 → Win7 | `70353fdd927c…` | `99ae1ef5c489…` | 叶子接入，`whoami`=`nt authority\system` |

0xB8 步骤日志（以 Win7→2012 为例）：ADMIN$ 会话 → 写载荷 → 创建服务 → 启动 →
标记删除 → 待启动（0xB6）→ 叶子接入（`state=active`，`child_host_id` 非空）。

## 3. 命令与 BOF 回归

| 检查 | 修复前 | 修复后 |
|---|---|---|
| `echo "hello world"` | `\"hello world\"` | `"hello world"` |
| `whoami /groups \| findstr /I "S-1-5-32-544"` | exit 1 | 输出 Administrators 行 |
| 失败命令 | 只有 `exit status N` | 附带 stderr 原文 |
| BOF Win7（6 项） | — | 与修复前一致；`bofwin8` 明确报未解析符号 |
| BOF 2012（6 项） | — | `bofwin8` 成功，其余正常 |

## 4. 握手拒绝诊断

构造：把 2012 的系统时间调慢 10 分钟后重启后门。

| 检查 | 结果 |
|---|---|
| 系统日志 | `拒绝握手：stale handshake（时间戳越界：目标机比监听器慢 601 秒（允许 ±300 秒），请先校正目标机时间） 来源 192.168.178.1 主机标识 f00072be113c`（3 条） |
| 探活 detail_json | `handshake_rejects` 2 条，`reason=stale handshake`、`skew_seconds=601`、带 IP 与主机标识前缀 |
| 时钟恢复后 | 目标机重新上线，心跳正常 |
| 单测 | `TestStaleHandshakeRecorded`、`TestRejectRingKeepsNewest`、`TestPayloadProofRequiredRejectsLegacy`（扩展断言）全绿 |

## 5. 未覆盖项

- `checkLegacyPE` 的失败分支未做端到端实机注入（需把 `go_legacy` 指向 1.27 并重启节点）；
  逻辑由编译期只读 PE 头完成，单测未覆盖该函数。
- 服务名 1072 重试分支未做定向触发（需要精确制造「服务已标记删除」窗口）；
  连续投递实测未再复现该错误。
