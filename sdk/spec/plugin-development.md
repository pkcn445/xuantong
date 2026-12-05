# 插件开发标准（xt-plugin-contract/v1）

本文件规定**第三方插件作者**产出「玄同插件包」的义务。平台侧（master、文件节点）
与作者侧共用同一份实现（[`../pluginsdk`](../pluginsdk)），因此本文件描述的格式
就是平台真正接受的格式。

> 一句话：**插件包是一个只含一个顶层目录的 zip，目录里放一份 `config.json` 与一个载荷；
> `config.json` 声明插件是什么、载荷怎么校验、参数怎么传。**

本标准只覆盖插件的**开发与校验**面，不覆盖插件的运行：插件由后门在目标机上加载
执行，插件加载任务（`0xA8`）的协议见 [`../docs/rpc-spec.md`](../docs/rpc-spec.md)，
平台侧的加载语义见主仓的 `docs/plugin.md`。

## 1. 两类插件形态

| 形态 | `filetype` | 载荷 | 目标平台 | 执行方式 |
|---|---|---|---|---|
| BOF | `bof` | x86-64 COFF 对象（`.o` / `.obj`） | Windows x64 | 后门进程内加载，按 `void go(char *args, int len)` 调用入口（入口名可配，见 §7.1） |
| PE（bof-pe） | `pe` | x64 PE32+ 映像（`.dll` / `.exe`），必须导出入口 | Windows x64（`caps` 含 `bof_pe_v1`） | 后门进程内内存加载（节映射 + 导入 + 重定位 + Beacon API 注入），入口签名与 BOF 同构 |
| ELF | `elf` | Linux ELF 可执行文件 | Linux | `memfd_create` 承载，子进程执行 |

三类形态共用同一个包结构与同一份 `config.json` 模型，差异只在 `filetype`、
`executor` 与 `args` 三个字段上。

另有一类**历史遗留的普通插件**（`filetype=exe`）：落盘后由后门直接执行，
平台侧仍受理，但不在本标准的开发面内。

## 2. 插件包结构

插件包是一个 zip，**只允许一个顶层目录**。平台的解包逻辑按首个条目剥离该顶层
目录，目录内必须含 `config.json` 与载荷：

```
whoami.zip
└── whoami/
    ├── config.json
    └── main.o          # 也接受 main.obj / main，或由 binary 指定
```

