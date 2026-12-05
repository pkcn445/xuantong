# 玄同（Xuantong）

玄同是用于**授权红队演练与安全教学**的 C2（Command & Control）管控平台，
Go 后端 + Vue 3.5 深色控制台，采用 **master + 五类 worker** 的分布式架构。

- worker **启动不注册、没有周期心跳**：操作员在 master 前端按 IP、gRPC 端口与
  16 位接入密钥添加节点，master 只在业务调用时按需拨号、用完即关。
- 后门心跳、取任务、回结果全部在 `http_bind_worker` 进程内闭环，**热路径零 RPC**。
- 文件与终端字节流由浏览器/被控端**直连 worker**，不经过 master。
- 内置节点类型：监听器（http 后门回连 / nc 裸 TCP 反弹）、终端（pty）、文件（file）、代理（proxy）；
  后门编译工具链在 http 节点本机，不在 master。

> 本项目只应在取得明确书面授权的资产与隔离实验环境中使用。
> 使用者需自行确认授权范围并遵守当地法律法规。

## 架构

```
操作员浏览器 ──HTTPS──▶ master:8080（控制台 API / WebUI）
                   │ gRPC 按需拨号
      ┌────────────┼─────────────┬──────────────┬──────────────┐
      ▼            ▼             ▼              ▼              ▼
 http_bind_worker fileworker   pty_worker    nc_worker     proxy_worker
 27001/7910       27002/27003/7920 27004/7930  4444/27005/7940 27006/7950
      ▲            ▲             ▲              ▲              ▲
      └────────────┴─────────────┴──────────────┴──────────────┘
                       被控端 / 浏览器 / 外部客户端直连数据面
```

各进程职责、端口、数据流与安全边界见
[部署与运行指南](docs/deployment.md)。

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

打开 `http://<XT_PUBLIC_HOST>:8080/app/#/login`。控制台默认以**明文 HTTP** 提供服务——
登录令牌在链路上是明文，这是内网部署下的已知取舍；加密是可选的，写
`ssl.enabled=true`（容器里是 `/data/config.json`）后重启 master 即生效，
证书由 master 首启自动生成（自签，浏览器会报"不安全"，首次访问需手动信任），
想核对证书是不是这一份，比对启动输出里的指纹：

```bash
docker logs xt-master 2>&1 | grep '证书指纹'
```

管理员账号是 `admin`，**没有公开默认口令**：
首次启动时随机生成 16 位初始口令，写入 master 数据卷里的 `admin_bootstrap.txt`（0600），
取出后登录：

```bash
docker exec xt-master cat /data/admin_bootstrap.txt
```

登录后从顶栏「修改口令」改成自己的口令（需原口令），改密成功后引导文件里的条目会被删除。
忘了口令可执行 `docker exec xt-master /app/master --config /data/config.json --reset-admin-password` 重置。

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

需要 Go 1.20 与 Node 22；master 的登录会话由进程内置的内存会话存储保存，无需任何外部会话中间件：

```bash
mise install
mise run install
mise run init-master          # 生成含随机密钥的 config.json（已有则原样读取）

mise run backend-master
mise run backend-http-bind-worker
mise run backend-pty-worker
mise run backend-fileworker
mise run backend-nc-worker
mise run frontend                 # http://localhost:9528
```

master 的控制台在 `http://localhost:8080/app/`（默认明文；把 `config.json` 的
`ssl.enabled` 置为 `true` 即走 https，证书是自签的，浏览器首次访问需信任，启动输出里
有证书指纹可核对）。前端开发服务器自己也是 http，它把 `/api/v1` 代理到 master，
代理层已配 `secure:false`，本机临时开加密时不用改配置。

首次运行会在当前目录生成 worker 配置、`key.txt` 与 SQLite 库；节点由前端添加，
启动顺序无关。新生成配置的路由前缀是 8 位随机串（不再使用 `http`/`pty`/`nc`/`c2`），
存量配置与已有路由原样保留。

如果只想生成配置、不启动服务，可用各二进制的 `--init`（不监听端口、不启动会话存储、
不建库、不生成证书）：

