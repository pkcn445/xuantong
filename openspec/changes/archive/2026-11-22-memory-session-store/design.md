# Design

## Context

动机见 `proposal.md - Why`。这里只记录约束本次设计的现状事实：

- 会话存储的唯一消费者是 `pkg/auth.TokenService`，用到三个操作：写入一条会话（用户名 → 签发时间戳，TTL 3 小时）、读取该时间戳、删除该会话。`TokenService.Sessions` 字段在全仓 `pkg/auth` 之外零访问。
- 令牌服务当前通过 `*goredis.Client` 访问 `pkg/redis` 的 RESP 服务；`internal/master/server.go` 是唯一的装配点，另有两处测试装配（`credential_test.go`、两个 `api` 包测试）各自复制了一段 8 行的构造代码。
- `TokenService` 的 `Create` / `Delete` / `Verify` 三处调用当前依赖 go-redis 的错误语义：写失败返回错误、删键不存在不算错误、读时区分「键不存在」（静默 false）与「查询出错」（记日志）。
- 会话存储是 master 单进程内的状态，没有跨进程共享需求；worker 侧的鉴权走 master 铸发的一次性凭证，与本能力无关。
- 根目录 `vendor/` 是 git 跟踪目录（3095 个文件），构建脚本（`mise.toml`、`build/scripts/backend.sh`、`build/docker/Dockerfile`）一律以 `-mod=vendor` 编译。

## Goals / Non-Goals

**Goals:**

- 去掉会话存储的网络监听面、goroutine 与协议实现，去掉 go-redis 依赖
- 保持 `auth-session` 中除「存储形态」以外的全部 requirement 逐字成立（令牌格式、签名算法、固定有效期不续期、单用户单会话、注销即失效、401 语义、审计口径）
- 让「会话登记失败 MUST NOT 返回任何令牌」保持为可测分支，而不是随实现简化而变成死代码
- 规格与文档同步到位：会话存储的形态在 `auth-session` 规格、部署文档与故障排查表里都不再出现「RESP 协议 / 回环端口 / Redis」

**Non-Goals:**

- 不做多实例 master 的会话共享，不引入任何外部会话存储
- 不做会话持久化或跨重启恢复（master 重启即全员重新登录是既有且被规格明确接受的行为）
- 不保留 RESP 兼容层，也不保留用 `redis-cli` 连本机调试会话的入口
- 不改令牌格式、签名算法、3 小时有效期与权限模型
- 不动 `sdk/` 模块（独立 Go 模块，自带 vendor，不含会话存储）
- 不顺手重构 `pkg/auth` 的其它部分（引导文件、口令校验）与 `internal/master` 的其它装配流程

## Decisions

### 1. 推翻归档变更 Decision 1：不再用 RESP 服务，直接接口调用

归档变更 [2026-11-08-embedded-redis-service](../archive/2026-11-08-embedded-redis-service/design.md) 的 Decision 1 讨论过本方案并否决，理由是「改动面最小，`SET EX`/`GET`/`DEL`、过期与覆盖语义由真实协议路径验证；后续若有人用 `redis-cli` 调试也能连」，替代方案被描述为「代码更少，但会改动鉴权包 API，且无法复用现有 Redis 客户端语义与测试」。

这三条理由现在都不成立：

- **「改动面最小」**：当时的取舍是「RESP 服务要手写协议、客户端一行不改」vs「改鉴权包 API」。本次评估下来改动面反而更小——RESP 服务本身约 440 行、协议解析约 200 行、专项测试约 190 行，全部删除；鉴权包只动一个字段类型与三处调用。
- **「语义由真实协议路径验证」**：登录链路只依赖三个语义（带 TTL 写、读、不存在），没有任何 Redis 特有语义（事务、流水线、发布订阅、键空间通知、集群路由）被用到。为三个语义维护一个协议实现与一份兼容矩阵，验证成本高于被验证的语义本身。
- **「`redis-cli` 可调试」**：会话存储里只有「用户名 → 时间戳」，没有口令、没有密文、没有业务数据，用 `redis-cli` 看到的东西不具备排障价值；而它换来的是一个无认证的本机读写面。

同时，旧变更 Non-Goals 中的「不把会话存储抽象成可插拔驱动」在本次作废：本次正是引入一个接口，尽管当前只有一个实现。

### 2. 接口与实现都放在 `pkg/auth`，不另立包

`SessionStore` 接口与内存实现都放进 `pkg/auth`（新增 `pkg/auth/session.go`），删掉 `pkg/redis`。

会话存储只有一个消费者，且它的语义（用户名 → 会话时间戳）就是令牌服务的领域概念。独立成包会多一层跨包跳转（`pkg/auth` → `pkg/session`），却没有换来任何复用——`sdk/` 不含会话存储，五类 worker 也没有。

