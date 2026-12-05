# Proposal

## Why

平台当前的 **worker 节点自动部署器**（master 经 SSH 口令把标准安装包送到目标 Linux 机器、
远程执行 `install.sh`、回读结果、自动登记进台账）是 2026-11-21 引入的一次性能力。操作方已明确
后续不再需要该功能，节点纳管一律回到「手工安装 + 前端添加节点」这条既有路径。

留着它的代价不只是代码量：

- **攻击面**：master 常驻一对进程内 RSA 密钥，六个 `/c2/worker/deploy/*` 路由构成一条
  「解密目标机 SSH 口令 → 连任意目标机 → 远程执行安装命令」的管理接口。功能下线后这条链路的
  唯一价值是让攻击者多一个入口。
- **维护面**：`internal/master/deploy/` 一个包约 3100 行（SSH 执行器、部署任务状态机与并发控制、
  安装包本地校验器、`xt-deploy/1` 结果解析、口令密钥管理、启动恢复），外加 `deploy_record` 表、
  `deploy.go` 六条路由与其审计规则、前端 737 行对话框与 105 行 API 封装。
- **事实来源漂移**：能力基线 `openspec/specs/worker-deploy/` 会继续声称平台具备「自动安装、
  自动登记、部署记录与密钥一次性回显」等能力，与实际决定不符。

不做的后果：接口留着就是留着；文档与 spec 留着就是让后续读者以为这条路径仍然受支持。

## What Changes

- **BREAKING**：删除 `internal/master/deploy/` 整包（SSH 执行、部署任务状态机、安装包本地校验、
  `xt-deploy/1` 结果解析、目标机口令的 RSA 密钥管理）。
- **BREAKING**：删除控制台六条路由 `/c2/worker/deploy/{pubkey,validate,create,status,list,cancel}`
  与对应 handler、审计规则（两个审计动作常量保留、标签加「（旧）」，以维持历史执行日志行的可读性）。
- **BREAKING**：删除 `deploy_record` 表模型与 master 的「部署成功后自动登记台账」链路；
  存量 master.db 里的该表**保留不删**（非破坏性），平台不再读写它。
- **BREAKING**：删除前端「节点管理 → 自动部署」按钮、`DeployDialog.vue` 对话框与
  `api/deploy.js` API 封装。
- **新增能力 `worker-package`**：把仍然存活的「标准安装包 `xt-package/1` 的格式与 `install.sh`
  契约」从 `worker-deploy` 里拆出来独立成能力——手工安装路径（`install.sh` +
  `deploy/install-systemd.sh` + `deploy/systemd/*.service`）完全不变，仍是装节点的正道。
- **能力退役**：`worker-deploy` 能力的十条 requirement 全部移除，基线规格整条删除。
- 文档同步：`CLAUDE.md`、`docs/deployment.md`、`docs/mcp-tools.md`、`README.md`、
  `build/README.md`、`sdk/docs/worker-package.md`、`sdk/CHANGELOG.md`、`openspec/config.yaml`。

## Capabilities

### Removed Capabilities

- `worker-deploy`：整条能力退役。自动安装、SSH 口令机密性、部署任务状态机、部署记录与接入密钥
  一次性回显、安装包本地校验全部随功能下线而消失。

### Added Capabilities

- `worker-package`：承载**存活下来**的安装包契约——`xt-package/1` 的包结构与清单字段、
  `install.sh` 落盘节点初始配置、摊开编译工具链与推导对外地址、按 systemd 托管节点服务、
  以 `xt-deploy/1` 输出安装结果。

### Modified Capabilities

- `console-webui`：删「节点管理提供自动部署入口」整条 requirement——节点管理页不再有
  「自动部署」入口与部署面板。
- `auth-session`：「登录与关键操作必须落审计日志」的审计动作集去掉「worker 部署的发起与取消」，
  敏感项清单去掉「目标机 SSH 口令」，并删掉以 worker 部署为全部主题的那条场景（需求改写后
  换名承载，OpenSpec 不允许同一 delta 内 ADDED 与 REMOVED 同名）。
- `deployment-surface`：「交付物按节点切分为带版本号的 zip 目录」里「worker zip 可直接被安装器
  消费」的场景不再描述「上传到文件节点后由控制台校验」，改为描述包内 `package.json` 清单本身。

## Impact

**受影响的进程**：只有 **master**。五类 worker 的进程内逻辑、端口、配置 schema、数据面协议
一概不动；`install.sh`、`deploy/install-systemd.sh`、`deploy/systemd/*.service` 与交付包形态
也不动——手工安装路径完全保持现状。

**受影响的代码/文件**：

- 删 `internal/master/deploy/`（18 个文件，约 3100 行）、`internal/master/api/deploy.go`
  与 `internal/master/api/deploy_test.go`。
- 改 `internal/master/console.go`（删六条 `permPost` 路由）、`internal/master/api/handler.go`
  （删 `Deploy` 字段）、`internal/master/api/audit.go`（删两条审计规则）、
  `internal/master/server.go`（删部署器装配与 `RecoverOnBoot`/`StartJanitor` 调用）。
- 删 `pkg/model/deploy_record.go`，改 `pkg/model/db.go`（`CenterModels` 去掉 `DeployRecord`）、
  `pkg/model/audit.go`（两个审计动作的展示标签加「（旧）」，常量保留）。
- 删 `web-client/src/views/worker/DeployDialog.vue`、`web-client/src/api/deploy.js`
  与 `web-client/src/api/__tests__/deploy.test.js`；改 `web-client/src/views/worker/index.vue`
  （删按钮、对话框、导入与状态字段）。

**协议面**：**不涉及**。RPC、`sdk/proto/*.proto`、路由下标布局、任务类型与内容格式、后门模板树
（`internal/httpworker/builder/beacons/**`）全部不动。配置 schema 不变（六个进程的 `config.json`
字段逐项不动）。`sdk/spec/rpc-manifest.json` 不需要重新生成。

**依赖面**：`golang.org/x/crypto` 仍是主模块的直接依赖（`pkg/auth/passhash.go` 用 bcrypt），
`go.mod` 不变；只是 `ssh` 子包不再被产品代码 import。

**兼容性**：控制台「自动部署」入口消失，调用那六条路由的旧脚本或旧页面落到**未匹配路由伪装页**（平台对不存在路由的统一呈现，与其它已下线路由同口径）。
存量 master.db 的 `deploy_record` 表保留但不再被读写；存量已部署节点不受影响——它们照旧由
操作员手工安装并在前端添加节点。

**验证口径**：本机无 root systemd 环境、无 SSH 目标机，装机链路靠脚本级与文档级验证；
`internal/master/deploy` 原有两条 SSH 上传用例本就因本机环境恒失败，删除该包后一并消失。
