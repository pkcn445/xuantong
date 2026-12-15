# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## 项目性质

玄同 (Xuantong) 是一个红队 / 渗透测试用途的 C2 (Command & Control) 管控平台，Go 后端 + Vue.js 后台前端。Go 模块名固定为 `xuantong`，仓库根目录的 Go import 路径都是 `xuantong/...`。这是一个授权安全测试工具，**只**应在受控授权与教育场景中使用。

**仓库里有两个 Go 模块**：

| 模块 | 目录 | 模块名 | 说明 |
|---|---|---|---|
| 平台主仓 | 仓库根 | `xuantong` | master 与五类内置 worker、共享包、构建脚本 |
| 第三方 SDK | `sdk/` | `xuantong/sdk` | 面向第三方开发者的 worker 开发套件，**整个目录可单独交付** |

主仓通过 `require xuantong/sdk v0.0.0` + `replace xuantong/sdk => ./sdk` 引用 SDK 模块——共享底座（proto / workersdk / rpc / routes / sysinfo / util / safedog / beaconcrypto）**全仓只有一份**，就住在 SDK 模块里。SDK 自带 `vendor/`（离线可构建），分发时把 `sdk/` 目录整个拷走即可。

## OpenSpec 规范驱动流程（项目标准）

本项目以 **OpenSpec**（spec-driven development，SDD）为变更管理的标准：**行为层面**的改动先出提案，评审通过再动代码。

- 工作区 `openspec/`：`config.yaml`（项目上下文与工件规则，每次提案都会注入）、`specs/`（现有能力规格，**事实来源**）、`changes/`（进行中的变更）、`changes/archive/`（已归档）
- 能力基线规格：`openspec/specs/{worker-registry,rpc-contract,beacon-protocol,file-transfer,object-storage,trojan-builder,auth-session}/spec.md`
- Claude Code 集成：`.claude/commands/opsx/`（斜杠命令）与 `.claude/skills/openspec-*/`
- CLI：`npm install -g @fission-ai/openspec`（本机已装 1.15.0）

### 何时必须走流程

| 改动类型 | 处理方式 |
|---|---|
| 新功能、破坏性变更、协议/路由/任务类型变更、架构调整、跨进程接口变更 | **必须**先提案：`/opsx:propose` |
| 缺陷修复、重构内部实现、格式化、注释、文档措辞 | 可直接改代码，交付说明里写清 |

### 工作流

1. `/opsx:propose "<变更名或描述>"` —— 产出 `proposal.md`（为什么 / 改什么）、`specs/<能力>/spec.md`（增量 delta）、`design.md`（设计取舍）、`tasks.md`（实施步骤）。**只做规划，不动代码。**
2. 人工评审提案与 delta，确认后再 `/opsx:apply "<变更名>"` 实施。
3. 实施完成、tasks 逐项勾选后 `/opsx:archive "<变更名>"` —— delta 合并回 `openspec/specs/`，成为新的事实来源。

### 硬规矩

- **改协议必须三处同步**：`sdk/proto/*.proto` + `docs/rpc-spec.md` + Beacons 后门模板（`internal/httpworker/builder/beacons/http/*/config/conf.go`），各平台模板树保持一致。提案的 Impact 必须点名这三处。
- **改 SDK 对外契约必须同步 SDK 规范**：`sdk/spec/`（含从 proto 生成的 `rpc-manifest.json`，用 `cd sdk && make spec` 重新生成）+ `sdk/CHANGELOG.md`；`sdk/docs/rpc-spec.md` 是主仓规范副本，主仓正文变更时同步。`cd sdk && make check`（格式化、vet、单测、契约漂移）与 `workercheck` 必须保持通过。
- 改路由下标、任务类型、token 传输位置、桶权限 = 破坏性变更，一律走提案。
- 动代码前先读 `openspec/specs/` 里对应能力的既有 spec，不要与既有 requirement 打架；发现冲突要在提案里点出来，不要默默替用户决定。
- 提案的 Why 讲动机与不做的后果；design 必须列 Non-Goals；tasks 粒度到可独立验证并附验证方式。
- 收尾跑 `openspec validate --all` 确认 delta 合法。
- `openspec/config.yaml` 的 `context` 与 `rules` 是 AI 每次提案都会读到的约束，改它等于改作业规范，不要随手塞临时内容。

### CLI 速查

CLI 要求 Node ≥ 20.19.0，本项目 `mise.toml` 默认 Node 22，可直接运行；mise 任务只是便捷封装：

```bash
mise run openspec-list          # 进行中的变更
mise run openspec-specs         # 现有能力规格
mise run openspec-validate      # 校验变更与规格
mise run openspec -- show <变更名>   # 看提案与 delta
mise run openspec -- view       # 仪表盘
```

全局装了 CLI 也能直接 `openspec list`。若遇到遥测相关报错，执行 `openspec config set telemetry.enabled false` 即可（已在本机关闭）。

## 技术栈

- 后端：Go 1.27 + Gin 1.12 + GORM 1.31 + SQLite (WAL 模式) + master 进程内内存会话存储（`pkg/auth.SessionStore`，不监听端口、不依赖外部中间件）+ gorilla/websocket + gRPC/protobuf
- 前端：`web-client/` 基于原型 `原型/` 的深色控制台（Vue 3.5 + Vite 5 + Element Plus + ECharts，Node 22；ESLint 9 + Vitest + Playwright 质量门禁），hash 路由、相对资源路径，登录与会话沿用 master 的 `/api/v1` 鉴权
- 外部二进制依赖：`upx`、`garble`、`Mangle`（压缩/混淆/PE 处理，http_bind_worker 编译后门时用）、`x86_64-w64-mingw32-gcc`（stager 交叉编译），由 `build/docker/Dockerfile` 的 `http_bind_worker` target 安装
- 鉴权：master 用进程内置会话存储存 token（AES-128-CBC 加密的 `{Username, Role, Sign}` JSON，Sign = MD5(Username+Role+timestamp)），master 侧自校验；令牌里的 `Role` 仅作展示，实际权限按当前角色实时解析（见下方「权限模型」）；内置五类 worker 无会话存储，其操作员面走 master 铸发的临时凭证（GrantOperatorAccess / CreateOperatorSession）本地校验；**进程间 RPC 只有一种凭据——每个节点自己的 16 位 access_key（key.txt）**：master 调 worker 带该节点的 access_key，worker 服务端只认这一个令牌，没有部署级共享令牌、没有双令牌；**登录失败 3 次后要求图片验证码**：失败计数按用户名累计（不掺调用方自报的 ip），验证码由 master 进程内签发与校验（`/api/v1/login/captcha`，一次性、3 分钟有效、不区分大小写），验证码不通过时口令根本不比对，验证码错误也不计入口令失败次数；状态只在 master 内存，重启即清空
- 进程间通讯**明文 gRPC，不加密**：没有进程间证书、没有 CA、没有部署级共享令牌。16 位 access_key 以 `Bearer` 形式明文过网，抓到一次流量即得该节点的完全控制权——因此 gRPC 管理端口默认只绑回环，跨机部署必须走内网 / VPN / SSH 隧道。控制台 https（`ssl.enabled`）与后门控制面 profile TLS 是另外两条链路，不受影响。详见 `docs/rpc-spec.md` §2.1

## master-worker 架构（现行）

见 `docs/rpc-spec.md`（RPC 通讯规范的正式说明，改协议必读）与 `cg.png`：

| 进程 | 入口 | 职责 | 端口 |
|---|---|---|---|
| master | `cmd/master` | 控制台 API、用户/鉴权域（唯一持有内置会话存储与用户库）、worker 台账（操作员添加节点）、按需 RPC 调度、文件直传编排（GrantTransfer / GrantOperatorAccess）、平台资源采样与仪表盘汇总 | `:8080` API（**不监听进程间 gRPC**） |
| http_bind_worker | `cmd/http_bind_worker` | http 监视器 worker：后门回连监听（控制面）、主机/任务队列/结果自治（待执行任务**节点级上限 50 条**，队列满拒绝并在主机执行日志留痕；控制台 `queue` 查队列、`queue cancel <任务ID>` 取消未执行任务）、**后门编译**（工具链在本机）、**流量塑形配置由部署者在本机配置里维护**（`config.json` 的 `profile` 段，**改配置需重启监听器**）。**不承载 PTY**（HTTP 轮询无实时通道） | `:27001` 监听 / `:7910` gRPC |
| pty_worker | `cmd/pty_worker` | 终端节点：承载超级终端会话中继——浏览器与被控端各自直连本节点的终端 WebSocket 端点，本节点把两条连接对接成双向管道（**字节流不经 master**）。会话凭证按会话铸发（后门侧 32 位 hex 会话密钥 + 操作员侧 token，各自单次使用、TTL 10 分钟） | `:27004` 数据面 / `:7930` gRPC |
| fileworker | `cmd/fileworker` | 文件管理 worker：七桶对象存储（含凭据本 cred 桶）、操作员数据面（临时凭证直连 `/api/v1/object`）、被控端数据面（一次性 token 直传）、**临时上传端点**（一次性 key + `curl`，面向只有 curl 的目标机）、元数据 | `:27002` 操作员 / `:27003` 数据面 / `:7920` gRPC |
| nc_worker | `cmd/nc_worker` | NC 节点（nc）：在部署配置的多个裸 TCP 端口接管 nc 反弹 shell，连接级主机记录 + 离线历史 + 备注；**反弹连接须带节点铸发的一次性接入凭据**（首行 `XVB1 <token>`），未带凭据的连接不被登记；操作员终端凭证单次使用、单主机单占用，浏览器直连本节点终端 WebSocket（**字节流不经 master**）；待接入预占可由凭证持有者显式释放（AI 中转挂载失败时 master 自动释放） | `:4444` 反弹（可多端口） / `:27005` 终端数据面 / `:7940` gRPC |
| proxy_worker | `cmd/proxy_worker` | 代理节点：统一管理多条转发，**部署期不再要求固定端口映射**——创建转发时由节点试绑探测推荐空闲端口、操作员可改，失焦即时校验；转发支持 `mode=port`（固定目标）/`mode=socks5`（RFC1928 动态目标，用户名=转发 ID、口令=客户端凭据）与三种出口（后门 / 节点本机 / 代理节点互联通道），后门凭 0xB5（六段）建控制隧道，外部客户端流量经加密数据 WS 到达目标（**字节流不经 master**）。**外部客户端须先凭独立的客户端凭据换一张绑定源 IP 的短期票据（或 SOCKS5 用户名口令）才能使用转发端口**——转发端口对公网开放，无鉴权时等同开放中继。不出网后门可经横向链路 `OPEN(connect)` 中继接入本节点（`transport=lateral`，支持多级） | `:27006` 控制/数据隧道 / `:7950` gRPC / 转发端口（节点推荐或操作员指定） |

**连接模型（核心）**：

- worker 启动时**不注册**、不产生任何指向 master 的启动 RPC，也**没有周期心跳**；worker 在 gRPC 监听就绪后于终端输出 16 位接入密钥。接入密钥是节点的全部控制权凭据，而 stdout 在容器里会进 docker logs、裸机上会进 journald——日志常被集中收集转发，凭据就此离开本机。设 `XT_HIDE_ACCESS_KEY=1` 即只提示 `key.txt` 路径、不打印密钥本体（默认仍打印，兼容既有运维流程）。
- 节点由操作员在 master 前端“节点管理”按 **IP、端口、16 位密钥**添加：master 现场拨号 `GetStatus` 鉴权并自动发现类型/名称/公开端点，落台账（`worker` 表，重启不丢）；节点死活按需拨号探活。移除节点后对端重启不会自动回册，需重新添加。
- master→worker 的每次业务调用**按需拨号、用完即关**，不缓存连接；master 与节点没能正常通信（传输层失败、密钥校验失败）时把 `last_error` 写回台账（前端据此显示离线原因）；**节点已应答的业务结果（如 `NOT_FOUND`）不算离线**——归属扫描里非属主节点回 `NOT_FOUND` 是正常应答，记成失败会把活着的节点误标成离线。
- 心跳热路径零 RPC：后门心跳、取任务、回结果全部在 http_bind_worker 进程内完成。
- http_bind_worker 编译产物推送 fileworker：**走数据面**——master 先向 fileworker 申请一次性推送凭据（`GrantTransfer` PUSH，绑定目标分区与元数据类别），把凭据与数据面地址随 GeneratePayload 请求下发（`push_grants`），http_bind_worker 凭据握手直传，传完凭据即失效；监听器节点**不持有** fileworker 的 access_key。

**五套 RPC 规范**（`sdk/proto/*.proto`，均由 master 编排调用）：

- `ListenerWorkerService`（监听器节点实现，**协议中立**）：GetStatus/ListHosts/**ListHostsPaged（可选方法，节点侧分页）**/GetHostInfo/RemoveHost/SetHostRemark/SendCommand/GetTaskResults/ClearTaskResults/GetFileDir/GetBuilderMenu/GeneratePayload/ModConfig/**ConsoleExec（可选方法，节点控制台：命令集由实现者经 `sdk/listenerworker.ConsoleProvider` 注册，`help` 由 SDK 固定渲染；业务失败不用 gRPC 错误码、节点侧限时先于调用方超时、输出 64KiB 截断、输出正文不落日志）**/**HostExec（可选方法，主机后门指令：`shell`/`execute`/`help` + 实现者扩展指令，整行由节点解析并翻译成至多一条任务；`sdk/listenerworker.HostCommandProvider`，业务失败不用 gRPC 错误码、节点侧限时 10s、输出 64KiB 截断、输出正文不落日志）**。内置实现是 http_bind_worker（台账 kind=`listener`，spec=`http/v1`）；第三方可自声明 `tcp/v1` 等协议——**master 不关心监听器与后门如何交互（协议/传输/加密/上线握手由实现者自定），只经本规范下发指令、管主机台账、取回结果**
- `PtyWorkerService`（pty_worker 实现）：GetStatus/CreateSession/CloseSession（预建会话并铸发双侧凭证；节点 access_key 绝不下发给被控端）
- `FileWorkerService`（fileworker 实现）：PutObject(stream)/GetObject(stream)/StatObject/DeleteObject/ListObjects/GetPluginMeta/ListFileMeta/DeleteFileMeta/RegisterFileMeta/GrantTransfer/GrantOperatorAccess/GrantCurlUpload/ListCurlUploads/RevokeCurlUpload/ProcessPlugin/PutCredential/ListCredentials/GetCredential/DelCredential/GetStatus（**平台级凭据本**：`cred` 桶 + `file_cred` 元数据表，四个可选方法，特征 `cred_store_v1`）
- `NcWorkerService`（nc_worker 实现）：GetStatus/ListHosts/SetHostRemark/CloseHost/RemoveHost/CreateOperatorSession（铸发一次性操作员凭证并预占主机）/ReleaseOperatorSession（待接入预占可由凭证持有者显式释放，挂载失败时 master 自动释放；裸 TCP 反弹连接与离线历史由本节点自治）/CreateAccessCredential（**可选**，铸发一次性反弹接入凭据）
- `ProxyWorkerService`（proxy_worker 实现）：GetStatus/CreateForward/CloseForward/RemoveForward/ListForwards/SetForwardRemark/GetForwardTask（铸发 16 位转发 key；控制/数据隧道与转发记录由本节点自治）/GetClientKey（**可选**，取回外部客户端凭据）+ 5 个 **可选** 新方法：ProbePort（推荐/校验监听端口）、ProbeForwardTarget（经 SOCKS5 转发探测目标）、CreateUpstreamLink/ListUpstreamLinks/RemoveUpstreamLink（代理节点互联通道）。`CreateForward`/`ForwardMsg` 新增 `mode`/`exit_mode`/`upstream_link_id`/`relay_transport`（additive）；旧节点回 UNIMPLEMENTED，master 按可选能力降级
- ~~`MasterService`（master 实现）~~ **已下线**（proto 与 `sdk/rpcclient/master.go` 一并删除，master 不再监听进程间 gRPC）：RegisterWorker 早已废弃，ValidateToken 需要部署级共享凭据才有资格调用 master，与「全局只有节点密钥」冲突；内置五类 worker 本就不调用
- worker gRPC 服务端**单令牌**：只认自身 access_key（master 调用时携带）；服务名不带版本号，worker 在 `GetStatus` 的 `WorkerStatus.spec` 中声明规范标识（内置 `http/v1` / `pty/v1` / `file/v1` / `nc/v1` / `proxy/v1`；第三方监听器节点自声明 `tcp/v1` 等协议标识），并在 `capability_json`（字段 10，additive）上报 AI 可读能力清单（见「MCP 接入面」）
- **可选新方法不升规范标识**：`NcWorkerService.ReleaseOperatorSession`（释放未挂载的待接入预占）与 `CreateAccessCredential`（铸发一次性反弹接入凭据）是新增方法，`nc/v1` 标识不变；旧 nc_worker 回 `UNIMPLEMENTED`，master 按「可选能力探测不污染节点离线原因」降级——不写台账离线原因、不改节点在线状态，旧节点免升级、免重新探活。

