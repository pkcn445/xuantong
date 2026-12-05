# Proposal

## Why

凭据资产层（差距分析 `cobalt-strike-gap-analysis.md` P0-1）目前只有 2026-11-27 的横向凭据本：密文落**监听器节点**本地库，只服务本节点的 0xB8 投递编排。凭据因此是监听器的局部资产——同一部署内多台监听器各持一本互不可见，"A 节点存、B 节点用"做不到；fileworker / 控制台凭据视图 / MCP 也消费不到它。不升级的后果：横向作业每换一台监听器就要重录一遍凭据，凭据复用停留在节点级，与 Cobalt Strike「凭据是平台一等数据」的差距（§6）持续存在，且未来任何新消费方（更多投递技术、凭据来源自动化）都得各自再发明一份存储。

本次把凭据本升级为**平台级凭据资产层**：落到文件管理节点（fileworker）作为第七个存储桶（`cred`），凭据密文由持有它的文件节点保管（域分离密钥派生、密文落桶内对象、元数据表无密文列），master 只做资源协调——消费方（0xB8 投递、控制台、MCP）需要凭据时由 master 按需拨号文件节点解析，明文只在编排内存经手一次，不落库、不回显。信任模型完全继承既有原则（master 不持密钥材料、目标节点铸发/保管凭据、审计+脱敏+审批三件套），只是把"持有方"从监听器换成文件节点——文件节点本就是平台全部二进制资产的归属地，凭据作为资产落这里是同一组织逻辑的自然延伸。

## What Changes

- **fileworker 新增第七个存储桶 `cred`（BREAKING，桶集合变更）**：一条凭据 = 一个桶内对象（AES-256-GCM 密文，hex(nonce‖ct)）+ 一行元数据（新表 `file_cred`，**无任何密文列**）；加密密钥由新配置项 `keys.cred_secret`（32 字节随机，首启生成、绝不轮换）经域分离派生，信息域 `xt-cred/v1/store-key`。
- **凭据类型支持 pw / hash / sshkey 三类**（v1 消费方仅 pw：0xB8 引用非 pw 条目以业务失败拒绝）。
- **FileWorkerService 新增四个可选方法（proto additive）**：`PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential`；规范标识 `file/v3` 不变，能力探测走新特征 `cred_store_v1`（`FileMeta.Features` 自述，先例 `cred_handshake_v1`）；旧文件节点回 `UNIMPLEMENTED`，master 降级提示不写离线原因。
- **cred 桶对一切数据面凭证一律拒绝**：`GrantTransfer` 与 `GrantOperatorAccess` 遇 `bucket=cred` 拒绝签发——被控端与操作员数据面永远摸不到凭据，唯一读写路径是上述控制面 RPC。
- **master 资源协调下发**：新路由 `POST /api/v1/c2/cred/{list,put,del}`（list 需 `host:view`，put/del 需 `host:danger`，请求体选文件节点，模式对齐 `/c2/inject`）；0xB8 的 `cred_ref` 解析从"父级所属监听器"切换为"请求所选文件节点"（`GetCredential` 内存态解析，脱敏链路零改动）；任何监听器的父级都能引用同一本——凭据跨监听器复用。
- **监听器凭据本整体下线（BREAKING）**：`ListenerWorkerService` 的四个 lateral-cred 可选方法、`sdk/listenerworker.LateralCredentialProvider`、特征 `lateral_cred_v1`、master 旧路由 `/c2/lateral/cred/*` 全部移除；`lateral_credential` 表退出监听器迁移清单（存量数据留在库文件里不动）。存量凭据需**人工重录一次**（master 拿不到监听器密文，无法自动迁移——这是信任模型的特性）。
- **控制台**：文件管理页新增「凭据本」桶面板（元数据列表 + 按 kind 切换的新增/替换/删除，明文永不回显）；横向投递对话框的凭据本选取数据源从监听器切到所选文件节点，特征门槛换 `cred_store_v1`。
- **MCP**：新工具 `file.cred.{list,put,del}`（list=safe，put/del=dangerous 走审批，`RequiredKinds: [file]`）替换 `host.lateral.cred.*` 三工具（工具总数 111 不变）；审批快照中 secret 按凭证类掩码。
- **审计**：新动作 `cred_put` / `cred_del`（只记 id、username、节点名、操作人）；`GetCredential` 在文件节点写系统日志并累计 use_count / last_used_at。

**零后门改动**：不新增任务类型、不动路由下标、不动 RAPI、不动控制面 API——Beacons 四棵模板树与 0xB8 内容格式均不变，不触发「proto + rpc-spec + Beacons」三处同步中的模板树部分；proto 变更只需同步 `docs/rpc-spec.md` 与 `sdk/spec/`。

