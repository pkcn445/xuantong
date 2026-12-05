# Tasks

## 1. 后端：删掉部署器本体

- [x] 1.1 删 `internal/master/deploy/` 整包（18 个文件：`manager.go`/`runner.go`/`sshrun.go`/`validator.go`/`archive.go`/`keys.go`/`result.go` 与 11 个测试文件）。验证：`ls internal/master/deploy` 报「无此文件或目录」
- [x] 1.2 删 `internal/master/api/deploy.go` 与 `internal/master/api/deploy_test.go`（六条路由的 handler 与「部署器未初始化」的降级分支）。验证：`grep -rn "func (h \*Handler) Deploy" --include='*.go' .` 无命中（`pkg/model/audit.go` 里保留的 `AuditActionWorkerDeploy*` 是 2.2 有意保留的历史动作常量，不是 handler）
- [x] 1.3 `internal/master/console.go`：删 `/worker/deploy/{pubkey,validate,create,status,list,cancel}` 六条 `permPost` 路由及其上方的注释块。验证：`grep -c "worker/deploy" internal/master/console.go` 为 0；`permPost` 路由总数从 113 降为 107
- [x] 1.4 `internal/master/api/handler.go`：删 `Deploy *deploy.Manager` 字段与其上的注释、`"xuantong/internal/master/deploy"` import。验证：`go build ./...` 通过；`grep -n "deploy" internal/master/api/handler.go` 无命中
- [x] 1.5 `internal/master/api/audit.go`：删 `/api/v1/c2/worker/deploy/create` 与 `/api/v1/c2/worker/deploy/cancel` 两条审计规则及其注释块。验证：`grep -c "worker/deploy" internal/master/api/audit.go` 为 0
- [x] 1.6 `internal/master/server.go`：删部署器装配（`deploy.NewManager(...)`、`RecoverOnBoot()`、`StartJanitor(mcpStop)`）与 `"xuantong/internal/master/deploy"` import。验证：`go build ./...` 通过；`grep -n "deploy" internal/master/server.go` 无命中
- [x] 1.7 `go mod tidy` 不可用（本机无外网），确认 `golang.org/x/crypto` 仍是直接依赖（`pkg/auth/passhash.go` 用 bcrypt）而 `go.mod` 不需要改；`ssh` 子包不再被产品代码 import。验证：`grep -n "golang.org/x/crypto" go.mod` 仍为直接 require（无 `// indirect`）；`grep -rn "golang.org/x/crypto/ssh" --include='*.go' cmd/ internal/ pkg/` 无命中（beacons 模板树是独立 module，不受主仓 vendor 影响）；`go build -mod=vendor ./...` 通过

## 2. 数据模型

- [x] 2.1 删 `pkg/model/deploy_record.go`；`pkg/model/db.go` 的 `CenterModels()` 去掉 `&DeployRecord{}` 并更新该函数的注释（「…部署记录与横向投递台账」→ 去掉部署记录）。验证：`grep -rn "DeployRecord" pkg/` 无命中；`go build ./...` 通过
- [x] 2.2 `pkg/model/audit.go`：`worker_deploy` / `worker_deploy_cancel` 两个动作常量**保留**（历史执行日志行按值存），展示标签改为「部署节点（旧）」「取消节点部署（旧）」。验证：实机 `POST /api/v1/user/optlog` 的 `actions` 列表里两项标签均为「（旧）」形态

## 3. 前端

- [x] 3.1 删 `web-client/src/api/deploy.js` 与 `web-client/src/api/__tests__/deploy.test.js`。验证：`grep -rn "api/deploy\|from './deploy'" web-client/src/` 无命中
- [x] 3.2 删 `web-client/src/utils/rsa.js` 与 `web-client/src/api/__tests__/rsa.test.js`——前者是「用 master 下发的 RSA 公钥加密目标机 SSH 口令」的前端实现，随自动部署器下线后无人调用（删除前确认它只被自己的测试引用）。验证：`grep -rn "utils/rsa\|rsaEncrypt" web-client/src/` 无命中
- [x] 3.3 删 `web-client/src/views/worker/DeployDialog.vue`（737 行）。验证：文件不存在；`grep -rn "DeployDialog" web-client/src/` 无命中
- [x] 3.4 `web-client/src/views/worker/index.vue`：删「自动部署」按钮、`<deploy-dialog>` 标签、`import DeployDialog`、`components` 里的注册与 `deployVisible` 状态字段。验证：`grep -in "deploy" web-client/src/views/worker/index.vue` 无命中
- [x] 3.5 前端质量门禁：`npm run lint` 与 `npm run test` 通过。验证：lint 退出码 0；Vitest 27 个测试文件 / 180 条用例全过

