---
id: plugin
type: project
title: 插件（BOF / PE / ELF）
---

# 项目提示词：插件（BOF / bof-pe / ELF）

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目与形态（`bof` / `pe` / `elf` 三选一，不要三个一起做）。
- 插件运行在**后门进程内/目标机上**，由后门加载执行；本项目只产出**插件包**，不实现 0xA8 协议（那属于监听器/beacon）。
- 规范以 [`spec/plugin-development.md`](../../spec/plugin-development.md) 与 [`pluginsdk/`](../../pluginsdk/) 为准；字段形状以 [`proto/fileworker.proto`](../../proto/fileworker.proto) 与平台插件加载语义为准。
- 动手前向开发者复述：形态、入口、参数（BOF/PE）、目标平台、分类；确认后开始。

## 1. 目标与交付物

产出一个平台可受理的**插件包**：

- **BOF**：Windows x64 COFF 对象，后门进程内加载，`void go(char *args, int len)`；
- **bof-pe**：Windows x64 PE32+ 映像（DLL/EXE），后门进程内内存加载，导出入口 `go`，要求后门 `caps` 含 `bof_pe_v1`；
- **ELF**：Linux 可执行文件，后门以子进程执行（新后门可 `linux_memfd_v1` 内存执行）。

交付物：插件包 zip（单顶层目录 + `config.json` + 载荷）+ 源码/编译脚本 + README（形态、参数、兼容性、已知限制、验证记录）。

验收：`pluginbuild` 出包成功；BOF/PE 再跑 `bofcheck` 通过；实机加载一次并看到输出。

## 2. 开工前必读

1. [`spec/plugin-development.md`](../../spec/plugin-development.md) —— 包结构、`config.json`、分类、参数打包、载荷校验、编译建议、Beacon API、`bofcheck`。
2. [`pluginsdk/include/xuantong_beacon.h`](../../pluginsdk/include/xuantong_beacon.h) —— C 作者的 Beacon API 声明（不要手写 `__declspec(dllimport)`）。
3. [`pluginsdk/api.go`](../../pluginsdk/api.go) / [`pluginsdk/manifest.go`](../../pluginsdk/manifest.go) —— Beacon API 名单与 `bof_pack` 参数模型。
4. 示例：
   - BOF：[`examples/plugin-bof/msgbox`](../../examples/plugin-bof/msgbox)（参数打包）、[`examples/plugin-bof/hostinfo`](../../examples/plugin-bof/hostinfo)（主机信息 API、截图/键击回调）；
   - ELF：[`examples/plugin-elf/hostinfo`](../../examples/plugin-elf/hostinfo)；
   - PE：编译方式见规范 §7.3（当前无独立示例，按规范构建 `main.dll` 并导出 `go`）。
5. 加载链路（0xA8 五段、后门执行、插件治理 0xAB）见 [`spec/listener-plugin-loading.md`](../../spec/listener-plugin-loading.md) 与 [`spec/beacon-development.md`](../../spec/beacon-development.md) §3.3/§3.5。

## 3. 插件包结构

```
whoami.zip
└── whoami/                # 唯一顶层目录，且必须是 zip 的首个条目
    ├── config.json
    └── main.o             # BOF：也接受 main.obj / main / binary 指定的文件
                           # PE：main.dll / main.exe（需 MZ 头）或 binary
                           # ELF：main / main.exe
```

