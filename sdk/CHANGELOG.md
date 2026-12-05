# Changelog

本文件记录 SDK 对外版本与 **RPC 契约**的变化。契约版本见 `spec/README.md`；
`spec/rpc-manifest.json` 是机读方法表，任何方法/可选性变化都必须同时更新它。

## [Unreleased]

### Added

- **代理节点能力扩展：SOCKS5、端口探测、互联通道与横向中继（additive RPC，协议面只增不改）**：
  - `ProxyWorkerService` 新增 5 个可选方法：`ProbePort`（推荐/校验转发监听端口）、
    `ProbeForwardTarget`（经某条 SOCKS5 转发探测目标连通性）、`CreateUpstreamLink` /
    `ListUpstreamLinks` / `RemoveUpstreamLink`（代理节点之间经上游 SOCKS5 出口的互联通道）。
    旧节点对它们回 `UNIMPLEMENTED`，master 按可选能力降级，不漏写离线原因。
  - `CreateForwardReq` 新增 `mode`（port/socks5）、`exit_mode`（beacon/worker/upstream）、
    `upstream_link_id`、`relay_transport`（direct/lateral）；`ForwardMsg` 新增对应展示字段
    与 `socks5`；`CreateForwardRsp` 回带实际生效的 mode/exit_mode。字段号只增不改。
  - 代理节点实现新增 `socks5_v1` / `upstream_v1` / `port_probe_v1` 行为特征与
    `proxy.port.recommend` / `proxy.port.check` / `proxy.forward.probe` / `proxy.link.*`
    能力操作声明；`sdk/proxyworker` 新增可选接口 `PortProber` / `ForwardTargetProber` /
    `UpstreamLinkProvider`（不实现时 RPC 回 UNIMPLEMENTED）。
  - `sdk/lateral` 新增链路处理器钩子 `SetConnectHandler` / `SetRelayHandler` 与
    `PurposeConnect`（白名单代拨）/ `PurposeRelay`（多级中继）分派；监听器节点据此
    支持 `lateral.relay.allow` 白名单中继、`OPEN(relay)` 与 0xB6 `xtl1|stream|...` 形式。
  - `sdk/beaconsdk`：0xB5 内容扩展为六段
    （`控制ws地址|key|target|转发ID|mode|transport`，四段兼容），SOCKS5 动态目标
    （控制帧 `open|token|stream_key|<target>`，协商 cipher v3 时 target 为第 4 段、
    cipherVer 为可选第 5 段），新增 caps `proxy_socks_v1` / `proxy_relay_v1`；
    0xB6 新增 `stream` 形式解析。四棵 Beacons 模板树同步实现。
  - `sdk/workersdk`：`ProxyMeta` 新增特征字段与 `FeatureSocksV1` / `FeatureUpstreamV1` /
    `FeaturePortProbeV1` 常量；`ai/catalog.json` 与 `ai/menu.md` 同步（可选 RPC 24 个、
    行为特征 13 个）。`sdk/spec/**`、`sdk/docs/rpc-spec.md` 与主仓 `docs/rpc-spec.md`
    同步改写。
  - 兼容性：旧 master 调新节点、新 master 调旧节点均可运行（新方法走可选降级）；
    旧后门不会收到 socks5/lateral 任务（master 按 caps 前置门控）。

- **AI 辅助开发入口与菜单化提示词（面向第三方开发者与 AI agent，无 RPC 契约变化）**：
  - 新增根入口 `AGENTS.md`：强制 AI agent 先列出「可开发项目 + 可附加功能包」菜单、
    等开发者选择后再动手；声明事实来源优先级、硬规矩与逐项验收流程。
  - 新增 `ai/` 文档体系：`ai/catalog.json`（菜单唯一事实来源，含 9 个项目、13 个功能包的
    规范/示例/验收命令与可选 RPC 覆盖）、`ai/menu.md`（由工具生成）、
    `ai/prompts/`（9 个项目提示词）、`ai/packs/`（13 个功能包提示词）、
    `ai/master-contract.md`（没有 master 源码时的行为契约摘要：发现/错误/降级/
    features 门控/任务模型/数据面编排/升级兼容）、`ai/workflow.md`（与 AI 协作的
    分阶段提示词与上下文策略）、`ai/README.md`（体系说明与维护规则）。
  - 新增 `cmd/sdkguide`：打印项目/功能包菜单、按 id 展示提示词、生成/校验菜单。
    `-check` 会校验 catalog 与提示词文件、id 唯一性、每个固定服务的方法数与
    `spec/rpc-manifest.json` 一致、**每个可选 RPC 与 workersdk 的每个 Feature 常量
    都有项目/功能包覆盖**、提示词 YAML 头、`AGENTS.md` 入口标记与 `ai/menu.md`
    是否为最新；对应单测随 `go test ./...` 执行。
  - 新增 Makefile 入口 `make menu` / `make ai-check`；README 与 `spec/README.md`
    增加 AI 入口与阅读顺序。
  - 修正文档漂移：README 的 RPC 方法总数改为 58 / 19 可选（与 `rpc-manifest.json`
    一致并由 `sdkguide -check` 守护）；`spec/rpc/listenerworker.md` 删除已下线的
    `LateralCredentialProvider` 行；`spec/rpc/fileworker.md` 的「六桶/3 个可选方法」
    更正为「七桶/7 个可选方法」。
  - 实机验证：只用 SDK 构建的监听器 + beacon 接入已部署 master，完成「添加→探活→
    主机上线→`0xA1` 指令→结果回读」；Win7 侧确认 Go 1.21+ 工具链限制并验证
    `beaconsdk` + Go 1.20 的可行构建路径。验证记录见
    `docs/verification-2026-12-03-sdk-ai-doc-prompts.md`（主仓 `docs/`）。

### Changed

