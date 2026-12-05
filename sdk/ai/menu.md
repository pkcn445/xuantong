<!-- 本文件由 `go run ./cmd/sdkguide -write-menu` 从 ai/catalog.json 生成，不要手改。 -->

# 玄同 Worker SDK 可选项菜单（1.0.0）

契约版本：`xt-worker-contract/v1`。玄同 Worker SDK 的 AI 可选项目录。所有可开发的项目与可附加的功能包都以本文件为唯一事实来源；菜单（ai/menu.md）由 cmd/sdkguide 生成，不允许手改。

> 本文件位于 `ai/` 下；文中出现的路径（如 `ai/prompts/...`、`spec/...`）均相对 **SDK 根目录**。

## 0. AI 先做这一步

读到本 SDK 的 AI agent 必须先列出项目与功能包菜单，等开发者选择后再写代码。

1. 先运行 `go run ./cmd/sdkguide` 取得菜单；不能执行 Go 时读 ai/menu.md。
2. 把菜单按「项目」「功能包」两组展示给开发者，给出 id、一句话用途、提示词路径。
3. 用一句话询问开发者：要开发哪个项目？需要附加哪些功能包？
4. 开发者未明确选择前，禁止创建或修改任何业务代码；可以先读文档、检查环境。
5. 选择后按顺序读 ai/prompts/<项目>.md 与 ai/packs/<功能包>.md，并按其中的验收步骤逐步执行。
6. 每次只做一个项目；跨项目工作（如 listener + beacon 成对开发）要拆成两个会话或两个阶段。

> 请选择要开发的项目（可选一个）与要附加的功能包（可多选）：

## 1. 项目（选一个）

| id | 项目 | 一句话 | 功能包 | 提示词 | 最低合规 |
|---|---|---|---|---|---|
| `worker-listener` | 监听器节点（协议中立） | 实现一个能被 master 添加、被操作员管理主机与下发任务的监听器节点；与后门之间的传输协议完全由你定义。 | capability-manifest, paged-list, builder, console, host-command, plugin-relay | `ai/prompts/worker-listener.md` | L2 |
| `worker-file` | 文件管理节点 | 实现七桶对象存储、元数据、三类直传授权与插件加工的 file 节点；文件字节流由目标端直连本节点数据面。 | capability-manifest, file-data-plane, curl-upload, credential-store | `ai/prompts/worker-file.md` | L2 |
| `worker-pty` | 终端节点 | 实现超级终端的会话中继：浏览器与被控端各自直连本节点的终端 WebSocket 端点，字节流不经 master。 | capability-manifest, terminal-plane | `ai/prompts/worker-pty.md` | L2 |
| `worker-nc` | NC 反弹主机节点 | 实现裸 TCP 反弹 shell 接管：连接级主机记录、离线历史、操作员终端凭证与一次性接入凭据。 | capability-manifest, nc-ops | `ai/prompts/worker-nc.md` | L2 |
| `worker-proxy` | 端口转发代理节点 | 实现固定目标（port）与 SOCKS5（RFC1928）两种监听模式、后门/本机/上游三种出口、端口探测与互联通道的代理节点：转发端口必须有客户端凭据（或 SOCKS5 用户名口令）才能使用。 | capability-manifest, proxy-tunnel | `ai/prompts/worker-proxy.md` | L2 |
| `beacon` | 植入体（beacon） | 实现运行在受控主机上的植入体：上线、心跳取任务、执行、回结果，并按任务内容直连文件/终端/代理/横向数据面。 | beacon-caps, file-data-plane, terminal-plane, proxy-tunnel | `ai/prompts/beacon.md` | 验收清单 |
| `plugin` | 插件（BOF / PE / ELF） | 产出平台可受理的插件包：BOF（Windows x64 COFF）、bof-pe（Windows x64 PE 映像）或 ELF（Linux），并声明分类与参数。 |  | `ai/prompts/plugin.md` | 验收清单 |
| `lateral` | 横向链路扩展 | 为监听器节点增加横向链路能力：父级中继、叶子载荷编译、链路台账与拓扑元数据，配合 sdk/lateral 协议包。 | builder, plugin-relay | `ai/prompts/lateral.md` | L3 |
| `package` | 标准安装包与交付 | 把节点打成 xt-package/1 安装包（包根即安装根、systemd 托管、xt-deploy/1 结果），供运维在目标机安装并登记。 |  | `ai/prompts/package.md` | L4 |

