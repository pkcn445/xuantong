# build —— 构建与打包

仓库里所有与"编译构建"相关的素材、脚本、产物都收在这个目录，仓库根只留源码与运行时资源。

> 本文只讲**怎么构建和打包**。部署形态、端口与网络、节点接入、配置密钥、
> 升级备份与故障排查见 [docs/deployment.md](../docs/deployment.md)；
> 项目入口见 [README.md](../README.md)。

```
build/
├── docker/           Docker Compose 交付（默认路径）
│   ├── Dockerfile            多阶段：前端 + Go 编译 + 六个运行时 target
│   ├── docker-compose.yml    master / http_bind_worker / pty_worker / fileworker / nc_worker / proxy_worker
│   └── entrypoint-master.sh  master 容器入口（准备 /data 后启动 master）
├── scripts/          构建脚本（仓库根 ./build.sh 是它的薄封装）
│   ├── build.sh       总入口：docker|up|stop|restart|down|ps|logs|release|frontend|backend|package|nodes|clean
│   ├── common.sh      共享函数：节点短名/别名、选择解析、日志
│   ├── docker.sh      compose 构建/启动/停止/日志（支持选节点）
│   ├── frontend.sh    web-client（Vite）生产包 -> internal/master/webui/dist（编译时内嵌进二进制）
│   ├── backend.sh     按节点编译 Go 二进制 -> build/dist/bin（-j 并行、--trimpath）
│   ├── release.sh     release 编排：frontend（含 master 时）+ backend + package
│   ├── package.sh     发版打包：单文件交付包（内含每节点一个 zip）
│   ├── install-worker.sh  xt-package/1 标准安装脚本（打进 worker 包）
│   └── clean.sh       清宿主机构建产物（--all 连工具链一起清）
├── release/          交付物素材（由 package.sh 打进交付目录）
│   ├── README-release.md   交付目录根 README 模板
│   ├── master-README.md    master.zip 内的部署指南
│   └── configs/            五类 worker 的初始 config.json 模板（无密钥）
├── tools/            http_bind_worker 编译工具链素材：go.tar.gz（GitHub 镜像不含，见下）、upx、garble、Mangle
└── dist/             裸机发版产物（不入库，全量 gitignore）
    ├── bin/           六个 Go 二进制
    ├── xuantong_release_v1.0.0/   未压缩交付目录（每节点一个 zip + SDK.zip + DSH 插件包 + README.md）
    └── xuantong_release_v1.0.0.zip  最终单文件交付包（整个目录压缩，发给用户的就是它）
```

## 节点选择

所有涉及节点的构建/运行命令（`docker`/`up`/`stop`/`restart`/`ps`/`logs`/`backend`/
`package`/`release`）都支持按节点选择，短名为 `master` / `http` / `pty` / `file` / `nc` / `proxy`，
不指定时默认六个节点全部。别名（`http_bind_worker`、`pty_worker`、`fileworker`、
`nc_worker`、`proxy_worker`、`forward`、`netcat`、`listener`、`terminal`、`storage` 等）与完整对照可用
`./build.sh nodes` 查看。
前端产物是 master 的一部分，由 `release` 在包含 master 时自动构建。

```bash
./build.sh nodes                        # 节点短名、别名、二进制、compose 服务一览
./build.sh backend master http          # 只编译 master 与 http_bind_worker
./build.sh backend -n pty,file -j 2     # 逗号分隔，两个并行编译
XT_NODES=master ./build.sh backend      # 环境变量给默认选择（命令行优先）
```

也可以写成 `-n master,http`、`--nodes master`、`-a/--all`，或直接给位置参数。

## 一、Docker Compose（默认，推荐）

六个节点各一个容器，全部基于 `ubuntu:22.04`。**前端与 Go 二进制都在容器内编译**，
宿主机只需要 Docker（BuildKit），不再需要安装 Go / Node。

```bash
./build.sh              # 构建六个镜像（= docker compose build）
./build.sh up           # 构建并后台启动
./build.sh ps           # 查看状态
./build.sh logs         # 跟随全部日志
./build.sh logs http    # 只看监听器节点日志（节点短名或 compose 服务名均可）
./build.sh down         # 停止并移除容器（保留数据卷）
```

按需只构建/启动某几个节点：

