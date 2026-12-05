# Tasks

## 1. 内置 RESP 会话服务

- [x] 1.1 `pkg/redis/embedded.go`：实现 `EmbeddedServer`（回环随机端口监听、`PING`/`SET`（`EX`/`PX`、`NX`/`XX`）/`GET`/`DEL`/`SELECT`/`QUIT`/`CLIENT`/`COMMAND`、内存 TTL 表、惰性过期与清理协程、`Close` 关闭监听与活动连接）。验证：`go build ./pkg/redis/...` 通过，`go vet ./pkg/redis/...` 无告警
- [x] 1.2 `pkg/redis/embedded_test.go`：用真实 `go-redis` 客户端覆盖 `PING`、`SET EX`、`SET PX` 到期、`GET` 不存在、同名覆盖、`DEL` 计数与关闭后行为。验证：`go test ./pkg/redis/ -run TestEmbedded -v` 全部通过
- [x] 1.3 `pkg/redis/embedded_test.go`：用裸 TCP 覆盖 RESP 编码（`PING` 的 `+PONG`、`GET` 缺失的 `$-1`、`DEL` 的整数回复、未知命令的 `-ERR`）与重复 `Close`。验证：`go test ./pkg/redis/ -run TestEmbeddedRESP -v` 通过

## 2. master 接入与配置

- [x] 2.1 `pkg/redis/redis.go`：移除未使用的包级 `Client`/`Init` 单例，保留供内置服务使用的客户端构造函数，并更新包注释。验证：`go build ./...` 通过，`grep -rn 'redis.Init\|redis.Client' --include='*.go' . --exclude-dir=vendor` 无业务引用
- [x] 2.2 `internal/master/server.go`：在库迁移后启动内置会话服务，用其回环地址构造客户端并 `PING` 就绪检查，`defer` 关闭服务与客户端；更新“唯一持有 Redis”等注释。验证：`go build ./...` 通过；启动日志出现内置服务回环地址
- [x] 2.3 `pkg/config/config.go`：删除 `MasterConfig.Redis` 字段、缺省值与 `Validate` 必填校验，并同步注释。验证：`go build ./...` 通过；带旧 `"redis"` 字段的 JSON 仍可被 `encoding/json` 忽略并加载
- [x] 2.4 `pkg/config/config_test.go`：删除测试配置中的 `Redis` 字段，新增“旧配置含 `redis` 字段仍能 `Load` 成功”的用例。验证：`go test ./pkg/config/ -v` 通过
- [x] 2.5 `Config/master.json`：删除 `"redis"` 行。验证：`go run ./cmd/master --init --config /tmp/xt-embedded-init/master.json` 生成的配置不含 `redis` 字段
- [x] 2.6 `pkg/auth/token.go`：更新“Redis”相关注释为内置会话存储，不改变令牌逻辑。验证：`go build ./pkg/auth/...` 通过
- [x] 2.7 `pkg/auth/token_test.go`：启动内置服务构造 `TokenService`，覆盖签发后校验、错误令牌、注销后失效、同用户再次登录使旧令牌失效。验证：`go test ./pkg/auth/ -v` 通过
- [x] 2.8 `cmd/master/main.go`、`internal/master/api/handler.go`、`internal/master/server.go` 顶部注释：删除“唯一持有 Redis”表述，改为内置会话存储。验证：`grep -rn 'Redis' cmd/master internal/master pkg/auth pkg/redis --include='*.go'` 只剩说明“不再使用外部 Redis”的表述

## 3. 部署与构建脚本

- [x] 3.1 `build/docker/Dockerfile`：master 阶段删除 `redis-server` 安装层与相关注释，保留前端产物与入口脚本。验证：`docker build --target master -f build/docker/Dockerfile .` 可完成（或至少 `docker buildx build --check` 通过）
- [x] 3.2 `build/docker/entrypoint-master.sh`：删除 Redis 启动、等待与 RDB/AOF 参数，保留静态资源软链与 `exec master`。验证：`sh -n build/docker/entrypoint-master.sh` 通过，脚本内不再出现 `redis`
- [x] 3.3 `deploy/start.sh`：删除 master 存在时的 `service redis-server start/restart` 分支并更新头注释。验证：`bash -n deploy/start.sh` 通过；脚本不再启动 Redis
- [x] 3.4 `build/scripts/common.sh`：master 节点描述改为“内置会话存储与用户库”，不再提 Redis。验证：`./build.sh nodes` 输出的 master 描述不含 Redis

## 4. 文档同步

- [x] 4.1 `README.md`：快速开始与本地开发删除 `redis-server` 安装/启动步骤，说明 master 自包含会话存储。验证：按文档步骤在无 Redis 机器上可直接启动 master
- [x] 4.2 `docs/deployment.md`：删除 Redis 依赖、6379 端口、§6.3 安装章节、`start.sh` 与 systemd 的 Redis 步骤、故障排查与备份中的 Redis 条目，补充“升级后会话失效需重新登录”。验证：`grep -n -i redis docs/deployment.md` 只剩“不再需要 Redis”的说明
- [x] 4.3 `docs/rpc-spec.md`：master 职责与配置说明删除 Redis，改为内置会话存储。验证：`grep -n -i redis docs/rpc-spec.md` 无残留
- [x] 4.4 `CLAUDE.md`：技术栈、master 职责、配置说明、目录约定、部署章节与调试查询中的 Redis 表述同步改为内置会话存储。验证：`grep -n -i redis CLAUDE.md` 只剩“不再使用外部 Redis”的说明
- [x] 4.5 `build/README.md`：删除 master 镜像与裸机部署的 Redis 描述。验证：`grep -n -i redis build/README.md` 无残留
- [x] 4.6 `openspec/config.yaml`：项目上下文中的技术栈与 master 职责删除 Redis，改为内置会话存储。验证：`grep -n -i redis openspec/config.yaml` 无残留

## 5. 集成验证

- [x] 5.1 全量编译与测试：`go build ./...`、`go test ./pkg/... ./internal/master/...` 通过；既有测试不受影响
- [x] 5.2 无 Redis 启动验证：在临时目录用 `--init` 生成配置后启动 master（本机不启动 redis-server），确认启动日志出现内置会话服务地址且 `PING` 成功。验证：进程正常进入控制台监听，无“连接 Redis 失败”
- [x] 5.3 登录闭环：`POST /api/v1/login` 获取令牌 → 携带 `Authorization` 调用受保护接口成功 → `POST /api/v1/user/logout` 后同一令牌返回 401。验证：响应业务码符合预期；master 日志无令牌或会话时间戳
- [x] 5.4 OpenSpec 校验：`openspec validate embedded-redis-service --strict` 与 `openspec validate --all` 通过。验证：命令退出码为 0

## Workflow follow-up

- 人工评审提案与 delta 后再执行 `/opsx:apply embedded-redis-service`。
- 实施完成后按项目规范执行 `/opsx:archive embedded-redis-service`，把 `auth-session` delta 合并回主规格。