- **插件分类成为开发标准声明（作者侧破坏性收紧，平台受理口径不变）**：
  `config.json` 新增 `category` 字段，固定六个互斥主分类
  `privilege_escalation` / `lateral_movement` / `credential_access` /
  `persistence` / `proxy` / `other`；`pluginsdk` 新增分类目录与别名归一化
  （`Categories` / `NormalizeCategory` / `CategoryID` / `CategoryLabel`），
  `pluginbuild` 出包前的 `Validate()` 要求显式声明合法分类，缺失或未知直接
  拒绝出包。平台侧仍宽松：缺分类/未知分类按 `other` 受理，存量插件包无需
  重新出包。分类随插件元数据 `extra` 第 8 段回传，不改变 0xA8 任务内容。
  `sdk/spec/plugin-development.md` 新增 §3.1 分类表与规则，示例补 `category`；
  `sdk/spec/rpc/fileworker.md` 与 `sdk/docs/rpc-spec.md` 同步 `extra` 第 8 段。
  重新出包存量插件时需补分类；RPC 契约（proto / `rpc-manifest.json`）无变化。

- **新增 0xAB 插件治理任务：运行中插件 list / kill（caps `plugin_ctl_v1`）**：
  `sdk/beaconsdk` 新增 `TaskPluginControl`、`PluginControl` 与 `ParsePluginControl`
  （`list` / `kill|<十进制编号>`；`PluginControlList` / `PluginControlKill`）、
  `CapPluginCtlV1`；`sdk/spec/beacon-development.md` 新增 §3.5（登记表义务、结果 JSON、
  各平台终止语义与已知限制、Windows 单会话位），§2 caps 表与 §3.1 任务目录同步。
  master 只向 `caps` 含 `plugin_ctl_v1` 的在线主机下发 0xAB（fail-closed）；旧后门
  收到 0xAB 回报「不支持该功能」属预期。需重新编译部署后门获得该能力。

- **插件执行不再设固定时限（行为变更，需重新编译部署后门）**：BOF 入口 300 秒上限、
  异步回调 60 秒注销等待、Linux 插件子进程 300 秒上限全部移除——插件运行到自然结束
  或被操作员经 0xAB 终止；512 KiB 输出上限、Windows 单会话位、Linux 进程组隔离与
  TerminateThread 尽力终止语义保留（触发权从定时器移交操作员）。`sdk/spec/
  beacon-development.md` §3.3/§10 与 `sdk/spec/plugin-development.md` §7.1/§8.3
  同步改写；0xA8 任务内容格式不变。

- **新增 `filetype=pe` 插件形态（bof-pe）**：x64 PE32+ 映像（EXE/DLL，必须导出入口
  `go(char*,int)`，≤32 MiB）在后门进程内内存加载；参数与 BOF 共用 bof_pack 与
  `BeaconData*`；Beacon API 双路注入——导出占位覆写（beacon_compatibility 静态形态，
  占位函数体被改写为跳转蹦床）与 `beacon_compatibility.dll` 影子导入（.lib 链接形态）。
  平台门控 fail-closed：仅向 `caps` 含 `bof_pe_v1` 的 Windows amd64 主机下发，旧后门
  在 master 侧被拒。执行治理复用 BOF 会话模型（300s 强制终止 / 60s 异步 / 512KiB /
  单会话互斥）。
  - SDK 变化：`pluginsdk` 新增 `FileTypePE`/`KindPE` 与 PE 载荷头级校验
    （`bof.CheckPEHeader`）、`FindPayload` 的 pe 查找顺序（`binary` → `main.dll` →
    `main.exe` 需 MZ）、`Validate` 的 pe 规则（executor=pe、manifest 强制 x64）；
    `bofcheck` 检测 MZ 切 PE 模式。
  - 0xA8 任务内容格式不变：`文件类型` 段新增 `pe` 字面量、第 4 段承载入口导出名。
  - 需重新编译部署 Windows 后门获得 `bof_pe_v1`；存量 bof/elf/exe 插件不受影响。

- **BOF 加载器运行时兼容（后门侧行为，SDK 契约同步）**：三点修复——①`BeaconPrintf` /
  `BeaconFormatPrintf` 宽字符动词按 MSVC 窄 printf 语义支持（`%S`/`%ls`/`%ws` 宽串、
  `%lc`/`%wc` 宽字符、`%hs`/`%hS` 显式窄串），未知转换动词消耗一个参数位后输出标记，
  后续参数不错位；②BOF 入口 300 秒超时改为**尽力强制终止**入口线程（`TerminateThread`，
  失败回落放弃等待），会话占用后移到符号绑定完成后建立；③导入符号支持 CS 生态
  `DLL$Symbol` 限定写法（`KERNEL32$CreateFileA` 等，模块自动补 `.dll`、优先
  `GetModuleHandle`、失败点名模块与导出、不回落裸名搜索）。
  - **Breaking**：`sdk/bof.FormatPrintf` 签名增加 `readWide func(uintptr, int) string`
    参数（宽字符串读取回调，可传 nil）；调用方需同步。
  - `bofcheck` 报告新增 `qualified_imports` 段，限定导入与未限定系统导入分开列报。
  - 需重新编译部署 Windows 后门才生效；RPC 契约（proto / rpc-manifest.json）无变化。

- **文件节点规范标识统一为 `file/v1`**：首版对外发布前把文件节点的自述规范标识从开发期
  的 `file/v3` 收回 `file/v1`——文件节点只有一个规范，临时上传凭证（`file.curlkey.*`）
  与平台级凭据本（`file.cred.*`）都是**可选方法**，能力有无由 `capability_json` 与
  `meta_json.features`（`cred_handshake_v1` / `fs_proto_v2` / `cred_store_v1`）判定，
  不占用规范标识的版本位。
  - 同步改动：`fileworker.Spec`、`sdk/conformance` 的契约表、`spec/rpc-manifest.json`
    （用 `make spec` 重新生成）与 `spec/rpc/fileworker.md`。
  - **线上格式无变化**：proto 消息、方法集、可选性与数据面协议都没动；用 SDK 装配的
    文件节点重新编译即自述 `file/v1`。

- **平台下线 worker 自动部署器**：`xt-package/1` 安装包与 `install.sh` 契约**不变**，
  但不再有平台侧的自动安装入口——master 曾提供「选包 → 校验 → SSH 安装 → 自动登记」
  一键部署（`/c2/worker/deploy/*`），该能力已移除，master 进程内不再持有目标机口令的
  解密能力。
  - 安装方式回归手工：在目标机上以 root 跑包内 `install.sh`（systemd 托管），再从输出
    末行的 `xt-deploy/1` JSON 取 `access_key`，到控制台「添加节点」登记。
  - 随 SDK 分发的 [`docs/worker-package.md`](docs/worker-package.md) 相应改为描述
    「包结构与 `install.sh` 契约」，不再以自动部署器为叙述主体。
  - **RPC 契约无变化**：`sdk/proto`、`sdk/spec/rpc-manifest.json` 与 `sdk/spec/` 下的
    规范均未改动，第三方 worker 实现无需因本条调整代码。