```bash
./build.sh docker master http        # 只构建 master 与 http_bind_worker 镜像
./build.sh up master http            # 构建并启动这两个节点
./build.sh up master --no-build      # 不重建镜像，直接启动
./build.sh stop pty file             # 只停终端节点与文件管理节点
./build.sh restart file              # 只重启文件管理节点
./build.sh logs pty --tail 50        # 只跟终端节点日志，回看 50 行
```

等价的原生命令：

```bash
docker compose -f build/docker/docker-compose.yml build
docker compose -f build/docker/docker-compose.yml up -d
```

### 对外地址：XT_PUBLIC_HOST

`XT_PUBLIC_HOST` 是本机对外可达的 IP/域名，会被写进后门配置、终端地址和文件直传地址。
不设置时默认 `127.0.0.1`，只适合本机调试。

```bash
XT_PUBLIC_HOST=192.168.1.10 ./build.sh up
```

改了 `XT_PUBLIC_HOST` 后，master 台账里缓存的公开端点仍是旧值；到“节点管理”点一次
对应节点探活（或删掉重新添加）即可刷新。

其他可覆盖的构建参数（都可写在 `build/docker/.env` 或环境变量里）：

| 变量 | 默认值 | 用途 |
|---|---|---|
| `UBUNTU_IMAGE` | `hub.atomgit.com/amd64/ubuntu:22.04` | 所有阶段的基础镜像 |
| `XT_VERSION` | `1.0.0` | 镜像 tag |
| `NODE_VERSION` | `22.23.3` | 前端构建用 Node 版本 |
| `NODE_DIST_MIRROR` | `https://npmmirror.com/mirrors/node` | Node 下载源 |
| `NPM_REGISTRY` | `https://registry.npmmirror.com` | npm 源 |
| `GOPROXY` | `https://goproxy.cn,direct` | Go module 代理（编译用 vendor，通常不触发） |
| `XT_NC_SHELL_PORTS` | `4444` | nc 反弹监听端口（逗号分隔）；多端口需同步增加 compose 端口映射 |
| `XT_PROXY_FORWARD_PORTS` | `30000-30099` | 代理节点转发端口区间（宿主机:容器同区间）；操作员指定的端口必须落在区间内 |
| `XT_PROXY_PORT_MIN` / `XT_PROXY_PORT_MAX` | `30000` / `30099` | worker 侧端口校验区间，须与上面的映射一致 |

### 首次启动后

1. 取各 worker 的 16 位接入密钥：

   ```bash
   ./build.sh logs http_bind_worker   # 日志里的“接入密钥”
   ./build.sh logs pty_worker
   ./build.sh logs fileworker
   ./build.sh logs nc_worker
   ./build.sh logs proxy_worker
   ```

2. 打开 `http://<XT_PUBLIC_HOST>:8080/app/#/login`。控制台默认以明文 HTTP 提供服务；
   要加密就把 master 数据卷里 `/data/config.json` 的 `ssl.enabled` 改成 `true` 后重启
   master——证书是它首启自动生成的自签证书（浏览器首次访问会提示"不安全"，手动信任即可），
   想核对证书是不是这一份，比对启动输出里的指纹：

   ```bash
   ./build.sh logs master | grep '证书指纹'
   ```

   > 控制台走 https 之后，浏览器直连的终端（`ws://`）与文件直传（`http://`）会被按
   > 混合内容拦截，详见 [部署与运行指南 §5.4](../docs/deployment.md)。

   管理员账号是 `admin`，**没有公开默认口令**：
   首次启动时随机生成初始口令并写入 master 数据卷的 `admin_bootstrap.txt`（0600），取出后登录：

   ```bash
   docker exec xt-master cat /data/admin_bootstrap.txt
   ```

   登录后从顶栏「修改口令」改成自己的口令（需原口令），改密成功后引导文件里的条目会被删除。
   忘了口令：`docker exec xt-master /app/master --config /data/config.json --reset-admin-password`。

3. 在“节点管理”添加节点。**同一 compose 网络内直接用服务名**（master 容器能解析）：

   | 节点 | 地址 | 端口 |
   |---|---|---|
   | 监听器节点（http） | `http_bind_worker` | 7910 |
   | NC 节点（nc，裸 TCP 反弹） | `nc_worker` | 7940 |
   | 终端节点（pty） | `pty_worker` | 7930 |
   | 文件管理节点（file） | `fileworker` | 7920 |
   | 代理节点（proxy） | `proxy_worker` | 7950 |

   跨机部署时，把地址换成目标机器的真实 IP。

