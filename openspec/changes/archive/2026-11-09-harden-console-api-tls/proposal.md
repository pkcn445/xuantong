# 提案：控制台 API 启用 TLS

## Why

master 的控制台 API 与前端静态资源在 `:8080` 上以明文 HTTP 提供：登录接口 `/api/v1/login` 回传登录令牌，之后每个受保护接口都把这个令牌原样放在 `Authorization` 头里带着走。任何能在这条链路上听包的人——同网段的其他人、能读镜像流量的旁路、部署环境里做端口转发的中间环节——都能拿到一个 admin 令牌，而 admin 令牌能对全部受控主机下发命令、投递文件、生成后门、读执行日志。控制台是这个平台里权限最高的面，却偏偏是唯一一条不加密的链路。

上一轮加固把进程间 gRPC 全部改成了 TLS 并用 SPKI 指纹固定对端身份，worker 的终端/文件数据面也各自有加密；控制台这条"操作员 ↔ master"的链路是剩下的那一段明文。这次补上它。

## What Changes

- **BREAKING** master 默认以 TLS 提供控制台 API 与前端静态资源，浏览器访问地址变为 `https://<host>:8080/<console_path>/`。运维可显式把 `ssl.enabled` 置为 false 退回明文（例如控制台整体挂在 TLS 终止的反向代理之后）。
- `master.json` 新增 `ssl` 配置段：`enabled`（缺省开启）、`cert_file`/`key_file`（运维自带证书）、`cert_dir`（自动生成自签证书的目录）、`public_host`（写进证书 SAN 的对外可达主机名）。
- 未提供证书时，master 首次启动自动生成一套自签证书（含对外主机名的 SAN），已存在的证书复用、不随重启轮换；证书加载失败时终止启动，**不回落到明文监听**。
- 启用 TLS 时响应附带 HSTS 头；启动输出给出 `https://` 访问地址与证书 SHA-256 指纹，指纹的呈现方式与 worker 节点证书指纹一致。
- 前端零改动：静态资源与接口都走相对路径，https 下原样工作。开发环境把 Vite 代理目标改为 `https://localhost:8080` 并接受自签证书。
- 容器部署：master 容器入口把对外主机名写进配置，证书目录落在数据卷上，重启不换证书。
- 文档同步：`README.md`、`build/README.md`、`docs/deployment.md`、compose 注释里的控制台地址改为 https。

**已知副作用（实施时发现，写在提案里而不是默默替用户决定）**：控制台变成 https 后，浏览器页面 origin 变了，浏览器直连的终端 WebSocket（`ws://`）与文件直传（`http://`）属**混合内容**，Chrome 与 Firefox 都会拦截——默认部署下终端与文件上传在浏览器里不可用，直到运维给数据面配 TLS 反代（`public_addr` 写 `wss://` / `https://`）或把控制台显式退回明文（`ssl.enabled=false`）。给 worker 数据面加 TLS 属跨进程接口变更，需另开变更（见 design.md 决策 9）。

不涉及控制面/数据面协议、路由下标、任务类型、token 传输位置与后门模板：**后门模板与 Beacons 源码零改动**，`pkg/proto/*.proto` 零改动。

## Capabilities

### New Capabilities

- `console-transport`: 控制台（master 的 HTTP 面）的传输安全：默认以 TLS 提供服务、证书来源与轮换策略、TLS 开启时的响应安全策略、以及访问地址与证书指纹的可观测性。

### Modified Capabilities

（无：控制台前端的浏览器侧行为不因传输层加密而改变，相对路径的静态托管与接口契约已在 `console-webui` 中描述。）

## Impact

- **master 进程**：
  - `pkg/config/config.go`：`Config` 新增 `ssl` 段；`Normalize()` 负责把"未配置"与"显式关闭"区分开（`enabled` 用 `*bool`），缺省开启；`Validate()` 校验证书路径成对出现。
  - `internal/master/server.go`：`runConsole` 按配置走 `ListenAndServeTLS` 或 `ListenAndServe`；TLS 时加 HSTS 头；启动输出给出 https 地址与证书指纹。
  - `cmd/master/main.go`：新增 `--public-host` 参数（写进证书 SAN）；TLS 证书准备失败即终止启动。
  - `pkg/rpc/tls.go`：`EnsureCerts` 复用为控制台证书生成器（同一套自签 CA/叶证书逻辑，SAN 含额外主机名）；补一个"从证书文件算 SHA-256 指纹"的辅助函数。
- **配置**：`Config/master.json` 新增 `ssl` 段；容器内由 `build/docker/entrypoint-master.sh` 首启生成时写入 `enabled`/`cert_dir`/`public_host`。
- **前端**：`web-client/.env.development` 与 `vite.config.js` 的代理目标改为 https 并接受自签证书（仅开发期）。
- **文档**：README.md、build/README.md、docs/deployment.md、CLAUDE.md、docs/security-hardening.md。
- **不涉及**：后门模板树、Beacons 源码、`pkg/proto`、控制面路由下标、任务类型、文件桶权限、worker 数据面（终端/文件直传本来就直连各 worker 节点，不经 master）。