**worker SDK**（`sdk/`，独立 Go 模块 `xuantong/sdk`）：五类节点各一个包（`listenerworker` / `ptyworker` / `fileworker` / `ncworker` / `proxyworker`），底座 `sdk/workersdk`（配置读写、接入密钥、单令牌明文 gRPC 装配、meta_json、能力清单、菜单校验）。**beacon 开发契约层**（`sdk/beaconsdk` + `sdk/spec/beacon-development.md`）：面向第三方 **beacon（植入体）作者**——任务类型常量与逐类型内容解析、caps 注册表与拼装、结果信封（令牌回带/丢失回执）、HostInfo/进程 v2 模型、文件面帧协议与密文原语的逐字节副本（parity 由主仓 builder 测试守护）、最小文件面客户端 `FSClient`（HTTP）；配套 `sdk/examples/beacon-tcp` 与 `examples/listener-tcp` 成对示例（示例私有 TCP 行协议）。**插件开发 SDK**（`sdk/pluginsdk`）：面向第三方**插件作者**——统一的 `config.json` 模型（BOF / PE / ELF 共用，含 `category` 分类声明）、BOF 清单与 CS `bof_pack` 参数打包、插件分类目录与别名归一（权限提升/横向移动/凭据获取/权限维持/代理/其他）、架构别名归一、载荷（COFF / ELF / PE）头级校验、插件包打包（单一顶层目录 zip）；配套 `sdk/cmd/pluginbuild`（校验并出包、预览参数打包字节）、`sdk/cmd/bofcheck`（BOF 入口/Beacon 导入/回调类型黑盒预检）与 `sdk/pluginsdk/include/xuantong_beacon.h`（C 作者的 Beacon API 声明与 `BEACON_CALLBACK` 回调原型）。**插件包格式的事实来源只有这一份**：主仓的文件节点与 master 改引用 `xuantong/sdk/pluginsdk`，主仓不再保留 `pkg/bofmeta` / `pkg/pluginarch` / `pkg/bof`。平台侧的接受口径保持宽松（未知 `filetype` 仍按普通插件受理、`pluginname` 仍可不填、缺分类/未知分类按 `other` 受理），更严的校验只在作者侧出包前执行（`pluginbuild` 要求显式声明分类）。BOF 的 COFF 解析平移为 `sdk/bof`（全仓唯一一份，后门模板树的 `core/bof` 副本与它逐字节一致）。对外契约固定为 `sdk/spec/`：RPC 总则、五类服务逐方法规范、监听器插件加载（0xA8 不透明中转）与载荷生成（`builder-menu/v1`）标准；`sdk/spec/rpc-manifest.json` 从 proto 生成，`sdk/conformance` 在装配后校验方法集、`sdk/cmd/workercheck` 可对任意节点做黑盒合规检查。新 worker 实现对应 `Service` 并调用 `Run` 即可由操作员在前端添加接入 master；控制面 Gin 基座（Recovery + CORS + 未匹配路由伪装页）在主仓 `pkg/controlgin`，只有内置 worker 挂控制面 HTTP 路由，不随 SDK 分发。**AI 开发入口**（面向第三方开发者与其 AI agent）：`sdk/AGENTS.md`（强制先列「项目 + 功能包」菜单再开发）+ `sdk/ai/`（`catalog.json` 唯一事实来源、生成的 `menu.md`、9 个项目提示词、13 个功能包提示词、`master-contract.md` 无 master 源码时的行为摘要、`workflow.md` 协作模板）+ `sdk/cmd/sdkguide`（菜单/展示/校验，`-check` 校验路径、方法数与 24 个可选 RPC / 13 个 Feature 的菜单覆盖、menu 是否为最新）；改菜单只改 catalog 并跑 `sdkguide -write-menu`，`go test ./cmd/sdkguide` 随 `make check` 守护。

## Web UI（现行）

前端已按 `原型/` 重做为深色控制台（Vue 3.5 + Vite 5 + Element Plus + ECharts，ESLint 9 + Vitest + Playwright 质量门禁），入口 `/<console_path>/#/login`，管理员账号 `admin` 的初始口令随机生成、经引导文件交付（无公开默认口令）。登录页初始只有用户名与口令；同一账号连续 3 次口令错误后，服务端要求 6 位字母数字图片验证码（240×80 PNG，逐字符随机颜色/缩放/旋转/错切 + 全图波形扭曲 + 干扰曲线/直线/噪点/边框；一次性、3 分钟有效、不区分大小写，登录成功清零），服务端返回需要验证码后登录页才展示验证码行并自动取图。十个一级模块（侧栏与路由按权限点过滤，详见下方「权限模型」）：

| 路由 | 模块 | 主要数据来源 |
|---|---|---|
| `#/dashboard` | 仪表盘 | `POST /api/v1/c2/dashboard/overview` + `/c2/sysinfo` |
| `#/worker` | 节点管理 | `POST /c2/worker/list`（台账）、`/worker/add`、`/worker/probe`、`/worker/remove`、`/worker/console`（监听器节点控制台，要 `worker:danger`；行式终端弹窗，打开自动跑 `help`；旧节点回 UNIMPLEMENTED 时给降级提示；`console_v1` 特征仅作提示徽标，不作入口硬门槛） |
| `#/host` | 主机管理（受控主机 / NC 反弹主机 / 网络拓扑三 Tab） | 受控主机：`POST /c2/host/tree`（**会话树**，按入口根分页：直连根 + 内网子级 + 父级/技术/链路摘要）、`POST /c2/gethostinfo`（**平铺**，按主机分页）、`/setremark`、`/hostexit`、`/hostremove`；NC：`/c2/nc/hosts`、`/nc/setremark`、`/nc/close`、`/nc/remove`、`/nc/session`；网络拓扑：`POST /c2/topology/graph`（`host:view`，聚合主机 + 横向链路 + 投递终态，见下「主机管理「网络拓扑」Tab」） |
| `#/host/:id` | 主机详情 | `/c2/gethostinfobyid`、`/cmd`、`/getproc`、`/killproc`、`/inject`、`/clone`、`/gettasklog`、`/getfilelist`、`/uploadtohost`、`/downfileonhost`、`/delfileonhost`、`/createdir`、`/filelist`（节点存储取件） |
| `#/implant` | 后门生成器 | `/c2/builder/menu`、`/c2/builder/generate`（**唯一生成入口**）、`/getalltrojan`、`/deltrojan` |
| `#/file` | 文件管理 | `/c2/syncfilelist`、`/getallplugin`、`/getalltrojan`、`/filegrant`、`/plugininfo` 与对应删除接口、`/filelist`、`/fileinfo`、`/filedel`、`/curlkey/{create,list,revoke}`（临时上传凭证）、`/cred/{list,get,put,del}`（平台级凭据本，`get` 按需回显单条明文） |
| `#/proxy` | 代理管理（两 Tab：代理列表 / 拓扑编排） | `POST /c2/proxy/list`、`/c2/proxy/create`、`/c2/proxy/close`、`/c2/proxy/remove`、`/c2/proxy/setremark`、`/c2/proxy/redispatch`、`/c2/proxy/clientkey`、`/c2/proxy/port/recommend`、`/c2/proxy/port/check`、`/c2/proxy/probe`、`/c2/proxy/link/{list,create,remove}`、`/c2/proxy/top/{graph,plan/save,status,run,abort,restore}` |
| `#/log` | 执行日志 | `POST /user/optlog`（分页/筛选）、`POST /user/optlog/clear`（要 `log:danger`，清空留痕） |
| `#/mcp` | MCP 服务管理 | 页面按标签页分区（服务概览含调用统计 / 调用 Key / 审批与拦截 / 危险命令模式 / 接入指南），服务开关与四张统计卡常驻页签之上。接口：`POST /mcp/status`、`/mcp/stats`、`/mcp/setting`、`/mcp/key/{list,add,del}`、`/mcp/approval/{list,decide}`、`/mcp/danger/{list,builtin,add,del,save}`；服务开关与危险模式增删要 `mcp:danger`（清单正文只有 `mcp:danger` 可见，内置清单 `mcp:view` 即可读），审批要 `mcp:op`，调用统计要 `mcp:view` |
| `#/user` | 用户管理 | `POST /user/list`、`/user/add`、`/user/modusername`、`/user/modrole`、`/user/reset`、`/user/deluser`、`/user/roles`（要 `user:manage`） |
| `#/role` | 角色管理 | `POST /role/list`、`/role/add`、`/role/modperms`、`/role/del`、`/role/perms`（要 `role:manage`） |

