# Proposal

## Why

新架构下 shellcode 的下发与进程注入仍沿用单进程时代的形态：stager 固定请求文件节点 `/api/v1/getcode`，一次性收完整段 JSON hex，没有分段、断点与完整性校验；0xA3 注入任务只携带 PID，后门自行按编译期写死的文件节点与固定 key 拉取整包，既没有任务级授权，也会因为服务端 `WSPull` 不关闭连接而永久挂起。产物本身也没有台账：`windows`/`stager` 是全局固定 key，下一次生成直接覆盖，master 无法回答「这台主机所属监听器最近一次 windows 载荷落在哪个文件节点」。不解决这些问题，无指令期投递与进程注入在新架构下都不可靠，也无法安全支持多监听器/多文件节点。

本变更把 shellcode 交付纳入监听器/数据面协议：fileworker 启用保留的 RAPI[5] 提供 Cobalt Strike 式 CRC32 校验和链分段拉取；进程注入改用带地址、路由、一次性 token 与载荷摘要的新任务类型 0xB4；master 新增产物台账与能力门禁。旧 stager 与旧后门保留过渡期，不要求一次性替换。

## What Changes

- **fileworker 数据面**：`pkg/routes/layout.go` 启用 `IdxStage = 5`（RAPI 条数仍为 7）；`internal/fileworker/server.go` 注册 `StagePull`；新增 `internal/fileworker/beaconapi/stage.go`，按 512 KiB 分片、CRC32 前缀校验和、定长 `Content-Length`、`X-Stage-Total`/`X-Stage-Offset`/`X-Stage-CRC32` 响应，错误/缺载荷返回等长诱饵。**BREAKING**（协议面）：RAPI[5] 由「预留」改为「stage 分段拉取」。
- **C stager**：重写 `internal/httpworker/builder/beacons/http/ShellCode/C/shellcode.c`，编译期嵌入 RAPI[5] 路由（`ROUTESTRING`），多请求拉取、增量 CRC32、收尾校验；新路由不可用时回退旧 `/api/v1/getcode`。`Builder.ShellcodeStager()` 与 `checkDataPlane()` 同步做下标保护。
- **进程注入**：新增任务类型 **0xB4**，内容 `文件节点数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`；Windows 两棵模板树实现从任务指定路由走 RAPI[3] 分片拉取、流式 hex 解码、sha256 校验后注入；Linux 两棵模板树明确拒绝。后门在 Hostinfo 上报 `caps`（`proc_inject_v1`），master 只对具备该能力的 Windows x64 在线主机下发。
- **master**：新增 `payload_artifact` 台账（监听器、文件节点、kind、对象 key、大小、sha256、生成人/时间），shellcode 生成成功后写入；新增 `POST /api/v1/c2/inject`，按主机所属监听器解析最新 windows 产物、取文件节点 HTTP 拉取路由、调 `GrantTransfer` 铸发 shellcode PULL token 并下发 0xB4；新增任务摘要、审计与任务内容脱敏。
- **fileworker 令牌与 WS 收尾**：`GrantTransfer` 的 `pullableBucket` 增加 `shellcode`（仍拒绝 trojan/sync）；`WSPull` 在投递完成后关闭连接，修复旧 0xA3 客户端永久等待。
- **proto（additive）**：`GenerateShellcodeRsp` 增加 `size_bytes`、`sha256`；`HostInfoMsg` 增加 `caps`。
- **控制台**：主机详情新增「注入 Shellcode」入口（进程列表、PID 选择、错误提示）；任务日志对 0xB4 只显示 PID，并顺带脱敏 0xA5/0xA6/0xB3 的 token/会话密钥原文。

**兼容与并存**：旧 stager 继续使用 `/getcode`；新 stager 优先 RAPI[5]、失败回退 `/getcode`。旧后门不上报 `caps`，master 不下发 0xB4 并返回明确错误；旧 0xA3 保留，仅做终止修复。0xA5/0xA6 跨 fileworker 的路由问题不在本变更范围。

## Capabilities

### New Capabilities

- `process-injection`: 分段载荷产物台账、按监听器/产物解析数据面、0xB4 注入的能力门禁与旧后门降级、注入操作审计与脱敏。

### Modified Capabilities

- `beacon-protocol`: 数据面下标 5 由预留改为 stage 分段拉取；C stager 由固定 `/getcode` 改为编译期嵌入 RAPI[5]（旧 stager 过渡）；新增 0xB4 任务内容格式与植入端 `caps` 能力上报；主机操作类任务格式登记 0xB4。
- `file-transfer`: 被控端 PULL 凭证可绑定 shellcode 对象；shellcode 桶允许 token 绑定拉取；新增 stage 分段拉取协议与 WS 拉取完成即关闭连接。
- `object-storage`: shellcode 分区从「仅常驻 key」扩展为「常驻 key 或 master 铸造的 token 绑定 key」，仍拒绝被控端推送与任意 key 的无凭证拉取。
- `rpc-contract`: `GenerateShellcodeRsp` 增加 additive `size_bytes`/`sha256`；`HostInfoMsg` 增加 additive `caps`。
- `trojan-builder`: stager 编译期嵌入 RAPI[5] 分段路由（`ROUTESTRING`），保留旧 JSON 回退；不改固定常驻 key 语义。
- `console-webui`: 主机详情提供注入入口；任务日志隐藏 0xB4 的路由/token/sha 与 0xA5/0xA6/0xB3 的凭证段。

## Impact

- **进程**：fileworker（stage 路由、令牌策略、WS 收尾）、master（台账、注入接口、审计/摘要）、http_bind_worker（stager 编译、0xB4/0xA3 模板、caps 上报、GetHostInfo 透出 caps）。
- **协议面**：fileworker 数据面 RAPI[5] 下标语义、RAPI[3] 的跨节点路由使用方式、0xB4 任务内容、`HostInfoMsg.caps`、`GenerateShellcodeRsp` 摘要字段；控制面 API[6] 与 RAPI[7] 条数不变。
- **proto + 文档 + Beacons 模板（三处同步）**：`pkg/proto/httpworker.proto` 及 `pkg/proto/protogen.sh` 生成物；`docs/rpc-spec.md` 与 `CLAUDE.md`；四棵模板树（`Windows`、`ShellCode/Windows`、`Linux`、`ShellCode/Linux`）与 `ShellCode/C` stager 源码。
- **前端**：`web-client/src/api/hosts.js`、`web-client/src/views/host/detail.vue`、`web-client/src/api/normalize.js` 的任务日志脱敏。
- **数据与迁移**：master 新增 `payload_artifact` 表（AutoMigrate）；httpworker 的 `c2_hostinfo` 新增 `caps` 列；无破坏性数据迁移。
- **升级顺序**：fileworker → http_bind_worker → master → 重新生成后门/Windows Shellcode/stager。新 master + 旧 fileworker 的 `GrantTransfer` 会得到「该分区不开放被控端拉取」，需转为明确提示；新 master + 旧 http_bind_worker 得到空摘要，注入拒绝并提示重新生成。