## 2. 功能包（按需附加，可多选）

| id | 功能包 | 适用项目 | 一句话 | 提示词 |
|---|---|---|---|---|
| `capability-manifest` | 能力清单与行为特征 | worker-listener, worker-file, worker-pty, worker-nc, worker-proxy | 正确声明 xt-caps/v1 能力清单与 meta_json.features：master 据此决定 MCP 工具、控制台入口与数据面编排是否对你开放（fail-closed）。 | `ai/packs/capability-manifest.md` |
| `paged-list` | 服务端分页列举主机 | worker-listener | 实现 ListHostsPaged：节点侧完成过滤、统计与分页；不实现时 master 降级为整表列举 + 本地分页。 | `ai/packs/paged-list.md` |
| `builder` | 载荷生成（builder-menu/v1） | worker-listener | 实现 GetBuilderMenu/GeneratePayload：返回标准五段式菜单，编译产物经一次性 push_grants 推文件节点数据面。 | `ai/packs/builder.md` |
| `console` | 节点控制台 | worker-listener | 实现 ConsoleExec：注册节点运维命令，master 节点管理页的「控制台」可执行；help 由 SDK 固定渲染。 | `ai/packs/console.md` |
| `host-command` | 主机后门指令 | worker-listener | 实现 HostExec：shell / execute / help + 自定义指令，master 把整行透传给节点，节点翻译成至多一条任务。 | `ai/packs/host-command.md` |
| `plugin-relay` | 插件加载不透明中转（0xA8） | worker-listener | 让节点的 SendCommand 能原样送达 0xA8 五段内容，并在 capability_json 声明 plugin.load；不解析、不消费凭据。 | `ai/packs/plugin-relay.md` |
| `file-data-plane` | 文件数据面（凭据握手 + 统一帧） | worker-file, beacon | 实现文件节点数据面与 beacon 客户端：一次性凭据握手、AES-GCM 会话、fsproto v2 统一帧、7 条数据面路由与 v3 密文。 | `ai/packs/file-data-plane.md` |
| `curl-upload` | 临时上传凭证（curl） | worker-file | 实现三个可选方法：为只有 curl 的目标机铸发 32 位一次性上传凭证，并提供独立随机上传端点。 | `ai/packs/curl-upload.md` |
| `credential-store` | 平台级凭据本 | worker-file | 实现四个可选方法：凭据本（cred 桶 + 元数据表）的增删查改；明文按需回显、密文用节点本地秘密派生密钥加密。 | `ai/packs/credential-store.md` |
| `terminal-plane` | 终端数据面（0xB3） | worker-pty, beacon | 实现超级终端：pty 节点铸发双侧凭证并承载终端 WebSocket 中继，beacon 持会话密钥接入并跑 v3 密文。 | `ai/packs/terminal-plane.md` |
| `nc-ops` | NC 操作员会话与接入凭据 | worker-nc | 实现 ReleaseOperatorSession 与 CreateAccessCredential，并完成一次性操作员凭证与裸 TCP 终端数据面。 | `ai/packs/nc-ops.md` |
| `proxy-tunnel` | 代理隧道与客户端凭据 | worker-proxy, beacon | 实现 0xB5 控制/数据隧道、per-stream 密钥、port/socks5 两种模式、beacon/worker/upstream 三种出口、横向中继传输、互联通道与端口探测：转发端口必须有客户端凭据（或 SOCKS5 用户名口令）才能使用。 | `ai/packs/proxy-tunnel.md` |
| `beacon-caps` | beacon 能力与任务契约（必选） | beacon | 按 xt-beacon/v1 实现 caps 注册表、任务目录、令牌回带、未知类型降级、panic 兜底与凭据不回显。 | `ai/packs/beacon-caps.md` |

## 3. 项目明细

### 监听器节点（协议中立）（`worker-listener`）

