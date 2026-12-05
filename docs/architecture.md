# 玄同（Xuantong）平台架构

> 本篇是**面向阅读者的架构总览**：一张总览图 + 进程职责 + 端口矩阵 + 三平面模型 + 节点 SDK + 关键数据流 + 设计取舍。
> 规范性内容以 [`docs/rpc-spec.md`](rpc-spec.md) 与 `openspec/specs/*/spec.md` 为准；本篇不重复协议细节，只回答"这个平台长什么样、为什么这样长"。

![玄同平台架构总览](architecture.svg)

> 图片文件：[`architecture.svg`](architecture.svg)（矢量，可缩放）／[`architecture.png`](architecture.png)（位图，便于嵌入 README 或文档系统）。
> 源文件：[`architecture_gen.py`](architecture_gen.py)（纯 Python 标准库生成 SVG，无第三方依赖）：
> `python3 docs/architecture_gen.py docs/architecture.svg`

---

## 1. 一句话概括

**一个控制面中枢（master）+ 五类按能力切分的自治节点（worker）+ 一层让第三方自己造节点的 SDK。**

架构上只有一条主线：**"字节流不经过 master"**。

- master 只做**编排**（谁该做什么）与**铸发凭证**（谁可以直连哪个节点）；
- 真正的数据（终端字节、文件字节、转发流量）一律在**客户端与节点之间**直连；
- 后门热路径（心跳、取任务、回结果）全在 `http_bind_worker` 进程内完成，**零 RPC**；
- 节点**类别**与**协议身份**解耦：内置五类之外，第三方可用 `sdk/*` 造出同类别、不同协议的节点，master 无需为此改一行代码。

---

## 2. 六进程职责

| 进程 | 角色 | 说明 |
|---|---|---|
| `master` | 控制面中枢 | 唯一持有用户库与内置会话存储；控制台 API、MCP 接入面、节点台账、按需 RPC 调度、凭证铸发、审计、仪表盘汇总 |
| `http_bind_worker` | 监听器节点（内置 HTTP 实现） | 后门**控制面**监听（6 条路由）；主机/任务队列/结果自治；**后门编译**（工具链在本机）；流量塑形配置留在**本机 `profile` 段**（部署者自编，改配置重启生效） |
| `pty_worker` | 终端节点 | 超级终端会话中继：浏览器与被控端各自直连本节点，节点把两条连接对接成双向管道 |
| `fileworker` | 文件管理节点 | 六桶对象存储；操作员数据面（临时凭证直传）、后门数据面（一次性 token 直传）、curl 临时上传端点 |
| `nc_worker` | NC 节点 | 接管裸 TCP 反弹 shell；连接级主机记录 + 离线历史；操作员终端单次凭证、单主机单占用 |
| `proxy_worker` | 代理节点 | 端口转发：按操作员指定端口绑定监听器，后门凭 0xB5 建控制隧道，外部客户端流量经加密数据 WS 入目标 |

五类 worker **都不注册、不心跳、不持有会话存储**：worker 在 gRPC 就绪后打印 16 位接入密钥，由操作员在 master 前端按「IP + 端口 + 密钥」添加，master 现场拨号 `GetStatus` 探活并自动发现类别与公开端点。

### 2.1 类别（kind）与协议身份（spec）解耦

| 维度 | 字段 | 取值 | 谁决定 |
|---|---|---|---|
| 节点**类别** | `kind` | `listener` / `pty` / `file` / `nc` / `proxy` | 固定（SDK 硬编码，使用者写不错） |
| **协议身份** | `spec` | 内置 `http/v1`、`pty/v1`、`file/v1`、`nc/v1`、`proxy/v1`；第三方可自声明 `tcp/v1` 等 | 监听器节点由使用者声明，格式 `<协议名>/v<主版本>` |

- `ListenerWorkerService` 是**协议中立的通用监听器契约**：常规任务内容（type + content）由 master 拼好，经本服务下发与取果；**监听器与后门之间的传输、加密、握手、心跳由实现者自定**，契约不约束。`HostExec` 路径是唯一例外：监听器节点的指令注册表把操作员的整行指令翻译成任务（内置 `shell`→`0xA1`、`execute`→`0xB2`），`SendCommand.content` 对节点仍是不透明字节串。任务内容由 master 拼装这件事本身仍是"master 不关心协议"的实现。
- 内置实现走 HTTP 控制面（`spec=http/v1`）；第三方可走 TCP / DNS / 任何自定义通道，master 不感知、不需要改代码。
- **破坏性提示**：gRPC 服务名 `HttpWorkerService` → `ListenerWorkerService`，master 与全部监听器节点必须**同批升级**（旧节点探测失败时错误文案会点明这一点）；台账 `kind` 迁移是幂等的，存量节点不需要重新添加。