- zip 只允许一个顶层目录；条目分隔符可用 `/` 或 `\`（平台会归一化）。
- **顶层目录条目必须排在首位**，否则平台剥离顶层目录后读不到 `config.json`。
- 包内只放 `config.json` 与载荷两个文件：后门只从数据面拉取一个插件对象，额外文件没有取到的通路。

## 4. `config.json`（三种形态共用）

```json
{
  "pluginname": "whoami",
  "filetype": "bof",
  "category": "other",
  "executor": "bof",
  "version": "1.0",
  "author": "operator",
  "descript": "打印当前用户",
  "arch": "x64",
  "entry": "go",
  "binary": "main.o",
  "args": [
    {"name": "target", "type": "Z", "required": true, "desc": "目标", "max_len": 4096},
    {"name": "pid", "type": "i", "default": 0, "desc": "进程 PID"},
    {"name": "payload", "type": "b", "max_len": 262144, "desc": "十六进制载荷"}
  ]
}
```

必填与规则：

- `pluginname`：作者侧必填（`pluginbuild` 强制）。
- `filetype`：`bof` / `pe` / `elf`（历史 `exe` 平台仍受理，但不在开发标准内）。
- `category`：**作者侧必填**，六个规范 ID 之一：`privilege_escalation` / `lateral_movement` / `credential_access` / `persistence` / `proxy` / `other`（别名会被归一）。一个插件只属于一个主分类。
- `executor`：BOF 固定 `bof`；PE 固定 `pe`；ELF 为空（直接 exec）或 `sh`/`bash`。
- `arch`：`amd64`（别名 x64/x86_64）或 `arm64`（别名 aarch64）；声明后平台会校验载荷真实架构。
- `entry`：BOF/PE 入口符号，缺省 `go`，格式 `^[A-Za-z_][A-Za-z0-9_]{0,63}$`。
- `args`：BOF/PE 参数声明，最多 32 项，名字唯一，按数组顺序打包。

参数类型与 `bof_pack` 布局：

| 类型 | 含义 | 字节布局 |
|---|---|---|
| `i` | int32 | 4 字节小端 |
| `s` | int16 | 2 字节小端 |
| `z` | NUL 结尾字符串 | 字符串 + `\0` |
| `Z` | 长度前缀字符串 | 4 字节小端长度 + 字符串 |
| `b` | 二进制 | 4 字节小端长度 + 原始字节（输入十六进制） |

单项上限 1 MiB，总打包上限 1 MiB；`z`/`Z` 缺省 `max_len=4096`，`b` 缺省 262144。

## 5. 载荷校验与编译

### 5.1 平台校验（出包时同源执行）

- **BOF**：合法 x86-64 COFF（Machine=0x8664），非 i386/ARM64/BigObj/PE，≤16 MiB。
- **PE**：x64 PE32+（MZ、PE 签名、Machine=0x8664、Magic=0x20b），**导出表含 `entry`**，≤32 MiB，导入描述符 ≤64、导出名 ≤4096、节 ≤96。
- **ELF**：`e_type` 为 ET_EXEC/ET_DYN，拒绝可重定位对象与 core；声明架构时 `e_machine` 必须一致（amd64→62，arm64→183）；≤16 MiB。

### 5.2 编译命令

**BOF**：

```bash
x86_64-w64-mingw32-gcc -c -O2 \
  -fno-stack-protector \
  -fno-asynchronous-unwind-tables -fno-unwind-tables \
  -mno-stack-arg-probe \
  -I <sdk>/pluginsdk/include \
  main.c -o main.o
```

**PE（bof-pe）**：用正常工具链构建 DLL/EXE 并导出 `go`（`__declspec(dllexport)`）：

```bash
x86_64-w64-mingw32-gcc -shared -O2 -o main.dll main.c -Wl,--out-implib,main.lib
# 或 EXE：x86_64-w64-mingw32-gcc -O2 -o main.exe main.c
```

- `DllMain` 不会被调用；初始化放 `go`。
- 静态 Beacon API 占位桩必须放在**独立翻译单元**（禁用 LTO；桩体加 `noinline` 且含 volatile 写），否则蹦床替换后会读到垃圾。
- TLS 回调、CFG、.NET 映像不支持。

**ELF**：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o main .
# 或：gcc -O2 -static -s -o main main.c
```

### 5.3 出包与检查

```bash
cd sdk

# 1) 校验并出包（BOF/PE/ELF 同一套命令）
go run ./cmd/pluginbuild build -src <源码目录> -out <输出.zip>

# 2) BOF / PE 黑盒检查（入口符号、Beacon API 导入、回调类型、系统导入）
go run ./cmd/bofcheck -src <已编译目录>
# 或直接检查对象：go run ./cmd/bofcheck -file main.o -entry go

# 3) 预览参数打包字节（供 C 侧核对 BeaconDataParse）
go run ./cmd/pluginbuild packargs -src <源码目录> -args '{"text":"hi"}'
```