- **一句话**：实现一个能被 master 添加、被操作员管理主机与下发任务的监听器节点；与后门之间的传输协议完全由你定义。
- **交付物**：listener 节点二进制（可选再加 xt-package/1 安装包）；可被 master「节点管理」添加并稳定调用。
- **类别 / 规范标识**：`listener` / `开发者声明，形如 tcp/v1（内置 HTTP 实现为 http/v1）`
- **RPC 服务**：vb.ListenerWorkerService
- **方法数**：必需 10、可选 9（以 `spec/rpc-manifest.json` 为准）
- **最低合规**：L2
- **提示词**：`ai/prompts/worker-listener.md`
- **可用功能包**：capability-manifest, paged-list, builder, console, host-command, plugin-relay
- **关联项目**：lateral, beacon, package
- **必读**：[AGENTS.md ai/master-contract.md spec/rpc-contract.md spec/rpc/listenerworker.md spec/conformance.md]
- **参考示例**：examples/listener-tcp
- **验收命令**：cd sdk && go test ./...；go run ./cmd/workercheck -addr 127.0.0.1:7970 -key <16位接入密钥> -kind listener

### 文件管理节点（`worker-file`）

- **一句话**：实现七桶对象存储、元数据、三类直传授权与插件加工的 file 节点；文件字节流由目标端直连本节点数据面。
- **交付物**：file 节点二进制（可选安装包）；master、后门与浏览器都能按规范接入。
- **类别 / 规范标识**：`file` / `file/v1`
- **RPC 服务**：vb.FileWorkerService
- **方法数**：必需 13、可选 7（以 `spec/rpc-manifest.json` 为准）
- **最低合规**：L2
- **提示词**：`ai/prompts/worker-file.md`
- **可用功能包**：capability-manifest, file-data-plane, curl-upload, credential-store
- **关联项目**：beacon, package
- **必读**：[AGENTS.md ai/master-contract.md spec/rpc-contract.md spec/rpc/fileworker.md docs/rpc-spec.md spec/data-plane-cipher.md spec/conformance.md]
- **验收命令**：cd sdk && go test ./...；go run ./cmd/workercheck -addr 127.0.0.1:7920 -key <16位接入密钥> -kind file

### 终端节点（`worker-pty`）

- **一句话**：实现超级终端的会话中继：浏览器与被控端各自直连本节点的终端 WebSocket 端点，字节流不经 master。
- **交付物**：pty 节点二进制（可选安装包）；操作员可在主机详情打开超级终端。
- **类别 / 规范标识**：`pty` / `pty/v1`
- **RPC 服务**：vb.PtyWorkerService
- **方法数**：必需 3、可选 0（以 `spec/rpc-manifest.json` 为准）
- **最低合规**：L2
- **提示词**：`ai/prompts/worker-pty.md`
- **可用功能包**：capability-manifest, terminal-plane
- **关联项目**：beacon, package
- **必读**：[AGENTS.md ai/master-contract.md spec/rpc-contract.md spec/rpc/ptyworker.md spec/data-plane-cipher.md spec/conformance.md]
- **验收命令**：cd sdk && go test ./...；go run ./cmd/workercheck -addr 127.0.0.1:7930 -key <16位接入密钥> -kind pty

### NC 反弹主机节点（`worker-nc`）

- **一句话**：实现裸 TCP 反弹 shell 接管：连接级主机记录、离线历史、操作员终端凭证与一次性接入凭据。
- **交付物**：nc 节点二进制（可选安装包）；操作员可打开 nc 终端，反弹端可被接入凭据约束。
- **类别 / 规范标识**：`nc` / `nc/v1`
- **RPC 服务**：vb.NcWorkerService
- **方法数**：必需 6、可选 2（以 `spec/rpc-manifest.json` 为准）
- **最低合规**：L2
- **提示词**：`ai/prompts/worker-nc.md`
- **可用功能包**：capability-manifest, nc-ops
- **关联项目**：package
- **必读**：[AGENTS.md ai/master-contract.md spec/rpc-contract.md spec/rpc/ncworker.md spec/conformance.md]
- **验收命令**：cd sdk && go test ./...；go run ./cmd/workercheck -addr 127.0.0.1:7940 -key <16位接入密钥> -kind nc

### 端口转发代理节点（`worker-proxy`）

