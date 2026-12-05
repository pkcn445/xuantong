# Design

## Context

本设计承接 `2026-11-20-file-credential-handshake`（已归档）确立的文件面凭据握手范式，把它搬到终端面与代理面。动机见 proposal.md 的 Why，此处只列约束实现方案的技术现状。

**文件面已落地的范式**（`internal/fileworker/transfer/transfer.go` + `internal/fileworker/beaconapi/`）：

- 凭据由**目标节点独家铸造**（`util.RandomHex(16)` → 32 位十六进制，解码后 16 字节，正好是 AES-128 密钥长度），只存节点内存；
- master 只做「向用户选定的节点申请 → 原样转发」，不派生、不解释、不落库凭据；
- 后门以凭据加密握手首帧，节点遍历在册候选逐把试解，命中者签发一次性会话密钥，凭据握手即消费、用后即焚；
- 三类凭据（被控端 / 操作员 / curl）共用同一张内存授权表，统一容量上限、TTL 与 FIFO 淘汰。

**终端面（0xB3）现状**：pty_worker 已经按会话铸发 32 位十六进制会话密钥（`SessionKeyMode`），但并存一条「存量共享密钥模式」——后门侧凭 0xB3 第 2 段的**长度**（16 字符 vs 32 位 hex）选择用部署级 `config.KEY` 还是会话密钥，master 在主机缺 `dp_key_v1` 能力时主动回落共享模式。数据流：浏览器（明文）↔ pty_worker ↔ 后门（AES 密文）。

**代理面（0xB5）现状**：代理节点已铸发 per-forward `access_key`（16 位）与 per-stream `token`（32 位），但帧密钥是 `DeriveKey(config.KEY, access_key, stream_token)` —— 三份材料里唯独 `config.KEY` 是部署级的。`access_key` 与 `token` 经 0xB5 任务内容与控制帧下发，本就随会话流转。数据流：外部客户端（裸 TCP）↔ proxy_worker ↔ 后门（AES 密文）。

**跨进程约束**：`sdk/` 是独立 Go 模块且自带 `vendor/`，主仓通过 `require xuantong/sdk v0.0.0` + `replace` 引用，改 proto 后 `vendor/xuantong/sdk/proto/` 必须同步。

## Goals / Non-Goals

**Goals:**

- 终端面与代理面的加密材料全部由**目标节点按会话 / 按 stream 铸发**，master 与各节点配置中都不再存在需要跨进程对齐的通讯密钥；
- 后门编译产物不再携带部署级通讯密钥；
- 沿用文件面既有的 fail-closed 范式：能力不匹配时提前拦截并给出可读原因，不下发必然失败的任务；
- 保持四棵后门模板树既有的分组一致性性质（Linux 组 / Windows 组各自逐字节一致，跨组仅 module 导入名不同）。

**Non-Goals:**

- **不改造浏览器侧**：终端面浏览器侧维持明文帧 + 操作员 token 鉴权（用户已决策）。操作员凭据只做鉴权、不参与加解密，与文件面操作员面现状一致；
- **不改文件面**：文件面已在上一轮完成凭据握手改造，本次不动；
- **不改控制面 v2**：控制面握手（RSA-OAEP + 载荷身份证明）不涉及部署级密钥，不动；
- **不做双栈过渡**：不保留旧模式回落路径（用户已决策破坏性切换）。文件面已确立「不保留双栈」的先例；
- **不改 nc_worker 数据面**：nc 走裸 TCP，本就没有加密层；
- **不改路由下标布局**：`API[6]` / `RAPI[7]` 的下标与挂载不变，0xB3 / 0xB5 的任务类型号不变。

## Decisions

### D1：终端面会话密钥沿用既有铸发点，不引入新的握手

pty_worker 的 `CreateWithMode` 已经能铸发 32 位十六进制会话密钥，且 0xB3 第 2 段的**长度**本身就是模式自描述——后端按长度镜像，永远不会与服务端错配。

**选择**：保留长度自描述机制，但把 16 字符分支删掉，改为「长度不匹配即报参数错误」。

**备选**：
- (a) 引入类似文件面的握手首帧（后门以凭据加密首帧、节点试解）——**否决**：文件面需要握手是因为凭据要绑定具体对象与方向；终端会话是一次性管道，0xB3 任务内容本身就是可信下发通道，握手只会增加一轮往返与失败模式。
- (b) 保留 16 字符分支作为回落——**否决**：用户决策破坏性切换，且这正是要拆掉的共享秘密。

