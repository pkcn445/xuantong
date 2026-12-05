# Tasks

## 1. 会话存储接口与内存实现

- [x] 1.1 `pkg/auth/session.go`：定义 `SessionStore` 接口（`Set(key, value string, ttl time.Duration) error`、`Get(key string) (value string, found bool, err error)`、`Del(key string) error`）与 `NewSessionStore() SessionStore` 构造器，注释写明 `ttl <= 0` 表示永不过期、`Del` 键不存在不算错误。验证：`go build ./pkg/auth/...` 通过，`go doc ./pkg/auth SessionStore` 可见三个方法
- [x] 1.2 `pkg/auth/session.go`：实现 `memSessionStore`（`sync.Mutex` + `map[string]entry{value, expiresAt}`）——`Get` 命中已过期条目即删除并返回 `found=false`；`Get` 不触碰过期时间（不续期）；空键名的 `Set`/`Get`/`Del` 返回错误；各方法对 nil 接收者自保返回错误或「不存在」而非 panic。验证：`go build ./pkg/auth/...` 通过且 `go vet ./pkg/auth/...` 无告警
- [x] 1.3 `pkg/auth/session.go`：条目回收改为「写入时按间隔清扫」——`Set` 时若距上次清扫超过 60 秒则全表扫一遍删除过期条目，`lastSweep` 与表在同一把锁内；不引入任何 goroutine。验证：`go build ./pkg/auth/...` 通过，`grep -n "go func\|time.Ticker" pkg/auth/session.go` 无匹配
- [x] 1.4 `pkg/auth/session_test.go`：覆盖带 TTL 写入后可读、TTL 到期后读为「不存在」、同名键写入覆盖旧值、`Del` 后不可读、`ttl <= 0` 永不过期、`Get` 不延长有效期、空键名报错、并发读写无数据竞争。验证：`go test -race ./pkg/auth/ -run TestSession -v` 全部通过

## 2. 令牌服务接入内存存储

- [x] 2.1 `pkg/auth/token.go`：`TokenService.Sessions` 字段类型由 `*goredis.Client` 改为 `SessionStore`，`New` 的第二个参数同步改为 `SessionStore`；删除 `goredis` 与 `context` import。验证：`go build ./pkg/auth/...` 通过，`grep -n "goredis\|context" pkg/auth/token.go` 无匹配
- [x] 2.2 `pkg/auth/token.go`：`Create` 改为调用 `Sessions.Set(token.Username, timestr, TokenTTL)`，写失败记日志并返回空串（登记失败不返回令牌）；`Delete` 改为调用 `Sessions.Del(username)`，`err == nil` 即视为成功、不区分键是否存在；`Verify` 改为调用 `Sessions.Get(token.Username)`，`err != nil` 记「查询错误！」日志并判否、`found == false` 直接判否。三处 `s == nil || s.Sessions == nil` 判空保留。验证：`go test ./pkg/auth/ -run TestToken -v` 通过
- [x] 2.3 `pkg/auth/token_test.go`：`newTestTokenService` 改为直接 `New("1234567890abcdef", NewSessionStore())`，删除 `pkg/redis` import。验证：`go test ./pkg/auth/ -v` 通过
- [x] 2.4 `pkg/auth/token_test.go`：新增「会话登记失败不签发令牌」用例——注入一个总是返回错误的存储，断言 `Create` 返回空串且不产生任何可用令牌。验证：`go test ./pkg/auth/ -run TestToken -v` 中该用例通过

## 3. master 装配切换

- [x] 3.1 `internal/master/server.go`：删除内置会话服务的启动、客户端构造、`PING` 就绪检查与两处 `defer` 关闭，以及「内置会话存储监听：%s」日志；改为 `tokens := auth.New(opts.Config.Keys.SessionKey, auth.NewSessionStore())`；删除 `pkg/redis` 与 `context` import。验证：`go build ./...` 通过，`grep -n "redis\|context" internal/master/server.go` 无匹配
- [x] 3.2 `internal/master/server.go`：`tokens` 的后续流向保持不变（`bootstrapCredentials`、`api.NewHandler`、`runConsole`→`registerConsole`）。验证：`go build ./...` 通过且 `grep -n "tokens" internal/master/server.go` 显示三处使用点

## 4. 删除 RESP 会话服务

- [x] 4.1 删除 `pkg/redis/` 整个目录（`embedded.go`、`redis.go`、`embedded_test.go`）。验证：`ls pkg/redis` 报「无此文件或目录」，`grep -rn "pkg/redis" --include=*.go .` 无匹配

## 5. 测试改造

- [x] 5.1 `internal/master/credential_test.go`：`newTestTokenService` 改为直接构造内存存储，删除 `pkg/redis` import 与两处清理闭包。验证：`go test ./internal/master/ -run TestBootstrap -v` 通过
- [x] 5.2 `internal/master/api/user_test.go`：setup 中的会话存储构造改为一行，删除 `pkg/redis` import 与清理闭包。验证：`go test ./internal/master/api/ -v` 通过
- [x] 5.3 `internal/master/api/perm_test.go`：setup 中的会话存储构造改为一行，删除 `pkg/redis` import 与清理闭包。验证：`go test ./internal/master/api/ -run TestPerm -v` 通过
- [x] 5.4 `internal/master/console_auth_test.go`：把 `auth.New(key, nil)` 改为传入真实内存存储，使「带合法令牌 admin 必须能进」的断言真正验到合法令牌路径；断言相应收紧为业务码不得为 401 或 403。验证：`go test ./internal/master/ -run TestConsoleRoutesCarrySessionMiddleware -v` 通过，且该用例在改回传 nil 时应失败（确认断言真的生效）

