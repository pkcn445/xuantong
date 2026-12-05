# Proposal

## Why

玄同目前只有「后门 → 监听器节点」的直连控制面，没有「后门 → 后门」的横向链路：

- **内网主机没有出口就打不开**。http_bind_worker 的控制面要求被控端能回连监听器节点的 `:27001`；在只有 SMB / RDP 可达、没有公网或跨段出口的内网里，即使拿到凭据也无法把后门稳定上线。现有 `proxy_worker` 解决的是「外部客户端经代理节点访问内网目标」（端口转发），不是「内网后门把控制面挂到已上线后门身上」。
- **第三方监听器节点没有横向标准**。SDK 明确「监听器与后门之间协议由实现者定义」，但没有任何约束说明横向链路该长什么样：父子关系怎么表达、密钥怎么来、任务怎么过父级、链路断了主机怎么判离线、master 怎么展示。每个实现者都会发明一套，master 无法统一编排，操作员也无法在一个视图里看到「这台内网主机挂在哪台出口主机下」。
- **没有链路台账就没有运维面**。没有 `link_id`、父级/深度/状态，链路断了只能靠后门自己重连；父级被移除后后代主机会变成无声的僵尸记录；任务日志里会出现无法解释的「主机在线但命令不到」。
- **安全边界会失控**。最容易出现的偷懒实现是「父级开一个 SOCKS/端口转发，子后门直接连监听器」或「全部署共享一把链路密钥」；前者把父级变成开放代理，后者一旦一台机器被样本分析就整树失守。平台需要一条明确的标准把「每链路一密、父级只搬字节、失败关闭」写成硬约束。

不做这件事的后果：横向只能靠操作员手工在父级上执行 `psexec`/`schtasks` 再指望目标能出网；第三方节点各写各的，master 的「主机」概念退化成「能出网的主机」，内网资产无法被统一管理。

## What Changes

- **新增 `xt-lateral/v1` 链路标准**：可靠的字节流 + 握手 + AES-256-GCM 帧 + stream 多路复用 + 流控 + 保活/重连。链路密钥 `link_key` 由叶子与监听器节点端到端持有；父级只做字节泵，不解析、不解密、不持有 `link_key`。
- **新增两种传输绑定**：Windows SMB 命名管道（`smb` + `bind` 必需，`reverse` 可选）与跨平台 TCP（`bind` / `reverse` 都必需）；地址、管道 ACL、随机命名、端口分配都有硬约束。
- **新增任务类型 `0xB6`（建立/恢复中继）与 `0xB7`（断开中继）**：由 master 在操作员点「启动链路/断开链路」时下发；内容含中继 WS 地址、per-link `relay_key`、`link_id`、传输/方向/地址与超时。父级 `0xB6` 只做「叶子传输 ⇄ 中继通道」的字节 copy。
- **新增监听器节点可选 RPC**：`CreateLateralLink` / `RevokeLateralLink` / `ListLateralLinks` / `GetLateralTask`。节点负责链路记录与 per-link 密钥派生、编译叶子载荷、推文件节点、维护 `lateral_link` 台账与链路会话；master 只编排，不转发字节、不落密钥。
- **新增 host 链路元数据**：`HostInfoMsg.lateral`（link_id、parent_host_id、root_host_id、depth、transport、direction、parent_addr、state）；主机列表/详情显示「内网」与父子链，父级被移除时后代级联标记 orphaned。
- **新增叶子载荷生成**：监听器节点用既有 Builder 编译「横向载荷」——同一套模板、同一套控制面 6 条路由，只把传输层换成链路；控制面 scheme 与直连同构（`http`/`https`，TLS 在链路内端到端跑），直连回落默认关闭。载荷仍走 `push_grants` 推文件节点，按后门产物权限管理。
- **新增可选数据面中转**：叶子声明 `lateral_relay_v1` 时，文件/插件/终端/代理任务的数据面地址可经 `OPEN(connect)` 由监听器节点代拨；默认关闭、按 `CIDR:port` 白名单放行、只允许任务内容给出的确切目标。不实现该能力的叶子仍可跑纯控制面任务（命令、进程、目录等）。
- **新增 SDK 契约**：`listenerworker.LateralProvider` 可选接口 + `workersdk.FeatureLateralV1`；新增 `sdk/lateral` 链路实现包（TCP 内置、SMB 由 Windows 构建标签提供）、`0xB6/0xB7` 内容编解码（仅供测试/诊断）、`sdk/spec/lateral-movement.md` 规范正文；`rpc-manifest.json`/conformance/workercheck 同步。
- **新增控制台与 MCP 面**：主机详情「横向链路」面板（创建/启动/断开/重新下发）、主机列表「内网」标识；`/c2/lateral/{list,create,start,close,remove}` 五个路由（`host:view` / `host:danger`）；MCP 工具 `host.lateral.*`（create/remove 为 dangerous，走审批）；审计 `lateral_create/start/close/remove`；`0xB6` 的 `relay_key` 在任务日志与展示中掩码。
- **明确 v1 非目标**：不做内置 psexec/WMI/WinRM/SSH 自动投递（`technique=manual`，投递交给操作员已有的文件/命令能力；自动化投递另立 `lateral-exec` 提案）；不做多跳内置实现（协议预留 `OPEN(relay)`，叶子声明 `lateral_multi_hop_v1` 才可由 master 再建下层）；不做 staged/shellcode 横向载荷（叶子必须是完整二进制）。

