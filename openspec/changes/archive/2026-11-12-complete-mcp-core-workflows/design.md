# Design

## Context

MCP 执行器现状：`internal/master/api/mcp_exec.go` 注册 19 个平台工具，经 `callInternal` 以内部 HTTP 调用复用控制台 handler；`internal/master/mcp/server.go` 提供鉴权、目录过滤、审批与计数；任务下发经 `Handler.sendTask` 只回布尔成功，`Ack` 不带任务标识；文件上传经 `grantOperator`+`uploadObject` 直连 fileworker。约束：Go 1.20 + vendor、proto 只做 additive 演进、后门线格式与桶矩阵不可动、审批与统计口径已有 spec（见 `mcp-service`）。

## Goals / Non-Goals

**Goals:**

- 组合权限与节点依赖判定在一处（catalog + 台账过滤）收口，handler 内不再散写权限判断。
- `task_id` 贯穿「下发 → 查询 → 取结果」，对旧 worker 有确定性降级。
- MCP 文件工具与控制台共享同一条 GrantOperatorAccess 授权链与 operatorPolicy 复核，不新增 token 机制。
- 响应白名单与分页保持既有默认形状，DSH 现有解析不被破坏。

**Non-Goals:**

- 不做审批执行参数密文化（ArgsCipher，属后续 `expand-mcp-business-operations` 变更）。
- 不做 NC/PTY/代理/插件/节点生命周期等新业务工具（同上，后续变更）。
- 不做 DSH 终端与文件直传连接器（`add-dsh-data-plane-connector`）。
- 不改 web-client（MCP 管理页对新增工具天然兼容，工具目录由 `tools/list` 驱动）。
- 不为 `host.cmd` 引入命令内容分类器；风险档保持 normal，靠参数审计留痕。

## Decisions

### D1 组合权限：`Op` 保留 `PermKey`、新增附加权限集合

`Op.PermKey` 保留为首个权限点（兼容既有注册代码与错误文案），新增 `ExtraPerms []string`，`RequiredPerms()` 返回全集；`tools/list`、`tools/call`、审批决定统一走该方法。备选是直接把 `PermKey` 改为数组——一次性破坏全部 19 处注册与两处消费点，收益只有字段更少，不值得。错误文案列出缺失的权限点名，便于操作员补权限。

### D2 节点依赖 ALL 语义与 file 清单补声明必须同一任务落地

`HasCapableMcpNode` 从「任一 kind 命中」改为对 `RequiredKinds` 逐类型检查（缺任一类型即整组隐藏）。由于 `host.file.upload/download` 目前只在 HTTP 内置清单中声明，单改判定会让已部署的双节点工具立即消失；因此 file 内置清单补齐这两项声明与判定修改放在同一提交，且补声明的常量先于判定修改合入。

「旧节点回落内置清单」的口径落在 `Registry.EffectiveCapability`：节点自述清单为空或校验不通过时回落该类型的内置缺省清单；自述合法但**规范标识与内置缺省一致**（同一 spec 版本的节点）时取自述与内置缺缺的**并集**——旧二进制节点的自述落后于 master 不会丢操作，自述多出的操作照样生效；自述的**规范标识与内置缺省不同**（自定义节点）时以自述为准，其未声明的操作视为不支持。

并集规则的代价：同 spec 的节点若确实不支持某个内置操作，master 仍会认为它支持。规避办法是把「新增内置操作依赖了新 worker RPC」与「提升该 kind 的 spec 标识」绑定为一次提交；本变更新增的两项 file 操作只依赖既有 RPC（`GrantOperatorAccess`/`PutObject`/`RegisterFileMeta`），不需要提升 spec。

### D3 `task_id` 用任务日志 UUID，不用纳秒回写令牌

后门结果回写依赖报文 `time` 字段的纳秒令牌，它超出 JS 安全整数范围且属于回写内部机制，外泄无收益。`c2_task_log.id` 本就是 `util.CreateUUID()` 生成的 UUID，worker 在 `SendCommand` 成功后已持有，直接经 `Ack.task_id`（additive 字段 3）回传。master 不解析、不复用该值做回写，仅作为查询锚点透传。

### D4 任务查询「worker 下推、master 必过滤」

`GetTaskResults` 请求增加可选过滤字段（`task_id/type/time_from/time_to/limit/offset`）。新 worker 下推过滤减少传输；旧 worker 忽略字段回全量，master 在 `host.task.get`/`host.tasklog` 执行器内按同条件二次过滤后裁剪。不在 master 做长阻塞等待（`task_wait` 由 DSH 客户端轮询实现），也不新增 worker RPC 方法。

### D5 响应白名单 + 可选分页，默认形状不变

`callInternal` 默认仍输出 `message + data`；需要额外顶层字段的工具逐个声明白名单（当前仅进程列表的 `format/process_json/process_at`）。任务结果与长列表支持 `offset/limit`，响应回带 `next_offset/truncated`；未传分页参数时输出与现在完全一致。分片在 rune 边界截断，避免多字节字符截半。

### D6 文件闭环全部复用既有授权链

`file.store.upload`（Base64 便捷入口，≤3 MiB）→ `grantOperator(PUSH)` + `uploadObject` + `FileRegister`；`host.file.dispatch` 复用 `UpFileToHost`（0xA5，file 桶 PULL token）；`file.object.grant` 复用 `FileGrant`/`GrantOperatorAccess`。不新增 token 类型、不改桶矩阵；MCP 路径与控制台路径共用 operatorPolicy 复核。登记失败的补偿走既有对象删除 RPC。

### D7 参数审计复用 sanitize 白名单思想、按工具提取

`Op` 增加 `AuditArgs` 提取函数（缺省用 `sanitizeArgs`），normal 及以上工具调用把命令串、PID、路径、对象 key、节点名写入审计 content；`content_base64` 与凭证类参数固定掩码。批准后的真实执行写一条结果审计，计数侧由既有「批准后不再计数」口径天然覆盖。

## Risks / Trade-offs

- [ALL 语义上线瞬间，依赖 file 声明的工具对「自述清单缺项的旧 file 节点」短暂隐藏] → 有效能力清单对同 spec 节点取并集，旧节点不丢操作；清单校验失败只记日志不拒节点的既有规则不变。
- [`host.task.get` 对旧 worker 每次拉全量任务再过滤，主机任务多时开销放大] → `limit/offset` 下推在新 worker 生效；旧 worker 场景由 master 侧 limit 裁剪兜底，任务日志按主机分页本就有限。
- [Base64 便捷上传占 master 内存（≤3 MiB/次）] → 沿用现有 `host.file.upload` 上限与请求体 4 MiB 限制；大文件明确指引走 grant + 直连（阶段 2 连接器）。
- [白名单逐工具维护，新增工具漏配字段会被静默丢弃] → 以表驱动测试枚举每个工具的透传字段集，新增工具必须先登记白名单。

## Migration Plan

- proto 为 additive（`Ack.task_id`、查询过滤字段），重新生成 pb 后旧 worker 二进制无需重编译即可继续服务；master 与 worker 升级顺序无关。
- 无数据库结构变更，无配置变更；回滚直接 revert master 与 http_bind_worker 代码即可，additive proto 字段无需回滚。
- DSH 插件侧 `task_id` 解析做存在性判断，旧 master（无该字段）不受影响。

## Open Questions

（无）