- **一句话**：实现固定目标（port）与 SOCKS5（RFC1928）两种监听模式、后门/本机/上游三种出口、端口探测与互联通道的代理节点：转发端口必须有客户端凭据（或 SOCKS5 用户名口令）才能使用。
- **交付物**：proxy 节点二进制（可选安装包）；操作员可创建/关闭/重新下发端口转发，并使用端口推荐、连通性测试与互联通道。
- **类别 / 规范标识**：`proxy` / `proxy/v1`
- **RPC 服务**：vb.ProxyWorkerService
- **方法数**：必需 7、可选 6（以 `spec/rpc-manifest.json` 为准）
- **最低合规**：L2
- **提示词**：`ai/prompts/worker-proxy.md`
- **可用功能包**：capability-manifest, proxy-tunnel
- **关联项目**：beacon, package
- **必读**：[AGENTS.md ai/master-contract.md spec/rpc-contract.md spec/rpc/proxyworker.md spec/data-plane-cipher.md spec/conformance.md]
- **验收命令**：cd sdk && go test ./...；go run ./cmd/workercheck -addr 127.0.0.1:7950 -key <16位接入密钥> -kind proxy；两个监听模式（port/socks5）与三种出口（beacon/worker/upstream）各跑通一次；ProbePort 推荐不长期占坑，ProbeForwardTarget 对 port/socks5 均可用

### 植入体（beacon）（`beacon`）

- **一句话**：实现运行在受控主机上的植入体：上线、心跳取任务、执行、回结果，并按任务内容直连文件/终端/代理/横向数据面。
- **交付物**：beacon 二进制（按目标平台编译）；与本 SDK 开发的监听器成对工作，也可对接内置监听器的第三方协议实现。
- **类别 / 规范标识**：`beacon` / `xt-beacon/v1（与你的监听器私有控制协议配合）`
- **RPC 服务**：无固定 RPC；你的监听器负责 ListenerWorkerService
- **验收**：自检清单通过 + 实机联调（主机上线、0xA1 命令、至少一个数据面能力）
- **提示词**：`ai/prompts/beacon.md`
- **可用功能包**：beacon-caps, file-data-plane, terminal-plane, proxy-tunnel
- **关联项目**：worker-listener, lateral, plugin
- **必读**：[AGENTS.md ai/master-contract.md spec/beacon-development.md spec/rpc-contract.md docs/rpc-spec.md]
- **参考示例**：examples/beacon-tcp, examples/listener-tcp
- **验收命令**：cd sdk && go build ./examples/beacon-tcp；实机：beacon 上线后 master 主机列表出现该主机，caps 与声明一致

### 插件（BOF / PE / ELF）（`plugin`）

- **一句话**：产出平台可受理的插件包：BOF（Windows x64 COFF）、bof-pe（Windows x64 PE 映像）或 ELF（Linux），并声明分类与参数。
- **交付物**：插件包 zip（单顶层目录 + config.json + 载荷）；可上传文件节点并由后门加载。
- **类别 / 规范标识**：`plugin` / `xt-plugin-contract/v1`
- **RPC 服务**：无 RPC；0xA8 由后门执行
- **验收**：pluginbuild 出包成功 + bofcheck 通过（BOF/PE）+ 实机加载一次
- **提示词**：`ai/prompts/plugin.md`
- **关联项目**：beacon, worker-file
- **必读**：[AGENTS.md ai/master-contract.md spec/plugin-development.md docs/rpc-spec.md]
- **参考示例**：examples/plugin-bof/msgbox, examples/plugin-bof/hostinfo, examples/plugin-elf/hostinfo
- **验收命令**：cd sdk && go run ./cmd/pluginbuild build -src <插件目录> -out <输出.zip>；cd sdk && go run ./cmd/bofcheck -src <已编译目录>

### 横向链路扩展（`lateral`）

- **一句话**：为监听器节点增加横向链路能力：父级中继、叶子载荷编译、链路台账与拓扑元数据，配合 sdk/lateral 协议包。
- **交付物**：实现 LateralProvider 的监听器节点（必须同时实现 Builder），以及可在链路上运行的叶子 beacon。
- **类别 / 规范标识**：`listener` / `lateral_v1 + xt-lateral/v1`
- **RPC 服务**：vb.ListenerWorkerService（4 个可选方法）
- **最低合规**：L3
- **提示词**：`ai/prompts/lateral.md`
- **可用功能包**：builder, plugin-relay
- **关联项目**：worker-listener, beacon
- **必读**：[AGENTS.md ai/master-contract.md spec/lateral-movement.md spec/rpc/listenerworker.md spec/beacon-development.md]
- **验收命令**：cd sdk && go test ./lateral/ ./listenerworker/；workercheck 对声明 lateral_v1 的节点检查 ListLateralLinks；实机：创建链路 → 叶子主机带 lateral 元数据上线 → 拓扑图出现边

### 标准安装包与交付（`package`）