- 节点类型按真实台账映射并归为五类展示：`listener` → 监听器节点（**协议中立**：内置实现走 HTTP 协议同时是后门编译节点，第三方可自声明 tcp/dns 等协议，按规范标识区分）、`nc` → NC 节点（接管裸 TCP 反弹，以规范标识 `nc/v1` 区分）、`pty` → 终端节点、`file` → 文件管理节点（规范标识 `file/v1`）、`proxy` → 代理节点（转发 / SOCKS5 / 互联通道，以 `proxy/v1` 区分）；前端不再出现虚构的 builder 类型，监听器节点与 NC 节点分别独立统计与筛选。
- **发布说明**：文件节点升级到支持临时上传凭证的版本后，需在「节点管理」点一次**探活**——台账里的 `spec` 与 `capability_json` 只在探活/添加时刷新（`internal/master/registry` 的 `applyStatus`）。不刷新的话 MCP 侧的新工具不会对老节点出现（fail-closed），控制台申请临时上传凭证也会提示「未升级」。**监听器节点升级到支持编译能力声明的版本后同样要点一次探活**：台账里的 `features`（`["builder_v1"]`）只在探活/添加时刷新，不刷新则「编译」徽标不出现。
- 节点列表只展示拨号地址、规范标识、版本、最后在线、备注与 `detail_json` 资源摘要，**不回显接入密钥**；添加节点只填 IP、gRPC 端口、16 位密钥与可选备注。控制台不展示也不透出塑形信息——塑形是监听器自己的本地配置。nc 节点详情额外展示 `shell_ports`（反弹监听端口）；proxy 节点详情额外展示 `forward_bind`、`forward_public_host` 与端口区间。
- **编译能力徽标**：监听器节点在 `meta_json.features` 里自述 `builder_v1`（Go 工具链可用且后门模板树存在，GetStatus 时现算）时，节点列表与后门生成器页的监听器下拉都显示「编译」徽标。徽标只是**提前提示**，不阻断生成——生成菜单（`GetBuilderMenu`）才是编译可用性的权威探测，缺工具链时给全禁用菜单与原因。节点升级后同样要点一次**探活**刷新 `features`。
- **后门生成器页按两个页签分区**：「载荷生成」（生成配置 + 参数说明 + 最近生成结果 + 可用监听器节点）与「生成历史」（后门产物列表，支持按样本名过滤与批量删除——需 `file:danger`，逐项删除并汇总成功/失败数）。**文件管理节点是两个页签的共同上下文**，放在页头工具条——生成页里它是产物落点、历史页里它是列表来源；页头按钮随页签切换（生成页「刷新菜单」、历史页「刷新记录」）。
- 主机管理「受控主机」Tab：默认**会话树**。master 的 `POST /c2/host/tree` 聚合所选监听器的 `ListHosts`（含 `HostInfoMsg.lateral`）与可选 `ListLateralLinks`，按**入口根**分页返回直连根与内网子级，附父级/根摘要、`entry`/`entry_addr`、投递技术与链路状态；关键字、在线状态、入口类型过滤与统计（台数 / 在线 / 离线 / 直连 / 内网 / 最大深度）都在服务端做，链路明细读取失败只降级展示、不写节点离线原因。**平铺**视图保留按主机分页（master 优先 `ListHostsPaged`，旧节点降级整表列举；`via` 过滤走整表列举），用于超大主机集合或快速扫 IP。会话树超过 1000 台返回截断标记，前端提示并自动切换平铺。**页面交互**：行操作收敛为「详情 + 更多」菜单（跳到父级 / 下线 / 删除主机），批量下线与批量删除只在勾选后出现的批量操作条里展示；备注点击进入编辑、回车/失焦保存，空白或未改动静默还原（不再弹警告、不再整表刷新）；支持 30s 自动刷新（正在编辑备注或页面隐藏时暂停、刷新后按 id 恢复勾选）、「清空筛选」一键复位、双击行打开主机详情；页头「刷新」按当前页签分发（受控主机 / NC 反弹主机 / 网络拓扑）。详见 `openspec/specs/lateral-movement/spec.md` 的「会话树聚合查询」。
- 主机管理「网络拓扑」Tab：**只读**的横向拓扑关系图，使用稳定的**分层树布局**（入口根在左、子级按深度右移、父级居中子级，非力导向）。master 的 `POST /c2/topology/graph`（`host:view`）并发聚合各监听器的 `ListHosts`（含横向元数据）+ `ListLateralLinks`（可选方法）+ 本机 `lateral_delivery` 投递台账，输出 nodes/edges/stats；**协议零改动**，节点侧无需配合。节点以**等距 3D 立体图标 + 颜色 + 文字**区分角色：图标 = 立体实体（直连=绿色等距显示器（底座 + 立柱 + 发光屏幕板）、内网=紫色等距服务器机柜（三层模块槽 + 指示灯）、孤儿内网=橙色机柜 + 脱落的虚线悬浮模块 + 断链虚线、投递目标伪节点=青色等距靶盘：同心环 + 立针 + **虚线外环**）+ 右上角 3D 状态角标（在线=高光 LED 球、离线=空心虚线玻璃圈、待接入=实心球 + 虚线外环）；实体按 2:1 dimetric 等距投影算出（顶面高光 / 左前正面 / 右前侧面三档面色 + 接地投影），再按角色放大并对齐画布中心，图标是前端内置常量拼出的内联 SVG，不依赖外部图片或图标字体，**离线只把基色换成灰色 `#5f6f85`、几何一字不改**；底部图例与顶部提示条用同一套图标缩略（20px），与图上节点一一对应。标签展示主机名、地址与 `直连`/`内网 Lx` 角色，地址未知时回落到链路入口地址。画布为**纯前端自绘 SVG/HTML**（分层树坐标 + 内联 3D 图标 + 三次贝塞尔边，带缩放/平移/适配视图），动画特效：active 链路常亮 + 呼吸底光 + 沿边移动的发光粒子（SMIL `animateMotion`，方向 = 投递方向）、pending 虚线「蚂蚁线」流动 + 慢速粒子、在线节点角色色呼吸光晕、待接入目标旋转虚线环、节点错峰入场、刷新时新增/上下线翻转节点闪烁提示；画布右下角「✦」可整体关闭动效（localStorage `xt_host_topology_motion` 记忆、默认尊重系统 `prefers-reduced-motion`），关闭后保留静态线型与状态图标。边按状态区分线型（active 实线 / pending 虚线 / closed·expired·orphaned 点线），并显示 `SMB · psexec` / `TCP · ssh` 等技术标签；工具栏提供「全部 / 仅直连 / 仅内网」聚焦（淡化非目标角色但保留位置）、本机主机定位搜索（按主机名/IP/账户/备注淡化非命中并居中首个命中，不重新请求）、直连/内网/最大深度统计、手动刷新 + 30s 周期自动刷新与最后刷新时间；悬停节点/链路给详情摘要卡片，点击主机节点跳详情，双击空白处适配视图，刷新失败保留上次成功画布并给出可读错误。节点不可达或未实现链路方法时跳过并注明，**不写台账离线原因**；规模超 500 节点时置截断标记并要求按监听器过滤（不返回半张图）。**第三方监听器实现 `LateralProvider` 即自动出现在拓扑图**（数据契约见 `sdk/spec/lateral-movement.md` 第 15 章）。
- 主机详情对内网主机（`lateral.parent_host_id` 非空）展示入口横幅：父级、根、深度、传输、方向、投递技术与链路状态，可一键跳到父级详情；侧栏「链路拓扑」按「监听器 → 父级 → 内网叶子」画路径。直连主机不显示该横幅。
- 主机管理「NC 反弹主机」Tab：下拉选择 nc 节点，列表展示反弹 IP:端口、监听端口、上线时间、备注、终端占用与在线状态；在线主机可打开 nc 终端/下线，离线记录可删除。终端由 master 铸发一次性凭证、浏览器直连 nc 节点；关闭弹窗只断开操作员，不终止反弹 shell。
- 仪表盘资源监控来自 master 的 Linux `/proc` 采样（`sdk/sysinfo`），5 秒刷新；任务统计只统计经 master 成功入队的任务，7 日趋势从上线后逐日积累，缺失日期以空档展示。
- 主机详情页有「超级终端」入口：选一个在线终端节点 → master 编排会话 → 浏览器凭操作员凭证直连该节点的终端端点（xterm 承载）。
- 执行日志：master 审计中间件记录全部变更操作（主机命令/文件、进程终止、**运行中插件终止 `plugin_kill`**、文件库收发、产物生成/删除、节点台账、用户与角色管理、登录/登出、PTY/NC 终端会话、NC 主机备注/下线/删除、代理转发创建/关闭/删除/备注/重新下发、危险命令模式增删改 `mcp_danger_add`/`mcp_danger_del`/`mcp_danger_save`、**凭据明文回显** `cred_get`），时间精确到秒、带操作人与来源 IP；只读查询不入日志（凭据明文回显是例外：它解封秘密，单独留痕）。全体操作员可按 `log:view` 查全局页，持有 `log:danger` 才能清空；口令、接入密钥、一次性 token、PTY/NC 会话凭证、代理转发 16 位 key 与 ws 地址绝不入日志。**监听器节点的任务日志（`c2_task_log.task_content`）落库前同样脱敏**：0xA5/0xA6/0xA8/0xA3/0xB4/0xB3/0xB5 的凭据段在库文件里是 `***`，原文只在内存队列（后门取任务走队列，不读库）；脱敏规则在共享包 `pkg/taskredact`，master 的展示脱敏与节点落库脱敏共用同一张表。
- 主机详情「主机执行日志」展示该主机全部任务类型（命令、投递/回传、目录、插件、终端、注入、克隆、终止等），支持全部/命令/文件/其他筛选；`0xA1`/`0xB2` 保留完整多行回显，`0xA5/0xA6/0xA8/0xA3/0xB3/0xB4/0xB5` 等任务的凭据/会话密钥/转发 key/路由/摘要由 master 摘要与 `task_content` 脱敏后再展示（0xA3/0xB4 只留 `PID xxx`）。
- 主机详情提供「加载插件」入口，按平台分派：在线 Windows x64 主机加载 BOF 或 `filetype=pe`（bof-pe：整 PE 映像内存加载，`caps` 含 `bof_pe_v1` 才可下发，Beacon API 经导出占位覆写/影子导入双路注入，见 `docs/plugin.md` §3.2），按插件 manifest 渲染 `i/s/z/Z/b` 表单并下发 0xA8；在线 Linux 主机加载 `filetype=elf` 插件，参数以字符串传入。**加载插件弹窗按「分类栏 + 清单」选取**：左栏为「全部」与六个标准分类（按当前平台过滤后的数量），右栏为当前分类的插件清单并支持按名称/说明/作者搜索；「全部」按分类分组展示，切换分类会清空与当前分类不一致的已选插件。**加载必须显式选择文件管理节点**（插件对象的取件来源，请求体 `fileworker`，MCP `file_node` 必填）；master 先校验节点能力、插件元数据、主机在线与平台、manifest 与参数包，再 `StatObject` 确认插件对象存在，最后才铸发绑定该对象的单次 PULL 凭据并下发——任一校验失败不铸凭据、不下发 0xA8，也不回落到「最早添加的文件节点」。插件对象保持登记时的 UUID key，不复制到中转分区。具备 `linux_memfd_v1` 的新 Linux 后门把插件读入内存经 `memfd_create` + `/proc/self/fd/3` 子进程执行、不落盘，旧后门仍落盘执行；失败（如 `vm.memfd_noexec`）明确回报且不回落落盘。插件任务按命令类完整多行回显，BOF 参数 base64 不出现在摘要/接口响应中。见 `docs/plugin.md`（平台侧语义）与 `sdk/spec/plugin-development.md`（开发侧规范）。
- **插件生命周期与治理**（后端侧，需重新编译部署后门才生效）：插件**不设固定执行上限**——BOF 入口、异步回调（原 60 秒窗口）与 Linux 插件子进程（原 300 秒）均运行到自然结束，或被操作员经 0xAB `kill|<编号>` 终止；输出上限保留（Linux stdout/stderr 各 512 KiB，Windows 落盘插件同值，超出丢弃并追加截断提示）。新任务类型 **0xAB 插件治理**（caps `plugin_ctl_v1`）：`list` 列出运行中插件（JSON：编号/类型/入口或执行方式/启动时间/阶段/已收输出），`kill` 终止指定编号；后门维护运行中插件登记表（单调编号、重启归零），被杀插件的原 0xA8 结果回带已收集输出与终止说明，正常结果附「（插件编号 #N）」。终止语义：Windows 入口阶段**尽力 `TerminateThread`**（失败回落放弃等待；被终止线程持有的系统锁不释放，极端场景需重启后门）、异步回调阶段只能使会话过期（BOF 自建线程可能继续运行至后门退出，已知限制）；Linux 按插件进程组 `SIGKILL`。Windows BOF/PE 单会话位保留（长跑期间新 BOF/PE 任务回报「另一个 BOF 正在执行」，kill 释放后可继续）；Linux 可并发多个插件。操作面见 `docs/plugin.md` 与 `sdk/spec/beacon-development.md` §3.5。Linux 后门执行前按插件 ELF 头的 `e_machine` 与自身 `runtime.GOARCH` 比对，不符回报「插件架构(x)与目标主机(y)不符」，master 侧另有「插件声明架构 vs 主机 cpu」的前置比对（插件元数据 `extra` 第 7 段，未声明则跳过；第 8 段是插件分类）；Windows 非 BOF（exe）插件仍落盘执行，但落在后端临时目录、文件名 `crypto/rand` 生成、建文件独占、失败也清理。
- 主机详情提供「运行中插件」入口（与「加载插件」并列）：弹窗打开即下发 0xAB `list`、轮询任务日志渲染运行中插件表（编号/类型/入口或执行方式/启动时间/阶段/已收输出），行为 `host:danger` 的操作员可对行内插件「终止」（`POST /c2/plugin/list|kill`，后者审计 `plugin_kill`）；入口按 `caps` 含 `plugin_ctl_v1` 与主机在线门控，旧后门禁用并提示重编译。插件不限时运行，长跑 BOF/键击/截图插件由该面板观测与终止。
- 主机详情提供「进程浏览器」入口：**列表 / 进程树双视图**（v2 快照默认进树视图——按 PPID 建树、孤儿 PPID 为根、环保护；后门进程（`current_process`）及其祖先链高亮并自动展开；树模式搜索保留命中项的祖先链；旧格式快照无 PPID，树视图禁用并说明原因。树视图是观察视图，注入/克隆/终止等行级操作留在列表视图）；全宽弹窗展示最近一次进程快照（PID/PPID/名称/用户/架构/会话/路径），支持搜索、排序与手动刷新；行内为持有 `host:danger` 的操作员提供注入 Shellcode（0xB4，注入到该 PID 进程内）、进程克隆（0xA3，以该 PID 的映像克隆新进程并注入）与终止进程（0xAA）；**注入与克隆先弹「文件管理节点选择」对话框**（复用 `NodeSelect` 的 `kind="file"`，离线节点不可选、默认选中在线节点），选定产物落点后才下发，受理后提示结果去看主机执行日志与主机任务日志。**操作列只渲染本主机平台与后门能力支持的项**（Linux 主机不出现注入/克隆，缺对应 caps 的项不出现），行级不可用（后门自身 PID、Windows PID 4、Linux PID 1）保持置灰；被隐藏的项在弹窗顶部提示条里列明原因。进程列表复用 0xA2：新后门经 `proc_list_v2` 回报 v2 JSON，旧后门仅显示 PID/名称；注入要求 `proc_inject_v1`、克隆要求 `proc_clone_v1`、终止要求 `proc_kill_v1`，自身 PID 与 Windows 0/4、Linux 1 禁止。worker 双写 `c2_hostinfo.process`（旧格式）/`process_json`（v2 原文）/`process_at`（Unix 毫秒），旧 master/前端仍可按旧格式展示。
- 代理管理页分「代理列表」与「拓扑编排」两个 Tab。代理列表页：默认「全部代理节点」聚合视图（可切单节点）、状态筛选（含「端口异常」`bind_error`）、搜索、统计、表格（状态 / 访问入口 / 通向 / 主机 / 连接与流量 / 备注 / 操作；创建时间、最近错误与转发标识在行内详情）、页面可见时静默自动刷新（关闭/删除后当前页空了会回退到最后一页）；行操作「连接方式」（经审计取回凭据后展示可复制命令与票据约束；`bind_error`/`closed` 在面板里给对应原因与处理建议）、「测试连通」（`/c2/proxy/probe`，只读）、「更多」（诊断 / 重新下发 / 复制为新代理 / 关闭 / 删除）；状态带白话解释，「诊断」只读组合主机状态与 0xB5 任务结果给出「为什么还在等待主机接入」的结论。「新建代理」弹窗按四个场景组织（进入主机内网 / 访问指定服务 / 代理节点直出 / 多节点级联），主机为全部在线主机按监听器分组的一次选择并按后门能力置灰，端口自动**推荐空闲端口**与失焦即时校验保留，高级项可覆盖出口与传输方式。列表不回显 16 位转发 key 与控制 WS 地址；外部客户端凭据只在创建响应与「连接方式」面板出现。拓扑编排页：左侧操作面板（选代理节点 → 勾选待建主机 → 可选连通性验证 源→目标:端口 → 开始建立），右侧 3D 等距图标画布展示代理节点 / 已建代理主机（本地 IP、出口 IP、监听口、状态）/ 横向下级主机与链路动画，拖入、拖线与删除保留为高级编辑；**连接线动效** = 活跃/执行中/横向边的流动虚线 + 沿贝塞尔路径移动的发光粒子（方向即流量方向），画布右上角「✦」可关闭动效（localStorage 记忆）并尊重系统 `prefers-reduced-motion`；页签隐藏时挂载会先按兜底视口 fit，拿到真实尺寸后自动重新适配避免节点被裁。编排操作：单在线代理节点自动选中、多节点默认总览并提供快捷选择，选择会记忆；有未保存改动时切节点/刷新先确认；勾选的待建主机会铺在已有真实拓扑下方（不遮挡代理节点卡片）；选中计划验证边后工具条可直接改 `host:port` 探测目标；「开始建立」前校验空画布与非法探测目标。保存草稿、开始建立（串行建链 + 逐边探测，失败边变红并终止，可终止/撤销本次改动，执行期锁定）。节点级联（原「互联通道」）在列表页「高级」下拉里管理。主机详情有「建立代理」入口（要 `proxy:danger`），跳回本页并预选该主机。TOP 接口见 `/c2/proxy/top/*` 与 `proxy_top_plan` 表。
- 响应式断点：`< 992px` 侧栏改为抽屉（导航栏按钮开合、遮罩/Esc 关闭）、表格收起次要列、日志改卡片列表；`< 1280px` 表格精简次级信息、弹窗/抽屉跟随视口。断点由 `web-client/src/layout/index.vue` 监听 resize 后写入 Vuex 的 `mobile` / `tablet`，页面统一用 `web-client/src/mixins/responsive.js` 的 `isMobile` / `isTablet` 判断，不要在各页面重复绑定 resize。
- 文件管理页按**三个页签**分区：「文件对象」（回传文件/文件存储/插件/后门产物四个桶 + 右侧节点信息、存储占用、本次操作）、**「curl 上传凭证」**、**「凭据本」**。**文件管理节点是三个页签的共同上下文**，放在页头工具条；页头刷新按钮按当前页签刷新对应数据（对象列表 / 临时上传凭证 / 凭据本）。凭据本与 curl 凭证**不再是桶**——桶切换项里只有四个对象分区。插件分区展示**分类列**（中文名 + 规范 ID 对应色）并支持按六个标准分类筛选；分类筛选与关键字过滤叠加，标题计数反映过滤结果。文件对象的**四个分区都提供批量删除**（需 `file:danger`，勾选当前页条目后二次确认，按分区走各自删除接口，单项失败不中断其余项并汇总成功/失败数；切换分区、翻页、过滤、刷新或切换节点后清空勾选），后门生成器的「生成历史」同样支持批量删除。
- 文件管理页「凭据本」页签（要 `host:view` 看、`host:danger` 录/删/看明文）：列出平台级凭据本条目（用户名/类型/凭据材料/备注/使用次数/最近使用/创建人；**该页签无「文件名」列**——凭据不是文件对象），新增与替换按 kind（`pw`/`hash`/`sshkey`）切换输入形态（口令框 / 哈希框 / 多行私钥文本域）；支持**批量删除**（需 `host:danger`，二次确认后逐项删除并汇总成功/失败数，过滤或刷新后清空勾选）。**明文按需回显**：列表只带元数据，操作员点「明文」才经 `POST /c2/cred/get`（需 `host:danger`）取回单条明文——master 不落库不缓存、页面刷新即失效，动作写审计 `cred_get`（只记 id/用户名/节点名，明文正文不入日志）；回显复用既有 `GetCredential` 通道，因此 use_count 与 last_used_at 同步更新、节点侧照旧审计读取。该页签不提供下载/上传/批量下载等任何对象级操作。MCP 面同样可按需取回单条明文：工具 `file.cred.get`（需 `host:danger`，风险档 **normal**——直接执行、不走审批队列，否则工具结果会写进 `mcp_approval.result_json` 让明文落库），明文只在工具结果里出现一次，审计只记 id/节点名；工具**可见性**取决于文件节点能力清单是否声明 `file.cred.get`（文件节点升级到含该声明的版本并在节点管理**探活一次**后才出现，老节点按自述清单判定、fail-closed）。横向投递对话框的凭据本选取数据源是**所选文件节点**（节点未声明 `cred_store_v1` 时降级提示，内联即用即弃的凭据输入仍可用）。
- 文件管理页「curl 上传凭证」页签（要 `file:op`）：为「只有 curl 的目标机」申请一把 32 位十六进制一次性凭证（16 字节），弹窗里**一次性回显**凭证与可直接执行的 curl 命令（含一条把凭证放请求头 `X-VB-Curl-Key` 的变体，凭证不进命令历史）；页面表格列出存活的凭证（**只显示标识、申请人、剩余有效期与状态，永不回显凭证本体**）并支持撤销。该页签与「回传文件」列表互不耦合——curl 上传产出的是标准 `file_sync` 行，下载/删除/投递照常。
- 已迁移：用户管理（含改角色、重置口令、初始口令一次性回显）与角色管理（按模块分组的权限矩阵）两页在 `#/user`、`#/role`。未迁移的旧页面：登录日志、执行程序、压缩/重命名、云函数配置。文件页按桶展示，不提供目录树/新建文件夹；「文件存储」分区（file 桶）可上传任意文件，作为投递到主机的取件库。
- 前端构建：`cd web-client && npm run build`（Vite，Node 22），产物 `web-client/dist`；`./build.sh frontend` 会把它同步到 `internal/master/webui/dist`，编译 master 时由 `go:embed` 嵌进二进制（控制台不再从磁盘目录读资源）；开发 `npm run dev`（:9528，`/api/v1` 代理到 `http://localhost:8080`，vite 代理 `secure:false`，本机临时给 master 开加密时也能代理）。
- 前端质量门禁：`npm run lint`（ESLint 9 flat config + eslint-plugin-vue，Vue 2 残留写法为 error）、`npm run test`（Vitest + jsdom，纯函数单测与 `@vue/test-utils` 组件测试）、`npm run test:e2e`（构建后由 Playwright 启动 `vite preview`，用 `page.route` 拦截 `/api/v1/**`，不依赖 master/worker）。e2e 默认用本机 Chrome（`E2E_CHANNEL=msedge` 可换），无 Chrome 时先 `npx playwright install chromium` 并清空 `E2E_CHANNEL`。改前端后至少跑 `npm run lint && npm run test`，涉及路由/权限/表单交互再跑 `npm run test:e2e`。

## 权限模型（RBAC）

master 控制台采用**自定义角色** + 「模块 × 档位」权限点模型。权限点目录是**代码事实**（`pkg/perm/perm.go`，不依赖数据库），共 **23 个权限点、10 个模块**：

| 模块 | 权限点 | 含义 |
|---|---|---|
| 仪表盘 | `dashboard:view` | 查看仪表盘 |
| 节点管理 | `worker:view` / `worker:op` / `worker:danger` | 查看节点与平台配置 / 修改平台配置（服务器地址、云函数）/ 添加与移除节点、监听器节点控制台命令 |
| 主机管理 | `host:view` / `host:op` / `host:danger` | 查看主机、进程与任务日志 / 主机常规操作（命令、文件、终端、插件）/ 主机危险操作（终止进程、注入 Shellcode、进程克隆、清任务日志、移除主机） |
| 后门生成器 | `implant:view` / `implant:op` / `implant:danger` | 查看生成器与产物 / 生成常规载荷 / 生成敏感载荷（shellcode、stager、linux loader） |
| 文件管理 | `file:view` / `file:op` / `file:danger` | 查看文件与元数据 / 文件收发与直传凭证 / 删除元数据与后门产物 |
| 代理管理 | `proxy:view` / `proxy:op` / `proxy:danger` | 查看转发 / 备注与关闭 / 创建、移除与重新下发转发 |
| 执行日志 | `log:view` / `log:danger` | 查看执行日志 / 清空执行日志 |
| MCP 服务 | `mcp:view` / `mcp:op` / `mcp:danger` | 查看服务状态、拦截记录与内置危险模式 / 处理危险操作审批 / 服务开关、调用 key 与危险命令模式管理 |
| 用户管理 | `user:manage` | 用户增删改与登录日志（管理面单档） |
| 角色管理 | `role:manage` | 角色增删改与权限点目录（管理面单档） |

业务模块分 `view`/`op`/`danger` 三档，用户与角色两个管理面用单档 `manage`。全量权限用通配符 `*` 表示（仅内置 admin 使用，展开为完整目录）。

**内置角色**（`builtin=1`，**不可改权限、不可删除**，防自锁）：

| 角色 | 权限集 |
|---|---|
| `admin` | `*`（全部 23 点） |
| `operator` | 各业务模块的 `view` + `op`（14 点），不含 user/role 的 `manage` 与 `mcp:danger` |
| `observer` | 各业务模块的 `view`（8 点） |

存量库迁移：旧角色名 `user` 的账号一次性改为 `operator`（`pkg/model/init.go` 的 `Init_db`，幂等）。

**判定规则**：

- 路由在 `internal/master/console.go` 注册时由 `permPost` 声明所需权限点，判定统一走中间件 `PermGuard`（不在各 handler 内各写各的）。启动期 `AuditPermRoutes` 自检：受保护路由漏声明、或声明了目录中不存在的权限点 → master 拒绝启动。
- **受保护路由必须挂在带 `tokens.Middleware` 的分组下**（`v1` 分组只挂了审计中间件，不带会话中间件）。挂在没有会话中间件的分组上时，`PermGuard` 取不到登录身份，任何账号——包括 admin——都会被判成「权限不足」（业务码 403）。不在 `/c2` 分组下的路由用 `v1.Group("", tokens.Middleware)` 注册，路径与鉴权都不变。回归测试见 `internal/master/console_auth_test.go`。
- **实时解析、即时生效**：每次请求按账号**当前**角色查库解析权限点（角色的权限集走进程内缓存，角色变更时失效）；令牌结构与签名不变，令牌里的 `Role` 退化为展示值。改角色或改权限后，操作员**下一次请求**即按新权限判定，无需重新登录。
- **fail-closed**：角色记录缺失或权限集不可解析 → 权限按**空集**处理并记系统日志，绝不回落成高权限默认角色。
- **403 与 401 区分**：权限不足返回 HTTP 200 + 业务码 **403**；未认证返回业务码 **401**。前端收到 403 只提示、**不清令牌、不跳登录页**。
- 前端：路由 `meta.perm` + 守卫拦截，侧栏按 `view` 权限过滤，页面内操作入口按对应档位决定可用与否（`web-client/src/store/index.js` 的 `hasPerm` getter）。

