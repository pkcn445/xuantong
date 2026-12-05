# Design

## Context

见 `proposal.md` — Why。此处只记录影响技术选择的现状约束：

- 插件链路的**格式事实来源目前分散在三处主仓私有位置**：`pkg/bofmeta`（BOF 清单与 `bof_pack` 打包）、`internal/fileworker/rpcserver/plugin.go` 内的私有 `pluginConfig` 与私有 `validateELF`（ELF 侧的配置结构与校验）、`pkg/bof`（COFF 解析）、`pkg/pluginarch`（架构别名归一化）。
- 后门模板树 `internal/httpworker/builder/beacons/http/{Windows,ShellCode/Windows}/core/bof/*.go` 是 `pkg/bof` 的**逐字节副本**，由 `internal/httpworker/builder/bof_sync_test.go` 守护。模板树是独立 Go module（自带 vendor），**无法导入 SDK 模块**——副本必须继续以文件形式存在。
- `pkg/bof` 是纯逻辑包（仅标准库，无平台相关依赖），因此可平移进 SDK 而不影响后门模板的编译。
- 文件节点解包走 `sdk/util.Unzip`：`topLevelPrefix` 只看**首个条目**，据此剥离唯一顶层目录；条目分隔符会被归一化为 `/`。
- 主仓以 `replace xuantong/sdk => ./sdk` 引用 SDK 模块，`vendor/` 是 git 跟踪的；主仓新增 SDK 包的导入需要同步 vendor。
- SDK 模块自带 `vendor/`，要求**只含 `sdk/` 目录即可离线构建**。

## Goals / Non-Goals

**Goals:**

- 插件开发面（配置模型、清单、参数打包、载荷校验、打包）成为 SDK 模块内的一个公开包，仓外可直接导入。
- 平台侧（文件节点、master）对同一份格式只保留**一份实现**，格式变更时只改一处。
- 保持现有协议面与平台接受口径**逐字不变**：插件包格式、0xA8 五段内容、后门模板行为、文件节点加工口径、master 下发口径。
- 插件作者能在**离线**环境产出「已知能被平台受理」的插件包。

**Non-Goals:**

- 不改后门模板树的行为、不改 `0xA8` 任务格式、不改路由下标、token 位置与桶权限。
- 不收紧平台侧接受口径：未知 `filetype` 仍按普通插件受理、`pluginname` 仍可不填、存量插件包不受影响。
- 不给 ELF 侧引入带类型的参数清单——ELF 插件的参数字符串语义保持不变。
- 不做插件签名、插件沙箱、插件市场或分发渠道。
- 不把 SDK 变成「插件运行时」：SDK 不执行插件、不代替后门加载，只提供开发与校验工具。

## Decisions

### 决策 1：插件 SDK 落在 `sdk/pluginsdk`，包名 `pluginsdk`

沿用既有 `sdk/workersdk` 的命名与分层先例（SDK 模块内既有的底座包用 `xxxsdk` 命名，节点包用节点类型命名）。插件不是节点类型，因此不与五个节点包并列。

- 备选：放 `sdk/plugin`。否决——与 `workersdk` 的既有命名规则不一致，且 `plugin` 在本仓语境里已被「后门产物」（trojan 桶）占用，语义会撞车。

### 决策 2：`pkg/bof` 平移为 `sdk/bof`，全仓只留一份 COFF 实现

`pkg/bof` 是纯逻辑包（仅标准库），平移进 SDK 后：主仓的文件节点改引用 `xuantong/sdk/bof`；SDK 的插件开发包用同一实现做 BOF 载荷校验；后门模板树的两份副本内容不变，一致性测试的比对根从 `pkg/bof` 改为 `sdk/bof`。

- 备选 A：留在主仓，SDK 另写一份精简的 COFF 头校验。否决——两份 COFF 校验逻辑会漂移，且主仓那份在文件节点改用 SDK 后会变成死代码。
- 备选 B：只把头校验搬进 SDK，加载器留在主仓。否决——`CheckHeader` 与加载器的解析路径共用同一批常量与结构定义，拆开同样产生两份真相。