条目分隔符可用 `/` 或 `\`（Windows 资源管理器与 PowerShell `Compress-Archive`
生成的包同样可以直接加工，服务端会把 `\` 归一化为 `/` 再剥离顶层目录）。

**顶层目录条目必须排在首位**——平台按首个条目判定顶层目录，顺序错了
`config.json` 会落进子目录，加工时读不到。

载荷文件名：

| 形态 | 查找顺序 |
|---|---|
| BOF | `binary`（若声明）→ `main.o` → `main.obj` → `main` → `main.exe`（仅当文件头是合法 COFF）→ 目录里唯一一个 `.o`/`.obj` |
| PE | `binary`（若声明）→ `main.dll` → `main.exe`（仅当文件头是 MZ） |
| ELF / 普通插件 | `main` → `main.exe` |

`binary` 只能指定包内文件名，不接受路径。

## 3. `config.json`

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

| 字段 | 适用 | 规则 |
|---|---|---|
| `pluginname` | 全部 | 插件名，用于文件节点的插件列表展示。**作者侧必填**（见 §6）。 |
| `filetype` | 全部 | `bof` / `pe` / `elf` / `exe`。不区分大小写。 |
| `category` | 全部 | 插件分类，**作者侧必填**（见 §3.1）；取规范 ID 或 SDK 认可的别名。 |
| `executor` | 全部 | BOF 固定为 `bof`；PE 固定为 `pe`（两者第 4 段都承载入口名）；ELF 为空表示直接 exec，`sh` / `bash` 表示交给对应解释器执行。 |
| `version` / `author` / `descript` | 全部 | 仅用于展示。 |
| `arch` | 全部 | 声明的架构别名：`amd64`（别名 `x64` / `x86_64`）或 `arm64`（别名 `aarch64`）。声明后平台会校验载荷的真实架构；不声明则只做文件头校验。 |
| `entry` | BOF / PE | 入口符号（BOF）或入口导出名（PE），缺省 `go`。格式 `^[A-Za-z_][A-Za-z0-9_]{0,63}$`。加载器按 `void entry(char *args, int len)` 调用，见 §7.1。 |
| `binary` | BOF / PE | 包内的载荷文件名（COFF 对象 / PE 映像），可选。 |
| `args` | BOF / PE | 参数声明（共用同一 manifest 与 bof_pack 打包），最多 32 项，名字唯一且符合上述格式；按数组顺序打包。 |

**平台侧的接受口径是宽松的**：未知 `filetype` 仍按普通插件受理、`pluginname`
仍可不填——存量插件包不受影响。严格校验只发生在作者侧出包前（§6）。

### 3.1 插件分类（`category`，必填）

分类是插件开发标准的一部分：作者在 `config.json` 里声明插件的**主分类**，
平台按它归档、展示、筛选，操作员据此按攻击阶段选取插件。分类固定为六个，
**互斥**（一个插件只属于一个主分类）：

| 规范 ID | 中文名 | 英文名 | MITRE | 适用插件 |
|---|---|---|---|---|
| `privilege_escalation` | 权限提升 | Privilege Escalation | TA0004 | UAC 绕过、令牌窃取/伪造、本地提权 |
| `lateral_movement` | 横向移动 | Lateral Movement | TA0008 | SMB/WinRM/SSH 远程执行、横向投递 |
| `credential_access` | 凭据获取 | Credential Access | TA0006 | 口令/哈希/票据/私钥/浏览器凭据 |
| `persistence` | 权限维持 | Persistence | TA0003 | 服务、计划任务、启动项、驻留 |
| `proxy` | 代理 | Proxy | TA0011 | SOCKS、端口转发、隧道、流量代理 |
| `other` | 其他 | Other | — | 侦察、信息收集、影响与无法归类 |

规则：

- **作者侧必填**：`pluginbuild` 的 `Validate()` 要求显式声明，缺失或未知分类直接拒绝出包，错误会列出六个规范 ID。
- **平台侧宽松**：文件节点加工时缺分类或未知分类按 `other` 受理，不拒绝存量包；旧包不重新出包也能继续用。
- **别名**：大小写、首尾空白、`-` / `_` / 空格分隔不敏感；接受常见英文缩写与中文名，例如 `privesc`、`privilege-escalation`、`提权`、`权限提升` 都归一为 `privilege_escalation`。规范写法以上表的 ID 为准。
- **单分类**：跨阶段的插件应拆成两个插件（例如「读凭据」与「用凭据横向」），不要靠一个插件包打多个标签。

## 4. 参数与 `bof_pack` 字节布局

BOF 的参数按 `args` 的数组顺序打包，**类型决定字节布局**：

| 类型 | 含义 | 字节布局 |
|---|---|---|
| `i` | int32 | 4 字节小端 int32 |
| `s` | int16 | 2 字节小端 int16 |
| `z` | NUL 结尾字符串 | 字符串字节 + `\0` |
| `Z` | 长度前缀字符串 | 4 字节小端长度 + 字符串字节（无 NUL） |
| `b` | 二进制 | 4 字节小端长度 + 原始字节；输入为十六进制字符串 |

其它规则：

- `max_len`：`z`/`Z` 缺省 4096、`b` 缺省 262144；单项上限 1 MiB，**总打包上限 1 MiB**。
- `required` 缺省 false；缺省值可用 `default` 声明（会按参数类型校验）。
- `desc` 用于前端提示，最长 512 字符。

作者可以用 SDK 在本地预览打包结果，核对 `BeaconDataParse` 读到的字节：

```bash
cd sdk
go run ./cmd/pluginbuild packargs -src ./examples/plugin-bof/msgbox -args '{"text":"hi"}'
# 020000006869   ← 4 字节长度 0x00000002 + "hi"
```

平台侧的打包由同一份实现产出，作者预览的字节与平台下发的字节**逐字节一致**。

ELF 插件没有带类型的参数：操作员填写的字符串作为**单个 argv** 传给插件；
`sh`/`bash` 执行方式由解释器解析该字符串，其余执行方式原样传入。

## 5. 载荷校验

平台在登记插件前校验载荷；作者侧出包前会跑同一套校验。

**BOF（COFF 对象）**

- 必须是合法的 x86-64 COFF 对象：Machine 为 `0x8664`；
- 拒绝 i386、ARM64、BigObj、带 MZ 头的 PE；
- 大小上限 16 MiB。

这只是**文件头**校验（平台登记与出包时都只做这一层）。导入的 Beacon API 是否
真实存在、入口符号是否拼错、回调类型是否在头文件定义，需要作者侧用
`bofcheck`（§10）检查——它不是平台拒绝条件，而是把
运行期才会暴露的错误提前到出包前。

**PE（bof-pe）**

- 必须是合法的 x64 PE32+ 映像：MZ 头、PE 签名、`Machine=0x8664`、`Magic=0x20b`；
- **导出表必须含 `entry` 声明的入口**（缺省 `go`）；
- 大小上限 32 MiB；导入描述符 ≤64、导出名 ≤4096、节 ≤96（防损坏映像拖垮后门）。

**ELF**

- 必须是合法 ELF：`e_type` 为 `ET_EXEC`（2）或 `ET_DYN`（3）；拒绝可重定位对象与 core 文件；
- 声明了架构时，ELF 头的 `e_machine` 必须与之一致（`amd64` → 62、`arm64` → 183）；
- 未声明架构时只校验文件头；
- 大小上限 16 MiB。

## 6. 打包：`pluginbuild`

SDK 自带插件构建命令，出包前跑完整校验：

```bash
cd sdk
go run ./cmd/pluginbuild build -src <源码目录> -out <插件包.zip>
```

它会：读 `config.json` → 解析 → **严格校验** → 定位载荷 → 校验载荷 → 写 zip。

严格校验（作者侧）比平台侧严：插件名必填、`category` 必填且必须是六个规范 ID（或 SDK 认可的别名）、`filetype` 只能是 `bof`/`pe`/`elf`/`exe`、
BOF 与 PE 的 `arch` 必须是 `x64`（manifest 归一化强制）、`executor` 分别必须是
`bof`/`pe`、ELF 的 `executor` 只能是空/`sh`/`bash`、声明的架构必须是已知别名。**校验不通过就不出包**——插件作者
不必上传到平台才知道包写错了。

产出的 zip 只含 `config.json` 与载荷两个文件：后门只从数据面拉取一个插件对象，
额外文件没有取到的通路。

BOF 在出包前还应跑一次 `bofcheck`（§10）：它检查的是**加载期**才会暴露的问题
（Beacon API 符号是否存在、入口符号、回调类型），与 `pluginbuild` 的包格式校验
互补。

编译命令：

```make
# 编译全部命令到 dist/pluginbuild
make pluginbuild
```

## 7. 入口、导入与编译

### 7.1 入口签名与调用约定

BOF 入口是一个普通的 C 函数，签名固定为：

```c
void go(char *args, int len);
```

- 入口符号名由 `config.json` 的 `entry` 指定，缺省 `go`；master 在 0xA8 第 4 段
  下发该名字，加载器按名字查符号。
- `args` 指向 master 按 §4 的 `bof_pack` 规则打包后的原始字节，`len` 是字节数；
  空参数时 `args` 为 0、`len` 为 0。**不要假设 `args` 以 NUL 结尾**，一律用
  `BeaconDataParse` / `BeaconData*` 读取。
- 加载器在独立线程上以 C 调用约定调用入口，入口应正常返回。BOF 不经过 CRT
  初始化，静态/全局变量需要自己初始化。
- 入口返回后，加载器无限期收集已注册回调的异步输出，直到回调全部注销或操作员
  经 0xAB 终止该插件（见 §8.3）；异步 BOF 必须在入口返回前注册回调，并在输出
  完成后注销。
- 入口调用与异步回调**都没有固定时间上限**；生命周期由操作员经 0xAB 治理。
  被终止时加载器**尽力强制终止**入口线程（失败回落放弃等待）、丢弃后续输出并
  释放会话占用（见 §8.3）。

### 7.2 导入符号的解析面

加载器只解析 BOF 里**未定义的外部符号**；BOF 自己定义的节符号、`ABSOLUTE`、
`COMMON` 与 `FILE` 符号不经过这里。解析顺序如下：

1. 加载器内置符号：`__security_cookie`（8 字节可写槽）、
   `__security_check_cookie`（no-op）、`_fltused` / `__fltused`、
   `__ImageBase`（镜像基址，绑定阶段直接给值）。
2. Beacon API 表（§8.1 的 36 个名字，含 `toWideChar`）。`Beacon*` 或
   `toWideChar` 未命中会返回「后门加载器未提供 `<符号>`，旧版后门需重新编译
   部署」——这表示后门版本旧，不是普通的拼写错误。
3. **`DLL$Symbol` 限定名**（CS 生态约定，如 `KERNEL32$CreateFileA`、
   `WS2_32$socket`，含剥掉 `__imp_` 前缀后的形态）：按首个 `$` 切分，模块名
   大小写不敏感并自动补 `.dll`，加载后 `GetProcAddress(导出名)` 解析；模块
   加载优先探测已加载模块（`GetModuleHandle`），未命中再 `LoadLibrary`。失败
   点名模块与导出（「模块加载失败」或「导出不存在」），**不回落**裸名顺序搜索。
4. 栈探测：`_chkstk` / `__chkstk` / `__chkstk_ms` / `___chkstk_ms` → 依次在
   `ntdll.dll`、`kernel32.dll` 找 `_chkstk` / `__chkstk` / `chkstk`。
5. `__C_specific_handler` → 优先 `ntdll.dll`、`kernel32.dll`，再按下面的 DLL
   顺序兜底。
6. CRT 别名（先按别名找、再按原名找；每个名字都走完整的 DLL 顺序）：

   | BOF 里的名字 | 依次尝试 |
   |---|---|
   | `snprintf` | `_snprintf`、`snprintf` |
   | `stricmp` | `_stricmp`、`stricmp` |
   | `strnicmp` | `_strnicmp`、`strnicmp` |
   | `time` | `time`、`_time64` |
   | `strdup` | `_strdup`、`strdup` |

   反向别名同样成立（例如 `_snprintf` 先试 `_snprintf` 再试 `snprintf`）。

7. 按下列顺序遍历 32 个系统 DLL，取第一个 `GetProcAddress` 命中的导出：

   | | | | |
   |---|---|---|---|
   | kernel32.dll | ntdll.dll | advapi32.dll | user32.dll |
   | ws2_32.dll | wininet.dll | winhttp.dll | shell32.dll |
   | shlwapi.dll | ole32.dll | oleaut32.dll | gdi32.dll |
   | psapi.dll | iphlpapi.dll | bcrypt.dll | crypt32.dll |
   | secur32.dll | netapi32.dll | wldap32.dll | msvcrt.dll |
   | ucrtbase.dll | version.dll | userenv.dll | wtsapi32.dll |
   | dbghelp.dll | rpcrt4.dll | setupapi.dll | comctl32.dll |
   | comdlg32.dll | mpr.dll | sspicli.dll | powrprof.dll |

8. 仍未命中 → 「未解析符号 "X": 未在系统 DLL 中找到符号」。

要点：

- 搜索表是**顺序**不是白名单：同名导出在越靠前的 DLL 里优先命中。
- 限定写法（`DLL$Symbol`）**优先于**顺序搜索，且不受 32 个 DLL 清单约束——
  表外 DLL（如 `amsi.dll`、`dbgcore.dll`）可以用限定名直接引用。
- 未限定名的 COFF 只记录符号名，不记录 DLL 名；`-lfoo` 链接进来的符号如果只
  存在于表外 DLL，加载期一定失败。BOF 要么静态链接实现，要么改用限定写法，
  要么在运行期用 `LoadLibraryA` + `GetProcAddress`（两者都在 kernel32，表内）
  自己解析。
- `__imp_X` 导入槽会先剥掉 `__imp_` 再解析 `X`（含 `__imp_KERNEL32$X` 形态），
  然后把函数地址写进 8 字节槽；直接引用 `X` 与通过 `__imp_X` 引用走同一个解析器。
- 表内 DLL 的导出在目标机缺失（旧系统、精简系统）同样会在加载期失败；
  `bofcheck` 只能替你检查加载器命名空间与名字拼写，不能验证系统 DLL 的导出。

### 7.3 编译建议

**BOF（Windows x64）**

```bash
x86_64-w64-mingw32-gcc -c -O2 \
  -fno-stack-protector \
  -fno-asynchronous-unwind-tables -fno-unwind-tables \
  -mno-stack-arg-probe \
  -I <sdk>/pluginsdk/include \
  main.c -o main.o
