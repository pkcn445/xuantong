# Proposal

## Why

`xt-lateral/v1` 只解决了「链路」：叶子载荷编译、0xB6/0xB7 字节泵中继、链路台账都已落地，但 `technique=manual`——把叶子送到目标机并执行仍靠操作员手工在父级上跑 psexec/schtasks。差距分析（`cobalt-strike-gap-analysis.md` §10.2）把这列为横向移动的**最大差距**：Cobalt Strike 的 `jump` 是「拿凭据 → 投递 → 起后门」的一键原语，玄同等价物缺位意味着每打一台内网主机都要一次手工多步操作，横向效率无法随主机数扩展。

配套的两块短板让这个缺口无法靠操作员技巧弥补：**凭据无处存放复用**——每次投递都要重输口令，BOF 抓到的凭据也没有消费出口（报告 P0-1）；**父级无法以令牌身份做远程认证**——拿到可窃取的进程令牌时只能干看（报告 §5.2「令牌操纵仅 BOF 内有、无原生任务」）。不做的后果：横向移动停留在「一台一台手工搬」的作业模式，红队闭环里「拿凭据 → 横向 → 再拿凭据」的循环断在前两步。

## What Changes

- **新增任务类型 `0xB8`（LATERAL_EXEC，横向投递）**：master 编排「编译叶子 → 推 temp 桶 → 铸 PULL 凭据 → 父级拉取 → 按技术投递到目标并执行」的一键流程。v1 技术：`psexec`（Windows 父级→Windows 目标，ADMIN$ 拷贝 + SCM 服务，纯 `x/sys/windows` 零新依赖）与 `ssh`（Linux 父级→Linux 目标，口令认证，两棵 Linux 树 vendor 新增 `golang.org/x/crypto/ssh`）。内容格式 `xtle1|<technique>|<target>|<cred>|<dp_addr>|<pull_route>|<pull_credential>|<filename>|<sha256>|<remote_name>|<cleanup>|<link_id>|<extra>`，凭据段 base64。
- **新增 `POST /api/v1/c2/lateral/exec`（`host:danger`）**：同步预检后即回「已受理」，后台管线轮询 0xB8 结果，成功且 `auto_start` 时自动下发 0xB6（复用 inject 的后台编排模式）；失败/超时写审计，链路留 pending 供重试。
- **`CreateLateralLink` additive 扩展**：`technique` 传 `psexec`/`ssh` 时节点把叶子字节**二次推送 temp 桶 `vb-lateral-<link_id>`**（复用 0xB4 的 temp 桶语义：取完即删，不改任何桶权限），响应新增 `temp_object_key`；新增 `LateralExecOptions exec_options` 字段（remote_name/cleanup/self_delete/ssh_port）。
- **新增监听器节点「凭据本」（新能力 `lateral-credential`）**：凭据密文只存节点本地库（节点秘密 HKDF 派生密钥加密，与 link/relay key 域分离），master 只在编排 0xB8 时内存经手一次明文（与 `relay_key` 同一边界）。新表 `lateral_credential`（无明文列）；**独立可选接口 `LateralCredentialProvider`**（Put/List/Get/Del 四方法，不往 `LateralProvider` 上加方法避免破坏第三方实现），SDK 特征 `lateral_cred_v1`。master 路由 `/c2/lateral/cred/{list,put,del}`。
- **新增任务类型 `0xB9`（TOKEN，令牌操纵，新能力 `token-operations`）**：子动作 `steal|<pid>` / `make|<b64(user)>|<b64(pass)>|<logontype>` / `revert` / `status`，仅 Windows 父级（Linux 树明确回报不支持）。后门持有一条 `runtime.LockOSThread` 的专用令牌线程执行模拟与 token 敏感操作（Go 协程跨线程迁移会丢线程级模拟，这是正确性硬约束）。`0xB8` 的 `token:` 凭据形态让 psexec 直接用当前模拟令牌认证——对齐 CS 的 steal-token → jump 作业流。
- **脱敏与审计**：`pkg/taskredact` 增加 0xB8（cred 段、pull_credential 段）与 0xB9 make（口令段）掩码，master 展示与节点落库共用同一张表；审计动作 `lateral_exec` / `lateral_cred_put` / `lateral_cred_del` / `token_steal` / `token_make` / `token_revert`，绝不记口令与凭据。
- **caps 与失败关闭**：Windows 树声明 `lateral_exec_psexec_v1` / `token_ops_v1`，Linux 树声明 `lateral_exec_ssh_v1`；master 对平台矩阵（psexec↔smb↔Windows、ssh↔tcp↔Linux）、父级 caps、凭据形态逐项 fail-closed 预检，旧后门回报「不支持该功能」并继续心跳。
- **前端与 MCP**：LateralDialog 增加「投递方式」（manual / psexec / ssh，按父级 caps 与平台过滤）、凭据输入（即用即弃）或凭据本选取、cleanup 与 auto_start 选项，以及「凭据本」管理子面板；MCP 工具 `host.lateral.exec`、`host.lateral.cred.{list,put,del}`、`host.token.{steal,make,revert,status}`（exec 与 cred put/del 走 dangerous 审批）。