### 2.2 节点 SDK（`sdk/*`）

顶层 `sdk/` 为五类节点各提供一个可被**仓外模块**导入的 SDK 包：

| 包 | 面向 | 可选能力（实现即须声明 feature） |
|---|---|---|
| `sdk/listenerworker` | 监听器节点（**协议中立**，spec 由使用者声明） | `PagedLister`（`ListHostsPaged`）、`Builder`（`GetBuilderMenu` / `GeneratePayload`） |
| `sdk/ptyworker` | 终端节点 | — |
| `sdk/fileworker` | 文件管理节点 | `CurlUploadGranter`（临时上传凭证，面向只有 curl 的目标机） |
| `sdk/ncworker` | NC 节点 | `SessionReleaser`（释放尚未挂载的待接入预占） |
| `sdk/proxyworker` | 代理节点 | — |

- **使用者只实现业务接口**（`Service`），其余由 SDK 承担：身份声明（`kind` / `spec`）、`meta_json`、`capability_json`、`key.txt` 接入密钥、单令牌鉴权的 gRPC 装配、启动横幅。
- **可选能力必须配套声明**：实现了接口就必须声明对应 feature，声明了就必须实现——SDK 启动期校验，不一致直接启动失败。不实现则该 RPC 回 `UNIMPLEMENTED`，master 按既有降级路径处理（分页降级为整表列举后本地分页；生成菜单回全禁用菜单与原因）。
- **SDK 只覆盖 master 的 RPC 控制面**：终端 WS 端点、裸 TCP 反弹接管、文件直传端点、代理隧道，以及**后门侧的一切交互**，仍由实现者按 `docs/rpc-spec.md` 自行提供。
- SDK 不依赖平台主仓的 `internal/`（仓外模块无法导入），公共底座是 `sdk/workersdk`。SDK 是独立 Go 模块（`xuantong/sdk`），底座与它同住一个模块，全仓只有一份。
- **固定 RPC 与合规**：SDK 的规范标准在 `sdk/spec/`（RPC 总则、五类服务逐方法规范、监听器插件加载与载荷生成标准），机读契约 `spec/rpc-manifest.json` 从 proto 生成；`sdk/conformance` 在装配后校验方法集，`cmd/workercheck` 可对任意节点做外部合规检查。
- **最小示例**：`sdk/examples/listener-tcp` 是一个用 SDK 造的 **tcp 协议**监听器节点——它实现了九个必需方法，后门侧交互完全空缺，正说明"master 不关心监听器如何与后门交互"。示例同时演示 `0xA8` 插件加载任务的不透明中转与能力清单裁剪。跑起来后，启动横幅里的 16 位接入密钥就是操作员在 master 前端「节点管理」添加它时要填的东西。

---

## 3. 端口与协议矩阵

| 进程 | gRPC（管理面） | 业务端口 | 对外写入后门的路由 |
|---|---|---|---|
| `master` | —（不监听进程间 gRPC） | `:8080` 控制台 API + `/mcp` | — |
| `http_bind_worker` | `:7910` | `:27001` 后门控制面 | `API[0..5]`（6 条，控制面） |
| `pty_worker` | `:7930` | `:27004` 终端 WS | — |
| `fileworker` | `:7920` | `:27002` 操作员面 / `:27003` 后门数据面 | `RAPI[0..6]`（7 条，数据面） |
| `nc_worker` | `:7940` | `:4444` 裸 TCP 反弹（可多端口）/ `:27005` 终端 WS | — |
| `proxy_worker` | `:7950` | `:27006` 控制/数据隧道 + 转发端口区间 | — |

