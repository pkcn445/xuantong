# Tasks

> **实施状态（2026-11-27）**：协议/SDK 契约、凭据本（节点+master）、投递编排与后台管线、
> 0xB8/0xB9 后门模板（四棵树编译通过、parity 通过）、脱敏与摘要、控制台与 MCP、
> 前端（组件测试 132 项 + e2e 24 项）、文档同步均已完成；后端 go build/vet/test、
> `cd sdk && make check`、`openspec validate --all` 全绿。
> **实机验证（2026-11-27 补验完成）**：7.5 Linux ssh 全链路在测试 VM
> （`192.168.178.155`）跑通；3.3/3.4/7.6 Windows psexec 与令牌线程在本机 Windows
> 实机跑通。补验中发现并修复 5 个实机缺陷（见文末「实机验证记录」），四棵树已重新
> 编译并重新跑通 parity/单测。
>
> 实施按里程碑推进：M1 投递自动化（§1–§5、§7）、M2 凭据本（§2、§4.5、§5.2）、
> M3 令牌操纵（§3.4、§4.6、§5.3）。每项都要能独立验证。

## 1. 协议与 SDK 契约

- [x] 1.1 同步更新 proto：`sdk/proto/listenerworker.proto` 新增 `LateralExecOptions` 消息（remote_name/cleanup/self_delete/ssh_port/credential_kind）与 `CreateLateralLinkReq.exec_options`（字段 19，additive）、`CreateLateralLinkRsp.temp_object_key`（字段 13，additive）；新增 `PutLateralCredentialReq`/`CredentialAck`/`ListLateralCredentialsReq`/`LateralCredentialMsg`/`LateralCredentialList`/`GetLateralCredentialReq`/`LateralCredentialSecretRsp`/`DelLateralCredentialReq` 消息与四个可选方法，全部请求带 `operator`。验证：`cd sdk && go build ./...` 与 protoc 生成无冲突、字段号无占用。
- [x] 1.2 同步更新清单与 SDK 规范：`cd sdk && make spec` 重生成 `rpc-manifest.json`（四方法 `optional: true`）；`sdk/spec/lateral-movement.md` 增「投递自动化」章节（technique 矩阵、0xB8 格式、清理语义、temp 二次推送）；`sdk/spec/` 增凭据本契约；`sdk/spec/rpc/listenerworker.md` 方法表更新；`sdk/CHANGELOG.md` 记录。验证：`cd sdk && make check`。
- [x] 1.3 同步更新 docs/rpc-spec.md：主仓 `docs/rpc-spec.md` 横向章节扩投递编排与凭据 RPC（含明文边界说明），`sdk/docs/rpc-spec.md` 副本同步。验证：人工比对 proto 字段号与文档一致。
- [x] 1.4 `sdk/listenerworker`：新增 `LateralCredentialProvider` 独立可选接口与 `featureBindings` 一致性校验（`lateral_cred_v1` ↔ 四方法），未实现回 `UNIMPLEMENTED`；`sdk/workersdk/meta.go` 新增 `FeatureLateralCredV1`。验证：`cd sdk && go test ./listenerworker/ -run 'TestOptional|TestFeature'`。
- [x] 1.5 `sdk/conformance` 与 `sdk/cmd/workercheck`：四方法列可选；声明 `lateral_cred_v1` 的节点必须方法齐全且 `ListLateralCredentials` 可调。验证：`cd sdk && go test ./conformance/...`。

## 2. 节点侧：凭据本与二次推送（http_bind_worker）

- [x] 2.1 `pkg/model/lateral.go`：新增 `LateralCredential` 表（id/username/kind/secret_cipher/remark/created_by/created_at/last_used_at/use_count，无明文列）加入 `EndpointModels()`。验证：`go test ./pkg/model/` + 启动 AutoMigrate 后 sqlite3 见表。
- [x] 2.2 `internal/httpworker/lateral/credential.go`：HKDF 域分离派生凭据密钥（`xt-lateral/v1/cred-key`）、AES-256-GCM 加解密、Put/Get/List/Del 与读取审计（系统日志只记 id）、use 计数；单测覆盖加解密往返与域分离（凭据密钥 != link/relay key）。验证：`go test ./internal/httpworker/lateral/ -run TestCredential`。
- [x] 2.3 `internal/httpworker/rpcserver/server.go`：实现四个凭据 RPC（业务失败 `ok=false`、`GetLateralCredential` 读取留痕）；`GetStatus` 按实现声明 `lateral_cred_v1`。验证：`go test ./internal/httpworker/rpcserver/ -run TestLateralCredential`。
- [x] 2.4 `CreateLateralLink` 投递扩展：technique 非 manual 时校验平台矩阵与 exec_options，把叶子字节二次推送 temp 桶 `vb-lateral-<link_id>`（用 master 下发的 temp 推送凭据），响应带 `temp_object_key`；任一推送失败按既有回滚撤销链路。验证：`go test ./internal/httpworker/rpcserver/ -run TestCreateLateralExec`（伪 Builder + 本地 fileworker 测试桩）。

