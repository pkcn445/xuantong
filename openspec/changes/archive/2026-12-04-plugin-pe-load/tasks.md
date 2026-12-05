# Tasks

- [x] 1. `sdk/bof/pe.go`（shared）：纯 Go 的 PE 结构解析——DOS/NT 头（MZ、PE32+、`Machine=0x8664`）、节表、导入/重定位/导出数据目录、导入描述符与导出表项的边界校验；上限：映像 32 MiB、节 96、导入描述符 64、导出名 4096；提供 `CheckPEHeader(data, entry)`（校验导出表含 entry）与结构访问器。验证：`cd sdk && go test ./bof/ -run TestPE -v`
- [x] 2. `sdk/bof/pe_test.go`：表驱动用例——合法 DLL/EXE 映像解析、i386/PE32+缺失/超限/入口缺失拒绝、导入表与导出表边界（越界/截断）拒绝。验证：`cd sdk && go test ./bof/ -count=1`
- [x] 3. 同步 `pe.go` 到两棵 Windows 树并加入 `bof_sync_test.go` shared 清单。验证：`go test ./internal/httpworker/builder/ -run TestBOFLoader`
- [x] 4. 两棵树 `core/bof/peloader_windows.go`：分配映像 → 按节拷贝 → **先**导出表覆盖（`Beacon*`/`toWideChar` 改指向加载器实现）**再** `VirtualProtect` 收紧节属性 → IAT 解析（复用 `resolveDLL`/`SplitQualified`）→ 基址重定位（AMD64 全部类型）→ 返回入口地址；错误信息带阶段前缀（「PE 加载失败：映射/导入/重定位/入口：…」）。验证：两文件 `diff` 为空；Windows 实机用例 P1-P4 覆盖
- [x] 5. 两棵树 `core/plugin.go`：`filetype == "pe"` 分支（下载对象 → `peloader` 执行 → 复用 BOF 会话管线），保留 `filetype == "bof"` 分支原样（同步测试断言）；`core/send.go` caps 追加 `bof_pe_v1`。验证：`go test ./internal/httpworker/builder/ -run TestBOFLoader` + `GOOS=windows go build ./core/...`（两树）
- [x] 6. `sdk/pluginsdk`：`FileTypePE`/`KindPE`（config.go 归一化：entry 补 `go`、executor 规范 `pe`）；`payload.go` 的 `ValidatePayload` 加 `KindPE` 分支（`bof.CheckPEHeader(data, cfg.Entry)` + 32 MiB 提示）、`FindPayload` 加 pe 查找顺序（`binary` → `main.dll` → `main.exe` 需 MZ）；`validate.go` 严格校验（pe：executor=pe、arch=x64、manifest 合法）；补 config/payload/validate 测试。验证：`cd sdk && go test ./pluginsdk/`
- [x] 7. `sdk/cmd/bofcheck`：检测 MZ 头切换 PE 模式——校验 PE 头与导出入口、列导入 DLL 与限定名、提示 beacon_compatibility 导出占位会被覆盖；`main_test.go` 补 PE 用例。验证：`cd sdk && go test ./cmd/bofcheck/`
- [x] 8. master：`internal/master/api/dataplane.go` 加 `capBofPeV1`；`plugin.go` 的 `checkPluginHost` 加 `case "pe"`（Windows+amd64+caps）、`buildPluginContent` 加 `case pe`（与 bof 同走 manifest/Pack）；补 `plugin_test.go` 用例（旧后门拒绝、pe 参数走 manifest）。验证：`go test ./internal/master/api/ -run Plugin -count=1`
- [x] 9. fileworker：确认加工路径经 `pluginsdk.ValidatePayload`/`FindPayload` 自动获得 pe 分支（读 `internal/fileworker/rpcserver/plugin.go` 两处调用），如 manifest 登记对 pe 有分支则补齐。验证：`go build ./...` + 相关单测
- [x] 10. 前端：`BofLoadDialog.vue` 与主机详情「加载插件」入口放开 `pe`（manifest 表单复用 BOF 逻辑、平台分派文案）；`file/index.vue` 插件列表 filetype 徽标加 `pe`。验证：`cd web-client && npm run lint && npm run test`（表单分支改动则加 `npm run test:e2e`）
- [x] 11. 文档与契约：`docs/plugin.md`（形态表/执行语义/降级矩阵加 pe）、`docs/rpc-spec.md` §0xA8 filetype 取值 + `sdk/docs/rpc-spec.md` 副本、`sdk/spec/plugin-development.md`（§1 形态表、§5 载荷校验、§7 编译建议——pe 用 mingw/MSVC + beacon_compatibility、DllMain 不被调用、§10 bofcheck）、`sdk/CHANGELOG.md`、MCP 工具描述检查（`docs/mcp-tools.md` 的 plugin.load 行）、`CLAUDE.md`（0xA8 行、插件加载段、caps 列表）。验证：grep filetype 取值处无遗漏
- [x] 12. 质量门禁：`cd sdk && make check` + `workercheck`；主仓 `go build ./...` 与 `go test ./...`。验证：全部退出码 0
- [x] 13. Windows 实机验证（环境沿用变更 1：kali 平台 + win7 dev-PC；需先重新生成并部署带 `bof_pe_v1` 的后门）：
  - P1 mingw 编译导出 `go` 的 **DLL** 样例（含 beacon_compatibility 风格 `BeaconPrintf`/`BeaconDataParse` 导出占位、参数 `i/Z` 消费）→ pluginbuild 打包 → 平台下发 → 参数正确解析、输出回传
  - P2 **EXE** 形态样例（不导出 Beacon 名字、纯系统 API + `%ls` 宽字符输出）→ 正常加载运行，导出表覆盖不触发
  - P3 坏样例：入口导出缺失的 PE → master/节点侧拒绝；`caps` 不含 `bof_pe_v1` 的旧后门（用变更 1 时期生成的旧后门二进制）→ master 拒绝并提示重新编译部署
  - P4 治理：PE 死循环样例 300 秒强制终止、线程回收、后续 BOF/PE 可执行；PE 与 BOF 会话互斥（执行中下发另一个 →「另一个 BOF 正在执行」）
  - 验证：控制台任务结果逐条核对、win7 `wmic` 线程数观测、执行日志留痕

## 实机部署步骤（供第 13 项执行者参考）

1. kali 重新构建部署：开发机 `go build` master/http_bind_worker（含 pe 加载器）→ 替换 `/opt/xuantong` 对应二进制 → `systemctl restart`；监听器模板树已是最新（rsync `internal/httpworker/builder/beacons/http/`）
2. 控制台重新生成 Windows trojan（此时 caps 含 `bof_pe_v1`）→ 经 kali HTTP + win7 certutil 投放（变更 1 的传文件路径）→ 旧后门进程先 `taskkill` 再启动新的
3. PE 样例编译：`x86_64-w64-mingw32-gcc -shared -o main.dll main.c -Wl,--out-implib` （或 `-o main.exe` 链接 EXE）；打包 `cd sdk && go run ./cmd/pluginbuild build -src <dir> -out x.zip`；上传走变更 1 的 `/c2/filegrant` → `/api/v1/object` → `/c2/plugininfo` 链
