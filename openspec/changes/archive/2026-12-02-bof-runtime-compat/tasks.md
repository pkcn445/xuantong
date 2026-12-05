# Tasks

- [x] 1. `sdk/bof/format.go`：长度修饰新增 `w`；`s`/`S`/`c` 按 MSVC 窄 printf 语义区分宽窄（`%S`/`%ls`/`%ws` 宽串、`%hs` 窄串、`%lc`/`%wc` 宽字符）；`FormatPrintf` 新增 `readWide func(uintptr, int) string` 回调参数；default 分支消耗一个参数位再输出标记。验证：`cd sdk && go test ./bof/ -run TestFormat -v`
- [x] 2. `sdk/bof/format_test.go`：新增用例——`%S`/`%ls`/`%ws` 宽串、`%hs` 显式窄串、宽动词后 `%d` 对齐、未知动词（`%q`）消耗参数位、`%lc`、精度/宽度与宽串组合。验证：`cd sdk && go test ./bof/ -count=1`
- [x] 3. 同步 `format.go` 到两棵 Windows 树（`beacons/http/Windows/core/bof/`、`beacons/http/ShellCode/Windows/core/bof/`，逐字节 cp）。验证：`go test ./internal/httpworker/builder/ -run TestBOFLoader`
- [x] 4. 两棵树 `core/bof/api_windows.go`：新增 `wString`（UTF-16LE NUL 结尾 → `utf16.Decode` → UTF-8，上限按字符数钳制）；`cbPrintf`/`cbFormatPrintf` 传入宽串读取回调。验证：两文件 `diff` 为空 + `go test ./internal/httpworker/builder/`
- [x] 5. `sdk/bof/qualname.go`：纯函数 `SplitQualified(name) (mod, fn string, ok bool)`（首 `$` 切分、`$` 不在首尾）+ `qualname_test.go`；加入 `bof_sync_test.go` 的 shared 清单并同步两树。验证：`cd sdk && go test ./bof/` + 主仓 `go test ./internal/httpworker/builder/ -run TestBOFLoader`
- [x] 6. 两棵树 `core/bof/symbols_windows.go`：`Resolve` 在 Beacon API/内置之后插入 `DLL$` 分支（`SplitQualified` + 模块名补 `.dll` + 复用 `loadDLL`/`resolveDLL`，失败点名模块与导出、不回落裸名）；`loadDLL` 改 `GetModuleHandleA` 优先、未命中再 `LoadLibraryA`。验证：两文件 `diff` 为空；Windows 实机用例 R1 覆盖
- [x] 7. 两棵树 `core/bof/loader_windows.go`：`beginSession` 后移到重定位完成后；入口线程 `DuplicateHandle` 持真实句柄、正常返回 `CloseHandle`；超时分支 `TerminateThread`+`CloseHandle`，成功/失败两种回报文案（成功文案含「持有系统锁时可能不稳定，必要时重启后门」）。验证：两文件 `diff` 为空；Windows 实机用例 R3 覆盖
- [x] 8. `sdk/cmd/bofcheck/main.go`：`undefinedImport` 识别限定名，报告新增 `qualified` 段（模块名合法性提示），system-imports 提示文案对齐 §7.2 新顺序；`main_test.go` 补用例。验证：`cd sdk && go test ./cmd/bofcheck/`
- [x] 9. SDK 契约文档：`sdk/pluginsdk/include/xuantong_beacon.h` 顶部注释（宽字符动词、DLL$ 约定）、`sdk/spec/plugin-development.md`（§7.2 解析顺序加限定名分支与 DLL$ 说明、§8.3 动词与超时语义、§9 `FormatPrintf` 签名）、`sdk/CHANGELOG.md`（Breaking：`FormatPrintf` 增参；新增 DLL$ 解析）。验证：人工评审 + `cd sdk && make check`
- [x] 10. 主仓文档：`docs/plugin.md`（BOF 加载段的动词与超时措辞）、`docs/rpc-spec.md` §0xA8 执行期约束段（300 秒超时改「强制终止，失败回落放弃等待」）、`CLAUDE.md` 同步两处描述。验证：grep 旧措辞无残留（"放弃等待"仅在回落语境出现）
- [x] 11. 质量门禁：`cd sdk && make check`（fmt/vet/单测/契约漂移）；主仓 `go build ./...` 与 `go test ./internal/httpworker/builder/...`。验证：全部退出码 0
- [x] 12. Windows 实机验证（kali 172.16.234.132 部署平台、win7 172.16.234.134 运行后门，SSH 连接）：
  - R1 公开 BOF：取一个 CS 生态 DLL$ 写法的 BOF（或用 mingw 按 `KERNEL32$CreateFileA` 约定现写一个）打包 → 平台下发 → 正常执行出结果；再下发 `NOSUCHDLL$Foo` 样本 → 加载失败点名模块
  - R2 宽字符：`BeaconPrintf(CALLBACK_OUTPUT, "%S|ls:%ls|d:%d", wstr, wstr, 42)` → 宽串正确解码且 `42` 不错位；`%q` 未知动词后跟 `%d` 对齐
  - R3 超时回收：死循环 BOF（`for(;;);`）下发 → 300 秒后回报含「已终止」；观察后门进程线程数回落；同一主机再下发 R2 样本 → 正常执行
  - R4 回归：hostinfo/msgbox 示例 BOF（含异步回调注册/注销）输出与改前一致
  - 验证：控制台任务结果逐条核对；执行日志留痕正常

## 实机部署步骤（供第 12 项执行者参考）

1. 开发机交叉编译：`GOOS=windows GOARCH=amd64 go build`（后门模板树独立 module，`cd internal/httpworker/builder/beacons/http/Windows && go build -o /tmp/testbeacon.exe .`），或走正规链路：kali 部署六节点（替换旧平台）→ 控制台「后门生成器」生成 Windows 载荷
2. 替换旧平台：kali 上停旧进程/容器 → 部署新编译 master/http_bind_worker/fileworker（同机最简三节点即可）→ 前端添加节点
3. win7 经 SSH 投放后门并启动，确认主机上线
4. 测试 BOF 编译：`x86_64-w64-mingw32-gcc -c -O2 -fno-stack-protector -fno-asynchronous-unwind-tables -fno-unwind-tables -mno-stack-arg-probe -I sdk/pluginsdk/include test.c -o main.o` → `cd sdk && go run ./cmd/pluginbuild build -src <dir> -out x.zip` → 控制台上传登记 → 主机详情「加载插件」
