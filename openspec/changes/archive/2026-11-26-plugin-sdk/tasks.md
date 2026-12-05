# Tasks

## 1. SDK 底座：COFF 实现平移进 SDK

- [x] 1.1 把 `pkg/bof` 平移为 `sdk/bof`（`git mv`，含 `_test.go` 与 `testdata/`），文件内容与 `package bof` 声明保持不变
  验证：平移前后文件逐字节一致（`git diff --cached --stat` 显示纯重命名）；`cd sdk && go build ./bof/ && go test ./bof/` 通过
- [x] 1.2 把 `internal/httpworker/builder/bof_sync_test.go` 的比对根从 `pkg/bof` 改为 `sdk/bof`
  验证：`go test ./internal/httpworker/builder/ -run TestBOFLoaderTemplatesStayInSync` 通过；模板树副本内容未被改动（`git diff --stat internal/httpworker/builder/beacons` 为空）
- [x] 1.3 `internal/fileworker/rpcserver/plugin.go` 的 COFF 导入改为 `xuantong/sdk/bof`
  验证：`grep -n 'xuantong/pkg/bof"' internal/fileworker/rpcserver/plugin.go` 无命中
- [x] 1.4 主仓执行 `go mod vendor`，补入 `vendor/xuantong/sdk/bof`
  验证：`ls vendor/xuantong/sdk/bof` 存在且 `go build ./...` 通过

## 2. 插件 SDK 核心：统一配置模型、清单、参数打包与载荷校验

- [x] 2.1 新建 `sdk/pluginsdk/config.go`：`Config` 结构、`Kind()`（`KindBOF`/`KindELF`/`KindGeneric`）、`ParseConfig`（宽松解析 + 归一化）、`Marshal`
  验证：`sdk/pluginsdk/config_test.go` 覆盖「未知 `filetype` 不被拒」「空 `pluginname` 不被拒」「`filetype` 大小写归一」「BOF 缺省 `entry=go`」，`cd sdk && go test ./pluginsdk/` 通过
- [x] 2.2 新建 `sdk/pluginsdk/manifest.go`：从 `pkg/bofmeta/manifest.go` 平移 `Arg`/`Manifest`/`Parse`/`Normalize`/`Marshal`，连同 `pkg/bofmeta/manifest_test.go` 一起迁入
  验证：`cd sdk && go test ./pluginsdk/ -run Manifest` 通过，迁移前后的断言用例一一对应
- [x] 2.3 新建 `sdk/pluginsdk/pack.go`：从 `pkg/bofmeta/pack.go` 平移 `Pack` 与参数编码实现，连同 `pkg/bofmeta/pack_test.go` 一起迁入
  验证：`cd sdk && go test ./pluginsdk/ -run Pack` 通过；`i/s/z/Z/b` 五种类型的字节布局断言保持原样
- [x] 2.4 新建 `sdk/pluginsdk/arch.go`：从 `pkg/pluginarch` 平移架构别名归一化，连同其单测一起迁入
  验证：`cd sdk && go test ./pluginsdk/ -run Arch` 通过；`x64`/`x86_64`/`amd64` 与 `aarch64`/`arm64` 的归一结果不变
- [x] 2.5 新建 `sdk/pluginsdk/validate.go`：`Config.Validate()` 作者侧严格校验（`pluginname` 必填、`filetype` ∈ {bof, elf, exe}、BOF 的 `arch=x64` 与 `executor=bof`、ELF 的 `executor` ∈ {空, sh, bash}、声明架构必须是已知别名）
  验证：单测覆盖每条拒绝理由，`cd sdk && go test ./pluginsdk/ -run Validate` 通过
- [x] 2.6 新建 `sdk/pluginsdk/payload.go`：`FindPayload`（BOF：`binary` → `main.o` → `main.obj` → `main` → `main.exe`（仅当文件头为合法 COFF）；非 BOF：`main` → `main.exe`）与 `ValidatePayload`（BOF 走 COFF 头校验，ELF 走 magic、`e_type` ∈ {ET_EXEC, ET_DYN}、声明架构与 `e_machine` 一致）
  验证：单测覆盖 COFF/ELF 正常通过、ELF 架构不符被拒、非 ELF 被拒、`binary` 指定时的查找优先级，`cd sdk && go test ./pluginsdk/ -run Payload` 通过