```

- 加载器会从 ntdll/kernel32 解析 `_chkstk`，通常无需 `-mno-stack-arg-probe`；
  显式关闭可减少不必要依赖。
- `__security_cookie` / `__security_check_cookie` 由加载器提供（check 为 no-op），
  `_fltused` 与 `__ImageBase` 也由加载器补充。
- `.pdata` 会尽力通过 `RtlAddFunctionTable` 注册；使用 `__try/__except` 的 BOF
  不保证在所有情况下可展开。
- 加载器支持 REL32/REL32_1..5、ADDR64、ADDR32、ADDR32NB、SECTION、SECREL；
  其它重定位类型会明确报错。
- BOF 不链接 CRT，也没有 `main`：入口符号由 `entry` 指定。静态库带进来的函数
  会成为未定义外部符号，必须能被 §7.2 的解析面找到；出包前用 `bofcheck` 预检。

**PE / bof-pe（Windows x64）**

用正常工具链构建 DLL 或 EXE 并**导出 `go`**（`__declspec(dllexport)`）；可用 CS 生态
beacon_compatibility 风格导出 `Beacon*` 占位（加载时被覆写为加载器实现），或按
`beacon_compatibility.lib` 的形态在导入表引用 `beacon_compatibility.dll`（影子导入，
同样解析到加载器实现）。两条注入路径都支持，产物不改源码即可加载：

```bash
x86_64-w64-mingw32-gcc -shared -O2 -o main.dll main.c -Wl,--out-implib,main.lib
# 或 EXE 形态：x86_64-w64-mingw32-gcc -O2 -o main.exe main.c
```

- 入口签名与 BOF 一致：`void go(char *args, int len)`，参数用 `BeaconDataParse`
  系列读取；`DllMain` **不会被调用**（不是 LoadLibrary），初始化逻辑放 `go`。
- **静态占位桩必须放在独立翻译单元**（stubs.c 与 main.c 分开编译，禁用 LTO）：
  蹦床替换后桩是「正常外部函数」，而与调用方同文件时编译器会利用「本地空实现
  不破坏易失寄存器」的假设做指令调度（把后续调用的参数装载提前到桩调用之前），
  替换后即读到垃圾。跨翻译单元调用按完整 ABI 编译，无此问题；桩体加
  `__attribute__((noinline, noclone))` 并含 volatile 写防止内联与克隆。
  按 `beacon_compatibility.lib` 链接（影子导入）的形态天然无此约束。
- 不依赖 beacon_compatibility 的 PE（纯系统 API）也支持：导入表照常解析
  （`KERNEL32$` 限定写法在导入表里不需要——PE 自带 DLL 名）。
- TLS 回调、CFG 与 .NET 映像不支持（TLS 目录被跳过）；`/DYNAMICBASE` 的基址
  重定位按 DIR64 处理，其它重定位类型明确报错。

**ELF（Linux）**

```bash
# Go
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o main .

