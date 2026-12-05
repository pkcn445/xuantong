# Tasks

## 1. proto 与 SDK 契约

- [x] 1.1 `sdk/proto/fileworker.proto`：新增四个可选方法 `PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential` 与配套消息（`PutCredentialReq`/`CredentialAck`/`ListCredentialsReq`/`CredentialList`/`CredentialMsg`/`GetCredentialReq`/`CredentialSecretRsp`/`DelCredentialReq`），注释按 `GrantCurlUpload` 组先例写明「旧节点回 UNIMPLEMENTED，master 降级提示不写离线原因」。验证：`go build ./...` 通过、proto 注释含降级语义。
- [x] 1.2 `sdk/proto/listenerworker.proto`：删除 `PutLateralCredential` / `ListLateralCredentials` / `GetLateralCredential` / `DelLateralCredential` 四方法及其专属消息（`LateralCredential*` 系列；被别处引用的通用消息除外）。验证：全仓 grep `LateralCredential` 仅剩迁移说明与 CHANGELOG。
- [x] 1.3 重新生成 proto Go 代码（主仓与 `sdk/` 两处 vendor 同步），`sdk/workersdk/meta.go` 新增 `FeatureCredStoreV1 = "cred_store_v1"` 常量并从 `FileMeta.Features` 消费，删除 `FeatureLateralCredV1`。验证：`go build ./...` 与 `cd sdk && go build ./...` 通过。
- [x] 1.4 `sdk/listenerworker`：删除 `LateralCredentialProvider` 接口及其装配与启动期一致性校验。验证：`cd sdk && go vet ./...` 通过，grep 无 `LateralCredentialProvider`。
- [x] 1.5 `sdk/workersdk/capability.go`：监听器内置能力清单移除凭据本操作；文件节点清单新增 `cred.list` / `cred.put` / `cred.del`（风险档 safe/dangerous/dangerous，参数 schema 对齐 master 工具）。验证：`cd sdk && make check` 通过。
- [x] 1.6 `sdk/conformance` 与 `sdk/cmd/workercheck`：FileWorkerService 可选方法清单加四方法、ListenerWorkerService 可选清单移除四方法；`cd sdk && make spec` 重生成 `rpc-manifest.json`（5 服务 53 方法/14 可选）并同步 `sdk/CHANGELOG.md` 与 `sdk/spec/rpc/{fileworker,listenerworker}.md`。验证：manifest 方法数与可选标注核对无误。
- [x] 1.7 同步更新 `docs/rpc-spec.md`：FileWorkerService 方法清单与消息形状、`cred_store_v1` 特征、cred 桶的数据面拒绝、监听器四方法下线说明。验证：文档内方法数与 manifest 一致。
- [x] 1.8 同步更新 Beacons 模板：**零改动**——确认不新增任务类型、不动 RAPI/routes 下标、不动 0xB8 内容格式；跑既有模板一致性测试证不变。验证：`go test ./internal/httpworker/builder/...` 全绿且无模板文件 diff。

## 2. fileworker 实现