代价：SDK 分发包体积变大（多一份 COFF 加载器，约 3 千行）。接受——SDK 本就是「开发套件」，让插件作者能在本地解析自己的 `.o` 是本次的目的之一。

### 决策 3：统一的 `Config` 模型 + 两级校验（平台宽松 / 作者严格）

一个 `Config` 结构覆盖 `bof` 与 `elf`，按 `filetype` 分派到 `Kind()`（`KindBOF` / `KindELF` / `KindGeneric`）。校验分两级：

- `ParseConfig`（**平台侧**，宽松）：解析 + 归一化（`filetype` 大小写、BOF 缺省 `entry=go`、架构别名归一）。不因未知 `filetype` 或空 `pluginname` 拒绝——与今天的文件节点加工口径逐字一致。
- `Config.Validate()`（**作者侧**，严格）：在宽松解析之上补齐「`pluginname` 非空、`filetype` ∈ {bof, elf, exe}、BOF 的 `arch=x64` 与 `executor=bof`、ELF 的 `executor` ∈ {空, sh, bash}、声明架构必须是已知别名」。

两级并存是刻意的：平台侧收紧会拒掉存量插件包（不可接受），作者侧收紧才能让作者在出包前拿到确定结论（本次要解决的问题）。

- 备选：只有一级严格校验，平台侧也用。否决——会改变既有接受口径，属于本提案明确排除的破坏性变更。

### 决策 4：打包只产出 `config.json` + 载荷，zip 形态与解包约定对齐

`Build(srcDir, out)` 读 `srcDir/config.json` → 严格校验 → 定位载荷 → 校验载荷 → 写 zip。zip 形态为**一个顶层目录条目 + 两个文件条目**（顶层目录名取 `srcDir` 的基名，非法字符替换为 `_`），条目名一律用 `/`。

只放两个文件的原因：后门只从数据面拉取**一个**插件对象，额外文件没有任何被取到的通路，带进去只是噪音。

- 备选：把 `srcDir` 下所有文件都打进包。否决——同上，且会让作者误以为额外资源会被下发。

### 决策 5：载荷定位与校验下沉到 SDK，文件节点只留编排

`FindPayload(dir, cfg)` 复刻今天的查找顺序：BOF 为 `binary`（若声明）→ `main.o` → `main.obj` → `main` → `main.exe`（仅当文件头是合法 COFF）；非 BOF 为 `main` → `main.exe`。`ValidatePayload(cfg, data)` 按 `Kind()` 分派：BOF 走 COFF 头校验，ELF 走 ELF 头校验（magic、`e_type` ∈ {ET_EXEC, ET_DYN}、声明架构与 `e_machine` 一致）。

文件节点 `ProcessPlugin` 保留解包、存对象、登记元数据、清理 temp 的编排，只把「解析配置 → 定位载荷 → 校验载荷」换成 SDK 调用，删掉私有 `pluginConfig` 与私有 `validateELF`。

### 决策 6：Beacon API 头文件 + 源码级一致性校验

`sdk/pluginsdk/include/xuantong_beacon.h` 声明 `datap` 结构、受支持的 `Beacon*` 函数与四个输出回调常量（与 `pkg/bof/output.go` 的 `CallbackOutput`/`CallbackError`/`CallbackOutputOEM`/`CallbackOutputUTF8` 同值）。

头文件与加载器的实际 API 集合无法在编译期直接互查（模板树是独立 module，且 `api_windows.go` 带 `//go:build windows`），因此用**源码级校验**：主仓测试解析头文件里声明的函数名，与两棵 Windows 模板树 `api_windows.go` 的 `beaconAPI` map 键集合比对——头文件声明的必须都在 map 里，map 里的 `Beacon*` 键必须都在头文件里（`__security_check_cookie` 这类非 `Beacon*` 键不在比对范围）。这与项目已有的模板副本一致性测试是同一种手法。

- 备选：在 SDK 里维护一份 API 名单，由模板树从 SDK 生成。否决——模板树不能导入 SDK，仍要复制，反而多一处要同步的名单。

### 决策 7：构建 CLI 名为 `pluginbuild`，参数预览作为子命令

