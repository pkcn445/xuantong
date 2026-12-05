# Tasks

## 1. SDK 共享层：配置路径、认领与通用覆盖

- [x] 1.1 在 `sdk/workersdk/` 新增 `configpath.go`：定义 `ConfigFileName = "config.json"`、缺省配置路径、`RegisterConfigFlags`（同时注册 `c` 与 `config` 两个名字指向同一变量）。验证：`sdk/workersdk` 单测断言四种写法解析到同一路径。
- [x] 1.2 在 `sdk/workersdk/configpath.go` 实现旧配置认领：目标路径缺失时按给定旧名列表查找并复制其内容为新配置，旧文件原地保留，写盘权限收紧为 0600，并返回认领来源供日志使用。验证：单测断言复制后新旧文件内容一致、旧文件仍在、目标文件权限为 0600。
- [x] 1.3 在 `sdk/workersdk/configpath.go` 实现 `--set` 通用覆盖：按 JSON 路径写入字段，值先按 JSON 字面量解析、失败当字符串，类型不匹配或路径不存在时报错且不落盘。验证：单测覆盖字符串、数值、布尔、数组、嵌套路径、未知路径报错、数值字段收到非数值报错。
- [x] 1.4 新增 `sdk/workersdk/configpath_test.go` 覆盖上述三项。验证：`cd sdk && go test ./workersdk/...` 全绿。
- [x] 1.5 更新 `sdk/docs/worker-package.md`：第三方 worker 安装包的配置名改为 `config.json`、覆盖参数改为 `--set`、补上 `-c`/`--config` 等价说明。验证：文档中的示例命令与实际参数名一致。
- [x] 1.6 更新 `sdk/CHANGELOG.md` 记录配置约定变更；若 `sdk/spec/` 内有描述配置引导的条目则同步。验证：`cd sdk && make check` 通过（格式化、vet、单测、契约漂移）。

## 2. master 侧：配置入口与引导

- [x] 2.1 改 `pkg/config/config.go`：新增缺省配置路径常量与旧名 `Config/master.json` 的认领逻辑，认领在 `Load` 与 `Bootstrap` 两条路径上都生效。验证：`pkg/config` 单测断言旧配置被认领、`session_key`/`secure_key` 原值保留。
- [x] 2.2 改 `pkg/config/config.go`：`Bootstrap` 的强制重写备份名从 `master.json.bak` 改为 `config.json.bak`，缺省证书目录从 `./Config/console-certs` 改为 `./console-certs`（仅影响新装，存量配置里已写死的值不变）。验证：单测断言备份文件名与新装缺省目录。
- [x] 2.3 改 `cmd/master/main.go`：用 SDK 的 `RegisterConfigFlags` 注册 `-c`/`--config`（缺省 `./config.json`），接入认领与 `--set`；保留 `--init`/`--force`/`--session-key`/`--secure-key`/`--public-host`/`--console-cert-dir`/`--reset-admin-password`/`--debug`。验证：`go run ./cmd/master -h` 显示的参数面与本任务一致。
- [x] 2.4 更新 `pkg/config/config_test.go` 与 `pkg/auth` 相关测试里写死的 `master.json` 路径。验证：`go test ./pkg/config/... ./pkg/auth/...` 全绿。

## 3. 五类 worker 侧：配置入口与认领

- [x] 3.1 改 `internal/httpworker/localcfg/localcfg.go`：配置名常量改为引用 SDK 的 `ConfigFileName`，`LoadOrCreate` 接入旧名 `http_bind_worker.json` 的认领；保留既有 `c2worker.json`、旧库名与旧模板目录的迁移逻辑。验证：localcfg 单测断言认领后 `routes` 与 `keys.access_key` 原值保留。
- [x] 3.2 改 `internal/{pty_worker,fileworker,nc_worker,proxy_worker}/localcfg/localcfg.go`：同上，各自认领同目录下的旧名配置。验证：四个包的 localcfg 单测各自断言认领与路由保留。
- [x] 3.3 改 `internal/httpworker/localcfg/localcfg.go` 的证书目录缺省值：从 `./Config/certs` 改为 `./certs`（仅影响新装）。验证：localcfg 单测断言新装缺省目录。
- [x] 3.4 改 `cmd/http_bind_worker/main.go`：注册 `-c`/`--config`（缺省 `./config.json`）与 `--set`，删除 `--name`/`--listen`/`--public-addr`/`--rpc-listen`/`--rpc-addr`/`--protocol`/`--beacons-dir`，被删参数以非 0 退出并给迁移提示。验证：`go run ./cmd/http_bind_worker -h` 与传 `--public-addr` 的退出码与提示符合预期。
- [x] 3.5 改 `cmd/pty_worker/main.go`：同上，删除 `--name`/`--listen`/`--public-addr`/`--rpc-listen`/`--rpc-addr`。验证：`go run ./cmd/pty_worker -h`。
- [x] 3.6 改 `cmd/fileworker/main.go`：同上，删除 `--name`/`--listen-api`/`--listen-beacon`/`--public-addr-api`/`--public-addr-beacon`/`--rpc-listen`/`--rpc-addr`/`--storage-root`。验证：`go run ./cmd/fileworker -h`。
- [x] 3.7 改 `cmd/nc_worker/main.go`：同上，删除 `--name`/`--listen`/`--public-addr`/`--shell-bind`/`--shell-ports`/`--rpc-listen`/`--rpc-addr`。验证：`go run ./cmd/nc_worker -h`。
- [x] 3.8 改 `cmd/proxy_worker/main.go`：同上，删除 `--name`/`--listen`/`--public-addr`/`--forward-bind`/`--forward-public-host`/`--port-min`/`--port-max`/`--rpc-listen`/`--rpc-addr`。验证：`go run ./cmd/proxy_worker -h`。
- [x] 3.9 确认五个 worker 的 `--init` 仍打印接入密钥、`key.txt` 路径、节点名、gRPC 地址与路由前缀，且引导不落审计日志。验证：`go run ./cmd/pty_worker --init` 的输出包含上述信息且退出码为 0。