- [x] 2.1 `internal/fileworker/storage/driver.go`：新增 `BucketCred = "cred"` 并入 `Buckets`；本地驱动启动预创建 `data/cred/` 并纳入 0600/0700 收紧。验证：启动后 `ls data/` 含 `cred/`（0700），`ValidBucket("cred")` 为真。
- [x] 2.2 `pkg/model/`：新增 `FileCredential` 模型（表 `file_cred`：id 主键/username/kind/remark/created_by/created_at/last_used_at/use_count，**无密文列**）并注册进 `ResourceModels`；同时把 `LateralCredential` 移出监听器迁移清单。验证：启动 fileworker 后 `sqlite3 fileworker.db '.schema file_cred'` 无密文列；监听器启动不再建 `lateral_credential`。
- [x] 2.3 `internal/fileworker/`：新增凭据本存储层——域分离派生密钥（`xt-cred/v1/store-key`）、AES-256-GCM 加解密、对象读写走 `storage.Driver`、`file_cred` 行维护与 use_count/last_used_at 计数（密码学形状平移 `internal/httpworker/lateral/credential.go`）。验证：新增单测覆盖加解密、域分离、写入与读取计数。
- [x] 2.4 `internal/fileworker/localcfg/localcfg.go`：`Keys` 新增 `CredSecret`（首启生成 32 字节随机、绝不轮换，`--init` 补齐），文档注释写明轮换即凭据不可解密。验证：`--init` 后配置含非空 `keys.cred_secret`，重复 `--init` 不变。
- [x] 2.5 `internal/fileworker/rpcserver/`：实现四个凭据方法（业务失败 `ok=false`；`GetCredential` 写系统日志并计数；`ListCredentials` 仅元数据）；`GetStatus` 的 `features` 自述 `cred_store_v1` 并与实现做启动期一致性校验。验证：grpcurl/单测调用四方法，旧断言（UNIMPLEMENTED 语义）由 conformance 覆盖。
- [x] 2.6 `internal/fileworker/transfer/`：`GrantTransfer` 与 `GrantOperatorAccess` 对 `bucket=cred` 一律拒绝（可读错误）。验证：单测覆盖两个入口的 cred 拒绝分支。

## 3. 监听器拆除

- [x] 3.1 删除 `internal/httpworker/lateral/credential.go` 及其在 rpcserver/装配处的挂接；`meta_json.features` 不再上报 `lateral_cred_v1`。验证：`go build ./...` 通过，grep `lateral_cred_v1` 在 internal/ 下无命中。

## 4. master 编排

- [x] 4.1 `internal/master/api/`：新增 `cred.go` 三个 handler（`CredList`/`CredPut`/`CredDel`，请求体选文件节点，`CallFile` 通道，UNIMPLEMENTED 降级提示「文件节点未升级」；平移 `lateral_exec.go` 的 `LateralCredList/Put/Del` 并删除原三 handler）。验证：`go test ./internal/master/...` 通过。
- [x] 4.2 `internal/master/console.go`：注册 `POST /api/v1/c2/cred/{list,put,del}`（list=`host:view`，put/del=`host:danger`，挂 `tokens.Middleware` 分组），移除 `/c2/lateral/cred/*` 三路由。验证：`AuditPermRoutes` 启动自检通过；curl 旧路由 404、新路由 401/200 符合预期。
- [x] 4.3 `internal/master/api/lateral_exec.go`：`lateralExecCredSegment` 的 cred_ref 分支改为向 `ResolveFile(请求的 fileworker)` 调 `GetCredential`；预检补两条 fail-closed（所选节点 `cred_store_v1` 特征、凭据 kind=pw），拒绝话术可读且不写离线原因。验证：单测覆盖「未声明特征拒绝」「kind 非 pw 拒绝」「解析成功拼段」三分支。
- [x] 4.4 审计动作常量 `cred_put` / `cred_del`（`pkg/model`），lateral_exec 审计 content 追加凭据 id（不含明文）。验证：集成测试断言审计行字段。
- [x] 4.5 master 侧 `GetCredential` 明文零落点复查：响应不进日志、不进 `mcp_approval` 明文字段、编排结束即弃。验证：grep 新代码路径无对 secret 的持久化调用；单测断言日志不含 secret。

## 5. 前端

- [x] 5.1 `web-client/src/views/file/index.vue`：桶 radio 加「凭据本」，右侧凭据本面板（元数据表格 + 新增/替换弹窗按 kind 切换输入 + 删除二次确认 + 未声明 `cred_store_v1` 的降级提示），无下载/上传/批量入口。验证：`npm run lint && npm run test`；DOM 断言面板渲染与 kind 切换。
- [x] 5.2 `web-client/src/components/LateralDialog.vue`：凭据本数据源切到所选文件节点（`/c2/cred/list`），特征门槛换 `cred_store_v1`，kind 非 pw 条目标注「暂不支持投递消费」。验证：组件测试断言降级与标注逻辑。
- [x] 5.3 api 封装与权限过滤（`hasPerm` 按 `host:view`/`host:danger` 控制入口）。验证：无权限角色不显示新增/删除按钮（组件测试）。

