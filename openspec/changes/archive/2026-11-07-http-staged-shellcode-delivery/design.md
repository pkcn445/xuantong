# Design

## Context

见 `proposal.md - Why`。本设计只说明实现取舍与约束。

当前约束：四棵模板树共享 `API[6]`/`RAPI[7]` 编译期契约；`RAPI[5]`/`RAPI[6]` 已生成但未挂载；C stager 只认 `/api/v1/getcode` 的 JSON hex；后门 HTTP 数据面已有 `check/work/end + offset + 512 KiB` 分片协议与一次性 token（RAPI[3]）；`GrantTransfer` 当前只允许 `temp`/`file` 的 PULL；后门 `task_deal` 对未知任务没有默认分支；`WSPull` 发完最后一片后不关闭连接。`stager-windows-payload-binding`、`pty-worker-super-terminal`、`windows-bof-loader` 三个变更仍在活跃状态，delta 需要与它们的现行文本合并。

## Goals / Non-Goals

**Goals:**

- 在不破坏旧 stager 与旧后门的前提下，把 stage 拉取与进程注入纳入监听器/数据面协议。
- 让 stage 拉取可分段、可续传、可做完整性校验，并保持 C stager 可实现的复杂度。
- 让注入任务具备任务级数据面地址、路由、凭证与摘要校验。
- 让 master 能按监听器解析产物，并对旧后门 fail-closed 而不是产生永久 pending 的任务。

**Non-Goals:**

- 多监听器共用文件节点时的对象 key 命名空间隔离、唯一 artifact key 与自动 GC。
- shellcode 产物列表/重复下载/删除 UI、token 撤销 RPC。
- 0xA5/0xA6 跨 fileworker 的路由修复、0xA3 内容格式改造。
- Linux/x86/ARM64 注入、新的注入技术（Early Bird、模块镂空、PPID 伪造）。
- TLS/域名/IPv6 数据面、完整 CS Malleable C2/睡眠抖动/URI 伪装。
- stage 路由的加密与认证（CRC32 只做完整性，随机路由即能力）。

## Decisions

### D1：启用 RAPI[5] 作为 stage 路由，而不是继续扩展固定 `/getcode`

`RAPI[5]` 已经是每节点随机生成的 7 条路由之一，只是未挂载；在 fileworker 挂载 `StagePull` 不需要改配置结构，也让 C stager 与其他后门业务共享同一套随机路由模型。

备选：继续改 `/getcode` 为分段路径——改动更小，但保留固定路径特征，且无法利用已有随机路由；让 http_bind_worker 直接提供 stage 字节——最接近 CS 的「stager 连监听器」，但字节流经监听器、需要额外缓存/持久化，破坏「文件节点提供字节」的现有拆分。旧 `/getcode` 继续保留给已部署 stager。

### D2：CRC32 前缀校验和链，而不是显式 offset 或 HTTP Range

请求同时带 `offset` 与已收字节前缀的 CRC32，服务端按偏移验证前缀 CRC 后返回下一片；校验失败返回等长诱饵。它比显式 offset 更能防「无脑顺序抓取」，比 HTTP Range 更贴近 Cobalt Strike 的 stager 行为，且 C 侧只需一个 CRC32 表。

备选：显式 offset + 总长——实现更简单，但任何知道路由的人都能顺序拉取；标准 `Range`/`206`——最标准但指纹明显，C stager 需额外解析 `206`/`Content-Range`。CRC32 使用 IEEE 多项式与 `hash/crc32.ChecksumIEEE` 一致，测试向量 `CRC32("123456789")=0xCBF43926`。

### D3：0xB4 携带五段内容，而不是改造 0xA3

每个 fileworker 的 RAPI[3] 路由是各自随机的；只带地址会让后门用编译期写死的路由，跨 fileworker 必坏。因此 0xB4 内容为 `数据面地址|HTTP拉取路由|token|PID|载荷sha256`，后门按任务路由调用 `sendRequest`。新增任务类型让旧后门不受影响（旧 0xA3 保留）。

备选：把 0xA3 内容改成 `地址|token|PID`——存量后门会把新内容当 PID 解析失败；沿用 0xA3 + 固定 key——没有任务级授权，也解决不了选错文件节点。第 5 段 sha256 让固定 key 被其他监听器覆盖时 fail-closed。

### D4：保留固定 `windows` key，用产物台账 + sha256 兜底，而不是唯一 artifact key

`windows` 同时服务旧 `/getcode`、旧 0xA3 与新 stager，改成唯一 key 会牵动桶权限、`/getcode` 语义和存储翻倍。master 新增 `payload_artifact` 台账记录监听器/文件节点/对象 key/字节数/sha256，注入取最新一条；后门按任务里的 sha256 校验实际拉到的 hex，不一致就拒绝注入。

备选：每次生成写唯一 artifact key（`windows` 仅作别名）——隔离更彻底，但需要进一步放宽 shellcode 分区策略并处理别名/GC，另开提案；按 `artifact_id` 回选旧产物——固定 key 下旧记录指向同一对象，回选会误导，v1 不提供。

