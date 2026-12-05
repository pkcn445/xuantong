# Proposal

## Why

仓库当前把 master 的登录令牌密钥、台账密文密钥与部署级 gRPC 令牌以固定常量提交进版本库（`Config/master.json`、`pkg/workersdk/config.go` 的 `DefaultRPCToken` / `DefaultBeaconKey`），`build/docker/docker-compose.yml` 又把六个进程的 gRPC 管理端口全部发布到宿主机 `0.0.0.0`。任何拿到仓库副本、或扫到这些端口的人都知道 worker 的令牌校验值，可以绕过 master 直接调用 worker 的全部 gRPC 接口——下发命令、读取任务结果、浏览文件库、铸发一次性直传凭证、预占 NC 主机、创建端口转发。这套平台的控制平面与它的后门数据面暴露在同一张网络上，横向移动只需要一个已知的固定字符串。

同一处还有第二个缺口：gRPC 令牌校验在"允许集合为空"时是**放行**而不是拒绝（`pkg/rpc/auth.go` 的 `checkToken`）。某个进程一旦因配置缺字段而没有令牌，鉴权会静默失效，该进程的全部管理面就此对内网敞开——一个本该"打不开"的端口变成"随便调"。本平台的典型使用场景是红队 / 渗透测试，部署方往往把平台放在受控内网，而受控内网恰恰是最容易"内网即信任"的环境。

## What Changes

- **master 容器首启自动生成私有密钥（BREAKING：容器部署的配置来源变更）**
  - `build/docker/entrypoint-master.sh` 改以 `/data/master.json` 为配置：文件不存在时先执行 `xuantong-master --init --config /data/master.json` 生成随机的 `session_key` 与 `secure_key`，随后正常启动仍指向同一文件；文件已存在时 `--init` 为幂等空操作，密钥不随重启轮换。
  - `build/docker/docker-compose.yml` 移除 master 对仓库 `Config/master.json` 的只读挂载，生成的配置改由 `master-data` 卷承载。
  - 升级影响：既有部署的数据卷里没有 `/data/master.json`，升级后首启会生成新的 `secure_key`，台账中已加密的 worker 接入密钥无法解密，操作员需重新添加节点（worker 侧的 `key.txt` 不变，重新添加即可）。

- **部署级 rpc_token 收敛为单一旋钮（新增 `XT_RPC_TOKEN`）**
  - compose 向六个服务统一注入 `--rpc-token ${XT_RPC_TOKEN:-<内置缺省>}`，master 首启 `--init` 用同一个值写入 `keys.rpc_token`，保证六进程共享令牌始终一致。
  - 默认值保持内置缺省不变 → 单机"开箱即用"不受影响；生产部署只改一个环境变量。

- **gRPC 管理端口默认只绑回环**
  - compose 把 7900 / 7910 / 7920 / 7930 / 7940 / 7950 六个管理端口的映射改为 `127.0.0.1:PORT:PORT`；后门数据面（27001–27006）、nc 反弹端口（4444）与代理转发端口区间保持对外发布不变。
  - compose 注释写明跨机部署（含"操作员客户端直连 worker 服务"这一既有用法）如何放开对应端口。

- **仓库 `Config/master.json` 一次性轮换密钥**
  - `session_key` / `secure_key` / `rpc_token` 换成一次性随机值并提交，供裸机发版包（`./build.sh release master`）与本地 `mise run backend-master` 使用。这是**一次性**动作：值仍进版本库，但不再是公开可知的出厂缺省。

- **gRPC 令牌校验 fail-closed（BREAKING：服务端鉴权语义变更）**
  - `pkg/rpc/auth.go` 的 `checkToken`：允许集合为空时返回 `Unauthenticated` 拒绝全部调用，不再放行。
  - 现有 `openspec/specs/rpc-contract/spec.md` 的 requirement「worker 服务端接受双令牌且任一匹配即放行」写着"两个令牌都为空时 MUST 不做校验"，本次推翻该句并改为 fail-closed。

- **文档同步**
  - `docs/rpc-spec.md` §2 传输与鉴权：补 fail-closed 语义与容器部署暴露面说明。
  - `CLAUDE.md` 部署章节：容器首启引导、端口绑定与 `XT_RPC_TOKEN`。

## Capabilities

### New Capabilities

- `deployment-surface`: 容器编排层面的暴露面、部署级密钥分发与每部署配置持久化——规定哪些端口默认对外发布、master 配置在容器里的来源与生命周期、部署级共享令牌如何在六进程间保持一致。

### Modified Capabilities

- `rpc-contract`: 「worker 服务端接受双令牌且任一匹配即放行」中"两个令牌都为空时不做校验"的约定改为 fail-closed——允许集合为空时服务端 MUST 拒绝全部调用，而不是放行。

## Impact

- **进程**：master（容器内配置来源从仓库只读挂载改为卷内生成）、五类 worker（compose 注入 `--rpc-token`，默认值不变）。
- **文件**：`build/docker/entrypoint-master.sh`、`build/docker/docker-compose.yml`、`Config/master.json`、`pkg/rpc/auth.go`、`pkg/rpc/auth_test.go`、`docs/rpc-spec.md`、`CLAUDE.md`。
- **协议面**：**不涉及**控制面 / 数据面路由下标、任务类型、token 传输位置与桶权限的任何改动；**Beacons 后门模板树无需同步改动**（本次不触碰后门侧协议格式）。`pkg/proto/*.proto` 无字段变更。
- **RPC 面**：服务端鉴权策略由"空集合放行"改为"空集合拒绝"，属于内部管理面的策略收紧；调用方契约（metadata `authorization: Bearer <token>`）不变。
- **运维影响**：
  - 从旧版本升级的容器部署，master 会生成新 `secure_key`，需重新添加全部 worker 节点；
  - 依赖"操作员客户端从另一台机器直连 worker gRPC"的部署，需按 compose 注释放开对应端口；
  - 裸机发版包与本地开发使用的 `Config/master.json` 密钥已轮换，旧的登录态失效。
