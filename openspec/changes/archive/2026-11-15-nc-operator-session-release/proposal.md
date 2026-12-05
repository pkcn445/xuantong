# Proposal

## Why

AI 终端中转（`nc.relay.open`）在 master 挂载 NC 终端 WebSocket 失败时，nc 节点为主机预占的「待接入」占用不会立刻释放——nc_worker 在铸发操作员凭证时就原子预占了主机，而这条预占只能等节点侧凭证 TTL 到期（`operator_ttl_seconds`，默认 60 秒）才回收。

后果是 AI 一次失败的调用会挡住真人操作整整一分钟：占用期间人工接入被提示「该主机终端正被 <AI 操作员> 占用」，AI 自己重试也会因为自己占的位而被拒。节点侧其实已有「WS 升级失败归还凭证」的路径，但那只在节点**收到**了 WS 握手时触发；master 根本没连上节点（节点不可达、路由不通、握手超时）时，节点无从得知，占用只能干等 TTL。

## What Changes

- **RPC 面（新增，向后兼容）**：`NcWorkerService` 增加 `ReleaseOperatorSession(ReleaseNcSessionReq) → Ack`，按操作员凭证释放一条**尚未挂载**的待接入占用；已挂载的终端不受影响。
- **nc_worker 侧**：hub 增加「按凭证释放待接入预占」的能力（幂等、只认凭证持有者）；rpcserver 实现新方法并写系统日志留痕（只记主机标识与结果，**不含凭证**）。
- **master 侧**：AI 中转挂载失败时立即调用该方法释放占用；节点不支持（旧 nc_worker 返回 `UNIMPLEMENTED`）时降级为「等凭证到期」，且按既有「可选能力探测不污染节点离线原因」的要求，**不**把该错误写进节点台账的离线原因。
- **协议标识**：`nc/v1` 保持不变——新增方法属非破坏性演进，旧节点免升级、免重新探活。
- **既有规格措辞修正**：`mcp-terminal-relay` 的「中转 MUST NOT 改动终端节点协议、RPC」与本次新增的可选 RPC 字面冲突，按「MUST NOT 要求节点升级、MUST NOT 改变既有 RPC 语义与后门任务格式」重写，并在提案里显式点出这处冲突。

## Capabilities

### New Capabilities

（无——本变更不引入新的能力边界，只在既有 `nc-listener` 与 `mcp-terminal-relay` 两项能力内扩展行为。）

### Modified Capabilities

- `nc-listener`: 操作员凭证新增「可被持有者显式释放」的语义——待接入预占可以被主动回收，已挂载终端不可被该接口断开。
- `mcp-terminal-relay`: NC 中转 open 在挂载失败时必须释放占用；节点不支持该调用时降级等待凭证到期；同时修正「不得改动终端节点 RPC」的措辞边界。

## Impact

- **协议面**：仅 **RPC（master ↔ nc_worker 管理面）**。
  - `pkg/proto/ncworker.proto`：新增 `ReleaseOperatorSession` 方法与 `ReleaseNcSessionReq` 消息；
  - `pkg/proto/ncworker.pb.go`、`pkg/proto/ncworker_grpc.pb.go`：由 `pkg/proto/protogen.sh` 重新生成。
  - `docs/rpc-spec.md` §3.5：新增方法行、释放语义与降级规则。
- **后门控制面 / 数据面：不变**。路由下标（`pkg/routes/layout.go`）、控制面 `API[6]`、数据面 `RAPI[7]`、任务类型 `0xA1–0xB5`、token 传输位置与桶权限均不涉及；**Beacons 四棵模板树（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}`）与 C stager 源码树不需要改动**——本次只改 master 与 nc_worker 之间的管理面 RPC，不触碰后门协议。tasks 里有一项显式核对这一点。
- **进程**：nc_worker（`internal/ncworker/hub`、`internal/ncworker/rpcserver`）、master（`internal/master/api` 的 AI 中转编排）。
- **兼容与发布**：旧 nc_worker 未实现新方法 → master 调用得 `UNIMPLEMENTED` → 按可选能力降级：不写台账离线原因、不改变既有调用行为、不提升 `nc/v1` 标识，**不需要重新添加节点或探活**；升级后的 nc_worker 才会在中转打开失败时立刻释放占用。
- **文档**：`docs/rpc-spec.md` §3.5；`CLAUDE.md` 的 nc 节点职责描述补一句占用释放语义。
