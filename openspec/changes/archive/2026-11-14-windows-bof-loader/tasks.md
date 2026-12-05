# Tasks

## 1. 共享 COFF 与打包库

- [x] 1.1 新增 `pkg/bof/coff.go`：COFF 头/节/符号/aux/字符串表/长名解析、边界校验与 CheckHeader。验证：`go test ./pkg/bof -run TestParse` 通过，畸形输入不 panic。
- [x] 1.2 新增 `pkg/bof/layout.go`：节布局、COMMON、`__imp_` 槽位、符号绑定与 AMD64 重定位（含 addend 读取）。验证：`go test ./pkg/bof -run TestLayout` 用 mock 内存/解析器覆盖 REL32/ADDR64/ADDR32NB/SECTION/SECREL。
- [x] 1.3 新增 `pkg/bof/format.go`：整数/指针变参格式化引擎（宽度/精度/长度修饰符/%n 拒绝）。验证：`go test ./pkg/bof -run TestFormat` 覆盖格式矩阵。
- [x] 1.4 新增 `pkg/bof/data.go`：`datap` 布局与 Parse/Int/Short/Length/Extract 纯逻辑。验证：`go test ./pkg/bof -run TestData` 断言 `unsafe.Sizeof` 与偏移，越界返回安全值。
- [x] 1.5 新增 `pkg/bof/output.go`：输出块收集、UTF-8/hex 渲染与 512 KiB 截断。验证：`go test ./pkg/bof -run TestOutput` 覆盖多段/未知类型/超限。
- [x] 1.6 新增 `pkg/bof/testdata/sample_bof.c` 与预编译 `sample_bof.o`（x86_64-w64-mingw32-gcc），并加样本解析测试。验证：`go test ./pkg/bof -run TestSampleBOF` 找到 `go` 入口与 BeaconPrintf 引用。
- [x] 1.7 新增 `pkg/bofmeta/manifest.go` 与 `pack.go`：manifest 校验、`i/s/z/Z/b` 打包、z/Z/b 长度上限与总长 1 MiB。验证：`go test ./pkg/bofmeta` 逐字节断言打包结果并覆盖非法 schema/必填/越界。

## 2. Windows 模板 BOF 加载器

- [x] 2.1 将 `pkg/bof/{coff,layout,format,data,output}.go` 逐字节复制到 `beacons/http/Windows/core/bof/`，包名保持 `bof`。验证：`cmp` 五对文件一致，`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor ./...` 通过。
- [x] 2.2 新增 `core/bof/mem_windows.go` 与 `loader_windows.go`：VirtualAlloc/VirtualProtect、镜像映射、符号绑定、重定位、入口查找与 `LockOSThread + SyscallN` 调用。验证：`GOOS=windows go build -mod=vendor` 通过；Windows 手工加载示例 BOF 可执行。
- [x] 2.3 新增 `core/bof/symbols_windows.go`：Beacon API 名表、`__imp_` 槽位、DLL 懒加载 GetProcAddress、`__chkstk/_chkstk`、`_fltused/__ImageBase/__security_*`。验证：Windows 手工加载引用 `LoadLibraryA` 与 `__chkstk` 的 BOF 成功，未解析符号报出符号名。
- [x] 2.4 新增 `core/bof/api_windows.go`、`callback_windows.go`、`token_windows.go`、`process_windows.go`、`values_windows.go`：全局 NewCallback 表与各组 Beacon API、TLS 会话路由、60 秒异步等待。验证：Windows 手工验证 Data/Format/Output/Token/Process/Value/Callback 各组行为。
- [x] 2.5 新增 `core/plugin_bof.go`：`DownPluginBytes` 走 WS RAPI[1] 内存拉取（≤16 MiB）与 `runBOF`（base64 解码、调用加载器、错误文案）。验证：Windows 手工加载后目标机无 `.o` 文件，大小超限返回可读错误。
- [x] 2.6 修改 `core/plugin.go` 的 `LoadPlugin`：`filetype=="bof"` 时走 `runBOF` 并直接 `TaskRetInfo`，非 BOF 路径不变。验证：Windows 手工分别加载 BOF 与 exe/powershell 插件，行为符合预期。
- [x] 2.7 将 2.1–2.6 的改动镜像到 `beacons/http/ShellCode/Windows/core/`。验证：两棵 Windows 树对应文件 `cmp` 一致，ShellCode/Windows 交叉编译通过。
- [x] 2.8 修改两棵 Linux 模板树的 `core/plugin.go`：`filetype=="bof"` 时下载前回报“当前平台不支持 BOF 插件”。验证：两棵 Linux 树交叉编译通过，代码走查确认不进入下载分支。
- [x] 2.9 新增 `internal/httpworker/builder/bof_sync_test.go`：校验根 `pkg/bof` 与两棵 Windows 树副本一致、两棵 Windows 树互一致、Linux 树含拒绝文案。验证：`go test ./internal/httpworker/builder/...` 通过。
- [x] 2.10 验证完整生成链路：Windows 后门以 garble=yes/no、UPX=yes、Mangle 常开生成，ShellCode/Windows 经 go-donut 生成。验证：四种产物生成成功且能上线（运行期由第 7 组验证）。

## 3. 协议与文档同步