- **安装包的服务化收敛到 systemd（破坏性）**：`install.sh` 的服务化段改为「安装交付包
  内随带的 systemd 单元」，不再临时拼装单元，也**不再提供无 systemd 环境下的自管进程 /
  看护循环回退**——目标机没有 systemd、或安装身份不是 root（写 `/etc/systemd/system`
  需要 root）时，安装以可读原因明确失败。
  - 安装包 MUST 携带该节点的单元模板（`<二进制名>.service`）与单元安装器
    （`install-systemd.sh`）；单元内容入库、随包分发，渲染逻辑在单元安装器里，
    安装脚本不再内联生成单元。
  - 单元声明 `Restart=always` / `WorkingDirectory` 指向应用目录；带编译工具链时补
    `Environment="GOROOT=…" "GOPATH=…" "GOCACHE=…" "PATH=…"`（单元没有 HOME，
    缺 `GOCACHE` 时 `go build` 会以「GOCACHE is not defined」直接失败）。
  - xt-deploy/1 的 `service` 字段收窄为 `systemd:<单元名>`，不再有 `nohup:<日志路径>`。
  - 随 SDK 分发的参考实现新增 `templates/install-systemd.sh`；
    `templates/install-worker.sh` 与平台主仓 `build/scripts/install-worker.sh` 同步。
  - 契约说明见 `sdk/docs/worker-package.md` 第 4 节。**升级 SDK 的第三方 worker
    实现者需同步更新其安装包**：补上单元模板与单元安装器，否则安装会在服务化阶段失败。


### Changed

- **`ProbeForwardTarget` 扩展到固定目标转发（无 proto 变化）**：`mode=port` 的 active 转发
  也可被探测——`target` 必须是该转发自己的固定目标，节点为自身回连地址签发票据、连本机监听口，
  以数据通道配对成功（`exit_mode=beacon`）或代理节点 / 上游拨号成功（`exit_mode=worker` /
  `upstream`）为可达。探测不改变转发记录与状态，自签票据只被探测连接消费。旧节点对固定目标
  转发仍回 `ok=false`（「不是 SOCKS5 转发」），控制台按「需升级代理节点」降级展示；SOCKS5
  转发的探测语义不变。`spec/rpc/proxyworker.md`、`spec/rpc-contract.md` 与 `docs/rpc-spec.md` 同步。

### Fixed

- **文件节点 `fs_proto_v2` 改为必需特征（无 RPC/字段变化）**：master 在文件投递/回传
  （0xA5/0xA6）与注入（0xA3/0xB4）链路上对主机 caps 与文件节点 `features` 双侧
  fail-closed 校验 `fs_proto_v2`；此前 `spec/rpc/fileworker.md`、`fileworker.Options.Features`
  注释、`workercheck` 与 fileworker 单测都只要求 `cred_handshake_v1`，按旧口径交付的
  第三方文件节点会被 master 拒绝且提示误导。现同步：`spec/rpc/fileworker.md` §1/§8/§10/§11
  明确两项必需，`spec/rpc-contract.md` 特征总表补齐 13 项，`conformance/check.go` 对文件节点
  同时校验两项（新增 `conformance/check_test.go` 守护），`fileworker` 注释与 `TestGetStatus`
  同步，`ai/prompts/worker-file.md`、`ai/packs/file-data-plane.md`、`ai/packs/capability-manifest.md`
  与 `ai/master-contract.md` 的口径一并更正（`fs_proto_v2` 缺失为 fail-closed，不是降级）。
- **文件节点插件加工规范补 bof-pe（`filetype=pe`）**：`spec/rpc/fileworker.md` §5 的
  `manifest` 覆盖 BOF/PE（共用 `bof_pack` 参数模型），§7 `ProcessPlugin` 增加 PE 校验分支
  （`executor=pe`、`main.dll`/`main.exe`/`binary`、x64 PE32+ 与导出表 `entry`、32 MiB 上限等），
  并注明可直接复用 `sdk/pluginsdk` 的 `ParseConfig`/`FindPayload`/`ValidatePayload`。
- **修复内置 fileworker `ListObjects` 把未知分区落成 `Internal`**：`workercheck` 用空请求
  探测方法存在性，空分区此前返回 `codes.Internal` 被判成节点故障（实测内置 fileworker 因此
  显示「不合规」）。现改为 `codes.InvalidArgument` 并补回归测试；`spec/rpc-contract.md` 明确
  「应答没有 `ok` 字段的一元方法」用 `InvalidArgument`/`NotFound` 表达业务失败，禁止 `Internal`。
- **AI 开发入口与规范副本补齐代理重构后的契约**：`ai/prompts/worker-proxy.md`、
  `ai/packs/proxy-tunnel.md` 按 13 个方法（7 必需 + 6 可选）、模式/出口矩阵、六段 0xB5、
  SOCKS5 open 帧、互联通道与端口探测重写；`ai/packs/capability-manifest.md`、
  `ai/master-contract.md`、`ai/packs/beacon-caps.md`、`ai/prompts/beacon.md`、
  `ai/prompts/lateral.md` 与 `ai/catalog.json`（`ai/menu.md` 重新生成）补
  `socks5_v1`/`upstream_v1`/`port_probe_v1`/`lateral_relay_v1`、0xB5 六段与
  `sdk/lateral` 中继处理器钩子（`SetConnectHandler`/`SetRelayHandler`/`PurposeConnect`/
  `PurposeRelay`）；`ai/packs/beacon-caps.md` 补 `proxy_socks_v1`/`proxy_relay_v1`；
  `workersdk` 的 `proxy.forward.probe` 操作描述更新为同时覆盖 `mode=port` 与 `mode=socks5`。
  `sdk/docs/rpc-spec.md` 分发副本从主仓正文重新同步（补 `handshake_rejects` 排障字段、
  HostExec 任务生成/护栏细节、横向方法降级行、`rpc_timeout` 三链路口径、`plugin_kill` 审计与
  0xAB 带外通道说明、`GetCredential` 控制台按需回显等）。
