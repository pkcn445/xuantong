# Tasks

## 1. 加载器共享文件（sdk/bof，三处逐字节同步的源头）

- [x] 1.1 `sdk/bof/output.go`：新增 `CallbackScreenshot = 0x03`、`CallbackKeystrokes = 0x04` 常量；`Render()` 对截图块特判输出 `[VB-SCREENSHOT:png-base64 len=N]…[/VB-SCREENSHOT]` base64 标记块（绕过文本转换器）。验证：`go test ./bof/ -run TestRender` 新用例（合成 0x03/0x04 块）通过。
- [x] 1.2 `sdk/bof/output.go`：`DefaultConvert` 与 `GBKConvert` 把 `CallbackKeystrokes` 纳入文本分支（0x04 与 0x00 同语义）。验证：`go test ./bof/` 键击 GBK 回退用例通过。
- [x] 1.3 `sdk/bof/data.go`：新增 `DataPtr(parser, size)` 助手（返回缓冲区内原始指针并推进游标，不拷贝；越界返回 0）。验证：`go test ./bof/ -run TestDataPtr` 用例通过。
- [x] 1.4 `sdk/bof/output_test.go` / `data_test.go`：补 1.1–1.3 的单测（含混排顺序、截断标记、游标推进）。验证：`cd sdk && go test ./bof/` 全绿。

## 2. 两棵 Windows 模板树加载器

- [x] 2.1 同步 `sdk/bof/output.go`、`data.go` 到 `beacons/http/{Windows,ShellCode/Windows}/core/bof/`。验证：`go test ./internal/httpworker/builder/ -run TestBOFLoaderTemplatesStayInSync`。
- [x] 2.2 新增 `core/bof/hostinfo_windows.go`（两树同内容）：`getUserNameBuffer`（`secur32!GetUserNameExW` NameSamCompatible）、`getComputerNameBuffer`（`os.Hostname`）、`getProcessId`（`os.Getpid`）、`getSessionId`（`kernel32!ProcessIdToSessionId`）、`getNamedPipeName`（读 `config.LATERAL`，直连返回 FALSE）。验证：两树 `GOOS=windows go build ./...` 通过。
- [x] 2.3 `core/bof/api_windows.go`（两树）：8 个 cb 包装 + `buildBeaconAPI` 注册（`BeaconDataPtr`/`BeaconFormatInt`/`toWideChar`/5 个主机信息 API）。验证：`go test ./internal/httpworker/builder/ -run TestBeaconAPIHeaderMatchesLoader`。
- [x] 2.4 `core/bof/symbols_windows.go`（两树）：`Resolve` 对加载器命名空间（`Beacon` 前缀与 `toWideChar`）未命中返回「后门加载器未提供 <符号>，旧版后门需重新编译部署」错误。验证：新增/扩展 symbols 单测断言错误文案。

## 3. SDK 契约面

- [x] 3.1 `sdk/pluginsdk/api.go`：`BeaconAPIFunctions` 28→36（新增 8 个名字）。验证：`go test ./internal/httpworker/builder/ -run TestBeaconAPIHeaderMatchesLoader` 通过（三方比对生效）。
- [x] 3.2 `sdk/pluginsdk/include/xuantong_beacon.h`：声明 8 个 API、`CALLBACK_SCREENSHOT`/`CALLBACK_KEYSTROKES` 常量；「与 CS 差异」段补签名与语义（NamedPipeName 横向限定、toWideChar UTF-8 口径、截图 512 KiB 上限）。验证：3.1 的一致性测试反向守护（头文件漏声明即红）。
- [x] 3.3 `internal/httpworker/builder/beacon_api_header_test.go`：provided 集合提取从「`Beacon` 前缀」改为「前缀 + `toWideChar` 白名单」。验证：`go test ./internal/httpworker/builder/ -run TestBeaconAPIHeaderMatchesLoader`。

## 4. 示例 BOF（外部 agent 验证载体）

- [x] 4.1 新增 `sdk/examples/plugin-bof/hostinfo/hostinfo.c`：打印 5 项主机信息（PID 用 `BeaconFormatInt` 拼、用户名经 `toWideChar` 往返、参数用 `BeaconDataPtr` 读）；`selftest`（i 型，缺省 0）置 1 时发出内嵌 1×1 PNG（`CALLBACK_SCREENSHOT`）与两行合成键击（`CALLBACK_KEYSTROKES`）。验证：mingw 编译出 COFF。
- [x] 4.2 `hostinfo/config.json`、`build.sh`、`README.md`（照 msgbox 结构；README 记录内嵌 PNG 的 md5 供解码比对）。验证：`build.sh` 出 `hostinfo.zip` 且 `pluginbuild` 校验通过。

## 5. 前端截图渲染

- [x] 5.1 新增 `web-client/src/utils/screenshotBlock.js`：解析任务结果文本中的 `[VB-SCREENSHOT:png-base64 len=N]…[/VB-SCREENSHOT]` 块为 `{text, image}` 段落序列（保序；data URL 按魔数嗅探 png/jpeg）。验证：Vitest 单测（纯文本 / 纯块 / 混排 / 截断块）。
- [x] 5.2 `web-client/src/views/host/detail.vue` 任务日志：按 5.1 的段落序列渲染，图片可放大（el-image preview）与下载。验证：`npm run test` 组件用例 + 手工过一遍任务日志弹窗。

