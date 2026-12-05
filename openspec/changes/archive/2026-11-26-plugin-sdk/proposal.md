# Proposal

## Why

插件开发面目前分裂成两套、且全部关在主仓内部，第三方插件作者拿不到、也用不上：

- BOF 的清单模型与 CS `bof_pack` 参数打包在主仓私有的 `pkg/bofmeta`；
- ELF 侧的 `config.json` 结构是文件节点 `rpcserver` 里的一个私有 struct，除了「能不能被接受」之外没有任何校验；
- COFF 解析（`pkg/bof`）与架构别名归一化（`pkg/pluginarch`）同样只在主仓里，主仓之外无法引用；
- 作者要产出一个能被平台接受的插件包，只能照着 `docs/bof-plugin.md` 与 `docs/linux-plugin.md` 两份文档手搓 zip、手写 `config.json`，本机没有任何工具能离线校验产物是否合规，只能「上传试错」。

结果是：**插件包格式的事实来源在主仓内部代码里**。平台侧与作者侧对格式的理解一旦漂移，作者要等文件节点加工时才会知道哪里写错；每新增一类插件形态，就要再写一份文档、再写一份只服务于平台内部的校验。

## What Changes

- **新增 SDK 包 `sdk/pluginsdk`**：把两套插件的开发面统一收敛成一份可被仓外模块导入的包——
  - 统一的 `config.json` 模型（`bof` 与 `elf` 共用一个结构，按 `filetype` 分派）；
  - BOF 清单（`Manifest`/`Arg`）与 CS `bof_pack` 打包；
  - 架构别名归一化；
  - 载荷头级校验（BOF 走 COFF 头、elf 走 ELF 头，含 `e_machine` 与声明架构比对）；
  - 插件包打包：产出与文件节点解包约定一致的「单一顶层目录」zip。
- **`pkg/bof` 平移为 `sdk/bof`**：COFF 解析在全仓只保留一份实现，主仓删除该目录并改引用 `xuantong/sdk/bof`。后门模板树 `core/bof/*.go` 的逐字节副本**保持不变**，一致性测试的比对根从 `pkg/bof` 改为 `sdk/bof`。
- **`pkg/bofmeta` 与 `pkg/pluginarch` 并入 `sdk/pluginsdk`**：主仓删除这两个包，文件节点与 master 改引用 SDK 的同一份实现，平台侧不再留副本。
- **新增 SDK CLI `sdk/cmd/pluginbuild`**：校验 `config.json` 与载荷后产出插件包；并提供 BOF 参数打包预览，供 C 作者核对 `BeaconDataParse` 的字节布局。
- **新增 Beacon API C 头文件 `sdk/pluginsdk/include/xuantong_beacon.h`**：C 作者不再需要手写 `__declspec(dllimport)` 声明与回调常量。
- **文档合并**：主仓 `docs/bof-plugin.md` 与 `docs/linux-plugin.md` 合并为 `docs/plugin.md`（只留平台侧语义：加工登记、加载链路、能力与限制、降级矩阵）；开发侧内容（`config.json` 字段表、参数类型与打包、编译建议、打包流程）统一进 `sdk/spec/plugin-development.md`。
- **平台侧接受口径保持现状宽松**：未知 `filetype` 仍按普通插件处理、`pluginname` 仍可不填、存量插件包不受影响；更严的校验只在作者侧 `pluginbuild` 出包前执行。
- **协议面零改动**：`sdk/proto`、路由下标、任务类型、token 传输位置、桶权限与后门模板树的行为均不变。

## Capabilities

### New Capabilities

- `plugin-sdk`: 插件开发 SDK——面向第三方插件作者的统一开发面（`config.json` 模型、BOF 清单与参数打包、载荷校验、插件包打包、构建 CLI、Beacon API 头文件、示例与规范），以及「平台侧只引用 SDK 这一份实现」的单一份事实来源约束。

### Modified Capabilities

- `plugin-load`: 增加「插件清单解析、参数打包与架构归一化 MUST 使用 SDK 的共享实现，主仓 MUST NOT 保留第二份」的约束。
- `worker-sdk`: SDK 规范目录新增「插件开发标准」文档，SDK 交付物新增插件开发包（`pluginsdk`）与插件构建 CLI。

## Impact

**SDK 模块（`xuantong/sdk`）**

- 新增：`sdk/pluginsdk/`（配置模型、清单、打包、载荷校验、插件包打包）、`sdk/bof/`（自 `pkg/bof` 平移）、`sdk/cmd/pluginbuild/`、`sdk/spec/plugin-development.md`、`sdk/examples/plugin-bof/`、`sdk/examples/plugin-elf/`。
- 修改：`sdk/spec/README.md`（规范索引）、`sdk/README.md`（交付物说明）、`sdk/CHANGELOG.md`（契约变化记录）、`sdk/Makefile`（构建/分发入口）。
- 不改：`sdk/proto/*.proto` 与 `sdk/spec/rpc-manifest.json`（方法集与消息无变化，**无需重新生成**）。

**平台主仓（`xuantong`）**

- 删除：`pkg/bof/`、`pkg/bofmeta/`、`pkg/pluginarch/`。
- 修改：`internal/fileworker/rpcserver/plugin.go`（改用 SDK 的配置模型与载荷校验，移除私有 `pluginConfig` 与私有 `validateELF`）、`internal/master/api/plugin.go`（改用 SDK 的清单与打包）、`internal/httpworker/builder/bof_sync_test.go`（一致性测试比对根改为 `sdk/bof`）。
- 依赖：主仓新增对 `xuantong/sdk/pluginsdk` 与 `xuantong/sdk/bof` 的导入，`go mod vendor` 补齐 `vendor/xuantong/sdk/{bof,pluginsdk}`。

**文档**

- 合并：`docs/bof-plugin.md` + `docs/linux-plugin.md` → `docs/plugin.md`。
- 同步引用：`CLAUDE.md`、`README.md`、`docs/architecture.md`、`docs/deployment.md`、`docs/mcp-tools.md`、`docs/rpc-spec.md`、`sdk/docs/rpc-spec.md`（SDK 分发副本）、`sdk/util/unzip.go` 的注释。

**协议面**

- 无：后门模板树 `core/bof/*.go` 的副本内容与 `beacons/http/*` 的行为完全不变；控制面/数据面路由下标、任务类型、token 位置、桶权限均不变。