接口放在消费者包（而不是被实现包）符合 Go 惯例：将来若出现第二个实现（多实例共享、Redis 后端），实现方直接实现 `auth.SessionStore` 即可，令牌服务不需要任何改动。

### 3. 接口形状：`Set` / `Get` / `Del`，其中 `Get` 三返回值、`Del` 只返回 error

```go
type SessionStore interface {
    Set(key, value string, ttl time.Duration) error
    Get(key string) (value string, found bool, err error)
    Del(key string) error
}
```

- **`Get` 三返回值而不是 `(string, bool)`**：现有 [token.go](../../../../pkg/auth/token.go) 区分「键不存在或已过期」（静默判否）与「查询出错」（记「查询错误！」日志）。二元返回会把两者压平，丢掉日志分支；三返回值让这个区分在接口层就存在。
- **`Del` 只返回 error 而不是 `(bool, error)`**：现有删除语义是「无错误即成功」，与键是否存在无关。若改成返回布尔值，`internal/master/api/login.go` 的 `if !h.Tokens.Delete(username)` 会在重复注销或注销一个已过期会话时返回 500「无法删除值」——这是一个行为回归，必须避免。
- **`Set` 的 `ttl <= 0` 表示永不过期**：与 Redis `SET` 不带 EX 的语义一致。唯一调用方恒传 `TokenTTL`，该分支保留是为了让接口语义完整、便于将来复用。

替代方案：把整个接口换成领域形状（`PutSession(username, ts, ttl)` / `GetSession(username)` / `RemoveSession(username)`）。否决——存储实现与令牌服务的领域概念耦合后，将来换存储后端（Redis / 数据库）时实现方就得认识令牌语义，接口反而更难替换。

### 4. 过期判定用惰性过期，条目回收靠「写入时按间隔清扫」，取消独立清理协程

- `Get` 命中已过期条目即删除并返回「不存在」——正确性完全由惰性过期保证，与清扫无关。
- 条目回收：条目数只随写入增长，因此**没有写入就没有增长**；在 `Set` 时判断「距上次清扫超过 60 秒」则全表扫一遍即可覆盖所有增长场景。`lastSweep` 与表在同一把锁内，避免竞态。
- 取消原实现的 janitor 协程与 `Close()` 生命周期：省掉一个 goroutine、一处启动顺序与一处关闭顺序。内存上界是「峰值并发会话数」条（每用户一条，上界≈账号数），下次任意写入触发清扫即回收。

替代方案：保留一个 `time.Ticker` 协程（与原实现一致）。否决——它要求存储有 `Close()` 生命周期，而生命周期管理是这次要消除的东西；且在没有写入的时段里它无事可做。

### 5. `Get` 绝不续期

`auth-session` 规格要求会话有效期「签发时刻起 3 小时」「MUST NOT 因后续请求而续期」。Redis 的 `GET` 本来就不续期，容易被无意继承；实现里必须显式不触碰条目的过期时间，并在测试中断言。

### 6. 存储失败保持为可测分支

内存实现几乎不会失败，但 `Set` / `Get` / `Del` 仍返回 error：空键名视为非法输入并返回错误。这让「会话登记失败 MUST NOT 返回任何令牌」在 `auth-session` 里仍然是可测的 requirement——测试注入一个总是失败的存储，断言 `TokenService.Create` 返回空串、登录接口返回服务器错误，而不是一条永远走不到的死分支。

### 7. `vendor/` 用 `go mod vendor` 重新生成，不手工删目录改 `modules.txt`

`vendor/modules.txt` 里的 `## explicit` 标记必须与 `go.mod` 的 require 一致，手工删容易漏。动手前先用只读方式预检：`go mod vendor -o <临时目录>` 后 `diff -r` 确认差异只落在 `vendor/github.com/redis`、`vendor/github.com/cespare`、`vendor/go.uber.org/atomic` 与 `modules.txt`；确认无误再原地重生成，并复核 `vendor/xuantong/sdk`（本地 replace 的副本）内容字节一致。

预检用的是 `go mod vendor -o` 而不是 `go mod tidy -diff`：后者需要拉取 `golang.org/x/term`（`x/crypto/ssh` 的测试依赖），本机无网络时跑不通，而它对本次的实际作用只是「预览将要改什么」，`go mod vendor -o` 加 `diff -r` 能达到同样的预检效果。`go.mod` 与 `go.sum` 里 go-redis 与 xxhash 的条目由手工删除——这两项正是本次改动直接孤立的依赖。

预检顺带暴露了仓库的一处既有缺陷：`.gitignore` 里的 `logs/` 规则命中了 vendored go-redis 的 `internal/maintnotifications/logs` 目录，使它从未进入版本库，而 vendored 的 `internal/pool/conn.go` 又 import 了它——**HEAD 上全新克隆用 `-mod=vendor` 编译不过**（本机因为有未入库的该目录而一直没暴露）。本次删除 go-redis 后该问题自然消失，重建后的 vendor 与 `go mod vendor` 输出完全一致。