### 数据持久化

六个命名卷分别挂在容器的 `/data`：

| 卷 | 内容 |
|---|---|
| `master-data` | `master.db`、`config.json`、证书 |
| `http-bind-worker-data` | `config.json`、`key.txt`、`http_bind_worker.db` |
| `pty-worker-data` | `config.json`、`key.txt`、`pty_worker.db` |
| `fileworker-data` | `config.json`、`key.txt`、`fileworker.db`、`storage/`（六个桶） |
| `nc-worker-data` | `config.json`、`key.txt`、`nc_worker.db` |
| `proxy-worker-data` | `config.json`、`key.txt`、`proxy_worker.db` |

删除数据卷等于重置节点身份：`access_key` 会重新生成，必须在前端删掉旧节点再按新密钥添加。
`docker compose down` 不会删卷；要连卷一起清用 `docker compose ... down -v`。

从旧版（`cd build/dist && docker compose ...`）迁移时注意：旧栈的容器名也是 `vb-*`，
先停掉旧容器；旧数据卷的项目名前缀是 `dist_`，改名前的版本是 `vermilion-bird_`，新栈是
`xuantong_`，需要时把旧卷内容拷到新卷（或在旧容器里把 `/data` 打包导出）再启动，避免
丢失 `master.db` 与节点身份。

从朱雀版升级到玄同版时有一处必须同步，否则 RPC 会失败：

- master 与各 worker 必须**同批升级**：进程间通讯已改为「明文 + 每节点自己的 16 位
  接入密钥」，不再有部署级共享令牌与进程间 TLS。旧节点与新 master 的鉴权模型不同，
  混跑必然失败。节点接入密钥本身不变（16 位 key.txt），台账里的密文照常可用。

### 配置

- master：`/data/config.json` 由入口脚本首启在 master 数据卷里生成（随机
  `session_key` / `secure_key`，逐部署不同）。镜像与仓库都**不再**烘焙或挂载可用配置，
  仓库里只有 `Config/config.json.example` 占位模板。改配置时把文件拷出改再拷回
  （`docker compose cp`），重启容器生效；不要用 `--init --force`（会轮换 `secure_key`，
  台账里的接入密钥与用户口令密文全部失效）。
- worker：首启在 `/data` 自动生成 `config.json` 与 `key.txt`，之后一直复用。
  要换接入密钥，用节点的 `--regen-key -c config.json`（换完在 master 前端用新密钥重新添加节点）。
- 编排用通用覆盖参数 `--set <JSON路径>=<值>` 把部署相关取值（对外地址、端口区间等）
  注入数据卷里的 `config.json`，不用改镜像里的文件。
- **不再有部署级共享令牌**：每个节点只认自己的 16 位接入密钥，master 调 worker
  带的也是它。各节点之间同样不需要对齐数据面通讯密钥——终端面、代理面与文件面的
  加密材料都由目标节点按会话 / 按 stream 铸发，master 只负责转发。开箱即用。
- 进程间 gRPC 是**明文**：跨机部署必须走内网 / VPN / SSH 隧道，把管理端口直接暴露
  到公网等于把节点接入密钥摊开。

### 跨机部署

每个节点都可以单独跑一份 compose（或在目标机器上只启动对应服务）：

```bash
XT_PUBLIC_HOST=<目标机IP> ./build.sh up
```

master 只需能拨通各 worker 的 gRPC 端口；浏览器与被控端只需能访问
`XT_PUBLIC_HOST` 上的数据面端口。节点仍由操作员在 master 前端按 IP、端口、密钥添加，
worker 不会主动注册。

## 二、交付包（无 Docker 环境）

```bash
./build.sh release                    # 单文件交付包 = frontend + backend + package
./build.sh release --version v1.2.0   # 指定交付版本（缺省 v1.0.0）
./build.sh release master http        # 只发 master + http_bind_worker（调试用）
./build.sh release pty                # 只发终端节点（自动跳过前端构建）
./build.sh release --no-dsh-plugin    # 不发 DSH 插件包
```

