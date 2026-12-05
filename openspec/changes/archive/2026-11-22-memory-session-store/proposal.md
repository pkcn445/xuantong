# Proposal

## Why

master 的内置会话存储用「进程内手写 RESP 服务 + go-redis 客户端」实现（`pkg/redis/embedded.go` 监听 `127.0.0.1:0` 随机端口，`pkg/auth/token.go` 走 go-redis 读写令牌），但整条协议栈只为三个命令服务——`SET`/`GET`/`DEL`。代价却覆盖了协议、端口、依赖、生命周期四个维度：

- 每条新连接先吃一次 `HELLO 2` 未实现错误，靠 go-redis 的 RESP3 降级分支兜住，`CLIENT SETINFO` 靠服务端统一 `+OK` 兜住；go-redis 升级一次握手序列就要跟着改一次
- 每个受保护请求多一次 loopback TCP 往返，master 侧多一个连接池
- 多一个 janitor 清理协程与一套 `Close()` 生命周期、关闭顺序
- 对外开出一个随机回环端口，本机任何进程都能无认证读写会话表
- 背上整个 go-redis 依赖（vendor 内 3MB / 7 个包），只为了调用三个方法

不做的后果：这套「半个 Redis」既没带来外部 Redis 的能力（持久化、集群、多实例共享一个都没实现），却把协议兼容债、监听面与依赖树留在了仓里；后续每次升级 go-redis 都要重新核对握手序列，而收益是零。登录链路本身只需要「一个带 TTL 的 map」，多套一层协议没有对应的功能回报。

## What Changes

- 在 `pkg/auth` 内引入 `SessionStore` 接口与纯内存 TTL 实现，令牌服务改为直接调用接口方法，**令牌格式、签名算法、3 小时固定有效期、单用户单会话、注销即失效的行为语义逐字不变**
- **BREAKING** 删除 `pkg/redis/` 整个包（`embedded.go` / `redis.go` / `embedded_test.go`）：内置会话存储不再监听任何网络端口，不再实现 RESP 协议
- **BREAKING** master 启动路径不再有「启动内置会话存储失败」「就绪检查失败」两个失败分支，也不再打印「内置会话存储监听：<地址>」；master 进程此后不因会话存储而额外监听端口
- 移除 `github.com/redis/go-redis/v9` 与其间接依赖 `github.com/cespare/xxhash/v2`，同步 `go.mod` / `go.sum` / `vendor/`
- 过期条目的回收由独立清理协程改为「写入时按间隔触发清扫」：惰性过期保证正确性，清扫只回收不再被读取的键
- 同步 `auth-session`、`deployment-bootstrap`、`platform-monitoring` 三项能力规格中描述会话存储形态与外部 Redis 依赖的措辞
- 控制面 / 数据面 / RPC / 后门模板协议面不变：不涉及 `sdk/proto/*.proto`、路由下标、任务类型、token 传输位置或 Beacons 源码

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `auth-session`: 会话存储的实现形态从「master 进程内的 RESP 服务（监听回环随机端口）」改为「master 进程内存中的数据结构」；删除「MUST 使用 Redis RESP 协议」「MUST 仅监听回环地址并由系统分配端口」「MUST 支持 PING/SET/GET/DEL 命令面」，改为「MUST NOT 对外提供任何网络监听端口」「MUST NOT 对本机之外的主机提供会话读写」；「会话存储不可达即拒绝启动」的场景标题保留、正文改写为「存储不可用即拒绝启动」
- `deployment-bootstrap`: `--init` 的离线引导描述中移除「不连接 Redis」的表述——系统内已不存在 Redis 这一外部依赖
- `platform-monitoring`: 「监控数据仅存 master 本地」中禁止写入的外部存储清单里，`Redis` 改为「会话存储」

## Impact

- 进程：仅 master。五类 worker 本就不持有会话存储，配置与行为不变；`sdk/` 是独立 Go 模块、自带 vendor，不含会话存储，不受影响。
- 代码：新增 `pkg/auth/session.go` 与 `pkg/auth/session_test.go`；改 `pkg/auth/token.go`（`Sessions` 字段类型、`New` 签名、三处存储调用、删除 `goredis` 与 `context` import）；删 `pkg/redis/`；改 `internal/master/server.go`（装配块、删除 `pkg/redis` 与 `context` import）；改 `internal/master/credential_test.go`、`internal/master/api/user_test.go`、`internal/master/api/perm_test.go`、`internal/master/console_auth_test.go`、`pkg/auth/token_test.go`。
- 依赖：移除 `github.com/redis/go-redis/v9` 与 `github.com/cespare/xxhash/v2`；`vendor/` 为 git 跟踪目录，必须用 `go mod vendor` 重新生成并复核差异（构建侧 `mise.toml`、`build/scripts/backend.sh`、`build/docker/Dockerfile` 全部使用 `-mod=vendor`）。
- 文档：`CLAUDE.md`（技术栈与目录约定）、`README.md`、`docs/deployment.md`（会话存储章节、升级说明、故障排查表）、`build/docker/entrypoint-master.sh` 注释。
- 兼容性：master 数据库、worker 台账、worker 本地配置、gRPC 契约、后门模板、控制台 API 契约均不变；受影响面仅为 master 内部会话存储实现。受影响的既有测试 `internal/master/console_auth_test.go` 此前传 nil 存储导致「带合法令牌能进」的断言实际验的是空令牌路径，本次改为真实存储并收紧断言。
- 安全：会话存储 MUST NOT 监听任何网络端口，MUST NOT 对本机其它进程提供读写接口；会话 MUST NOT 落盘、不进日志。与现状相比少一个本机监听面。
- 协议面：本次不修改 proto、RPC 服务、路由下标、任务类型、token 传输位置或 Beacons 模板。
