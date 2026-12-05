# Proposal

## Why

同事用 `sdk/pluginsdk` 开发 BOF 后暴露了三个运行时兼容缺陷，每一个都直接挡住「现成 BOF 拿来就用」这条主干路：

1. **`%S` 等宽字符动词缺失且未知动词不消耗参数**（`sdk/bof/format.go` default 分支不调 `next()`）。CS 生态大量 BOF 用 `%S`/`%ls` 打印 `wchar_t*`；现在的行为是输出 `<不支持的格式 %S>` 且**后续所有参数错位**——一条 `BeaconPrintf` 就能让整段输出变乱码。
2. **BOF 卡死后恢复代价高**（`loader_windows.go` 超时只放弃等待）。会话锁虽有 `defer endSession`，但卡死线程若持有 loader lock，下一个 BOF 会在符号解析的 `LoadLibraryA` 上死锁，`beginSession` 又在加载前就占用——此后所有 BOF 永远报「另一个 BOF 正在执行」，只能重启后门恢复，主机等于暂时丢失 BOF 能力。
3. **导入符号不认 `DLL$Symbol` 限定写法**（`symbols_windows.go` 只按裸名遍历 32 个系统 DLL）。CS 生态公开 BOF 几乎全部用 `KERNEL32$CreateFileA`、`WS2_32$socket` 这类约定，**没有一个能直接加载**，生态兼容名存实亡。

不做的话：同事与第三方作者只能逐个改写公开 BOF 源码、避开宽字符输出、祈祷 BOF 不卡死——SDK 的「BOF 开发套件」定位不成立。

## What Changes

三项行为级修复，全部落在**后门 BOF 运行时与 SDK 工具面**，不动控制面/数据面/RPC 协议、不动路由下标与任务类型：

1. **printf 宽字符与参数对齐**（`sdk/bof/format.go` + 两棵 Windows 模板树 `core/bof/api_windows.go`）：
   - 按 MSVC 窄 printf 语义支持 `%S`/`%ls`/`%ws`（宽串）、`%hs`（显式窄串）、`%lc`/`%wc`（宽字符）；
   - 未知/不支持动词一律消耗一个参数位再输出标记（与浮点分支同策略），杜绝参数错位；
   - `FormatPrintf` 增加宽串读取回调参数（SDK 公开 API 签名变更，记入 `sdk/CHANGELOG.md`）。
2. **入口超时后的线程回收与会话占用时序**（`loader_windows.go` + `symbols_windows.go`，两树同步）：
   - 入口线程经 `DuplicateHandle` 持有真实线程句柄；300 秒超时改判**强制终止**（`TerminateThread` + `CloseHandle`），终止失败回落现行「放弃等待」；回报文案如实说明「若该线程持有系统锁，后门可能不稳定」；
   - 会话占用（`beginSession`）后移到符号绑定/重定位完成之后——加载阶段卡死不再永久占住「另一个 BOF 正在执行」；
   - `loadDLL` 改为 `GetModuleHandleA` 优先、未命中再 `LoadLibraryA`——绝大多数系统 DLL 已加载，后续 BOF 的 loader lock 死锁暴露面大幅收窄。
3. **`DLL$Symbol` 限定导入**（`sdk/bof` 新纯函数 + `symbols_windows.go` + `sdk/cmd/bofcheck`）：
   - 解析顺序在 Beacon API/加载器内置之后插入限定名分支：`MOD$Name` → `LoadLibrary("<mod>.dll")` + `GetProcAddress("<Name>")`，模块名大小写不敏感、复用既有缓存；失败点名模块与导出，不回落裸名搜索；
   - `__imp_MOD$Name` 由既有 `__imp_` 剥前缀路径自然覆盖；
   - `bofcheck` 把限定导入单独列报，出包前即可发现拼错的模块名。

## Capabilities

### New Capabilities

（无——三项都是既有 `bof-loader` 能力内的行为修正与扩展）

### Modified Capabilities

- `bof-loader`:
  - **MODIFIED** `Beacon 数据、格式化与输出 API`：动词集扩到宽字符语义；未知动词必须消耗一个参数位；
  - **MODIFIED** `BOF 入口调用必须有时间上限`：超时从「放弃等待、线程不回收」改为「尽力强制终止线程、镜像仍不回收、失败回落放弃等待」，并如实回报终止结果；
  - **ADDED** `DLL$ 限定导入解析`：`MOD$Name` 形态的未定义符号按模块限定解析，错误信息点名模块与导出。

## Impact

- **受影响进程**：`cmd/http_bind_worker` 编译出的 Windows 后门（模板树变更，需重新编译部署后门才生效）；master/fileworker/其余 worker **零改动**。
- **后门模板同步（硬规矩）**：`sdk/bof/format.go` 与新增纯函数文件必须逐字节同步到 `beacons/http/Windows/core/bof/` 与 `beacons/http/ShellCode/Windows/core/bof/`（`internal/httpworker/builder/bof_sync_test.go` 守护）；`loader_windows.go`/`symbols_windows.go`/`api_windows.go` 为两树逐字节一致的 Windows 专属文件。
- **SDK 对外契约**：`FormatPrintf` 签名变更（Breaking）、`bofcheck` 报告新增限定导入段——同步 `sdk/spec/plugin-development.md`（§7.2 解析顺序、§8.3 已知限制）、`sdk/pluginsdk/include/xuantong_beacon.h` 顶部注释、`sdk/CHANGELOG.md`；`cd sdk && make check` 与 `workercheck` 必须保持通过。
- **主仓文档**：`docs/plugin.md` 与 `docs/rpc-spec.md` §0xA8 执行期约束段（300 秒超时语义措辞）同步更新；`CLAUDE.md` 的 BOF 约束描述同步。
- **不涉及**：`sdk/proto`、路由下标、任务类型、token 位置、桶权限——无三处同步义务。
- **升级兼容**：无协议面变化；后门不重编译则维持旧行为（宽字符动词照旧缺失、超时照旧放弃等待），平台侧无需同批升级。