- [x] 2.7 新建 `sdk/pluginsdk/package.go`：`Build(srcDir, out)` 与 `BuildResult`（严格校验后出包），zip 形态为「一个顶层目录条目 + `config.json` + 载荷」两个文件条目，条目名一律用 `/`
  验证：单测覆盖正常出包、缺载荷拒绝、非法 `config.json` 拒绝；产出的 zip 首个条目是顶层目录，且解包后 `config.json` 与载荷落在同一层
- [x] 2.8 新建 `sdk/pluginsdk/roundtrip_test.go`：`Build` → `util.Unzip` → `FindPayload` → `ValidatePayload` 的往返测试，确认 SDK 产出的包能被平台解包约定正确还原
  验证：`cd sdk && go test ./pluginsdk/ -run RoundTrip` 通过

## 3. 插件 SDK 的构建 CLI、Beacon API 头文件与示例

- [x] 3.1 新建 `sdk/pluginsdk/include/xuantong_beacon.h`：`datap` 结构、受支持的 `Beacon*` 函数声明、四个输出回调常量（取值与 `sdk/bof` 的 `CallbackOutput`/`CallbackError`/`CallbackOutputOEM`/`CallbackOutputUTF8` 一致）
  验证：头文件中每个函数名都能在 `sdk/bof` 或加载器的 API 集合里找到对应；`grep -c "__declspec(dllimport)" sdk/pluginsdk/include/xuantong_beacon.h` 大于 0
- [x] 3.2 新建 `sdk/pluginsdk/api.go`：导出受支持的 Beacon API 名单与回调常量，供头文件与一致性测试共同引用
  验证：`cd sdk && go test ./pluginsdk/` 通过
- [x] 3.3 新建 `internal/httpworker/builder/beacon_api_header_test.go`：比对头文件声明的函数名与两棵 Windows 模板树 `core/bof/api_windows.go` 的 `beaconAPI` map 键集合（头文件声明的必须都在 map 里；map 里的 `Beacon*` 键必须都在头文件里）
  验证：`go test ./internal/httpworker/builder/ -run TestBeaconAPIHeaderMatchesLoader` 通过；人为在头文件里加一个不存在的 API 后该测试必须失败
- [x] 3.4 新建 `sdk/cmd/pluginbuild`：`build`（默认动作，校验并出包）与 `packargs`（按清单打包并以十六进制输出，供 C 作者核对 `BeaconDataParse` 的字节布局）
  验证：`cd sdk && go run ./cmd/pluginbuild build -src ./examples/plugin-bof/msgbox -out /tmp/xt-plugin-test.zip` 产出可被 `util.Unzip` 正确剥离顶层目录的包；`go run ./cmd/pluginbuild packargs -src ./examples/plugin-bof/msgbox -args '{"text":"hi"}'` 的输出与 `pluginsdk.Pack` 一致
- [x] 3.5 把主仓根目录的 `examples/bof/msgbox` 迁为 `sdk/examples/plugin-bof/msgbox`，并新增 `sdk/examples/plugin-elf/`（含 `config.json` 与编译建议）
  验证：两个示例目录存在且各自 README 指向 `sdk/spec/plugin-development.md` 与 `pluginbuild`；BOF 示例的编译参数与规范一致
- [x] 3.6 `sdk/Makefile` 增加插件开发包的构建入口
  验证：`cd sdk && make pluginbuild` 可执行并产出可运行文件

## 4. 主仓接入 SDK 的共享实现

- [x] 4.1 文件节点 `ProcessPlugin` 改用 `pluginsdk.ParseConfig` + `pluginsdk.FindPayload` + `pluginsdk.ValidatePayload`，删除私有的 `pluginConfig` 与 `validateELF`
  验证：`grep -n "type pluginConfig\|func validateELF" internal/fileworker/rpcserver/plugin.go` 无命中；`internal/fileworker/rpcserver/plugin_test.go`、`plugin_elf_test.go`、`plugin_arch_test.go` 随迁改写后 `go test ./internal/fileworker/...` 通过
- [x] 4.2 master 的 `internal/master/api/plugin.go` 改用 `pluginsdk.ParseManifest` / `pluginsdk.Pack` / `pluginsdk.NormalizeArch`
  验证：`go test ./internal/master/api/ -run Plugin` 通过；`grep -rn "xuantong/pkg/bofmeta\|xuantong/pkg/pluginarch" --include=*.go .`（排除 vendor）无命中
