# Proposal

## Why

master-worker 架构落地后，载荷生成的**编排主体**已经符合分布式模式：master 按需拨号编排、编译在监听器节点本地串行执行、产物由 worker 直推文件节点、字节流与下载凭证不经 master、`payload_artifact` 台账登记、五段式菜单 + `GeneratePayload` 统一入口、敏感载荷按 `implant:danger` 门禁。

但生成链路上还挂着一条**老架构的双轨**，与分布式模式三处不合：

1. **旧生成路径仍存活**：deprecated RPC `GenerateTrojan`/`GenerateShellcode` 与 master 旧路由 `/c2/createtrojan`、`/c2/shellcode`、`/c2/stagershellcode`、`/c2/linuxshellcode` 仍在协议与控制台中。旧 shellcode 路径的响应还**签发下载凭证**——与现行「`GeneratePayload` 生成响应 MUST NOT 返回凭证」的新口径直接相悖；旧路径也不经菜单的服务端二次校验（载荷可用性、os/arch、敏感档位），权限与凭证两套口径持续分叉。前端新页面已全部走 `/c2/builder/*`，旧路径只剩 `web-client/src/api/files.js` 里两个**无调用方**的死封装在引用。
2. **编译能力不可观测**：节点的 `meta_json.features` 只有 `profile_push`，操作员与 MCP 在拨号之前无从知道某台监听器到底装没装编译工具链——只能选进去、拉菜单、看到全灰才发现。
3. **协议面背着兼容包袱**：现行 `rpc-contract` 规格明文要求「旧 `GenerateTrojan`/`GenerateShellcode` MUST 保留且行为不变」，每次协议演进都要绕着这两条旧路径审查，删不掉的兼容义务无限期延续。

不做的后果：双轨长期并存，权限/凭证口径继续分叉；每份产物生成入口都存在一条绕过菜单契约的旁路；节点编译能力继续只能靠试探发现。

## What Changes

- **删除旧生成路径（破坏性）**：`HttpWorkerService` 移除 `GenerateTrojan`/`GenerateShellcode` 两个方法及 `GenerateTrojanReq/Rsp`、`GenerateShellcodeReq/Rsp` 四个消息；master 删除 `/c2/createtrojan`、`/c2/shellcode`、`/c2/stagershellcode`、`/c2/linuxshellcode` 四条路由与对应 handler；前端删除 `files.js` 的死封装。生成**只**经 `GetBuilderMenu` + `GeneratePayload`。`/c2/getalltrojan`、`/c2/deltrojan` 是产物管理接口，保留。
- **删除「legacy 生成响应携带下载凭证」语义**：生成响应一律不签发凭证，产物下载统一走文件管理与后门产物历史的 `GrantOperatorAccess`（通用路径本就如此，本变更删除的是旧路径的例外）。
- **节点声明编译能力（additive）**：http 节点在 `meta_json.features` 新增 `builder_v1`——当且仅当 `go` 工具链可用且 `beacons_dir` 模板树存在时声明，GetStatus 应答时现算（探活即刷新）。garble/UPX/Mangle/mingw 的存在性**不进** features，仍由菜单按选项置灰表达。
- **master 侧软提示（不硬拒）**：`BuilderMenu`/`BuilderGenerate` 发现台账 features 无 `builder_v1` 时，在响应 message 附「节点未声明编译能力（未配置工具链或版本过旧）」提示；调用照常进行——`GetBuilderMenu` 本身就是权威探测，未声明的旧节点可能仍有工具链，不做 fail-closed 硬拒（对齐「可选能力探测不污染节点离线原因」先例）。
- **前端可观测**：节点列表为声明 `builder_v1` 的监听器加徽标（对齐 profile_push 展示方式）；后门生成器页监听器下拉标注；MCP `implant.*` 工具描述补充能力前提（RequiredKinds 不变）。

## Capabilities

### Modified Capabilities

- `rpc-contract`：`HttpWorkerService` 移除两个旧生成方法与配套消息（规格从「MUST 保留」改为「MUST 移除」）；`GenerateShellcodeRsp` 摘要字段的既有 requirement 随消息删除（其语义已由 `GeneratePayloadRsp` 的 `size_bytes`/`sha256` 与产物台账承接）；新增 `builder_v1` 能力特征声明 requirement。
- `file-transfer`：删除「legacy 生成接口 SHALL 继续携带下载凭证」的 requirement，改为「生成响应一律不签发下载凭证」（保留原通用路径 scenario）。
- `trojan-builder`：「生成产物推送到文件节点分区」的 requirement 去掉 legacy 接口语义，scenario 全部改写为 `GeneratePayload` 路径；新增节点自述编译能力的消费语义（软提示、徽标、菜单仍是权威探测）。

## Impact

- **与既有规格的冲突（点名，非默默改）**：
  - `openspec/specs/rpc-contract/spec.md`「HttpWorkerService 增加标准生成菜单与通用生成方法」现要求旧方法 MUST 保留——本变更 MODIFY 该 requirement 为「MUST 移除」。
  - `openspec/specs/rpc-contract/spec.md`「GenerateShellcode 响应增加大小与摘要字段」整个 requirement 绑定在被删除的消息上——本变更 REMOVED；「空摘要时进程注入拒绝」的 fail-closed 语义已由 `process-injection` 能力的既有 requirement 与 `payload_artifact` 台账承接，不丢失。
  - `openspec/specs/file-transfer/spec.md`「生成类产物随响应返回下载凭证」要求旧接口 SHALL 继续携带凭证——本变更 REMOVED 并以「生成响应不签发下载凭证」ADDED 承接仍成立的部分。
- **协议面三处同步（硬规矩）**：
  1. `pkg/proto/httpworker.proto`：删两个 rpc、四个 message，`protogen.sh` 重生成 `.pb.go`（其余消息字段编号不动）。
  2. `docs/rpc-spec.md`：`HttpWorkerService` 方法清单与生成章节同步（删 deprecated 行、新增 `builder_v1` 特征说明）。
  3. **Beacons 四棵模板树：本变更不涉及**——模板树不消费生成 RPC，编译产物内容不变；在此明确点名以免评审疑漏。
- **破坏性变更**：master 与 http 节点**必须一起升级**。旧 master 调新 worker 的旧方法 → `UNIMPLEMENTED`，旧路由报错；新 master 对缺新方法的旧 worker 本就提示「节点版本过旧」。路由下标、任务类型、token 传输位置、桶权限均不变。
- **进程与代码面**：http_bind_worker（`internal/httpworker/rpcserver`：删 handler、features 条件声明）、master（`internal/master/api`：删 trojan.go/shellcode.go/shellcode_test.go；`internal/master/console.go` 删 4 条路由——受保护路由数 93→89，`AuditPermRoutes` 启动自检随注册表自动收敛）、`pkg/workersdk`（`FeatureBuilderV1` 常量）、前端（files.js 死封装、节点徽标、生成器下拉）、MCP 工具描述与快照核对（此前已核对 MCP 未包装旧路由，工具数预计不变，以 snapshot 测试为准）。
- **与进行中变更的关系**：`data-plane-session-key`（0xB6 数据面密钥）的 delta 也 MODIFY 了 `rpc-contract` 的「worker 状态应答声明节点能力特征」requirement；本变更的 `builder_v1` 采用**新增独立 requirement** 而不是改同一条，避免两个未归档变更在归档时互相踩踏文本。两变更无其它交集，先后顺序不限。