## Capabilities

### New Capabilities

- `credential-store`: 文件节点凭据本（平台级凭据资产层）——`cred` 桶的存储模型与加密、凭据类型与校验、桶对数据面凭证的拒绝、控制台与消费边界（路由/权限/审计/明文红线/内存态消费）、监听器凭据本退役。

### Modified Capabilities

- `object-storage`: 桶集合六 → 七（`cred` 加入合法分区与落盘子目录）、元数据模型新增 `file_cred` 表（无密文列，密文在桶内对象）、分区用量汇总覆盖第七桶、操作员直传权限矩阵增加 cred 一律拒绝条目。
- `file-transfer`: 被控端拉取桶白名单与操作员直传双端复核矩阵均补「cred 桶拒绝一切数据面凭证」。
- `lateral-movement`: 一键投递编排的预检增加凭据引用项（文件节点 `cred_store_v1` 特征与 kind=pw 校验，fail-closed）。
- `console-webui`: 文件管理页新增凭据本桶面板；横向面板的凭据本数据源与降级门槛切换到文件节点。
- `mcp-service`: 凭据本 MCP 工具由 `host.lateral.cred.*` 换为 `file.cred.*`（风险档与审批语义不变）。
- `rpc-contract`: 移除监听器侧凭据本两个 requirement（四可选方法与消息形状）；新增 FileWorkerService 侧镜像 requirement。
- `lateral-credential`: 全部 requirement REMOVED（能力退役，由 `credential-store` 接管；存量监听器凭据本条目人工重录）。

## Impact

- **协议面（控制面 RPC，additive + 移除）**：`sdk/proto/fileworker.proto`（+4 方法与消息）、`sdk/proto/listenerworker.proto`（-4 方法与消息）；`docs/rpc-spec.md` 同步修订；`sdk/spec/` 契约同步——`cd sdk && make spec` 重生成 `rpc-manifest.json`（5 服务 49 方法/10 可选 → 53 方法/14 可选）、`sdk/CHANGELOG.md`、`sdk/conformance` 与 `sdk/cmd/workercheck` 可选方法清单、`sdk/spec/rpc/{fileworker,listenerworker}.md`。**Beacons 后门模板树零改动**（不新增任务类型、不动桶权限的既有六桶数据面语义——cred 桶是纯控制面新增分区，数据面不挂载）；`pkg/taskredact` 零改动（0xB8 cred 段掩码规则已覆盖）。
- **fileworker**：`internal/fileworker/storage/driver.go`（桶清单）、本地驱动（`data/cred/` 预创建与 0600/0700 收紧）、`internal/fileworker/meta/` 与 `pkg/model/`（`file_cred` 表，注册进 `ResourceModels`）、`internal/fileworker/transfer/`（cred 桶凭证拒绝）、`internal/fileworker/rpcserver/`（4 方法实现）、`internal/fileworker/localcfg/`（`keys.cred_secret` 生成与校验）。
- **监听器**：`internal/httpworker/lateral/credential.go` 与 `LateralCredentialProvider` 装配删除；`sdk/listenerworker` 接口与 `FeatureLateralCredV1` 删除；`sdk/workersdk/capability.go` 监听器能力清单去掉凭据项、文件节点清单加 `cred.*` 操作与特征。
- **master**：`internal/master/api/`（新 `cred.go` 三 handler，平移 `lateral_exec.go` 的 `LateralCredList/Put/Del`；`lateralExecCredSegment` 切换解析来源）、`internal/master/console.go`（路由注册）、`internal/master/api/mcp_tools_*.go` 与 `testdata/mcp_tools_list.snapshot.json`、审计动作常量。
- **前端**：`web-client/src/views/file/index.vue`（凭据本桶 Tab 与面板）、`web-client/src/components/LateralDialog.vue`（数据源切换）、api 封装与权限过滤；`npm run lint && npm run test`（涉及表单交互加跑 `test:e2e`）。
- **文档**：`CLAUDE.md`（FileWorkerService 方法数、六桶→七桶、fileworker 配置段 `keys.cred_secret`、MCP 工具清单、监听器凭据本段落移除）、`docs/mcp-tools.md`、`docs/rpc-spec.md`、`sdk/CHANGELOG.md`。
- **升级顺序**：先升 fileworker（旧 master 不调用新方法，无感）→ 再升 master（对旧文件节点 fail-closed 降级提示）→ 探活一次刷新 `features`；存量监听器凭据本条目人工重录；`--regen-key` 不影响凭据本（`keys.cred_secret` 独立），但删除节点数据目录会连凭据本一起删（与对象存储同语义）。
