# Design

## Context

见 proposal.md 的 Why。此处只补充实现层面必须知道的事实：

- `pkg/config.Bootstrap`（`pkg/config/config.go:104`）已经是幂等引导：文件不存在时写入 `Default()`（`session_key` / `secure_key` / `rpc_token` 均为 `util.RandomKey` 随机值），文件存在且未带 `--force` 时只读校验、不落任何修改。`cmd/master/main.go:76` 的 `runInit` 在此之上追加命令行覆盖（`--session-key` / `--secure-key` / `--rpc-token`），且**只在本次写入时**生效。
- master 容器当前的配置来源是仓库只读挂载：`build/docker/docker-compose.yml:67` 把 `../../Config/master.json` 挂到 `/APP/xuantong/Config/master.json:ro`，`build/docker/entrypoint-master.sh` 以该路径启动。配置里的 `db`、`cert_dir`、`static_dir` 都是相对路径，因此容器的工作目录必须是 `/data`（入口脚本已经 `cd /data`，并把 `/data/build/dist` 软链到镜像内的前端产物）。
- 五类 worker 的配置路径是 `./<name>.json`，容器内 `WORKDIR /data`，所以 worker 的配置、`key.txt` 与 SQLite 库本来就落在数据卷里——**master 是六个进程里唯一配置来源在镜像/仓库中的**。
- `pkg/rpc/auth.go` 的 `checkToken` 目前把空令牌过滤掉后直接 `return nil`（放行）。调用点只有两处：`pkg/workersdk/server.go:93`（worker，参数为 `accessKey` + `rpcToken`）与 `internal/master/server.go:197`（master，参数只有 `rpcToken`）。
- 五类 worker 的 `access_key` 恒为 16 位：`pkg/workersdk/key.go:28` 的 `EnsureAccessKey` 要么读 `key.txt`，要么生成随机 16 位，不存在"空接入密钥"的稳态。master 的 `rpc_token` 非空由 `pkg/config/config.go:149` 的 `Validate()` 保证。
- 硬契约：`rpc_token` 六进程必须一致（CLAUDE.md 与 `docs/rpc-spec.md` §2）。master 的 `keys.rpc_token` **不是 master 私有密钥**，它要与五类 worker 完全相同。
- `go` 的 `log` 包默认写 stderr，`--init` 的全部输出都走 stderr，单纯重定向 stdout 挡不住。

## Goals / Non-Goals

**Goals:**

- master 容器每部署一份自己的 `session_key` / `secure_key`，且随部署持久化、不随重启轮换。
- 部署级共享 `rpc_token` 仍然六进程一致，且只由一个环境变量决定。
- gRPC 管理面默认不出宿主机；业务数据面维持现状。
- 仓库里不再留有公开可知的出厂密钥。
- 内部 gRPC 鉴权在"没有可用令牌"时拒绝而不是放行。

**Non-Goals:**

- **worker 的 `rpc_token` / `keys.key` 不做随机化**：保持内置缺省，单机开箱即用不受影响。随机化它们需要六进程同时改，属于另一个变更。
- **不做 gRPC TLS 证书校验**（SPKI pin / mTLS）：那是独立的提案，本变更只收紧"令牌"这一层。
- **不做默认管理员口令的强制改密**：审计中发现默认口令 `admin / 12306.com` 是公开已知凭据（写在 CLAUDE.md 里），但强制改密会改动登录 UX 与前端流程，超出本提案范围，建议单开变更处理。
- **不改后门侧协议**：路由下标、任务类型、token 传输位置、桶权限一律不动，Beacons 四棵模板树不需要同步。
- **不修正 `deployment-bootstrap` 规格里"五个进程"的措辞**（实为六个，proxy_worker 是后加的）：那是既有规格的独立瑕疵，与本变更的行为无关，留待该规格下次修订时一并处理。

## Decisions

### 决策 1：master 的配置改为"卷内生成"，不再挂载仓库文件

容器入口改为以 `/data/master.json` 为配置路径；文件不存在时先跑一次 `xuantong-master --init --config /data/master.json`，随后正常启动仍指向同一文件。compose 移除对仓库 `Config/master.json` 的挂载。

- 理由：仓库文件是只读挂载，容器无法就地写入；密钥必须每部署唯一，放在版本库里做不到。
- 备选（否决）：镜像构建期生成一份密钥 → 所有部署共享同一份密钥，等于没改。
- 备选（否决）：启动时用 `sed` 就地替换仓库文件里的密钥 → 只读挂载写不了；即使可写也会与仓库内容产生竞态。
- 镜像内 `Config/master.json` 的 `COPY` 保留（Dockerfile:102）：它不再是容器的配置来源，但保留着可让运维直接用 `--config /APP/xuantong/Config/master.json` 手工起容器，也服务于本地 `mise run backend-master`。