## 6. MCP

- [x] 6.1 `internal/master/api/`：注册 `file.cred.{list,put,del}`（safe/dangerous/dangerous，`RequiredKinds: [file]`，put 的 secret 按凭证类掩码进审批快照），移除 `host.lateral.cred.*` 三工具；更新 `testdata/mcp_tools_list.snapshot.json` 与 `docs/mcp-tools.md`。验证：工具数 111 不变，`go test ./internal/master/...` 快照比对通过。

## 7. 文档与规格同步

- [x] 7.1 `CLAUDE.md`：FileWorkerService 方法数与可选数、六桶→七桶（含 cred 语义与数据面拒绝）、fileworker 配置段加 `keys.cred_secret`、MCP 工具清单换 `file.cred.*`、监听器凭据本相关段落删除、`/c2/cred/*` 路由入表。验证：grep CLAUDE.md 无 `lateral_cred_v1`、`/c2/lateral/cred`。
- [x] 7.2 `openspec/specs/` 无需手改（归档时由 delta 合并）。验证：`openspec validate --all` 全绿。

## 8. 质量门禁

- [x] 8.1 主仓 `go test ./...` 与 `cd sdk && make check` 全绿。验证：命令退出码 0。
- [x] 8.2 前端 `npm run lint && npm run test`，涉及表单交互跑 `npm run test:e2e`。验证：命令退出码 0。

## 9. 实机验收 runbook（交外部 AI agent 执行）

前置：六节点本地联调布局 `/tmp/xt-run`（各节点独立目录 + start-all.sh）；后门有 180 秒反沙箱延时，等待上线要留足；准备一台在线 Windows 父级主机与（如可行）第二台监听器。逐项执行并记录，验收记录落 `docs/verification-2026-11-28-credential-store.md`、截图存 `docs/verification-artifacts/2026-11-28-credential-store/`。

> **2026-11-28 执行结果**：9.1–9.13 全部通过。9.10 首轮发现 MCP 审批重放缺陷，已按「凭证参数只存 master 内存 + 批准时补齐 + 重启 fail-closed」修复并复验（`c2943fe`）；9.13 的 pty 能力声明竞态已修复（`5e0324d`），`go test ./...` 实机全绿。详见验收记录 §1 与 §3。