- **规范小缺口**：`spec/beacon-development.md` §3.3 补 `filetype=pe`（bof-pe）执行契约；
  `spec/listener-plugin-loading.md` 的 `filetype`/`executor`/`param` 段补齐 `pe`。

本次修复只涉及文档、规范与校验器/错误映射，**不改变 proto、字段号与任务内容格式**。

## [1.0.0] - 2026-11-29

> 版本说明：1.0.0 是 SDK 首个对外发布版本，与平台发布包 v1.0.0 对齐。
> 下方 1.1.0–1.3.0（以及开发期初始版本）是开发阶段的内部版本号，保留用于追溯；
> 对外不再使用这些内部版本号。

### Added

- **主机后门指令（`HostExec` 可选方法 + `host_command_v1`）**：
  - `ListenerWorkerService` 新增可选方法 `HostExec(HostExecReq) → HostExecRsp`：
    `command` 是整行后门指令（`shell <命令>` / `execute <路径> [参数...]` / `help` /
    自定义指令），应答携带 `ok` / `message` / `output` / `task_id` / `queued` /
    `task_type`。未实现节点回 `UNIMPLEMENTED`，master 返回可读错误且不写离线原因。
  - `sdk/workersdk` 新增 `HostCommand` / `HostCommandRegistry` /
    `HostCommandExecutor` / `HostView` / `HostTask` / `TaskQueuer`：固定指令必填、
    RawArgs 规则、help 可用性标注、引号感知解析、10 秒预算、panic 恢复与
    64 KiB 输出截断；任务经 `SendCommand` 入队，不另建队列。
  - `sdk/listenerworker` 新增可选接口 `HostCommandProvider` 与特征
    `host_command_v1`（启动期一致性校验）。
  - `sdk/proto` 与 `spec/rpc-manifest.json` 同步；`spec/rpc/listenerworker.md`、
    `spec/rpc-contract.md` 方法表更新为 19 个方法 / 9 个可选方法。

- **新增 beacon（植入体）开发规范与契约层（`xt-beacon/v1`）**：
  - `spec/beacon-development.md`：beacon 作者视角的收敛规范——角色与成对开发
    模型、caps 能力注册表（语义 + master 门控点 + 如实声明原则）、任务目录
    逐类型契约（内容段 / 所需 caps / 结果期望 / 平台降级）、主机身份与上线、
    文件面（RAPI 下标 / 凭据握手 / 帧协议与包上限）、密文格式、终端面 /
    代理面 / 横向面对接、运行时护栏（有界队列 / 丢失回执 / panic 兜底 / 凭据
    不回显）、监听器侧对接义务与开发路径自检清单。
  - `sdk/beaconsdk` Go 契约层包（零第三方依赖）：任务类型常量与逐类型内容
    解析（0xA8 参数段保留管道符）、caps 常量全集与 `Caps()` 拼装（拒未知
    标识；含 `lateral_relay_v1` / `lateral_smb_reverse_v1` 等规范已定义的可选
    caps）、`Result` 信封（令牌回带 + sleep 附加字段 + 丢失回执常量）、
    `HostInfo` / `ProcListV2` 模型、文件面帧协议与数据面密文原语的逐字节
    副本（与 `pkg/beacondp` / `pkg/crypto` 由主仓 parity 测试守护）、最小
    文件面客户端 `FSClient`（凭据握手 + HTTP 拉取/回传/带摘要校验的 hex 拉取）。
  - `examples/beacon-tcp`：与 `examples/listener-tcp` 成对的最小 beacon 示例
    （示例私有行协议，严格一问一答并消费 hello/result 的 `ok` 应答，如实声明
    `file_cred_v1,file_proto_v2`）；listener-tcp 补后门回连接入循环
    （hello/poll/result、严格递增的任务令牌、`(host_id, token)` 结果回写、
    断连离线标记）与协议级 e2e 测试。
- **Beacon API 扩充（28 → 36）**：BOF 加载器新增 5 个主机信息 API
  （`BeaconGetUserName` / `BeaconGetComputerName` / `BeaconGetProcessId` /
  `BeaconGetSessionId` / `BeaconGetNamedPipeName`，前两者为 buffer+length
  签名、用户名取当前线程有效令牌身份、管道名仅横向 SMB 叶子返回）与 3 个
  官方 `beacon.h` 工具 API（`toWideChar` UTF-8 口径 / `BeaconFormatInt` /
  `BeaconDataPtr`）。`pluginsdk.BeaconAPIFunctions`、
  `pluginsdk/include/xuantong_beacon.h` 与加载器符号表三方一致（既有测试守护）。
- **BOF 对外契约补齐（与加载器对齐）**：
  - 头文件新增 `BEACON_CALLBACK` 回调原型 typedef，并写明回调是同步调用、
    已注册类型的输出被拦截、注册/注销成功返回 TRUE；加载器
    `BeaconRegisterCallback`/`UnregisterCallback` 的返回值由恒 FALSE 改为
    成功 TRUE、无活跃 BOF 会话 FALSE（与 CS 一致）。
  - 规范补「入口签名」：`void entry(char *args, int len)`（`entry` 可改名）、
    空参数语义、CRT 不初始化、300 秒入口上限与 60 秒异步窗口。
  - 规范补「导入符号解析面」：加载器内置符号、Beacon API 表、`_chkstk`、
    `__C_specific_handler`、CRT 别名与 32 个系统 DLL 的顺序搜索表；说明表外
    DLL 导入会在加载期失败及运行期 `LoadLibraryA`/`GetProcAddress` 的绕法。
  - `BeaconGetSpawnTo`/`BeaconSpawnTemporaryProcess` 标明 spawn 路径固定为
    `rundll32.exe`、无配置入口；`BeaconGetSpawnTo` 成功返回 TRUE。
  - `BeaconIsAdmin64` 进入支持矩阵并标明与 `BeaconIsAdmin` 等价。
  - `BeaconUseToken` 标明主令牌/模拟令牌都接受（主令牌需
    `TOKEN_QUERY|TOKEN_DUPLICATE`，加载器复制成模拟级）；加载器相应改为
    查询令牌类型、必要时 `DuplicateTokenEx`。
  - `BeaconCleanupProcess`/`BeaconRevertToken` 成功返回 TRUE。
  - 头文件「与 CS 差异」表按公开 CS 4.x `beacon.h` 校正：`BeaconGetSpawnTo`/
    `BeaconCleanupProcess` 参数与 CS 相同（仅返回值不同）；`BeaconSpawnTemporaryProcess`
    用 `STARTUPINFO *`（加载器内部走 `CreateProcessA`）；Inject 系列的末两个
    参数是上下文指针+长度，不是 CS 的 `p_offset`+`a_len`。