# C
gcc -O2 -static -s -o main main.c
```

优先静态链接，避免目标机 glibc/musl 版本不匹配。动态链接或 PIE 插件也能经
`/proc/self/fd` 执行（内核把 memfd 交给 `ld.so`），但要求目标机的动态加载器与
库版本匹配。

## 8. Beacon API

BOF 通过 Beacon API 与后门交互。头文件在
[`../pluginsdk/include/xuantong_beacon.h`](../pluginsdk/include/xuantong_beacon.h)，
直接包含即可，不必手写 `__declspec(dllimport)` 声明：

```c
#include "xuantong_beacon.h"
```

### 8.1 支持矩阵

| 分组 | API | 状态 |
|---|---|---|
| Data | `BeaconDataParse/Int/Short/Length/Extract/Ptr` | 支持 |
| Format | `BeaconFormatAlloc/Reset/Free/Append/Printf/ToString/Int` | 支持 |
| Output | `BeaconOutput`、`BeaconPrintf` | 支持；整数/指针/宽字符串变参 |
| Token | `BeaconUseToken/RevertToken/IsAdmin/IsAdmin64` | 支持；`IsAdmin64` 与 `IsAdmin` 等价；`UseToken` 接受主令牌与模拟令牌（主令牌需 `TOKEN_QUERY\|TOKEN_DUPLICATE`） |
| Spawn | `BeaconGetSpawnTo`、`BeaconSpawnTemporaryProcess` | 支持；spawn 路径固定为 `rundll32.exe`（无配置入口，见 §8.3）；ignoreToken 降级为 CreateProcessA |
| Inject | `BeaconInjectProcess/InjectTemporaryProcess/CleanupProcess` | 支持（通用 VirtualAllocEx + CreateRemoteThread）；成功返回 TRUE |
| Values | `BeaconAddValue/GetValue/RemoveValue` | 支持，进程级、以 BOF 传入的指针为值 |
| Callback | `BeaconRegisterCallback/UnregisterCallback` + `BEACON_CALLBACK` typedef | 支持；回调原型 `void (*)(int type, char *data, int length, void *context)`；注册/注销成功返回 TRUE；已注册类型的输出被回调拦截 |
| HostInfo | `BeaconGetUserName/ComputerName/ProcessId/SessionId/NamedPipeName` | 支持（NamedPipeName 仅横向 SMB 叶子返回，直连后门返回 FALSE） |
| 工具 | `toWideChar`（UTF-8 口径）、`BeaconFormatInt`、`BeaconDataPtr` | 支持 |
| Misc | `BeaconGetCustomUserData` | 返回空 |

矩阵按功能分组，工具组的 `BeaconFormatInt` / `BeaconDataPtr` 与 Format/Data 组
重复列出；**去重后共 36 个** API（含 `toWideChar`）。`pluginsdk.BeaconAPIFunctions`、
头文件声明与加载器符号表三方一致，由主仓的 `beacon_api_header_test` 守护。

输出回调类型：`CALLBACK_OUTPUT`(0x00)、`CALLBACK_ERROR`(0x0d)、
`CALLBACK_OUTPUT_OEM`(0x1e)、`CALLBACK_OUTPUT_UTF8`(0x20)、
`CALLBACK_SCREENSHOT`(0x03，二进制；聚合为 `[VB-SCREENSHOT:png-base64]`
单行标记块，控制台渲染成图片)、`CALLBACK_KEYSTROKES`(0x04，按文本呈现)。

### 8.2 与 Cobalt Strike `beacon.h` 的差异

玄同加载器按自己的约定实现了下列函数。参数不同的函数**照 CS 的写法调用会
产生错误结果**；仅返回值不同的函数，CS 写法（忽略返回值）仍兼容。头文件顶部
列了完整对照表，要点：

- `BeaconGetSpawnTo(int is32, char *buffer, int length)`——CS 是
  `void (BOOL x86, char *buffer, int length)`，参数形态相同；本额外返回
  TRUE/FALSE。把 spawn 路径写进调用方给的缓冲区。路径固定为 `rundll32.exe`，
  没有配置入口。
- `BeaconSpawnTemporaryProcess(int is32, int reserved, STARTUPINFO *startupInfo, PROCESS_INFORMATION *pProc)`
  ——CS 是 `BOOL (BOOL x86, BOOL ignoreToken, STARTUPINFO *si, PROCESS_INFORMATION *pInfo)`；
  第 3 个参数同为 `STARTUPINFO *`，但第 2 个参数被忽略（令牌冒充降级为
  `CreateProcessA`，`STARTUPINFO` 里的字符串按 ANSI 解释）；spawn 路径同样
  固定为 `rundll32.exe`。
- `BeaconRegisterCallback` / `BeaconUnregisterCallback`：不同 CS 版本/生态
  头文件是否声明这两个函数并不一致；参数形态是
  `(int type, void *callback, void *context)`，回调原型是
  `void (*)(int type, char *data, int length, void *context)`，头文件提供
  `BEACON_CALLBACK` typedef；注册/注销成功返回 TRUE。
- `BeaconUseToken` 接受**主令牌或模拟令牌**：模拟令牌直接使用；主令牌先复制成
  `SecurityImpersonation` 级模拟令牌（需要 `TOKEN_QUERY|TOKEN_DUPLICATE`），
  因此 `OpenProcessToken` 拿到的进程主令牌可以直接传入。冒充只作用于调用线程，
  用 `BeaconRevertToken` 还原。
- `BeaconIsAdmin64` 与 `BeaconIsAdmin` 是**同一个实现**（都看当前线程有效令牌
  的提升状态），保留两个名字只为兼容。
- `BeaconInjectProcess` / `BeaconInjectTemporaryProcess`：CS 的末两个参数是
  `p_offset` 与 `a_len`（偏移量+长度）；本改成 **上下文指针与它的长度**
  （`pCtx` / `pCtxLength`），参数个数也不同。
- `BeaconCleanupProcess` 参数与 CS 相同（`PROCESS_INFORMATION *`），本额外
  返回 TRUE/FALSE。
- 值表 API 以**字符串键**索引：`BeaconAddValue(char *key, void *value)`。
- `toWideChar(char *src, wchar_t *dst, int max)`——按 **UTF-8**（CP_UTF8）转换，
  不是 CS 的 ANSI 代码页；`max` 含 NUL 结尾。
- 主机信息类 API（`BeaconGetUserName` 等 5 个）不在 CS 官方公开 `beacon.h` 里
  （社区生态扩展），签名由玄同按 buffer+length 约定定义；其中
  `BeaconGetNamedPipeName` 仅横向 SMB 叶子返回管道地址（玄同没有常驻
  SMB Beacon 管道），直连后门返回 FALSE。

### 8.3 已知限制

- **宽字符动词按 MSVC 窄 printf 语义支持**：`%S`、`%ls`、`%ws` 读 `wchar_t*`
  （UTF-16 解码为 UTF-8 输出，精度按 UTF-16 码元计），`%lc`/`%wc` 读宽字符，
  `%hs`/`%hS` 强制窄字符串。
- **浮点变参不支持**：`syscall.NewCallback` 取不到 XMM 寄存器，`%f/%g/%e/%a` 输出
  `<浮点参数不支持>`，但会消耗一个位置参数槽以保持后续整数参数对齐。
- **未知转换动词同样消耗一个参数位**：输出 `<不支持的格式 %x>` 标记后继续，
  后续参数不错位。
- `%n` 被拒绝；单次格式化最多读取 12 个变参（`BeaconPrintf` 的 type/format 之后）。
- 没有交互式控制台：期望交互输入的回调降级为一次性回显，不提供输入通道。
- 同一后门同一时刻只允许一个活跃 BOF；并发任务立即回报「另一个 BOF 正在执行」。
- **入口调用与异步回调都没有固定时间上限**：BOF 运行到自然结束，或被操作员经
  0xAB `kill|<编号>` 终止。kill 在入口阶段**尽力强制终止**入口线程（持有真实
  线程句柄执行 `TerminateThread` 并关闭句柄），终止失败回落「已放弃等待」；
  在异步阶段只能使会话过期（后续输出不再回传、会话位释放）——BOF 自建的异步
  线程没有句柄可终止，可能继续运行直到后门进程退出，这是异步 BOF 模型的已知
  限制。被终止线程持有的系统锁（loader lock、堆锁）不会被释放，极端场景下后门
  可能不稳定、需重启后门（回报文案如实说明）；镜像内存始终不回收。符号绑定与
  重定位完成后才建立会话占用，加载阶段的失败或卡死不会长期占用「另一个 BOF
  正在执行」的会话位。无论哪种收场，原 0xA8 任务都会回带终止前已收集的输出
  与插件编号。
- 异步 BOF 必须在入口返回前注册回调，并在输出完成后注销；回调未注销期间会话位
  保持占用，长跑插件被 kill 后才释放。
- **回调是同步调用**：`BeaconOutput` / `BeaconPrintf` 在触发输出的线程上直接进入
  回调；回调里再输出同类型会再次进入回调（注意递归）。注册/注销没有活跃 BOF
  会话或 callback 为空时返回 FALSE。
- **只拦截已注册的类型**：为 `CALLBACK_OUTPUT` 注册回调会拦截所有普通输出，
  包括后续的 `BeaconPrintf`；需要保留任务结果时请给回调用单独的类型，或在
  注销后再输出。自定义类型（非头文件 6 个常量）仍会被加载器按值拦截，但平台
  不会渲染它；`bofcheck` 默认把这种注册报成错误，确认是自定义类型时用
  `-allow-unknown-callback-type` 放行。
- **spawn 路径不可配**：`BeaconGetSpawnTo` 与 `BeaconSpawnTemporaryProcess` 固定
  使用系统 `rundll32.exe`（x64 为 `C:\Windows\System32\rundll32.exe`，x86 为
  `C:\Windows\SysWOW64\rundll32.exe`）。需要其它宿主进程的 BOF 必须自己
  `CreateProcess`，不要指望 spawnto 配置。
- **主令牌需要复制权限**：`BeaconUseToken` 传主令牌时，句柄必须带
  `TOKEN_QUERY|TOKEN_DUPLICATE`；只带 `TOKEN_IMPERSONATE` 的模拟令牌句柄仍可
  直接使用。拿不到复制权限时用 `DuplicateTokenEx` 自己先转成模拟令牌。
- **截图回调须自行压缩**：`CALLBACK_SCREENSHOT` 输出计入 512 KiB 总输出上限，
  BOF 侧应输出 JPEG/PNG（全屏未压缩位图会直接被截断）；标记块为单行
  `[VB-SCREENSHOT:png-base64 len=N]<base64>[/VB-SCREENSHOT]`，前端任务日志
  渲染成图片。
- **键击回调可长时采集**：BOF 不设固定执行时限，键击记录可运行整个作业期，由
  操作员经 0xAB 终止；长跑插件应周期性输出（输出仍受 512 KiB 总上限约束，超限
  只截断后续输出），并以操作员可观测为准绳——运行中插件面板（0xAB list）会显示
  插件编号、阶段与已收输出字节数。
- BOF 镜像与参数缓冲不主动释放，避免 BOF 自建线程访问已释放内存；`BeaconFormatFree`
  只释放对应的 format buffer。
- BOF 是操作员上传的原生代码，加载器**不做沙箱隔离**，越界访问或坏指针会直接导致
  后门进程崩溃。

## 9. 在 Go 里复用 BOF 解析：`sdk/bof`

[`../bof`](../bof) 是加载器的**纯 Go 部分**：COFF 解析、镜像布局、符号绑定、
AMD64 重定位、`BeaconData*` 参数解析、格式化与输出聚合。它与后门模板树
`core/bof` 的共用文件逐字节一致，但不依赖 Windows，可以在 Linux/macOS 上跑
单测，也不需要目标机。

公开 API：

| 能力 | API |
|---|---|
| 头校验 / 解析 | `CheckHeader`、`Parse`、`File.FindEntry`、`File.SymbolByIndex` |
| 镜像布局 | `PlanLayout`、`CopySections`、`SectionPlacement`、`Layout` |
| 符号与重定位 | `BindSymbols`、`ApplyRelocations`、`Resolver`、`Memory` |
| 参数解析 | `DataParse`、`DataInt`、`DataShort`、`DataLength`、`DataExtract`、`DataPtr` |
| 格式化 / 输出 | `FormatPrintf`、`Output`、`DefaultConvert`、`GBKConvert` |

典型用途：

- 写 Go 工具做 BOF 静态检查、依赖分析、批量体检（`bofcheck` 自己就只依赖它）；
- 在非 Windows 环境复现加载器的布局/重定位/参数解析，给 BOF 写单测；
- 写模拟器或调试工具，验证 `BeaconDataParse` 读到的字节与平台一致。

```go
import "xuantong/sdk/bof"