退出码：`pluginbuild` 非 0 = 校验/打包失败；`bofcheck` 0=通过、1=发现问题、2=用法/读取/解析错误。

## 6. Beacon API 与已知限制（BOF/PE）

- C 代码 `#include "xuantong_beacon.h"` 即可使用 `Beacon*` API，不需要手写 dllimport；头文件同时给出与 Cobalt Strike `beacon.h` 的参数差异。
- 入口参数一律用 `BeaconDataParse` / `BeaconData*` 读取；**不要假设 `args` NUL 结尾**。
- 输出用 `BeaconOutput` / `BeaconPrintf`；`CALLBACK_SCREENSHOT` 需输出单行
  `[VB-SCREENSHOT:png-base64 len=N]<base64>[/VB-SCREENSHOT]`（自行压缩 JPEG/PNG，计入 512 KiB 总输出上限）；`CALLBACK_KEYSTROKES` 按文本呈现。
- 插件**不设固定执行时限**：长跑插件由操作员经 0xAB 终止；应周期性输出（512 KiB 上限，超限截断）。
- Windows BOF/PE 共用单会话位：长跑期间新 BOF/PE 任务回报「另一个 BOF 正在执行」，kill 释放后可继续。
- 没有交互式控制台；期望交互输入的回调降级为一次性回显。
- 未定义符号按规范 §7.2 的解析面解析：`DLL$Symbol` 限定写法优先，其余按 32 个系统 DLL 顺序搜索；出包前用 `bofcheck` 提前发现「加载器不提供」的符号。
- 浮点变参、`%n` 等限制见规范 §8.3。

## 7. 实施步骤（逐步验收）

1. **选形态并写最小插件**：BOF 先写一个 `BeaconOutput("hello")` 的入口；ELF 先写打印信息的 `main`；PE 先导出一个 `go`。`pluginbuild` 出包成功。
   - 验收：`pluginbuild build` 退出码 0；BOF/PE 再跑 `bofcheck` 退出码 0。
2. **参数**：按 `args` 声明 + `bof_pack` 读取；用 `packargs` 核对字节布局。
   - 验收：平台加载时传入参数，插件读到与预期一致的字节。
3. **Beacon API/系统调用**：按需使用主机信息、文件、进程、回调等 API；`bofcheck` 复查导入。
   - 验收：`bofcheck` 无错误；实机加载输出正确。
4. **实机加载**：把插件包上传文件节点并登记（`ProcessPlugin`）→ 在在线主机加载（0xA8）→ 看任务日志结果。
   - 验收：任务日志出现插件输出；参数 base64 不出现在摘要/接口响应。
5. **收尾**：README 写清形态、参数、兼容平台/后门 caps 要求、已知限制、验证记录；交付 zip + 源码。

## 8. 验收清单

- [ ] 插件包只有一个顶层目录，首个条目是顶层目录；
- [ ] `config.json` 字段完整，`category` 合法，`executor` 与形态匹配；
- [ ] `pluginbuild build` 成功产出 zip；BOF/PE 的 `bofcheck` 通过（或明确记录被接受的警告）；
- [ ] 参数打包字节经 `packargs` 核对；
- [ ] 实机加载一次成功，输出/回调符合预期；
- [ ] 明确记录：目标平台、所需后门 caps（如 `bof_pe_v1` / `linux_memfd_v1`）、已知限制。

## 9. 常见错误

- 顶层目录条目不在首位 / 包内多了文件 → 平台读不到 `config.json`。
- 缺少 `category`（作者侧出包被拒）；一个插件塞多个分类。
- BOF 用 `main` 入口 / 链接 CRT / 未定义符号不在加载器解析面 → 加载期失败。
- PE 忘记导出 `go`，或把占位桩与调用方放同一编译单元 → 蹦床替换后参数错乱。
- ELF 动态链接且目标机库版本不匹配；声明 `arm64` 但实际是 amd64。
- 从任务结果/日志回显参数 base64 或敏感材料。