## 4. 文档同步

- [x] 4.1 `CLAUDE.md`：master 职责行去掉「**worker 自动部署器**」；删「自动部署器实机要点」整块并改写为「节点安装走手工路径」；删 `deploy_record` 条目；交付包段落里的「可用控制台的『Worker 节点自动部署』一键安装并自动登记」改成手工安装口径；MCP 段的受保护路由数 113 → 107。验证：`grep -n "自动部署" CLAUDE.md` 只剩「已下线」类说明句
- [x] 4.2 `docs/deployment.md`：删 §6.3.1「一键部署（推荐）」整节，§6.3.2「手工安装单个节点」提为 §6.3.1 并去掉「自动部署时 SSH 账号要填 root」那句；原 §6.3.3 顺延为 §6.3.2。验证：`grep -n "自动部署\|一键部署" docs/deployment.md` 只剩「已下线」说明句；§6.3 的小节编号连续（6.3.1 / 6.3.2）
- [x] 4.3 `docs/mcp-tools.md`：概览里的「刻意不注册 MCP 工具」清单去掉 `/c2/worker/deploy/{...}` 一行；`permPost` 受保护路由数从 113 改为 107。验证：`grep -n "worker/deploy" docs/mcp-tools.md` 无命中；MCP 工具总数仍为 114（这六条路由本就没有注册工具）
- [x] 4.4 `build/release/master-README.md`：删 §5.1「一键部署（推荐）」，改写为「5.1 手工安装节点」；§5.2 收敛为「安装脚本环境变量」；删故障排查里的「一键部署失败：`connect` 步骤」「一键部署失败：`register` 步骤」两条并改写为「节点装好了但 master 拨不通它的 gRPC 端口」。验证：`grep -n "一键部署\|自动部署" build/release/master-README.md` 无命中
- [x] 4.5 `sdk/docs/worker-package.md`：文件头的「本文件随 SDK 分发」说明改成「描述标准安装包与 `install.sh` 的契约」；§1 与 §3 末的部署器表述改成手工安装口径；§6 的部署步骤改成「传到目标机 → `install.sh` → 取 `access_key` → 添加节点」四步。验证：`grep -n "自动部署\|部署器" sdk/docs/worker-package.md` 无命中
- [x] 4.6 `sdk/README.md`：「命令行与自动部署」小节改名为「命令行与安装引导」；「否则 master 的自动部署器无法完成初始化」改成不依赖具体安装方；表格里 `xt-package/1` 安装包规范的描述去掉「面向自动部署器」。验证：`grep -n "自动部署\|部署器" sdk/README.md` 无命中
- [x] 4.7 `sdk/CHANGELOG.md` 的 `## [Unreleased]` 下加一条 `### Changed`：平台下线 worker 自动部署器，`xt-package/1` 安装包与 `install.sh` 契约不变、随 SDK 分发的安装包规范文档改为描述手工安装口径、RPC 契约无变化。验证：条目落在 `Unreleased` 段内
- [x] 4.8 `build/README.md` 与 `build/release/README-release.md`：交付说明与「最短部署路径」改成「每个节点一个 zip，各自解包 → `sudo ./install.sh` → 控制台添加节点」；master 包的说明去掉「master 不属平台安装器的部署对象」。验证：`grep -n "一键部署\|平台安装器\|自动部署" build/README.md build/release/README-release.md` 无命中
- [x] 4.9 `build/scripts/install-worker.sh` 与 `sdk/templates/install-worker.sh`：删注释里的「由 master 的自动部署器调用」「包根可能是自动部署器的临时目录」等表述，改为手工执行口径。验证：两份脚本 `diff` 仍只差既有头部注释（3 行头注释 + 契约行路径）
- [x] 4.10 `build/scripts/package.sh`：包说明里的「用控制台的『Worker 节点自动部署』一键安装」改成「传到目标机后跑 `install.sh`」。验证：`grep -n "自动部署" build/scripts/package.sh` 无命中
- [x] 4.11 `sdk/spec/README.md` 与 `sdk/spec/conformance.md`：安装包规范的描述与 L4 合规档的收益列去掉「master 自动部署器」。验证：`grep -n "自动部署" sdk/spec/` 无命中；L4 的 L4 判据（可安装、可登记）不变
- [x] 4.12 `docs/rpc-spec.md` 与 `sdk/docs/rpc-spec.md`：`GetObject` 的两处「部署器取安装包」示例改成「读文件对象」。验证：两份文档同步、`grep -n "部署器" docs/rpc-spec.md sdk/docs/rpc-spec.md` 无命中
- [x] 4.13 代码注释：`sdk/internal/node/{node.go,serve_test.go}`、`internal/master/registry/{registry.go,registry_test.go}`、`internal/master/api/host_test.go` 里拿「部署器」当例子的注释改成中性表述。验证：`grep -rn "部署器" --include='*.go' cmd/ internal/ pkg/ sdk/` 只剩 `pkg/model/audit.go` 里有意保留的那条
- [x] 4.14 `README.md`：确认无「自动部署」表述需要改（其中的 `deploy/` 目录指 systemd 单元模板，与本变更无关）。验证：`grep -n "自动部署" README.md` 无命中