### 决策 2：随机化范围只有 master 的两个私有密钥，共享令牌由环境变量注入

`--init` 默认会连 `rpc_token` 一起随机化。若放任不管，master 的共享令牌就与五类 worker 的缺省值不一致，直接破坏"六进程 `rpc_token` 必须一致"的硬契约——`http_bind_worker → fileworker` 的产物推送会鉴权失败，`worker → master` 的 `ValidateToken` 也会失败。

因此：

- compose 增加环境变量 `XT_RPC_TOKEN`（缺省为进程内置缺省常量），注入全部六个服务：五类 worker 以 `--rpc-token` 传参，master 的首启引导以 `--rpc-token` 传参并写进自己的配置。
- master 的 `session_key` / `secure_key` 保持 `--init` 的随机结果——它们是 master 私有的，不与任何其他进程共享。
- 缺省值与现状完全一致 → 单机开箱即用的行为不变；生产部署只改一个环境变量。

### 决策 3：引导每次启动都执行，靠 `--init` 自身的幂等语义兜底

入口脚本无条件执行 `xuantong-master --init --config /data/master.json --rpc-token "$XT_RPC_TOKEN"`，**不带 `--force`**。

- 理由：`Bootstrap` 在文件存在且无 `--force` 时是只读的空操作，语义正好是"已配置则不动"；用 shell 再判断一次 `[ -f ]` 与之等价但多一处分支，两处判断将来容易走偏。
- `--force` 会先备份再轮换密钥，导致台账里已加密的接入密钥无法解密，**入口脚本在任何情况下都不得使用 `--force`**。
- 覆盖项只在"本次写入"时生效（`cmd/master/main.go:99`），所以文件已存在时 `--rpc-token` 不会改写既有配置——重启不会因为环境变量变化而静默改掉 master 的共享令牌。运维要改共享令牌必须显式改文件或清空配置。

### 决策 4：引导输出经过滤，密钥不进容器日志

引导的全部输出在 stderr。入口脚本把 `--init` 的输出重定向到临时文件：失败时原样转发到 stderr 并终止容器；成功时只把**不含** `rpc_token` 的行打印出来。

- 理由：容器日志是运维最常看的地方，也是最容易外泄的地方；`--init` 会打印部署级共享令牌。直接 `>/dev/null` 挡不住（走的是 stderr），全量丢弃又会丢掉"配置已存在，未覆盖"这类有用信息。
- 备选（否决）：给 master 增加 `--init-quiet` 之类的开关 → 扩大 CLI 契约，且过滤规则留在 shell 里更薄。
- 备选（否决）：完全静默引导输出 → 失败时没有诊断信息。

### 决策 5：管理端口绑回环，业务数据面维持对外发布

compose 把 7900 / 7910 / 7920 / 7930 / 7940 / 7950 改成 `127.0.0.1:PORT:PORT`；其余端口（8080 控制台、27001 后门回连、27002/27003 文件两面、27004 终端、27005 nc 终端、27006 代理隧道、4444 nc 反弹、代理转发区间）保持发布。

- 理由：gRPC 是内部管理面——master 按服务名在编排网络内拨号、worker 之间互调，都不经过宿主机端口发布，绑回环不影响内部互通。
- 代价：`docs/rpc-spec.md` §2 记录的"操作员客户端直连 worker 服务"这一用法，在跨机场景下会失效。compose 注释与 `docs/rpc-spec.md` 都要写明放开方式（把对应映射改回 `PORT:PORT` 即对所有网卡发布）。
- 为什么不干脆把 gRPC 端口从 compose 里删掉：删掉后宿主机上的调试工具（grpcurl 之类）无法直连，运维排查节点问题会变麻烦；绑回环是"本机可直连、外网不可达"的折中。

### 决策 6：仓库默认配置一次性轮换

`Config/master.json` 的三项密钥换成一次性随机值并提交。这是**一次性**动作：之后不再有"定期轮换"流程，值仍进版本库。

- 理由：裸机发版包（`./build.sh release master`）把这份文件打进包里分发，值在版本库里就等于所有发版共享同一份密钥。轮换一次至少让出厂值不再是公开常量。
- 为什么不干脆让裸机包也走首启生成：`deploy/start.sh` 与 `build/scripts/package.sh` 的打包布局要另开一轮改动，超出本提案范围。列为遗留。