## 3. 后门模板（四棵树）

- [x] 3.1 同步更新 Beacons 模板之 vendor：两棵 Linux 树（`beacons/http/Linux`、`beacons/http/ShellCode/Linux`）按离线流程新增 `golang.org/x/crypto/ssh` 及其依赖 vendor（`go mod vendor -o` + diff 预检后落盘），go.mod 相应更新。验证：两棵树 `go build -mod=vendor ./...` 通过且 `GOOS=windows` 树不受影响。
- [x] 3.2 `core/lateralexec.go`（四棵树）：0xB8 解析与校验、`link_id` 去重、`HttpPullToMemory` 拉取（上限 128 MiB）与 sha256 校验、总超时 300 秒、多行结果（不含凭据原文）；Linux 部分 ssh 技术（连接、stdin 写文件、chmod、setsid 脱离启动、断开）。验证：`go test ./internal/httpworker/builder/ -run TestLateralExec`（内容解析单测）+ Linux 树本地手工 ssh 到测试容器。
- [x] 3.3 Windows 部分 psexec 技术：`WNetAddConnection2W`（mpr.dll LazyDLL，支持显式口令与当前令牌两种形态）、写 `ADMIN$`、`OpenSCManagerW/CreateServiceW/StartServiceW/DeleteServiceW`、失败逐级回滚、Win32 错误可读化；`token:` 形态经令牌线程派发。验证：Windows 实机（`\\127.0.0.1\ADMIN$` 会话 → 写载荷 → 建服务 → 启动 RUNNING → 标记删除 → 回滚文案逐条核对，见文末记录）。
- [x] 3.4 `core/token.go`（Windows 树）：`runtime.LockOSThread` 令牌线程 + `runAsToken` 闭包派发（带超时、禁止嵌套提交）、0xB9 四子动作（steal/make/revert/status）、单一活跃模拟槽；Linux 树 `core/token.go` 为明确「不支持该功能」分支。验证：单测 + Windows 实机（steal 跨进程窃取、make、status、revert、槽位替换与错误文案，见文末记录）。
- [x] 3.5 `core/send.go` 分派 0xB8/0xB9（`runTask` 协程包裹）与 caps 声明（Windows 树 `lateral_exec_psexec_v1`+`token_ops_v1`，Linux 树 `lateral_exec_ssh_v1`）；`config/conf.go` 增 `LATERAL.SelfDelete`；builder `LateralOptions` 增 SelfDelete 并在 technique=ssh 时置真。验证：`go test ./internal/httpworker/builder/ -run 'TestBeaconParity|TestTaskTypes'`。
- [x] 3.6 parity 与一致性测试：`beacon_parity_test.go` 登记新文件；Linux 两树 `lateralexec.go`/`token.go` 逐字节一致、Windows 两树同（平台内一致，跨平台按既有差异约定）。验证：`go test ./internal/httpworker/builder/ -run TestBeaconParity`。

## 4. master 编排与脱敏

- [x] 4.1 `pkg/taskredact`：0xB8 第 4 段（cred）与第 7 段（pull_credential）、0xB9 make 口令段的 `StripCredentials`/`ForDisplay` 掩码；单测断言掩码与段落保全。验证：`go test ./pkg/taskredact/ -run TestLateralExec`。
- [x] 4.2 `internal/master/api/tasksummary.go`：0xB8/0xB9 摘要（技术/目标/落点/link_id；子动作/PID/用户名），不含凭据。验证：`go test ./internal/master/api/ -run TestTaskSummary`。
- [x] 4.3 `internal/master/api/lateral.go` 新增 `LateralExec`：预检矩阵（父级在线、caps、平台、transport 配对、深度上限）、铸 trojan+temp 双推送凭据（复用 inject 模式）、`CreateLateralLink`（technique+exec_options）、temp 对象 PULL 凭据、拼装 0xB8 下发、同步返回受理；后台管线轮询结果，成功且 auto_start 自动 `LateralStart`，终态写审计 `lateral_exec`；credref 先经 `GetLateralCredential` 内存解析。验证：`go test ./internal/master/api/ -run TestLateralExec`（伪 Registry/Listener 桩）。
- [x] 4.4 `internal/master/console.go`：注册 `POST /c2/lateral/exec`（`host:danger`）与 `/c2/lateral/cred/{list,put,del}`（list=`host:view`，put/del=`host:danger`）；审计常量 `lateral_exec`/`lateral_cred_put`/`lateral_cred_del`。验证：`go test ./internal/master/ -run TestAuditPermRoutes`。
- [x] 4.5 `internal/master/api/lateral.go` 凭据本代理：list/put/del 转发所选监听器节点（`CallListenerOptional` 降级），put 响应只回 id 不回显明文。验证：`go test ./internal/master/api/ -run TestLateralCred`。
- [x] 4.6 令牌任务路由：`POST /c2/token/{steal,make,revert,status}`（`host:op`），make 口令 base64 拼装、审计 `token_steal/make/revert`；只向 `caps` 含 `token_ops_v1` 的在线 Windows 主机下发。验证：`go test ./internal/master/api/ -run TestToken`。