- **管理面默认只绑回环**：compose 把 7910–7950 映射为 `127.0.0.1:PORT:PORT`——进程间是**明文** gRPC，令牌过网可见，对外暴露等于把节点接入密钥摊开。跨机部署请走内网 / VPN / SSH 隧道。
- **路由前缀随机**：每条路由形如 `/<8位随机前缀>/<uuid>`，前缀由 `crypto/rand` 生成，后门编译期写死——改路由 = 存量载荷失联。
- **协议标识不带版本号**：worker 在 `GetStatus` 的 `WorkerStatus.spec` 声明 `http/v1` / `pty/v1` / `file/v1` / `nc/v1` / `proxy/v1`；新增**可选方法不升标识**（未实现的节点回 `UNIMPLEMENTED`，master 静默降级）。`spec` 同时是 master 判定"这类节点支持哪些能力"的依据，监听器节点可自声明 `tcp/v1` 等新协议标识。

---

## 4. 三平面模型

平台的所有**运行时**链路都能归到三个平面，这是理解整套设计的关键。第四条"线"——**节点 SDK**——是开发期装配层，不参与运行时数据流（见 §2.2）。

### 4.1 控制面（绿）— master → worker

- **传输**：**明文 gRPC**（不加密，也没有进程间证书与 CA）。
- **身份怎么来的**：只有一种凭据——每个节点自己的 16 位 `access_key`。master 调 worker 时带上该节点的密钥，worker 服务端只认它；没有部署级共享令牌，也没有双令牌。
  → 代价是密钥明文过网：抓到一次 gRPC 流量即得该节点的完全控制权。因此管理端口默认只绑回环，跨机部署必须走内网 / VPN / 隧道。
- **调用形态**：**按需拨号、用完即关、不缓存连接**。失败把 `last_error` 写回台账（前端据此显示离线原因）。
- **单令牌**：worker gRPC 服务端只接受自身 `access_key`（master 调用时携带）。
- **master 只经通用契约调用节点**：对监听器用的是协议中立的 `ListenerWorkerService`——master 决定"做什么、往哪台主机、内容是什么"，节点只负责把内容送达后门。节点与后门之间怎么交互，是节点自己的实现自由。

### 4.2 后门数据面（蓝）— beacon → 节点

- **控制面 v2**（`http_bind_worker`）：profile 驱动线上形态；外层挂载前缀与 method 来自 profile；请求带 `X-Beacon-Id`；**AES-256-GCM** 密封载荷；时间戳/nonce 防重放；上线走 **RSA-OAEP 两阶段握手**。支持 **URI 后缀池**（每条控制面路由挂精确路径 + `/*suffix` 通配）与**心跳 GET 化**。
- **数据面**（`fileworker`）：**AES-128-CBC v2 随机 IV**（`"v2:" + hex(IV ‖ CT)`），旧格式靠 `v2:` 前缀判别（**不能靠长度判别**，CBC 无认证）。
- **文件数据面用凭据握手换一次性会话密钥**：临时拉取凭据由**文件节点**独家铸造、只存节点内存（32 位十六进制，解码后 16 字节，正好是 AES-128 密钥长度）；master 只负责「向用户选定的文件节点申请 → 原样转发」，**不持有密钥材料、不参与加解密**。后门以凭据加密握手首帧，文件节点遍历内存凭据表逐把试解，命中即消费该凭据（单次使用）并签发一次性会话密钥；后续数据帧一律用会话密钥加密。凭据**不出现在任何明文通道**（请求头/查询串/帧内字段都没有）。
- **载荷身份**：每份编译产物带专属 `payload_salt` 与 `payload_key = HMAC(payload_secret, salt)`；握手材料长度判别两代格式，新格式尾部追加 salt + `proof`。监听器**校验通过才建会话**。

### 4.3 操作员数据面（橙）— 客户端 → 节点

| 通道 | 端点 | 凭证 |
|---|---|---|
| 超级终端 | `:27004` | 会话铸发的操作员侧 token，单次使用、TTL 10 分钟 |
| NC 终端 | `:27005` | 单主机单占用的单次凭证 |
| 文件直传 | `:27002` / `:27003` | `GrantOperatorAccess` 临时凭证，绑定桶+对象+方向 |
| 端口转发 | `:27006` + 转发端口 | 16 位转发 key |
| curl 临时上传 | `:27003` | 16 位一次性 key（受理即失效） |

> **唯一例外**：**AI 终端中转**（`host.terminal.relay.*` / `nc.relay.*`）的字节流**经 master**——纯 HTTP 的 AI 客户端持不住 WebSocket，master 只能自己持凭证直连 pty/nc 节点。浏览器路径不变，仍是直连。

