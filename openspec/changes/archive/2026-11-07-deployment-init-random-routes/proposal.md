# Proposal

## Why

当前部署必须先手工准备 `Config/master.json`，四类 worker 则只能靠“先启动一次”生成配置：需要预先拿到配置、密钥与监听地址时，操作员没有不启动服务的生成入口，只能启动进程后再停掉或直接手写 JSON，容易漏改 `rpc_token`、`keys.key` 等跨进程共享项。与此同时，首启生成的 worker 路由前缀固定为 `http`、`pty`、`nc`、`c2`，这组语义词让节点端点可以被轻易指纹识别和批量封禁，违背了“路由与业务语义无关、仅用于隐藏后门接口”的设计意图。不做此变更，部署仍依赖手工编辑与试启动，且新生成节点的路由仍带明显业务特征。

## What Changes

- **五个进程入口新增 `--init`**：`master`、`http_bind_worker`、`pty_worker`、`fileworker`、`nc_worker` 均支持只生成/补齐本地 JSON 配置与 `key.txt`（worker）后退出，不建立监听、不连接 Redis、不打开数据库、不生成证书；同时打印配置文件路径、接入密钥、路由前缀与关键监听地址，供部署时直接录入 master 节点台账。
- **共享密钥命令行覆盖**：master 增加 `--session-key`、`--secure-key`、`--rpc-token`；四类 worker 增加 `--rpc-token`；http/pty/file 增加 `--beacon-key`。这样五份配置可以在不手改 JSON 的前提下用同一组部署级密钥生成。master `--init` 在配置已存在时默认不覆盖，显式 `--force` 才先备份再重写。
- **路由前缀随机化（仅新生成配置）**：四类 worker 首启生成配置时，`route` 前缀不再写死为 `http` / `pty` / `nc` / `c2`，改为随机字符串；`routes` / `route_path` 仍按原条数与 `/<前缀>/<uuid>` 形状生成。已有配置中的 `route`、`routes`、`route_path` 原样保留，不自动迁移、不重生成，避免存量后门与已下发终端地址失联。
- **后门模板同步**：四棵模板树的 `config/conf.go` 中 `ROUTE` 默认字面量由 `"c2"` 改为空串占位；该变量在编译时始终由 `internal/httpworker/builder` 重写，API/RAPI 数组、下标布局与后门源码行为不变。
- **文档**：更新 `docs/deployment.md`（新增 `--init` 用法与随机前缀说明）、`docs/rpc-spec.md`（路由示例与随机前缀约定）、`README.md` 与 `CLAUDE.md` 的配置/部署描述。

## Capabilities

### New Capabilities

- `deployment-bootstrap`: 五个进程的离线配置引导行为——`--init` 只生成/补齐配置与接入密钥后退出、共享密钥命令行覆盖、已存在配置的保留与 `--force` 备份、输出内容边界，以及“引导不启动任何网络服务或持久化业务库”的约束。

### Modified Capabilities

- `beacon-protocol`: 「每条路由的形状为前缀加随机标识」增加前缀随机性要求：首次生成时前缀 MUST 为不可预测的随机串，MUST NOT 使用 `http`/`pty`/`nc`/`c2` 等固定语义词；已有配置的路由 MUST 原样复用。

## Impact

- **进程入口**：`cmd/master/main.go`、`cmd/http_bind_worker/main.go`、`cmd/pty_worker/main.go`、`cmd/fileworker/main.go`、`cmd/nc_worker/main.go`（新增 `--init` 与共享密钥覆盖参数）。
- **master 配置**：`pkg/config/config.go`（新增缺省值、随机密钥生成与“不存在才创建 / `--force` 先备份”的引导逻辑）。
- **worker 配置**：`internal/httpworker/localcfg/localcfg.go`、`internal/ptyworker/localcfg/localcfg.go`、`internal/fileworker/localcfg/localcfg.go`、`internal/ncworker/localcfg/localcfg.go`（随机前缀默认值、引导时的密钥覆盖与保存）。
- **路由工具**：`pkg/routes/routes.go`（新增随机前缀生成函数；`Generate` 的形状与条数不变）。
- **共享 SDK**：`pkg/workersdk`（仅在需要时补充密钥打印/校验辅助，不改变接入密钥与 `rpc_token` 语义）。
- **协议面**：控制面 API[6]、数据面 RAPI[7] 的下标、条数、任务类型、token 传输位置与桶权限均不变；变化仅是新建配置中路由前缀的取值。无 proto 改动。
- **后门模板与 Beacons 源码**：`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Linux,ShellCode/Windows}/config/conf.go` 的 `ROUTE` 默认字面量改为空串占位；四棵树保持同步，API/RAPI 数组与后门逻辑不改。
- **文档**：`docs/deployment.md`、`docs/rpc-spec.md`、`README.md`、`CLAUDE.md`。
- **测试**：四个 `localcfg` 包的单测需从“断言固定前缀”改为“断言随机前缀形状与重启复用”；新增 `--init` 不启动服务、已存在配置不被覆盖的入口级测试（可复用 `flag` 解析与临时目录）。
- **兼容性**：已存在的 JSON 配置、已编译后门、已下发终端地址全部不受影响；只有新生成的配置使用随机前缀。需要主动更换存量前缀时，仍按既有做法清空 `route` + `routes` 后重启（会使存量后门失联，属于既有已知代价）。
