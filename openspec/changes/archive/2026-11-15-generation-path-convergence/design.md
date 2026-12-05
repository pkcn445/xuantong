# Design

## Context

补约束设计形状的事实：

- **编译为什么绑在监听器节点上**：编译产物内嵌监听器身份材料——控制面地址与 6 条随机路由、RSA 公钥、`BEACON_SALT`、`PAYLOAD_KEY = HMAC-SHA256(payload_secret, payload_salt)`（`internal/httpworker/builder/builder.go` 的 `genConfigHTTP`）。其中 `payload_secret` 的设计约束是**只留在监听器本地、绝不外发**（`beacon-payload-proof` 能力）。身份材料在哪个节点，编译就必须发生在哪个节点。
- **生成编排的分布式形态已经就位**：master 按需拨号（`internal/master/api/builder.go`）、worker 本地 `buildMu` 串行编译、产物经 `rpcArtifactSink` 直推文件节点、响应只带对象 key/摘要、`payload_artifact` 台账登记、菜单服务端二次校验。**双轨里不符合分布式模式的是旧路径**：旧 handler 不经菜单契约、旧 shellcode 响应签发下载凭证（master 调 `GrantOperatorAccess` 把凭证拼进生成响应）。
- **旧路径零调用方**：前端新页面全部走 `/c2/builder/*`（`web-client/src/api/implant.js`）；`/c2/createtrojan` 等旧路由只剩 `web-client/src/api/files.js` 的两个封装函数，无任何页面 import 使用。
- **节点能力声明的既有范式**：`meta_json.features` 字符串数组（`profile_push` 先例）——节点自述、随探活落台账、前端/MCP 以台账声明为判据；`GetStatus` 应答时现算即可保证探活即刷新。

## Goals / Non-Goals

**Goals:**

- 生成只有一条路径：`GetBuilderMenu` + `GeneratePayload`，权限、凭证、菜单校验、产物登记一套口径。
- 节点编译能力在拨号前可观测（台账 features + 前端徽标），且观测失败不阻断生成。
- 删除协议面的无限期兼容义务，master 与 http 节点同步升级一步到位。

**Non-Goals:**

- **不做编译与监听器解耦**（不做「按次铸发编译材料」或编译节点间调度）：`payload_secret` 不出监听器是既定安全边界；用户已拍板接受「每个监听器自带工具链」的部署形态。未来若需要集中编译，另立提案。
- **不新增 builder 节点类型/进程**：任何 http 节点装工具链即可编译，靠 `builder_v1` 特征区分；菜单已按工具可用性置灰。
- **不动编译执行语义**：`buildMu` 串行、临时目录模板拷贝、garble/UPX/Mangle 后处理、windows shellcode 每构建独立 BeaconSalt、stager 常驻 key 语义均不变。
- **不动 `/c2/getalltrojan`、`/c2/deltrojan`**：产物管理接口，与生成无关。
- **不属 `data-plane-session-key` 范围**：数据面会话密钥（0xB6）与本变更无交集，互不阻塞。

## Decisions

### D1. 编译留在监听器节点，只收敛路径、不解耦身份

解耦编译需要把 `PAYLOAD_KEY`（或 `payload_secret` 本身）送往编译节点：送派生值 = 每次生成都要跨进程传秘密材料、且编译节点成为新的失陷面；送秘密本身 = 直接违反 `beacon-payload-proof` 的「payload_secret 绝不出监听器」。而收益只是「监听器可以不带工具链」——对当前部署形态（监听器与编译同容器）没有实际回报。**取舍：接受绑定，本轮只把双轨收敛成单轨。**

### D2. 旧方法直接删除，不再保留一代「双写过渡」

保留过渡期的理由通常有二：存量调用方未迁移、或协议消费方不可控。这里两者都不成立——唯一的调用方是自家 master 控制台（前端已迁移），worker 与 master 同仓同发版。旧 shellcode 路径的凭证语义还与新口径冲突，保留它等于让冲突多活一代。**取舍：一步删除，升级约定写成「master 与 http 节点一起升级」。**

### D3. `builder_v1` 判定口径 = go 工具链 + 模板树，其余留在菜单

「能不能编译」的最低条件是 `go` 在 PATH 上且 `beacons_dir` 模板树存在；garble/UPX/Mangle/mingw 只影响**部分载荷与部分选项**，它们的缺失应表达为菜单里对应项置灰（现状如此），而不是把整个节点判为「不能编译」。两级粒度各管各的：features 管节点级、菜单管选项级。

### D4. master 侧软提示，不做 fail-closed 硬拒

`profile_push` 的 fail-closed 成立，是因为它门控的是**旧节点根本不存在的方法**（调了必 `UNIMPLEMENTED`）。`builder_v1` 不同：未声明的**旧版本**节点可能装着完好工具链，硬拒会把「能用的旧节点」误杀。`GetBuilderMenu` 本身就是权威探测（缺工具链返回全禁用菜单带原因），master 的提示只是把发现时机提前到拨号前的台账检查。**软提示 + 菜单兜底**，不产生对节点的无效 RPC。

### D5. `builder_v1` 用新增独立 requirement，不改既有 features requirement

进行中的 `data-plane-session-key` 已经 MODIFY 了 `rpc-contract` 的「worker 状态应答声明节点能力特征」（追加 `dp_key_v1`）。若本变更也去改同一条，后归档者会把先归档者的文本整体覆盖。`builder_v1` 的消费语义（软提示）与该 requirement 的语义（fail-closed 门控）也不同。**取舍：新增独立 requirement 表达声明与消费，两条互不踩踏。**

### D6. GetStatus 应答时现算 features

`exec.LookPath("go")` 与模板目录 `os.Stat` 都是微秒级开销，每次 GetStatus 现算可让「运行期补装工具链 → 探活一次 → 徽标出现」自然成立，不需要任何缓存失效机制。

## Risks / Trade-offs

- **[一起升级的运维成本]** → 六进程部署本就同仓发版（compose 一次 `up`）；裸机包按节点选择发放时，发版说明明确「master 与 http 节点必须同批升级」。
- **[软提示被忽略，操作员仍选了无工具链节点]** → 菜单全禁用带原因仍是最终兜底，生成请求会被服务端校验拒绝；提示只是把发现时机提前，不是唯一防线。
- **[受保护路由数变化（93→89）触碰 MCP 工具目录计数]** → `AuditPermRoutes` 是按注册表现算的自检，不写死计数；MCP 工具注册表此前已核对未包装旧路由，snapshot 测试守住工具清单不变；`docs/mcp-tools.md` 的路由映射表同步删除四行并核对总数表述。
- **[旧规格 requirement 被删除引发评审争议]** → proposal Impact 已逐条点名三处冲突及语义承接（摘要 fail-closed 由 process-injection 承接、凭证口径由通用路径统一）。

## Migration Plan

1. **评审通过后同批升级**：master 与全部 http 节点换同一版本二进制（compose 一键；裸机包同批发）。
2. **升级后探活一次**：让台账 features 刷新出 `builder_v1`（对齐既有「升级后需探活」的发布说明惯例）。
3. **无数据迁移、无配置变更**：产物、台账、菜单数据不受影响；旧路由删除后前端旧缓存页面（若未刷新）调用会得到 404，刷新即恢复。
4. **回滚**：整批回退到旧版本二进制即可，无状态残留。

## Open Questions

- `builder_v1` 是否要在 MCP `implant.*` 工具的参数描述里点名（当前设计只补一句能力前提）？——实施时按 snapshot 测试的实际变化微调，不另立规格。