---

## 5. 关键数据流

### 5.1 一次主机命令（最典型的一条）

```mermaid
sequenceDiagram
    autonumber
    participant B as 操作员浏览器
    participant M as master
    participant W as http_bind_worker
    participant X as 受控主机 beacon

    B->>M: POST /api/v1/c2/cmd {id, cmd}
    M->>M: PermGuard(host:op) + 审计
    M->>W: gRPC SendCommand（按需拨号，明文单令牌）
    W->>W: 任务入本地队列，生成唯一令牌（纳秒时间戳）写入报文字段 time
    X->>W: 控制面心跳取任务 API 1（密封载荷）
    W-->>X: 返回任务 0xA1 + 令牌
    X->>X: 执行命令
    X->>W: 任务结果回报 API 2，原样回带令牌
    W->>W: 按 (host_id, token) 精确回写 c2_task_log
    B->>M: POST /api/v1/c2/gettasklog
    M->>W: gRPC GetTaskResults
    W-->>M: 任务结果列表（已脱敏）
    M-->>B: 结果
```

**要点**：结果匹配用 `(host_id, token)`，**不是秒级时间戳**（旧版同秒多任务会互相串写）；master 全程不经手命令内容与结果内容。

### 5.2 任务分派与心跳（零 RPC 热路径）

```mermaid
flowchart LR
    subgraph W["http_bind_worker 进程内"]
        Q["任务队列<br/>（本地 SQLite c2_task_log）"]
        S["会话表<br/>（beacon_id → 会话密钥）"]
        A["主机表 c2_hostinfo"]
    end
    X["受控主机 beacon"] -->|"控制面 API 1 心跳取任务<br/>（HTTP + AES-GCM 密封）"| Q
    Q -->|"任务 + 令牌"| X
    X -->|"API 2 结果回报（带令牌）"| A
    S -.->|"会话密钥 · 存活期"| A
    M["master"] -->|"gRPC 仅在操作员请求时拨号"| A
```

心跳热路径**零 RPC**：master 只在操作员主动查看时才拨 `GetTaskResults`。代价是"后门进程重启后主机短暂显示离线"——监听器保留旧会话直到存活期到期（`clamp(sleep + sleep×jitter/100 + 60, 120s, 1800s)`），期间后端重新握手会被拒绝。**这是预期行为不是故障。**

### 5.3 文件投递 / 回传（0xA5 / 0xA6）

```mermaid
sequenceDiagram
    autonumber
    participant B as 操作员浏览器
    participant M as master
    participant F as fileworker
    participant X as 受控主机 beacon

    B->>M: POST /api/v1/c2/uploadtohost
    M->>F: gRPC GrantTransfer（铸发一次性 token，绑定桶+对象，TTL 600s）
    F-->>M: token
    M->>X: 经 http_bind_worker 下发 0xA5
    Note over M,X: 任务内容：数据面地址 | 一次性token | 落地文件名 | 目标目录
    X->>F: 数据面 RAPI 2 推送（token 在帧独立字段）
    F->>F: 落 sync 桶 + 登记 file_sync 元数据
    Note over X,F: 字节流不经 master
```

### 5.4 端口转发（0xB5）

```mermaid
sequenceDiagram
    autonumber
    participant B as 操作员浏览器
    participant M as master
    participant P as proxy_worker
    participant X as 受控主机 beacon
    participant E as 外部客户端

    B->>M: POST /api/v1/c2/proxy/create
    M->>P: gRPC CreateForward
    P-->>M: 控制 WS 地址 + 16 位转发 key + 公网端口
    M->>X: 经 http_bind_worker 下发 0xB5
    Note over M,X: 任务内容：代理节点控制ws地址 | 16位转发key | 目标地址 | 转发ID
    X->>P: 控制隧道 hello / proxyv1 → ready（后门主动出站）
    E->>P: 连公网转发端口
    P->>X: 数据 WS（帧密钥 = 代理节点按 stream 铸发的 stream_key）
```

### 5.5 横向投递（0xB8，一键 jump）