- **新增 `cmd/bofcheck`**：BOF 黑盒检查 CLI（入口符号、Beacon API 导入、回调
  类型、系统导入），纯 Go、无需 Windows 目标机；退出码 0/1/2，支持 `-json`
  与 `-allow-unknown-callback-type`。`make bofcheck` 产出 `dist/bofcheck`。
- **规范补 `sdk/bof` 入口**：说明公开的 COFF 解析/布局/重定位/Data/Format/
  Output API 与用途，Go 工具作者不再需要猜。
- **hostinfo 示例补回调注册/注销自检**：用 `BEACON_CALLBACK` 注册
  `CALLBACK_KEYSTROKES`，验证注册期间输出被拦截、注销后恢复进入任务结果；
  两个 BOF 示例的 `build.sh` 在出包前跑 `bofcheck`。
- **截图与键击输出回调**：`CALLBACK_SCREENSHOT`(0x03) 聚合为单行
  `[VB-SCREENSHOT:png-base64 len=N]<base64>[/VB-SCREENSHOT]` 标记块
  （计入 512 KiB 输出上限，BOF 侧须自行压缩为 JPEG/PNG），控制台主机详情
  任务日志渲染成图片；`CALLBACK_KEYSTROKES`(0x04) 按文本呈现。常量同步进
  `pluginsdk`（`CallbackScreenshot` / `CallbackKeystrokes`）与头文件。
- 新增 BOF 示例 [`examples/plugin-bof/hostinfo`](examples/plugin-bof/hostinfo)：
  主机信息与工具 API 的验证载体，`selftest=1` 时发出内嵌 PNG 与合成键击，
  用于端到端验证两条新回调链路。
- 旧后门加载引用新 API 的 BOF 时，符号解析错误改为可读的
  「后门加载器未提供 <符号>，旧版后门需重新编译部署」。

- **平台级凭据本（`cred_store_v1`）**：`FileWorkerService` 新增四个可选方法
  `PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential`；独立可选
  接口 `fileworker.CredentialStore` 与特征 `workersdk.FeatureCredStoreV1`。
  一条凭据 = `cred` 桶里的密文对象（对象 key 即凭据 id）+ 一行 `file_cred` 元数据
  （表内无任何明文或密文列）；加密密钥由节点本地秘密经域分离
  （`xt-cred/v1/store-key`）派生，**绝不轮换**、不与接入密钥绑定。
  `cred` 分区对一切数据面凭证（`GrantTransfer` / `GrantOperatorAccess`）一律拒绝——
  凭据只经控制面方法读写。
- `sdk/spec/rpc/fileworker.md` 新增 6.4 节（凭据本）与第七桶；桶表与方法表更新为
  7 桶 / 20 方法（必需 13、可选 7）。

### Removed

- **监听器凭据本下线**：`ListenerWorkerService` 的 `PutLateralCredential` /
  `ListLateralCredentials` / `GetLateralCredential` / `DelLateralCredential` 四方法
  与可选接口 `listenerworker.LateralCredentialProvider`、特征
  `workersdk.FeatureLateralCredV1` 整体移除。凭据本的持有方唯一化为文件节点，
  凭据因此可被任何监听器的父级引用（不再绑定监听器）。实现过该可选接口的第三方
  监听器升级 SDK 后删除对应实现即可（接口独立，未引用即无编译影响）。
  `sdk/spec/rpc/listenerworker.md` 方法表更新为 18 方法（必需 10、可选 8）。

- **拓扑视图契约**：`sdk/spec/lateral-movement.md` 新增第 15 章「拓扑与投递视图」，
  `sdk/spec/rpc/listenerworker.md` 新增 3.1.1（`LateralInfo` 与拓扑视图）与 4.4
  （横向链路与拓扑视图）小节——规定实现横向链路可选接口的第三方监听器如何提供
  主机链路元数据与链路列表，master 控制台据此渲染拓扑图。**无新增 RPC**，
  `rpc-manifest.json` 不变。
- `sdk/lateral` 新增状态词表（`StatePending` / `StateActive` / `StateOffline` /
  `StateClosed` / `StateExpired` / `StateOrphaned` 与 `ValidState`）与主机横向元数据
  结构 `HostLateral`（含 `ParseHostLateral` / `Validate` / `JSON` 助手）。状态词表
  是全仓唯一一份，实现者 MUST 用它，避免状态在拓扑视图上无法归类。

### Changed

- **文件节点内置能力清单新增 `file.cred.get`**（`xt-caps/v1` 的 operations 增一项，
  风险档 normal，参数 `file_node` + `id`）：按凭据 id 取回一条凭据明文。该操作
  在节点侧**不需要新实现**——`GetCredential` 早已存在，只是新增了 master 侧的
  调用方。清单是「节点支持哪些业务操作」的声明，master 按**自述优先**组装 MCP
  工具目录，因此老节点（自述清单里没有这一项）不会出现该工具，升级文件节点并
  探活一次后才会出现。
- `GetCredential` 的调用方口径补全：明文除供 master 编排 0xB8 外，master 侧
  控制台也会按需回显（`/c2/cred/get`，需 `host:danger`）。RPC 方法集、可选性与
  消息形状均未变——节点侧行为不变（每次读取照旧审计并累计 use）。
- `sdk/lateral` 不变的是协议行为；本次只增补「链路状态」与「主机链路元数据」
  两个**数据契约**维度，链路协议本身（`xt-lateral/v1`）未变。

## [开发期 1.3.0] - 2026-11-27

### Added

- **横向投递扩展**：`CreateLateralLinkReq` 新增 additive 字段
  `LateralExecOptions exec_options = 19`（remote_name/cleanup/self_delete/ssh_port/
  credential_kind），`technique` 支持 `psexec`/`ssh`；`CreateLateralLinkRsp` 新增
  `temp_object_key = 13`（temp 桶二次推送对象，供父级经 0xB8 拉取）。