**代价**：master 必须 fail-closed 拦截旧载荷，否则旧后门会用 16 字符的部署级密钥去连新节点，表现为「终端会话密钥不匹配」这种不易定位的错误。

### D2：代理面 per-stream 密钥经控制帧下发，不经 0xB5 任务内容

per-stream 密钥的生命周期与 stream 严格同构（一个外部客户端连接 → 一个 token → 一个 stream）。而 `open|<token>` 控制帧本来就是「外部客户端来了，该建 stream 了」的触发点，天然是密钥的分发时机。

**选择**：控制帧扩展为 `open|<stream_token>|<stream_key>`，代理节点在 `handleExternal` 里为每个外部连接铸发一把 32 位十六进制密钥，与 token 一起登记进 `pendingClient`，随控制帧下发。

**备选**：
- (a) 密钥经 0xB5 任务内容下发（master 从 proxy_worker 拿 → 写进任务 → 后门拿到）——**否决**：0xB5 是 per-forward 的一次性任务，stream 是 per-connection 的；用 per-forward 任务下发 per-stream 材料会让 master 持有并转发一批它无法预期的密钥，违反「master 不持有数据面密钥材料」。且后门侧要缓存「当前转发 → 密钥」的映射才能用，状态更复杂。
- (b) 保留 `DeriveKey` 派生式，把 `config.KEY` 换成 `access_key`（即 `DeriveKey(access_key, token)`）——**否决**：虽然 `access_key` 已是节点铸发，但 `access_key` 在整个转发生命周期内复用、只有 16 位（`util.RandomKey(16)`，字符表 58 个符号 ≈ 95 bit），把它作为长期共享材料参与派生不如一次性密钥干净；且派生式让「谁持有谁能解密」的边界变得含糊（`access_key` 会随 0xB5 进入后门内存）。

**代价**：控制帧格式变化 → 后端与代理节点必须同批升级；旧后门收到三段 `open|` 帧会解析失败。

### D3：代理转发密钥的落库加密改用节点本地密钥

`access_key` 落库密文当前用部署级 `CommKey` 加密（`AESEncrypt(accessKey, CommKey)`）。部署级密钥拆除后需要一把替代物。

**选择**：proxy_worker 新增**自持的节点本地密钥**（`keys.local_key`，32 字节随机，首启生成写本地配置），只用于保护本节点自己的落库密文。

**理由**：这是标准的「本地静态加密」需求，与「跨进程共享秘密」性质完全不同——它不需要任何其它进程持有同一把钥匙，也不需要跨节点对齐。master 从不接触 `proxy_forward` 表。

**备选**：
- (a) 明文存 `access_key`——**否决**：`access_key` 是能建立控制隧道的凭据，明文落库在节点被读盘时直接泄露。
- (b) 复用节点的 `access_key`（节点接入密钥）派生——**否决**：接入密钥本身在 master 台账里有密文副本，用它派生会形成「接入密钥 → 转发密钥」的可推导关系，削弱接入密钥的隔离性。

**代价**：存量转发的 `key_cipher` 用旧 `CommKey` 加密，升级后解不开 → `Restore()` 标记 `bind_error`，操作员经「重新下发」重建。这是破坏性切换的既定代价。

### D4：后门 `config.KEY` 整体删除而非保留空值

`config.KEY` 在四棵模板树中只有两处消费（`core/pty.go` 的 `ptyFrameKey` 与 `core/proxy.go` 的派生式），两处都在本次改造中消失。

**选择**：从模板树 `config/conf.go` 与 builder 的配置生成逻辑中彻底删除该变量，不保留空占位。

**理由**：保留空占位会让「编译期没有密钥」看起来像是配置缺失而非设计意图——仓库里已有先例（`conf.go` 里 `KEY = ""` 的注释明确说明「模板里不留缺省值」是因为绕过端点编译会拿到空密钥）。删除比留空更能让「不存在部署级密钥」这件事在代码里显式。

**注意**：`ShellCode/C` 是 C stager 源码树，不含 proxy/pty 实现，不涉及该变量。

### D5：master 的能力校验走 fail-closed 且先检查后申请

新增两处校验，形态对齐既有的 `ensureFileCredHandshake`（`internal/master/api/dataplane.go`）：

- `ensurePtySessionKey(hostID, ptyWorkerName)`：主机 caps 须含 `dp_key_v1`，pty 节点 features 须含 `dp_key_v1`；
- `ensureProxyStreamKey(hostID, proxyWorkerName)`：主机 caps 须含 `proxy_stream_key_v1`，代理节点 features 须含该特征。