- **一句话**：把节点打成 xt-package/1 安装包（包根即安装根、systemd 托管、xt-deploy/1 结果），供运维在目标机安装并登记。
- **交付物**：tar.gz 或 zip 安装包：package.json + install.sh + config.json 模板 + 二进制 + systemd 单元模板与安装器。
- **类别 / 规范标识**：`package` / `xt-package/1`
- **RPC 服务**：无 RPC
- **最低合规**：L4
- **提示词**：`ai/prompts/package.md`
- **关联项目**：worker-listener, worker-file, worker-pty, worker-nc, worker-proxy
- **必读**：[AGENTS.md ai/master-contract.md docs/worker-package.md spec/conformance.md]
- **验收命令**：在目标机以 root 执行 install.sh，检查输出末行 xt-deploy/1 JSON；systemctl is-active <单元名> 与 gRPC 端口同时就绪；在 master 添加节点并探活

## 4. 功能包明细

### 能力清单与行为特征（`capability-manifest`）

- **一句话**：正确声明 xt-caps/v1 能力清单与 meta_json.features：master 据此决定 MCP 工具、控制台入口与数据面编排是否对你开放（fail-closed）。
- **适用项目**：worker-listener, worker-file, worker-pty, worker-nc, worker-proxy
- **面向**：所有 worker 节点实现者（建议所有项目先读）
- **提示词**：`ai/packs/capability-manifest.md`
- **行为特征**：builder_v1, console_v1, host_command_v1, lateral_v1, lateral_relay_v1, dp_key_v1, cred_handshake_v1, cred_store_v1, proxy_stream_key_v1, socks5_v1, upstream_v1, port_probe_v1, fs_proto_v2
- **规范**：spec/rpc-contract.md, spec/rpc/listenerworker.md
- **master 侧效果**：能力清单是 MCP 工具目录与操作员入口的来源；features 是数据面编排的门控。声明与实现不一致会导致启动失败（SDK 校验）或工具不可用（fail-closed）。

### 服务端分页列举主机（`paged-list`）

- **一句话**：实现 ListHostsPaged：节点侧完成过滤、统计与分页；不实现时 master 降级为整表列举 + 本地分页。
- **适用项目**：worker-listener
- **面向**：监听器节点
- **提示词**：`ai/packs/paged-list.md`
- **新增 RPC**：ListHostsPaged
- **规范**：spec/rpc/listenerworker.md
- **master 侧效果**：master 优先调用；UNIMPLEMENTED 时降级为 ListHosts 整表 + master 侧过滤分页，不写节点离线原因。

### 载荷生成（builder-menu/v1）（`builder`）

- **一句话**：实现 GetBuilderMenu/GeneratePayload：返回标准五段式菜单，编译产物经一次性 push_grants 推文件节点数据面。
- **适用项目**：worker-listener
- **面向**：监听器节点（横向链路的前置能力）
- **提示词**：`ai/packs/builder.md`
- **新增 RPC**：GetBuilderMenu, GeneratePayload
- **行为特征**：builder_v1
- **规范**：spec/listener-builder.md, spec/rpc/listenerworker.md
- **master 侧效果**：features 含 builder_v1 时节点列表与生成器页显示「编译」徽标；未实现时 master 显示全禁用菜单并提示升级。

### 节点控制台（`console`）

- **一句话**：实现 ConsoleExec：注册节点运维命令，master 节点管理页的「控制台」可执行；help 由 SDK 固定渲染。
- **适用项目**：worker-listener
- **面向**：监听器节点
- **提示词**：`ai/packs/console.md`
- **新增 RPC**：ConsoleExec
- **行为特征**：console_v1
- **规范**：spec/rpc/listenerworker.md
- **master 侧效果**：features 含 console_v1 时显示控制台徽标；未实现时返回可读业务提示，不写离线原因。

### 主机后门指令（`host-command`）

- **一句话**：实现 HostExec：shell / execute / help + 自定义指令，master 把整行透传给节点，节点翻译成至多一条任务。
- **适用项目**：worker-listener
- **面向**：监听器节点
- **提示词**：`ai/packs/host-command.md`
- **新增 RPC**：HostExec
- **行为特征**：host_command_v1
- **规范**：spec/rpc/listenerworker.md, spec/beacon-development.md
- **master 侧效果**：主机详情「后门指令」入口依赖 HostExec；未实现时返回可读错误，不写离线原因。