```mermaid
sequenceDiagram
    autonumber
    participant B as 操作员浏览器
    participant M as master
    participant W as 监听器节点
    participant F as 文件节点
    participant P as 父级后门
    participant T as 目标主机

    B->>M: POST /c2/lateral/exec（technique=psexec/ssh + 凭据）
    M->>F: GrantTransfer PUSH（trojan + temp 绑定 vb-lateral-<link_id>）
    M->>W: CreateLateralLink（technique + exec_options）
    W->>F: 叶子字节推 trojan 桶 + temp 桶（双推）
    W-->>M: object_key + temp_object_key + sha256
    M->>F: GrantTransfer PULL（temp 对象）
    M->>P: SendCommand 0xB8（凭据与 PULL 段掩码落库）
    M-->>B: 已受理（后台管线轮询结果）
    P->>F: RAPI[3] 分段拉取叶子（sha256 校验）
    P->>T: psexec：ADMIN$ 会话 + 写载荷 + SCM 服务创建/启动/删除<br/>ssh：口令认证 + 写入 + setsid 脱离启动
    P-->>W: 任务结果（步骤与落点，不含凭据）
    M->>P: （auto_start）GetLateralTask → SendCommand 0xB6
    T->>P: 叶子经管道/TCP 握手 → 上线为「内网」主机
```

**要点**：temp 桶语义「取走即删」复用注入分发的既有模式，不改任何桶权限；凭据密文
只存监听器节点（凭据本，HKDF 域分离密钥），master 只在编排时内存经手一次；0xB9 令牌
操纵（Windows）为 `token:` 凭据形态提供模拟身份，模拟跑在专用 LockOSThread 线程上。

### 5.6 MCP 危险操作审批

```mermaid
flowchart TD
    A["AI 调 tools/call（dangerous）"] --> B{"参数校验通过?"}
    B -->|否| F["记失败（mcp_call_stat）"]
    B -->|是| C["RiskCheck：内置清单 + 控制台追加清单<br/>逐次判档"]
    C -->|未命中| D["直接执行 → 记成功"]
    C -->|命中| E["落 pending 审批记录<br/>返回 approval_id → 记被拦截"]
    E --> G{"操作员在 #/mcp 批准?"}
    G -->|拒绝| H["记拒绝"]
    G -->|批准| I["CAS 保证只执行一次<br/>按 args_exec_json 忠实重放"]
    I --> D
```

**要点**：批准必须由**持有 `mcp:op` + 对应业务权限点**的操作员在控制台完成；MCP 面只提供**撤回**（`decide` 只接受 `reject`），防止 AI 自批自己发起的危险操作。

---

## 6. 鉴权与信任边界

| 主体 | 凭证 | 校验点 |
|---|---|---|
| 操作员浏览器 | 会话 token（AES-128-CBC 封装 `{Username, Role, Sign}`） | master 自校验；**权限按当前角色实时解析**，令牌里的 `Role` 仅作展示 |
| AI 客户端 | 16 位 MCP key（绑定创建者账号，无法改绑） | master 按该账号当前角色实时解析权限，fail-closed |
| master → worker | 每 worker 独立 `access_key`（准入） | 明文 Bearer 令牌；无进程间证书，通道不提供对端身份保证 |
| 第三方节点 → worker | 同上（由 SDK 自动装配，使用者不接触） | 同上；`kind` 固定不可填，`spec` 由使用者声明 |
| 后门 → 监听器 | RSA-OAEP 握手 + 会话密钥 + `payload_key` HMAC 证明 | 证明校验通过才建会话（失败不写 pending、不建主机行） |
| 后门 → 文件节点 | 一次性 token（16 位，内存态、用后即焚） | 绑定桶+对象+方向；temp 取完即删，file 取走不删源 |
| 操作员 → 节点 | 一次性凭证（终端 token / 对象凭证 / curl key / 转发 key） | 单次使用 + TTL；凭证本体只在创建响应回显一次 |

**fail-closed 是贯穿全系统的原则**：角色记录缺失或权限集不可解析 → 权限按**空集**处理并记系统日志，绝不回落成高权限默认角色；节点未声明能力 → 工具不出现。

### 6.1 能力清单：自述优先，而非并集

`WorkerStatus.capability_json`（字段 10，additive）承载 `xt-caps/v1` 清单。master 判定节点的有效能力时走**自述优先**：

- 节点有**合法自述** → 以自述为准，**未声明的操作视为不支持**；
- 节点**未自述**（旧二进制节点、清单为空或校验失败）→ 回落到该类别的内置缺省清单。