## Capabilities

### New Capabilities

- `lateral-credential`: 监听器节点侧的横向凭据记录——存储模型（密文、节点密钥派生）、CRUD 契约（可选 RPC 与 SDK 特征）、消费边界（仅 0xB8 编排内存经手）、脱敏与审计口径。
- `token-operations`: 后门侧令牌操纵任务 0xB9——子动作语义、令牌线程正确性约束（LockOSThread 派发）、单一活跃模拟槽、平台可用性与降级、与 0xB8 `token:` 凭据形态的配合。

### Modified Capabilities

- `lateral-movement`: 投递自动化需求集——technique 扩展到 `psexec`/`ssh`、0xB8 任务与内容格式、master 一键编排（预检矩阵、temp 桶二次推送、后台管线与 auto_start）、目标侧清理语义与失败回滚。
- `beacon-protocol`: 新增 0xB8/0xB9 任务类型与内容格式；caps 新增 `lateral_exec_psexec_v1` / `lateral_exec_ssh_v1` / `token_ops_v1`；控制面 6 路由、数据面 7 路由、既有任务内容格式不变。
- `rpc-contract`: `CreateLateralLinkReq` 新增 `exec_options`（additive）与响应 `temp_object_key`；`ListenerWorkerService` 新增 4 个凭据可选方法；`rpc-manifest.json` 同步重生成。
- `worker-sdk`: 新增 `LateralCredentialProvider` 可选接口与 `FeatureLateralCredV1` 特征、启动期一致性校验；`sdk/spec/lateral-movement.md` 扩投递章节。
- `console-webui`: 横向面板投递方式与凭据本子面板、0xB8/0xB9 任务日志展示（掩码与摘要）。
- `mcp-service`: 新增 `host.lateral.exec` / `host.lateral.cred.*` / `host.token.*` 工具与风险分档。

## Impact

**受影响的进程**：master（编排路由、后台管线、凭据 CRUD 代理、审计、MCP）、http_bind_worker（`CreateLateralLink` 二次推送、凭据本存储与 4 个 RPC、任务排队）、后门模板四棵树（`core/lateralexec.go`、`core/token.go`、`send.go` 分派与 caps、`config/conf.go` 的 `LATERAL.SelfDelete`）、SDK（proto、可选接口、特征、规范）。pty/nc/proxy/file 四类节点进程代码不变。

**协议三处同步（硬规矩）**：

1. `sdk/proto/listenerworker.proto`：`CreateLateralLinkReq.exec_options` 字段、`CreateLateralLinkRsp.temp_object_key` 字段、`PutLateralCredential` / `ListLateralCredentials` / `GetLateralCredential` / `DelLateralCredential` 四个可选方法与消息；`cd sdk && make spec` 重生成 `rpc-manifest.json`。
2. `docs/rpc-spec.md`：横向章节扩投递编排与凭据 RPC；`sdk/docs/rpc-spec.md` 副本同步。
3. Beacons 四棵模板树（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Linux,Windows}}`）：`core/lateralexec.go`（0xB8 分派与技术实现）、`core/token.go`（0xB9 与令牌线程）、`core/send.go`（分派分支 + caps）、`config/conf.go`（LATERAL.SelfDelete）、builder `LateralOptions` 扩展；parity 测试登记新文件；两棵 Linux 树 vendor `golang.org/x/crypto/ssh`（离线 vendor 流程）。

**其他受影响文件**：`pkg/taskredact`（0xB8/0xB9 掩码 + 测试）、`internal/master/api/tasksummary.go`（摘要）、`internal/master/api/lateral.go` + `console.go`（exec 与 cred 路由）、`internal/master/api/mcp_tools_lateral.go`、`internal/httpworker/lateral/manager.go`（temp 二次推送落账）、`pkg/model`（`lateral_credential` 表）、`sdk/spec/`（规范与 CHANGELOG）、`sdk/conformance` / `sdk/cmd/workercheck`（可选方法覆盖）、`docs/mcp-tools.md`、`CLAUDE.md`（任务表 0xB8/0xB9 与横向段落）。

**权限面**：复用既有权限点（`host:view` / `host:op` / `host:danger`），`pkg/perm` 不变——exec 与 cred put/del 归 `host:danger`，cred list 归 `host:view`，0xB9 任务归 `host:op`。无路由下标、token 位置、桶权限变更。

**向后兼容**：全部为 additive——proto 可选方法与 additive 字段（旧 master 忽略、旧 worker 回 `UNIMPLEMENTED` 且 master 不写离线原因）；0xB8/0xB9 对旧后门是未知任务（回报「不支持该功能」继续心跳）；temp 桶语义不变（`vb-lateral-` 前缀只是新 key 命名约定）；凭据本为全新存储，不迁移任何旧数据。升级顺序：先 master 与 http_bind_worker，再重编译部署带新 caps 的父级后门；SSH 投递要求重新 vendor 的叶子载荷（仅 Linux 树受影响）。