- [x] 4.3 删除主仓的 `pkg/bofmeta/` 与 `pkg/pluginarch/` 目录
  验证：`ls pkg/` 中不再有这两个目录；`go build ./...` 通过
- [x] 4.4 主仓执行 `go mod vendor`，补入 `vendor/xuantong/sdk/pluginsdk`
  验证：`ls vendor/xuantong/sdk/pluginsdk` 存在；`go build ./...` 与 `go vet ./...` 通过
- [x] 4.5 修正引用了已迁移测试数据的路径（如 `pkg/bof/testdata/sample_bof.o` → `sdk/bof/testdata/sample_bof.o`）
  验证：`go test ./...` 全量通过，无 skip 或失败用例

## 5. 文档合并与 SDK 规范同步

- [x] 5.1 新增 `sdk/spec/plugin-development.md`：插件开发标准——包结构、`config.json` 字段表、参数类型与 `bof_pack` 字节布局、编译建议、载荷校验规则、打包流程、Beacon API 支持矩阵与限制、示例与构建命令
  验证：`grep -n "config.json\|bof_pack\|xuantong_beacon.h\|pluginbuild" sdk/spec/plugin-development.md` 全部命中
- [x] 5.2 `sdk/spec/README.md` 的阅读顺序表加入「插件开发标准」
  验证：`grep -n "plugin-development.md" sdk/spec/README.md` 命中
- [x] 5.3 `sdk/README.md` 增补插件开发包章节（导入路径、示例、构建命令、边界声明）
  验证：`grep -n "pluginsdk\|pluginbuild" sdk/README.md` 命中
- [x] 5.4 `sdk/CHANGELOG.md` 记录本次新增：插件开发包、Beacon API 头文件、插件构建 CLI、COFF 实现平移进 SDK；并声明 RPC 方法集与 `rpc-manifest.json` 未变化
  验证：`grep -n "插件开发" sdk/CHANGELOG.md` 命中
- [x] 5.5 把 `docs/bof-plugin.md` 与 `docs/linux-plugin.md` 合并为 `docs/plugin.md`（只留平台侧语义：加工登记、0xA8 加载链路、两种文件类型的执行语义、能力与限制、降级矩阵），删除两份旧文档
  验证：`ls docs/` 中不再有 `bof-plugin.md` 与 `linux-plugin.md`；`grep -n "0xA8\|降级\|插件包" docs/plugin.md` 命中
- [x] 5.6 同步全仓对旧插件文档的引用（`CLAUDE.md`、`README.md`、`docs/architecture.md`、`docs/deployment.md`、`docs/mcp-tools.md`、`docs/rpc-spec.md`、`sdk/docs/rpc-spec.md`、`sdk/util/unzip.go` 注释）
  验证：`grep -rn "bof-plugin.md\|linux-plugin.md" --include=*.md --include=*.go .`（排除 `openspec/changes/archive`、vendor、node_modules）无命中
- [x] 5.7 `CLAUDE.md` 的目录约定与插件相关段落同步新结构（`sdk/pluginsdk`、`sdk/bof`、插件 SDK 的职责边界）
  验证：`grep -n "pluginsdk" CLAUDE.md` 命中

## 6. 集成验收

- [x] 6.1 平台侧接受口径保持宽松：未知 `filetype` 的插件包仍能被文件节点加工受理，空 `pluginname` 仍不被拒
  验证：`sdk/pluginsdk` 与 `internal/fileworker/rpcserver` 的单测各覆盖一条该口径的断言，且 `go test ./...` 通过
- [x] 6.2 SDK 与主仓的质量门禁通过
  验证：`cd sdk && make check` 通过；主仓 `go build ./... && go vet ./... && go test ./...` 通过
- [x] 6.3 OpenSpec 收尾校验
  验证：`openspec validate --all` 通过，`openspec validate --strict plugin-sdk` 的新增要求无超长描述告警

## Workflow follow-up

- 评审通过后按 `/opsx:apply plugin-sdk` 实施，完成后逐项勾选 tasks。
- 实施完成、tasks 全部勾选后用 `openspec archive plugin-sdk -y` 归档，把 delta 合并回 `openspec/specs/`。
- 归档后核对基线：`grep -n "插件开发标准" openspec/specs/worker-sdk/spec.md` 与 `grep -n "SDK 的共享实现" openspec/specs/plugin-load/spec.md` 命中。