**角色与用户接口**：`POST /api/v1/role/{list,add,modperms,del,perms}`（要 `role:manage`），`/role/perms` 返回权限点目录供前端渲染矩阵；`POST /api/v1/user/roles` 返回角色下拉（要 `user:manage`）。内置角色不可改删；删除角色前检查是否仍被用户引用，在用则拒绝；角色新建/改权限/删除写执行日志（`role_add`/`role_mod`/`role_del`）。

**操作员直传的权限复核**：master 按权限点预过滤后向 fileworker 申请临时凭证，并把解析出的权限点清单写进 `GrantOperatorAccessReq.capabilities`（字段 8），`use_capabilities`（字段 9）标记是否按清单判定；worker 侧 `operatorPolicy` 独立复核——sync/temp/file 需 `file:op`，plugin PULL 需 `file:op`、PUSH 需 `file:danger`，trojan/shellcode PULL 需 `implant:danger`。`use_capabilities=false` 时回落旧的按角色判定（兼容旧 master）。详见 `docs/rpc-spec.md` §6.6。

## MCP 接入面（AI 工具调用）

master 在同一控制台 HTTP 服务上暴露 `POST /mcp`（`/api/v1` 之外，无状态 MCP Streamable HTTP / JSON-RPC 2.0：`initialize` / `ping` / `tools/list` / `tools/call`；通知返回 202，GET 返回 405）。**不引 MCP SDK**（Go 1.20 + vendor），协议层手写。工具目录由 master 内置注册表（`internal/master/mcp/catalog.go` + `internal/master/api/mcp_exec.go`）与节点自述能力清单共同组装，执行器复用控制台既有 handler，不另写一套编排。工具共 129 个（按注册 id 去重：`internal/master/api/mcp_tools_*.go` + `internal/master/mcp/server.go` 构造期注册的两个 `mcp.approval.*`），对应 `internal/master/console.go` 的 127 条 `permPost` 受保护路由（路由与工具并非一一对应：数条路由共享一个工具）；新增的 `/c2/host/tree` 与 `/c2/plugin/categories` 是控制台只读视图，不注册 MCP 工具。完整路由 → 工具映射见 `docs/mcp-tools.md`。

- **工具面**：平台/节点（`platform.*`、`worker.*`）、受控主机（`host.*`）、文件对象（`file.*`、`host.file.*`，含临时上传凭证 `file.curlkey.*` 与**平台级凭据本 `file.cred.*`**——`file.cred.get` 按需回显单条明文，需 `host:danger`、风险档 normal 直接执行不进审批队列）、插件（`plugin.*`）、后门生成器（`implant.*`）、NC 反弹主机（`nc.host.*`）、代理管理（`proxy.forward.*` / `proxy.port.*` / `proxy.link.*` / `proxy.top.*`）、超级终端（`host.terminal.open`）、**AI 终端中转（`host.terminal.relay.*` / `nc.relay.*`）**、执行日志（`log.*`）、用户与角色（`user.*` / `role.*`）、MCP 自身（`mcp.*`）。旧 `getendpoints`/`getresources` 由 `platform.worker.list` 的 `kind=listener|file` 覆盖，不注册重复工具。
- **能力清单**：`WorkerStatus.capability_json`（字段 10，additive）承载 `xt-caps/v1` 文档（操作 id、标题、AI 可读描述、参数 schema、风险档 `safe/normal/dangerous`）。五类 worker 的内置清单是 `sdk/workersdk/capability.go` 的编译期常量，**五类都声明各自的业务操作**（pty/nc/proxy 不再是空清单）；旧 worker 自述为空时 master 回落同类型内置清单，同 spec 时取并集。参数类型允许 `object`（自由结构提示，不递归校验，用于 BOF 参数）。台账 `worker.capability_json` 在添加/探活时校验后落库，校验失败只记日志、不拒绝节点。
- **鉴权**：`Authorization: Bearer <16 位 MCP key>`。key 在控制台「MCP 服务管理」创建，**绑定创建者账号**（无法改绑），按该账号当前角色实时解析权限（fail-closed）；明文只在创建响应回显一次，落库为 `secure_key` 加密密文，列表与日志绝不回显。账号删除时其名下 key 自动禁用。服务总开关关闭时 `initialize`/`tools/*` 一律拒绝。
- **危险操作审批**：风险档 `dangerous` 只用于**不可逆/破坏性**操作（删主机文件、移除主机、删文件库/产物、终止进程、**终止运行中插件**、注入、进程克隆、清日志、删除用户/角色、移除节点、关闭 MCP 服务等）。这类工具不直接执行：master 落一条 `pending` 审批记录并返回 `approval_id`，AI 用内置工具 `mcp.approval.status` 轮询；操作员在 `#/mcp` 批准/拒绝，TTL 默认 600 秒（可配）超时自动过期。批准用 `WHERE status='pending'` 的 CAS 保证只执行一次；审批人须同时持有 `mcp:op` 与**该操作对应的业务权限点**。记录持久化在 `mcp_approval`，重启不丢。**MCP 面只提供撤回**：`mcp.approval.decide` 只接受 `reject` 且限本 key 记录，批准必须由操作员在控制台完成（防止 AI 自批自己发起的危险操作）。创建用户/key、重置口令、创建转发、加载插件等追加型操作是 `normal`，直接执行，避免把一次性凭证持久化进审批结果。
- **审计与凭证**：MCP 工具调用、拦截、批准/拒绝、key 增删、服务开关与危险模式增删改都写 `user_opt_log`（动作 `mcp_tool_call` / `mcp_intercept` / `mcp_approve` / `mcp_reject` / `mcp_key_add` / `mcp_key_del` / `mcp_service_toggle` / `mcp_danger_add` / `mcp_danger_del` / `mcp_danger_save`），操作人为 key 绑定账号；key、token、会话凭证、初始口令、终端凭证与 BOF 参数正文绝不入日志；`user.list` 剔除 `password` 密文。
- **按次危险判定**：`mcp.Op.RiskCheck` 让命令类工具逐次判档——参数校验通过后、执行前判定，命中即走同一条拦截路径（落 `pending` 审批记录、返回 `approval_id`、计一次拦截），未命中直接执行。接判定的工具：`host.cmd`、`host.command`（仅 `shell`/`execute` 载荷）、`host.terminal.relay.exec`、`nc.relay.exec`、`worker.console.exec`。危险命令模式 = **内置清单**（`internal/master/api/execrisk.go`，Linux/Windows 双侧不可逆模式，按 shell 分隔符逐段判定并剥离 sudo/env 等包装词，避免 `cat shutdown.txt` 类误伤）+ **控制台追加清单**（`mcp_setting.danger_patterns` JSON 数组；`#/mcp` 的「危险命令模式」页签以清单形式逐条管理，要 `mcp:danger`；非法正则/条数超限/单条过长一律拒绝保存）。追加清单只扩大拦截范围，不能关闭内置清单；判定异常一律 fail-closed（拒绝调用、不建审批）。**批准后不再重新判定**。审批表 `mcp_approval` 存两份参数：`args_json`（脱敏摘要，512 字符截断）与 `args_exec_json`（完整业务参数，**凭证类字段一律掩码**）——**批准后按 `args_exec_json` 忠实重放**，长命令不会被截断后执行（旧记录回落 `args_json`）；`#/mcp` 审批详情同时展示两段。凭证类字段的真实值**只保存在 master 进程内存**（按 approval_id 索引，拒绝 / 超时 / 执行后立即清除），批准时用它补齐参数后重放；master 重启等导致内存值缺失时 fail-closed（不执行、记录原因、提示重新发起），绝不用掩码占位符顶替执行。
- **危险模式清单按条管理**：`/api/v1/mcp/danger/{list,builtin,add,del,save}` —— `list`（要 `mcp:danger`）返回追加清单（逐条带正则校验结论）与内置清单（只读），`builtin`（要 `mcp:view`）只返回内置清单，`add`/`del` 按条增删、`save` 整表覆盖；按条增删由服务端在事务里读出既有清单再变更并写回（DSN 的 `_txlock=immediate` 使并发改动串行化，不会后写覆盖先写）。`/mcp/status` 只回条数、不回清单正文（清单正文只有 `mcp:danger` 可见）。清空清单（既有清单非空 + 提交空数组）需显式 `confirm_clear`，防升级后残留的旧页面按旧逻辑提交空清单把规则悄悄抹掉。清单损坏时按条增删 fail-closed 拒绝，`save` 是修复通道；改规则写独立审计动作 `mcp_danger_add`/`mcp_danger_del`/`mcp_danger_save`（不再记成服务开关）。MCP 工具侧只读入口是 `mcp.danger.list`（AI 用 `mcp.setting` 整表覆盖前先读现状）。
- **AI 终端中转**（`internal/master/termrelay`）：`host.terminal.open` / `nc.host.session` 只回一次性终端凭证与 ws 地址，浏览器能凭它直连节点，纯 HTTP 的 AI 客户端持不住 WebSocket——中转由 master 自己持凭证直连 pty/nc 节点的终端端点（`?type=c&key=<token>`，操作员侧协议），把会话变成 `open → exec → read → close → list` 五个工具（pty 与 nc 各一组）。**AI 路径的终端字节流经过 master**（AI 侧固有属性），浏览器路径不变（仍直连节点、字节流不经 master）。凭证只存 master 进程内存：不回工具结果、不进日志与审批记录；调用方只拿 `relay_id`，且必须持发起该中转的那把 key 才能用。中转规模上限单 key 4 条、全进程 32 条，空闲 20 分钟回收，master 重启后 `relay_id` 全部失效。pty 中转先建会话再等后门接入 0xB3，输出可能晚到；nc 中转挂载即回放 scrollback 并遵守单占用（人工操作员在位时 AI 取不到占用）。
- **调用统计**：MCP 服务在 `tools/call` 判定出终态时把计数写入 `mcp_call_stat`（按「日期 × 操作 id」累计成功 / 失败 / 被拦截），控制台「MCP 服务管理」页的调用统计区块展示总调用数、成功率、按天趋势与按工具明细（`POST /api/v1/mcp/stats`，要 `mcp:view`）。口径：执行成功记成功；参数非法 / 权限不足 / 所需节点不可用 / 执行出错记失败；危险操作创建审批记录后记**被拦截**（工具尚未执行，既不算成功也不算失败，其真实结果看审批记录）；未命中注册表的工具名不计数。计数独立于执行日志，日志被清空不影响统计。

## 开发与构建命令

优先用 `mise run`（未装 mise 时执行等价原生命令即可）：

```bash
mise install                  # go 1.20.14 + node 22
mise run install              # go mod download && cd web-client && npm install

# master 与五类 worker（各自读本地配置；worker 首启自动生成配置与 key.txt）
mise run backend-master       # go run ./cmd/master
mise run backend-http-bind-worker       # go run ./cmd/http_bind_worker
mise run backend-pty-worker       # go run ./cmd/pty_worker
mise run backend-fileworker   # go run ./cmd/fileworker
mise run backend-nc-worker    # go run ./cmd/nc_worker
mise run backend-proxy-worker # go run ./cmd/proxy_worker
mise run frontend             # cd web-client && npm run dev（:9528）
mise run lint-frontend        # cd web-client && npm run lint
mise run test-frontend        # cd web-client && npm run test（Vitest 单元 + 组件）
mise run test-frontend-e2e    # cd web-client && npm run test:e2e（Playwright，API 夹具）

mise run build-master         # 单进程快速编译（产物 build/dist/bin/）
mise run build                # = ./build.sh，容器内编译六个节点镜像（宿主机只需 Docker）
mise run docker-up            # = ./build.sh up，构建并后台启动
mise run release              # = ./build.sh release，单文件交付包（内含每节点 zip + SDK.zip）

# 所有构建命令都支持按节点选择：master / http / pty / file / nc / proxy，缺省全部
./build.sh nodes              # 节点短名、别名、二进制、compose 服务一览
./build.sh                    # 构建六个节点镜像（compose 多阶段构建，ubuntu:22.04）
./build.sh docker master http # 只构建指定节点镜像
./build.sh up|stop|restart|down|ps|logs [节点...]   # 容器生命周期（XT_PUBLIC_HOST 指定对外地址）
./build.sh backend master http -j 2   # 只编译选中节点（--trimpath 与镜像构建一致）
./build.sh release master http        # 前端(含 master 时)+后端+打包；只发选中节点
./build.sh release --version v1.2.0   # 交付包名与包内清单版本都改成 v1.2.0
./build.sh package -n master -o /tmp/rel   # 只打包（-o/节点选择同上）
./build.sh frontend|clean             # 分步执行 / 清理
```

节点选择也可用 `-n master,http`、`-a`，或环境变量 `XT_NODES=master,http`（命令行优先）。**缺省打包形态是单文件交付包** `build/dist/xuantong_release_v1.0.0.zip`（解压得到同名交付目录）：目录内每个节点一个 zip（`master.zip`、`http_bind_worker.zip`…）+ `SDK.zip` + **DSH 插件包**（只交付 `dsh-xuantong-<ver>.zip` 解压即用一种形态，`package.sh` 现场跑 `dsh-plugin-xuantong` 的 `npm run pack`，npm tgz 只留在插件本地 dist、不随发版，与节点选择无关，`--no-dsh-plugin` 可跳过）+ `README.md`（逐个包作用说明）+ `SHA256SUMS.txt`（覆盖目录内全部 zip）。**包根即安装根**：worker 包根是 `package.json` + `install.sh` + `config.json` + 二进制 + systemd 单元模板 + `install-systemd.sh`（监听器节点另有 `beacons/`、`tools/`），master 包与 SDK 包不带 `install.sh`。包内 `config.json` 是**无密钥初始配置模板**（六个密钥字段留空，目标机安装/首启时生成），`package.sh` 在打包期用这一版二进制对每份模板跑一次 `--init` 自证字段有效。**节点服务由 systemd 托管**：每个包带该节点的单元模板（`deploy/systemd/<二进制名>.service`）与单元安装器（`deploy/install-systemd.sh`），单元内容在目标机上由安装器渲染生成，仓库 `deploy/systemd/` 里的那份是唯一来源。旧的 `--combined`/`--split` 形态已删除。

**控制台前端内嵌进 master 二进制**（`go:embed`，见 `internal/master/webui`）：发版包与镜像都不再单独带前端目录，升级只换二进制，不会出现"二进制与磁盘产物版本错位"。构建顺序固定为 `frontend` → `backend master`：前端产物先同步到 `internal/master/webui/dist`，再由 `go:embed` 嵌进二进制；`backend.sh` 在该目录缺 `index.html` 时直接拒绝编译 master。

构建素材与脚本全在 `build/`（`tools/` 放 go.tar.gz/upx/garble/Mangle，`docker/` 放多阶段 Dockerfile、compose 与 master 容器入口，`scripts/` 放构建脚本与 `install-worker.sh`，`release/` 放交付物模板（master 的 `README.md`、交付说明、五份 worker 初始配置模板）），细节见 `build/README.md`。Docker 构建上下文是仓库根目录，由 `.dockerignore` 裁剪。

单机调试起多个进程时启动顺序无关；worker 启动后终端会输出 16 位接入密钥，需在 master 前端添加节点后才可被调用。

## 配置

**统一配置约定（每进程一目录、一份 `config.json`）**：六个进程各自在自己的目录里持有一份名为 `config.json` 的配置，字段名与旧版逐一相同（**schema 不变**）。启动只需 `-c config.json`（`--config` 等价，缺省 `./config.json`）。相对路径仍相对**工作目录**解析，因此进程的启动工作目录必须是它自己的目录（systemd `WorkingDirectory=`、Docker `WORKDIR=/data` 都已如此）。

```
/opt/xt/master/            xuantong-master            config.json  master.db        admin_bootstrap.txt  console-certs/
/opt/xt/http_bind_worker/  xuantong-http-bind-worker  config.json  http_bind_worker.db  key.txt  certs/  beacons/
/opt/xt/pty_worker/        xuantong-pty-worker        config.json  pty_worker.db    key.txt
/opt/xt/fileworker/        xuantong-fileworker        config.json  fileworker.db    key.txt  data/
/opt/xt/nc_worker/         xuantong-nc-worker         config.json  nc_worker.db     key.txt
/opt/xt/proxy_worker/      xuantong-proxy-worker      config.json  proxy_worker.db  key.txt
```