## 5. 前端

- [x] 5.1 `LateralDialog.vue`：投递方式选择（manual/psexec/ssh 按父级平台与 caps 过滤）、凭据内联输入（即用即弃提示）或凭据本选取（`lateral_cred_v1` 降级提示）、cleanup/auto_start 选项；创建成功展示受理与 link_id。验证：`cd web-client && npm run lint && npm run test`（组件测试覆盖过滤与降级）。
- [x] 5.2 凭据本管理子面板：按节点列表（id/用户名/备注/创建人/最近使用）、新增（不回显明文）、删除。验证：Vitest 组件测试。
- [x] 5.3 令牌操作入口：主机详情（Windows、`token_ops_v1`）的 make/revert/status 表单与进程浏览器行内 steal。验证：组件测试 + `npm run test:e2e`（API 夹具）。
- [x] 5.4 任务日志 0xB8/0xB9 展示：摘要行 + 掩码段渲染（复用现有 0xB6 展示通路）。验证：组件测试断言 `***` 掩码。

## 6. MCP

- [x] 6.1 `internal/master/api/mcp_tools_lateral.go`：`host.lateral.exec`（dangerous，走审批）与 `host.lateral.cred.{list,put,del}`（put/del dangerous）；参数 schema、执行器复用 4.3/4.5 handler；返回不含明文/凭据。验证：`go test ./internal/master/api/ -run TestMCPLateral`。
- [x] 6.2 `host.token.{steal,make,revert,status}`（normal 档）；make 参数在审批快照与统计中掩码。验证：`go test ./internal/master/api/ -run TestMCPToken`。
- [x] 6.3 `docs/mcp-tools.md`：新工具与路由映射同步。验证：与 catalog.go 工具数一致。

## 7. 文档、门禁与实机验证

- [x] 7.1 `CLAUDE.md`：任务表增 0xB8/0xB9、横向段落补投递/凭据本/令牌、发布说明（升级顺序与 node_secret 轮换后果）；`docs/architecture.md` 相应段落。验证：人工复核。
- [x] 7.2 后端门禁：`go build ./... && go vet ./... && go test ./internal/... ./pkg/...` 全绿；`cd sdk && make check`。验证：命令输出。
- [x] 7.3 前端门禁：`cd web-client && npm run lint && npm run test && npm run test:e2e`。验证：命令输出。
- [x] 7.4 `openspec validate --all` 通过（仅允许既有长度告警）。验证：命令输出。
- [x] 7.5 实机 Linux ssh 全链路：测试 VM（`192.168.178.155`）起监听器节点，Linux 父级对 Linux 目标一键投递（ssh 技术、凭据本引用、auto_start），验证内网主机上线、0xA1 执行、撤销清理。验证：节点日志 + master 主机列表/任务日志（0xB8 拉取校验 8,012,039 字节 → 落地脱离启动 → 自动 0xB6 → 子主机上线 → 0xA1 root@dev → 撤销 closed；叶子自删生效）。
- [x] 7.6 实机 Windows psexec：Windows 测试机验证 ADMIN$ 拷贝、服务创建/启动/删除、`token:` 形态走令牌线程、失败回滚文案。验证：`\\127.0.0.1\ADMIN$` 会话 / 写载荷 / 服务 RUNNING / 标记删除 / 映像锁尽力删除文案，失败路径（1053、1073）逐级回滚，自动 0xB6 后子主机以 SYSTEM 上线并可执行 0xA1。
- [x] 7.7 安全回归：0xB8/0xB9 落库与展示掩码；凭据本列表/日志/审批无明文；`token:` 无模拟时明确失败；旧后门 0xB8/0xB9 降级；未声明 `lateral_cred_v1` 的节点控制台降级提示。验证：单测 + 手工抓取响应。

## 实机验证记录（2026-11-27 补验）

**环境**：Linux 测试 VM `192.168.178.155`（Ubuntu 26.04，master + 五类节点以 systemd / start.sh 运行，
Go 1.27.4 + CGO）；Windows 11 专业版 26200 本机（High 令牌，Defender 实时防护关闭）。
master/http_bind_worker 用当前 HEAD 源码在 VM 上重建后部署，后门模板树同步。

