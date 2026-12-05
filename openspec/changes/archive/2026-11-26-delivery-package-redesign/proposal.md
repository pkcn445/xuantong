# Proposal

## Why

当前发版包只有一种形态：`build/dist/APP.tar.gz`（六节点合包，`/APP/<节点>/` 布局 + `start.sh`/`Monitor.sh`），`--split` 时另出 `xuantong-<节点>.tar.gz`。这套形态解决的是「一台机器一次拉齐六个进程」，与产品实际的交付方式已经错位：

- **交付物无法按节点分发**。客户拿到的往往只需要 master；监听器节点要装到编译能力更强的那台机器，文件节点要装到磁盘大的那台。合包把这几个决策绑死成一次解包。
- **worker 没有一键部署入口**。平台已经内置 worker 自动部署器（SSH 口令 + `xt-package/1` 清单 + `xt-deploy/1` 结果），但它的安装包只认 **tar.gz**，而交付给客户的自然形态是 zip；运维要么自己在 Linux 上重打一次 tar.gz，要么放弃安装器、回到逐台手工解包。
- **监听器节点的编译工具链不在包里**。`http_bind_worker` 在**自己所在的机器**上编译后门，需要 Go / garble / upx / Mangle；现在这几样只在 Docker 镜像里装好，裸机部署要运维自己去 `build/tools/` 里翻文件、自己设 `GOROOT`/`PATH`，装错了才发现「编译」徽标不亮。
- **包内没有可编辑的配置**。裸机包只带 `config.json.example`（且 master 拒绝以它启动），`public_addr` 这类「部署时才知道」的字段没有落点：一键部署出去的 worker 对外地址恒为 `127.0.0.1`，浏览器与受控端都连不上，等于装完还要人工补配置。
- **SDK 没有随产品交付**。`sdk/` 是可独立交付的第三方开发套件，但发版脚本只出二进制包，客户要拿 SDK 得进仓库自己拷。

不做这件事的后果：交付形态与平台能力对不上——安装器在平台里闲着，客户拿到的包却装不进去；监听器节点装好也编译不了后门；每个部署都要人工补 `public_addr` 与工具链。

## What Changes

- **BREAKING**：发版产物从 `APP.tar.gz` 改为**带版本号的交付目录** `build/dist/xuantong_release_<版本>/`（缺省 `xuantong_release_v1.0.0`），内含按节点切分的 **zip**：`master.zip`、`http_bind_worker.zip`、`fileworker.zip`、`pty_worker.zip`、`nc_worker.zip`、`proxy_worker.zip`，以及 `SDK.zip`、交付说明 `README.md` 与 `SHA256SUMS.txt`。
- **新增**：每个 worker zip 都是 `xt-package/1` 标准安装包（根目录 `package.json` + `install.sh` + 二进制 + `config.json`），可**直接上传到文件节点、用控制台的「Worker 节点自动部署」一键安装并自动登记**。master.zip 与 SDK.zip 不带 `install.sh`（前者手工启动，后者是源码套件）。
- **新增**：master.zip 内含可直接编辑的 `config.json`（两个密钥留空）、`README.md`（本节点的部署指南）与 `start.sh`（首次启动自动补齐配置后前台拉起）。`master --init` 对**已存在但密钥留空**的配置改为补齐随机密钥并落盘，而不是直接报错——这样「包里的 config.json」既是人可读的配置模板，又不会让所有部署共享同一把密钥。
- **新增**：worker 包内的 `config.json` 是该节点的**初始配置**：安装时若目标机没有既有配置，就把它落盘为 `config.json`，再叠加安装参数与缺省值；升级时**不覆盖**既有配置（节点身份、路由与接入密钥不变）。
- **新增**：`http_bind_worker.zip` 附带编译工具链 `tools/`（`go.tar.gz`、`garble`、`upx`、`Mangle`）与 `beacons/` 模板树；`install.sh` 负责把工具链摊开、写好 `builder.*` 路径与服务环境（`GOROOT`/`PATH`），并在缺 mingw 时尽力经 apt 补齐（可关）。
- **新增**：安装器与 `install.sh` 支持**自动推导对外地址**：包内 `config.json` 的 `public_addr` 为空时，按目标机默认路由的源地址 + 本节点监听端口填 `public_addr`（`XT_NO_AUTO_PUBLIC_ADDR=1` 可关），使一键部署出来的节点开箱可被浏览器/受控端拨号。
- **新增**：master 的 worker 自动部署器**同时接受 `.zip` 与 `.tar.gz` 安装包**：本地按魔数识别格式、统一校验路径穿越/符号链接/体积上限，zip 包在上传前由 master 重新打成 tar.gz（目标机不需要 `unzip`），其余流程不变。控制台「选择安装包」列表同时展示两种后缀。
- **保留**：`--combined`（原 `APP.tar.gz`）与 `--split`（原每节点 tar.gz）两种旧形态继续可用，便于存量运维流程过渡。
- **spec 冲突与取舍**：`deployment-surface` 现行要求「裸机发版包 MUST NOT 包含 `config.json`」，与本提案「包内带 config.json」直接冲突。取舍是**保留安全意图、改变承载形式**：包内的 `config.json` MUST 是不含任何密钥的模板（`session_key`/`secure_key` 留空），随机密钥只在目标机首启的 `--init` 里生成；`admin_bootstrap.txt`、`*.db`、`key.txt` 仍 MUST NOT 进包。直接以模板启动 master（不经 `--init`）仍 MUST 被拒绝。