- **master 的 `config.json`**：`master{listen, console_path, db, baidu_yun, rpc_timeout_seconds}` + `keys{session_key, secure_key}` + `ssl{enabled, cert_file, key_file, cert_dir, public_host}`（登录会话由进程内置存储；**没有 `rpc_listen` / `rpc.cert_dir` / `keys.rpc_token`**——master 不监听进程间 gRPC；**没有 `static_dir`**——控制台前端已内嵌进二进制）。`master.rpc_timeout_seconds` 是 master 调用 worker 的超时（缺省 30 秒，0 表示取缺省），当前接进主机列表、节点控制台（`/c2/worker/console`）与主机后门指令（`/c2/cmd` → `HostExec`）三条链路。**该文件不入库；交付包里带的是同一份无密钥模板**：仓库只有 `Config/config.json.example`（两把 16 位密钥为空，直接启动会被 `Validate` 拒绝），`master.zip` 里的 `config.json` 就是它（密钥同样为空）。容器由 `entrypoint-master.sh`、交付包由 systemd 单元的 `ExecStartPre=` 在首启时调 `--init`：配置不存在则生成，密钥留空则补齐随机值（逐部署不同，0600；`Load` 发现组/其他用户可读会自动收紧，收不紧则拒绝启动）。旧版仓库里的固定密钥已随历史公开，用过旧发版包的部署必须轮换（`docs/deployment.md` §9.4）。
- **控制台默认以明文 HTTP 提供服务，加密由运维显式开启**：`ssl.enabled` 是普通布尔，**缺省为 false**（没写 `ssl` 段的存量配置也走明文），显式写 `true` 才加密。理由：控制台一旦走 https，浏览器直连的数据面（终端 `ws://`、文件直传 `http://`）就成了混合内容并被浏览器全部拦截，默认部署下超级终端与文件收发直接不可用。加密路径完整保留：`ssl.cert_file`/`key_file` 成对出现时原样使用运维的证书；都不给就在 `ssl.cert_dir`（缺省 `./console-certs`，容器里 `/data/console-certs`）生成/复用自签证书，SAN 含 `ssl.public_host`。证书不可用即**终止启动，不回落明文**。TLS 模式附 HSTS 头，启动输出给 `https://` 地址与 `证书指纹（SHA-256/SPKI）`（控制台自己的呈现口径，用于核对连到的是这一台 master）；明文模式启动输出明确提示控制台未加密。
- **监听器节点的 `config.json`**（首启自动生成）：`{name, protocol, listen, public_addr, rpc_listen, rpc_addr, route, routes[6], db, cert_dir, sleep_time, baidu_yun, profile{mount_prefix, transport{method,user_agent,headers,timeout_seconds,host_header,proxy}, envelope, encoding, padding, response, tls, crypto, scheduler}, keys{access_key}, builder{go,garble,upx,mangle,beacons_dir,mingw_gcc,mingw_strip}, limits{max_sessions, max_hosts}}` + 旁挂 `key.txt`（`sleep_time` 与 `profile.scheduler.sleep_seconds` 双向同步，profile 优先；`--init` 不生成 RSA/salt/TLS）
- **终端节点的 `config.json`**：`{name, listen, public_addr, rpc_listen, rpc_addr, route, route_path, db, keys{access_key}}` + `key.txt`（`route_path` 是终端端点随机路由，重启复用）
- **文件节点的 `config.json`**：`{name, listen_api, api_addr, public_addr_api, listen_beacon, public_addr_beacon, rpc_listen, rpc_addr, route, routes[7], curl_route, curl_key_ttl_seconds, curl_max_bytes, credential_limit, db, transfer_ttl_seconds, temp_gc_seconds, storage{driver,local{root}}, keys{access_key}}` + `key.txt`（`curl_route` 是临时上传端点的随机路径段，独立于 `routes[]`，不出现在任何后门二进制里；`credential_limit` 是三类凭据共用的内存表容量，缺省 100；`temp_gc_seconds` 是中转分区孤儿对象的保留时长，缺省 7200 秒，超期由节点周期清扫）
- **NC 节点的 `config.json`**：`{name, listen, public_addr, shell_bind, shell_ports[], rpc_listen, rpc_addr, route, route_path, db, operator_ttl_seconds, scrollback_bytes, keys{access_key}}` + `key.txt`（`shell_ports` 是裸 TCP 反弹端口，可多个；`route_path` 是操作员终端端点随机路由，重启复用）
- **代理节点的 `config.json`**：`{name, listen, public_addr, forward_bind, forward_public_host, port_min, port_max, rpc_listen, rpc_addr, route, route_path, db, keys{local_key, access_key}}` + `key.txt`（`forward_bind` 是转发监听绑定地址；`forward_public_host` 是外部访问展示主机；`port_min/port_max` 是**可推荐/可绑定**的端口区间（缺省 20000–60000，存量显式配置沿用；部署期不再需要为每条转发映射固定端口）；`route_path` 是控制/数据隧道随机路由，重启复用）

**命令行参数面**：六个进程一致——`-c`/`--config`（配置路径，缺省 `./config.json`）、`--set <JSON路径>=<值>`（通用字段覆盖，可重复）、`--init`（只生成/补齐配置与 `key.txt` 后退出，不监听、不建库）、`--regen-key`（仅 worker：重置 key.txt；重启后需在前端用新密钥重新添加节点）、`--debug`；master 另有 `--reset-admin-password` 与 `--session-key`/`--secure-key`/`--public-host`/`--console-cert-dir`（**只在 `--init` 写配置时生效**，正常启动只在内存里覆盖）。**19 种单项覆盖参数（`--name`/`--listen`/`--public-addr*`/`--rpc-listen`/`--rpc-addr`/`--protocol`/`--beacons-dir`/`--listen-api`/`--listen-beacon`/`--storage-root`/`--shell-bind`/`--shell-ports`/`--forward-bind`/`--forward-public-host`/`--port-min`/`--port-max`）已移除**——对应字段一律在 `config.json` 里设置；传入即以非 0 退出并说明改哪个字段。`--rpc-token` 与 `--insecure-rpc` 同样已移除。`--master` 与 `--standalone` 已删除（所有 worker 均不注册，节点统一由 master 前端添加）；旧启动脚本若仍传入这两个参数会在 flag 解析阶段失败，需去掉。

**旧配置自动认领**：目标 `config.json` 缺失而能按该进程的旧名找到既有配置时，**复制**旧文件的内容为新配置（旧文件原地保留，便于回滚到旧版本二进制）——**绝不新建空配置**：那会让路由、接入密钥与塑形快照全部丢失，已编译的后门集体失联。旧名分别是 `Config/master.json`（master）、`http_bind_worker.json`、`pty_worker.json`、`fileworker.json`、`nc_worker.json`、`proxy_worker.json`（worker，另含更早的 `c2worker.json`）。`--set` 的值按目标字段类型解析并**写回**配置文件（配置始终是唯一事实来源）；类型不匹配或字段不存在时报错且不落盘。

**路由前缀随机**：`route` / `route_path` 的前缀在首次生成配置时由 8 位随机串构成（crypto/rand），不使用 `http` / `pty` / `nc` / `c2` 等固定业务词；已有配置中的前缀与整批路由原样复用，`--init` 只补齐缺失字段、不会重置。完整路由形状仍为 `/<前缀>/<uuid>`，控制面 6 条、数据面 7 条与下标布局不变。

**升级兼容**：旧版 `c2worker.json` / `c2worker.db` 在 http_bind_worker 首启时自动更名迁移（`routes` 数组原样保留——重生成路由会让存量木马失联）；master 台账里 `kind='c2'` 的旧记录一次性改为 `kind='listener'` / `spec='http/v1'`，`kind='http'` 的记录一次性改名为 `kind='listener'`（规范标识原样保留，操作员无需重新添加节点）；`kind='ws'` 的旧骨架记录一次性删除（pty_worker 是新进程、新密钥，需重新添加）。**监听器节点改名要求 master 与全部监听器节点同批升级**（gRPC 服务名 `HttpWorkerService` → `ListenerWorkerService`，方法与消息不变）。

**部署约定**：**没有部署级共享令牌**，各节点只认自己的 16 位 access_key；**各节点之间也不需要对齐任何数据面通讯密钥**——终端面、代理面与文件面的加密材料都由目标节点自行按会话 / 按 stream 铸发（见下方「数据面凭据约定」）；单机默认值全为 127.0.0.1，开箱即用。
**数据面凭据约定（三条数据面统一，无跨进程共享秘密）**：master 只做资源协调，**不持有任何数据面密钥材料、不参与加解密**；各数据面的加密材料都由**目标节点独家铸造**，形态统一为 32 位十六进制（解码后 16 字节，正好是 AES-128 密钥长度）：