**时序选择**：先校验能力、再申请凭据/建会话，能力不足时不产生任何副作用（不建会话、不铸发凭据、不下发任务）。

**理由**：文件面现状是「先 grant 后检查」（`internal/master/api/file.go:86-93`），会白铸一把凭据。本次不复制这个顺序——先检查能省一次无用的节点 RPC，也让「能力不足」与「节点不可用」两类错误在时序上可区分。

### D6：`dp_key_v1` 语义收敛而非新增终端面特征

`dp_key_v1` 当前含义是「节点支持会话密钥模式」（可选，双栈下的一个分支）。改造后会话密钥是唯一模式，语义变成「支持终端面会话密钥（唯一模式）」。

**选择**：沿用 `dp_key_v1` 这个特征名，修改其文档含义；代理面新增 `proxy_stream_key_v1`。

**理由**：终端面旧后门本来就不声明 `dp_key_v1`（它只会用 16 字符共享密钥），所以「声明了 `dp_key_v1` 的后门」在改造前后都是「支持会话密钥的那一版」，特征名的判别力没有变化。代理面此前没有任何特征，需要新名。

**兼容性**：旧后门的 caps 字符串里没有 `dp_key_v1`，master 校验会拦下它 —— 这正是期望行为。

### D7：能力特征与规范标识分离，节点不升规范标识

proxy_worker 新增 `proxy_stream_key_v1` 特征，但 `WorkerStatus.spec` 保持 `proxy/v1` 不变。

**理由**：沿用既有先例 —— `NcWorkerService.ReleaseOperatorSession` 是新增方法，`nc/v1` 标识不变；能力差异用 additive 的 `capability_json` 表达，而不是升规范标识。规范标识升版会让台账里存量节点的 spec 全部失配、要求操作员重新添加节点，代价远大于收益。

## Risks / Trade-offs

- **[存量载荷全部失效]** → 破坏性切换的既定代价。master 侧 fail-closed 拦截并给出「需重新编译并部署载荷」的可读原因，与文件面 `file_cred_v1` 的处理一致。所有已编译载荷 MUST 重新编译部署。

- **[存量代理转发解不开]** → `key_cipher` 用旧部署级密钥加密，升级后 `Restore()` 解密失败标 `bind_error`。缓解：管理页已有「重新下发」入口，操作员可在升级后逐条重建；proxy_forward 表结构不变，无需迁移脚本。

- **[代理数据面失配仍可能静默]** → 改造后帧密钥由控制帧下发，理论上不会再出现「两端算出不同密钥」。但若控制帧在传输中被截断，`stream_key` 解析失败，后门侧会关闭该 stream。缓解：后端对 `open|` 帧做段数与格式校验，格式不符时回报可读错误控制帧而非静默断开。

- **[四棵模板树的一致性维护成本]** → `core/proxy.go` 是同平台两棵树逐字节一致、跨平台仅 module 导入名不同；`core/pty.go` 是平台差异实现但 `ptyFrameKey` 函数体逐字相同。缓解：把这两条性质写成 parity 测试断言（分组断言），改动时测试直接报错。

- **[SDK vendor 同步遗漏]** → `sdk/` 自带 `vendor/`，主仓编译时用 `vendor/xuantong/sdk/proto/`。改 proto 后若忘记同步，主仓编译失败。缓解：改 proto 与同步 vendor 放在同一个任务里，并在 tasks 中单列一条验证项。

- **[Windows 实机验证缺口]** → 本机是 Linux，Windows 后门侧的实际连通性需在 Windows 环境补验。缓解：记录待验项后继续其余工作，不阻塞（沿用既有做法）。

## Migration Plan

1. **同批升级**：master 与五类 worker MUST 同批升级。`rpc_token` 六进程一致的要求不变。
2. **重新编译载荷**：所有已编译后门 MUST 重新编译部署（终端面与代理面能力均失效）。
3. **重建代理转发**：升级后存量转发标 `bind_error`，操作员在代理管理页逐条「重新下发」或重建。
4. **配置清理**：各节点配置中的 `keys.key` 字段不再被消费，存量配置里残留该字段时启动应忽略而非报错（缺失即缺省），避免存量配置无法启动。
5. **回滚**：本次为破坏性切换，回滚需要同时回滚 master 与全部节点与后门载荷，无中间态可回退。若必须回滚，先回滚后门载荷与节点，再回滚 master。

## Open Questions

无。剩余细节（具体文件行号、函数拆分粒度、测试写法）属于实现细节，由 tasks 阶段决定，不影响 spec 与方案。
