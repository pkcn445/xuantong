# 玄同（Xuantong）

> 面向**授权红队演练与安全教学**的 C2（Command & Control）管控平台

[![version](https://img.shields.io/badge/version-1.0.0-blue.svg)](https://github.com/pkcn445/xuantong/releases/tag/v1.0.0)
[![license](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)
[![go](https://img.shields.io/badge/Go-1.27-00ADD8.svg?logo=go)](go.mod)
[![node](https://img.shields.io/badge/Node-22-339933.svg?logo=node.js)](web-client/package.json)

玄同由 **Go 后端 + Vue 3.5 深色控制台**组成，采用 **master + 五类 worker** 的分布式架构：
master 只负责控制台 API、MCP 接入、权限与节点台账；后门回连、终端会话、文件收发、NC 反弹与
端口转发都在各自的 worker 节点上**自治完成**，数据面字节流**不经过 master**。

- **节点自治**：worker 启动不注册、没有周期心跳；后门心跳、取任务、回结果全部在
  `http_bind_worker` 进程内闭环。
- **单一凭据**：全局只有一种进程间凭据——每个节点自己的 16 位接入密钥；没有部署级共享令牌、
  没有进程间证书。
- **按需拨号**：master 只在业务调用时拨号 worker，用完即关，不缓存连接。
- **数据面旁路**：浏览器与被控端直连 pty / file / nc / proxy 节点，master 不转发字节流。
- **AI 原生**：内置 MCP 接入面（129 个工具）、SDK AI 开发入口与 DSH 操作台插件。
- **开箱即用**：六节点 Docker Compose、裸机交付包与 systemd 单元，控制台前端内嵌进 master 二进制。

> ⚠️ 本项目只应在取得**明确书面授权**的资产与隔离实验环境中使用。
> 使用者需自行确认授权范围，并对使用行为承担全部责任。

## 目录

- [架构总览](#架构总览)
- [进程与端口](#进程与端口)
- [核心设计](#核心设计)
- [数据流](#数据流)
- [运行截图](#运行截图)
- [五类 worker 节点](#五类-worker-节点)
- [控制台与权限模型](#控制台与权限模型)
- [MCP 接入面](#mcp-接入面)
- [SDK、插件与 DSH 插件](#sdk插件与-dsh-插件)
- [快速开始（Docker Compose）](#快速开始docker-compose)
- [本地开发](#本地开发)
- [构建与发版](#构建与发版)
- [版本与协议](#版本与协议)
- [目录结构](#目录结构)
- [文档](#文档)
- [安全基线](#安全基线)
- [参与贡献](#参与贡献)
- [许可证](#许可证)

## 架构总览

```mermaid
flowchart TB
    subgraph OPS["操作员侧"]
        UI["浏览器<br/>Vue 3.5 控制台"]
        AI["AI 客户端<br/>MCP / JSON-RPC"]
    end

    M["master :8080<br/>控制台 API · 内嵌 WebUI · MCP<br/>会话与权限 · 节点台账 · 任务编排"]

    subgraph WK["worker 节点（可分布部署）"]
        H["http_bind_worker · 监听器节点<br/>:27001 后门回连 · :7910 gRPC"]
        P["pty_worker · 终端节点<br/>:27004 数据面 · :7930 gRPC"]
        F["fileworker · 文件节点<br/>:27002/:27003 数据面 · :7920 gRPC"]
        N["nc_worker · NC 节点<br/>:4444 反弹 · :27005 终端 · :7940 gRPC"]
        X["proxy_worker · 代理节点<br/>:27006 隧道 · :7950 gRPC · 转发端口"]
    end

    T["受控主机 / 后门"]
    E["外部客户端"]

    UI -->|"HTTPS /api/v1"| M
    AI -->|"HTTPS /mcp"| M
    M -.->|"gRPC 按需拨号<br/>携带节点 access_key"| H
    M -.-> P
    M -.-> F
    M -.-> N
    M -.-> X

    T <-->|"HTTP 轮询：心跳 / 取任务 / 回结果"| H
    T <-->|"终端 WebSocket 直连"| P
    T <-->|"文件数据面直连"| F
    UI <-->|"终端 WebSocket 直连"| P
    UI <-->|"文件直传"| F
    N <-->|"裸 TCP 反弹"| T
    E <-->|"转发端口 / SOCKS5"| X
```

图中**实线**是控制面（经 master 编排），**虚线**是 master 到节点的按需 gRPC，**双向箭头**是
旁路 master 的数据面直连。master **不监听进程间 gRPC**，也不承载任何终端或文件字节流。

## 进程与端口

| 进程 | 角色 | 数据面监听 | gRPC 管理口 |
|---|---|---|---|
| `master` | 控制台 API、WebUI（`go:embed`）、MCP、会话/权限、节点台账、任务编排 | `:8080`（HTTP/HTTPS） | —（不监听） |
| `http_bind_worker` | 监听器节点：后门回连、任务队列、结果存储、后门编译、流量塑形 | `:27001` | `:7910` |
| `pty_worker` | 终端节点：浏览器 ↔ 被控端终端会话中继 | `:27004` | `:7930` |
| `fileworker` | 文件节点：七桶对象存储、凭据本、curl 一次性上传 | `:27002` 操作员 / `:27003` 被控端 | `:7920` |
| `nc_worker` | NC 节点：裸 TCP 反弹 shell、连接级主机记录、终端 | `:4444`（可多端口）/ `:27005` | `:7940` |
| `proxy_worker` | 代理节点：端口转发 / SOCKS5 / 互联通道 / 横向中继 | `:27006` 隧道 + 操作员指定转发端口 | `:7950` |

> 生产部署默认把 gRPC 管理口绑在回环，跨机部署走内网 / VPN / SSH 隧道；端口矩阵与网络放行规则见
> [docs/deployment.md](docs/deployment.md) §2.2。

## 核心设计

### 1. 节点不注册、没有周期心跳

worker 启动时**不产生任何指向 master 的 RPC**，也不发心跳。节点由操作员在控制台「节点管理」
按 **IP、gRPC 端口、16 位接入密钥**添加：master 现场拨号 `GetStatus` 鉴权并自动发现类型、名称、
公开端点与能力清单（`capability_json`），落台账（SQLite），重启不丢。

### 2. 全局只有一种进程间凭据

每个节点首启生成自己的 16 位 `access_key`（`key.txt`，0600）。master 调 worker 时携带该密钥，
worker 服务端只认这一个令牌：

- 没有部署级共享令牌，没有双令牌，没有进程间证书；
- 进程间 gRPC 是**明文**，密钥随每次调用过网——所以管理口默认只绑回环；
- 控制台 https 与后门控制面 profile TLS 是另外两条链路，不受影响。

> 设 `XT_HIDE_ACCESS_KEY=1` 可让 worker 启动时只打印 `key.txt` 路径、不打印密钥本体
> （容器日志/journald 常被集中收集）。

### 3. 按需拨号、用完即关

master → worker 的每次业务调用都是**现场拨号 + 调用 + 关闭**，不缓存连接。传输层失败或密钥
校验失败时把 `last_error` 写回台账（前端显示离线原因）；节点已应答的业务结果（如
`NOT_FOUND`）不算离线。

### 4. 数据面直连，字节流不经过 master

- 终端：浏览器与被控端各自直连 pty / nc 节点，节点把两条连接对接成双向管道；
- 文件：操作员与被控端凭 master 铸发的一次性凭据直连 fileworker 上传/下载；
- 代理：外部客户端凭独立客户端凭据换绑定源 IP 的短期票据（或 SOCKS5 用户名口令）后直连代理节点。

master 只铸发凭据与地址，**不转发数据**；凭证只存内存、用后即失效。

### 5. 热路径零 RPC

后门心跳、取任务、回结果全部在 `http_bind_worker` 进程内完成，不经过 master。待执行任务
**节点级上限 50 条**，队列满时拒绝并在主机执行日志留痕；控制台 `queue` 可查队列、
`queue cancel <任务ID>` 可取消未执行任务。

### 6. 控制面默认明文，加密显式开启

控制台默认以 **HTTP 明文**提供服务（`ssl.enabled=false`）。开启 https 后，浏览器直连的终端
（`ws://`）与文件直传（`http://`）会被按混合内容拦截，必须同时给数据面配 TLS 反向代理并把
`public_addr` 写成 `wss://` / `https://`，详见 [docs/deployment.md](docs/deployment.md) §5.4。

## 数据流

### 任务下发与回传（后门热路径）

```mermaid
sequenceDiagram
    autonumber
    participant O as 操作员
    participant M as master
    participant H as http_bind_worker
    participant B as 后门

    O->>M: POST /api/v1/c2/cmd
    M->>H: SendCommand（gRPC，按需拨号）
    H->>H: 任务入队（节点级上限 50）
    H-->>M: 已受理
    B->>H: 心跳轮询取任务
    H-->>B: 下发任务
    B->>H: 回传结果
    O->>M: 打开主机执行日志
    M->>H: GetTaskResults（gRPC）
    H-->>M: 结果（落库前凭据脱敏）
```

### 文件收发（直传不经过 master）

```mermaid
sequenceDiagram
    autonumber
    participant C as 浏览器 / 后门
    participant M as master
    participant F as fileworker

    C->>M: 请求上传 / 下载 / 取件
    M->>F: GrantTransfer / GrantOperatorAccess（gRPC）
    F-->>M: 一次性凭据（绑定分区、对象与权限）
    M-->>C: 凭据 + 数据面地址
    C->>F: 数据面直连（HTTP / WebSocket）
    Note over C,F: 文件字节流不经过 master，凭据用后即失效
```

### 终端会话（双侧直连）

```mermaid
sequenceDiagram
    autonumber
    participant B as 浏览器
    participant M as master
    participant N as pty / nc 节点
    participant T as 被控端

    B->>M: 请求终端会话
    M->>N: CreateSession（gRPC）
    N-->>M: 双侧一次性凭据
    M-->>B: 操作员 token + WS 地址
    B->>N: WebSocket 直连（终端字节流）
    T->>N: 后门侧 WebSocket 直连
    Note over B,N: 字节流不经过 master；nc 关闭弹窗只断开操作员，不终止反弹 shell
```

## 运行截图

> 以下截图来自测试环境：1 个 master + 7 个 worker 节点（含第三方 `tcp/v1` 监听器）、Windows / Linux 受控主机与横向内网链路。

### 控制台总览

![仪表盘：平台总览、资源监控、节点统计与任务趋势](docs/screenshots/dashboard.png)

### 节点管理

节点台账按五类展示规范标识、在线状态、资源摘要与「编译 / 控制台」能力徽标：

![节点管理](docs/screenshots/workers.png)

### 主机管理与网络拓扑

受控主机按入口根分组展示直连与内网子级；网络拓扑用等距 3D 图标区分直连 / 内网 / 孤儿 / 待接入，
边上标注传输与技术（如 `TCP · 手动`）：

![受控主机（会话树）](docs/screenshots/hosts.png)

![网络拓扑](docs/screenshots/host-topology.png)

### 主机详情

基本信息、睡眠间隔调整、会话概览、链路拓扑与快捷跳转：

![主机详情](docs/screenshots/host-detail.png)

### 后门生成器

按监听器 / 目标系统 / 架构选择载荷类型，产物统一保存到文件管理节点的后门产物分区：

![后门生成器](docs/screenshots/implant.png)

### 文件管理

桶视图、节点信息与存储占用；凭据本与 curl 上传凭证独立成页签：

![文件管理](docs/screenshots/files.png)

### 代理管理

代理列表汇总转发状态、访问入口、SOCKS5 标记与流量；拓扑编排按代理节点绘出已建主机、
待建主机与横向链路：

![代理列表](docs/screenshots/proxy.png)

![拓扑编排](docs/screenshots/proxy-topology.png)

### MCP 服务管理

服务状态、审批 TTL、调用统计与按工具明细：

![MCP 服务管理](docs/screenshots/mcp.png)

### 执行日志

全平台变更操作审计，按操作人 / 类型 / 时间筛选：

![执行日志](docs/screenshots/logs.png)

## 五类 worker 节点

| 类型 | 进程 | 关键能力 |
|---|---|---|
| 监听器节点 | `http_bind_worker` | 后门回连与任务队列、主机/结果自治、**本机编译后门**、流量塑形；不承载 PTY |
| 终端节点 | `pty_worker` | 超级终端会话中继；会话凭证按会话铸发（后门侧 32 位 hex + 操作员 token，单次使用、TTL 10 分钟） |
| 文件节点 | `fileworker` | 七桶对象存储（含凭据本 `cred` 桶）、操作员/被控端数据面、curl 一次性上传、临时上传凭证 |
| NC 节点 | `nc_worker` | 裸 TCP 反弹接管（多端口）、连接级主机记录与离线历史、单主机终端占用；反弹须带一次性接入凭据（首行 `XVB1 <token>`） |
| 代理节点 | `proxy_worker` | 动态端口/SOCKS5（RFC1928）转发、三种出口（后门 / 节点本机 / 互联通道）、横向 `OPEN(connect)` 中继、代理 TOP 编排 |

**监听器节点是后门编译节点**：编译工具链（Go / garble / UPX / Mangle，stager 另需 mingw）在它
本机，不在 master；`GetBuilderMenu` 是编译可用性的权威探测，缺工具链时给全禁用菜单与原因。

**第三方可自声明协议**：监听器节点在 `GetStatus` 的 `spec` 字段声明规范标识（内置 `http/v1`，
第三方可实现 `tcp/v1` 等），master 不关心监听器与后门如何交互，只经统一规范下发指令、管台账、取结果。

## 控制台与权限模型

- 十个一级模块：仪表盘、节点管理、主机管理、后门生成器、文件管理、代理管理、执行日志、MCP 服务
  、用户管理、角色管理；
- **23 个权限点、10 个模块**，业务模块分 `view` / `op` / `danger` 三档，用户与角色管理为单档
  `manage`；全量权限 `*` 仅内置 `admin` 使用；
- 内置角色 `admin` / `operator` / `observer` 不可改权限、不可删除（防自锁）；
- 权限**实时解析**：每次请求按账号当前角色查库，改角色/改权限后立即生效，无需重新登录；
- **登录失败 3 次后强制图片验证码**（一次性、3 分钟有效、不区分大小写）；
- 前端内嵌进 master 二进制（`go:embed`），升级只换二进制，不会出现「二进制与磁盘产物版本错位」。

控制台入口：`http://<host>:8080/app/#/login`（路径由 `master.console_path` 决定）。管理员初始
口令随机生成、经 `admin_bootstrap.txt`（0600）交付，**没有公开默认口令**。

## MCP 接入面

master 在同一控制台服务上暴露 `POST /mcp`（无状态 MCP Streamable HTTP / JSON-RPC 2.0），
把平台能力编排成 **129 个工具**，供 AI 客户端直接调用：

- 平台/节点、受控主机、文件对象、插件、后门生成、NC、代理、执行日志、用户与角色、MCP 自身；
- **危险操作审批**：不可逆操作不直接执行，落 `pending` 审批记录并返回 `approval_id`，由操作员在
  `#/mcp` 批准/拒绝（TTL 默认 600 秒，CAS 保证只执行一次）；
- **按次危险判定**：命令类工具逐次判档，内置危险模式 + 控制台逐条追加的模式；判定异常一律 fail-closed；
- **AI 终端中转**：把 pty/nc 终端变成 `open → exec → read → close → list` 五个工具；
- **调用统计**：按「日期 × 工具」累计成功/失败/被拦截，控制台可视化。

```mermaid
flowchart LR
    A["AI 客户端"] -->|"POST /mcp tools/call"| S["master MCP 服务"]
    S --> D{"风险档 dangerous？"}
    D -->|"否"| E["直接执行（复用控制台 handler）"]
    D -->|"是"| P["落 pending 审批记录<br/>返回 approval_id"]
    P --> C["操作员在 #/mcp 批准 / 拒绝"]
    C -->|"批准"| E
    A -->|"mcp.approval.status 轮询"| S
```

## SDK、插件与 DSH 插件

**worker SDK**（`sdk/`，独立 Go 模块 `xuantong/sdk`，可整目录单独交付）：

- 五类节点 SDK：`listenerworker` / `ptyworker` / `fileworker` / `ncworker` / `proxyworker`；
  底座 `workersdk`（配置、接入密钥、单令牌 gRPC 装配、能力清单、菜单校验）；
- `beaconsdk`：beacon 开发契约层（任务类型与解析、caps、结果信封、文件面帧协议、`FSClient`）；
- `pluginsdk`：插件包模型（BOF / PE / ELF）、`bof_pack` 参数打包、分类目录、载荷头级校验、打包工具；
- `bof`：COFF 解析（与后门模板树逐字节一致）；`conformance` 契约一致性测试；
- `cmd/`：`workercheck`（黑盒合规检查）、`pluginbuild`、`bofcheck`、`sdkguide`、`specgen`；
- `spec/`：RPC 总则、五类服务逐方法规范、`rpc-manifest.json`（从 proto 生成）；
- `ai/`：面向第三方开发者与其 AI agent 的目录、提示词与工作流（`catalog.json` 为唯一事实来源）。

**插件生态**：Windows 支持 BOF 与 `filetype=pe`（整 PE 映像内存加载，`caps` 含 `bof_pe_v1`），
Linux 支持 ELF（`memfd` 内存执行）。插件不限时运行，由 0xAB `list` / `kill` 治理。

**DSH 插件**（`dsh-plugin-xuantong/`）：玄同作战台面板（会话/节点/审批 + 作战编排），含 13 个
红队场景 playbook、3 个 Agent 工具与 3 个技能；交付包只附带 `dsh-xuantong-<ver>.zip`
（解压即用）这一种插件安装包，npm tgz 仅保留在插件源码目录的本地构建产物中，不随发版。

## 快速开始（Docker Compose）

需要 Docker Engine 20.10+ 与 Compose v2（BuildKit）。

```bash
cp build/docker/.env.example build/docker/.env
# 编辑 build/docker/.env，把 XT_PUBLIC_HOST 改成浏览器/被控端可达的本机地址
./build.sh up          # 容器内编译前端与 Go，构建并启动六个节点
./build.sh ps          # 六个容器应为 Up
```

取各 worker 的 16 位接入密钥：

```bash
docker logs xt-http-bind-worker 2>&1 | grep '接入密钥'
docker logs xt-pty-worker       2>&1 | grep '接入密钥'
docker logs xt-fileworker       2>&1 | grep '接入密钥'
docker logs xt-nc-worker        2>&1 | grep '接入密钥'
docker logs xt-proxy-worker     2>&1 | grep '接入密钥'
```

打开 `http://<XT_PUBLIC_HOST>:8080/app/#/login`。控制台默认以**明文 HTTP** 提供服务——登录令牌
在链路上是明文，这是内网部署下的已知取舍；加密是可选的，写 `ssl.enabled=true`（容器里是
`/data/config.json`）后重启 master 即生效，证书由 master 首启自动生成（自签，浏览器会报
「不安全」，首次访问需手动信任），想核对证书是不是这一份，比对启动输出里的指纹：

```bash
docker logs xt-master 2>&1 | grep '证书指纹'
```

管理员账号是 `admin`，**没有公开默认口令**：首次启动时随机生成 16 位初始口令，写入 master
数据卷里的 `admin_bootstrap.txt`（0600），取出后登录：

```bash
docker exec xt-master cat /data/admin_bootstrap.txt
```

登录后从顶栏「修改口令」改成自己的口令（需原口令），改密成功后引导文件里的条目会被删除。
忘了口令可执行
`docker exec xt-master /app/master --config /data/config.json --reset-admin-password` 重置。

> **开启加密前先看这段**：控制台走 https 之后，浏览器直连的终端（`ws://`）与文件直传（`http://`）
> 仍是明文，在 https 页面里会被浏览器按混合内容拦截（终端打不开、上传下载失败）。
> 加密部署必须给这些数据面配 TLS 反向代理并把 `public_addr` 写成 `wss://` / `https://`，
> 或者干脆用默认的明文控制台——详见 [部署与运行指南 §5.4](docs/deployment.md)。

在「节点管理」添加节点（同一 compose 网络内可直接用服务名）：

| 节点类型 | 地址 | gRPC 端口 |
|---|---|---|
| 监听器节点（http） | `http_bind_worker` | `7910` |
| NC 节点（nc，裸 TCP 反弹） | `nc_worker` | `7940` |
| 终端节点（pty） | `pty_worker` | `7930` |
| 文件管理节点（file） | `fileworker` | `7920` |
| 代理节点（proxy） | `proxy_worker` | `7950` |

跨机部署、裸机发版包、配置与密钥、升级备份、故障排查见
[docs/deployment.md](docs/deployment.md)。

## 本地开发

需要 **Go 1.27+**（`go.mod` 声明 `go 1.27`，`mise.toml` 默认 1.27.4）与 **Node 22**。
master 的登录会话由进程内置的内存会话存储保存，无需任何外部会话中间件。

```bash
mise install                  # Go 1.27.4 + Node 22
mise run install              # go mod download + web-client npm install

# master：首启用 --init 生成含随机密钥的配置（已有则原样读取）
go run ./cmd/master --init -c Config/master.json
go run ./cmd/master -c Config/master.json          # 控制台 http://localhost:8080/app/

# 五类 worker：各自一份 config.json（首次运行自动生成配置与 key.txt）
go run ./cmd/http_bind_worker -c ./http_bind_worker.json
go run ./cmd/pty_worker        -c ./pty_worker.json
go run ./cmd/fileworker        -c ./fileworker.json
go run ./cmd/nc_worker         -c ./nc_worker.json
go run ./cmd/proxy_worker      -c ./proxy_worker.json

# 前端开发服务器（/api/v1 代理到 localhost:8080）
mise run frontend             # http://localhost:9528
```

> 每个进程默认读**工作目录**下的 `config.json`，生产部署是「每进程一目录」；本机多进程联调时
> 用上面的 `-c` 分别指定配置文件即可（这些文件名已在 `.gitignore` 中忽略）。
> `mise run backend-master` 等任务等价于不带 `-c` 的启动，读 `./config.json`。

如果只想生成配置、不启动服务，可用各二进制的 `--init`（不监听端口、不启动会话存储、不建库、
不生成证书）：

```bash
go run ./cmd/master --init -c config.json      # 生成 config.json（随机 session_key / secure_key）
go run ./cmd/fileworker --init -c config.json  # 生成/补齐 config.json 与 key.txt
# 其余 worker 同理；六个进程各自一份 config.json，互不共享任何秘密
```

前端生产包构建：`./build.sh frontend`，产物同步到 `internal/master/webui/dist`，编译 master 时
由 `go:embed` 内嵌进二进制（控制台不再从磁盘目录读资源）。

## 构建与发版

```bash
./build.sh                  # 构建六个节点镜像
./build.sh release          # 裸机单文件交付包 build/dist/xuantong_release_v1.0.0.zip
./build.sh nodes            # 节点短名、别名、二进制、compose 服务
```

交付包解压后是一个完整目录（`xuantong_release_v1.0.0/`），包含：`master.zip`、
`http_bind_worker.zip`、`pty_worker.zip`、`fileworker.zip`、`nc_worker.zip`、`proxy_worker.zip`、
`SDK.zip`、`dsh-xuantong-<ver>.zip`、`README.md` 与 `SHA256SUMS.txt`；最终交给用户的只有
`xuantong_release_v1.0.0.zip` 一个压缩包。包根即安装根：worker 包根是 `package.json` +
`install.sh` + `config.json` + 二进制 + systemd 单元模板 + `install-systemd.sh`；
master 包与 SDK 包不带 `install.sh`。

节点服务由 **systemd** 托管：每个包带该节点的单元模板（`deploy/systemd/<二进制名>.service`）
与单元安装器，单元内容在目标机上由安装器渲染生成。

详细参数、按节点选择与产物布局见 [build/README.md](build/README.md)。

> **GitHub 镜像说明**：本仓库不含 `build/tools/go.tar.gz`（旧架构时期根目录的 `go.tar.gz` 同样移除；
> Go 1.27.4 linux-amd64 工具链，历史上曾达 191MB，超出 GitHub 单文件 100MB 上限）。从 GitHub
> 克隆后构建前，请按 [build/README.md](build/README.md) 的「http_bind_worker 编译工具链（tools/）」
> 一节补齐。

## 版本与协议

| 项目 | 值 | 说明 |
|---|---|---|
| 平台版本 | `1.0.0` | master、五类 worker、SDK、控制台与交付包统一（`pkg/version`） |
| RPC 协议版本 | `1.0.0` | `RPCProtocolVersion` |
| 契约主标识 | `xt-worker-contract/v1` | 面向第三方节点开发者 |
| 节点规范标识 | `http/v1`、`pty/v1`、`file/v1`、`nc/v1`、`proxy/v1` | 协议能力版本，不随产品版本变化 |
| 许可证 | MIT | 见 [LICENSE](LICENSE) |

节点规范标识是**协议能力版本**：新增可选方法 / additive 字段不提升标识，旧节点回
`UNIMPLEMENTED`，master 按可选能力降级处理。

## 目录结构

```
cmd/                     六个进程入口（master / http_bind_worker / pty_worker / fileworker / nc_worker / proxy_worker）
internal/                master 与五类 worker 实现；httpworker/builder 后门编译与模板树
pkg/                     共享库：model、auth、perm、config、taskredact、controlgin、version…
sdk/                     第三方 worker SDK（独立 Go 模块，自带 vendor 与 spec/、ai/）
web-client/              Vue 3.5 + Vite 5 控制台
dsh-plugin-xuantong/     DSH 作战台插件（playbook / 工具 / 技能 / 打包脚本）
build/                   Dockerfile、构建脚本、交付模板、工具链
deploy/                  裸机 systemd 单元模板与单元安装器
docs/                    部署、RPC、插件、MCP 工具映射等文档
openspec/                规范驱动变更工作区（proposal / delta / archive）
Config/config.json.example   master 配置占位模板（真实配置由首启 --init 生成）
```

## 文档

| 文档 | 内容 |
|---|---|
| [docs/deployment.md](docs/deployment.md) | 部署形态、端口与网络、Docker/跨机/裸机、配置密钥、运维排障 |
| [docs/rpc-spec.md](docs/rpc-spec.md) | worker RPC 通讯规范、鉴权、文件/终端直传协议 |
| [docs/plugin.md](docs/plugin.md) | 插件包加工登记、加载链路与执行语义 |
| [docs/mcp-tools.md](docs/mcp-tools.md) | 控制台路由 → MCP 工具映射、风险档与参数 |
| [build/README.md](build/README.md) | 构建脚本、Dockerfile、节点选择、打包布局、编译工具链 |
| [sdk/README.md](sdk/README.md) | SDK 引入方式、五类节点开发、`workercheck` 合规检查 |
| [sdk/spec/plugin-development.md](sdk/spec/plugin-development.md) | 插件开发规范（包结构、config.json、参数打包、入口/导入解析、Beacon API、bofcheck） |
| [sdk/AGENTS.md](sdk/AGENTS.md) | 第三方开发者的 AI 开发入口（项目/功能包菜单与工作流） |
| [web-client/README.md](web-client/README.md) | 控制台页面、开发与构建 |
| [CLAUDE.md](CLAUDE.md) | 代码结构与协议细节（面向贡献者） |

## 安全基线

- master 没有默认口令：管理员初始口令在首次启动时随机生成，写入配置同目录的
  `admin_bootstrap.txt`（0600）。`session_key` / `secure_key` 也由首启 `--init` 随机生成，
  仓库里只有 `Config/config.json.example` 占位模板。
- 进程间**没有部署级共享令牌**：全局只剩一种凭据——每个节点自己的 16 位接入密钥，节点首启时
  自行生成、master 添加节点时录入。进程间 gRPC 是明文，令牌随每次调用过网，因此管理端口默认
  只绑回环，跨机部署必须走内网 / VPN / SSH 隧道。
- `secure_key` 一旦有数据后不要随意修改，否则用户口令与 worker 台账密文失效；**旧版发版包曾
  分发仓库里的固定密钥**，用过旧包的部署必须按部署指南 §9.4 轮换。
- 各节点之间**不需要**对齐数据面通讯密钥：终端面、代理面与文件面的加密材料都由目标节点按
  会话 / 按 stream 铸发，master 只负责转发凭据。
- 控制台与 worker gRPC 端口不要直接暴露公网；终端/文件数据面按需放行。
- 详细安全基线与密钥一致性要求见
  [docs/deployment.md](docs/deployment.md#34-安全基线必读)。

## 参与贡献

1. Fork 本仓库，从 `main` 拉分支开发（如 `feat/xxx`、`fix/xxx`）；
2. 提交前至少跑对应模块的检查：`cd sdk && make check`（SDK 改动）、`cd web-client && npm run lint && npm run test`（前端改动）；
3. 向 `main` 发起 Pull Request；`main` 已开启分支保护——需要 **1 个 approval**、通过 review 对话，
   禁止强推与删除；
4. 行为层面的改动请按 [OpenSpec](openspec/) 流程先出提案（proposal / delta / design / tasks）。

## 许可证

本项目以 **MIT** 许可证开源，见 [LICENSE](LICENSE)。Copyright (c) 2026 script boy。

## 免责声明

玄同为红队 / 安全教学工具，**只**可用于取得明确书面授权的资产与隔离实验环境。使用者需自行
确认授权范围并遵守当地法律法规；作者不对任何未授权使用或由此造成的损失负责。
