# Design

## 1. 整包删除，不留空壳接口

被删掉的六条路由里，`/c2/worker/deploy/pubkey` 与 `/c2/worker/deploy/create` 合起来是一条
「下发 RSA 公钥 → 接收口令密文 → 用解密出的口令 SSH 连目标机 → 上传并执行安装命令」的完整链。

留一个返回「功能已下线」的占位接口并不能降低风险：占位实现仍要持有那对 RSA 密钥、仍要被
审计与权限点覆盖，而且它会诱使后续维护者以为「恢复一下就行」。因此 `internal/master/deploy/`
整包删除，`Deploy` 字段从 `Handler` 上摘掉，master 进程内不再存在任何目标机口令的解密能力。

## 2. 能力拆分：安装包契约独立成 `worker-package`

`worker-deploy` 这条能力里混着两类东西：

| 类别 | requirement | 下线后是否还成立 |
|---|---|---|
| 自动部署机制 | 包本地校验、SSH 自动安装、`xt-deploy/1` 回读、自动登记、口令机密性、任务状态机、部署记录与密钥一次性回显 | 否——随功能下线消失 |
| 安装包与安装脚本契约 | 安装包可携带节点初始配置、安装包可携带编译工具链与对外地址 | 是——手工安装路径仍在用 |

第二条不能跟着删。手工安装 `install.sh` 依然要落盘 `config.json` 模板、依然要摊开 `tools/`
工具链、依然要按 `xt-deploy/1` 输出安装结果——这些是 `build/scripts/install-worker.sh` 与
`sdk/templates/install-worker.sh` 的既有行为，删掉规格等于让它们变成无契约的自由行为。

因此新建能力 `worker-package`，把这部分契约连同「安装脚本按 systemd 托管节点服务」一起接过去；
`worker-deploy` 的十条 requirement 全部 REMOVED，基线规格整条退役。

拆分的另一面是**命名**：`worker-package` 描述的是交付物与安装脚本本身，与「谁在什么场景下
装它」无关——这正是这次拆分想要的解耦。

## 3. 存量 `deploy_record` 表：保留，不 DROP

`pkg/model/db.go` 的 `CenterModels()` 里去掉 `DeployRecord` 后，GORM 的 `AutoMigrate` 不再
管理这张表，但**不会删除**已存在的表。存量 master.db 里的部署历史因此原样留着。

选择不主动 `DROP TABLE`：

- 存量记录含目标机地址、用户名、安装包标识等运维信息，删除是不可逆的破坏性动作，而本变更
  的动机是「不再提供该功能」，不是「抹掉历史」。
- 平台不再读写这张表，不构成任何功能影响；留着也不产生性能或安全负担（表内无口令列，
  接入密钥是 `secure_key` 加密的密文）。

`pkg/model/audit.go` 里的 `worker_deploy` / `worker_deploy_cancel` 两个动作常量**保留**，
标签改为「部署节点（旧）」「取消节点部署（旧）」——与既有的 `proc_fake` →「克隆进程（旧）」
一个路子：`user_opt_log` 的动作列存的是字符串常量本身，删掉常量后历史行的 `action_label`
会退化成空串、前端显示兜底文案「历史记录」，可读性变差。保留两个常量 + 两个标签的成本是
两行代码，收益是历史审计行仍然可读。

被删的是 `internal/master/api/audit.go` 里那两条**路由 → 动作**的映射规则（路由本身都没了，
规则自然也没有存在意义）。

## 4. 路由直接消失

不做「路由保留、返回业务码 404/403」的显式拒绝桩。master 对未匹配路由统一返回**伪装页**
（安全狗的拦截页，HTTP 200 + HTML），与平台里其它已下线的路由（如 `/c2/createtrojan`）保持
同一口径——平台此前下线旧生成路径时就没有留拒绝桩，本变更沿用该先例，不新增第二种表达。

## 5. 前端：入口直接消失

「节点管理」页的「自动部署」按钮与 `DeployDialog.vue` 整块删除，页面上不留「功能已下线」
的灰按钮。理由同第 4 条：平台没有为其它下线功能保留灰入口的先例，留着会让操作员反复来问
「为什么点不动」。

## 6. 依赖：vendor 树不动

`golang.org/x/crypto` 在主模块里有两个消费者：被删的 `internal/master/deploy/sshrun.go`
（`ssh` 子包）与 `pkg/auth/passhash.go`（`bcrypt` 子包）。删掉部署器后 `bcrypt` 仍在用，
`go.mod` 的 `require` 行**不需要改**，`golang.org/x/crypto` 仍是直接依赖。

`ssh` 子包随之不再被产品代码 import，但**不重新 vendor**：本机无外网，重跑 `go mod vendor`
有把 vendor 树改坏的风险（历史上多次靠 `go mod vendor -o` 预检才敢落盘）；而仓库根的
`.tmpxfer/`（一次性的运维传文件小工具，文件头自述「用完即删」）仍在 import `ssh`，
留着 vendor 里的 `ssh` 子包还能让它继续编译。

多余的 vendored 包不进产物二进制——`go build` 只链接被 import 的包。

## Non-Goals

- **不改手工安装流程**：`install.sh`、`deploy/install-systemd.sh`、`deploy/systemd/*.service`、
  `build/scripts/install-worker.sh`、`sdk/templates/install-worker.sh` 一行不动。
- **不改交付包形态**：每节点一个 zip + `SDK.zip` 的带版本号交付目录不变；`xt-package/1`
  清单格式不变。
- **不提供替代的一键安装**：本变更只做减法。若日后要「一键装节点」，应另开提案（例如基于
  目标机自带的安装器、或基于既有横向投递链路），不在此处顺手造。
- **不动五类 worker**：进程内逻辑、RPC、数据面、配置 schema 一概不动。
- **不动 RPC 契约**：不新增/删除 proto 方法，不改 `sdk/spec/`，`rpc-manifest.json` 不重新生成。
- **不清理历史数据**：`deploy_record` 表与历史执行日志行一律保留。
- **不动 MCP 接入面**：这六条路由本来就没有注册 MCP 工具（见 `docs/mcp-tools.md` 的
  「刻意不注册 MCP 工具」清单），删除后该清单少一行，MCP 工具总数仍是 114。