缺省产物是**单文件交付包** `build/dist/xuantong_release_v1.0.0.zip`，解压得到同名交付目录
（构建机上未压缩的目录也保留在 `build/dist/xuantong_release_v1.0.0/` 便于检查）：

```
xuantong_release_v1.0.0.zip
└── xuantong_release_v1.0.0/
    ├── master.zip              master 二进制 + config.json + 单元 + 单元安装器 + README.md（不带 install.sh）
    ├── http_bind_worker.zip    标准安装包 + beacons/ + tools/（Go/garble/UPX/Mangle）
    ├── fileworker.zip          标准安装包（package.json + install.sh + config.json + 二进制 + 单元 + 单元安装器）
    ├── pty_worker.zip
    ├── nc_worker.zip
    ├── proxy_worker.zip
    ├── SDK.zip                 sdk/ 源码套件（含 vendor/，仓外可离线构建；不带 install.sh）
    ├── dsh-xuantong-<ver>.zip  DSH 插件安装包（唯一插件交付形态；解压即用，含 INSTALL.md；不随节点选择变化）
    ├── README.md               交付说明（逐个包的作用、部署顺序、校验方式）
    └── SHA256SUMS.txt          逐包校验和（sha256sum -c 校验，覆盖目录内全部 zip）
```

**包根即安装根**：worker 包的 `package.json` 里 `binary` 就写包根下的文件名，解包目录与
安装后的运行目录结构一致；master 包与 SDK 包不带 `install.sh`（前者手工启动，后者是源码套件）。

### 2.1 包内 `config.json` 与密钥

每个 zip 都带该节点的**初始配置模板**（`build/release/configs/`，master 复用
`Config/config.json.example`），只写运维要调的字段：

| 节点 | 模板来源 | 典型字段 |
|---|---|---|
| `master` | `Config/config.json.example` | `master.listen` / `console_path` / `ssl.*`（密钥留空） |
| `http` | `build/release/configs/http_bind_worker.json` | `listen` / `public_addr` / `builder.*` / `limits.*` |
| `file` | `build/release/configs/fileworker.json` | `listen_api` / `listen_beacon` / `public_addr_*` / `storage.local.root` |
| `pty` | `build/release/configs/pty_worker.json` | `listen` / `public_addr` |
| `nc` | `build/release/configs/nc_worker.json` | `shell_bind` / `shell_ports` / `public_addr` |
| `proxy` | `build/release/configs/proxy_worker.json` | `port_min` / `port_max` / `public_addr` |

- 模板里 **六个密钥字段一律留空**（`session_key`/`secure_key`/`access_key`/`payload_secret`/`local_key`），
  节点身份由目标机安装/首启时用密码学随机源生成，逐部署不同；
- `package.sh` 有两条断言把关：包内不得出现 `key.txt`/`*.db`/`admin_bootstrap.txt`，
  且 `config.json` 的密钥字段必须为空——跑不过直接打包失败；
- 打包期还会用**这一版二进制**对每份模板跑一次 `--init`：字段名写错（`encoding/json`
  会静默忽略）或取值非法会当场报错；master 模板另断言空密钥被补齐为 16 位。

### 2.2 监听器节点的编译工具链

`http_bind_worker.zip` 额外带 `tools/`（`go.tar.gz`、`garble`、`upx`、`Mangle`）与
`beacons/` 模板树。Go 以压缩包形态入包（发行版上万文件，摊开会撑爆安装包文件数上限），
`install.sh` 在目标机上摊开为 `tools/go`、建 `tools/bin/go` 软链，并把 `builder.*` 写成
安装目录内的绝对路径、服务环境补 `GOROOT` 与 `PATH`。mingw 不随包分发（体积与目标库依赖
不可控），缺了由 `install.sh` 尽力 apt 安装。

### 2.3 打包依赖与自检

- 构建机需要 Go（编译）、Node 22（前端构建与 DSH 插件打包）以及 `zip` 或 `python3`（打 zip）。
  `package.sh` 按 `zip` → `python3 -m zipfile` → 报错降级。
- 目标机不需要 `zip`：安装器把 zip 校验后重新打成 tar.gz 再上传，目标机只用 `tar`。
- 只编译不打包：

```bash
./build.sh frontend                    # 只在包内包含 master 时需要
./build.sh backend master http         # 按节点编译
./build.sh package master http         # 按节点打包（依赖上两步的产物）
./build.sh package -n file -o /tmp/rel # 只打文件节点，输出到 /tmp/rel
```