### D5：caps 能力门禁，而不是依赖「旧后门回报不支持」

旧二进制 `task_deal` 没有默认分支，未知任务会被静默丢弃，master 会看到永久 pending。新模板在 Hostinfo 上报 `caps`（至少 `proc_inject_v1`），worker 落 `c2_hostinfo.caps` 并经 `GetHostInfo` 透出；master 只对 Windows x64、在线、caps 匹配的主机发 0xB4，其余返回明确错误。

备选：给旧后门发 0xB4 并依赖任务超时——无法区分旧后门与离线；自动回退 0xA3——会把旧架构的跨 fileworker/挂起问题重新引入。caps 字段是 additive 的，旧 worker/旧后门不受影响。

### D6：stage 路由明文 + 随机路由即能力；注入走 RAPI[3] 的 AES 信封 + token

C stager 只有 Winsock，没有现成的 AES/JSON 实现；为它实现后门数据面信封会显著增加体积与出错面。stage 路由使用随机 RAPI[5]，返回二进制分片与 CRC32，不额外加密；完整性由 CRC32 保证，保密性依赖随机路由不被泄露（与 CS 的 URI 即能力一致）。

注入不复用 stage 路由，而是走已有 RAPI[3]：任务带 token，服务端 `HttpPull` 的 AES 信封、会话 ID、512 KiB 分片与重试全部复用；后门只需新增内存流式 hex 解码与 sha256 校验。这样注入仍有任务级授权，而 stager 保持 C 可实现。

### D7：WS 拉取完成即关闭连接

`WSPull` 在 `streamObject` 完成后直接 `return`，由 `defer ws.Close()` 关闭连接。旧 0xA3 客户端按 `ReadMessage` 错误判断结束，正好依赖关闭；0xA5/0xA8 客户端按总量停止，主动关闭也兼容。

备选：新增结束帧——旧客户端不识别，无法解决问题；只改客户端终止条件——旧二进制无法修改，服务端关闭是唯一能同时修复新旧客户端的办法。

### D8：stage 索引只缓存分片边界的累计 CRC

服务端按 `Stat` 的 `Size + ModTime` 判定索引失效，构建 single-flight；每片用 `ReadAt` 读 hex 片段并解码，不缓存整份解码载荷。读片后再 `Stat` 一次，指纹变化则返回诱饵。这样内存是 O(chunks)，也能容忍生成覆盖写期间的短暂不一致；stager 端由最终 `X-Stage-CRC32` 兜底。

### D9：0xB4 的 token TTL 按主机 sleep 放大

`GrantTransfer` 的 TTL 取 `clamp(sleep_time*3, 900, 3600)` 秒。`check` 成功即消费 token，响应丢失需要重新下发；文档写明。`BeaconAddr` 或 HTTP 拉取路由为空时 master 直接报错，不生成坏内容。

## Risks / Trade-offs

- **固定 key 覆盖** → 任务带 sha256，后门校验实际 hex，不一致拒绝注入；key 命名空间隔离列为 Non-Goal。
- **旧后门无 caps** → master 明确报错，不下发 0xB4；旧 `/c2/fakeproc` 保留应急。
- **生成新 windows 打断在途 stager** → 校验和链与最终 CRC 使在途请求失败而不是执行错误载荷；文档提示避免在投递期间重新生成。
- **路由/token/sha 进入任务日志** → API 响应只回显 PID；worker 本地 `c2_task_log` 仍存原文（与 0xA5/0xA6 同一风险模型），token 单次使用且 TTL 有限。
- **新 stager + 旧 fileworker** → 首次响应缺少 `X-Stage-Total` 时回退 `/getcode`，滚动升级期可用。
- **重生成 fileworker 路由使存量 stager 失联** → 与后门写死 API/RAPI 的既有约束一致，文档沿用「清空 routes 前先确认没有在用的样本」。
- **stage 路由被从样本中提取** → 与 RAPI[0] 的常驻 key 拉取同一暴露模型，不是新增泄露面；路由本身不提供认证。
- **0xA5/0xA6 跨 fileworker 路由** → 本变更不修，列为 Non-Goal；0xB4 通过任务携带路由规避。

## Migration Plan

1. 部署 fileworker：挂载 RAPI[5]、`pullableBucket` 支持 shellcode、`WSPull` 完成即关闭。
2. 部署 http_bind_worker：新 stager 模板（ROUTESTRING/回退/超时）、两棵 Windows 树 0xB4/caps/0xA3 终止修复、两棵 Linux 树拒绝、`GenerateShellcodeRsp` 摘要字段。
3. 部署 master：`payload_artifact` 表、生成台账、`/c2/inject`、caps 门控与前端注入入口。
4. 重新生成后门（上报 caps）→ 生成 Windows Shellcode（写入 sha256）→ 生成 stager。
5. 回滚：旧 stager 继续 `/getcode`；旧后门不发 0xB4；新 stager 遇旧 fileworker 自动回退；master 新表为 additive，回退二进制后保留无副作用。

## Open Questions

（无。产物列表 UI、唯一 artifact key/GC 等均为后续提案，不影响本变更的规格与任务拆分。）