- **文件面**：临时拉取凭据由**文件节点**铸造、只存节点内存；后门以凭据加密握手首帧，文件节点试解命中后签发一次性会话密钥。四类凭据（被控端/操作员/curl/**产物推送**）共用文件节点同一张内存授权表，统一上限 100（`credential_limit`，缺省 100），超限淘汰最早创建且未被会话占用的一把。产物推送那一类由 master 向文件节点申请（`GrantTransfer` PUSH，绑定目标分区与元数据类别），随 `GeneratePayload.push_grants` 下发给监听器节点；监听器凭它走数据面把产物推进 trojan / shellcode 分区，传完即失效，**不持有文件节点的接入密钥**。
- **终端面**：会话密钥由 **pty_worker 按会话铸发**（单次使用、配对窗口 10 分钟），经 0xB3 任务第 2 段下发（长度即自描述）。浏览器侧维持明文帧 + 操作员 token 鉴权。
- **代理面**：帧密钥由 **proxy_worker 按 stream 铸发**，经控制帧 `open|<token>|<stream_key>` 下发给后门；SOCKS5 动态目标模式下目标作为第 4 段下发（`open|<token>|<stream_key>|<target>`，协商 cipher v3 时 cipherVer 为可选第 5 段），固定模式保持三段/四段；16 位转发 key 仍是 per-forward 的节点铸发凭据，经 0xB5 六段下发。
- **代理面客户端凭据**：转发监听端口对公网开放，外部客户端须先凭 **proxy_worker 铸发的独立客户端凭据**（128 位，与后端侧 16 位转发 key 完全分离）换一张绑定**源 IP** 的短期票据（TTL 60 秒、单次使用、内存态），才能使用固定目标转发端口；SOCKS5 监听口额外支持 RFC1929 用户名/口令（用户名=转发 ID、口令=客户端凭据），无认证方式仅在来源 IP 已换票时放行。票据绑定源 IP 是为了保持固定转发通道**字节透明**（HTTP/SSH/mstsc 都照常用，不在协议首行插凭据）；校验发生在**发送 `open` 控制帧之前**——否则未经认证的连接洪水能让受害主机持续对内网目标拨号。存量转发（无客户端凭据）按未授权处理，**不回落到无鉴权**。凭据只在创建响应与「取回凭据」接口出现，列表与日志不回显。

fileworker 的桶集合为 **temp / sync / plugin / trojan / shellcode / file / cred**（七桶）：`cred` 是**平台级凭据本**分区，密文对象 + `file_cred` 元数据行，**对一切数据面凭证一律拒绝**（`GrantTransfer`/`GrantOperatorAccess` 都拒），只经控制面 RPC（`PutCredential`/`ListCredentials`/`GetCredential`/`DelCredential`，特征 `cred_store_v1`）读写；文件页「凭据本」Tab 管理，master 路由 `/c2/cred/{list,put,del}`（list=`host:view`，put/del=`host:danger`），MCP 工具 `file.cred.{list,put,del}`。

`fileworker` 的 `keys.dp_secret` 与 `crypto.require_session_key` 已删除，`keys.key`（文件面不再消费）也一并删除；终端节点的 `crypto.require_session_key` 与 `keys.key` 已删除；**各节点配置里不再有 `keys.key`**。proxy_worker 另有 `keys.local_key`（节点自持的 16 位落库加密密钥，只保护本节点库里的转发密钥密文，不与任何其它进程共享、不需要跨节点对齐）。

**破坏性切换**：终端面与代理面均为破坏性切换，不保留双栈。master 在编排前校验后端与节点能力（`dp_key_v1` / `proxy_stream_key_v1`），不匹配即 fail-closed 拦截并提示「需重新编译并部署载荷」，不下发必然失败的任务。

**进程间没有加密也没有共享令牌**：access_key 明文过网，跨机部署必须走内网 / VPN / SSH 隧道；需要更强保证时应在网络层解决（WireGuard / IPsec / SSH 隧道），而不是在应用层再叠一套共享秘密。

master 的 `--force`（先备份现有配置为 `config.json.bak` 再重写并轮换密钥）与 `--reset-admin-password` 也各自保留。

## 数据库

**元数据拆库**（每进程自己的库，互不干扰）：

- master：`master.db` = `userinfo` / `userrole`（角色表，一行一角色，权限集存 `permissions` JSON 数组，另有 `builtin`（内置角色标记）与 `description`；`route` 列保留但不消费）/ `system_log` / `user_login_log` / `user_opt_log`（统一执行日志：`username/ip/action/target_type/target_id/target_name/content/result/message/user_opt_log_time`，秒级时间；旧行新列为空，仍可查询；持 `log:danger` 才能清空，清空会写一条 `log_clear` 墓碑）/ `worker`（worker 台账，操作员添加节点时写入；含最近一次探活的 `detail_json` 与节点自述的 `capability_json`）/ `task_stat`（按日任务下发计数）/ `dashboard_daily`（按日主机快照）/ `mcp_key`（MCP 调用 key：密文、绑定账号、备注、启停与最近使用）/ `mcp_approval`（危险操作拦截/审批记录：状态机、脱敏参数、执行结果）/ `mcp_setting`（MCP 服务开关与审批 TTL 单行配置）/ `mcp_call_stat`（MCP 工具调用计数：日期 × 操作 id 复合主键，成功/失败/被拦截三列） / `lateral_delivery`（一键横向投递台账：link_id 主键，状态 accepted/succeeded/failed/timeout，detail 为脱敏结论，不含凭据/路由/摘要）
- http_bind_worker：`http_bind_worker.db` = `c2_hostinfo`（新增 `session_key`/`jitter_percent`/`process_json`/`process_at` 列；`process` 为旧格式缓存，`process_json` 为 0xA2 v2 原文，`process_at` 为 worker 接收毫秒；`id` 为稳定 beacon_id）/ `c2_hostfile` / `c2_task_log` / `system_log`（**表名不变**，只是库文件更名）
- pty_worker：`pty_worker.db` = `system_log`（会话纯内存，对齐 GrantTransfer 内存授权表）
- fileworker：`fileworker.db` = `file_sync` / `file_store` / `plugin` / `trojan` / `system_log`
- nc_worker：`nc_worker.db` = `nc_host`（连接级反弹主机记录：反弹 IP/端口、监听端口、上线/下线时间、在线状态、备注；离线历史保留）/ `system_log`（操作员凭证、占用与输出缓存为纯内存态）
- proxy_worker：`proxy_worker.db` = `proxy_forward`（转发记录：监听端口、目标/模式/出口/传输方式、主机/监听器快照、16 位 key 密文、状态、备注；隧道/流量为内存态）+ `proxy_upstream`（代理节点互联通道：上游 SOCKS5 地址、上游转发 ID、口令密文、状态；列表不回显口令）/ `system_log`

表名在 `pkg/model/*.go` 的 `TableName()` 显式声明，迁移清单见 `pkg/model/db.go` 的 `CenterModels/EndpointModels/ResourceModels/PtyModels/NcModels/ProxyModels`。

**连接参数与 WAL 维护**（`pkg/model/db.go` 的 `Connect`，六进程共用）：DSN 显式带 `_busy_timeout=5000`、`_synchronous=NORMAL`、`_txlock=immediate`——`immediate` 让事务一开始（BEGIN IMMEDIATE）就取写锁，使 busy_timeout 对写者真正生效（延迟事务「先读后写」撞上并发写会拿到 SQLite 不重试的 SQLITE_BUSY，忙等待对它无效）。忙等待时长可用环境变量 `XT_SQLITE_BUSY_TIMEOUT_MS` 覆盖（非法值回落缺省 5000）。`journal_mode=WAL` 由 `Connect` 单独执行一次（它是库文件上的持久属性，放进 DSN 会在每条连接打开时重复执行）。六个进程启动后各起一条 **WAL 定期 checkpoint**（`model.StartCheckpointLoop`，默认 5 分钟一轮 `PRAGMA wal_checkpoint(TRUNCATE)`）——SQLite 自带的自动 checkpoint 以页数为阈值，碰上长读事务会一直被推迟，`-wal` 文件随之增长；轮询被活跃读事务挡住不算错误，下轮重试。

## 后门协议契约（改这里要同步改 Beacons 源码）

路由下标布局在 `sdk/routes/layout.go`，是"worker + 后门"之间的硬契约。每条路由是 `/<route前缀>/<uuid>`；http_bind_worker 的控制面路由内嵌在它 `config.json` 的 `routes` 字段（6 条，重启复用，条数不符会拒绝启动），fileworker 的数据面路由同理（7 条）。

**控制面 v2（破坏性，旧载荷不再兼容）**：控制面改用 profile 驱动的线上形态——外层挂载前缀与 method 来自 `profile`，请求带 `X-Beacon-Id`（可配）与 AES-256-GCM 密封载荷，时间戳/nonce 防重放；上线为 RSA-OAEP 两阶段握手，会话密钥由 Beacon 生成。主机 ID 是稳定 `beacon_id`（`beacon_salt + 主机指纹`），`c2_hostinfo.session_key` 仅在 `persist_session=true` 时落库用于重启恢复。旧 `PHPSESSION`/`getlive`/共享密钥 AES-CBC 控制面已删除；升级后必须重新生成并部署全部载荷。各数据面的加密材料都由目标节点按会话 / 按 stream 铸发（见「数据面凭据约定」），后门配置里不再有部署级通讯密钥。profile 线上的 mount prefix/信封/编码/padding/TLS/状态码变更后，旧载荷不再匹配，需重新生成。

**流量塑形配置（监听器本地配置）**：塑形配置只存在于监听器自己的 `config.json` 里，**部署者手编，改配置必须重启监听器**（改前先停节点——节点运行期的配置回写只改自己那一个字段，不会整份覆盖，但正在运行的进程不会热加载新值）。塑形配置（`beaconprofile`）描述 HTTP 控制面的线上形态——挂载前缀、请求方法与头、信封字段名、编码、padding、响应状态码与响应头、后缀池、心跳 GET 化、调度与握手策略。它是**监听器自己的实现细节**，由部署者手编 `config.json` 的 `profile` 段，**改动在重启监听器后生效**；master 不感知、不代管，`meta_json` 不含塑形摘要，通用 RPC 契约（`ListenerWorkerService`）不含塑形方法，控制台与 MCP 均无塑形入口。节点启动时把当前 profile 与上次生效的快照（配置里的 `profile_applied` 段）比对，命中 `wire_break`（挂载前缀、请求方法、编码、信封字段名、状态码 200、身份头、padding 上限）就在系统日志里点名失联字段并提示「需重新生成并部署载荷」——**把旧值改回去再重启即可恢复**（路由不变）。其余三类变更：`listener`（响应头、状态码、伪装字段、握手策略）重启后即生效；`compile`（UA、请求头、伪装字段、调度）只对之后编译的载荷生效；`remount`（`shapes.*` 路由形状）重建控制面路由但存量载荷照常命中。详见 `docs/rpc-spec.md` §7.3 与 `openspec/specs/http-beacon-profile/spec.md`。

**塑形维度扩充**：除既有字段外，`profile.shapes` 支持**URI 后缀池**（`alive/heartbeat/result/process/file_dir` 各一条池，后门每次请求随机选一个追加在随机路由后，流量外形像取静态资源；监听器对每条控制面路由同时挂载精确路径与 `/*suffix` 通配路径，存量无后缀载荷照常命中）与**心跳 GET 化**（仅控制面下标 1；上行密封数据放 `?query_field=`，编码后超 1500 字节自动回落 POST，下行任务仍在响应体）。`transport.extra_fields` 与 `response.extra_fields` 提供请求体/响应体的伪装字段（与信封字段同名时跳过）。后缀字符集 `[A-Za-z0-9._~/-]`（`/` 不能在首尾）、禁 `..`、单条 ≤64 字符、每池 ≤8 条。

**载荷身份校验（破坏性，旧载荷不再兼容）**：每份编译产物携带专属的**载荷标识** `payload_salt`（16 字节随机）与**载荷密钥** `payload_key = HMAC-SHA256(keys.payload_secret, payload_salt)`；`keys.payload_secret`（32 字节随机）只留在监听器本地，不进载荷、不进 `meta_json`、不进日志，**绝不轮换**（轮换会让全部存量载荷证明校验失败）。握手材料按长度判别两代格式：老格式 73 字节 `[0x02][ts][nonce][key][beacon_id]`，新格式 121 字节（尾部追加 `payload_salt`16 + `proof`32），`proof = HMAC-SHA256(payload_key, "vb2-payload" ‖ ts ‖ nonce ‖ beacon_id ‖ session_key)`；监听器用收到的 salt 重新派生密钥并常量时间比较，**校验通过才建会话**（失败不写 pending、不建主机行）。模式与策略在监听器的 `config.json`：`crypto.payload_proof` = `required`（缺省）/ `optional`，`crypto.payload_bind` = `loose`（缺省）/ `strict`（同一载荷同时只允许一个主机标识，既有绑定永不改写，绑定表 `payload_binding` 只存公开值）。**默认 `required` 会让存量载荷上线失败，需重新编译全部载荷**；过渡期先置 `optional`，替换完毕后改回 `required`。载荷标识随产物元数据登记（trojan 桶 `extra` = `operator|arch|payload_salt`），操作员据此溯源"这台主机跑的是哪份产物"；该字段走元数据自由格式位，**不涉及 `sdk/proto` 变更**。

**控制面握手的重放与 CPU 防护**：握手材料里的 nonce **在握手路径登记进防重放缓存**（此前只在 alive 路径登记，抓到的握手报文可在 ±300 秒窗口内原样重放、把受害主机已建立的上线状态打回待确认，等于一次定向拒绝服务）。握手 nonce（材料里的 16 字节）与 alive 路径的 GCM nonce（密文前 12 字节、逐帧变化）是两个独立空间，互不误伤。握手路径另有**来源限流**（令牌桶，容量 200、每秒补 200，按来源 IP 计）——握手是控制面上唯一「未认证即可触发昂贵计算」的路径：任意 256 字节随机密文就能驱动一次 2048 位私钥运算（单次约 1–3 毫秒），没有限流时几十个并发连接就能把节点 CPU 打满，且失败分支不写日志、攻击在操作员侧完全不可见。

- **控制面 API[6]**（写入后门配置，由 http_bind_worker 提供）：`0` 上线 `1` 心跳取任务 `2` 结果回报 `3` 进程回报 `4` **预留槽位**（超级终端走独立 pty 节点，后门直连其 WebSocket；任何传输的控制面都不挂载，落未匹配路由→伪装页）`5` 目录回报
- **数据面 RAPI[7]**（写入后门配置，fileworker 提供）：`0` 拉取对象 `1` 拉取插件 `2` 推送文件 `3` HTTP 拉取 `4` HTTP 推送 `5` stage 分段拉取（C stager） `6` 预留

任务类型与内容格式（http_bind_worker 只负责排队；常规内容由 master 拼好，`HostExec` 路径由监听器节点按 `shell`/`execute`/`help` 指令注册表生成并仍走 `SendCommand`）：

| 类型 | 内容格式 |
|---|---|
| 0x001 / 0x002 | 空 / 新的心跳秒数 |
| 0xA1 命令 / 0xA2 进程 / 0xAA 终止进程 | 命令串 / 空 / PID |
| 0xA3 进程克隆 | `文件管理节点数据面地址\|HTTP拉取路由\|临时拉取凭据\|PID\|载荷sha256` |
| 0xA4 列目录 / 0xA7 删文件 / 0xB1 建目录 | 路径 |
| 0xA5 投递文件到主机 | `文件管理节点数据面地址\|临时拉取凭据\|落地文件名\|目标目录`（凭据绑定 file 桶对象；落地文件名由 master 归一为单段名——按 `/` 与 `\` 取末段，拒空名与 `.`/`..`，不用 `filepath.Base`） |
| 0xA6 从主机回传文件 | `文件管理节点数据面地址\|临时拉取凭据\|目标文件路径` |
| 0xA8 加载插件 | `文件管理节点数据面地址\|临时拉取凭据\|文件类型\|执行方式\|参数`；`文件类型=bof` 时第四段为入口符号（默认 `go`）、第五段为 base64(bof_pack 字节)，Windows x64 后门内存加载、不落盘；`文件类型=pe`（bof-pe）与之同构（第四段入口导出名），整 PE 映像内存加载、仅向 `caps` 含 `bof_pe_v1` 的主机下发；非 BOF/PE 插件在 `caps` 含 `linux_memfd_v1` 的 Linux 后门上读入内存、经 memfd + `/proc/self/fd` 子进程执行、不落盘（旧后门仍落盘执行）；Linux 后门按插件 ELF 头的机器架构与自身架构比对，不符回报架构不符 |
| 0xA9 压缩 / 0xB0 重命名 | `路径,新名` / `路径,新路径` |
| 0xB2 执行程序 / 0xB3 终端 | `路径\|参数` / `终端节点ws地址\|会话密钥\|可执行路径`（第 2 段恒为 32 位十六进制 = pty_worker 按会话铸发的会话密钥） |
| 0xB4 注入 Shellcode | `文件管理节点数据面地址\|HTTP拉取路由\|临时拉取凭据\|PID\|载荷sha256` |
| 0xB5 端口转发 | `代理节点控制ws地址\|16位转发key\|目标地址或-\|转发ID\|mode(port\|socks5)\|transport(direct\|lateral)` |
| 0xB6 / 0xB7 建立/断开横向中继 | `xtl1\|ws\|中继ws地址\|relay_key\|link_id\|传输\|方向\|父级地址\|超时\|重试间隔`（0xB7 仅 link_id）；父级只做字节泵 |
| 0xB8 横向投递 | `xtle1\|技术(psexec/ssh)\|目标\|凭据(pw:b64用户:b64口令 或 token:)\|数据面地址\|拉取路由\|PULL凭据\|文件名\|sha256\|目标侧名\|cleanup\|link_id\|extra(ssh端口)`；凭据与 PULL 段任务落库掩码 |
| 0xB9 令牌操纵 | 子动作 `steal\|PID` / `make\|b64用户\|b64口令\|登录类型` / `revert` / `status`；仅 Windows（caps `token_ops_v1`），make 口令段落库掩码 |
| 0xAB 插件治理 | 子动作 `list`（列出运行中插件，JSON）/ `kill\|<十进制插件编号>`（终止指定插件）；caps `plugin_ctl_v1`，内容无凭据 |

> 0xB3 由 master 在编排终端会话时下发（`POST /c2/pty`）：CreateSession → 经主机归属的 http_bind_worker 下发 0xB3 → 把操作员凭证回给浏览器（浏览器直连 pty_worker 的终端端点，字节流不经 master）。内容三段：**终端节点 ws 地址｜后门侧 32 位 hex 会话密钥｜可执行路径**。会话凭证由 pty_worker 按会话铸发、各自单次使用、TTL 10 分钟；节点 access_key 绝不下发给被控端。**破坏性切换**：master 编排前校验主机与终端节点都支持会话密钥模式（`dp_key_v1`），不满足即 fail-closed 拦截并提示重新编译载荷。下发失败时 master 调 CloseSession 回收已铸发的凭证。不认识 0xB3 的存量后门回报「不支持该功能」并继续运行。
>
> nc 反弹 shell **不经过**后门任务链：nc_worker 直接接管裸 TCP，浏览器凭一次性凭证直连其终端数据面；0xB3 仍只用于 pty_worker 的超级终端，nc 节点不消费任何任务类型。
>
> 0xB5 由 master 在代理管理页创建转发或重新下发时下发（创建/重发统一拼**六段**；旧后门用前四段即可解析，第 5/6 段缺省 port/direct）：先调 proxy_worker `CreateForward` 拿控制 WS 地址、16 位 key 与公网端口（可先 ProbePort 推荐），再经主机所属 http_bind_worker 下发 0xB5；失败时 `RemoveForward` 回收。后门主动出站连接控制 WS（`hello|proxyv1` → `ready`），收到 `open|<token>|<stream_key>[|<target>]` 后先拨目标（SOCKS5 为动态目标）再开数据 WS；`transport=lateral` 时后门不直拨代理节点，而是用横向链路 `OPEN(connect)` 的字节流承载控制与每条数据 WS（不出网后门经出网后门中继，支持多级）。数据帧 AES-128-CBC（或协商的认证加密格式），帧密钥是代理节点为本 stream 铸发并经控制帧下发的 `stream_key`（32 位十六进制），**不依赖任何部署级共享密钥**；`vbfwd1:fin` 传播半关闭。控制断开后保持监听并 5 秒重试同一 key；4001/4002/4003 或握手 401 永久退出。
>
> 0xB8 由 master 的 `POST /c2/lateral/exec`（`host:danger`）编排——一键 jump：预检平台矩阵（psexec=Windows 父级+Windows 目标+smb；ssh=Linux 父级+Linux 目标+tcp）与父级 caps（`lateral_exec_psexec_v1`/`lateral_exec_ssh_v1`）→ 铸 trojan+temp 双推送凭据 → `CreateLateralLink`（technique+exec_options，节点把叶子字节二次推送 temp 桶 `vb-lateral-<link_id>`，父级取走即删、不改桶权限）→ temp 对象 PULL 凭据 → 拼装 0xB8 下发父级 → 接口即回「已受理」→ 后台管线轮询结果，成功且 auto_start 自动下发 0xB6，终态写审计 `lateral_exec`。凭据内联即用即弃或引用凭据本（`GetLateralCredential` 内存解析）。psexec 父级侧走 ADMIN$ 会话（WNet，支持显式口令与当前模拟令牌）+ SCM 服务创建/启动/删除、失败逐级回滚；Windows 运行中 exe 受映像锁约束，cleanup=full 对文件为尽力语义。ssh 父级侧走 x/crypto/ssh（口令认证、stdin 写入、setsid 脱离启动），叶子编译选项 `LATERAL.SelfDelete` 启动自删。
>
> 0xB9 令牌操纵由 `POST /c2/token/{steal,make,revert,status}`（`host:op`）编排，仅向 caps 含 `token_ops_v1` 的在线 Windows 主机下发；Windows 模拟是线程级语义，后门以专用 `runtime.LockOSThread` 令牌线程承载模拟，0xB8 的 `token:` 凭据形态的 SMB/SCM 序列都在该线程执行；单一活跃模拟槽，make 缺省 netonly（仅网络凭据）。
>
> **凭据本（平台级凭据资产层）**在**文件管理节点**：一条凭据 = `cred` 桶里的密文对象（对象 key 即凭据 id）+ `file_cred` 元数据行（表内无任何明文或密文列）；加密密钥由节点配置 `keys.cred_secret`（32 字节随机、首启生成、**绝不轮换**、不绑 access_key）经域分离（`xt-cred/v1/store-key`）派生。`FileWorkerService` 的四个可选方法 `PutCredential`/`ListCredentials`/`GetCredential`/`DelCredential`（特征 `cred_store_v1`，可选实现 `fileworker.CredentialStore`）。**cred 桶对一切数据面凭证一律拒绝**（`GrantTransfer`/`GrantOperatorAccess` 都拒）——凭据只经控制面 RPC 读写，被控端与操作员数据面永远触不到。master 路由 `/c2/cred/{list,put,del}`（list=`host:view`，put/del=`host:danger`），0xB8 的凭据引用向**请求所选文件节点**解析——凭据不绑监听器，各监听器通用；kind 支持 `pw`/`hash`/`sshkey`，v1 投递消费只吃 `pw`。
>
> 0xB4 / 0xA3 由 master 的 `POST /c2/inject`、`/c2/clone` 编排，**任务内容格式不变**（仍是上表五段），编排口径是「选文件节点 + 现场生成 + 确认存在后下发」：操作员在进程浏览器里选定文件管理节点（请求体 `fileworker`，必填）→ master 校验所选节点（已添加、kind=file、自述 `cred_handshake_v1`、`meta_json` 的 `routes[IdxHTTPPull]` 存在）与双方凭据握手能力 → 在主机所属监听器上**为本次请求现场生成** windows 载荷（`GeneratePayload`/`windows_shellcode`，目标文件节点即所选节点，编译期写入该节点的数据面路由与监听器当前 profile）→ 产物同时落该节点的 `trojan` 桶（登记后门产物元数据，含本次构建专属载荷标识）与 **`temp` 桶下本次请求独立对象 key**（`vb-inject-<uuid>`，不占用 shellcode 桶常驻 key、不覆盖 stager 的常驻载荷，被控端取走后即删）→ master `StatObject` 确认产物对象存在 → `GrantTransfer` 铸发绑定该对象的 PULL 凭据 → 下发五段内容。**编译耗时数分钟，接口同步校验后即返回受理结果，编排在后台进行，终态写执行日志**（内容只含 PID、所选文件节点与成败原因，不含路由/凭据/摘要）。字节流不经 master：产物在监听器与文件节点之间直传。
>
> 后门 MUST 用任务第 2 段路由（**不是**编译期 `config.RAPI[3]`）走 RAPI[3] 的 check/work/end，校验第 5 段 sha256 后解码；**注入目标是第 4 段指定 PID 的进程本身**——后门 `OpenProcess` 打开该进程（`PROCESS_CREATE_THREAD|PROCESS_QUERY_INFORMATION|PROCESS_VM_OPERATION|PROCESS_VM_WRITE|PROCESS_VM_READ`）→ `VirtualAllocEx` → `WriteProcessMemory` → `CreateRemoteThread`，**不得**新建同名进程承载载荷；远程线程句柄关闭、远程内存刻意不回收。`OpenProcess` 失败（目标受保护/跨会话/更高完整性级别）必须回报具体 Win32 错误。Linux 明确回报「不支持」。master 只向 Hostinfo `caps` 含 `proc_inject_v1` 的在线 Windows x64 主机下发，旧后门返回明确错误而不是永久 pending。
>
> 0xA3 语义为**进程克隆**（原「伪造进程」），由 master 的 `POST /c2/clone` 编排（旧路径名 `/c2/fakeproc` 保留为兼容别名，权限同为 `host:danger`）。内容五段与 0xB4 同构，但第 4 段 PID 是**克隆模板**：后门取该 PID 进程的完整映像路径（`QueryFullProcessImageName`）作为模板启动一个同名新进程，再把同一份载荷注入这个新进程；取不到完整路径才回落基名。克隆必然在目标主机上**新增一个同名进程条目**（与 0xB4「不新增进程条目」不同）。0xA3 与 0xB4 共用同一条拉取校验链（一次性凭据 + RAPI[3] + sha256 校验），失败回报只描述原因、绝不回显凭据/路由/sha256。master 只向 `caps` 含 `proc_clone_v1` 的在线 Windows x64 主机下发，旧后门返回明确错误而不是永久 pending。
>
> 0xA2 的进程回报分两种格式：`caps` 含 `proc_list_v2` 的新后门经 `API[3]` 发 v2 JSON（PID/PPID/名称/用户/架构/会话/路径），旧后门继续发 `"pid,name "`。worker 双写 `process`（旧格式，供旧 master/前端）、`process_json`（v2 原文）与 `process_at`（Unix 毫秒）；`HostInfoMsg` 新增 additive 字段 `process_json`/`process_at`。master 的 `POST /c2/getproc` 响应新增 `format`/`process_json`/`process_at`，`data` 仍是旧格式串；`fresh=true` 才下发 0xA2，`fresh=false` 只读缓存。前端以任务日志中新出现的 0xA2 结果判定刷新完成，不依赖跨端时钟。
>
> 0xAA 终止进程：内容为十进制 PID，由 `POST /c2/killproc {id,pid}` 编排（仅 admin）。master 要求在线且 `caps` 含 `proc_kill_v1`，拒绝后门自身 PID、Windows 0/4、Linux 1，并在最近快照非空时要求 PID 在快照中；后门再次做自身/系统 PID 保护。终止动作审计为 `proc_kill`；进程列表读取与刷新不写审计。

**文件直传（0xA5/0xA6 的临时拉取凭据）**：master 调 fileworker `GrantTransfer` 由**文件节点**铸发随机凭据（32 位十六进制，worker 内存态、TTL 默认 600s、握手即消费），把凭据与数据面地址写进任务内容；被控端以凭据加密握手首帧、文件节点试解命中后签发一次性会话密钥，随后凭会话密钥直连数据面收发文件，**字节流不经 master**。凭据**不出现在任何明文通道**（请求头/查询串/帧内字段都没有），只在首帧里作为加密密钥用一次。HTTP 通道的会话标识放在 `X-VB-Session` 请求头（公开标识），后续分片凭它取数。数据面桶策略：temp 必须 PULL 凭据（取完即删）、file 必须 PULL 凭据（**取走不删源**）、plugin 必须 PULL 凭据、shellcode 只放行 master 为 0xA3/0xB4 铸发的凭据绑定对象（按常驻 key 直取的路径只在 stage 通道保留）、sync 必须 PUSH 凭据。WS 拉取在对象投递完成后由服务端关闭连接（修复旧 0xA3 永久挂起）。

**文件面协议 v2（统一帧，破坏性切换）**：文件收发只有**一套帧协议**（`pkg/beacondp/fsproto.go`，四棵后门树各存一份逐字节一致的副本 `tools/fsproto.go`，由 builder 的 parity 测试守护），HTTP 与 WebSocket 是它的两个传输外壳。包 = AES-128-GCM 密文，明文 = 帧头 JSON + 原始数据（**帧头整体加密**，链路上不暴露偏移/长度/文件名），AAD = `vb2fs|<方向>|<会话标识>`（独立命名空间，与既有 `vb3|` 隔离）。帧类型：hello/helloack/open/openok/get/chunk/chunkok/end/endok/err。**线上包上限**：HTTP ≤ 512 KiB、WebSocket ≤ 1 MiB（超限服务端直接拒绝），原始数据按「上限 − 1 KiB」切分。写入按帧内偏移定位（不依赖「发送方分片长度等于某常量」的隐含约定），同一偏移重传幂等。**传输方式在编译期定**：后门生成菜单的编译选项有「文件传输」互斥单选组（HTTP / WebSocket），选中的写进 `config.FILE_TRANSPORT`（编译期常量），产物里只有所选传输的那一条路径（ws → 拉 RAPI[0] / 推 RAPI[2]；http → 拉 RAPI[3] / 推 RAPI[4]）。插件（0xA8）仍走 WS RAPI[1]、shellcode 拉取（0xA3/0xB4）仍走任务指定的 HTTP 路由、stage RAPI[5] 不变。**破坏性切换**：后门 caps 增 `file_proto_v2`、文件节点 features 增 `fs_proto_v2`，master 编排 0xA5/0xA6/0xA8/0xA3/0xB4 前 fail-closed 校验；升级顺序是**先升文件节点、再重编译部署全部后门**。详见 `docs/rpc-spec.md` §6.1。

**操作员直传（浏览器 ↔ fileworker 的临时访问凭证）**：元数据浏览/删除/登记走 FileWorkerService RPC（master 代理调用）；文件字节流走 `GrantOperatorAccess`——master 校验会话后向 fileworker 申请短 TTL token（master 为操作员直传显式约定 30 分钟，节点缺省 5 分钟；绑定 桶+对象+方向+操作员，PUSH 时对象 key 由 worker 生成）交给浏览器，浏览器凭 token 直连 fileworker 的 `/api/v1/object` 收发（GET 下载、HEAD 只读查询、POST 分片上传 file + index/offset），**字节流不经 master**。**支持断点续传**：下载按 HTTP Range 回 206（带 `Content-Range`/`ETag`/`Accept-Ranges`，`If-Range` 不匹配回 200 全量，越界回 416）；上传按字节偏移续写，服务端以对象实际长度为「已收字节数」真值并回带 `received`，偏移越过已收长度（空洞）回 409——不允许空洞，否则「对象长度」不再等价于「已收到的连续字节数」，续传会拼出带零字节的坏对象。权限矩阵（master 预过滤 + worker 侧 `operatorPolicy` 独立复核）：sync/trojan/shellcode 不开放 PUSH，plugin PUSH 仅 admin，temp 与 file 全角色可 PUSH/PULL，删除统一 admin。shellcode 生成类接口在响应里直接携带 PULL 凭证。详见 `docs/rpc-spec.md` §6.6 与 §6.9。

**临时上传凭证（只有 curl 的目标机）**：master 在文件管理页给某个 fileworker 铸发一把 **32 位十六进制一次性 key**（16 字节），连同一条 `curl` 命令交给目标机执行；目标机用 `curl` 把文件直接推到该节点的**数据面 :27003**（`POST /api/v1/curl/<curl_route>?key=…&name=…`，支持裸 body 与 multipart，凭证也可走 `X-VB-Curl-Key` 头），文件落 **sync（回传文件）桶**并登记 `file_sync` 元数据，与被控端回传的文件完全同构，**字节流不经 master**。key **受理即失效**（先做不消耗 key 的廉价校验，再原子消费；消费后的失败不恢复），**同时存活上限 50 把、超出自动淘汰最早签发的那把**，TTL 钳制在 60–3600 秒。key 只留在文件节点内存（节点重启即失效，master 不落影子表），**凭证本体只在创建响应里出现一次**——不进执行日志、MCP 审批记录与调用统计，文件节点系统日志只记凭证标识、对象 key 与大小（绝不出现带 `?key=` 的完整 URL）。管理面接口 `/c2/curlkey/{create,list,revoke}`（要 `file:op` / `file:view`），MCP 工具 `file.curlkey.{create,list,revoke}`。详见 `docs/rpc-spec.md` §6.8。

**数据面密文格式（认证加密）**：数据面载荷有三种格式、自动判别——旧格式 `hex(CBC(CT))`（固定 IV=`key[:16]`）、随机 IV `"v2:" + hex(IV ‖ CBC(CT))`、**认证加密 `"v3:" + hex(nonce12 ‖ CT ‖ tag16)`**（AES-128-GCM，带完整性保护与 AAD）。**判别只看 ASCII 前缀，不能靠密文长度**（CBC 无认证，长度判别会静默解出错误明文）。**能力声明走受保护的通道**：终端面在连上后发一条加密的能力声明帧（`XVB3CAP|<版本>`）、代理面在控制隧道的 `hello|proxyv1|<版本>` 帧里声明——明文请求头 `X-VB-Cipher: 2` 降级为提示（可被链路攻击者剥掉，声明放在那里等于没有声明）。**文件面例外**：文件面协议 v2 只用认证加密格式、没有格式协商也没有 `cv` 字段（见「文件面协议 v2」段）。**AAD 绑方向与内容标识**（文件面用会话标识、终端面用会话密钥指纹、代理面用 stream token），被篡改的帧无法跨方向/跨内容重放。**声明即承诺（fail-closed）**：声明 v3 后只接受 v3，收到更弱格式一律拒收。未声明能力的存量后门继续走旧格式、**无需重新编译**即可与新节点互通。**实现单一来源**：`pkg/crypto` 与四棵模板树的 `tools/aestools.go` 除包名外逐字节一致，用例文件也逐字节一致，由 `internal/httpworker/builder/cipher_parity_test.go` 守护；改密文实现必须同步四棵树。**密钥来源与格式正交**：三条数据面的密钥来源都是**目标节点铸发**——文件面是凭据握手签发的一次性会话密钥（见「文件直传」段），终端面是 pty_worker 按会话铸发的会话密钥，代理面是 proxy_worker 按 stream 铸发的帧密钥；换来源不改变任何格式规则。**不在迁移范围**：master 存储侧（接入密钥、会话令牌）继续用旧格式；master↔文件节点的产物推送（`pkg/beacondp`）已随文件面协议 v2 改用统一帧与认证加密（见「文件面协议 v2」段）。详见 `docs/rpc-spec.md` §6.3 与 §6.4。

结果匹配：任务下发时 http_bind_worker 生成唯一令牌（纳秒时间戳）放进报文的 `time` 字段，后门原样回带，worker 按 `(host_id, token)` 精确回写结果——**不要退回按秒级时间戳匹配**（旧版同秒多任务会互相串写）。

后门侧的**结果待发队列有界（64 条）**：控制面长时间不可达导致溢出时丢弃最老的一条，并给该任务补一条「结果丢失」回执（带原令牌，按 `(host_id, token)` 回写到同一条任务记录）——任务记录要么有真实结果，要么有失败/丢失标记，不会永远空着。**任务体一律在带 `recover` 的协程里跑**：单个任务崩溃只回执一条「任务执行异常」失败结果，**不得**带走后门进程（进程退出＝会话丢失，主机要等 TTL 过期才重新上线）。四棵模板树的这套护栏在 `core/taskguard.go`（逐字节一致），由 `internal/httpworker/builder` 的模板一致性测试守护。

后门侧配置模板（`internal/httpworker/builder/beacons/http/*/config/conf.go`）：控制面 `SERVER/PORT/ROUTE + API[6]`，数据面 `RSERVER/RPORT + RAPI[7]`；`API/RAPI` 都由 `internal/httpworker/builder` 在编译时写入（数据面来自 master 请求里携带的目标 fileworker meta）。四棵模板树（`beacons/http/{Linux,Windows,ShellCode/{Linux,Windows}}`，另有 ShellCode/C 是 C stager 源码树）必须保持一致。两棵 Windows 树的 `core/bof` 必须逐字节一致（纯逻辑文件同时是 SDK 模块 `sdk/bof` 的副本，由 `internal/httpworker/builder/bof_sync_test.go` 守护）；两棵 Linux 树必须保留 `filetype=="bof"` 的明确拒绝分支。

## 植入端二进制生成 (`internal/httpworker/builder`)

`Builder.Beacons` 流程：拷贝 `beacons/<protocol>/<OS>` 到 `beacons/temp/<纳秒>` → 写 `config/conf.go` → `go build -mod=vendor`（可选 garble/UPX/Mangle）→ 返回产物路径。注意：

- 编译命令的工作目录是临时目录，产物路径必须转成**绝对路径**再传给 `-o`（相对路径会落到临时目录里）
- `targetEnv` 必须带上 `os.Environ()`，否则 `go build` 找不到 HOME/GOCACHE
- **编译残留清理**：临时目录与产物目录用 `defer` 清理，但进程被 kill（OOM、运维重启、断电）时 defer 不执行，`beacons/temp/<纳秒>/` 下的整棵源码树与 `beacons/out/` 下的植入体会留在磁盘上——临时目录里的 `config/conf.go` 含明文 `PAYLOAD_KEY`（监听器秘密的派生值，拿到即可为任意主机标识伪造载荷证明），产物则是可直接投放的植入体。节点启动时统一清空这两个目录（此刻无进行中的编译，目录里的一定是残留）
- 数据面（RSERVER/RPORT/RAPI）在**每次 Generate 请求**里按所选 fileworker 临时写入 builder（`WithDataPlane` + 编译串行化 `buildMu`），编译完还原
- 标准生成菜单：`GetBuilderMenu` 返回固定五段（目标系统/系统架构/编译选项/载荷生成/特殊参数）及帮助，按 os/arch 与 Go/garble/UPX/Mangle/mingw/模板可用性置灰；**编译选项支持互斥单选组**（`BuilderOption.exclusive_group`，同组至多选一项，master 与节点双向校验）——「文件传输」组即 HTTP / WebSocket 二选一；`GeneratePayload` 按菜单键分派 `trojan`/`windows_shellcode`/`stager`/`linux_loader`，worker 二次校验。**生成只经这两条路径**——旧 `GenerateTrojan`/`GenerateShellcode` 及其 master 侧路由（`/c2/createtrojan`、`/c2/shellcode`、`/c2/stagershellcode`、`/c2/linuxshellcode`）已移除，**master 与 http_bind_worker 必须同批升级**
- 通用生成把**所有**产物写 fileworker 的 `trojan` 桶并登记后门元数据（文件管理「后门产物」统一可见）；`windows_shellcode`/`stager` 额外写 `shellcode` 桶常驻 key，保持 0xA3/0xB4 与 stage 拉取语义；生成响应不带下载凭证。旧 shellcode 接口（`Shellcode*`）仍只写 `shellcode` 桶并返回直连凭证
- shellcode 回包只带对象 key/摘要——内容几十 MB，不走 gRPC 大报文
- `stager` 与 `windows` 两类 shellcode 用固定 key 常驻：`windows` 是全量 Windows 载荷（stager 的 RAPI[5] 分段拉取按此 key 取用），`stager` 是 stager 加载器产物本身；先生成 Windows Shellcode 再生成 stager。文件节点**没有**固定路径的免凭据下载端点（原 `/api/v1/getcode` 已删除），载荷只经路由数组里的随机路由下发
- **shellcode 产物用独立 BeaconSalt**：`windows` 载荷编译时使用**本次构建专属**的 16 字节随机 BeaconSalt（不是监听器配置里的 worker 级 salt），使每份 `windows` 产物派生的 `beacon_id` 互不相同——注入/克隆出的实例能作为**独立主机**上线，而不是与运行中的后门算出同一标识被监听器判为重复握手、永不提升会话。worker 级 salt 不变，trojan 等常规产物身份不受影响。`stager` 自身不含后门配置（它按常驻 key 拉 `windows`），其部署实例身份继承自那份 `windows` 载荷——重新生成 `windows` 即等于换身份，存量 stager 部署会以新身份重新上线
- 新 stager 编译期嵌入目标文件管理节点的 RAPI[5] 路由，按 CRC32 校验和链分段拉取 `windows`；拉不到合法分片即失败退出，**没有**任何固定路径可回退；重生成文件管理节点路由会使存量 stager 失联
- 产物台账：`POST /c2/builder/generate`（`artifact_role=windows/stager`）成功后 master 写 `payload_artifact`（监听器/文件管理节点/对象 key/size/sha256）；对象 key 取 `shellcode_object_key`——**响应回填的是本次实际落地的对象 key**（生成器流程是常驻 key `windows`/`stager`，注入流程是 `temp` 桶下的本次请求独立 key）；缺摘要/常驻 key 时不登记。台账只服务「后门生成器」流程，**注入与克隆不再按台账取用历史产物**（改为现场生成），其可追溯性走 `trojan` 桶的后门产物元数据。`GeneratePayloadRsp` 的 `size_bytes`/`sha256` 与 Hostinfo `caps` 是 additive proto 字段，旧 worker 不填时注入与克隆按 fail-closed 拒绝

## 文件存储

fileworker 落盘布局由 storage driver 决定，local 驱动是 `data/{temp,sync,plugin,trojan,shellcode,file}/`：

- `temp`：操作员投递给后门的中转文件（凭 PULL token 取，取完即删）
- `sync`：主机回传的文件（凭 PUSH token 推）与 **curl 临时上传的文件**（一次性 key），两者同分区同元数据结构
- `file`：操作员上传的持久文件（凭 PULL token 取，**取走不删源**；元数据表 `file_store`）
- `plugin` / `trojan` / `shellcode`：插件二进制、后门产物、shellcode 产物

元数据表里的"路径"字段一律存**对象 key**（不是文件系统路径），key 由服务端生成（UUID/时间戳白名单），切 OSS 时元数据无需变动。

**分区内文件权限 0600、目录 0700**（local 驱动）：分区内是植入体、插件、shellcode、stager 载荷以及**从受害机回传的文件**——0644 的世界可读意味着同机任何用户都能取走这些内容，对防守方而言是现成的作战素材与取证线索。存量对象在 fileworker 启动时统一 chown/chmod 收紧（新建文件用 0600，但部署升级前的对象仍是 0644）。

## 目录约定

```
cmd/master|http_bind_worker|pty_worker|fileworker|nc_worker|proxy_worker/  六个进程入口
internal/master/{api,registry,rpcserver}/                master 实现（registry=worker 台账与按需拨号）
internal/httpworker/{transport,httplisten,hostmgr,builder,localcfg,rpcserver}/  http_bind_worker 实现
internal/ptyworker/{pty,rpcserver,localcfg,server}/      pty_worker 实现（会话中继、gRPC 服务、终端数据面）
internal/fileworker/{api,beaconapi,meta,storage,transfer,localcfg,rpcserver}/     fileworker 实现
internal/ncworker/{hub,rpcserver,localcfg,server}/       nc_worker 实现（裸 TCP 接管、主机历史、操作员终端数据面）
internal/proxyworker/{forward,rpcserver,localcfg,server}/ proxy_worker 实现（转发状态机、控制/数据隧道、gRPC）
pkg/{crypto,auth,model,config,perm,processlist,httplimit,beacondp}/  共享（平台侧；auth 内含进程内内存会话存储 SessionStore；beacondp 是文件数据面的共享协议包：文件面帧协议 fsproto.go 与推送客户端；插件相关的 bof/bofmeta/pluginarch 已迁入 SDK 模块）
pkg/{beaconprofile}/                                   控制面 profile schema/校验
pkg/controlgin/                                        控制面 Gin 基座（内置 worker 专用，不随 SDK 分发）
sdk/                          第三方 worker SDK —— **独立 Go 模块 xuantong/sdk**，整个目录可单独分发
sdk/spec/                     固定 RPC 规范标准（总则 + 五类服务 + 监听器插件加载/载荷生成 + 插件开发标准 + 合规等级）
sdk/spec/rpc-manifest.json    从 proto 生成的机读契约（5 套服务、49 个方法、10 个可选方法）
sdk/conformance/              契约校验（启动期方法集自检 + 外部黑盒检查）
sdk/cmd/{specgen,workercheck,fmtcheck,pluginbuild,bofcheck}/ 清单生成、节点合规检查、格式化检查、插件包构建与 BOF 黑盒检查 CLI
sdk/examples/listener-tcp/    可运行的 tcp 监听器示例（含 0xA8 原样中转）
sdk/{proto,workersdk,rpc,rpcclient,routes,sysinfo,safedog,util,beaconcrypto,bof}/  共享底座（SDK 模块内，全仓唯一一份）；sdk/rpc/cert.go 只剩控制台/后门控制面用的自签证书工具，进程间通讯不再用它
sdk/pluginsdk/                插件开发 SDK（config.json 模型、BOF 清单与 bof_pack 打包、载荷校验、插件包打包）
sdk/pluginsdk/include/        Beacon API C 头文件（BOF 作者直接包含）
sdk/examples/plugin-bof/ plugin-elf/  两类插件形态的示例
sdk/{fileworker,listenerworker,ncworker,proxyworker,ptyworker}/  五类节点的第三方开发包
sdk/{internal/node}/              SDK 内部共享脚手架（使用者不导入）
sdk/docs/rpc-spec.md              RPC 通讯规范的分发副本（事实来源是主仓 docs/rpc-spec.md）
sdk/docs/worker-package.md        xt-package/1 安装包规范（分发副本）
internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux,C}}/
                                 后门源码模板（独立 module，自带 vendor；websocket/tcp 占位）；
                                 四棵 Go 树新增 profile/profile.go、tools/beaconcrypto.go、
                                 core/beaconproto.go、core/schedule.go、tools/fsproto.go
                                 （文件面帧协议副本）、core/fsclient.go（文件面客户端）
                                 （parity 测试守护）