- [x] 3.1 修改 `pkg/proto/fileworker.proto`：`FileMetaMsg` 增加 `string manifest = 8;`，运行 `pkg/proto/protogen.sh`。验证：`go build ./...` 通过，生成文件包含 Manifest 字段。
- [x] 3.2 修改 `docs/rpc-spec.md`：0xA8 的 BOF 语义、§3.3 插件元数据 manifest、plugin 桶/manifest 说明。验证：与 proto 和实现逐项对照，无旧描述冲突。
- [x] 3.3 新增 `docs/bof-plugin.md`：插件包结构、config.json manifest、bof_pack 类型、Beacon API 支持矩阵、编译参数与已知限制。验证：按文档构造的示例包能被 `ProcessPlugin` 接受。
- [x] 3.4 修改 `CLAUDE.md`：0xA8 表格、插件加工与 manifest、四棵树 BOF 约束。验证：`grep` 检查无“仅落盘执行”等旧描述。
- [x] 3.5 四棵模板树同步检查：Windows 两棵含一致 `core/bof`，Linux 两棵含明确拒绝分支，C stager 模板未改动。验证：`go test ./internal/httpworker/builder/...` 与 `git diff --stat` 人工确认。

## 4. 文件节点

- [x] 4.1 修改 `pkg/model/c2.go` 的 `Plugin` 增加 `Manifest string`（text）；确认 `ResourceModels` 已含 `Plugin`。验证：`go test ./pkg/model/...` 与 fileworker 启动 AutoMigrate 成功。
- [x] 4.2 修改 `internal/fileworker/meta/meta.go` 的 `AddPlugin` 增加 manifest 参数并落库。验证：新增/更新 meta 测试通过。
- [x] 4.3 修改 `internal/fileworker/rpcserver/plugin.go`：config.json 读取 arch/entry/args/binary；BOF 找 main.o/main.obj/main/binary；校验 COFF 头、大小与 manifest；持久化 manifest；失败回滚。验证：新增 `plugin_test.go` 覆盖合法 BOF、i386/ARM64/BigObj/MZ、缺文件、非法 manifest、旧 main.exe。
- [x] 4.4 修改 `internal/fileworker/rpcserver/server.go` 的 PLUGIN 分支填充 `Manifest`。验证：RPC 测试断言 BOF 项带 manifest、非 BOF 为空。

## 5. master

- [x] 5.1 修改 `internal/master/api/plugin.go`：`params` 改 `json.RawMessage`（对象=BOF、字符串=旧插件）；读 manifest；校验 Windows amd64 主机；按 manifest 打包并 base64；content 使用 entry；错误不回显参数值。验证：新增 `plugin_test.go` 覆盖成功、386/arm64/Linux 拒绝、缺必填/越界/坏 base64、旧 fileworker 无 manifest。
- [x] 5.2 修改 `internal/master/api/filemgr.go` 的 `PluginList` 响应增加 `manifest`（合法 JSON 返回对象，否则 null）。验证：fake fileworker 测试断言 BOF 项带对象、普通项为 null。
- [x] 5.3 修改 `internal/master/api/tasksummary.go` 的 `pluginSummary`：BOF 摘要只显示 key、bof/entry 与参数字节数。验证：`tasksummary_test.go` 断言摘要不含 base64。
- [x] 5.4 修改 `internal/master/api/cmd.go` 的 `echoTaskList`：BOF 的 `task_content` 第五段替换为 `<已隐藏 N 字节>`。验证：新增测试断言响应不含 base64 原文。

## 6. 前端

- [x] 6.1 修改 `web-client/src/api/files.js` 增加 `loadPlugin(hostid, pluginid, params, fileworker)`；修改 `api/normalize.js` 的 `pluginView` 解析 manifest 并暴露 isBof/arch/entry/argCount。验证：`normalize.test.js` 新增 manifest 字符串/对象/null 用例。
- [x] 6.2 新增 `web-client/src/components/BofLoadDialog.vue`：文件节点选择、BOF 插件列表、按 manifest 渲染 i/s/z/Z/b 表单、hex/本地文件输入、校验与提交。验证：`npm run build` 通过，手工打开对话框渲染正确。
- [x] 6.3 修改 `web-client/src/views/host/detail.vue`：新增“加载插件”按钮与门禁（在线/Windows/amd64），接入对话框；BOF 任务按命令类完整渲染并设 256 KiB 上限。验证：x64 主机可见可用，Linux/386 主机置灰，BOF 多行结果完整显示。
- [x] 6.4 修改 `web-client/src/views/file/index.vue`：插件列展示 `x64 · entry · N 参数` 摘要。验证：手工查看 BOF 与普通插件行均正确。
- [x] 6.5 运行前端测试与构建：`cd web-client && npm test && npm run build`。验证：全部测试通过、dist 生成。

## 7. 端到端与收尾

- [ ] 7.1 构造示例 BOF 包（config.json + main.o）上传到 temp 并调用 `/c2/plugininfo`。验证：文件管理页显示 manifest 摘要，plugin 表含 manifest。
- [ ] 7.2 Windows x64 测试机运行新模板后门，经主机详情加载同步 BOF。验证：任务日志返回预期输出，目标机无 `.o` 落盘，`BeaconPrintf/Format/Data` 行为正确。
- [ ] 7.3 验证异步 BOF：入口返回前注册回调、3 秒后输出并注销。验证：约 3 秒后收到一条聚合结果；60 秒超时返回提示且后续 BOF 可继续。
- [ ] 7.4 ShellCode/Windows 生成的载荷在测试机执行后重复加载 BOF。验证：与 7.2 结果一致。
- [ ] 7.5 兼容矩阵：旧后门收 BOF、旧 fileworker 无 manifest、Linux 后门、386/ARM64 主机、非 BOF 插件。验证：逐项得到预期错误或正常行为，后门继续心跳。
- [x] 7.6 运行 `openspec validate --all`。验证：变更与规格全部合法。

## Workflow follow-up

- 评审通过后运行 `/opsx:apply "windows-bof-loader"` 实施本清单。
- 实施完成、tasks 全部勾选并完成手工 E2E 后，按项目流程归档变更。