## Capabilities

### Added Capabilities

- `lateral-movement`：横向链路的角色/归属、SMB/TCP 传输、`xt-lateral/v1` 协议、host 元数据、链路生命周期、父级中继、数据面中转、安全与 master/SDK 编排契约。

### Modified Capabilities

- `beacon-protocol`：新增 `0xB6`/`0xB7` 任务与横向能力标识；控制面 6 路由/数据面 7 路由、`0xA1`–`0xB5` 内容格式不变。
- `rpc-contract`：`ListenerWorkerService` 增加 4 个可选方法；`HostInfoMsg` 增加 additive `lateral` 字段；`WorkerStatus.meta_json.features` 增加 `lateral_v1`。
- `worker-sdk`：监听器 SDK 增加可选 `LateralProvider` 与 `FeatureLateralV1`；新增 `sdk/lateral` 包与 `sdk/spec/lateral-movement.md`；conformance/workercheck 覆盖。
- `console-webui`：主机列表/详情增加横向链路展示与创建/启动/断开/重新下发入口。

## Impact

**受影响的进程**：master（RPC 编排、host 展示、API/MCP/审计）、http_bind_worker（链路会话、中继端点、0xB6/0xB7、叶子载荷编译、链路台账、host 元数据）、后门模板（四棵树新增链路/中继代码与配置）、SDK（proto/接口/`sdk/lateral`/规范/清单）。pty/nc/proxy/file 四类节点进程代码不变；它们只作为叶子数据面中转的目标。

**受影响的协议面**：
- `sdk/proto/listenerworker.proto`：4 个可选方法 + 8 个消息（`CreateLateralLinkReq/Rsp`、`LateralLinkReq`、`ListLateralLinksReq`、`LateralLinkMsg`、`LateralLinkList`、`LateralTaskRsp`、`LateralInfo`）+ `HostInfoMsg.lateral`（字段 20，additive）。
- `sdk/proto/common.proto`：如 `Ack` 无需变更；不新增字段。
- 后门协议：新增任务类型 `0xB6`/`0xB7` 与能力标识 `lateral_parent_v1`/`lateral_leaf_v1`/`lateral_smb_v1`/`lateral_tcp_v1`/`lateral_smb_reverse_v1`/`lateral_relay_v1`/`lateral_multi_hop_v1`；**不改变** `API[6]`/`RAPI[7]` 下标、`0xA1`–`0xB5` 内容、`(host_id, token)` 结果匹配。
- 配置：监听器 `config.json` 新增 additive `lateral` 段（`route` 随机路径、上限、数据面中转白名单）；`--init` 生成，旧配置补默认值并落盘。
- 数据库：http_bind_worker 新增 `lateral_link` 表；`c2_hostinfo` 新增 `lateral_json` 列（AutoMigrate）。
- 规范：`docs/rpc-spec.md`、`docs/mcp-tools.md`、`sdk/spec/*`（含 `rpc-manifest.json`）、`sdk/CHANGELOG.md`、`CLAUDE.md`。

**受影响的代码/文件（实施时）**：
- `internal/httpworker/lateral/`（新包：链路会话、帧编解码、stream mux、中继 WS、虚拟监听器）、`internal/httpworker/server.go`、`httplisten/`、`hostmgr/`、`rpcserver/`、`builder/`。
- `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Linux,ShellCode/Windows}/core/lateral.go`、`relay.go`、`send.go`、`config/conf.go`。
- `sdk/lateral/`、`sdk/listenerworker/`、`sdk/workersdk/meta.go`、`sdk/proto/listenerworker.proto`、`sdk/spec/`、`sdk/conformance/`、`sdk/cmd/workercheck/`。
- `internal/master/api/lateral.go`、`console.go`、`mcp_tools_lateral.go`、`internal/master/registry`（可选调用）、`pkg/model/lateral.go`、`pkg/taskredact/`、`pkg/perm` 不变（复用 `host:view`/`host:danger`）。
- `web-client/src/views/host/`（横向面板）、`web-client/src/api/`。
- 文档与 OpenSpec：本变更的 proposal/design/tasks/delta specs、`lateral-standard.md`。

**向后兼容**：
- 旧 master 忽略新 RPC/字段；旧 worker 对 4 个方法回 `UNIMPLEMENTED`，master 用可选调用路径，不写离线原因。
- 旧后门收到 `0xB6`/`0xB7` 回报「不支持该功能」并继续心跳；master 只向 `caps` 含 `lateral_parent_v1` 的父级下发。
- 旧配置无 `lateral` 段：新 worker 启动补默认并落盘；旧 worker 忽略新段。
- 控制面 6 路由、数据面 7 路由、路由前缀、任务结果匹配、既有任务内容格式全部不变；链路中继端点是 worker 的独立 HTTP 端点，不占 `API[]` 下标。

**发布与迁移**：先升级 master 与 http_bind_worker，再重新编译/投递带 `lateral_parent_v1` 的父级后门；叶子载荷由升级后的节点现场编译。未升级的父级后门不会出现在「可创建链路」的父级列表里。SMB 叶子需要 Windows 目标与 445/管道 ACL；TCP 叶子跨平台。数据面中转默认关闭，需在监听器 `config.json` 的 `lateral.relay.allow` 显式放行目标。