为什么不是"自述 ⊕ 内置"取并集：监听器可由第三方实现且协议各异——并集会把内置操作补回自述清单，让 MCP 工具面暴露节点实际不支持的操作。**注入、进程克隆这类危险操作被声明成可用，本身就是安全问题。** 内置节点自述的清单就是内置清单本身，自述优先对它等价；旧二进制节点不自述，走"未自述 → 内置缺省"路径，不会丢掉能力。

---

## 7. 关键设计取舍

| 取舍 | 选择 | 代价 / 收益 |
|---|---|---|
| 字节流是否经 master | **不经**（AI 终端中转除外） | master 负载与内存解耦，节点可水平扩展；代价是 master 无法做流级审计与拦截 |
| worker 是否回连 master | **不回连、不心跳** | 节点可部署在内网/无出网环境；代价是"节点在线状态"依赖按需探活，滞后 |
| 节点接入方式 | 操作员手动添加（IP + 端口 + 16 位密钥） | 免注册流程、天然防扫描；代价是扩容要手工操作 |
| 节点类别 vs 协议身份 | **`kind` 固定 + `spec` 自声明** | 一类节点可并存多种协议实现，master 不预设协议集合；代价是 master 与监听器节点必须同批升级 |
| 第三方节点怎么造 | **五类各一个 SDK 包**，使用者只实现业务接口 | 身份声明、单令牌装配、能力清单这些易错细节不必各写一遍；代价是 SDK 只覆盖控制面，数据面与后门侧交互仍要自己实现 |
| 能力清单语义 | **自述优先**（整体采用，不取并集） | 节点能裁剪不支持的操作，危险操作不会误报为可用；代价是"漏声明 = 不支持"，需要节点侧自律 |
| 控制面协议演进 | 服务名不带版本号 + `spec` 标识 | 可选新方法不升标识，旧节点免升级；代价是能力探测逻辑要显式处理 `UNIMPLEMENTED` |
| 塑形配置怎么改 | **本地配置 + 改配置重启生效**（远程下发整条下线） | 塑形是"节点与后门之间那一段"的实现细节，不该由 master 远程改写；代价是操作员要登机改文件，且要靠启动时的 `wire_break` 告警兜住"改了会让存量载荷失联" |
| 文件数据面密钥 | **每次传输一把**（文件节点握手签发） | 凭据与传输一一对应、用后即焚；代价是一次握手往返，且文件面是破坏性切换（后端与文件节点须同批升级） |
| 控制台加密 | **默认明文**（`ssl.enabled` 缺省 false） | 浏览器直连的数据面同为明文，不触发混合内容拦截；代价是控制台凭证明文传输（需运维显式开启并配反代） |
| 进程间加密 | **没有**（明文 gRPC + 单令牌） | 全局只剩一种凭据，不必跨节点对齐共享秘密；代价是接入密钥明文过网，跨机部署必须走内网 / VPN / 隧道 |

---

## 8. 与规范文档的关系

| 想了解 | 去哪 |
|---|---|
| RPC 方法、字段、语义 | [`docs/rpc-spec.md`](rpc-spec.md) |
| MCP 工具目录与路由映射 | [`docs/mcp-tools.md`](mcp-tools.md) |
| 节点 SDK 的用法与边界 | `sdk/*/sdk.go` 的包注释、`openspec/specs/worker-sdk/spec.md` |
| 部署形态、compose、裸机发版 | [`docs/deployment.md`](deployment.md) |
| 传输安全边界与残余风险 | [`docs/rpc-spec.md`](rpc-spec.md) §2.2 + [`docs/deployment.md`](deployment.md) §3.4 |
| BOF / Linux 插件包 | [`docs/plugin.md`](plugin.md)（平台侧）、[`sdk/spec/plugin-development.md`](../sdk/spec/plugin-development.md)（开发侧） |
| 能力级规格（事实来源） | `openspec/specs/*/spec.md` |

---

## 9. 维护

改协议、改路由、改端口都会让本图失效。改动后请同步更新：

1. 本图（重跑 `python3 docs/architecture_gen.py docs/architecture.svg` 后重新导出 PNG）；
2. [`docs/rpc-spec.md`](rpc-spec.md)；
3. `sdk/proto/*.proto` 与 Beacons 后门模板（三处必须同步，见 `CLAUDE.md` 硬规矩）。