**7.5 Linux ssh 全链路（PASS）**
凭据本写入/列举（无明文、use_count 递增）→ `POST /c2/lateral/exec`（ssh/tcp/bind、cred_ref、
auto_start）→ 父级 0xB8：temp 对象拉取 + sha256 校验通过（8,012,039 字节）→ ssh 写入
`/tmp/xtleaf75f`、chmod、setsid 脱离启动 → 叶子启动即自删（`ls` 确认文件已消失）→ 自动 0xB6 →
子主机 `0b90b7a1…` 上线 → 0xA1 回显 `uid=0(root)` / `ls: cannot access '/tmp/xtleaf75f'` →
撤销链路 state=closed → 清理主机/链路/凭据。

**3.3 / 7.6 Windows psexec（PASS）**
0xB9 make（Administrator/netonly）→ `POST /c2/lateral/exec`（psexec/smb/bind、credential.kind=token）
→ 父级 0xB8：拉取校验 8,308,224 字节 → `已建立 ADMIN$ 会话` → `已写入载荷 \\127.0.0.1\ADMIN$\xtleaf82.exe`
→ `已创建服务 svc_xtleaf82` → `服务已启动`（SCM 收到 RUNNING）→ `服务已标记删除` →
`载荷文件清理：尽力删除失败（映像锁，运行期常态）` → `待启动（0xB6）` → master 自动下发 0xB6
（任务结果 `横向链路中继已启动`）→ 子主机 `df5a261e…` 以 `WORKGROUP\DESKTOP-1AM242Q$`（SYSTEM）
上线 → 0xA1 回显 `nt authority\system`。失败路径同样验证：服务未做 SCM 握手时的 1053 回滚、
同名服务 marked-for-deletion 的 1073 回滚文案。

**3.4 令牌线程（PASS）**
status（无模拟）→ make（错误口令：NEW_CREDENTIALS 不在登录时校验，网络使用才失败，已记录语义）→
make(Administrator) → status（`Administrator（make/netonly）`）→ steal（提权 watcher PID，
`已窃取并模拟 PID 18464 的令牌（前一个模拟已替换）`）→ status（`PID 18464 的令牌（steal）`）→
revert → status（`进程自身（无模拟）`）→ 再次 make 供 psexec 使用。单一槽位替换与身份文案符合设计。

**补验中发现并修复的实机缺陷（均已回归）**
1. `core/lateralexec.go`（两棵 Linux 树）：0xB8 把 temp 桶里的**原始二进制**当 hex 文本解码，
   父级报「非法 hex 字符」。改为按原始字节拉取 + 直接 sha256 校验（与「同一份字节」的 spec 一致）。
2. `core/lateralexec.go`（两棵 Linux 树）：ssh 启动命令 `A && B &` 的后台子 shell 持有会话
   stdout/stderr，SSH 通道不 EOF、0xB8 结果永远发不回去。改为整组重定向到 /dev/null，并在
   `lateralSSHRun` 里按 300 秒总超时强制关闭会话。
3. `Linux/main.go` + `core/lateralexec.go`：`LATERAL.SelfDelete` 只有配置字段、没有任何消费方，
   叶子落地文件不自删。补 `SelfDeleteBinary()` 并在 `main` 启动即调用（普通载荷 no-op）。
4. `Windows/core/service.go`（新增）+ `Windows/main.go`：后门被 psexec 写成 Windows 服务后不做
   SCM 握手，`StartService` 30 秒超时（1053）并杀进程。补最小 `StartServiceCtrlDispatcher`
   握手（上报 RUNNING、主循环放协程），投递侧与载荷侧统一服务名常量。
5. `Windows/core/token.go`：`LogonUser(LOGON32_LOGON_NEW_CREDENTIALS)` 传了
   `LOGON32_PROVIDER_DEFAULT`，LSA 回 1367「invalid logon type」。改为该登录类型用
   `LOGON32_PROVIDER_WINNT50`。
6. `internal/master/api/lateral_exec.go`：成功判定用「结果含『失败』」否决，psexec 成功时的
   「载荷文件清理：尽力删除失败（映像锁）」会被误判为失败、吞掉自动 0xB6。改为只认成功标记
   「待启动（0xB6）」（失败路径不会走到该行）。

**门禁**：`go build ./...` / `go vet ./...` 通过；`go test ./internal/... ./pkg/...` 中与本次改动
相关的包全绿（含新增的 parity 断言与成功判定单测）。本机 Windows 检出（`core.autocrlf=true`）
另有 5 个环境性失败（BOF 模板 CRLF 对比、WAL 文件锁、ETag 时间戳粒度等），与本次改动无关，
Linux 侧（7.2）此前已全绿。`openspec validate --all`：38 passed / 0 failed（仅既有长度告警）。
