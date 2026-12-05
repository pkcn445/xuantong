# Design

## 取舍与约束

### 1. 契约对齐：entry 签名与 BOF 同构，而非 CS post-ex 的 go(server, param, arg)

CS 生态里有两个「整 PE」家族：post-ex job DLL（`go(SERVER*, char*, PISTR)`，深度绑定 CS 内部结构）与 4.9+ 的 BOF PE（`go(char* args, int len)`，bof_pack 参数）。我们取**后者**：入口签名、参数打包、`BeaconData*` 解析与 COFF BOF 完全同构——master 侧 `buildPluginContent` 的 manifest/Pack 分支零新增实现（`case pe` 与 `case bof` 走同一代码），作者心智也零切换。post-ex 形态明确不做（Non-Goal）。

### 2. Beacon API 注入：导出表覆盖，不做「影子导入 DLL」

三种候选：
- **A（采纳）导出表覆盖**：PE 按 beacon_compatibility 惯例**导出** `Beacon*` 占位，加载器把导出地址改写为自己的实现。CS 生态既有产物与构建模板不改源码直接加载；实现是导出目录里改一个 RVA，成本极低。
- **B（否决）伪造导入 DLL**：构造一个名为 `beacon_compatibility.dll` 的内存 PE 供其导入表解析——要手工合成合法 PE 头与导出表，复杂度高且形态不标准。
- **C（否决）仅文档要求动态 GetProcAddress**：作者负担最大，兼容性为零。

A 的落地形态（实机验证后修正）：覆盖的不是导出地址表项，而是**占位函数体本身**——在节属性收紧前向函数首写入 `mov rax, imm64; jmp rax`（12 字节）蹦床。原因：PE 内部代码直接 call 占位本体，只改地址表拦不住内部调用。实机验证发现的关键约束：**占位桩与调用方同文件时，GCC 会按「本地空实现不破坏易失寄存器」做指令调度（把后续调用的参数装载提前到桩调用前），蹦床替换后参数寄存器即被真实现破坏**——因此作者侧规范要求占位桩放独立翻译单元（跨 TU 调用按完整 ABI 编译），文档已写明；影子导入路径（B）天然无此问题。同时**常规导入表照常解析**：不导出 Beacon 名字的纯系统 API PE 也能跑。

### 3. 解析与加载的分层（沿用 BOF 的纯/Win 分层）

- `sdk/bof/pe.go`（shared，三处逐字节同步）：DOS/NT 头、节表、数据目录（导入/重定位/导出）、导入表与导出表的**结构解析**与边界校验，全部纯 Go、Linux 单测覆盖（构造合法/畸形 PE 字节流的表驱动测试）。上限：映像 ≤32 MiB、节 ≤96、导入描述符 ≤64 个、导出名 ≤4096——与 COFF 侧限制同量级，防恶意/损坏映像拖垮后门。
- `core/bof/peloader_windows.go`（两树逐字节）：映射（`VirtualAlloc` RWX 一次保留、按节拷贝后 `VirtualProtect` 按 Characteristics 收紧为最小权限）、基址重定位（AMD64 全部基址重定位类型）、IAT 解析（复用 `resolveDLL`/`SplitQualified`——含 DLL$）、导出表覆盖、入口调用。**执行治理不新写**：直接进 `loader_windows.go` 现有的会话/超时/终止/输出管线（入口地址来自 PE 而非 COFF 符号表，其余一致）。
- 入口线程、TLS、冒充、输出回调全部复用现状——`beginSession` 之后的行为对 PE/COFF 无差别。

### 4. 头校验发生在三处，口径同一份

- 文件节点加工：`pluginsdk.ValidatePayload` 新增 `KindPE` 分支（调 `sdk/bof` 的 PE 头校验——导出表含 entry 的检查需要 `entry`，签名 `validatePE(data, entry)`）；
- master 下发：`checkPluginHost` 只做平台/caps 门控，载荷真身仍由节点加工时校验（与 BOF 同口径）；
- 后门执行前：`peloader` 再校验一次（信任边界：后门不信任任务内容）。
- 导出表「含 entry」的校验需要 entry 名——`ValidatePayload` 已有 `cfg`，取 `cfg.Entry`（PE 归一化时同样补缺省 `go`）。

### 5. filetype=pe 的查找顺序与宽松口径

`binary`（声明即权威）→ `main.dll` → `main.exe`（需 MZ 头）。`main.exe` 加 MZ 前置检查的原因与 BOF 侧的 COFF 检查对称：避免把落盘 exe 插件误当 PE 插件。**平台宽松口径不变**：未知 filetype 仍按普通插件受理——`pe` 成为已知类型只是多了一类强校验，不影响存量包。

### 6. 前端与 MCP 最小改动

- `BofLoadDialog` 按 `manifest.args` 渲染表单——pe 的 manifest 与 BOF 同构，前端只需放开 filetype 过滤/徽标，不新增表单逻辑；主机详情「加载插件」入口的平台分派文案补 pe。
- MCP `plugin.load` 工具描述如有 filetype 枚举则补 `pe`；能力清单（fileworker `plugin.load`）无变化。

## Non-Goals

- post-ex job DLL 形态（`go(server, param, arg)`，CS 内部结构绑定）。
- TLS 回调执行、CFG、SEH 表注册、.NET 映像——v1 明确不支持，文档写明；映像带 TLS 目录时**跳过**其回调（不执行也不拒绝）。
- ARM64/i386 PE；PE 的依赖 DLL 缺失时自动下载或推送。
- PE 卸载/复用（映像内存与 BOF 镜像一样不回收）。
- 被 PE 内部自建线程的追踪治理（与 BOF 同模型：会话过期后输出丢弃）。

## 风险与对策

- **PE 是比 COFF 大得多的攻击面**（合法 PE 头 + 任意节内容）→ 三处校验 + 结构上限 + 节属性收紧；与 BOF 同一定位（操作员自有代码、无沙箱），文档如实声明。
- **导出表覆盖改写的是可写副本**——映射内存里导出目录所在的节必须可写才能覆盖；`.edata`/`.rdata` 通常只读 → 覆盖发生在 `VirtualProtect` 收紧**之前**（映射后先覆盖再收紧），顺序在实现里固定并测试。
- **mingw 产 DLL 的入口冲突**：`DllMain` 不被调用（我们不是 `LoadLibrary`）；文档写明 PE 侧初始化逻辑放 `go` 入口，不依赖 DLL_PROCESS_ATTACH。
- **win7 实测**：go1.20 工具链链路已就绪（变更 1 验收环境），PE 样例用 mingw 现编（DLL 与 EXE 两形态、含 beacon_compatibility 风格导出）。
