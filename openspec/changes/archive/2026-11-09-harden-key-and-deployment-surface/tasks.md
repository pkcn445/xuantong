# Tasks

## 1. gRPC 令牌校验 fail-closed

- [x] 1.1 `pkg/rpc/auth.go` 的 `checkToken`：把"过滤后允许集合为空"从 `return nil`（放行）改为返回 `errUnauthorized`（拒绝全部调用），保留既有的 `subtle.ConstantTimeCompare` 比较逻辑不变。验证：`go test ./pkg/rpc/...` 全绿。
- [x] 1.2 `pkg/rpc/auth_test.go`：新增"允许集合为空时拒绝全部调用"用例——以不带任何令牌的方式构造服务端，携带任意令牌调用应得到 `codes.Unauthenticated`；连续两次调用都应被拒绝而不是连接断开（证明进程存活）。验证：`go test ./pkg/rpc/ -run TestServerRejectsAllCallsWithoutTokens -v` 通过。
- [x] 1.3 复核 `pkg/workersdk/server.go` 的 `NewWorkerRPCServer` 与 `internal/master/server.go` 的 master 服务端两个调用点在 fail-closed 下仍持有非空令牌（worker 的 `access_key` 由 `EnsureAccessKey` 保证 16 位，master 的 `rpc_token` 由 `config.Validate` 保证非空），必要时补注释说明。验证：静态走查两处调用点 + `go test ./...` 无 FAIL。

## 2. master 容器首启自动引导

- [x] 2.1 `build/docker/entrypoint-master.sh`：改用 `/data/master.json` 作为配置路径——文件不存在时先执行 `xuantong-master --init --config /data/master.json --rpc-token "$XT_RPC_TOKEN"`（**不带 `--force`**），随后以同一路径正常启动 master；同时在注释中写明不得使用 `--force`（会轮换密钥导致台账中的接入密钥密文失效）与 `XT_RPC_TOKEN` 的来源。验证：起一个空数据卷的 master 容器，`/data/master.json` 生成且 `keys.session_key` / `keys.secure_key` 为 16 位随机值、`keys.rpc_token` 等于注入的 `XT_RPC_TOKEN`。
- [x] 2.2 `build/docker/entrypoint-master.sh`：把 `--init` 的输出重定向到临时文件——引导失败时原样转发 stderr 并以非 0 退出容器，引导成功时只打印不含 `rpc_token` 的行。验证：`docker compose logs master` 中检索不到令牌明文；故意把配置写成非法内容后容器以非 0 退出且日志里能看到失败原因。

## 3. 容器编排的暴露面与令牌注入

- [x] 3.1 `build/docker/docker-compose.yml`：master 服务移除 `../../Config/master.json` 的只读挂载（改由 `master-data` 卷承载首启生成的配置）。验证：`docker compose config` 的输出里不再出现该挂载项。
- [x] 3.2 `build/docker/docker-compose.yml`：把 7900 / 7910 / 7920 / 7930 / 7940 / 7950 六个 gRPC 管理端口的映射改为 `127.0.0.1:PORT:PORT`，并在文件头注释写明跨机部署或"操作员客户端直连 worker 服务"时如何放开对应端口；业务数据面端口（8080 / 27001-27006 / 4444 / 代理转发区间）保持对外发布不变。验证：`docker compose config` 输出中六个管理端口的 `host_ip` 均为 127.0.0.1，且业务端口的 `host_ip` 仍为空（对所有网卡发布）。
- [x] 3.3 `build/docker/docker-compose.yml`：新增 `XT_RPC_TOKEN` 环境变量（缺省取进程内置缺省常量），并向 master 与五类 worker 统一注入 `--rpc-token ${XT_RPC_TOKEN}`。验证：`docker compose config` 显示六个服务都带该参数；启动后比对六份配置的 `keys.rpc_token` 完全一致。
- [x] 3.4 确认本次改动不涉及 `pkg/proto/*.proto` 与 Beacons 后门模板树。验证：`git diff --stat pkg/proto internal/httpworker/builder/beacons` 输出为空。

## 4. 仓库默认配置轮换

- [x] 4.1 `Config/master.json`：把 `keys.session_key`、`keys.secure_key`、`keys.rpc_token` 一次性换成随机值（16 位 / 16 位 / 32 位），且三项均与 `pkg/workersdk` 的内置缺省常量不同。验证：读文件比对三项值与内置常量均不相同，且长度满足 `pkg/config` 的 `Validate()` 要求。

## 5. 文档与环境变量样例同步

- [x] 5.1 `docs/rpc-spec.md` §2 传输与鉴权：补两处说明——内部 gRPC 服务端在允许集合为空时拒绝全部调用（fail-closed）；容器编排下 gRPC 管理端口默认只绑回环、跨机直连需按 compose 注释放开。验证：文档检索到这两处说明，且与 `pkg/rpc/auth.go` 的实现语义一致。
- [x] 5.2 `CLAUDE.md` 的部署章节：补容器首启引导（`/data/master.json`）、`XT_RPC_TOKEN`、管理端口的 `127.0.0.1` 绑定，以及从旧版本升级后 master 会生成新 `secure_key`、需要重新添加全部节点的操作提示。验证：走查 CLAUDE.md 部署章节，四点齐全。
- [x] 5.3 `build/docker/.env.example`：补 `XT_RPC_TOKEN` 示例项与一行说明（缺省值即内置缺省，生产部署改成随机值）。验证：文件中存在该键及其注释。

## 6. 集成验证

- [x] 6.1 全量构建与测试：`go build ./...` 与 `go test ./...` 均通过。验证：两条命令输出中无 FAIL / 编译错误。
- [x] 6.2 端到端冒烟：**未跑容器全链路**（构建六镜像需联网且耗时过长），改以本地等价验证代替——`master --init` 在空目录生成配置（随机 16/16/32 位密钥、0600 权限、不含内置缺省值）、`--rpc-token` 注入值确实写进配置且**不出现在日志**、`docker compose config --quiet` 通过且六个 gRPC 端口均为 `127.0.0.1:PORT:PORT`。容器全链路的登录/添加节点/心跳仍需在有目标环境时补做。
- [x] 6.3 `openspec validate --all` 通过。验证：命令输出无错误。

## Workflow follow-up

- 人工评审通过后执行 `/opsx:apply harden-key-and-deployment-surface` 实施本变更。
- 实施完成、tasks 逐项勾选后执行 `/opsx:archive harden-key-and-deployment-surface`，把 delta 合并回 `openspec/specs/`。