## 5. 基线 spec 的连带 delta

- [x] 5.1 `specs/console-webui/spec.md`：REMOVE「节点管理提供自动部署入口」整条 requirement。验证：delta 内无任何场景残留
- [x] 5.2 `specs/auth-session/spec.md`：REMOVE「登录与关键操作必须落审计日志」+ ADD 改写版「登录与关键操作必须落审计日志且敏感值不入日志」——审计动作集去掉「worker 部署的发起与取消」、敏感项清单去掉「目标机 SSH 口令」、删掉部署场景，其余 14 条场景标题与判据逐字保留。验证：`openspec validate --strict` 不报「omits scenario(s)」
- [x] 5.3 `specs/deployment-surface/spec.md`：MODIFIED「交付物按节点切分为带版本号的 zip 目录」——只改「worker zip 可直接被安装器消费」的场景正文（改为描述包内 `package.json` 清单），其余 5 条场景原样带过。验证：`openspec validate --strict` 报 6 条场景齐备

## 6. 验证

- [x] 6.1 后端质量门禁：`go build ./...`、`go vet ./...`、`go test ./...` 全绿。验证：三条命令退出码均为 0；`internal/master/deploy` 包已不存在（原两条 SSH 上传用例随之消失）
- [x] 6.2 SDK 门禁：`cd sdk && go build ./... && go test ./...` 通过，`go run ./cmd/fmtcheck` 通过。验证：SDK 全部包测试通过；`go vet` 只剩 `bof/data.go` 的 `unsafe.Pointer` 告警（既有基线，与本变更无关）
- [x] 6.3 前端质量门禁复核：`npm run lint` 与 `npm run test` 通过（3.5 已跑过一次，此处复核）。验证：两条命令退出码均为 0；27 个测试文件 / 180 条用例全过
- [x] 6.4 引用面清零扫描：全仓（排除 `openspec/changes/archive/`、`docs/verification-*` 与本变更目录）不再有指向已删能力的引用。验证：`grep -rn "worker/deploy\|internal/master/deploy\|DeployDialog\|worker_deploy\|自动部署\|一键部署" --exclude-dir={.git,node_modules,vendor,dist,archive,playwright-report,test-results,verification-artifacts} .` 的命中只剩本变更的 spec/task、`pkg/model/audit.go` 的有意保留项与文档里的「已下线」说明句
- [x] 6.5 OpenSpec 校验：`openspec validate remove-worker-deployer --strict` 与 `openspec validate --all` 通过。验证：命令退出码为 0（41 passed / 0 failed）
- [x] 6.6 平台面确认（实机）：用隔离目录（`/tmp/xt-smoke`，自带 `config.json` 与全新 `master.db`）启动 master —— ① 启动日志出现「路由权限声明自检通过」（`AuditPermRoutes` 未报漏声明）；② 六条 `/c2/worker/deploy/*` 全部落到**未匹配路由伪装页**（HTML，非业务 JSON），GIN 路由表里 `worker/deploy` 命中数为 0；③ 登录返回 `code=200` 与会话令牌，携带令牌调 `/c2/worker/list` 与 `/c2/user/optlog` 均返回 `code=200`。验证：三项均如上（用完已停进程并清理临时目录）