## 6. 依赖与 vendor

- [x] 6.1 只读预检 vendor 变更范围：`go mod vendor -o <临时目录>` 后 `diff -r vendor <临时目录>`，确认差异只落在 `vendor/github.com/redis`、`vendor/github.com/cespare`、`vendor/go.uber.org/atomic` 与 `vendor/modules.txt`。（`go mod tidy -diff` 在本机不可用：它需要拉取 `golang.org/x/term`——`x/crypto/ssh` 的测试依赖——而本机无网络。）验证：预检输出的差异路径不超出这四处
- [x] 6.2 `go.mod` 与 `go.sum`：删除 `github.com/redis/go-redis/v9` 与间接依赖 `github.com/cespare/xxhash/v2`。验证：`grep -n "redis\|xxhash" go.mod go.sum` 无匹配
- [x] 6.3 `vendor/`：执行 `go mod vendor` 重新生成，复核 `vendor/xuantong/sdk`（本地 replace 副本）内容字节一致、`git diff --stat vendor/` 只含上述目录删除与 `modules.txt` 变更。验证：`go list -mod=vendor ./...` 退出码为 0，`go build -mod=vendor ./...` 通过；顺带修掉了仓库既有的一处缺陷——`.gitignore` 的 `logs/` 规则把 vendored go-redis 的 `internal/maintnotifications/logs` 排除在版本库外，导致 HEAD 上全新克隆用 `-mod=vendor` 编译不过

## 7. 文档与规格同步

- [x] 7.1 `CLAUDE.md`：技术栈行去掉「（redis/go-redis/v9 客户端，RESP2）」，目录约定的 `pkg/{...}` 列表去掉 `redis`。验证：`grep -n -i redis CLAUDE.md` 只剩说明「不使用外部 Redis」的表述
- [x] 7.2 `README.md`：本地开发段落「无需 Redis」改为「无需外部会话中间件」。验证：`grep -n -i redis README.md` 无残留
- [x] 7.3 `docs/deployment.md`：§6.3 会话存储整段重写，删掉「监听 `127.0.0.1` 的随机端口，随 master 启停」；升级说明里「新版 master 不再连接外部 Redis」改为「master 不再使用任何外部会话存储」；§10.1 故障排查表删除「master 退出：`启动内置会话存储失败`」整行。验证：`grep -n -i redis docs/deployment.md` 无残留，且故障排查表内不再有该错误行
- [x] 7.4 `build/docker/entrypoint-master.sh` 与 `pkg/config/config.go`：注释里的「外部 Redis」表述改为「外部会话中间件」；`pkg/config/config.go` 中「`master.redis` 字段会被忽略」的说明保留。验证：`grep -rn -i redis build/docker/entrypoint-master.sh pkg/config/config.go` 只剩 config.go 里说明旧字段被忽略的那句
- [x] 7.5 `openspec/specs/deployment-bootstrap/spec.md`：Purpose 中「不连接 Redis」改为「不建立任何外部会话连接」。验证：`grep -n -i redis openspec/specs/deployment-bootstrap/spec.md` 无残留
- [x] 7.6 `openspec validate --all` 与 `openspec validate memory-session-store --strict`：确认本次 delta 合法且未引入新的 strict 失败（仓库既有 5 处老 requirement 超长基线不计入本次回归）。验证：两条命令的输出不新增失败项

## 8. 集成验证

- [x] 8.1 全量编译与测试：`go build ./...`、`go vet ./...`、`go test ./pkg/... ./internal/master/...`、`go test -race ./pkg/auth/... ./internal/master/...` 全部通过。验证：各命令退出码为 0
- [x] 8.2 残留检查：全仓 Go 源码与现行文档中不再出现 redis（`redispatch` 等子串误报除外），`vendor/` 中不再有 go-redis 与 xxhash。验证：`grep -rn "redis" --include=*.go . | grep -v vendor | grep -v redispatch` 与 `grep -rn "redis" --include=*.md . | grep -v openspec/changes/archive` 均无输出
- [x] 8.3 登录闭环：启动 master，`POST /api/v1/login` 取令牌 → 携带 `Authorization` 调 `/api/v1/user/info` 得业务码 200 → `POST /api/v1/user/logout` 后同一令牌再调得 401。验证：三次响应的业务码符合预期，master 日志中不出现令牌或会话时间戳
- [x] 8.4 端口面确认：master 启动后除控制台端口外不监听任何端口，启动日志不再出现「内置会话存储监听」。验证：`ss -lntp` 中 master 进程只有控制台监听地址，master 启动输出无该行日志

## Workflow follow-up

- 人工评审提案与 delta 后再执行 `/opsx:apply memory-session-store`。
- 实施完成后按项目规范执行 `/opsx:archive memory-session-store`，把 `auth-session`、`deployment-bootstrap` 与 `platform-monitoring` 的 delta 合并回主规格。
