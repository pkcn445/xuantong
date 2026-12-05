# Proposal

## Why

六个进程目前各用各的配置文件名与各自分散的位置（master 用 `Config/master.json`，五类 worker 用各自的 `http_bind_worker.json` / `pty_worker.json` / `fileworker.json` / `nc_worker.json` / `proxy_worker.json`），运维必须记住「哪个进程配哪个文件、放在哪」才能部署。

更麻烦的是为了让运维能临时改单个字段，同一套代码长出了 **19 种单项命令行覆盖 flag**（`--name` / `--listen` / `--public-addr` / `--rpc-listen` / `--rpc-addr` / `--protocol` / `--beacons-dir` / `--listen-api` / `--listen-beacon` / `--public-addr-api` / `--public-addr-beacon` / `--storage-root` / `--shell-bind` / `--shell-ports` / `--forward-bind` / `--forward-public-host` / `--port-min` / `--port-max`），同一个语义在 master 与 worker 上还叫不同的名字（`--public-addr` / `--public-addr-api` / `--public-addr-beacon`）。结果每加一个可调项就要同步改容器编排、安装脚本、部署文档三处，文档里还得挂一张六行对照表。

不统一的后果是：部署知识全部沉在运维脑子里、无法写进文档、也无法被工具校验；容器编排只能靠长串命令行参数表达配置，配置文件本身反而不是配置的唯一来源。

## What Changes

- **BREAKING**：六个进程的默认配置文件名统一为 `config.json`，默认路径统一为 `./config.json`；`-c <path>` 与 `--config <path>` 等价（同一变量，两个名字都注册），六个进程共用同一个入口约定。
- **BREAKING**：删除全部 19 种单项命令行覆盖 flag。对应字段一律保留在各自 `config.json` 里，**字段名与 schema 不变**。取而代之的是一个通用覆盖参数 `--set <json路径>=<值>`，供容器编排与安装脚本做定点注入。
- **BREAKING**：发版包（`APP.tar.gz`）与裸机启动脚本改为**每进程一个目录**（`master/`、`http_bind_worker/`…），每目录含自己的二进制与 `config.json`。
- **新增**：旧配置文件**自动认领**——目标 `config.json` 缺失而能按该进程的旧名找到旧配置时，重命名认领旧文件，绝不新建空配置（新建空配置会让路由、接入密钥、塑形快照全部丢失，已编译的后门会集体失联）。
- **新增**：节点运行期回写配置文件时改为**定点回写**（只改自己那一个字段），不再整份覆盖——`config.json` 成为运维主编辑面后，整份回写会吞掉运行期的手工修改。
- **新增**：新装时的证书目录缺省值从 `./Config/console-certs`（master）与 `./Config/certs`（http_bind_worker）收敛为进程目录下的 `./console-certs` 与 `./certs`；存量配置里这两个字段已写死具体值，不受影响。
- 配置文件的**相对路径语义不变**（继续相对工作目录解析），`config.json` 的 **schema 不变**，RPC 契约与后门模板树一律不动。

## Capabilities

### New Capabilities
- `node-config-layout`: 六个进程统一的配置布局与启动契约——每进程一目录、目录内一份 `config.json`、`-c config.json` 启动、通用 `--set` 覆盖参数、旧配置文件自动认领、节点运行期定点回写。

### Modified Capabilities
- `deployment-bootstrap`: 离线引导的配置文件名与参数面（统一 `config.json` 与 `-c`、`--init` 引导时认领旧配置而不是新建空配置、`--set` 取代单项覆盖 flag）。
- `deployment-surface`: 容器编排的配置来源与注入方式（数据卷内的 `config.json`、编排改用 `--set` 注入部署相关字段、占位模板改名）。

## Impact

**受影响的进程**：master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker（六者入口与配置加载路径全部改动）。

**受影响的代码**：
- `sdk/workersdk/`（SDK 模块）：新增统一的配置路径解析、旧配置认领、`--set` 通用覆盖实现；`sdk/docs/worker-package.md` 的第三方安装包契约同步。
- `pkg/config/`：master 的配置加载、引导、备份名、缺省路径与证书目录缺省值。
- `internal/{httpworker,ptyworker,fileworker,ncworker,proxyworker}/localcfg/`：各自的配置名常量、加载与认领逻辑。
- `internal/httpworker/server.go`：两处运行期整份回写改为定点回写。
- `cmd/*/main.go`：六个入口收敛成同一套参数与引导骨架。

**受影响的部署物料**：`build/docker/docker-compose.yml`、`build/docker/entrypoint-master.sh`、`build/scripts/{package,release,install-worker,clean}.sh`、`deploy/{start,Monitor}.sh`、`Config/master.json.example`。

**受影响的文档**：`CLAUDE.md`、`docs/deployment.md`、`build/README.md`、`README.md`、`sdk/docs/worker-package.md`、`openspec/config.yaml` 的「数据与配置」段。

**协议面**：**不涉及**。控制面路由下标、数据面 RAPI、任务类型与内容格式、RPC proto、后门模板树（`internal/httpworker/builder/beacons/http/*`）全部不变；`--set` 只作用于本进程自己的配置，不跨进程、不进后门配置。