### 决策 7：fail-closed 落在运行期而不是构造期

`checkToken` 在过滤后允许集合为空时返回 `Unauthenticated`，而不是放行。

- 理由：构造期直接报错更早暴露配置问题，但会让 worker 在配置异常时**无法启动**——节点就此从台账上消失，运维连"为什么节点起不来"的现场都拿不到。运行期拒绝全部调用则保证进程存活，调用方从台账的 `last_error` 能看到鉴权失败原因。
- 不变量（已核实）：五类 worker 的 `access_key` 恒为 16 位（`EnsureAccessKey` 保证），master 的 `rpc_token` 非空由 `config.Validate()` 保证。所以 fail-closed 不会误伤正常部署。
- `--insecure-rpc` 只关 TLS、不关令牌校验，因此本变更对"本机明文调试"路径无影响——该路径仍需携带正确令牌。

### 决策 8：与既有规格的冲突以 delta 推翻，不静默改写

`openspec/specs/rpc-contract/spec.md` 的「worker 服务端接受双令牌且任一匹配即放行」原文写着"两个令牌都为空时 MUST 不做校验，且该情形仅允许用于本机调试"。本变更推翻该句，用 `## MODIFIED Requirements` 的完整块覆盖，保留原有 scenario 并新增 fail-closed 的 scenario。

- `openspec/specs/deployment-bootstrap/spec.md` 的 `--init` 语义本变更不改动（幂等、随机生成、覆盖项只在写入时生效都保持原样），因此**不需要**为它写 delta。

## Risks / Trade-offs

- **[升级后 worker 台账密文失效]** → 新生成的 `secure_key` 与旧台账的密文主密钥不同，master 无法解密已录入的接入密钥。缓解：升级说明写进 `CLAUDE.md`，并提供"沿用旧 `secure_key`"的迁移路径（见 Migration Plan），让操作员在"重新添加节点"与"保留旧密钥"之间显式选择。
- **[跨机直连 worker gRPC 的用法被收紧]** → 依赖该用法的部署会连不上。缓解：compose 注释与 `docs/rpc-spec.md` §2 写明放开方式；编排网络内的 master 调用不受影响。
- **[引导输出的过滤规则可能误吞错误信息]** → 过滤按行匹配 `rpc_token` 关键字。缓解：只在引导**成功**时过滤，失败时原样转发全部输出并终止容器；过滤用的关键字在实现里集中定义，便于后续调整。
- **[fail-closed 误伤]** → 若某进程确实以空令牌集合启动，所有调用都会被拒。缓解：实现前复核全部 `NewServer` 调用点（当前只有 worker 与 master 两处，见 Context），并在单测里覆盖"空集合拒绝全部调用"与"进程存活"。
- **[仓库里的 `Config/master.json` 轮换会让既有本地开发环境的登录态失效]** → 影响仅限本地。缓解：本地用 `mise run backend-master` 时重新登录即可。
- **[共享令牌仍以明文出现在六个进程的配置文件里]** → 这是既有设计的固有形态（部署级共享秘密），本变更不改变其存储方式。缓解：不在日志与数据库中回显；配置目录权限 0600。

## Migration Plan

1. **容器部署（compose）**
   - 升级前：确认 `master-data` 卷已备份（`master.db` 与台账在内）。
   - 升级后首启：入口脚本在 `/data` 生成 `/data/master.json`（新 `session_key`、新 `secure_key`、注入的 `rpc_token`），随后 master 以该配置启动；`master.db`、`Config/certs`、`build/dist` 软链的相对路径与现状一致，原有数据不丢。
   - 节点重新纳管：各 worker 的 `key.txt` 未变（worker 的配置仍在自己的卷里），用它们终端输出的 16 位接入密钥在 master 前端重新添加节点；台账按 `kind + name` 原地更新，不会产生重复记录。
   - 或者沿用旧密钥：把旧配置里的 `keys.secure_key` 抄进 `/data/master.json` 并 `chmod 0600`，重启 master 后原台账继续可用——代价是该项密钥仍是公开缺省值，等于放弃本次轮换的一半收益。
2. **裸机发版包与本地开发**：`Config/master.json` 的密钥已轮换，操作员重新登录；`key.txt` 与 worker 配置不受影响。
3. **回滚**
   - 代码层（fail-closed）：回滚 `pkg/rpc/auth.go` 的空集合分支即可，与其它改动解耦。
   - 编排层：恢复 `docker-compose.yml` 对仓库 `Config/master.json` 的挂载并让入口脚本改用该路径；`/data/master.json` 留在卷里不影响后续启动。
