# Proposal

## Why

BOF 加载器目前只提供 28 个 Beacon API，与 Cobalt Strike 生态相比缺主机信息类 API（用户名 / 计算机名 / PID / 会话 ID / 管道名）与截图 / 键击两类输出回调，`toWideChar` 等官方 `beacon.h` 里的常用工具函数也缺失。第三方 BOF 因此要么编译不过（符号缺失）、要么被迫绕开这些入口自写一遍——「现成 BOF 直接复用」这条玄同最大的生态兼容优势被 API 面宽度卡住。不补的话，每移植一个依赖这些 API 的社区 BOF 都要做源码改造，移植成本随插件数量线性增长。

## What Changes

- **加载器新增 5 个主机信息 API**（两棵 Windows 模板树 `core/bof` 同步）：
  `BeaconGetUserName(char*, int)`（取当前线程有效令牌身份，冒充后随之变化）、
  `BeaconGetComputerName(char*, int)`、`BeaconGetProcessId(void)`、`BeaconGetSessionId(void)`、
  `BeaconGetNamedPipeName(char*, int)`（仅横向 SMB 叶子返回管道地址，直连后门返回 FALSE）。
- **加载器新增 3 个官方 beacon.h 工具 API**：`toWideChar(char*, wchar_t*, int)`（UTF-8 口径）、
  `BeaconFormatInt(formatp*, int)`、`BeaconDataPtr(datap*, int)`（取原始指针不拷贝）。
- **新增两类输出回调**：`CALLBACK_SCREENSHOT`(0x03) 与 `CALLBACK_KEYSTROKES`(0x04)。
  截图块在任务结果里渲染为带标记的 base64 块（`[VB-SCREENSHOT:png-base64]…[/VB-SCREENSHOT]`，
  受既有 512 KiB 输出上限约束）；键击块按文本呈现。
- **前端主机详情任务日志**把截图标记块渲染成图片（可放大 / 下载），解析逻辑为纯函数并配单测。
- **符号解析错误可读化**：旧后门加载引用新 API 的 BOF 时，报「当前后门未提供 API X，需重新编译部署」
  而不是误导性的「未在系统 DLL 中找到符号」。
- **SDK 契约同步**：`sdk/pluginsdk/api.go` 名单 28→36、`include/xuantong_beacon.h` 新声明与
  「与 CS 差异」说明、`sdk/spec/plugin-development.md` 支持矩阵、`sdk/CHANGELOG.md`、
  新增 `sdk/examples/plugin-bof/hostinfo/` 示例（外部 agent 实机验证载体，含回调自检参数）。
- **非破坏性**：无 proto / RPC 方法 / 路由下标 / 任务类型 / 桶权限变更，0xA8 内容格式不变；
  旧 BOF 不受影响，旧后门遇到新符号给出可读错误。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `bof-loader`: 新增「主机信息与工具 Beacon API」requirement（8 个 API 的语义与场景、
  符号缺失的可读错误）；「输出聚合、编码与上限」requirement 增补截图 base64 标记块与
  键击文本呈现（保留既有场景）。

## Impact

- **后门模板（两棵 Windows 树，逐字节一致由 `bof_sync_test` 守护）**：
  `internal/httpworker/builder/beacons/http/{Windows,ShellCode/Windows}/core/bof/`——
  `api_windows.go`（注册）、新增 `hostinfo_windows.go`（实现）、`symbols_windows.go`（错误可读化）、
  `output.go` / `data.go`（共享文件，`sdk/bof` 三处逐字节同步）。
- **协议面**：控制面 / 数据面 / RPC 均零改动；不涉路由下标、任务类型、token 位置、桶权限，
  不触发「proto + docs/rpc-spec.md + Beacons 三处同步」（模板树改动是加载器实现本身，非协议）。
  任务结果仍是文本通道，截图走带标记 base64 块，单结果独占信封（1 MiB 上限内）。
- **SDK 模块**（`sdk/`，独立 Go 模块）：`pluginsdk/api.go`、`pluginsdk/include/xuantong_beacon.h`、
  `bof/output.go`、`bof/data.go`、`spec/plugin-development.md`、`CHANGELOG.md`、
  `examples/plugin-bof/hostinfo/`；`rpc-manifest.json` 不变（无方法变化）。
- **主仓**：`internal/httpworker/builder/beacon_api_header_test.go`（provided 集合提取需纳入
  非 `Beacon` 前缀的 `toWideChar`）；`cobalt-strike-gap-analysis.md` §7 差距行更新。
- **前端**：`web-client/src/views/host/detail.vue`（任务日志截图块渲染）、
  新增 `web-client/src/utils/` 解析纯函数与 Vitest 用例。
- **需要重新编译部署后门才生效**：存量后门不含新 API；加载引用新 API 的 BOF 会得到可读的
  「需重新编译部署」错误，主机不死、心跳照常。