- **横向凭据本（`lateral_cred_v1`）**：`ListenerWorkerService` 新增四个可选方法
  `PutLateralCredential` / `ListLateralCredentials` / `GetLateralCredential` /
  `DelLateralCredential`；独立可选接口 `listenerworker.LateralCredentialProvider`
  与特征 `workersdk.FeatureLateralCredV1`（不并入 `LateralProvider`）。凭据密文
  只存节点本地库，明文仅在 master 编排 0xB8 时内存经手。
- `sdk/spec/lateral-movement.md` 新增第 14 章「投递自动化」（0xB8 内容格式、
  技术矩阵、清理语义、temp 二次推送、master 一键编排）；
  `sdk/spec/rpc/listenerworker.md` 方法表更新为 22 方法（必需 10、可选 12）。
- `sdk/conformance` 将四个凭据方法列为可选；manifest 同步重生成。

## [开发期 1.2.0] - 2026-11-26

### Added

- **横向链路（`lateral_v1`）**：`ListenerWorkerService` 新增四个可选方法
  `CreateLateralLink` / `RevokeLateralLink` / `ListLateralLinks` / `GetLateralTask`；
  `HostInfoMsg` 新增 additive `LateralInfo lateral = 20`。
- 新增 `sdk/lateral` 协议包：`xt-lateral/v1` 握手、AES-256-GCM 帧、stream 多路复用、
  TCP 传输与 `net.Conn` 适配；SMB 传输由 Windows 侧实现者提供。
- 新增 `sdk/spec/lateral-movement.md` 规范正文；`listenerworker.LateralProvider`
  可选接口与 `workersdk.FeatureLateralV1` 特征。
- `sdk/conformance` 将四个方法列为可选方法；`workercheck` 对声明 `lateral_v1`
  的节点检查方法存在性。

## [开发期 1.1.0] - 2026-11-26

### Added

- **统一命令行入口 `RunCLI`**（五类包各一个）：解析 `-c/--config`、`--init`、
  `--set`、`--regen-key`，满足 `xt-package/1` 安装脚本的引导契约。
  `--init` 只生成/补齐配置与 `key.txt` 后退出，不监听；`--set` 写回配置；
  `--regen-key` 轮换密钥后退出。原来的 `Run`/`New` 保留为库入口。
- `Options.Sets`：把 `--set` 的覆盖值传给 `New`，在写盘前应用。
- 文件节点配置新增 `listen_api` / `listen_beacon`（数据面本地监听地址，
  SDK 不启动该 HTTP 服务，供实现者使用，并让安装脚本能推导
  `public_addr_api` / `public_addr_beacon`）。
- 监听器/终端/NC/代理节点配置新增 `listen`（数据面本地监听地址，SDK 不启动
  该服务；安装脚本按端口推导 `public_addr`，不再要求包内写死部署 IP）。

- **插件开发 SDK**（`pluginsdk` 包）：把插件包格式收敛成 SDK 模块内的一份实现，
  平台侧（master、文件节点）与插件作者共用同一个事实来源。包含：
  - 统一的 `config.json` 模型（`Config` / `ParseConfig` / `Kind` / `Marshal`），
    覆盖 Windows x64 的 BOF 与 Linux 的 ELF 两类形态；
  - BOF 清单（`Manifest` / `Arg` / `ParseManifest` / `Normalize`）与 CS 兼容的
    `bof_pack` 参数打包（`Pack`）；
  - 插件声明架构的别名归一（`NormalizeArch`）；
  - 载荷定位与头级校验（`FindPayload` / `ValidatePayload`：COFF 头与 ELF 头、
    含 `e_machine` 与声明架构的比对）；
  - 插件包打包（`Build` / `BuildResult`）：产出与平台解包约定一致的「单一顶层
    目录」zip；
  - 作者侧严格校验（`Config.Validate`）：插件名必填、文件类型与执行方式取值受限。
    **平台侧的接受口径不变**——未知 `filetype` 仍按普通插件受理、`pluginname`
    仍可不填，存量插件包不受影响；严格校验只发生在出包前。
  不涉及 RPC 契约。

- **插件构建 CLI**（`cmd/pluginbuild`）：`build` 校验 `config.json` 与载荷后产出
  插件包（不合规即拒绝出包）；`packargs` 按 BOF 清单打包一组参数并以十六进制输出，
  供 C 作者核对 `BeaconDataParse` 读到的字节布局。`make pluginbuild` 产出可执行文件。
  不涉及 RPC 契约。

- **Beacon API 头文件**（`pluginsdk/include/xuantong_beacon.h`）：C 语言 BOF 作者
  直接包含即可，不再需要手写 `__declspec(dllimport)` 声明。头文件声明的 API 集合
  与后门加载器实际提供的集合由平台的一致性测试逐项比对守护。头文件同时载明与
  Cobalt Strike `beacon.h` 的参数差异（spawn / inject / 值表三类函数的签名不同）。
  不涉及 RPC 契约。

- **插件开发规范文档**（`spec/plugin-development.md`）：插件包结构、`config.json`
  字段表、参数类型与 `bof_pack` 字节布局、载荷校验规则、打包流程、编译建议、
  Beacon API 支持矩阵与限制、示例与构建命令。

- **插件示例**（`examples/plugin-bof/msgbox`、`examples/plugin-elf/hostinfo`）：
  两类插件形态各一，示例的 `build.sh` 走 `pluginbuild` 出包。

- `bof` 包（BOF 的 COFF 解析）：从平台主仓平移进 SDK，**全仓只留一份实现**。
  平台侧的文件节点与 master 改引用 `xuantong/sdk/bof` 与 `xuantong/sdk/pluginsdk`，
  主仓不再保留 `pkg/bof`、`pkg/bofmeta`、`pkg/pluginarch`。后门模板树里的
  `core/bof/*.go` 副本内容不变，一致性测试的比对根改为 `sdk/bof`。
  **RPC 方法集、消息与 `spec/rpc-manifest.json` 均未变化**（manifest 无需重新生成）。