### 8. 顺带修正 `console_auth_test.go` 的既有缺陷

该回归测试的意图是「挂在 v1 分组下的受保护路由必须带会话中间件」，断言是「带合法 admin 令牌不得返回 403/权限不足」。但它构造令牌服务时传的是 nil 存储，`TokenService.Create` 因此返回空串，测试实际发的是**空令牌**，走的是 401 分支——从未验过「带合法令牌能进」。

改为传入真实存储后，断言相应收紧为「业务码不得为 401 或 403」。这条路被本次改动打开（存储构造不再需要起服务），一并修掉比留着一个名不副实的回归测试好。

### 9. 规格里「会话存储不可达即拒绝启动」的场景保留标题、正文改写

OpenSpec 的校验规则不允许 `MODIFIED` 块丢失基线 spec 里已有的场景标题——归档时 `MODIFIED` 整体替换该 requirement，缺一个场景就会被判为「悄悄删掉了既有场景」而拒绝。因此 `auth-session` 的「master 启动时会话存储不可达」与「内置服务不对外暴露」、`deployment-bootstrap` 的「master 在无 Redis 环境执行引导」三个场景**标题保持原样，正文改写为新形态下的语义**：

- 「不可达」改为「不可用」：会话存储变成进程内的数据结构后没有可达性可言，但 fail-closed 的保证仍然成立且仍有指称对象——存储不可用时 master 必须拒绝启动。实现侧对应 `internal/master/server.go` 里对会话存储的显式就绪检查（存储缺失即终止启动，不带降级继续服务）。
- 「内置服务不对外暴露」的正文改为「任何进程（无论是否运行在 master 主机上）都无法通过网络访问会话存储」——比原来的「从主机之外不可达」更强，去掉了「本机其它进程可读」这个缺口。
- 「master 在无 Redis 环境执行引导」保留了标题里的 Redis：这台项目历史上真的依赖过 Redis，该场景至今仍是一条有效的回归护栏（`--init` 永不依赖外部服务），标题因此不算说谎。

### 10. fail-closed 保证落在仍然存在的地方

会话存储变成进程内的数据结构后，master 不再有「启动会话存储」这一步，也就没有「监听失败」这条失败路径。规格里「内置会话存储不可用时 master MUST 拒绝启动」这一句被改写为「会话存储不可用时拒绝启动」，对应的实现是 `internal/master/server.go` 里对存储的显式就绪检查——存储缺失即终止启动，不带降级继续提供服务。

另一条 fail-closed 保证落在更靠下的位置且完全不变：`auth-session` 的「登录成功签发令牌且依赖会话登记成功」requirement 规定登记失败不得返回任何令牌，本设计第 6 条让这条保持可测（注入失败存储的用例）。

## Risks / Trade-offs

- **失去「不改代码就能切到外部存储」的现成退路** → 用接口而不是具体类型，将来补一个基于外部存储的实现只需新增一个文件，令牌服务不动；这条退路并未真正关闭，只是从「已实现」变成「需要时再写」。
- **会话存储不可用时 master 仍能启动** → 与原行为不同（原实现监听失败会终止 master）。权衡后接受：内存结构体的构造不会失败；保留的就绪检查是对装配失误的兜底，不是对系统资源的探测。
- **条目回收依赖写入触发** → 若系统长期无人登录，过期条目会滞留到下一次写入为止；条目上界是账号数量级，内存占用可忽略，正确性不受影响。
- **`go mod vendor` 可能产生与本次无关的差异**（`vendor/xuantong/sdk` 是本地 replace 的副本，会被重写）→ 先用 `go mod vendor -o <临时目录>` + `diff -r` 只读预检，确认差异范围后再原地重生成；重生成后复核 `git diff --stat vendor/`。
- **删除 `pkg/redis` 后，`auth-session` 规格与实现短期内不一致**（规格改动在同一次变更内落地）→ 归档时一并合并 delta，避免留下「规格说 RESP、代码是内存」的窗口。
- **收紧 `console_auth_test.go` 的断言可能暴露既有的路由问题**（例如某条路由其实挂在错误的分组上）→ 该测试本来就声称要防住这件事；若收紧后失败，按它声称的意图修路由，而不是放宽断言。

## Migration Plan

1. 合并本变更（代码 + 规格 delta）后，master 与五类 worker 同步升级。
2. **升级会使既有登录会话全部失效**，操作员需重新登录——与既有「master 重启即会话清空」的行为一致，属预期。
3. 无配置迁移：`Config/master.json` 不含任何会话存储相关字段，旧配置原样可用。
4. 回滚策略：改动集中在 master 的会话存储实现与 `pkg/auth`，回滚该提交即可恢复 RESP 服务；因为不涉及协议、路由、数据库结构，回滚不需要任何数据修复。
5. 部署侧无需变更：无新增二进制、无新增端口、无新增中间件。

## Open Questions

无。
