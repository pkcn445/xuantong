# Design

## Context

现状（见 `proposal.md` 的 Why）：master 的 `pkg/auth.TokenService` 只使用 Redis 的 `PING`、`SET`（`EX`）、`GET`、`DEL` 四个命令，键是用户名，值是会话时间戳，TTL 固定 3 小时。master 在 `internal/master/server.go` 里 `redis.Init(cfg.Master.Redis)` 后 `PING`，失败即退出；部署侧由 Docker 入口、`deploy/start.sh` 与 systemd 单元各自拉起和维护 `redis-server`。

约束：令牌格式、签名算法、TTL、单用户单会话与 worker 的远程校验路径都不能变；五类 worker 不持有会话存储；本次不触碰任何后门协议面。

## Goals / Non-Goals

**Goals:**

- master 自包含会话存储，启动时拉起、退出时关闭，不再要求外部 Redis。
- 保持 `TokenService` 的现有调用方式与 Redis 语义（TTL、覆盖、删除）。
- 会话服务只在本机回环可达，不持久化，端口不与本机既有 Redis 冲突。
- 删除部署脚本、镜像与文档中的 Redis 中间件依赖。

**Non-Goals:**

- 不实现 Redis 的持久化（RDB/AOF）、复制、哨兵/集群、发布订阅、Lua、事务、ACL、多逻辑库。
- 不保留“外部 Redis 可选”开关；本变更后 master 不再支持连接外部 Redis。
- 不改变登录令牌结构、签名算法、有效期、鉴权中间件或 worker 的 `ValidateToken` 扩展点。
- 不修改 `pkg/proto/*.proto`、`docs/rpc-spec.md` 的协议章节、路由下标、任务类型、token 传递位置或 Beacons 模板。
- 不把会话存储抽象成可插拔驱动；当前只有内置实现。

## Decisions

### 1. 内置 RESP 服务，而不是直接替换成内存 Map

在 `pkg/redis` 内新增 `EmbeddedServer`：监听 `tcp` 回环随机端口，按 RESP 协议提供最小命令集。master 仍用 `github.com/go-redis/redis` 客户端连本进程内的服务，`auth.TokenService` 一行不改。

理由：改动面最小，`SET EX`、`GET`、`DEL`、过期与覆盖语义由真实协议路径验证；后续若有人用 `redis-cli` 调试也能连。替代方案是给 `TokenService` 定义 `SessionStore` 接口并实现内存 TTL Map——代码更少，但会改动鉴权包 API，且无法复用现有 Redis 客户端语义与测试。

### 2. 回环地址 + 系统分配端口，不提供配置项

`StartEmbedded` 固定 `net.Listen("tcp", "127.0.0.1:0")`，把实际地址交给客户端。理由：固定 6379 会与本机既有 Redis 撞端口；暴露到非回环地址会扩大攻击面；端口随机后无需新增配置，也避免运维误以为它是需要对外开放的中间件。代价是端口不可预测，仅日志打印地址供排障。

### 3. 服务生命周期挂在 master.Run

启动顺序：打开并迁移 master 库 → 启动内置会话服务 → 用 `PING` 做就绪检查 → 构造 `TokenService` → 启动控制台与 gRPC。任一步失败即返回错误，保持“会话存储不可用则 master 不启动”的既有语义。`defer Close()` 关闭监听、活动连接与过期清理协程；进程退出后内存数据自然消失。

### 4. 最小命令集与内存数据模型

命令面：`PING`、`SET key value [EX seconds|PX milliseconds] [NX|XX]`、`GET`、`DEL key...`、`SELECT 0`、`QUIT`，以及容忍性命令 `CLIENT`/`COMMAND`。未知命令返回 `-ERR unknown command`。数据模型为 `map[string]entry{value, expiresAt}`，互斥锁保护；`GET` 惰性删除过期键，另起低频清理协程回收无人读取的过期键；同名 `SET` 覆盖旧值并重置 TTL；无过期参数的 `SET` 清除旧 TTL。

理由：登录链路只需要这些语义；不实现 AUTH 是因为服务只绑回环、只存会话时间戳而非令牌本身，登录令牌的机密性由 AES 令牌与 3 小时 TTL 保证。用惰性 + 定时清理避免依赖定时器精度，也避免过期键无限累积。

### 5. 配置字段直接删除，旧配置按未知字段忽略

`MasterConfig.Redis` 从结构体与 `Config/master.json` 中删除，`Validate` 不再要求该字段。Go 的 `encoding/json` 默认忽略未知字段，因此旧版 `master.json` 仍可直接加载，无需迁移脚本；升级时既有的 Redis 会话不会迁移，操作员重新登录一次。替代方案是保留只读兼容字段并打印告警——会让人误以为还能切回外部 Redis，且增加无意义状态。

### 6. 部署侧彻底移除 Redis

Docker master 阶段删除 `redis-server` 安装层，入口脚本只保留静态资源软链与 `exec master`；裸机 `start.sh` 删除 `service redis-server` 分支；systemd 文档删除 `After/Requires=redis-server.service`；文档中的端口表、依赖表、故障排查与备份说明同步删除 Redis 条目。worker 镜像与脚本不变。

## Risks / Trade-offs

- [手写 RESP 解析有协议缺陷] → 命令集保持最小；用真实 `go-redis` 客户端覆盖 `PING/SET EX/GET/DEL/覆盖/过期`，再用裸 TCP 覆盖 RESP 编码、错误响应与未知命令。
- [会话只存内存，master 重启即丢失] → 与当前 Redis 不持久化的部署行为一致；文档明确“重启后重新登录”，不提供持久化。
- [回环端口对本机其它进程可见且无认证] → 只存用户名到会话时间戳的映射，不存令牌、口令或密文；端口随机且随进程生命周期消失；不写入日志。
- [清理协程或连接泄漏] → `Close` 关闭监听与全部活动连接并等待处理协程退出；测试中覆盖重复 `Close`。
- [端口随机导致排障困难] → master 启动日志打印实际回环地址；不需要用户配置。
- [旧配置仍带 `redis` 字段会造成误解] → 文档在升级说明中写明该字段已废弃且被忽略；`--force` 重写配置后字段自然消失。

## Migration Plan

1. 升级 master 二进制与 `Config/master.json`（删除 `redis` 字段）；worker 无需变更。
2. 直接启动新版 master；可停止并卸载 `redis-server`。旧配置即使保留 `redis` 字段也能启动。
3. 升级后第一次登录会签发新令牌，旧 Redis 中的会话不再被读取；操作员重新登录即可。
4. 回滚：换回旧 master 二进制并确保配置中 `master.redis` 指向可用的 Redis；回滚窗口内新登录的会话会随旧进程重启失效。

## Open Questions

无。