## Capabilities

### Modified Capabilities

- `deployment-surface`：交付物形态从单一 `APP.tar.gz` 改为带版本号的按节点 zip 目录；包内允许携带**无密钥**的 `config.json` 模板；master 引导补齐空密钥。
- `worker-deploy`：安装包格式从仅 tar.gz 扩展为 tar.gz 与 zip 两种；zip 包在 master 侧转封装后上传。
- `node-config-layout`：发版包的目录组织从「六节点合包 + 启动脚本」扩展为「每节点一个 zip，包根即节点运行目录」；worker 包内的 `config.json` 是初始配置而非运行时产物。

## Impact

**受影响的进程**：master（安装包校验/部署器、配置引导）、http_bind_worker（安装目录内的工具链与 `builder.*` 路径）、其余四类 worker（仅安装期配置落盘，进程代码不变）。

**受影响的代码/文件**：
- `build/scripts/package.sh`（重写：交付目录构建 + 三种模式）、`build/scripts/release.sh`、`build/scripts/install-worker.sh`（配置落盘、工具链、对外地址）、`build/scripts/build.sh`、`build/scripts/common.sh`（版本号助手）。
- 新增 `build/release/`（交付物模板：master 的 `start.sh` 与 `README.md`、交付说明、六份 `config.json` 模板）。
- `internal/master/deploy/`：`validator.go`（zip 解包与校验）、`runner.go`（zip → tar.gz 转封装后上传）、对应单测。
- `internal/master/api/deploy.go`：校验响应附带归档格式（只读展示，不改协议语义）。
- `pkg/config/config.go`：`Bootstrap` 补齐空密钥。
- `web-client/src/views/worker/DeployDialog.vue`：安装包列表接受 `.zip`。
- 文档：`build/README.md`、`docs/deployment.md`（§6 裸机/交付包）、`sdk/docs/worker-package.md`（`install.sh` 契约与 zip）、`CLAUDE.md`（构建与发版说明）。

**协议面**：不涉及 RPC、路由下标、任务类型与后门模板树——`sdk/proto`、Beacons 模板、`docs/rpc-spec.md` 均不需要改动。

**兼容性**：`xt-package/1` 清单字段不变（新增的只有包内文件与 `install.sh` 行为）；旧 tar.gz 安装包与 `--combined`/`--split` 产物继续可用；交付目录是新增形态，不删除旧产物路径（除非显式只用新形态）。