internal/httpworker/builder/beacons/{temp,out}/  编译临时目录与产物落地目录
data/                             fileworker 本地存储根（运行时生成，位置写死相对 CWD）
docs/rpc-spec.md                 RPC 通讯规范说明（改协议必读）
docs/plugin.md                   插件规范（平台侧：加工登记、加载链路、执行语义、降级矩阵）
openspec/                        OpenSpec 规范驱动工作区：config.yaml(项目上下文与规则) specs/(能力规格=事实来源) changes/(进行中变更) changes/archive/
.claude/commands/opsx/           OpenSpec 斜杠命令（propose/apply/archive/explore/sync/update）
.claude/skills/openspec-*/       OpenSpec 工作流 skill
build/                           构建素材与产物：tools/(工具链) docker/(Dockerfile 与 compose) scripts/(构建脚本) dist/(产物)
deploy/                          裸机 systemd 托管物料：systemd/（六份单元模板）+ install-systemd.sh（单元安装器）
web-client/                      Vue 3.5 + Vite 5 + Element Plus 控制台源码（ESLint/Vitest/Playwright；产物 web-client/dist，构建脚本同步到 internal/master/webui/dist 后内嵌进 master 二进制）
internal/master/webui/            控制台前端资源的 go:embed 包（dist/ 是构建产物目录，仓库只留 .gitkeep 占位）
```

## 调试与常用查询

- 管理员初始口令：**没有公开默认口令**。master 首次启动（用户表为空）时随机生成 16 位口令，写入配置文件同目录的 `admin_bootstrap.txt`（0600），启动输出只给路径不给口令；存量库里仍用公开默认口令的账号在启动时被自动轮换并写进同一文件。取回方式：`cat <配置目录>/admin_bootstrap.txt`（容器内为 `/data/admin_bootstrap.txt`）。忘了口令：`master --reset-admin-password`（会重置并重写引导文件），或启动时用 `--admin-password` / 环境变量 `XT_ADMIN_PASSWORD` 指定。顶栏「修改口令」可自助改密（需原口令），改密成功后引导文件里对应条目被删除。
- **口令以 bcrypt 单向哈希存储**（cost 10）：库里存的是哈希，明文不可逆，拿到 `master.db` 解不出全部口令。存量库里旧格式（`secure_key` 可逆 AES 密文）在启动时**原地升级为哈希**——口令本身不变、不进引导文件、不用重新登录；其中仍用公开默认口令的账号照旧轮换为随机口令。登录校验同时接受两种格式，存量库无需手工干预即可登录。
- **登录失败限流**：按「账号 + 来源 IP」双键计数，连续失败 5 次进入 15 分钟冷却，冷却期内一律拒绝（正确口令也不放行——否则冷却只是延迟提示）。计数只在 master 进程内存，重启即清空。
- 前端 `localhost:9528`（`.env.development` 的 `VITE_PROXY_TARGET` 指向 master；入口 `/#/login`）
- 添加节点失败？确认 IP 与端口指向 worker 的 **gRPC 监听端口**、密钥与 worker 终端输出的 16 位串一致；master 侧 `worker` 表里 `last_error` 会记录最近一次调用失败原因
- 想重新生成随机路由（含新前缀）：把对应 worker json 的 `route` 与 `routes` 字段清空重启（pty/nc 清空 `route` 与 `route_path`；**会使已生成木马/终端地址全部失联**）
- 想重新跑数据库迁移：删对应的 `.db` 文件重启（WAL 的 `-shm`/`-wal` 一并删）
- 未匹配路由返回伪装的安全狗拦截页（`sdk/safedog`），是预期行为，不要当成 bug
- 需要清理 worker 台账（例如 worker 改名后）：master 控制台 `/api/v1/c2/worker/remove`（admin），再用新名称重新添加
- worker 的 gRPC 调试可加 `-insecure-rpc` 关闭 TLS（仅本机）
- 任务结果在 http_bind_worker 库 `c2_task_log`；主机在 `c2_hostinfo`；回传文件在 fileworker 库 `file_sync`
- nc 反弹主机在 nc_worker 库 `nc_host`（`alive`/`connected_at` 有索引）；操作员终端凭证与 ring buffer 只在内存，重启即失效
- **nc 反弹端口有三道闸**：反弹端口对公网开放，此前任何能连上的人都会被登记成"受害主机"并截获操作员的全部击键。现在①按来源 IP 限流（桶 100、每秒补 60）②在线主机槽位封顶 2000、待登记接入封顶 256——攻击者用连接洪水顶不掉真实受害主机的槽位。真正的接入鉴权（凭据首行）见 OpenSpec 变更 `nc-ingress-credential`
- **系统日志表有行数上限**：六个进程的 `system_log` 统一保留最近 20000 行，超出按时间淘汰最旧的（写入时按 30 秒间隔节流裁剪）。此前无上限——握手失败、nc 接入等攻击者可反复触发的写入点能把节点库撑爆并淹没真正的运维日志
- 代理转发在 proxy_worker 库 `proxy_forward`（`status`/`listen_port` 有索引；`mode`/`exit_mode`/`relay_transport`/`upstream_link_id` 记录模式矩阵）；16 位转发 key 以节点本地密钥 `keys.local_key` 加密落库，互联通道口令同样加密落库，列表与日志不回显；控制隧道与流量统计只在内存；TOP 编排计划在 master 库 `proxy_top_plan`（含执行前快照与进度，不含凭据）
- **节点安装走手工路径**：平台不再提供自动部署器（`/c2/worker/deploy/*` 已下线，master 进程内不再持有目标机口令的解密能力）。装节点 = 目标机跑包内 `install.sh`（systemd 托管）+ 控制台「添加节点」录入 IP/gRPC 端口/16 位接入密钥。安装包要点：
  - 安装包二进制必须是 **ELF**（清单 `os` 含 linux 时校验二进制格式，Windows PE 会被拒）；在 Windows 上打包会丢执行位，`install.sh` 会在目标机补 `chmod 0755`
  - **同机装多个同类节点**：gRPC / 操作员面 / 数据面**三个监听端口都要换**（`rpc_listen` / `listen_api` / `listen_beacon`），否则撞端口；`install.sh` 会先做端口占用预检并直接报错，不会留下反复重启的僵尸服务
  - 目标机已有同类实例时，master 拨号会连到**旧实例**（其 access_key 与台账里录入的不一致）→ 报鉴权失败，先确认端口归属
  - 跨机部署只需新节点的 gRPC 端口对 master 可达；节点身份由它自己的 access_key 决定（`install.sh` 落 `key.txt`，master 用它添加节点）