f, err := bof.Parse(object)       // COFF 头 + 节/符号/重定位
layout, err := bof.PlanLayout(f)  // 节、COMMON、导入槽偏移
// 分配 layout.ImageSize 字节、把 layout.Base 指向它，再按后端加载器的顺序
// 调 BindSymbols + CopySections + ApplyRelocations。
```

注意：`sdk/bof` 只覆盖**与平台无关**的部分。Windows 的 `VirtualAlloc`、Beacon
API 回调表、令牌/进程/注入实现都在后门模板树的 `core/bof` Windows 文件里；它
不是可以直接跑 BOF 的完整加载器。

## 10. 出包前黑盒检查：`bofcheck`

[`../cmd/bofcheck`](../cmd/bofcheck) 只读 COFF 字节，不执行 BOF、不需要 Windows
目标机，用来把「加载期才会暴露」的问题提前：

| 检查 | 说明 |
|---|---|
| COFF 头 | x64、大小上限、可选头、节/符号/重定位边界（与 `bof.Parse` 同一套） |
| 入口符号 | `entry`（缺省 `go`）存在且定义在节里；重复定义也报错 |
| Beacon API | 未定义的 `Beacon*` / `toWideChar` 必须在 `pluginsdk.BeaconAPIFunctions` 里；否则报「加载器不提供」 |
| 加载器内置符号 | `__security_cookie`、`__security_check_cookie`、`_fltused` 等不误报 |
| 回调类型 | 找到 `BeaconRegisterCallback` / `UnregisterCallback` 的调用点并取 ECX 的立即数；未定义类型报错，无法静态判定时给警告 |
| 系统导入 | 列出来源未知的系统符号，提醒 §7.2 的 32 个 DLL 顺序 |
| PE 模式 | 检测 MZ 头自动切换：PE 头校验、入口导出、导入表清单（`DLL!导出` 形态）、beacon_compatibility 影子导入与导出占位提示 |

用法：

```bash
cd sdk