每个节点包都带该节点的 systemd 单元模板与 `install-systemd.sh`：**节点服务由 systemd
托管**，单元内容在目标机上由安装器渲染生成，仓库 `deploy/systemd/` 里的那份是唯一来源。

### 2.4 DSH 插件包（默认随交付）

交付目录默认包含 `dsh-plugin-xuantong/` 打出的一份插件包（与节点选择无关）：

- `dsh-xuantong-<ver>.zip`：解压即用的插件目录（含 `INSTALL.md`、`README.md`、测试与打包脚本）；
  在 DSH 的 Plugins 页面选「Add plugin」指向解压目录即可安装。这是**唯一**的插件交付形态：
  `npm pack` 顺带产出的 `local-dsh-xuantong-<ver>.tgz` 只留在插件源码目录的 `dist/` 本地，
  不进入交付包，避免用户不知道该装哪个。

`package.sh` 打包时现场执行 `cd dsh-plugin-xuantong && npm run pack`：先校验 playbook 定义、
跑插件单测（`node --test`），再出包，保证交付的插件与本次源码一致。构建机没有 node/npm 时
回落到 `dsh-plugin-xuantong/dist/` 里已有产物并告警；两者都没有则打包失败并提示。

- 跳过插件包：`--no-dsh-plugin`（`./build.sh release --no-dsh-plugin` 同样生效）。
- 插件版本取 `dsh-plugin-xuantong/package.json`，与平台交付版本 `--version` 相互独立。
- 插件说明与安装步骤会写进交付目录的 `README.md`（模板占位符由 `package.sh` 渲染）。

完整部署步骤（master 安装 systemd 单元、节点手工安装、升级与备份）见
[docs/deployment.md §6](../docs/deployment.md#6-交付包部署裸机--无-docker) 与交付目录里的
`README.md`。

## http_bind_worker 编译工具链（tools/）

`http_bind_worker` 在**它所在的容器/机器**上编译后门，运行期需要 `go`、`garble`、`upx`、
`Mangle`，stager 还需要 `x86_64-w64-mingw32-gcc`：

> **GitHub 镜像说明**：本仓库的 GitHub 镜像**不含** `build/tools/go.tar.gz`（旧架构时期仓库根目录
> 还有一份同内容的 `go.tar.gz`，同样一并移除）——该工具链压缩包历史上曾达 191MB，超出 GitHub
> 单文件 100MB 上限，已从提交历史中移除。从 GitHub 克隆后构建前，请自行把
> **Go 1.27.4 linux-amd64** 工具链压缩包放到 `build/tools/go.tar.gz`（压缩包根目录为 `go/`，
> Dockerfile 直接 `ADD` 解压到 `/usr/local`）；`garble`、`upx`、`Mangle` 体积小，仍随仓库提供。
> 该压缩包只用于 Docker 镜像与裸机交付包构建，不参与 Go 源码编译。

- Docker：`build/docker/Dockerfile` 的 `http_bind_worker` target 会安装 mingw/gcc，
  并从 `build/tools/` 取用 go/garble/upx/Mangle；Go 二进制从 `go-builder` 阶段复制，
  避免重复解压。
- 裸机交付包：`build/tools/` 的原样搬进 `http_bind_worker.zip` 的 `tools/`，由
  `install.sh` 在目标机摊开并写回 `builder.*`（见 §2.2）；mingw 由安装脚本尽力 apt 补齐。
- 换工具链版本：直接替换 `build/tools/` 下的文件，重新构建即可，不要去改 Dockerfile。

## Docker 构建上下文

compose 的构建上下文是**仓库根目录**（`context: ../..`），由仓库根的 `.dockerignore`
裁剪：`.git`、`build/dist`、`web-client/node_modules`、运行时数据库/密钥、openspec 等
都不会进入上下文。`build/tools/` 与 `internal/httpworker/builder/beacons/` 是必需素材，
不要加进忽略列表。

## 清理

```bash
./build.sh clean          # 清宿主机构建产物，保留 tools/
./build.sh clean --all    # 连 tools/ 一起清（之后需自行放回工具链才能打包）
```

Docker 镜像与数据卷不在这里清理：

```bash
docker compose -f build/docker/docker-compose.yml down --rmi local -v
```
