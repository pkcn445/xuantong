# Proposal

## Why

master 目前是唯一依赖外部 Redis 的进程，而 Redis 里只存登录令牌（用户名 → 会话时间戳，TTL 3 小时）。这让每次部署都多出一个中间件：Docker 镜像要安装 `redis-server`，容器入口要先拉起它，裸机包要 `apt-get install` 并用 systemd 单独看护，`start.sh` 也要先执行 `service redis-server start`。Redis 不可达时 master 直接拒绝启动，登录链路因此受一个与业务无关的外部进程牵制，离线或受限环境部署成本更高。

不做的后果：部署包仍无法自包含，多一个端口、多一份运维手册、多一处故障点；本机开发也必须先准备 Redis 替身才能联调 master。

## What Changes

- master 启动时在同一进程内拉起一个最小 RESP 会话服务，仅监听回环地址的随机端口；服务生命周期与 master 一致，退出时一并关闭。
- 登录令牌的存取改走内置服务，令牌格式、签名算法、3 小时固定 TTL、单用户单会话与注销即失效的语义保持不变。
- **BREAKING** 移除 `master.redis` 配置项与对外部 Redis 的连接。旧版 `Config/master.json` 中的 `redis` 字段在升级后按未知字段忽略，master 不再尝试连接它；升级会使既有登录会话失效，重新登录即可。
- 内置服务只覆盖登录链路所需的 RESP 命令（`PING`、`SET`（含 `EX`/`PX`）、`GET`、`DEL`，以及 `SELECT`/`QUIT` 等连接管理命令），不实现持久化、复制、发布订阅、ACL、多逻辑库或集群能力，不把会话写入磁盘、数据库或日志。
- 删除 Docker master 镜像的 `redis-server` 安装、容器入口的 Redis 拉起、裸机 `start.sh` 的 `service redis-server` 步骤，并同步更新部署与故障排查文档。
- 控制面 / 数据面 / RPC / 后门模板协议面不变：不涉及 `pkg/proto/*.proto`、路由下标、任务类型、token 传递位置或 Beacons 源码。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `auth-session`: 会话存储由“外部 Redis”改为“master 内置、仅回环的会话服务”；启动失败语义从“Redis 不可达”改为“内置服务无法监听”；新增内置服务的生命周期、RESP 命令面、回环绑定与不持久化约束。

## Impact

- 进程：仅 master。五类 worker 本来就不持有会话存储，配置与行为不变。
- 代码：新增 `pkg/redis/embedded.go` 及测试；修改 `internal/master/server.go`、`pkg/config/config.go`、`pkg/config/config_test.go`、`cmd/master/main.go` 注释与 `Config/master.json`。
- 部署与文档：`build/docker/Dockerfile`、`build/docker/entrypoint-master.sh`、`deploy/start.sh`、`build/scripts/common.sh`、`build/README.md`、`README.md`、`docs/deployment.md`、`docs/rpc-spec.md`、`CLAUDE.md`、`openspec/config.yaml` 的项目上下文。
- 依赖：运行时不再需要 `redis-server`；保留 `github.com/go-redis/redis` 作为内置 RESP 服务的客户端，避免改动令牌服务的调用方式。
- 兼容性：master 数据库、worker 台账、worker 本地配置、gRPC 契约、后门模板均不变；受影响面仅为 master 配置字段与登录会话。
- 安全：内置服务 MUST NOT 监听非回环地址；会话 MUST NOT 落盘；日志 MUST NOT 输出令牌内容或会话时间戳。
- 协议面：本次不修改 proto、RPC 服务、路由下标、任务类型、token 传输位置或 Beacons 模板；`docs/rpc-spec.md` 只同步 master 配置说明中删除 `redis` 字段。