### 插件加载不透明中转（0xA8）（`plugin-relay`）

- **一句话**：让节点的 SendCommand 能原样送达 0xA8 五段内容，并在 capability_json 声明 plugin.load；不解析、不消费凭据。
- **适用项目**：worker-listener
- **面向**：监听器节点
- **提示词**：`ai/packs/plugin-relay.md`
- **规范**：spec/listener-plugin-loading.md, spec/rpc/listenerworker.md
- **master 侧效果**：能力清单含 plugin.load 且通道确实能送达 0xA8 时，master 才向你的主机暴露插件加载工具；未声明即隐藏（fail-closed）。

### 文件数据面（凭据握手 + 统一帧）（`file-data-plane`）

- **一句话**：实现文件节点数据面与 beacon 客户端：一次性凭据握手、AES-GCM 会话、fsproto v2 统一帧、7 条数据面路由与 v3 密文。
- **适用项目**：worker-file, beacon
- **面向**：文件节点实现者（节点侧）或 beacon 作者（客户端侧）
- **提示词**：`ai/packs/file-data-plane.md`
- **行为特征**：cred_handshake_v1, fs_proto_v2
- **规范**：spec/rpc/fileworker.md, spec/beacon-development.md, spec/data-plane-cipher.md, docs/rpc-spec.md
- **master 侧效果**：file 节点声明 cred_handshake_v1 才编排文件/插件/注入类任务；beacon 声明 file_cred_v1 / file_proto_v2 才收到 0xA5/0xA6/0xA8 等任务（master 与文件节点双侧 fail-closed）。

### 临时上传凭证（curl）（`curl-upload`）

- **一句话**：实现三个可选方法：为只有 curl 的目标机铸发 32 位一次性上传凭证，并提供独立随机上传端点。
- **适用项目**：worker-file
- **面向**：文件节点实现者
- **提示词**：`ai/packs/curl-upload.md`
- **新增 RPC**：GrantCurlUpload, ListCurlUploads, RevokeCurlUpload
- **规范**：spec/rpc/fileworker.md, docs/rpc-spec.md
- **master 侧效果**：未实现时控制台申请凭证提示「文件节点未升级」，不写离线原因；能力清单不得声明 file.curlkey.*。

### 平台级凭据本（`credential-store`）

- **一句话**：实现四个可选方法：凭据本（cred 桶 + 元数据表）的增删查改；明文按需回显、密文用节点本地秘密派生密钥加密。
- **适用项目**：worker-file
- **面向**：文件节点实现者
- **提示词**：`ai/packs/credential-store.md`
- **新增 RPC**：PutCredential, ListCredentials, GetCredential, DelCredential
- **行为特征**：cred_store_v1
- **规范**：spec/rpc/fileworker.md, docs/rpc-spec.md
- **master 侧效果**：features 含 cred_store_v1 才向控制台/MCP 暴露凭据本；cred 桶对所有数据面凭据拒绝。

### 终端数据面（0xB3）（`terminal-plane`）

- **一句话**：实现超级终端：pty 节点铸发双侧凭证并承载终端 WebSocket 中继，beacon 持会话密钥接入并跑 v3 密文。
- **适用项目**：worker-pty, beacon
- **面向**：终端节点实现者（节点侧）或 beacon 作者（被控端侧）
- **提示词**：`ai/packs/terminal-plane.md`
- **行为特征**：dp_key_v1
- **规范**：spec/rpc/ptyworker.md, spec/beacon-development.md, spec/data-plane-cipher.md, docs/rpc-spec.md
- **master 侧效果**：pty 节点声明 dp_key_v1 且主机 caps 含 dp_key_v1 才编排超级终端；否则 fail-closed 不显示入口。

### NC 操作员会话与接入凭据（`nc-ops`）

- **一句话**：实现 ReleaseOperatorSession 与 CreateAccessCredential，并完成一次性操作员凭证与裸 TCP 终端数据面。
- **适用项目**：worker-nc
- **面向**：NC 节点实现者
- **提示词**：`ai/packs/nc-ops.md`
- **新增 RPC**：ReleaseOperatorSession, CreateAccessCredential
- **规范**：spec/rpc/ncworker.md, docs/rpc-spec.md
- **master 侧效果**：未实现释放时 master 等凭证 TTL 到期；未实现接入凭据时提示节点未升级，不写离线原因。

### 代理隧道与客户端凭据（`proxy-tunnel`）