`sdk/cmd/pluginbuild`：`pluginbuild build -src <目录> -out <包.zip>`（默认动作，校验 + 出包）与 `pluginbuild packargs -src <目录> -args '<JSON>'`（按清单打包并以十六进制输出，供 C 作者核对 `BeaconDataParse` 的字节布局）。

### 决策 8：文档按「平台侧 / 开发侧」二分

- `docs/plugin.md`（主仓）：平台侧语义——包结构与加工登记、0xA8 加载链路、两种文件类型的执行语义、能力与限制、降级矩阵、兼容说明。
- `sdk/spec/plugin-development.md`（SDK）：开发侧——`config.json` 字段表、参数类型与 `bof_pack` 布局、编译建议、载荷校验规则、打包流程、Beacon API 支持矩阵与限制、示例与构建命令。

主仓原有的 `docs/bof-plugin.md` 与 `docs/linux-plugin.md` 合并为前者；两者的开发侧内容迁入后者。合并的理由是：两份文档的开发侧内容与 SDK 的实现是同一份事实，分开写必然漂移。

### 决策 9：示例迁入 SDK

主仓根目录的 `examples/bof/msgbox` 迁为 `sdk/examples/plugin-bof/msgbox`，并新增 `sdk/examples/plugin-elf/`。插件示例是开发材料而非平台材料，放在 SDK 里才能随 SDK 一起分发。

## Risks / Trade-offs

- **[主仓 import 路径变化导致 vendor 不同步]** → 主仓新增 `xuantong/sdk/{bof,pluginsdk}` 导入后必须跑 `go mod vendor`，并在任务里加「`vendor/xuantong/sdk/{bof,pluginsdk}` 已存在且 `go build ./...` 通过」这一验证项；SDK 侧只依赖标准库，`sdk/vendor/modules.txt` 无需变动。
- **[模板树副本与 `sdk/bof` 漂移]** → 沿用既有 `bof_sync_test.go`，把比对根改为 `sdk/bof`；该测试是本次的验收项之一。
- **[SDK 分发包体积增大]** → COFF 加载器约 3 千行纯 Go，体积影响可忽略；换来插件作者可离线解析自己的 `.o`。
- **[平台宽松口径与作者严格口径并存，可能被误读为平台会拒绝]** → 在 `sdk/spec/plugin-development.md` 与 `docs/plugin.md` 都写明「严格校验只发生在出包前；平台侧接受口径保持宽松」，并让 `pluginbuild` 的失败信息明确指向「作者侧校验」。
- **[仓外若已引用 `xuantong/pkg/bofmeta` / `xuantong/pkg/pluginarch`，删除后编译失败]** → 这两个包从未进入 SDK 分发包（不在 `sdk/` 目录内），仓外无法通过 `replace` 引用；删除前在提案与任务里点名，交付说明里写清替代路径（`xuantong/sdk/pluginsdk`）。
- **[`docs/plugin.md` 合并后旧链接失效]** → 全仓检索并同步 `CLAUDE.md`、`README.md`、`docs/{architecture,deployment,mcp-tools,rpc-spec}.md`、`sdk/docs/rpc-spec.md` 与 `sdk/util/unzip.go` 注释里的引用。
- **[`Config` 同时承载宽松与严格两种语义，易被误用]** → 用两个不同名字的方法（`ParseConfig` / `Validate`）而非一个带布尔开关的方法，调用点一眼可辨。

## Migration Plan

- **无数据迁移、无配置迁移、无协议变更**：插件包格式、0xA8 五段内容、后门行为、文件节点与 master 的接受口径逐字不变。
- **升级顺序**：SDK 与主仓**同批升级**（主仓依赖 SDK 里的新包）。SDK 单独升级不影响运行中的主仓；主仓单独升级会因 vendor 缺包而编译失败，因此按同批处理。
- **存量插件包**：不受影响——格式未变，宽松接受口径未变。
- **回滚**：纯代码回滚，无残留状态；`pkg/bof`、`pkg/bofmeta`、`pkg/pluginarch` 的删除随代码回滚一并恢复。

## Open Questions

无。规格的验收口径与实施拆分都已定，不再留待后答的问题。