- `workersdk` 的**统一节点配置约定**：`workersdk.ConfigFileName`（`config.json`）、
  `workersdk.DefaultConfigPath`、`workersdk.RegisterConfigFlags`（同时注册 `-c` 与
  `--config` 两个名字指向同一路径）、`workersdk.AdoptLegacyConfig`（目标配置缺失时
  认领旧配置文件，旧文件原地保留以便回滚）与 `workersdk.ApplySets`（`--set` 通用字段
  覆盖，按目标字段类型解析）。第三方 worker 照此实现即可与平台内置节点保持一致的
  部署体验：每节点一目录、目录内一份 `config.json`、启动只需 `-c config.json`。
  不涉及 RPC 契约。

- 中转分区的**注入分发物**生命周期规范（`spec/rpc/fileworker.md` §2.1）：进程注入
  （0xB4）与进程克隆（0xA3）的载荷分发副本落在 `temp` 桶下 `vb-inject-` 前缀的本次
  请求独立对象 key，实现 MUST 满足：以对象 key 前缀识别（不依赖进程内状态或数据库
  记录，节点重启后仍可识别存量分发物）、自最后修改时间起满 **30 分钟**自动失效并按
  不超过 5 分钟的周期清扫、`temp` 分区内分发物合计 **100 MiB** 封顶且超限时按最后
  修改时间从最老开始淘汰（单份自身超限时照常落地并清空全部更老的分发物）、额度只
  统计分发物（插件包等其它中转对象不计入也不被淘汰）、分发物缺失时取件返回可读失败
  原因而不挂起。取件凭据的有效期 MUST NOT 超过 30 分钟——凭据不比分发物活得久。

- 监听器产物推送的绑定 key 落点语义（`spec/listener-builder.md` §3/§4）：当
  `shellcode_credential` 绑定非常驻对象 key（注入或克隆流程）时，产物 MUST 落在该
  绑定 key 下，响应中的 `shellcode_object_key` MUST 回填本次实际落地的对象 key。
  同时改正原文「常驻 key 是注入/克隆链路的取件地址」的错误表述——常驻 key 只服务产物
  生成器流程，注入与克隆 MUST 经绑定 `vb-inject-` 独立 key 的一次性 PULL 凭据取用。

  本次只改规范文档：RPC 方法集、消息与 `spec/rpc-manifest.json` 均未变化
  （manifest 无需重新生成）。

- `BuilderOption.exclusive_group`（additive 字段）：生成参数菜单的编译选项支持
  **互斥单选组**——同一组内的选项至多选中一项，为空表示普通复选项。此前编译选项
  段只有复选语义，「文件传输走 HTTP 还是 WebSocket」这类二选一无法表达：做成两个
  复选项会出现「两个都勾选」的非法状态，只能靠服务端报错兜底。控制台按组渲染为
  单选；master 与监听器节点在受理生成请求时双向校验同组多选并拒绝。
  `spec/rpc-manifest.json` 已重新生成（方法集未变）。

- `ListenerWorkerService.ConsoleExec`（**可选方法**）：节点控制台命令执行。master 的
  节点管理页「控制台」入口把一行命令发给监听器节点、取回文本输出，命令集由实现者
  经 `listenerworker.ConsoleProvider` 自定义注册（`workersdk.ConsoleCommand`），
  `help` 是 SDK 固定保留命令（列出全部命令与摘要，`help <命令名>` 看单条用法）。
  执行护栏由 `workersdk.ConsoleExecutor` 统一承担：命令行上限 4096 字节、引号感知
  解析、单命令限时（节点侧先于调用方 deadline 以业务失败回报超时）、panic 恢复
  （单命令崩溃不带走节点进程）、输出 64KiB 截断。业务失败一律 `ok=false + message`，
  不用 gRPC 错误码；节点侧日志只记命令行与操作员，不记输出正文。实现
  `ConsoleProvider` 的节点必须在 `meta_json.features` 声明 `console_v1`（启动期
  一致性校验）。未实现该方法的旧节点返回 `UNIMPLEMENTED`，master 据此提示
  「节点未升级或未实现控制台」，不写台账离线原因；`http/v1` 等规范标识不变。
  `spec/rpc/listenerworker.md` 补方法表行（方法总数 14，可选 4）与语义章节；
  `spec/rpc-manifest.json` 已重新生成。

- `spec/data-plane-cipher.md`：数据面密文格式规范（v1 固定 IV CBC / v2 随机 IV CBC /
  v3 AES-128-GCM 认证加密），含 AAD 构造（方向 + 内容标识）、能力声明的受保护通道
  要求与 fail-closed 语义。此前 `sdk/spec/` 未覆盖数据面密文，第三方文件/终端/代理
  节点实现数据面时无规范可依。

- `ProxyWorkerService.GetClientKey`（**可选方法**）：取回一条转发的**外部客户端凭据**
  （128 位十六进制）。转发监听端口对公网开放，此前任何能连上的客户端都被直接转发
  （无鉴权的开放中继）；外部客户端现在须先凭该凭据换一张绑定来源 IP 的短期票据
  （TTL 60 秒、单次使用、内存态），才能使用转发端口。凭据由节点自行铸发，与后端侧
  16 位 `access_key` 完全分离；加密落库，只在创建应答与本方法的应答里出现，列表与
  其它接口都不返回。`CreateForwardRsp` 新增 `client_key` 字段（additive）。
  未实现该方法的旧节点返回 `UNIMPLEMENTED`，master 据此明确提示「该节点未升级」，
  不写台账离线原因。`proxy/v1` 规范标识不变。
  `sdk/proxyworker.ClientKeyProvider` 是对应的可选接口；`spec/rpc/proxyworker.md`
  补方法表行与语义章节；`spec/rpc-manifest.json` 已重新生成。

- `NcWorkerService.CreateAccessCredential`（**可选方法**）：铸发一次性的反弹接入凭据。
  凭据由节点自行生成、单次使用、有效期上限 10 分钟、绑定到具体反弹端口，只存在于
  节点内存（不落库、不进日志、不在任何列表响应里回显）。请求
  `{listen_port, subject, ttl_seconds}`，应答 `{ok, message, credential, expires}`。
  未实现该方法的旧节点返回 `UNIMPLEMENTED`，master 据此明确提示「该节点未升级、
  不支持接入鉴权」，不写台账离线原因。
  `sdk/ncworker.AccessCredentialIssuer` 是对应的可选接口；`spec/rpc/ncworker.md`
  补方法表行与语义章节；`spec/rpc-manifest.json` 已重新生成。
  `nc/v1` 规范标识不变——新增可选方法不构成破坏性演进。