# 直接检查对象
go run ./cmd/bofcheck -file main.o -entry go

# 读插件目录的 config.json 与已编译载荷（与 pluginbuild 同一套查找）。
# 目录里要有 main.o；示例的 build.sh 会把它放到 dist/stage/<name>。
go run ./cmd/bofcheck -src ./examples/plugin-bof/hostinfo/dist/stage/hostinfo

# JSON 报告（CI / 工具集成）
go run ./cmd/bofcheck -src ./examples/plugin-bof/hostinfo/dist/stage/hostinfo -json
```

退出码：`0` 通过、`1` 发现问题、`2` 用法/读取/解析错误。CI 里可以直接
`go run ./cmd/bofcheck -src <插件目录>`，非 0 即失败。
`-allow-unknown-callback-type` 把非 6 个标准常量的回调类型降级为警告（加载器
仍会按值拦截，只是平台不渲染该类型）。

构建独立二进制：

```bash
make bofcheck        # 产出 dist/bofcheck
```

**能做与不能做**：它验证的是**加载器命名空间**与**名字拼写**——Beacon API 是否
在 SDK 名单里、入口符号是否存在、回调类型是否在头文件定义。它不能验证系统 DLL
的导出是否真的存在于目标机（这需要 Windows），也不能替代一次真实加载测试；
回调类型分析是保守的静态启发式，识别不出时只给警告。它只看 COFF 的导入符号与
直接调用点：通过 `GetProcAddress` 动态解析的 Beacon API，或把回调类型放进变量
再注册的写法，不在检查范围。

## 11. 示例

| 示例 | 形态 | 内容 |
|---|---|---|
| [`../examples/plugin-bof/msgbox`](../examples/plugin-bof/msgbox) | BOF | COFF 编译、头文件的使用、带类型参数 |
| [`../examples/plugin-bof/hostinfo`](../examples/plugin-bof/hostinfo) | BOF | 主机信息 API（用户/计算机/PID/会话/管道名）、工具 API、截图/键击输出、回调注册与注销 |
| [`../examples/plugin-elf/hostinfo`](../examples/plugin-elf/hostinfo) | ELF | 静态编译、架构声明、字符串参数 |

三个示例的 `build.sh` 都会调用 `pluginbuild` 出包；BOF 示例在出包前还会跑
`bofcheck` 预检。
