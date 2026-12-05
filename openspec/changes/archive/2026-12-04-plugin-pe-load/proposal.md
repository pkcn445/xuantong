# Proposal

## Why

同事用 SDK 开发 BOF 后点名：Cobalt Strike 4.9+ 有 **BOF PE**（整 PE 映像内存加载），我们没有。这不是锦上添花：

- COFF BOF **无链接、无 CRT**——静态库带不进来、全局初始化要手写、大体积逻辑（解析器、加密库、复杂数据结构）开发代价高；整 PE 形态让作者用正常工具链（mingw/MSVC + beacon_compatibility）构建，产物即插即用。
- CS 生态已有现成 BOF PE 产物与构建模板，不支持等于又一条「公开产物拿来就用」的路被堵死（DLL$ 限定导入刚打通同类问题）。
- 不做的后果：复杂后渗透逻辑只能拆成多个脆弱的小 BOF、或回落落盘 exe（暴露面完全不同），SDK 的插件形态覆盖不完整。

## What Changes

新增插件形态 `filetype=pe`（**bof-pe**）：Windows x64 PE 映像（EXE 或 DLL）由后门**进程内内存加载**执行——不落盘、不建子进程。内容四块：

1. **后门加载器**（两棵 Windows 模板树 `core/bof/`）：
   - 新 `sdk/bof/pe.go`（纯解析：DOS/NT 头、PE32+ 校验、节表、导入目录、基址重定位目录、导出表——Linux 可单测，shared 文件三处同步）；
   - 新 `core/bof/peloader_windows.go`：VirtualAlloc 映射节、IAT 解析（复用现有 `resolveDLL` 与 DLL$ 限定解析面）、基址重定位、**Beacon API 导出表覆盖**、按 `void entry(char*,int)` 调用；
   - `core/plugin.go` 加 `filetype == "pe"` 分支；`core/send.go` caps 追加 `bof_pe_v1`；
   - 执行治理完全复用 BOF 会话模型：300 秒入口上限（超时强制终止线程）、60 秒异步窗口、512 KiB 输出上限、单会话互斥、输出聚合与编码。
2. **Beacon API 注入走导出表覆盖**（对齐 CS beacon_compatibility）：PE 若导出 `Beacon*`/`toWideChar` 名字，加载器把这些导出的地址改指向自己的实现——用 CS beacon_compatibility 构建的产物**不改源码直接加载**；未导出这些名字的 PE 照常运行（只解析系统导入表）。
3. **平台门控 fail-closed**：master 只向 `caps` 含 `bof_pe_v1` 的在线 Windows amd64 主机下发 `filetype=pe`；清单解析与 bof_pack 参数打包与 BOF 完全同构（0xA8 第 4 段=入口导出名、第 5 段=base64 参数）。
4. **SDK 契约**：`pluginsdk` 新增 `FileTypePE`/`KindPE`、PE 载荷头级校验（MZ、PE32+、`MachineAMD64`、导出表含 entry、≤32 MiB）、`FindPayload` 查找顺序（`binary` → `main.dll` → `main.exe` 需 MZ 头）、pluginbuild 严格校验（executor 固定 `pe`、arch 必须 x64）；bofcheck 检测 MZ 切 PE 模式（校验导出入口、列导入 DLL 与限定名）。

## Capabilities

### New Capabilities

- `bof-pe-loader`: Windows x64 后门对 `filetype=pe` 整 PE 映像的进程内加载行为——映像校验、映射与重定位、导入解析、Beacon API 导出表覆盖、入口调用与执行治理（复用 BOF 会话模型）。

### Modified Capabilities

- `plugin-load`: 「先校验后铸发凭据」增加 pe 的平台/caps 门控；「对象确认与单次凭据」与「清单与参数打包」的措辞覆盖 pe 同构路径。
- `plugin-sdk`: 「统一的插件包配置模型」新增 `pe` 类型；「载荷头级校验」新增 PE 校验；「插件构建 CLI」严格校验覆盖 pe 规则。

## Impact

- **受影响进程**：Windows 后门（模板树变更，需重新编译部署才获得 `bof_pe_v1`）；master（`internal/master/api/plugin.go` 门控与打包分支、`dataplane.go` caps 常量）；fileworker（经 `pluginsdk` 的加工校验自动获得 pe 分支）；前端（加载插件弹窗按 manifest 渲染，`pe` 复用 BOF 表单；文件页 filetype 徽标）。
- **后门模板同步**：`sdk/bof/pe.go` 加入 `bof_sync_test.go` shared 清单，三处逐字节同步；`peloader_windows.go`/`plugin.go`/`send.go` 为两树逐字节文件。
- **0xA8 任务内容格式不变**：只是 `文件类型` 段新增 `pe` 字面量、`执行方式` 段承载入口导出名——不涉及 proto、路由、token 位置、桶权限；`docs/rpc-spec.md` §0xA8 与 `sdk/docs/rpc-spec.md` 副本同步 filetype 取值描述。
- **SDK 契约同步**：`sdk/spec/plugin-development.md`（形态表、载荷校验、编译建议、bofcheck）、`sdk/CHANGELOG.md`、MCP `plugin.load` 工具描述如枚举 filetype 一并更新；`cd sdk && make check` 与 `workercheck` 保持通过。
- **升级兼容**：无协议破坏。旧后门无 `bof_pe_v1`，master 对 pe 插件 fail-closed 拒绝并提示重新编译部署；存量 bof/elf/exe 插件与流程零影响。