### Changed

- `Options` 的 `Name` / `PublicAddr` / `RoutePath` 等字段改为**只在配置文件
  首次创建时作为初始值**；已有配置以文件为准，`--set` 仍在最后生效。
  这样安装脚本注入的 `name` / `rpc_listen` / `public_addr` 不会被代码里
  写死的 `Options` 盖掉。
- 五类 `Run` 的缺省 `rpc_listen` 从 `:<端口>`（全部网卡）改为
  `127.0.0.1:<端口>`，与规范里“管理端口默认只绑回环”的表述一致；
  跨机部署需显式改成 `0.0.0.0:<端口>` 或具体网卡。
- 配置与 `key.txt` 在 Unix 上显式收紧到 `0600`（既有文件也会被 `chmod`）；
  Windows 的访问控制由 ACL 承担，不再伪装成 POSIX 权限。

- `docs/rpc-spec.md` §5/§5.3：补记**操作员直传面**（`/api/v1/object`）的断点续传
  语义——下载按 HTTP Range 回 206（带 `Content-Range`/`ETag`/`Accept-Ranges`，
  `If-Range` 不匹配回 200 全量，越界回 416），新增 `HEAD` 只读查询（上传方向回
  `X-VB-Received`），上传接受字节偏移 `offset` 并回带 `received`，偏移越过已收
  长度回 409。该端点按 `sdk/fileworker/sdk.go` 的约定**不在 SDK 范围内**（第三方
  文件节点不实现操作员面），本次不改 proto、方法集与 `spec/rpc-manifest.json`，
  仅同步主仓规范副本。

- `spec/rpc/fileworker.md`：补记插件元数据 `extra` 的第 7 段——插件包 `config.json`
  声明的架构（可选，未声明为空串），供 master 做下发前的架构比对。`extra` 本就是
  自由格式，本次不改变 proto 与 `spec/rpc-manifest.json`，既有调用方行为不变。

### Removed

- **节点配置的单项命令行覆盖参数**（`--name` / `--listen` / `--public-addr` /
  `--rpc-listen` / `--rpc-addr` / `--listen-api` / `--listen-beacon` /
  `--public-addr-api` / `--public-addr-beacon` / `--storage-root` /
  `--shell-bind` / `--shell-ports` / `--forward-bind` / `--forward-public-host` /
  `--port-min` / `--port-max` 等）：对应的配置字段一律保留在节点自己的配置文件里，
  字段名不变。改配置的方式统一为「编辑配置文件 → 重启节点」。
  部署期需要注入单值时改用通用的 `--set <JSON路径>=<值>`。
  本次不涉及 RPC 契约（proto、方法集与 `spec/rpc-manifest.json` 均未变化）。

### Fixed

- 规范索引与机读契约对齐：`spec/rpc-contract.md` 与 `spec/rpc/README.md` 的
  NC/Proxy 方法数改为 8，补上 `CreateAccessCredential` / `GetClientKey`；
  README 的方法总数改为 49 / 10 可选。
- `examples/plugin-elf/hostinfo` 加 `//go:build linux`：Windows/macOS 上
  `go build ./...` / `go test ./...` 不再因 `syscall.Utsname` 失败。
- Windows 上跳过 `TestAdoptLegacyConfigCopies` 的 0600 断言：Windows 的
  `os.Chmod` 不实现 POSIX 权限位，该断言在 Windows 必然为 0666。
- `docs/rpc-spec.md` 从主仓重新同步（补齐内置队列容量与内置控制台命令集，
  路径改写为 SDK 模块根；`docs/plugin.md` 改指 `spec/plugin-development.md`）。
- `templates/install-worker.sh`（及主仓同名脚本）：preflight 阶段失败时
  `INSTALL_DIR` / `RESULT_FILE` 可能尚未赋值，不再因 `set -u` 以退出码 2
  中断，仍会把失败结果 JSON 打到标准输出末行供 master 兜底解析。

- `util.Unzip`：剥离顶层目录前把条目分隔符归一化为 `/`，兼容 Windows 资源管理器与
  PowerShell `Compress-Archive` 生成的 `dir\file` 条目名——这类插件包不再被解到子目录、
  不再报「读取插件配置文件失败」。不涉及 RPC 契约。

## [开发期 1.0.0] - 2026-11-21

### Added

- `spec/` 规范标准：RPC 总则、五类服务逐方法规范、监听器插件加载标准、
  监听器载荷生成标准、合规等级与检查方法。
- `spec/rpc-manifest.json`：从 proto 服务描述符生成的机读契约（5 套服务、46 个方法、
  7 个可选方法）。
- `conformance/`：启动期方法集自检（`CheckServer`）与外部节点黑盒检查
  （`CheckNode`）；五类 SDK 包在注册后自动执行启动期自检。
- `cmd/specgen`：从 proto 重新生成 `spec/rpc-manifest.json`。
- `cmd/workercheck`：对任意节点做固定 RPC 合规检查，输出逐项报告与退出码。
- `cmd/fmtcheck`：跨平台 gofmt 检查（先把 CRLF 归一化为 LF，再比较），供
  `make check` 在 Windows 检出上使用。
- `listenerworker/plugin.go`：`0xA8` 任务类型常量、`PluginLoadTask` 五段编解码与
  校验（仅测试/工具使用；监听器转发路径必须原样透传）。
- `examples/listener-tcp`：可运行的 tcp 监听器示例，演示任务队列、能力清单裁剪与
  插件加载的不透明中转。
- `Makefile`、`VERSION`、`CHANGELOG.md`、`.gitignore`：项目化骨架。

### Changed

- `README.md` 重写为独立项目首页：三步接入、五类包、规范入口、验证命令与分发方式。
- `docs/worker-package.md` 对齐当前单令牌明文架构，删除 `rpc_token` / TLS / `cert_dir`
  的过时描述。
- `docs/rpc-spec.md` 从平台主仓同步，并做 SDK 模块内路径改写。
- 五类 SDK 包注释删除「进程间证书、双令牌」的残留表述。

### Fixed

- 监听器示例不再把任务状态写死为 `task-demo`；每次下发返回稳定、唯一的 `task_id`。
- SDK 文档不再把已下线的部署级共享令牌与进程间 TLS 描述为现行配置。
