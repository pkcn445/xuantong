# 提案：控制台默认回到明文，加密改为显式开启

## Why

`harden-console-api-tls` 把控制台改成了默认 TLS，理由是 admin 令牌不该明文过网。实施后暴露的问题比它解决的问题更疼：控制台变成 https 之后，浏览器直连的终端（`ws://`）与文件直传（`http://`）成了**混合内容**，Chrome 与 Firefox 直接拦截——默认部署下超级终端、NC 终端、文件上传与下载**全部不可用**。

补齐这三个 worker 数据面的 TLS 是跨进程接口变更：要动 proto 语义、四棵 Beacons 模板树与被控端侧协议，代价远大于这条链路的收益——这是一个由操作员本机掌控网络的内网工具，控制台地址与令牌走的是部署方自己的网络。

运维明确要求：**master 不要 https**。本变更把控制台的缺省行为改回明文 HTTP；加密能力**全部保留**，但改为运维显式开启（`ssl.enabled=true`）。这样既去掉"升级即加密 → 浏览器直连全断"的连带后果，也不把加密能力一并废掉。

不做的后果：控制台继续默认 https，浏览器直连功能继续坏着；或者在没有 worker 数据面 TLS 的前提下硬撑，运维必须自己搭反代才能用终端。

## What Changes

- **BREAKING** 控制台缺省改为明文 HTTP：访问地址由 `https://` 变回 `http://`。
- `ssl.enabled` 由"未配置按开启处理"改为"未配置按关闭处理"；显式写 `true` 才开启加密。
- `ssl.enabled` 的字段形态由 `*bool` 收敛为普通布尔：缺省明文之后"没写"与"写了 false"已经没有区别，指针布尔失去存在理由。
- **加密能力全部保留**：配 `ssl.enabled=true` 后仍是自签或自带证书、证书不可用即终止启动不回落明文、附 HSTS 头、启动输出给证书指纹。
- 配置形态、证书目录语义、指纹口径与节点一致等一概不变。
- 文档与部署指南改回"默认明文"，并写清两件事：想开加密的部署如何开；开启后数据面必须同时处理（混合内容），或者接受反代方案。
- 容器部署：master 首启生成的配置写 `ssl.enabled=false`；证书目录仍落在数据卷上，将来开启加密时不换证书。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-transport`: 控制台的缺省传输由 TLS 改为明文 HTTP；加密改为运维显式开启；启动输出在明文模式下给出明文访问地址并说明控制台未加密。

## Impact

- **master 进程**：
  - `pkg/config/config.go`：`SSLConfig.Enabled` 由 `*bool` 改为普通 `bool`；`SSLEnabled()` 缺省返回 false；`Normalize()` 不再补缺省、只在加密开启时补 `cert_dir`；`Default()` 写 `enabled=false`。
  - `internal/master/server.go`：`runConsole` 的分支逻辑不变（仍由 `cfg.SSLEnabled()` 决定），明文模式的启动输出已存在，加密模式的证书准备路径保留。
  - `cmd/master/main.go`：`--public-host` / `--console-cert-dir` 两个参数保留（加密路径仍需要它们），仅在 `--init` 写配置时生效的语义不变。
- **配置**：`Config/master.json` 的 `ssl.enabled` 置为 false；容器内由 `entrypoint-master.sh` 首启 `--init` 生成的配置同样为 false。
- **前端**：`web-client/.env.development` 的开发代理目标改回 `http://localhost:8080`（`vite.config.js` 的 `secure:false` 保留，本机开加密时仍能代理）。
- **文档**：`README.md`、`build/README.md`、`docs/deployment.md`、`CLAUDE.md`、`docs/security-hardening.md`、`build/docker/docker-compose.yml` 注释。
- **不涉及**：`pkg/proto/*.proto`、后门模板树、Beacons 源码、控制面/数据面协议、路由下标、任务类型、token 位置、桶权限。