## 4. 监听器节点：运行期定点回写

- [x] 4.1 改 `internal/httpworker/server.go` 的 `Persist` 回调：改为重新读配置文件、只改对外地址字段、写回，磁盘上其余字段保持不变。验证：单测断言写回后配置文件的其它字段（含 profile 段）逐字未变。
- [x] 4.2 改 `internal/httpworker/server.go` 的 `recordProfileSnapshot`：改为重新读配置文件、只写塑形快照字段、写回。验证：单测断言快照写入且运维手改的 profile 段未被覆盖。
- [x] 4.3 更新 `internal/httpworker` 里引用旧配置名的测试。验证：`go test ./internal/httpworker/...` 全绿。

## 5. 部署物料：容器编排、安装脚本与发版包

- [x] 5.1 改 `build/docker/docker-compose.yml`：8 处单项覆盖参数改为 `--set` 注入，注释同步更新为 `config.json` 口径。验证：`docker compose -f build/docker/docker-compose.yml config` 渲染成功且每个 worker 的 command 只含 `--set`。
- [x] 5.2 改 `build/docker/entrypoint-master.sh`：配置路径从 `/data/master.json` 改为 `/data/config.json`，引导与启动两处同步。验证：脚本内两处路径一致且无残留旧名。
- [x] 5.3 改 `build/scripts/install-worker.sh`：配置名固定为 `config.json`（不再按二进制名推导），`--name`/`--rpc-listen`/`--rpc-addr`/`--listen-api`/`--listen-beacon` 改用 `--set`，结果文件里的 `config_path` 随之更新。验证：脚本里不再出现 `basename "$BINARY").json` 与已删参数。
- [x] 5.4 改 `build/scripts/package.sh`：发版包改为每节点一个子目录（`master/`、`http_bind_worker/` 等），占位模板改名 `Config/config.json.example`，打包时的密钥泄漏自检同步覆盖新文件名。验证：`./build.sh package master http -o /tmp/xt.tar.gz` 后解开检查目录结构与文件名单。
- [x] 5.5 改 `deploy/start.sh` 与 `deploy/Monitor.sh`：按节点子目录启动与看护，工作目录设为节点目录，命令统一为 `-c config.json`。验证：脚本内每个节点的启动命令都带 `-c config.json` 且先 cd 进对应目录。
- [x] 5.6 核对 `build/docker/Dockerfile` 与 `build/scripts/{release,clean}.sh` 中对配置路径与目录的假设并同步。验证：`grep -rn "master.json\|http_bind_worker.json" build/ deploy/` 无残留（注释与历史说明除外）。

## 6. 文档与项目上下文

- [x] 6.1 重写 `CLAUDE.md` 的「配置」章节：六份配置统一为 `config.json`、每进程一目录的布局、`-c`/`--set` 的参数面、启动示例、迁移与回滚说明。验证：文中给出的启动命令与实际参数名一致。
- [x] 6.2 重写 `docs/deployment.md` 的 §4、§5、§6、§7、§8：compose 与裸机部署流程按新布局与 `--set` 写，§8 的配置参考与命令行覆盖表按新参数面重写。验证：文档里的每条命令都能照抄执行。
- [x] 6.3 更新 `build/README.md` 与 `README.md` 的配置与启动说明。验证：文中命令与实际一致。
- [x] 6.4 更新 `openspec/config.yaml` 的「数据与配置」段：配置拆六份的描述改为统一 `config.json` 与每进程一目录。验证：改动只涉及事实描述，未塞入临时内容。
- [x] 6.5 更新 `internal/proxyworker/localcfg` 里提到 `--port-min/--port-max` 的注释。验证：`grep -rn -- "--port-min\|--public-addr" internal/ pkg/` 无过期引用。

## 7. 集成验证

- [x] 7.1 在临时目录按新布局起两个进程：`master` 与 `http_bind_worker` 各一目录，`-c config.json --init` 后断言各自生成 `config.json`、worker 额外生成 `key.txt`、master 打印控制台地址与引导文件路径。验证：端到端脚本输出与预期一致。
- [x] 7.2 迁移回归：在存有旧名配置（含 `routes`）与 `key.txt` 的目录里启动新二进制，断言认领生效（`routes` 与接入密钥不变、旧文件仍在、`config.json` 内容正确）。验证：回归脚本比对认领前后的路由与密钥。
- [x] 7.3 `--set` 端到端：`--set public_addr=1.2.3.4:27001 --set port_min=30000 --set shell_ports=4444,5555` 断言写回 `config.json` 且类型正确；`--set port_min=abc` 断言非 0 退出且文件未被改写。验证：脚本比对配置内容与退出码。
- [x] 7.4 跑全量后端测试与 SDK 门禁：`go test ./...`、`cd sdk && make check`、`./build.sh backend master http -j 2`。验证：三者全部通过。

## Workflow follow-up

- 实施完成后跑 `openspec validate --all` 确认 delta 合法。
- 人工评审通过后执行 `openspec archive unified-node-config -y`，把三份 delta 合并回 `openspec/specs/`。