- [x] 9.1 **构建升级**：`./build.sh backend master file` 重编 master+fileworker，重启两进程；master 前端对文件节点点一次**探活**，确认台账 `features` 出现 `cred_store_v1`。验证：节点详情或台账可见特征。
- [x] 9.2 **桶落地**：文件管理页选该节点出现「凭据本」Tab；`ls /tmp/xt-run/fileworker/data/` 有 `cred/`（0700）。验证：目录存在且权限正确。
- [x] 9.3 **录入三类**：面板依次录入 `pw`（用户名+口令+备注）、`hash`、`sshkey`（多行 PEM）各一条；每条响应只回 id，列表显示元数据且**无任何明文**。验证：界面核对 + 截图。
- [x] 9.4 **落库核验**：`sqlite3 fileworker.db` 查 `file_cred`——无密文列；`data/cred/<id>` 内容为 hex 密文（非 PEM/明文）、权限 0600；配置 `keys.cred_secret` 非空。验证：命令输出核对。
- [x] 9.5 **数据面拒绝**：构造对 cred 桶的 `GrantTransfer` 与 `GrantOperatorAccess` 申请（grpcurl 或经 master 文件下载入口指向 cred 对象）→ 均被拒、错误可读。验证：两侧拒绝记录。
- [x] 9.6 **0xB8 引用消费**：横向面板对 Windows 父级 psexec 投递、凭据选凭据本 pw 条目 → 受理成功、叶子以 SYSTEM 上线；主机任务日志 0xB8 `task_content` 的 cred 段为 `***`；fileworker 系统日志出现 Get 记录（id+操作员），列表 use_count +1、最近使用更新。验证：任务日志 + 系统日志 + 列表三处核对。
- [x] 9.7 **跨监听器复用**：换第二台监听器的父级，用**同一凭据 id** 再投一次 → 成功。验证：投递台账两条成功记录引用同一 id。（无第二监听器时标注「未验」并说明）
- [x] 9.8 **kind 门控**：引用 hash/sshkey 条目投递 → master 明确报「该凭据类型暂不支持投递消费」，不下发任务。验证：接口响应 + 无新任务日志。
- [x] 9.9 **降级**：文件节点换回旧版二进制重启（不探活）→ 凭据本操作与 cred_ref 消费均提示「文件节点未升级」；台账 `last_error` **不写**、在线状态不变。验证：台账与界面核对。
- [x] 9.10 **MCP**：`tools/list` 含 `file.cred.*` 且不含 `host.lateral.cred.*`；`file.cred.list` 正常；`file.cred.put` 返回 `approval_id` → `#/mcp` 批准后执行成功，审批详情中 secret 掩码。验证：MCP 会话记录 + 审批页截图。
  - **首轮未通过（2026-11-28）**：工具目录、list、拦截与掩码均符合预期，但批准后按 `args_exec_json` 重放时 secret 已是 `<已掩码>`，实际落库的是占位符。
  - **已修复并复验（提交 `c2943fe`，方案 A）**：审批表仍只存掩码，凭证类真实值只存 master 进程内存（按 approval_id 索引，拒绝/超时/执行后清除，TTL 清理）；批准时补齐后忠实重放；master 重启导致内存值缺失时 fail-closed 不执行。实机复验：批准后写入的 secret 摘要与真实值一致；重启后批准返回「凭据明文已随 master 重启丢失，未执行」；`go test ./internal/master/mcp/` 含 4 个新用例全绿。
- [x] 9.11 **审计与泄密扫描**：`user_opt_log` 出现 `cred_put`/`cred_del`（content 只有 id/用户名/节点名）；对 master.db、fileworker.db、两级日志 grep 录入口令/PEM 正文 → 0 命中。验证：grep 结果为空。
- [x] 9.12 **旧入口下线**：`POST /api/v1/c2/lateral/cred/list` 返回 404；LateralDialog 无监听器凭据本子面板。验证：curl + 界面核对。
  - **备注**：控制面未匹配路由返回 HTTP 200 + 拦截伪装页（全平台既有约定），语义上旧入口已不可用；新 `/c2/cred/*` 正常。
- [x] 9.13 **回归门禁**：`go test ./...`、`cd sdk && make check`、`cd web-client && npm run lint && npm run test`、`openspec validate --all` 全绿。验证：四个命令退出码 0。
  - **首轮部分通过（2026-11-28）**：SDK、前端、openspec 三门绿；`go test ./...` 仅 `internal/ptyworker/pty` 的两个 CipherV3 能力帧测试失败——该目录本次零改动，10 次复跑 7 过 3 挂，属既有竞态 flaky。
  - **已修复并复验（提交 `5e0324d`）**：后门侧连接建立后设 300ms 能力探测窗口，操作员首帧等格式定稿后再加密下发，消除「声明尚未应用就按旧格式发首帧」的竞态。实机 `go test ./...` 退出码 0（59 包全绿），pty 包 `-count=30` / `-count=10` 复跑全过，本机 `-race` 通过。

## Workflow follow-up

- **当前状态（2026-11-28）**：9.1–9.13 全部通过。9.10（MCP 审批重放）由 `c2943fe` 修复，9.13（pty 能力声明竞态）由 `5e0324d` 修复；`go test ./...`、SDK、前端、openspec 四项门禁在实机全绿。**可以归档**。
- 归档：执行 `/opsx:archive "2026-11-28-credential-store"`（CLI 归档会合并 delta 回基线规格；归档后 grep 基线确认 `lateral_cred_v1`、`/c2/lateral/cred`、`六个固定逻辑分区` 旧标识无残留）。
- 发布说明补一句：文件节点升级后需**探活一次**刷新 `features`，否则凭据本面板与 0xB8 凭据引用按未升级降级。