```bash
go run ./cmd/master --init -c config.json      # 生成 config.json（随机 session_key / secure_key）
go run ./cmd/fileworker --init -c config.json  # 生成/补齐 config.json 与 key.txt
# 其余 worker 同理；六个进程各自一份 config.json，互不共享任何秘密
```

前端生产包构建：`./build.sh frontend`，产物同步到 `internal/master/webui/dist`，
编译 master 时由 `go:embed` 内嵌进二进制（控制台不再从磁盘目录读资源）。

## 构建与发版

```bash
./build.sh                  # 构建六个节点镜像
./build.sh release          # 裸机发版包 build/dist/xuantong_release_v1.0.0/（每节点一个 zip）
./build.sh nodes            # 节点短名、别名、二进制、compose 服务
```

详细参数、按节点选择与产物布局见 [build/README.md](build/README.md)。

> **GitHub 镜像说明**：本仓库不含 `build/tools/go.tar.gz`（旧架构时期根目录的 `go.tar.gz` 同样移除；
> Go 1.27.4 linux-amd64 工具链，历史上曾达 191MB，超出 GitHub 单文件 100MB 上限）。从 GitHub 克隆后构建前，请按
> [build/README.md](build/README.md) 的「http_bind_worker 编译工具链（tools/）」一节补齐。

## 文档

| 文档 | 内容 |
|---|---|
| [docs/deployment.md](docs/deployment.md) | 部署形态、端口与网络、Docker/跨机/裸机、配置密钥、运维排障 |
| [build/README.md](build/README.md) | 构建脚本、Dockerfile、节点选择、打包布局、编译工具链 |
| [docs/rpc-spec.md](docs/rpc-spec.md) | worker RPC 通讯规范、鉴权、文件/终端直传协议 |
| [docs/plugin.md](docs/plugin.md) | 插件包加工登记、加载链路与执行语义 |
| [sdk/spec/plugin-development.md](sdk/spec/plugin-development.md) | 插件开发规范（包结构、config.json、参数打包、入口/导入解析、Beacon API、bofcheck） |
| [web-client/README.md](web-client/README.md) | 控制台页面、开发与构建 |
| [CLAUDE.md](CLAUDE.md) | 代码结构与协议细节（面向贡献者） |

## 目录

```
cmd/                     六个进程入口
internal/                master 与五类 worker 实现
pkg/                     共享库：proto、config、crypto、routes、workersdk…
internal/httpworker/builder/beacons/   后门源码模板（独立 module，自带 vendor）
web-client/              Vue 3.5 + Vite 5 控制台
build/                   Dockerfile、构建脚本、工具链
deploy/                  裸机 systemd 单元模板（deploy/systemd/）与单元安装器
docs/                    部署、RPC、BOF 文档
openspec/                规范驱动变更工作区
Config/config.json.example   master 配置占位模板（真实配置由首启 --init 生成）
```

## 安全提示

- master 没有默认口令：管理员初始口令在首次启动时随机生成，写入配置同目录的
  `admin_bootstrap.txt`（0600）。`session_key` / `secure_key` 也由首启 `--init` 随机生成，
  仓库里只有 `Config/config.json.example` 占位模板。
- 进程间**没有部署级共享令牌**：全局只剩一种凭据——每个节点自己的 16 位接入密钥，
  节点首启时自行生成、master 添加节点时录入。进程间 gRPC 是明文，令牌随每次调用
  过网，因此管理端口默认只绑回环，跨机部署必须走内网 / VPN / SSH 隧道。
- `secure_key` 一旦有数据后不要随意修改，否则用户口令与 worker 台账密文失效；
  **旧版发版包曾分发仓库里的固定密钥**，用过旧包的部署必须按部署指南 §9.4 轮换。
- 各节点之间**不需要**对齐数据面通讯密钥：终端面、代理面与文件面的加密材料都由
  目标节点按会话 / 按 stream 铸发，master 只负责转发。
- 控制台与 worker gRPC 端口不要直接暴露公网；终端/文件数据面按需放行。
- 详细安全基线与密钥一致性要求见
  [docs/deployment.md](docs/deployment.md#34-安全基线必读)。