- **一句话**：实现 0xB5 控制/数据隧道、per-stream 密钥、port/socks5 两种模式、beacon/worker/upstream 三种出口、横向中继传输、互联通道与端口探测：转发端口必须有客户端凭据（或 SOCKS5 用户名口令）才能使用。
- **适用项目**：worker-proxy, beacon
- **面向**：代理节点实现者（节点侧）或 beacon 作者（0xB5 客户端侧）
- **提示词**：`ai/packs/proxy-tunnel.md`
- **新增 RPC**：GetClientKey, ProbePort, ProbeForwardTarget, CreateUpstreamLink, ListUpstreamLinks, RemoveUpstreamLink
- **行为特征**：proxy_stream_key_v1, socks5_v1, upstream_v1, port_probe_v1
- **规范**：spec/rpc/proxyworker.md, spec/beacon-development.md, spec/data-plane-cipher.md, docs/rpc-spec.md
- **master 侧效果**：proxy 节点声明 proxy_stream_key_v1（必需；socks5 模式加 socks5_v1、本机/上游出口与互联通道加 upstream_v1、端口探测加 port_probe_v1）且主机 caps 含 proxy_stream_key_v1（socks5 另需 proxy_socks_v1、lateral 传输另需 proxy_relay_v1）才编排对应能力。

### beacon 能力与任务契约（`beacon-caps`）

- **一句话**：按 xt-beacon/v1 实现 caps 注册表、任务目录、令牌回带、未知类型降级、panic 兜底与凭据不回显。
- **适用项目**：beacon
- **面向**：beacon 作者
- **提示词**：`ai/packs/beacon-caps.md`
- **规范**：spec/beacon-development.md, docs/rpc-spec.md
- **master 侧效果**：caps 是 master 下发门控的唯一依据：有门控的能力未声明即不下发；声明不实会导致任务失败。

## 5. 文档与工具

- `AGENTS.md`：AI agent 总入口：强制先列菜单再开发
- `ai/README.md`：AI 文档体系说明与使用方法（给人看）
- `ai/master-contract.md`：没有 master 源码时的 master 侧行为契约摘要
- `ai/menu.md`：由 catalog 生成的菜单（只读，不要手改）
- `ai/workflow.md`：与 AI agent 协作的工作流与可复制提示词模板
- `cmd/bofcheck/`：BOF 黑盒检查 CLI
- `cmd/pluginbuild/`：插件包构建与校验 CLI
- `cmd/sdkguide/`：本菜单的生成与校验工具
- `cmd/workercheck/`：节点黑盒合规检查 CLI
- `docs/rpc-spec.md`：平台 RPC 通讯规范分发副本（事实来源为主仓）
- `docs/worker-package.md`：xt-package/1 安装包规范
- `proto/`：protobuf 消息与服务（线上格式事实来源）
- `spec/README.md`：规范体系、契约版本与阅读顺序
- `spec/beacon-development.md`：beacon 开发规范（caps、任务目录、数据面）
- `spec/conformance.md`：合规等级与 workercheck 用法
- `spec/data-plane-cipher.md`：数据面密文格式与协商
- `spec/lateral-movement.md`：横向链路标准（xt-lateral/v1）
- `spec/listener-builder.md`：builder-menu/v1 载荷生成标准
- `spec/listener-plugin-loading.md`：0xA8 插件加载的监听器义务
- `spec/plugin-development.md`：插件包开发标准（BOF/PE/ELF、分类、参数打包）
- `spec/rpc-contract.md`：五套服务的固定总则（鉴权/错误/GetStatus/禁止事项）
- `spec/rpc-manifest.json`：从 proto 生成的机读方法表
- `spec/rpc/fileworker.md`：文件节点逐方法规范
- `spec/rpc/listenerworker.md`：监听器逐方法规范
- `spec/rpc/ncworker.md`：NC 节点逐方法规范
- `spec/rpc/proxyworker.md`：代理节点逐方法规范
- `spec/rpc/ptyworker.md`：终端节点逐方法规范
- `templates/install-systemd.sh`：systemd 单元安装器模板
- `templates/install-worker.sh`：安装脚本模板（xt-package/1）

## 6. 维护校验

- `go run ./cmd/sdkguide -check`
- `cd sdk && go test ./...`
- `cd sdk && go vet ./...`
- `cd sdk && go run ./cmd/sdkguide -write-menu`
