# Design

## Context

MCP 执行器沿用「内嵌 gin 上下文复用控制台 handler」的模式（`callInternal` / `callInternalFields`），工具目录由 `Catalog`（权限点、风险档、参数 schema、执行器）与节点能力清单共同过滤。现状约束：Go 1.20 + vendor；`pkg/proto` 不做非必要变更；后门线格式、任务类型、路由下标、桶矩阵不可动；审批与计数的既有口径见 `mcp-service`。控制台已有 88 条受保护路由，本次只补 MCP 出口，不重写业务编排。

## Goals / Non-Goals

**Goals:**

- 88 条受保护路由的能力都有确定的 MCP 出口，且权限点、审计动作、错误文案与控制台完全一致。
- 节点依赖工具仍按 `RequiredKinds` 做「类型齐备 + 有效能力清单声明」过滤；五类节点的内置清单都能自洽通过校验。
- 危险操作的人工审批边界不被 MCP 自身绕过；凭证类结果不落日志、不进审批记录。
- 已部署的旧 worker 无需升级即可被新工具调用。

**Non-Goals:**

- 不新增 worker RPC、不改 proto、不改后门线格式或任务类型。
- 不把控制台的全局审批列表暴露给 AI（`/mcp/approval/list` 仍由 `mcp.approval.list` 按 key 自身范围提供）。
- 不提供旧 `/c2/shellcode`、`/c2/createtrojan` 等兼容接口的一一对应工具：其能力由 `implant.generate` 覆盖。
- 不为 `getendpoints`/`getresources` 注册两个重复工具，改用 `platform.worker.list(kind=http|file)`。
- 不做 MCP 审批参数密文化（ArgsCipher）与 DSH 数据面连接器。
- 不改前端：控制台页面不依赖 MCP 工具目录。

## Decisions

### D1 一律复用控制台 handler，不复制编排

每个工具都通过 `callInternal`（必要时 `callInternalFields` 透传 `task_id`）调用既有 handler，权限点在 `Op.PermKey` 声明、handler 内 `requirePerm` 仍会二次校验。这样 NC/代理/PTY 的凭证铸发、回收、审计与浏览器路径共用一份实现；代价是工具层只做参数改名与少量后处理。

### D2 `dangerous` 只覆盖不可逆/破坏性操作

风险档决定是否拦截审批，权限点决定「能不能调」。二者解耦：`worker.add`、`proxy.forward.create`、`user.add`、`user.password.reset`、`mcp.key.add` 等追加型或可逆操作是 `normal`（权限点仍为控制台的 `*:danger`/`manage`），只有删除、清空、终止、移除、服务关闭走 `dangerous`。理由：审批是稀缺的人工交互，若把创建类操作也拦截，AI 无法完成「开户 → 建转发 → 下发载荷」这类常规链路；而生成的一次性口令/终端凭证若走审批，会被持久化进 `mcp_approval.result_json`，反而扩大泄露面。

### D3 审批决定在 MCP 面只允许撤回

`mcp.approval.decide` 的 `decision` 枚举只有 `reject`，且执行器先校验记录属于本 key（`KeyId` + 绑定账号）。批准必须由操作员在控制台完成：否则 AI 可以先调危险工具拿到 `approval_id`，再调审批工具自批，人工把关形同虚设。撤回只降低风险，不放大权限，因此开放给 AI 用于取消误操作。

### D4 节点依赖工具必须让五类清单声明操作

`HasCapableMcpNode` 对 `RequiredKinds` 逐类型检查「该类型至少一个节点的有效清单声明了 op.id」。pty/nc/proxy 的内置清单原本为空，本次一并补齐；跨类型工具（`host.terminal.open`、`plugin.load`、`proxy.forward.create`）在涉及的所有类型清单里声明同名操作，避免「master 注册了、节点没声明」导致整组隐藏。全部复用既有 RPC，无需提升 spec；旧节点按「同 spec 取并集」规则即时获得新操作。

### D5 能力清单参数允许 `object`

BOF 参数形状由插件 manifest 决定，无法用受限基础类型表达。`ValidateCapabilityManifest` 放开参数级的 `object` 类型（仅作自由结构提示，不递归校验）；工具层 `validateArgs` 同步接受对象。这属于 `xt-caps/v1` 的 additive 放宽：旧 master 遇到 object 参数会校验失败并回落内置清单（不拒绝节点、不影响调度），新 master 正常接受。

### D6 工具命名与兼容映射

工具 id 按业务域分段（`nc.host.*`、`proxy.forward.*`、`host.*`、`plugin.*`、`log.*`、`user.*`、`role.*`、`mcp.*`、`platform.*`），与既有 `host.*`/`file.*`/`implant.*` 保持一致。旧路由 `getendpoints`/`getresources` 是带类型过滤的节点列表，映射为 `platform.worker.list(kind=http|file)`；`getallplugin` 等旧命名映射为 `plugin.list`。不注册别名，避免 AI 在重复工具间误选。

### D7 敏感字段在工具层收口

- 用户列表剔除 `password`（控制台响应含口令密文，AI 不需要）。
- `plugin.load` 自定义 `AuditArgs`，只记 host_id/plugin_id，不记 BOF 参数正文。
- 终端凭证、初始口令、MCP key 明文只出现在工具响应；`sanitizeArgs` 对 `*password*`、`*access_key*`、`*token*` 等参数名统一掩码。
- 危险工具的审批参数走同一套 schema 白名单，凭证类参数不入审批记录。

## Risks / Trade-offs

- [工具数量从 28 增至 83，单次 `tools/list` 体积与 AI 选择成本上升] → 工具按业务域分组、描述里写清前置条件；节点依赖工具在无对应节点时自动隐藏，实际可见集合通常小于 83。
- [凭证类工具返回明文（一次性口令、终端 token、MCP key）] → 只在响应出现，审计与审批均不带；文档明确「调用方需自行保管」。
- [新增工具依赖既有 RPC，旧 worker 可能缺少边界校验] → 复用 handler 内的既有校验（端口区间、主机在线、BOF manifest、自身 PID 保护等），工具层不放松。
- [`host.dir.create` 语义修正影响控制台] → 原实现把新目录建到父目录的上一级，属缺陷；修正后与控制台「在当前目录新建」一致，测试覆盖 Linux/Windows 路径拼接。
- [85 个以上工具让快照测试维护成本上升] → 快照只锁名称/描述/schema，新增工具必须显式更新快照，防止无意漂移。

## Migration Plan

- 无数据库、配置、proto 变更；master 单进程升级即可生效。
- 旧 worker 无需重编译：同 spec 能力清单取并集，pty/nc/proxy 从空清单升级为有声明后，旧的空自述仍回落 master 内置清单。
- 回滚：回退 master 代码与 `pkg/workersdk/capability.go` 即可；已产生的审计与审批记录无需迁移。

## Open Questions

（无）