## 6. 文档与差距分析

- [x] 6.1 `sdk/spec/plugin-development.md` §8：支持矩阵加 8 行、回调类型清单补 0x03/0x04、§8.2 差异表、§8.3 补限制（截图须自压缩、键击适合有限时段采集、管道名横向限定）。验证：文中 API 数与 `api.go` 名单一致（36）。
- [x] 6.2 `sdk/CHANGELOG.md` Unreleased/Added 条目（API 清单、回调类型、示例、前端渲染）。验证：人工核对与实际改动一致。
- [x] 6.3 `cobalt-strike-gap-analysis.md` §7.2/§7.3：API 数 28→36、差距行改为已补齐并留「syscall 套件/DataStore 仍缺」的余量说明。验证：grep 无残留「缺主机信息类」表述。

## 7. 本地门禁（全量）

- [x] 7.1 主仓：`go test ./internal/httpworker/builder/...` + `go build ./...`。验证：全绿。
- [x] 7.2 两棵 Windows 树交叉编译：`GOOS=windows go build ./...`（各自 module 目录）。验证：通过。
- [x] 7.3 SDK：`cd sdk && make check`（格式化、vet、单测、契约漂移）。验证：通过，`rpc-manifest.json` 无漂移。
- [x] 7.4 前端：`cd web-client && npm run lint && npm run test`；host 详情有交互改动，跑 `npm run test:e2e`。验证：全绿。
- [x] 7.5 `openspec validate --all`（既有 5 个 strict 基线失败不算回归）。验证：本变更 delta 无新增失败。

## 8. 实机验证（交外部 AI agent 执行的 runbook）

- [x] 8.1 环境准备：`/tmp/xt-run` 布局起 master + http_bind_worker + fileworker；经生成器产出新编译 Windows x64 `trojan` 并部署到目标机，主机上线。验证：控制台主机列表可见（`WIN-1BRV0QGD3AI` 直连上线，pid 1740；产物 sha256 `07a2aed2…`）。
- [x] 8.2 插件加载（无参数）：文件页上传 `hostinfo.zip` → 主机详情「加载插件」选该插件执行。核对任务结果：username=`WIN-1BRV0QGD3AI\Administrator`、computer=`WIN-1BRV0QGD3AI`、pid=1740 与主机详情 `current_process` 一致、session=0 与进程快照 v2 自身进程一致、pipe name 报直连不可用。验证：任务结果逐项比对通过。
- [x] 8.3 回调自检：`selftest=1` 再加载。核对：结果含 `[VB-SCREENSHOT:png-base64 len=68]` 块与两行键击；前端任务日志渲染出 1×1 图片（可点击放大）；base64 解码后 68 字节、md5 `c5af1d0eb19ee8b9d16078c7a855efe5` 与 README 一致。验证：解码比对 + 界面截图。
- [x] 8.4 冒充联动（可选）：0xB9 steal `winlogon.exe`（PID 428）后加载 hostinfo → username 变为被冒充身份 `WORKGROUP\WIN-1BRV0QGD3AI$`；revert 后恢复 `WIN-1BRV0QGD3AI\Administrator`。**首轮失败**（见 8.8），修复后复验通过。
- [x] 8.5 横向场景（可选，需双机）：0xB8 投递 SMB 叶子（父级 dev-PC → `192.168.124.47`）→ 叶子上加载 hostinfo → pipe name 返回 `\\.\pipe\xtbof8x519628` 非空。验证：叶子任务结果。
- [x] 8.6 旧后门兼容（可选）：升级前编译的后门（dev-PC，28 API）加载 `hostinfo.zip` → 返回既有「未在系统 DLL 中找到符号」（新文案位于新加载器，旧二进制不可能产出），主机不死、心跳正常（alive_time 持续前进）。新加载器的「需重新编译部署」可读错误另用引用不存在符号的 BOF 验证通过（见 8.8）。
- [x] 8.7 汇报：逐项通过/失败 + 任务结果摘录，见 `docs/verification-2026-11-28-bof-api-extension.md`。

## 9. 实机验证发现与修复（8.4 回归）

- [x] 9.1 0xB9 模拟令牌桥接到 BOF 入口线程：两棵 Windows 树新增 `core/bof/impersonation_windows.go`（`SetImpersonationHook`），`loader_windows.go` 在入口线程 `LockOSThread` 后应用活跃模拟、退出 `RevertToSelf`；`core/token.go` 保存共享令牌副本、`activeImpersonation` 复制并应用，`tokenSteal` 记录 SAM 身份。验证：`GOOS=windows go build ./...` 两树通过；8.4 复验通过。
- [x] 9.2 门禁回归：主仓 `go build ./...` + `go test ./internal/httpworker/builder/...`；两树交叉编译；`cd sdk && make check`；前端 `npm run lint && npm run test`（183 通过）；`openspec validate --all`（40 passed / 0 failed）。验证：全绿。

## Workflow follow-up

- 实机验证通过后：`/opsx:archive 2026-11-28-bof-api-extension`（delta 合并回 `openspec/specs/bof-loader/`，归档摘要写行为变化）。
- 归档后按 memory 教训 grep 基线 spec 确认无旧标识残留。
