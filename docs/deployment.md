# 玄同部署与运行指南

本文覆盖玄同（Xuantong）从零部署到日常运维的完整流程：部署形态选型、端口与网络、
Docker Compose、跨机分布式、交付包（无 Docker）部署、本地开发、配置与密钥、备份升级、故障排查。

- 构建与打包的细节（Dockerfile、构建脚本、节点选择、产物布局）见
  [build/README.md](../build/README.md)。
- 进程间 gRPC 契约与鉴权模型见 [rpc-spec.md](rpc-spec.md)。
- 插件规范见 [plugin.md](plugin.md)（平台侧）与 SDK 的 [plugin-development.md](../sdk/spec/plugin-development.md)（开发侧）。

> 玄同是授权红队 / 渗透测试工具，**只能**在取得明确书面授权的资产与隔离实验环境中使用。
> 部署前请确认授权范围、数据边界与当地法律法规。

## 目录

1. [部署形态选型](#1-部署形态选型)
2. [进程、端口与数据](#2-进程端口与数据)
3. [部署前检查](#3-部署前检查)
4. [Docker Compose 部署（推荐）](#4-docker-compose-部署推荐)
5. [跨机 / 分布式部署](#5-跨机--分布式部署)
6. [交付包部署（裸机 / 无 Docker）](#6-交付包部署裸机--无-docker)
7. [本地开发运行](#7-本地开发运行)
8. [配置参考](#8-配置参考)
9. [日常运维](#9-日常运维)
10. [故障排查](#10-故障排查)
11. [命令速查](#11-命令速查)
12. [相关文档](#12-相关文档)

---

## 1. 部署形态选型

| 形态 | 适用场景 | 入口 | 需要 |
|---|---|---|---|
| Docker Compose 单机 | 快速体验、单机演练、所有节点同机 | `./build.sh up` | Docker + BuildKit |
| Docker Compose 分机 | 节点分散在多台机器、master 与 worker 不同机 | 每台机器只启动对应服务 | 每台机器有镜像与配置 |
| 交付包（无 Docker） | 无 Docker 的 Linux 主机、按节点分发 | `./build.sh release` + 各节点 zip | Linux x86_64；监听器节点包内自带编译工具链 |
| 本地开发 | 改代码、调试接口 | `mise run backend-*` + `mise run frontend` | Go 1.20、Node 22 |

三种生产形态的进程模型完全一致：**master 只做编排与展示，worker 启动后不注册，
由操作员在 master 前端按 IP、gRPC 端口和 16 位接入密钥添加**。部署形态只影响
进程放在哪台机器、怎么拉起，不影响协议与数据流。

---

## 2. 进程、端口与数据

### 2.1 六个进程

| 进程 | 职责 | 依赖 |
|---|---|---|
| `master` | 控制台 API、WebUI、登录鉴权、用户库、worker 台账、任务/文件编排、仪表盘汇总 | 无外部中间件（登录会话在进程内） |
| `http_bind_worker` | 后门回连监听、主机/任务/结果自治、**后门编译**（工具链在本机） | Go / garble / UPX / Mangle / mingw |
| `pty_worker` | 超级终端会话中继：浏览器与被控端各连一条 WebSocket，本节点对接 | 无 |
| `fileworker` | 对象存储、操作员上传下载、被控端一次性 token 直传 | 本地磁盘（`storage.root`） |
| `nc_worker` | 多端口裸 TCP 反弹 shell 接管、操作员终端数据面、离线历史 | 无 |
| `proxy_worker` | 多条固定目标端口转发、控制/数据 WebSocket 隧道与 AES 转发 | 无 |

worker 不依赖 master 存活：后门心跳、取任务、回结果都在 `http_bind_worker`
进程内闭环。master 对 worker 的调用按需拨号、用完即关，平时不保持连接。

### 2.2 端口矩阵

| 端口 | 进程 | 用途 | 谁需要访问 |
|---|---|---|---|
| `8080` | master | 控制台 API + 前端静态资源 | 操作员浏览器 |
| `27001` | http_bind_worker | 后门控制面（上线/心跳/结果/进程/目录） | 被控端 |
| `7910` | http_bind_worker | `ListenerWorkerService` gRPC | master |
| `27004` | pty_worker | 超级终端数据面 WebSocket | 操作员浏览器 + 被控端 |
| `7930` | pty_worker | `PtyWorkerService` gRPC | master |
| `27002` | fileworker | 操作员数据面 `/api/v1/object` | 操作员浏览器 |
| `27003` | fileworker | 被控端文件数据面 | 被控端 |
| `7920` | fileworker | `FileWorkerService` gRPC | master |
| `4444`（可多个） | nc_worker | 裸 TCP 反弹 shell | 被控端 |
| `27005` | nc_worker | 操作员终端数据面 WebSocket | 操作员浏览器 |
| `7940` | nc_worker | `NcWorkerService` gRPC | master |
| `27006` | proxy_worker | 控制/数据隧道 WebSocket | 被控端 + 外部客户端 |
| `7950` | proxy_worker | `ProxyWorkerService` gRPC | master |
| `30000`–`30099` | proxy_worker | 端口转发监听区间（操作员创建时指定） | 外部客户端 |

要点：

- **数据面端口和 gRPC 端口不是一回事。** 在“节点管理”里添加节点时填的是
  **gRPC 端口**（7910 / 7920 / 7930 / 7940 / 7950），不是后门回连或浏览器直连端口。
- 被控端只会访问 `27001`（控制面）、`27003`（文件数据面）、`27004`（终端数据面）、
  `27006`（代理控制隧道）和 nc 的反弹端口；这些地址由各 worker 的 `public_addr` 系列配置决定。
- 浏览器会直连 `27002`（文件）、`27004`（终端）、`27005`（nc 终端）；外部客户端直连代理节点的转发端口。
  控制台默认以明文 HTTP 提供服务，这几个数据面默认也是明文 `http://` / `ws://`——
  协议一致，浏览器不会按混合内容拦截，终端与文件收发开箱可用。
  若把控制台改成加密（`ssl.enabled=true`），这几个明文数据面在 https 页面里就属于
  **混合内容**，浏览器会直接拦截（终端打不开、上传下载失败），
  需要给数据面配 TLS 反向代理并把 `public_addr` 写成 `wss://...`（见 §5.4）。
- master **不监听进程间 gRPC**（`MasterService` 已下线），只有控制台 HTTP 面。
- **裸机部署时 gRPC 管理端口默认绑全网卡**（进程侧默认 `net.Listen("tcp", ":7910")`）。
  Docker 编排把它们映射到 `127.0.0.1:PORT:PORT` 收口，裸机没有这一层：同机部署时把
  各节点配置里的 `rpc_listen` 改成 `127.0.0.1:<端口>` 即可只绑回环；跨机部署时
  master 本来就要拨号过来，必须保持可达，此时靠防火墙限制来源。

### 2.3 数据流方向

```
操作员浏览器 ──HTTP/WS────▶ master:8080
      │
      ├──文件字节流(临时凭证)──────────────▶ fileworker:27002
      ├──终端字节流(一次性凭证)────────────▶ pty_worker:27004 / nc_worker:27005
      ├──代理管理(创建/关闭/重新下发)──────▶ master → proxy_worker:7950
      └──控制台 API（命令/任务/台账）──────▶ master

master ──gRPC(access_key)──▶ http 7910 / file 7920 / pty 7930 / nc 7940 / proxy 7950

被控端 ──HTTP──▶ http_bind_worker:27001        （心跳/取任务/回结果）
被控端 ──HTTP──▶ fileworker:27003              （一次性 token 收发文件）
被控端 ──WS────▶ pty_worker:27004              （超级终端，仅 0xB3 下发后）
被控端 ──TCP───▶ nc_worker:4444                （nc 反弹 shell）
被控端 ──WS────▶ proxy_worker:27006            （0xB5 端口转发控制隧道）
外部客户端 ──TCP─▶ proxy_worker:30000-30099    （经后门到达固定目标）
```

**字节流不经过 master**：文件、终端、nc 数据都由两端直连 worker。这也是为什么
worker 的 `public_addr` 必须填浏览器/被控端真正能访问的地址。

**nc 反弹端口要求接入凭据**：被控端连回 nc 反弹端口时，首行必须带节点铸发的
一次性接入凭据（`XVB1 <凭据>`），否则连接会被直接关掉、不登记主机记录。凭据从
控制台主机详情页的「NC 反弹接入」入口生成（选 nc 节点与反弹端口 → 拿到可粘贴的
反弹命令 → 可一键下发给被控端）。凭据单次使用、10 分钟过期。反弹端口对公网
开放，节点另有来源 IP 限流与在线槽位封顶，扫描器顶不掉真实受害主机。

### 2.4 持久化内容

| 进程 | 默认路径（相对启动目录） | 内容 |
|---|---|---|
| master | `master.db`、`Config/certs/` | 用户、角色、登录日志、执行日志、worker 台账、任务统计 |
| http_bind_worker | `config.json`、`key.txt`、`http_bind_worker.db` | 节点配置、接入密钥、主机/任务/结果库 |
| pty_worker | `config.json`、`key.txt`、`pty_worker.db` | 节点配置、接入密钥、系统日志（会话在内存） |
| fileworker | `config.json`、`key.txt`、`fileworker.db`、`storage/` | 节点配置、接入密钥、元数据、六个桶的对象文件 |
| nc_worker | `config.json`、`key.txt`、`nc_worker.db` | 节点配置、接入密钥、反弹主机历史（凭证/缓存内存） |
| proxy_worker | `config.json`、`key.txt`、`proxy_worker.db` | 节点配置、接入密钥、端口转发记录（key 密文、隧道/流量内存） |

**JSON 配置、`key.txt`、数据库、`storage/` 是节点身份与业务数据，升级时要保留。**
删除它们等价于重置节点，需要重新添加。

---

## 3. 部署前检查

### 3.1 硬件与系统

- Linux x86_64（Docker 镜像按 `amd64` 构建；ARM 主机需要 QEMU 模拟，速度较慢）。
- 建议 master ≥ 2 核 / 2 GB；`http_bind_worker` 编译后门时 CPU/内存占用较高，
  建议 ≥ 4 核 / 4 GB，并预留足够的临时磁盘空间。
- `fileworker` 的磁盘容量按回传文件与产物规模规划；`data/` 会持续增长。
- 主机时间同步（NTP）。后门会做时间同步检测，时钟漂移过大可能导致异常。

### 3.2 软件

Docker 形态：

- Docker Engine 20.10+，Compose v2 插件，BuildKit 可用。
- 首次构建需要从镜像站下载基础镜像、Node、npm 包；Go 依赖走 `vendor/`。

裸机形态：

- 六个二进制都是 Linux x86_64、依赖 glibc（构建产物带 cgo，SQLite 驱动需要）。
- master 主机无需额外中间件：登录会话由进程内置的会话服务保存。
- `http_bind_worker` 主机需要 `go`、`garble`、`upx`、`Mangle`、
  `x86_64-w64-mingw32-gcc` / `-strip`，以及 `beacons/` 模板树。
- 其他 worker 不需要编译工具链。

### 3.3 网络

- master 必须能拨通各 worker 的 **gRPC 端口**（7910 / 7920 / 7930 / 7940 / 7950）。
- 操作员浏览器必须能访问 master `8080`，以及数据面 `27002` / `27004` / `27005` / `27006`
  （如使用）。
- 被控端必须能访问 `27001` / `27003` / `27004` 与 nc 反弹端口（如使用）。
- 跨 NAT 时，`public_addr`（对外）与 `rpc_addr`（master 拨号）可以不同；
  分别填写即可，不要强行复用同一个地址。

### 3.4 安全基线（必读）

- 管理员账号是 `admin`，**没有公开默认口令**：首次启动时随机生成 16 位初始口令，
  写入 master 配置同目录的 `admin_bootstrap.txt`（0600，仅授权用户可读），
  启动输出只给文件路径、不含口令明文。取出后从顶栏「修改口令」改成自己的口令
  （需原口令），改密成功后引导文件里对应条目被删除。
  忘记口令：`master --config <配置路径> --reset-admin-password`（需先停 master），
  或启动时用 `--admin-password` / 环境变量 `XT_ADMIN_PASSWORD` 指定。
- 存量部署升级时，master 会自动把仍使用公开默认口令的账号轮换为随机口令并写进
  引导文件，**升级后旧口令立即失效**——升级后第一件事是读引导文件。
- **master 配置由部署自己生成，仓库与交付包都不携带可用配置。** 全新部署首次启动时
  （容器入口 `entrypoint-master.sh`、交付包 systemd 单元的 `ExecStartPre=`）先执行一次
  `xuantong-master --init -c config.json`：配置不存在就生成，密钥留空就补齐随机值。
  仓库里只有 `Config/config.json.example` 占位模板，交付包里的 `config.json` 是同一份
  不留密钥的模板（**直接用二进制启动它会被拒绝**，必须走 `--init`）。
  **每份部署的密钥各不相同**，一份配置泄露不会波及其它部署。
- `session_key`、`secure_key` 是 16 位密钥。**`secure_key` 一旦有数据后不要随意修改**：
  用户口令与台账里的 worker 接入密钥都用它加密，改了会导致无法登录、节点密钥无法解密。
- **旧版发版包把仓库里的 `Config/master.json` 原样分发**，所有裸机部署共享同一把
  `session_key` / `secure_key`，且这份配置进过版本库。用过旧包的部署按 §9.4 轮换密钥：
  只把文件删掉不轮换，等于密钥仍然公开。
- **没有部署级共享令牌**：进程间明文 gRPC，节点身份只由各自的 16 位接入密钥承担。
  跨机部署必须走内网 / VPN / SSH 隧道——抓到一次 gRPC 流量即得该节点的完全控制权。
- 各节点之间**不需要**对齐数据面通讯密钥：终端面会话密钥由 pty_worker 按会话铸发、
  代理面帧密钥由 proxy_worker 按 stream 铸发、文件面凭据由 fileworker 铸发。
  proxy_worker 的 `keys.local_key` 是节点自持的落库加密密钥，不需要跨节点对齐。
- 每个 worker 的 `key.txt`（接入密钥）应各自独立，不要从其他节点复制。
- 控制台默认以**明文 HTTP** 提供服务，登录令牌在链路上是明文——这是内网部署的
  已知取舍（见 [rpc-spec.md §2.2](rpc-spec.md#22-明文传输的边界) 记录的残余风险）。要加密就把 `ssl.enabled` 置为 `true`：
  证书是 master 自签的，浏览器首次访问会告警——按启动输出里的
  `证书指纹（SHA-256/SPKI）` 核对后再信任；要免告警就把内部 CA 签发的证书
  放到 `ssl.cert_file` / `ssl.key_file`。控制台**不要**直接暴露在公网；
  worker gRPC 端口建议只对 master 放行。
- 加密控制台之后，浏览器直连的终端/文件数据面默认仍是明文 `ws://` / `http://`：
  在 https 页面里这属于混合内容，浏览器会拦截（终端打不开、上传下载失败）。
  给这些数据面配 TLS 反代并把 `public_addr` 写成 `wss://` / `https://`（见 §5.4），
  或就用默认的明文控制台。
- 配置文件含密钥，权限应为 `0600`；备份包同样按敏感数据保管。
- 执行日志含操作人、来源 IP、目标与操作内容，演练结束后按授权要求留存或清理。

---

## 4. Docker Compose 部署（推荐）

### 4.1 准备环境变量

```bash
cp build/docker/.env.example build/docker/.env
```

编辑 `build/docker/.env`，至少设置：

```ini
# 浏览器与被控端真正能访问的本机地址；跨机部署必须改
XT_PUBLIC_HOST=192.168.1.10

# nc 反弹端口，多个用逗号分隔（需同步增加 compose 端口映射，见 4.7）
XT_NC_SHELL_PORTS=4444
```

`XT_PUBLIC_HOST` 只填**主机名或 IP**，不要带 `http://` 前缀或端口——compose 会按
各节点自己的端口拼出完整地址（`192.168.1.10:27001` 等）。`XT_NC_SHELL_PORTS`
只填端口号，逗号分隔。

也可以不建 `.env`，在命令行前置环境变量：

```bash
XT_PUBLIC_HOST=192.168.1.10 ./build.sh up
```

`XT_PUBLIC_HOST` 会被写进：

- 后门配置里的 `SERVER:PORT`（`http_bind_worker.public_addr`）；
- pty 终端地址（`pty_worker.public_addr`）；
- fileworker 的操作员面与被控端数据面地址；
- nc 操作员终端地址。

设置错误时表现为“节点在线、后门也能回连，但终端/文件打不开或地址不可达”。

### 4.2 构建并启动

```bash
./build.sh up        # 构建六个镜像并后台启动
./build.sh ps        # 查看状态
./build.sh logs      # 跟随全部日志（Ctrl-C 退出）
```

首次构建在容器内完成前端 Vite 打包与 Go 编译，宿主机不需要 Go / Node。
只启动部分节点：

```bash
./build.sh up master http --no-build   # 镜像已构建，只启动这两个服务
./build.sh stop pty file               # 只停终端与文件管理节点
./build.sh restart file                # 只重启文件管理节点
./build.sh logs http --tail 100        # 只看监听器节点
```

`./build.sh down` 停止并移除容器，**保留数据卷**。

### 4.3 首次启动：取密钥、登录、添加节点

1. 取各 worker 的 16 位接入密钥（每个容器启动日志里都有）：

   ```bash
   docker logs xt-http-bind-worker 2>&1 | grep '接入密钥'
   docker logs xt-pty-worker       2>&1 | grep '接入密钥'
   docker logs xt-fileworker       2>&1 | grep '接入密钥'
   docker logs xt-nc-worker        2>&1 | grep '接入密钥'
   ```

   也可以用 `./build.sh logs <节点>` 跟随日志后 Ctrl-C。

2. 打开控制台：

   ```
   http://<XT_PUBLIC_HOST>:8080/app/#/login
   ```

   控制台默认以明文 HTTP 提供服务（登录令牌在链路上是明文，内网部署的已知取舍）。
   要加密就把 master 数据卷里的 `/data/config.json` 改成 `"ssl": {"enabled": true}`
   并重启 master：证书是它首启自动生成的自签证书，浏览器会提示"不安全"，
   首次访问需手动信任；要核对证书是不是这一份，比对启动输出里的指纹：

   ```bash
   docker logs xt-master 2>&1 | grep '证书指纹'
   ```

   > **加密后浏览器直连的数据面仍是明文**：终端（`ws://`）与文件直传（`http://`）在
   > https 页面里属于混合内容，浏览器会拦截。需要在浏览器里用终端/上传下载时，
   > 给这些数据面配 TLS 反向代理并把 `public_addr` 写成 `wss://` / `https://`（见 §5.4），
   > 或保持默认的明文控制台。

   管理员账号是 `admin`，**没有公开默认口令**。首次启动时随机生成初始口令并写入
   master 数据卷的 `admin_bootstrap.txt`（0600）：

   ```bash
   docker exec xt-master cat /data/admin_bootstrap.txt
   ```

   取出后用该口令登录；登录后从顶栏「修改口令」改成自己的口令（需原口令），
   改密成功后引导文件里的条目会被删除。忘了口令可执行
   `docker exec xt-master /app/master --config /data/config.json --reset-admin-password` 重置。

3. 进入「节点管理」逐个添加节点。同一 compose 网络内，master 容器可以直接解析
   服务名，地址填服务名即可；跨机部署填真实 IP：

   | 节点类型 | 地址（同 compose 网络） | gRPC 端口 | 密钥来源 |
   |---|---|---|---|
   | 监听器节点（http） | `http_bind_worker` | `7910` | `xt-http-bind-worker` 日志 |
   | NC 节点（nc，裸 TCP 反弹） | `nc_worker` | `7940` | `xt-nc-worker` 日志 |
   | 终端节点（pty） | `pty_worker` | `7930` | `xt-pty-worker` 日志 |
   | 文件管理节点（file） | `fileworker` | `7920` | `xt-fileworker` 日志 |
   | 代理节点（proxy） | `proxy_worker` | `7950` | `xt-proxy-worker` 日志 |

   添加时 master 会现场拨号 `GetStatus`，用接入密钥鉴权并自动识别节点类型与
   公开端点；密钥错误或端口不通会拒绝写入台账。

### 4.4 验证部署

按顺序检查：

1. `./build.sh ps` 六个容器都是 `Up`。
2. 「节点管理」五类节点（监听器 http、NC 节点 nc、终端 pty、文件管理 file、代理 proxy）均显示在线、
   规范标识（`http/v1` / `nc/v1` / `pty/v1` / `file/v1` / `proxy/v1`）与版本；点「探活」能刷新状态。
3. 仪表盘能看到 master 资源采样与节点统计。
4. 生成一个后门并在测试机运行，目标应出现在「主机管理 → 受控主机」。
   后门首次启动有约 10 秒的沙箱延时检测，且 CPU/内存/磁盘条件不满足时会直接退出。
5. 对在线主机执行一条命令，结果能回显；再测一次文件投递/回传与终端。

### 4.5 数据持久化与配置修改

六个命名卷挂在各容器的 `/data`：

| 卷 | 内容 |
|---|---|
| `xuantong_master-data` | `master.db`、证书 |
| `xuantong_http-bind-worker-data` | `config.json`、`key.txt`、`http_bind_worker.db` |
| `xuantong_pty-worker-data` | `config.json`、`key.txt`、`pty_worker.db` |
| `xuantong_fileworker-data` | `config.json`、`key.txt`、`fileworker.db`、`storage/` |
| `xuantong_nc-worker-data` | `config.json`、`key.txt`、`nc_worker.db` |
| `xuantong_proxy-worker-data` | `config.json`、`key.txt`、`proxy_worker.db` |

实际卷名可用 `docker volume ls | grep xuantong` 确认。

- **容器以非 root 用户运行**：六个容器统一用固定 UID 10001 的 `xt` 用户运行，
  并设置了 `cap_drop: ALL` 与 `no-new-privileges`——容器内不保留任何 capability，
  也不能通过 setuid 程序提权。容器被拿下时，攻击者拿不到 root，也无法直接读取
  数据卷里的接入密钥与植入体产物。

  **全新部署不需要额外操作**：新卷首次创建时继承镜像里 `/data` 的属主（已是 10001）。

  **存量部署升级必须先改卷属主**，否则新容器无权写库（表现为启动即报权限错误）：

  ```bash
  ./build.sh stop
  for v in master-data http-bind-worker-data pty-worker-data \
           fileworker-data nc-worker-data proxy-worker-data; do
    docker run --rm -v "$v:/v" alpine chown -R 10001:10001 /v
  done
  ./build.sh up
  ```

  卷名以 `docker volume ls | grep xuantong` 的实际输出为准（compose 里声明的是
  `master-data` 等，实际前缀是项目名 `xuantong_`）。

- **master 配置**：`/data/config.json` 由入口脚本首启在 `master-data` 卷里生成
  （随机密钥，逐部署不同），镜像与仓库都不提供可用配置。修改时把文件拷出来改再拷回，
  然后 `./build.sh restart master`：

  ```bash
  docker compose -f build/docker/docker-compose.yml \
    cp master:/data/config.json ./config.json
  # 编辑 ./config.json（其中密钥是明文，注意保管）
  docker compose -f build/docker/docker-compose.yml \
    cp ./config.json master:/data/config.json
  ./build.sh restart master
  ```

  不要用 `--init --force` 重建配置：它会轮换 `secure_key`，台账里的接入密钥与
  全部用户口令密文随即失效。
- **worker 配置**：首启在卷里生成，之后一直复用。需要修改时把文件拷出来改再拷回：

  ```bash
  docker compose -f build/docker/docker-compose.yml \
    cp http_bind_worker:/data/config.json ./config.json
  # 编辑 ./config.json
  docker compose -f build/docker/docker-compose.yml \
    cp ./config.json http_bind_worker:/data/config.json
  ./build.sh restart http
  ```

- 改了 `XT_PUBLIC_HOST` 后，worker 配置里的地址会在容器重建时被命令行覆盖并写回；
  master 台账里缓存的公开端点仍是旧值，到「节点管理」点一次「探活」即可刷新。

### 4.6 停止、重启与清理

```bash
./build.sh stop                  # 停止全部容器，保留容器与数据卷
./build.sh restart               # 重启全部容器
./build.sh down                  # 移除容器，保留数据卷
docker compose -f build/docker/docker-compose.yml down -v   # 连数据卷一起删除
```

`down -v` 会重置所有节点身份（配置、`key.txt`、数据库、文件存储全部丢失），
只能在确认不需要数据时使用。

### 4.7 只部署部分节点 / 多端口 nc

```bash
./build.sh docker master http    # 只构建这两个镜像
./build.sh up master http        # 只启动这两个服务
./build.sh up pty --no-build     # 启动终端节点
```

nc 多端口时，除了 `XT_NC_SHELL_PORTS=4444,5555`，还要在
`build/docker/docker-compose.yml` 的 `nc_worker.ports` 下增加映射：

```yaml
ports:
  - "4444:4444"
  - "5555:5555"
  - "27005:27005"
  - "7940:7940"
```

容器内的反弹端口由 `XT_NC_SHELL_PORTS` 经 `--set shell_ports=` 注入配置；端口映射与配置必须同时改，
否则目标能连上宿主机端口但没有进程监听（或反之）。

---

## 5. 跨机 / 分布式部署

### 5.1 推荐拓扑

```
                  操作员浏览器
                       │ 8080 / 27002 / 27004 / 27005
                       ▼
              ┌─────────────────┐
              │  master 主机     │  8080 控制台(HTTPS) / 内置会话存储
              └────────┬────────┘
                       │ gRPC：7910 / 7920 / 7930 / 7940
       ┌───────────────┼────────────────┬────────────────┐
       ▼               ▼                ▼                ▼
 http_bind_worker  fileworker        pty_worker       nc_worker
 27001 / 7910      27002/27003/7920  27004 / 7930     4444 / 27005 / 7940
       ▲               ▲                ▲                ▲
       └───────────────┴────────────────┴────────────────┘
                被控端（27001 / 27003 / 27004 / 反弹端口）
```

### 5.2 逐机实施

在每台目标机器上准备对应的二进制与配置。两种方式：

**方式 A：每台机器检出仓库，用 compose 只启动本机节点**

```bash
git clone <repo> && cd vermilion_bird_sqlite
cp build/docker/.env.example build/docker/.env
# 编辑 XT_PUBLIC_HOST 为本机对外地址
./build.sh up http                 # 只构建并启动 http_bind_worker
```

master 主机则 `./build.sh up master`。各机的数据卷互相独立。

**方式 B：集中构建镜像，分发后直接 `docker run`**

```bash
# 构建机
./build.sh docker
docker save xuantong-http-bind-worker:1.0.0 | ssh worker-host docker load

# worker 主机
docker run -d --name xt-http-bind-worker --restart unless-stopped \
  -p 27001:27001 -p 7910:7910 \
  -v xt-http-data:/data \
  xuantong-http-bind-worker:1.0.0 \
  --set public_addr=203.0.113.10:27001 \
  --set rpc_addr=10.0.0.12:7910
```

`public_addr` 是浏览器/被控端访问的地址，`rpc_addr` 是 master 拨号的地址；
两者在 NAT 场景下可以不同。`--set` 的值会写回 `/data/config.json`——配置始终是
该节点配置的唯一来源。

### 5.3 地址与密钥对齐

跨机部署必须逐项确认：

1. **master 能拨通每个 worker 的 gRPC 端口。** 添加节点时填 `rpc_addr` 对应的
   IP/端口，不是 `public_addr`。
2. **master 与五类 worker 同批升级。** 进程间鉴权模型已换成「明文 + 单令牌」，
   旧节点与新 master 混跑必然失败。节点的接入密钥本身不变。
3. **各节点之间不需要对齐数据面通讯密钥。**
   三条数据面的加密材料都由目标节点按会话 / 按 stream 铸发，master 只转发。
   若终端面或代理面出现“后门能上线、心跳正常，但终端/转发不响应”，多半是
   后端载荷未重新编译（缺会话密钥或 per-stream 密钥能力），需重新编译并部署。
4. **每个 worker 的接入密钥独立。** 不要把一台机器的 `key.txt` 拷到另一台；
   需要时用 `--regen-key` 重新生成再重新添加节点。
5. **进程间没有证书。** 内部 gRPC 是明文，身份只由 metadata 里的接入密钥认证，
   没有 CA 也没有证书要分发。要防被动嗅探就在网络层解决（内网 / VPN / 隧道）。
   控制台 https 与后门控制面 HTTPS 的证书仍需自签或自带，与进程间无关。

### 5.4 浏览器直连数据面的 TLS 反向代理

控制台默认以明文 HTTP 提供服务（`http://`，见 §2.2 与 §8.6），浏览器直连的数据面
（文件直传 `http://`、超级终端与 nc 终端 `ws://`）协议一致，**不会被按混合内容拦截**，
终端与文件收发开箱可用。

只有把控制台改成加密（`ssl.enabled=true`）之后才需要处理这一段：浏览器会绕过 master
直连 worker 的数据面，而那些连接仍是明文，在 https 页面里属于**混合内容**，
浏览器会直接拦截——表现为"终端打不开""上传下载失败"。

三种处理方式，按推荐顺序：

1. **给数据面配 TLS 反向代理**（保留控制台加密）。
   - 用 Nginx/Caddy 反代 fileworker `27002` 与 pty `27004` / nc `27005`，
     确保 WebSocket 升级头透传。
   - 文件操作员面：把 fileworker 的 `public_addr_api` 设置成
     `https://files.example.com`（带 scheme 时 master 不再补 `http://`），
     反代需转发 `/api/v1/object`。
   - 终端数据面：把 pty 的 `public_addr` 设置成 `wss://term.example.com`，
     nc 同理设置成 `wss://nc.example.com`；进程会把随机 `route_path` 追加到地址后面，
     反代需要支持 WebSocket 升级与长连接。
2. **控制台整体挂在反代之后**：由反代终止 TLS，master 侧保持 `ssl.enabled=false`
   的明文控制台（反代到 master 的那一跳在回环或内网里）。
3. **完全受控的内网实验环境**：同样用明文控制台，接受令牌在链路上是明文。
   这是明文取舍，与缺省行为一致，但要知道它的代价。

> 只反代 gRPC 端口不会改善安全模型的本质：进程间 gRPC 是**明文**，身份只由
> `access_key` 认证，代理转发的 TLS 只保护代理到 master 那一跳、令牌仍以
> `Bearer` 明文出现在请求头里；真正需要保护的是控制台与数据面入口。

> Docker Compose 部署时，compose 的 `command` 会用 `XT_PUBLIC_HOST` 覆盖
> worker 的 `public_addr` 系列字段。要改用 `wss://` / `https://` 地址，
> 需要同步调整 `docker-compose.yml` 里对应服务传给二进制的参数（或去掉该参数、
> 直接改 `/data` 里的配置文件后重启），否则会被 compose 覆盖回去。

---

## 6. 交付包部署（裸机 / 无 Docker）

### 6.1 交付物形态与构建

发版产物是一个带版本号的交付目录（缺省 `xuantong_release_v1.0.0`），**每个节点一个 zip**：

```
xuantong_release_v1.0.0/
├── master.zip               master 二进制 + config.json + 单元 + 单元安装器 + README.md（不带 install.sh）
├── http_bind_worker.zip     标准安装包 + beacons/ + tools/（Go/garble/UPX/Mangle）
├── fileworker.zip           标准安装包（package.json + install.sh + config.json + 二进制 + 单元 + 单元安装器）
├── pty_worker.zip
├── nc_worker.zip
├── proxy_worker.zip
├── SDK.zip                  SDK 源码套件（含 vendor/，仓外可离线构建）
├── README.md                交付说明
└── SHA256SUMS.txt           逐包校验和
```

每个节点包都带该节点的 systemd 单元模板（`<二进制名>.service`）与单元安装器
（`install-systemd.sh`）：**节点服务由 systemd 托管**，单元内容在目标机上由安装器
渲染生成，仓库 `deploy/systemd/` 里的那份是唯一来源。

在构建机（需要 Go、Node 22、以及 `zip` 或 `python3`）执行：

```bash
./build.sh release                    # 全量交付目录 build/dist/xuantong_release_v1.0.0/
./build.sh release --version v1.2.0   # 自定义交付版本
./build.sh release master http        # 只打选中节点（调试用）
```

只编译不打包：`./build.sh frontend`、`./build.sh backend master http`、`./build.sh package`。

### 6.2 部署 master

master 由运维手工安装，不经过平台安装器。节点服务由 systemd 托管：

```bash
sudo mkdir -p /opt/xuantong/master
sudo unzip master.zip -d /opt/xuantong/master       # 无 unzip 时：python3 -m zipfile -e master.zip /opt/xuantong/master/
cd /opt/xuantong/master
sudo ./install-systemd.sh
```

安装器把包内的 `xuantong-master.service` 模板渲染成
`/etc/systemd/system/xuantong-master.service`（`WorkingDirectory` 指向本目录、
`ExecStartPre=` 先跑一次 `--init`、`Restart=always`），然后 `daemon-reload` → `enable`
→ `start`，并等到单元进入 `active`。

单元的 `ExecStartPre=` 执行的是幂等的 `xuantong-master --init -c config.json`：

- 配置不存在 → 生成一份完整配置；
- 配置存在但两个密钥为空（包内模板就是这个形态）→ 补齐为逐部署不同的 16 位随机值（`0600`）；
- 配置已完整 → 原样不动（**绝不轮换密钥**）。

安装器要求 **root**（写 `/etc/systemd/system` 需要 root）且目标机**有 systemd**——
不满足时明确报错，不提供自管进程回退。其它常用参数：`--user <用户>`（默认 root 运行）、
`--no-start`（只装不启）、`--render-only <路径>`（只渲染单元预览）。

状态与日志：

```bash
sudo systemctl status xuantong-master
sudo journalctl -u xuantong-master -f
tail -f logs/xuantong-master.log
```

管理员账号 `admin`，初始口令随机生成，写在同目录
`admin_bootstrap.txt`（`0600`）：

```bash
sudo cat admin_bootstrap.txt
```

访问 `http://<服务器IP>:8080/app/` 登录，登录后立即改口令。systemd 托管示例见
`master.zip` 内的 `README.md`。

**备份**：整个目录（`config.json`、`master.db`、`console-certs/`、`admin_bootstrap.txt`）。
`config.json` 里的 `secure_key` 是台账中节点密钥与口令密文的解密钥匙，丢了只能重新录入节点。

### 6.3 部署 worker

节点一律**手工安装**：把交付 zip 传到目标机，跑包内的 `install.sh`（节点服务由 systemd 托管），
再到控制台「节点管理 → 添加节点」按 IP + gRPC 端口 + 16 位接入密钥登记。

> 平台曾提供过「Worker 节点自动部署」（master 经 SSH 口令自动安装并自动登记），该功能已下线。
> master 进程内不再持有目标机口令的解密能力，也没有一键安装入口。

#### 6.3.1 手工安装单个节点

```bash
sudo mkdir -p /opt/xuantong/fileworker
sudo unzip fileworker.zip -d /opt/xuantong/fileworker
cd /opt/xuantong/fileworker
sudo ./install.sh
```

`install.sh` 会：落盘包内 `config.json`（首次安装；另存一份 `config.json.template`）→
`--init` 生成接入密钥与控制面路由 → 用包内的单元模板与单元安装器注册并启动 systemd 单元 →
输出末行 `xt-deploy/1` JSON（含 16 位 `access_key`）。

安装要求 **root**（写 `/etc/systemd/system` 需要 root）且目标机**有 systemd**；
不满足时 `install.sh` 以可读原因失败，不回退到自管进程。

可选环境变量：

| 变量 | 说明 |
|---|---|
| `XT_INSTALL_DIR` | 安装目录，缺省 `/opt/xuantong/<包内清单的 name>` |
| `XT_NAME` | 节点名，缺省用清单里的 name |
| `XT_RPC_LISTEN` / `XT_RPC_ADDR` | gRPC 监听地址 / master 拨号地址（跨机部署必须写目标机可达地址） |
| `XT_LISTEN_API` / `XT_LISTEN_BEACON` | 文件节点操作员面/数据面端口（同机装第二个同类节点时要换） |
| `XT_PUBLIC_ADDR` | 显式对外地址 `IP:端口`；不写则按目标机默认路由地址推导 |
| `XT_NO_AUTO_PUBLIC_ADDR=1` | 关闭对外地址自动推导 |
| `XT_SKIP_MINGW=1` | 不尝试 apt 安装 mingw（仅监听器节点，影响 stager 生成） |
| `XT_SKIP_TOOLCHAIN=1` | 不处理包内 `tools/` 工具链（改用系统 Go） |

装完在「节点管理 → 添加节点」按 IP + gRPC 端口 + 接入密钥登记。

#### 6.3.2 监听器节点的编译工具链

`http_bind_worker.zip` 自带 `tools/`（`go.tar.gz`、`garble`、`upx`、`Mangle`）。`install.sh` 会：

- 把 `tools/go.tar.gz` 摊开为 `<安装目录>/tools/go`，删掉压缩包；
- 建 `tools/bin/go` 软链（garble 从 `PATH` 找 go）；
- 把 `builder.go/garble/upx/mangle/beacons_dir` 写成安装目录内的绝对路径；
- systemd 单元补 `Environment="GOROOT=..." "GOPATH=..." "GOCACHE=..." "PATH=..."`（单元没有 HOME，
  缺 `GOCACHE` 时 `go build` 会以「GOCACHE is not defined」直接失败）。

工具链在目标机跑不起来时安装仍然成功，但会在部署结果的 message 里给出警告，此时可把
`builder.go` 改成系统 Go 的绝对路径后重启节点。`x86_64-w64-mingw32-gcc` 只影响 stager：
缺失时 `install.sh` 会尽力 `apt-get install mingw-w64`（`XT_SKIP_MINGW=1` 可关）。

### 6.4 升级

- **master**：`sudo systemctl stop xuantong-master` → 用新包里的 `xuantong-master` /
  `xuantong-master.service` / `README.md` 覆盖同名文件（保留 `config.json`、`master.db`、
  `console-certs/`）→ `sudo ./install-systemd.sh` 重新渲染并启动单元。不要加 `--force`
  （会轮换密钥）。
- **worker**：用平台安装器对同一目标机、同一安装目录重新部署新包，或手工解包后重跑
  `install.sh`。安装脚本停旧进程、换二进制与素材，**保留配置、接入密钥与数据**，节点身份不变。
- 监听器节点升级后到「节点管理」点一次**探活**刷新 `builder_v1` 能力声明。

---

## 7. 本地开发运行

### 7.1 准备依赖

```bash
mise install          # Go 1.20.14 + Node 22
mise run install      # go mod download + cd web-client && npm install
```

master 的登录会话由进程内置存储，不需要额外安装任何外部会话中间件。

### 7.2 启动六个进程

每个进程一个终端（顺序无关）：

```bash
mise run backend-master
mise run backend-http-bind-worker
mise run backend-pty-worker
mise run backend-fileworker
mise run backend-nc-worker
```

首次运行会在**当前目录**生成：

- `config.json`（master 与五类 worker 各一份，文件名相同、内容结构各不相同）；
- `key.txt`（worker 的接入密钥，与 `config.json` 同目录）；
- 证书目录（master 是 `./console-certs`，监听器节点是 `./certs`）。

> 本地联调时六个进程都从仓库根启动，会共用同一份 `key.txt`，因此接入密钥相同。
> 这只适合开发机。要模拟真实的多节点独立密钥，给每个 worker 指定不同目录：
> `./xuantong-pty-worker -c /tmp/xt-pty/config.json`，
> `config.json` 与 `key.txt` 会生成在该目录下。

添加节点时填 `127.0.0.1` + 对应 gRPC 端口，密钥取各终端输出。

### 7.3 前端

开发服务器（热更新，推荐改前端时用）：

```bash
mise run frontend     # http://localhost:9528
```

`web-client/.env.development` 把 `/api/v1` 代理到 `http://localhost:8080`
（vite 代理设了 `secure: false`，本机临时给 master 开加密时也能代理），
修改 master 地址时改 `VITE_PROXY_TARGET`。

让 master 直接托管生产前端：

```bash
./build.sh frontend   # 产物同步到 internal/master/webui/dist
./build.sh backend master   # 编译时由 go:embed 内嵌进二进制
```

前端资源内嵌在 master 二进制里（见 `internal/master/webui`），编译后
`http://localhost:8080/app/#/login` 即可访问（默认明文；给 master 开加密后是 https，
自签证书需要浏览器首次访问时手动信任）。改了前端源码要重新走
`./build.sh frontend` + 重新编译 master 才能看到效果。

### 7.4 生成后门所需的工具链

在开发机生成植入物时，`http_bind_worker` 会调用本机：

```bash
which go garble upx Mangle x86_64-w64-mingw32-gcc x86_64-w64-mingw32-strip
```

缺任何一个都会导致对应平台的编译失败。Docker 的 `http_bind_worker` 镜像里已内置，
裸机与本地开发需要自行安装。模板树默认使用
`./internal/httpworker/builder/beacons`（仓库开发态）。

### 7.5 调试参数

所有进程都支持：

- `--debug`：打开 SQL 调试日志。

进程间 gRPC 恒为明文，没有 TLS 开关。

worker 支持用通用覆盖参数改单个字段（会写回 `config.json`，属于持久修改）：

```bash
./xuantong-pty-worker -c ./config.json \
  --set rpc_addr=127.0.0.1:7930 --set public_addr=127.0.0.1:27004
```

---

## 8. 配置参考

### 8.1 master 的 `config.json`

该文件**不随仓库或发版包分发**：由 `xuantong-master --init` 生成，容器入口与裸机
systemd 单元的 `ExecStartPre=` 在首启时自动执行。仓库只保留 `Config/config.json.example` 占位模板
（`session_key` / `secure_key` 为空，直接启动会被 `Validate` 拒绝）。
`--init` 用 `crypto/rand` 生成 16 位随机密钥并落盘为 `0600`；master 加载存量配置时若发现
组/其他用户可读，会自动收紧到 `0600`，收不紧则拒绝启动（文件里是密钥，不能一边用一边放任它被读）。

```json
{
  "master": {
    "listen": ":8080",
    "console_path": "app",
    "db": "master.db",
    "baidu_yun": ""
  },
  "keys": {
    "session_key": "<--init 随机生成，16 位>",
    "secure_key": "<--init 随机生成，16 位>"
  },
  "ssl": {
    "enabled": false,
    "cert_dir": "./console-certs",
    "public_host": ""
  }
}
```

| 字段 | 说明 |
|---|---|
| `master.listen` | 控制台 API/静态资源监听地址 |
| `master.console_path` | 前端挂载前缀，默认 `app`，访问路径 `/<console_path>/#/login` |
| `master.db` | 用户/日志/台账 SQLite 文件，相对启动目录 |
| `master.baidu_yun` | 云函数回连地址，可留空 |
| `keys.session_key` | 16 位，由 `--init` 随机生成；登录令牌 AES 密钥；修改后已有登录态失效（需重新登录），无数据损坏 |
| `keys.secure_key` | 16 位，由 `--init` 随机生成；用户口令与 worker 接入密钥的加密密钥；**有数据后不要改**，轮换见 §9.4 |
| `ssl.enabled` | 控制台是否以 TLS 提供服务；**缺省为 false（明文）**，显式写 `true` 才加密 |
| `ssl.cert_file` / `ssl.key_file` | 运维自带证书与私钥（内部 CA 签发的那种），必须成对出现；给了就用它，不再自签 |
| `ssl.cert_dir` | 自动生成自签证书的目录，缺省 `./console-certs`（与配置文件同处进程目录）；容器里是 `/data/console-certs` |
| `ssl.public_host` | 操作员实际访问控制台用的主机名或 IP，写进证书的名称条目（SAN）；配错会变成浏览器"名字不匹配" |

### 8.2 worker 的 `config.json`

五类 worker 的配置由各自 `localcfg` 在首启时生成，文件名统一是 `config.json`
（每个节点在自己的目录里，目录彼此独立所以同名不冲突），JSON 里的注释性说明如下。

**监听器节点（http_bind_worker）**

| 字段 | 默认 | 说明 |
|---|---|---|
| `name` | `前缀-主机名` | 节点名，master 按 (类型, 名称) 寻址；同类型同名会更新旧记录 |
| `protocol` | `http` | 指令传输协议，当前只实现 http |
| `listen` | `:27001` | 后门回连监听 |
| `public_addr` | 探测出口 IP + 端口 | 写入后门的回连地址 |
| `rpc_listen` | `:7910` | gRPC 监听 |
| `rpc_addr` | 空（取 `rpc_listen`） | master 拨号地址；跨机必须显式填 |
| `route` / `routes` | 自动生成 6 条（前缀随机） | 控制面随机路由；前缀为 8 位随机串，不用 `http`/`pty`/`nc`/`c2`；**条数必须为 6，改动会使存量后门失联** |
| `db` | `http_bind_worker.db` | 主机/任务/结果库 |
| `cert_dir` | `./certs` | 目录（放后门 RSA 私钥与控制面 HTTPS 的自签证书）；**不再放进程间证书** |
| `sleep_time` | `10` | 旧字段；与 `profile.scheduler.sleep_seconds` 双向同步（profile 优先） |
| `profile` | 见下 | 控制面可塑形配置（并入本 JSON，不单独落文件） |
| `builder.*` | 见默认 | 编译工具链路径与 `beacons_dir` |
| `keys.access_key` | 首启生成 | 即 `key.txt`，master 调用凭据 |
| `keys.payload_secret` | 首启生成（32 字节随机） | 监听器秘密：编译期从载荷标识派生载荷密钥、握手时复算载荷证明。**绝不轮换**（会让全部存量载荷证明校验失败）；不进后门配置、不进 `meta_json`、不进日志 |

`profile` 关键字段：

| 字段 | 默认 | 说明 |
|---|---|---|
| `mount_prefix` | `/api/v1` | 控制面外层挂载前缀；6 条随机路由与下标不变 |
| `transport.method/user_agent/headers/timeout_seconds` | `POST` / 浏览器 UA / 空 / `30` | 请求方法、UA、静态头与超时 |
| `transport.proxy.mode/url` | `none` | `none` / `system`（读 `HTTP(S)_PROXY` 环境变量）/ `manual` |
| `envelope.*` | `username` / `image` / `msg` / `status` | 请求/响应信封字段名 |
| `encoding` / `padding.max_bytes` | `base64` / `0` | 载荷编码与随机 padding |
| `response.status_*` | `200/400/401` | 成功、错误、会话失效状态码 |
| `tls.enabled/cert_file/key_file/pin_sha256/server_name` | `false` / 空 | 原生 HTTPS 与 SPKI pin；证书为空时复用 `cert_dir` 的 pbrpc 自签证书 |
| `crypto.*` | RSA 2048 / 空 salt / `X-Beacon-Id` / skew 300s | RSA 私钥路径、salt、头名、时间戳窗口、会话持久化 |
| `crypto.payload_proof` | `required` | 载荷证明校验模式：`required`（握手必须带有效证明）/ `optional`（接受无证明的旧握手并写告警日志，过渡期用） |
| `crypto.payload_bind` | `loose` | 载荷与主机身份的绑定策略：`loose`（同一载荷可对应多个主机标识，冲突只记录）/ `strict`（同一载荷同时只允许一个主机标识） |
| `scheduler.*` | sleep 10 / jitter 20 / retry 5 / backoff 5–300s | 编译期调度；`0x002` 仍可运行期改基础 sleep |

> **破坏性升级（控制面 v2）**：旧 `PHPSESSION`/`getlive`/共享密钥 AES-CBC 控制面已删除。
> 升级后原已编译后门全部停止工作，必须通过 master 重新生成并部署全部载荷；旧主机行
> 保留但不再可用，手工清理即可。`cert_dir` 下的 `beacon_rsa.pem` 与 `profile.crypto.beacon_salt`
> 是控制面身份材料，必须随配置备份；RSA 文件损坏时 worker 启动失败，绝不静默重生成。
> `--init` 只写配置与 `key.txt`，不生成 RSA/TLS/salt。任何 profile 线上形态变更后都要重新生成载荷。
>
> **破坏性升级（载荷身份校验）**：新编译的载荷握手带载荷标识与载荷证明，监听器按
> `profile.crypto.payload_proof` 校验（缺省 `required`）。**存量载荷（老格式握手）在
> `required` 模式下上线会失败，必须重新编译并重新部署**。过渡做法：先把
> `profile.crypto.payload_proof` 置 `optional`（旧载荷仍能上线，监听器系统日志留告警），
> 待存量载荷替换完毕后改回 `required`。`keys.payload_secret` 是这套判据的根，
> **不要手工改动或轮换**，也不要在多套部署间复制——复制后新编译的载荷在本机验证通过、
> 换台机器就不认。

**终端节点（pty_worker）**

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen` / `public_addr` | `:27004` / 探测地址 | 终端数据面监听与对外地址 |
| `rpc_listen` / `rpc_addr` | `:7930` / 空 | gRPC |
| `route_path` | 自动生成（前缀随机） | 终端端点随机路径，重启复用 |
| `db` | `pty_worker.db` | 系统日志库（会话内存态） |
| `keys.*` | 同上 | 仅 `access_key`；会话密钥由节点按会话铸发 |

**文件节点（fileworker）**

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen_api` / `public_addr_api` | `:27002` / 探测地址 | 操作员数据面 |
| `listen_beacon` / `public_addr_beacon` | `:27003` / 探测地址 | 被控端数据面 |
| `rpc_listen` / `rpc_addr` | `:7920` / 空 | gRPC |
| `route` / `routes` | 自动生成 7 条（前缀随机） | 数据面路由；前缀为 8 位随机串；**条数必须为 7** |
| `transfer_ttl_seconds` | `600` | 一次性直传 token TTL |
| `temp_gc_seconds` | `7200` | 中转分区孤儿对象保留时长（秒）；超过即由节点周期清扫。取拉取凭据有效期上限（1 小时）的两倍——凭据过期后对象不可能再被取走 |
| `storage.driver` / `storage.local.root` | `local` / `./data` | 本地存储根；Docker 为 `/data/storage` |

**NC 节点（nc_worker）**

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen` / `public_addr` | `:27005` / 探测地址 | 操作员终端数据面 |
| `shell_bind` | `0.0.0.0` | 反弹监听绑定地址 |
| `shell_ports` | `[4444]` | 裸 TCP 反弹端口，可多个 |
| `rpc_listen` / `rpc_addr` | `:7940` / 空 | gRPC |
| `route_path` | 自动生成（前缀随机） | 终端端点随机路径 |
| `operator_ttl_seconds` | 60 | 操作员凭证配对窗口（10s–10min） |
| `scrollback_bytes` | 65536 | 每连接输出滚动缓存 |

**代理节点（proxy_worker）**

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen` / `public_addr` | `:27006` / 探测地址 | 控制/数据隧道 WebSocket 数据面 |
| `forward_bind` | `0.0.0.0` | 转发监听绑定地址 |
| `forward_public_host` | 取 `public_addr` 的 host | 外部访问转发端口时展示的主机 |
| `port_min` / `port_max` | `1024` / `65535`（Docker 为 `30000`/`30099`） | 允许创建的监听端口区间 |
| `rpc_listen` / `rpc_addr` | `:7950` / 空 | gRPC |
| `route_path` | 自动生成（前缀随机） | 控制/数据隧道随机路径 |
| `db` | `proxy_worker.db` | 转发记录（key 为密文）与系统日志 |
| `keys.local_key` | 首启生成（16 位随机） | 节点自持的落库加密密钥，只保护本节点库里的转发密钥密文；**不需要跨节点对齐** |

### 8.3 密钥一致性矩阵

| 密钥 | 位置 | 约束 |
|---|---|---|
| 数据面通讯密钥 | 无 | **各节点之间无需对齐**——终端面会话密钥由 pty_worker 按会话铸发、代理面帧密钥由 proxy_worker 按 stream 铸发、文件面凭据由 fileworker 铸发 |
| `keys.local_key`（落库加密） | proxy_worker | 节点自持；只在本机使用，不跨节点 |
| `access_key`（`key.txt`） | 每个 worker 独立 | master 添加节点时录入；可随时 `--regen-key` 轮换 |
| `session_key` | master | 16 位；轮换只影响登录态 |
| `secure_key` | master | 16 位；轮换会破坏已有口令与台账密文 |
| 内置默认值（默认口令） | 全部进程 | 只适合联调，生产必须替换 |

### 8.4 离线配置引导（--init）

六个二进制都支持 `--init`：只生成或补齐本地配置与 `key.txt`（worker），打印配置路径、
16 位接入密钥、监听地址与路由前缀后退出；不绑定端口、不启动会话存储、不创建数据库、
不生成证书。适合在正式启动前先准备配置、核对地址与接入密钥。

```bash
# 1) master：生成 config.json（session_key / secure_key 为随机值）。
./xuantong-master --init -c config.json

# 2) 五类 worker：各自生成独立的接入密钥（key.txt），无需对齐任何共享秘密。
./xuantong-http-bind-worker --init -c config.json
./xuantong-pty-worker       --init -c config.json
./xuantong-fileworker       --init -c config.json --set storage.local.root=/data/storage
./xuantong-nc-worker        --init -c config.json
./xuantong-proxy-worker     --init -c config.json
```

- 已有配置时 worker 只补齐缺失字段，不会重置 `route` / `routes` / `route_path` /
  `access_key`；master 默认不覆盖已有配置，`--init --force` 才会先备份为
  `config.json.bak` 再重写并轮换密钥（`secure_key` 变化会使既有登录态与台账密钥密文失效）。
- **旧配置自动认领**：目标 `config.json` 缺失而能找到旧名配置（`Config/master.json`、
  `http_bind_worker.json`、`pty_worker.json`、`fileworker.json`、`nc_worker.json`、
  `proxy_worker.json`）时，进程把旧文件的内容复制成 `config.json`，**旧文件原地保留**
  （换回旧版本二进制时它读的还是旧文件名）。绝不会新建空配置——那会让路由、接入密钥
  与塑形快照全部丢失，已编译的后门会集体失联。
- `--session-key` / `--secure-key` 只与 master `--init` 一起使用，必须为 16 位；
  非法值不会落盘。
- `--rpc-token` 与 `--insecure-rpc` 已移除：六个二进制传入该参数都会以非 0 退出并
  提示“已移除”，不会写配置（保留同名旗标只为给旧脚本一个明确错误，而不是静默忽略）。
- `--beacon-key` 已移除：http/pty/file/proxy 传入该参数会以非 0 退出并提示“已移除”，
  不会写配置（保留同名旗标只为给旧脚本一个明确错误，而不是静默忽略）。
- **19 种单项覆盖参数已移除**（`--name` / `--listen` / `--public-addr*` / `--rpc-listen` /
  `--rpc-addr` / `--protocol` / `--beacons-dir` / `--listen-api` / `--listen-beacon` /
  `--storage-root` / `--shell-bind` / `--shell-ports` / `--forward-bind` /
  `--forward-public-host` / `--port-min` / `--port-max`）：对应字段一律在 `config.json`
  里设置。传入即以非 0 退出并提示改哪个字段，不会写配置。
- 随机路由前缀（`route`）只在全新配置首次生成时产生；存量配置原样保留。需要轮换时
  清空 `route` + `routes`（pty/nc 清空 `route` + `route_path`）后重启，代价是存量
  后门/终端地址失联。
- `--init` 会在终端输出接入密钥，按敏感信息处理；配置文件与 `key.txt`
  权限为 `0600`。
- `key.txt` 固定在配置文件所在目录。多个 worker 共用一个目录时会共用同一把接入密钥；
  需要每个节点独立密钥时，给每个节点使用独立目录（每个目录一份 `config.json`），
  例如 `--config ./nodes/http/config.json`，或部署到不同机器/容器。

### 8.5 命令行参数

六个进程共用同一套参数面：

| 参数 | 说明 |
|---|---|
| `-c <路径>` / `--config <路径>` | 配置文件路径，缺省 `./config.json`；两种写法等价 |
| `--set <JSON路径>=<值>` | 通用字段覆盖，可重复；按目标字段类型解析并**写回配置文件** |
| `--init` | 离线引导：生成/补齐配置与 `key.txt` 后退出（不监听、不建库、不生成证书） |
| `--regen-key` | 仅 worker：重置接入密钥（`key.txt` 与配置同步更新） |
| `--debug` | SQL 调试日志 |
| `--force` | 仅 master：配合 `--init`，先备份现有配置为 `config.json.bak` 再重写并轮换密钥 |
| `--session-key` / `--secure-key` | 仅 master：16 位密钥，仅 `--init` 写配置时生效 |
| `--public-host` / `--console-cert-dir` | 仅 master：控制台对外主机名与证书目录，仅 `--init` 写配置时生效 |
| `--admin-password` / `--reset-admin-password` | 仅 master：初始口令与重置口令 |

完整参数用 `<二进制> -h` 查看。

**`--set` 的用法**：路径是相对配置根的 JSON 路径，段之间用点分隔；值按目标字段的类型
解析——字符串原样取用，数值字段要数字，布尔字段要 `true`/`false`，数组字段接受 JSON
数组或逗号分隔的列表：

```bash
# 对外地址与 gRPC 拨号地址（部署期最常用的两项）
./xuantong-http-bind-worker -c config.json \
    --set public_addr=203.0.113.10:27001 \
    --set rpc_addr=10.0.0.12:7910

# 端口区间与反弹端口（数组字段）
./xuantong-proxy-worker -c config.json --set port_min=30000 --set port_max=30099
./xuantong-nc-worker  -c config.json --set shell_ports=4444,5555
```

字段不存在或类型不匹配时进程以非 0 退出并给出可读原因，**配置文件不被改写**。
用了 `--set` 的字段以命令行为准：每次启动都会重写，改配置请改 `config.json` 本身。

**改配置的唯一方式**：编辑 `config.json` → 重启节点。命令行只负责选配置与做运维动作，
不再承担逐字段覆盖。

### 8.6 证书

- **控制台证书**：控制台默认明文，不生成也不需要证书。写 `ssl.enabled=true` 之后，
  master 在 `ssl.cert_dir` 下自签一套（`ca.crt` / `server.crt` /
  `server.key`，私钥 0600），SAN 含 `ssl.public_host`、监听地址与回环名。
  启动输出打印 `证书指纹（SHA-256/SPKI）：<64 位十六进制>`，用于操作员核对连到的是
  这一台 master 的控制台。已存在的证书复用、不随重启轮换；**删掉 `ssl.cert_dir`
  重启才会换证书**（换了证书浏览器要重新信任、指纹要重新核对）。
  运维自带证书时把 `ssl.cert_file` / `ssl.key_file` 指过去，master 原样使用、不改写。
  证书缺失或私钥不配对时 master **拒绝启动**，不会静默退回明文。
- **进程间没有证书**：五类 worker 不再生成 `cert_dir` 下的进程间证书，master 也不再
  监听进程间 gRPC。进程间 gRPC 是明文，节点身份只由 metadata 里的
  `Bearer <access_key>` 承担。因此**跨机不需要分发任何证书或共享秘密**。
- `http_bind_worker` 的 `cert_dir` 仍然存在，但它只服务**后门控制面**：放后门
  RSA 私钥，以及 `profile.tls.enabled=true` 时控制面自签的证书（SAN 含监听地址与
  公开地址）。与进程间通讯无关，删掉该目录重启会重新生成。

---

## 9. 日常运维

### 9.1 状态与日志

Docker：

```bash
./build.sh ps
./build.sh logs --tail 200
docker logs xt-master --tail 200
```

裸机（systemd 托管）：

```bash
systemctl status xuantong-master
systemctl list-units 'xuantong-*'
journalctl -u xuantong-master -f          # 单元日志
tail -f /opt/xuantong/master/logs/xuantong-master.log
```

master 前端「节点管理」的探活结果与 `worker` 台账的 `last_error` 是最直接的
节点健康信息；执行日志页可查全部变更操作。

### 9.2 备份与恢复

需要备份：

- master：`master.db`、`config.json`（含密钥）、`console-certs/`（可选）；
- 每个 worker：`config.json`、`key.txt`、`<name>.db`；
- fileworker：`storage/`（六个桶的对象文件）；
- 后门产物与插件按需备份（fileworker 的 `trojan` / `plugin` / `shellcode` 桶）。

SQLite 是 WAL 模式，**不要在进程运行时只拷贝 `.db` 而漏掉 `-wal` / `-shm`**。
两种安全做法：

```bash
# 1) 裸机 / 本地运行：停进程后在各节点目录里按节点打包（最稳）
cd /APP/master
tar -czf master-backup.tgz master.db config.json console-certs
cd /APP/http_bind_worker
tar -czf http-backup.tgz   config.json key.txt http_bind_worker.db
# pty / file / nc 同理；file 另加 storage/

# 2) 在线一致性备份（需要 sqlite3，适合不中断业务）
sqlite3 master.db ".backup '/backup/master.db'"
```

Docker 数据卷备份：

```bash
./build.sh stop
docker run --rm -v xuantong_master-data:/data -v "$PWD/backup":/backup \
  alpine tar -czf /backup/master-data.tgz -C /data .
./build.sh up --no-build
```

恢复时反向操作，保持文件所有权与权限（配置文件建议 `0600`），再启动进程。
登录会话只保存在 master 进程内存中，**不需要备份**；恢复后用户重新登录即可。

### 9.3 升级

Docker：

```bash
git pull
./build.sh up            # 重新构建并滚动重启
```

数据卷保留。worker 配置里的已有值会原样保留，只有空字段在启动时用默认值补齐；
如果新版本改了鉴权模型或路由布局，按 §5.3 与升级说明对齐后重启。

裸机（systemd 托管）：

```bash
# 先备份 §9.2 的内容
sudo systemctl stop xuantong-master            # 或对应节点的单元名
# 用新交付目录里的包覆盖二进制与素材
sudo unzip -o xuantong_release_v1.0.0/master.zip -d /opt/xuantong/master
# 确认节点目录里的 config.json、key.txt、*.db、storage/ 仍在
sudo ./install-systemd.sh                      # 重新渲染单元并启动
```

worker 升级走平台安装器对同一目标机、同一安装目录重新部署，或手工解包后重跑
`install.sh`（它会停旧进程、换二进制与素材，保留配置、接入密钥与数据）。

交付包不包含 worker 的 `config.json` 与 `key.txt`，也不包含 master 的可用 `config.json`
（只有留空密钥的模板），解包不会覆盖 master 配置与 worker 节点身份；单元的
`ExecStartPre=` 只在配置缺失或密钥为空时补齐，已有配置原样使用。升级前仍建议按 §9.2
备份 `master.db` 与 `config.json`。新版 master 不再使用任何外部会话存储，
`master.redis` 字段会被忽略；升级后既有登录会话失效，操作员重新登录即可。

从**旧版发版包**（包内带 `master.json`）升级上来的部署：解包曾覆盖过配置，
那份配置里的 `session_key` / `secure_key` 与仓库历史中的值相同，属于已泄露密钥，
必须按 §9.4 轮换，否则本机的口令与接入密钥密文仍可被离线解开。

**进程浏览器（0xA2 v2 / 0xAA）升级顺序**：先升级 http_bind_worker（新增
`process_json`/`process_at` 列并双写旧格式 `process`），再升级 master 与前端（读取 v2
字段并提供进程浏览器），最后重新生成并部署后门（上报 `proc_list_v2`/`proc_kill_v1`）。
旧后门只显示 PID/名称且无终止；旧 master/前端仍可读旧格式 `process`。回滚安全：旧
worker 忽略新列，新 worker 始终保留旧格式缓存；旧 master 无 `/c2/killproc`，回滚后
终止不可用但列表仍可展示。

### 9.4 密钥轮换

| 目标 | 操作 | 影响 |
|---|---|---|
| 轮换节点接入密钥 | `./xuantong-http-bind-worker --regen-key -c config.json` → 重启 → 前端删除旧节点并用新密钥重新添加 | 旧密钥立即失效 |
| 轮换 proxy_worker 的 `keys.local_key` | 改配置后重启 → 重新下发全部转发 | 存量转发的落库密文解不开（标 `bind_error`），经「重新下发」重建 |
| 轮换路由前缀（控制面/数据面） | 清空对应 worker 的 `route` 与 `routes` 字段后重启（http 重生成 6 条、file 7 条；pty/nc 清空 `route` 与 `route_path`） | **存量后门/终端地址失联**，只能重新生成 |
| 轮换 `session_key` | 改 master 配置后重启 | 仅登录态失效 |
| 轮换 `secure_key`（密钥泄露时必须做） | 停 master → 备份 → 把配置里的 `secure_key` 改成新的 16 位随机值 → `--reset-admin-password` → 重新添加全部节点 | 用户口令与台账接入密钥密文全部失效；其他账号需重置口令，节点需重新添加 |

**历史仓库密钥的善后**：`master.json` 曾经是入库文件并随旧版发版包分发，
其中的 `session_key` / `secure_key` 已经公开（包括 git 历史）。删掉文件、换上新包并不会
让旧密钥失效——只要某份部署还在用那把 `secure_key`，拿到仓库历史的人就能解开它的
`master.db` 口令密文。用过旧包的部署必须轮换：

```bash
# 1) 停 master（容器：./build.sh stop master；裸机：sudo systemctl stop xuantong-master）
# 2) 备份 master.db 与 config.json（§9.2）
# 3) 生成新的 16 位密钥并替换配置里的 keys.session_key / keys.secure_key
NEW_SESSION=$(openssl rand -hex 8)
NEW_SECURE=$(openssl rand -hex 8)
jq --arg s "$NEW_SESSION" --arg k "$NEW_SECURE" \
  '.keys.session_key=$s | .keys.secure_key=$k' config.json > /tmp/master.new.json
chmod 600 /tmp/master.new.json && mv /tmp/master.new.json config.json
# 4) 用新 secure_key 重写管理员口令（新口令写入同目录 admin_bootstrap.txt）
./xuantong-master --config ./config.json --reset-admin-password
# 5) 启动 master；在「节点管理」删除全部节点，再用各 worker 终端输出的接入密钥重新添加
```

不要用 `--init --force` 做轮换：它会按缺省值重写整份配置（监听地址、库路径、
控制台证书设置都会回退），只改密钥时用上面的手工方式。其他操作员的旧口令密文同样
解不开，需要管理员逐个重置口令；如不再使用该账号，直接删除更省事。

`--regen-key` 只更新配置文件与 `key.txt` 并退出，需要再正常启动进程；
master 台账里的旧密钥不会自动更新，必须在前端重新添加节点。Docker 下把命令换成：

```bash
docker compose -f build/docker/docker-compose.yml exec http_bind_worker \
  /APP/xuantong/xuantong-http-bind-worker --regen-key
./build.sh restart http
```

### 9.5 重置节点 / 迁移节点

- 重置某 worker：`sudo systemctl stop <单元名>`，删除其 JSON、`key.txt`、DB（以及需要的
  `storage/`），`sudo systemctl start <单元名>` 后生成全新身份，再在前端添加。
- Docker 重置：`docker compose ... down -v` 会重置所有节点，慎用。
- 迁移：把上述配置文件、DB、`storage/` 与证书一起搬到新机器，修改
  `rpc_addr` / `public_addr` 后重新安装 systemd 单元并启动；master 台账里删除旧地址记录
  并用新地址重新添加。
- 移除节点：前端「节点管理」删除。worker 重启不会自动回册，需要重新添加。

### 9.6 数据清理

- 主机/任务结果：前端主机详情或 worker 数据库；不要直接删运行中的 SQLite 文件。
- 文件桶：前端「文件管理」按桶删除；`temp` 桶的对象取走即删，`sync` 是回传文件。
- 执行日志：admin 可在「执行日志」清空（会写 `log_clear` 墓碑）；
  主机详情里的「清空日志」只清该 worker 的任务日志。
- 磁盘告警：先查 `fileworker` 的 `storage/` 与 `beacons/temp`、`beacons/out`；
  Docker 下后者在容器内，重建容器即清空，但生成的产物若已推送 fileworker 仍会保留。

---

## 10. 故障排查

### 10.1 启动类

| 现象 | 原因 | 处理 |
|---|---|---|
| master 退出：`配置文件加载失败` / `解析失败` | 路径不对（相对启动目录）或 JSON 语法错误 | 用绝对路径 `--config`；`jq .` 校验 JSON |
| `监听 ... 失败: address already in use` | 端口被占用或重复启动 | `ss -lntp` 查占用；停止重复进程 |
| `控制面路由应为 6 条` / `数据面路由应为 7 条` | 手工改坏了 `routes` | 恢复原配置；确认要重置才清空 `route` 与 `routes`（会使存量后门失联） |
| worker 启动即退出 | 端口冲突、证书目录不可写、配置文件权限、`keys.local_key` 非 16 位 | 看日志首行错误；修正后重启 |
| 安装报「目标机没有 systemd」 | 目标机没装 systemd（如 OpenRC、极简容器） | systemd 是节点服务的唯一托管方式，该环境不支持节点安装 |
| 安装报「需要 root 才能安装 systemd 单元」 | SSH 账号不是 root | 部署对话框的 SSH 用户名填 `root`；或手工以 root 运行包内 `install.sh` |
| 单元起不来 / 反复重启 | `ExecStart` 指向的二进制不存在或不可执行；`WorkingDirectory` 不对 | `systemctl status <单元名>` 看退出码；`journalctl -u <单元名>` 看首行错误；重装一次即可按实际路径重新渲染单元 |
| Docker 构建失败 | 网络（镜像/npm）、`build/tools` 缺失、BuildKit 未启用 | 检查代理与 `build/tools/`；确认 `docker compose` v2 |

### 10.2 节点接入类

| 现象 | 原因 | 处理 |
|---|---|---|
| 添加节点失败 `connection refused` | 填了数据面端口而不是 gRPC 端口；worker 未启动；防火墙 | 用 7910/7920/7930/7940/7950；`ss -lntp` 确认监听；放行 master→worker |
| 添加节点失败 `context deadline exceeded` | master 到 worker 网络不通，或 `rpc_addr` 填错 | 从 master 主机 `nc -vz <ip> <port>` 验证 |
| 添加节点失败“鉴权失败/密钥错误” | 接入密钥不匹配（复制粘贴多了空格、用了别的节点 key.txt） | 重新从日志或 `key.txt` 复制 16 位串 |
| 节点添加后频繁离线 | worker 重启后地址/密钥变化；网络抖动；`last_error` 有具体原因 | 看台账 `last_error`；重新探活；必要时删除重加 |
| 改了 `XT_PUBLIC_HOST` 后节点显示旧地址 | master 台账缓存了添加时的 `meta_json` | 「节点管理」点探活或删除后重新添加 |
| worker 重启后不会自动上线 | 设计如此：worker 不注册、无周期心跳 | 台账记录仍在；点「探活」即可恢复。若密钥/地址变了需重新添加 |

### 10.3 控制台 / 前端类

| 现象 | 原因 | 处理 |
|---|---|---|
| `/app/` 404 或白屏 | 前端资源没内嵌进二进制（编译 master 前没构建前端） | 看启动日志里的「没有内嵌前端资源」告警；`./build.sh frontend` 后重新编译 master |
| 静态资源 404 / 菜单偶发打不开 | 反向代理或浏览器缓存了旧 `index.html` | 强刷；检查反代缓存策略；确认发版后 master 已重启 |
| `localhost:9528` 接口 401/跨域 | master 未启动或代理目标错 | 确认 `VITE_PROXY_TARGET`；登录后重试 |
| 登录后很快又回登录页 | master 重启导致令牌丢失（会话不持久化） | 重新登录；这是预期行为 |
| 前端访问地址不是 `/app/` | 改了 `console_path` | 访问 `/<console_path>/#/login` |
| 浏览器提示"不安全" | 控制台开了加密且用 master 自签证书 | 核对启动输出里的 `证书指纹（SHA-256/SPKI）` 后手动信任；或改用内部 CA 签发的证书（`ssl.cert_file` / `ssl.key_file`） |
| 浏览器提示"名字不匹配" | `ssl.public_host` 与实际访问用的主机名不一致 | 把 `ssl.public_host` 改成浏览器里敲的地址（改完删 `ssl.cert_dir` 重启以重新签发） |
| 控制台打不开且 master 启动即退出 | `ssl.enabled=true` 但证书不可用（文件缺失、私钥不配对） | 修好 `ssl.cert_file`/`key_file` 或 `ssl.cert_dir`；master 不会静默退回明文，这是有意的 |

### 10.4 植入端与任务类

| 现象 | 原因 | 处理 |
|---|---|---|
| 后门运行后长时间不上线 | `public_addr` 不可达、防火墙、NAT 未映射、协议/路由不匹配 | 从目标机访问 `http://<public_addr><routes[0]>`，能收到 HTTP 响应（伪装页也算链路通）；检查端口映射 |
| 后门首次运行没有立即上线 | 启动有约 10 秒沙箱延时检测（`sandboxDelaySeconds`），CPU/内存/磁盘条件不满足会直接退出 | 等待；在真实/达标环境测试 |
| 上线后又掉线 | 5 次心跳失败会休眠 30 分钟；连续失败次数过多会退出 | 检查 `27001` 连通性；重启后门 |
| 主机在线但命令无结果 | 任务未下发到正确 worker、后门心跳间隔未到、结果被清空 | 确认主机归属节点在线；等待 `profile.scheduler.sleep_seconds`（默认 10s）+ jitter（默认 0–20%） |
| 旧后门提示“不支持该功能” | 存量后门不认识 0xB3/0xB4 等新任务 | 重新生成后门；旧 0xA3 仅保留终止修复 |
| 进程注入下发失败 | 无 `payload_artifact`、主机不是 Windows x64、caps 不含 `proc_inject_v1` | 先生成 Windows shellcode；确认主机类型与 caps |
| 进程浏览器只显示 PID/名称 | 后门未上报 `proc_list_v2`（旧后门），或缓存仍是旧格式 | 重新生成并部署后门；旧后门可继续查看 PID/名称 |
| 进程浏览器刷新超时 | 主机离线、心跳间隔较长、任务队列拥塞或 0xA2 未回报 | 确认主机在线与 sleep 间隔；等待后重试；检查 worker `c2_task_log` 是否有 0xA2 记录 |
| 终止进程不可用/失败 | 非 admin、后门缺 `proc_kill_v1`、PID 是自身/系统进程或不在最近快照 | 使用 admin；重新生成后门；刷新进程列表；换目标 PID |
| 升级后进程浏览器无完整字段 | 只升级了 master/前端，后门仍是旧版 | 按 9.3 顺序重新生成并部署后门 |
| 生成后门编译失败 | 缺 go/garble/upx/Mangle/mingw，或 `beacons_dir` 不对 | 在 http 节点 `which` 检查；确认模板树存在 |
| 生成后门很慢/失败 | 编译占用 CPU、临时目录磁盘不足、garble/UPX 资源消耗 | 扩容；清理 `beacons/temp`、`beacons/out` |

### 10.5 文件与终端类

| 现象 | 原因 | 处理 |
|---|---|---|
| 文件投递/回传无响应 | 后端载荷未支持凭据握手；文件管理节点未添加；数据面地址不可达 | 重新编译并部署载荷；添加 file 节点；从目标机测 `27003` |
| 操作员下载/上传 401 或过期 | 临时凭证 TTL 默认 5 分钟且单次/短时使用 | 刷新页面重新获取凭证；大文件在有效期内完成 |
| 文件下载 404 | 对象 key 不存在或桶不对；`temp` 桶取走即删 | 确认桶与对象；重新上传 |
| 终端打不开 / 立即断开 | pty 节点离线、主机离线、会话凭证单次且 10 分钟过期、`public_addr` 不可达 | 按顺序检查节点、主机、地址；重新发起会话 |
| 浏览器拦截终端连接 / 上传下载失败 | 控制台开了加密 + 终端 `ws://`、文件 `http://` 属混合内容 | 给数据面配 `wss://` / `https://` 反代（§5.4）；或把 `ssl.enabled` 置回 `false` 用明文控制台（缺省行为） |
| nc 终端打不开 | nc 节点离线、主机已被其他操作员占用、凭证过期、`public_addr` 不可达 | 查看主机 `occupied_by`；重新发起；检查 27005 |
| nc 主机不上线 | 反弹端口未映射/被防火墙拦截；目标连的端口不在 `shell_ports` | 确认 compose 端口映射与 `XT_NC_SHELL_PORTS` 一致 |
| 关闭终端弹窗后 shell 还在 | 设计如此：关闭只断开操作员，不终止反弹 shell | 用列表「下线」终止 |
| 仪表盘资源显示不可用 | worker 非 Linux，`system.available=false` | 正常现象，不伪造数据 |

### 10.6 数据与升级类

| 现象 | 原因 | 处理 |
|---|---|---|
| `database is locked` | 同一 DB 被多个进程打开，或异常退出留下锁 | 确认没有重复启动；停进程后重启；必要时清理 `-wal`/`-shm`（先备份） |
| 升级后无法登录 | `secure_key` 变了，旧口令密文无法校验 | 恢复原 `secure_key`；或重建用户库 |
| 升级后节点密钥无法解密 | `secure_key` 变了，台账里的接入密钥密文失效 | 恢复原 `secure_key`，或删除节点重新添加 |
| 升级后前端 404 | 换的二进制不是含前端产物的版本 | 用完整发版包（或重新 `./build.sh frontend` + `backend master` 编译的二进制） |
| 旧配置无法启动 | 旧版 `c2worker.json` / `c2worker.db` 未迁移 | 让 `http_bind_worker` 首启自动更名；检查目录权限 |

---

## 11. 命令速查

```bash
# ---- Docker ----
./build.sh                       # 构建六个镜像
./build.sh up                    # 构建并启动
./build.sh up master http        # 只启动部分节点
./build.sh up --no-build         # 不重建镜像直接启动
./build.sh ps
./build.sh logs http --tail 100
./build.sh stop
./build.sh restart
./build.sh down
docker compose -f build/docker/docker-compose.yml down -v

# ---- 发版包 ----
./build.sh release
./build.sh release master http
./build.sh frontend
./build.sh backend master http
./build.sh package master http

# ---- 本地开发 ----
mise install
mise run install
mise run backend-master
mise run backend-http-bind-worker
mise run backend-pty-worker
mise run backend-fileworker
mise run backend-nc-worker
mise run frontend

# ---- 运行诊断 ----
docker logs xt-master --tail 200
docker logs xt-http-bind-worker 2>&1 | grep '接入密钥'
systemctl status xuantong-master
journalctl -u xuantong-master -f
tail -f /opt/xuantong/master/logs/xuantong-master.log
ss -lntp | grep -E '8080|7910|7920|7930|7940|7950|2700[1-6]|4444|300[0-9][0-9]'

# ---- 密钥轮换 ----
./xuantong-http-bind-worker --regen-key   # 然后重启并在前端重新添加节点
```

---

## 12. 相关文档

| 文档 | 内容 |
|---|---|
| [build/README.md](../build/README.md) | 构建脚本、Dockerfile、节点选择、产物布局、工具链 |
| [rpc-spec.md](rpc-spec.md) | gRPC 契约、鉴权、直传协议、错误语义、部署约定 |
| [plugin.md](plugin.md) | 插件包加工登记、加载链路与执行语义 |
| [web-client/README.md](../web-client/README.md) | 控制台页面、开发与构建 |
| [CLAUDE.md](../CLAUDE.md) | 代码结构、协议细节与开发规范（面向贡献者） |