- 全局执行日志在 master 库 `user_opt_log`（`action`/`target_id`/`user_opt_log_time` 有索引）；主机详情日志仍读 worker 的 `c2_task_log`，其 `username` 即操作人；两者互补
- nc 终端打不开？先确认 nc 节点在线、主机仍在列表且未被其他操作员占用（`occupied_by`），再检查 `public_addr` 是否是浏览器可达的地址
- **nc 反弹连不上？** 反弹端口现在要求**接入凭据**：受害端执行命令的首行必须带 `XVB1 <凭据>`，未带凭据的连接会被直接关掉（不登记主机记录）。凭据从主机详情页的「NC 反弹接入」入口生成——选 nc 节点与反弹端口，拿到可直接粘贴的反弹命令（`printf 'XVB1 <凭据>\n'; nc <地址>:<端口>`），可一键作为 0xA1 任务下发。凭据单次使用、10 分钟过期；旧命令（不带凭据）连上即被拒属预期。日志里能看到「接入认证失败：来源 <IP>：<原因>」
- 代理转发打不开？确认 proxy 节点在线、转发状态为「转发中」（等待后门说明 0xB5 未接入；exit_mode=worker/upstream 的转发不需要后门、状态直接为转发中）、监听端口在 `port_min/port_max` 内且（跨机部署时）防火墙放行；主机进程重启后由管理员点「重新下发」；`proxy_forward.last_error` 记录目标拨号/绑定失败原因。`transport=lateral` 的转发要求主机是内网叶子、后门含 `proxy_relay_v1`，且监听器 `lateral.relay.enabled=true` 的 allow 白名单覆盖代理节点 `public_addr`（否则监听器回 OPEN_ERR，任务日志有可读原因）
- 执行日志清空只允许 admin（`POST /api/v1/user/optlog/clear`），会留下 `action='log_clear'` 的墓碑；主机详情的「清空日志」只清 worker 任务日志，不影响全局执行日志
- 后门进程重启后，其主机会短暂显示为离线：监听器保留旧会话直到存活期到期（由后端上报的 sleep/jitter 推导，`clamp(sleep+sleep×jitter/100+60, 120s, 1800s)`，通常数分钟），期间后端重新握手会被拒绝。到期后自动恢复，**这是预期行为不是故障**；worker 系统日志里会有「已有活跃会话的主机标识被重新握手」的记录。容量上限在 http_bind_worker 配置的 `limits` 段（`max_sessions` 缺省 4096、`max_hosts` 缺省 20000）

## 部署

**Docker Compose（默认）**：`./build.sh up` 用 `build/docker/docker-compose.yml` 起六个 ubuntu:22.04 容器，前端与 Go 二进制都在容器内编译（多阶段 Dockerfile），宿主机只需 Docker。`XT_PUBLIC_HOST` 指定对外地址（写进后门/终端/文件直传/nc 终端/代理转发配置，默认 127.0.0.1 仅本机调试）；`XT_NC_SHELL_PORTS` 指定 nc 反弹端口（默认 4444，多端口需同步增加 compose 端口映射）；`XT_PROXY_FORWARD_PORTS` / `XT_PROXY_PORT_MIN` / `XT_PROXY_PORT_MAX` 指定代理转发端口区间（默认 30000–30099，操作员指定的端口必须落在区间内）。六容器：master 内置会话存储，http_bind_worker 带编译工具链，pty_worker / fileworker / nc_worker / proxy_worker 挂 `/data` 数据卷（配置、SQLite、key.txt、storage 均持久化）。同一 compose 网络内，前端添加节点可直接用服务名 `http_bind_worker:7910` / `pty_worker:7930` / `fileworker:7920` / `nc_worker:7940` / `proxy_worker:7950`；跨机部署填真实 IP。删数据卷等于重置节点身份（access_key 变化，需重新添加）。

**master 的配置在容器里是卷内生成的**：`build/docker/entrypoint-master.sh` 首启发现 `/data/config.json` 不存在时先跑一次 `--init`（**不带 `--force`**，force 会轮换 secure_key 使台账里已加密的接入密钥解不开），生成含随机 `session_key`/`secure_key` 的配置并落到 `master-data` 卷，再以同一路径正常启动。镜像与仓库都不再提供可用配置（仓库只有 `.example` 模板）；裸机发版包的 master 由 systemd 单元的 `ExecStartPre=` 首启生成，包内只带无密钥模板。入口脚本还把 `--public-host "$XT_PUBLIC_HOST"` 与 `--console-cert-dir /data/console-certs` 交给 `--init`（master 镜像里没有 jq/python，JSON 一律由 master 自己写），配置已存在时不改动。

**控制台默认明文，浏览器直连的数据面也是明文**：控制台与终端（`ws://`）、文件直传（`http://`）协议一致，不会被按混合内容拦截，终端与文件收发开箱可用。若运维把 `ssl.enabled` 置为 `true` 给控制台加密，这几个明文数据面在 https 页面里就属混合内容、浏览器会拦截——需要给它们配 TLS 反代并把 `public_addr` 写成 `wss://`/`https://`，或关掉控制台加密（详见 `docs/deployment.md` §5.4）。

**gRPC 管理端口默认只绑回环**：compose 把 7910/7920/7930/7940/7950 映射成 `127.0.0.1:PORT:PORT`（管理面不对外发布；进程间是明文，对外暴露等于把节点接入密钥摊开），业务数据面端口（8080 / 27001-27006 / 4444 / 代理转发区间）保持对外。master 与 worker 同在一个 compose 网络，走服务名直连，不受影响；要跨机直连某个 worker 的 gRPC 服务时把该端口改成 `PORT:PORT` 并用防火墙限制来源。

**容器以非 root 用户运行**：六个容器统一用固定 UID 10001 的 `xt` 用户运行，并设 `cap_drop: ALL` + `no-new-privileges`——容器内不保留任何 capability、不能经 setuid 提权。容器被拿下时攻击者拿不到 root，也读不到数据卷里的接入密钥与植入体产物。http_bind_worker 的 Go 工具链 `GOPATH`/`GOBIN` 相应改到 `/home/xt/go`（`/root/go` 对非 root 不可写）。**存量部署升级须先把六个数据卷属主 chown 到 10001**，否则新容器无权写库；全新部署不需要（新卷继承镜像里 `/data` 的属主）。详见 `docs/deployment.md` §4.5。

**从旧版本升级到容器部署时**：master 会在新卷里生成一份新的 `secure_key`，台账里旧节点接入密钥的密文随之失效——**必须在前端重新添加全部节点**（旧的 16 位接入密钥本身不变，worker 数据卷没删就还能用）。

**交付包（无 Docker）**：`./build.sh release` 产出**带版本号的交付目录** `build/dist/xuantong_release_v1.0.0/`——每个节点一个 zip（`master.zip`、`http_bind_worker.zip`、`fileworker.zip`、`pty_worker.zip`、`nc_worker.zip`、`proxy_worker.zip`）+ `SDK.zip` + `README.md` + `SHA256SUMS.txt`。master.zip 手工安装（带无密钥 `config.json`，`sudo ./install-systemd.sh` 渲染并安装 systemd 单元，单元的 `ExecStartPre=` 首启 `--init` 补随机密钥）；worker zip 是 `xt-package/1` 标准安装包（包根 `package.json` + `install.sh` + 无密钥 `config.json` + 二进制 + 单元模板 + `install-systemd.sh`，监听器节点另有 `beacons/` 与 `tools/` 编译工具链），在目标机上跑 `install.sh` 即可安装（systemd 托管），装完到控制台「添加节点」录入；SDK.zip 是 `sdk/` 源码套件（含 vendor）。旧形态 `--combined`（六节点合包）与 `--split` 已删除。

**systemd 是裸机节点服务的唯一托管方式**：目标机无 systemd、或安装身份不是 root（写 `/etc/systemd/system` 需要 root）时安装**明确失败**，不提供自管进程/看护循环回退（自管循环按进程名匹配会误判、多实例互相打架、且没有开机自启）。master 的单元带 `ExecStartPre=` 跑幂等 `--init`；worker 的单元**不带** `ExecStartPre=`——worker 的 `--init` 会把 16 位接入密钥打进 stdout，经单元落进日志文件即等于泄露，而 worker 首启本来就会自建配置与 `key.txt`。

## 版本策略（RPC）

proto 包名 `vb`，服务名不带版本号；worker 在 `GetStatus` 的 `WorkerStatus.spec` 中上报规范标识（内置 `http/v1` / `pty/v1` / `file/v1` / `nc/v1` / `proxy/v1`；第三方监听器节点自声明协议标识），master 添加节点时获取并落库。台账类别 `kind` 固定为五类（`listener`/`pty`/`file`/`nc`/`proxy`），协议身份由 spec 承载——监听器类别内可并存多种协议实现，master 的调用路径按类别组织。破坏性协议演进时新增并行服务，master 按 spec 路由，旧规范保留过渡期。详见 `docs/rpc-spec.md`。
