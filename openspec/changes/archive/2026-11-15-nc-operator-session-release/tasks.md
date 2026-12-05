# Tasks

## 1. 协议面（proto）

- [x] 1.1 `pkg/proto/ncworker.proto`：在 `NcWorkerService` 增加 `ReleaseOperatorSession(ReleaseNcSessionReq) returns (Ack)`，并新增消息 `ReleaseNcSessionReq { string host_id = 1; string operator_token = 2; }`，注释写明「只释放尚未挂载的待接入预占、只认凭证持有者」（验证：`grep -n "ReleaseOperatorSession" pkg/proto/ncworker.proto` 可见方法与消息）
- [x] 1.2 运行 `pkg/proto/protogen.sh` 重新生成 `ncworker.pb.go` 与 `ncworker_grpc.pb.go`（验证：`go build ./...` 通过且 `ncworker_grpc.pb.go` 中出现 `ReleaseOperatorSession` 客户端与服务端方法）
- [x] 1.3 核对后门协议面未受影响：确认 `pkg/routes/layout.go`、四棵 Beacons 模板树 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}` 与 C stager 源码树本次**无需改动**，在本次变更的交付说明里写明理由（管理面 RPC 不涉及 `API[6]`/`RAPI[7]`/任务类型/token 位置）（验证：`git diff --stat` 显示 Beacons 模板树与 `pkg/routes` 无改动）

## 2. nc_worker 侧：释放待接入预占

- [x] 2.1 `internal/ncworker/hub/hub.go`：新增 `ReleaseOperatorSession(hostID, token string) error`，按 token 查 `leases`，校验 lease 的 host 与入参一致、且该 lease 仍是 `session.pending`（`attached` 非空则拒绝），命中则删除 lease 并清空 `session.pending`；凭证未知/已释放/不匹配返回可读错误（验证：`internal/ncworker/hub` 单测覆盖「释放后另一操作员可立即申请」与「已挂载终端拒绝释放」）
- [x] 2.2 `internal/ncworker/rpcserver/server.go`：实现 `ReleaseOperatorSession` RPC，把领域错误转成可读 `Ack`（未知凭证 → 失败可读；成功 → `Ok: true`），系统日志只写主机标识与结果、**不写凭证本体**（验证：`internal/ncworker/rpcserver` 单测断言系统日志内容不含 token）
- [x] 2.3 `internal/ncworker/rpcserver/server_test.go`：补「释放后同一主机可再次铸发凭证」「已挂载时释放被拒」「未知凭证释放失败」三例（验证：`go test ./internal/ncworker/...` 全绿）

## 3. master 侧：挂载失败即释放

- [x] 3.1 `internal/master/api/mcp_tools_terminal_relay.go`：`nc.relay.open` 在 `termrelay().Open` 失败时，用同一节点与本次铸发的凭证调用 `ReleaseOperatorSession`（5 秒超时），释放成功则失败原因改为「占用已释放，可立即重新接入」；释放失败或节点返回 `UNIMPLEMENTED` 则沿用「占用保留到节点侧凭证有效期结束」的说明（验证：`internal/master/api` 单测用假 nc 节点断言释放调用被发出、且 `UNIMPLEMENTED` 时 open 仍返回可读失败）
- [x] 3.2 `internal/master/api/mcp_tools_terminal_relay.go`：`UNIMPLEMENTED` MUST NOT 污染节点台账离线原因（按 `rpc-contract`「可选能力探测不污染节点离线原因」）——确认调用路径不把该错误写进台账 `last_error`，节点在线状态不变（验证：单测断言台账 `last_error` 未被该错误覆盖）
- [x] 3.3 `internal/master/api/mcp_tools_terminal_relay_test.go`：补「挂载失败 → 释放被调用 → 占用立即可再申请」与「释放失败不掩盖原始失败原因」两例（验证：`go test ./internal/master/api/ -run TestNcRelay` 全绿）

## 4. 文档

- [x] 4.1 `docs/rpc-spec.md` §3.5：在 `NcWorkerService` 方法表新增 `ReleaseOperatorSession` 行，补一段释放语义（只释放未挂载的待接入预占、只认凭证持有者、已挂载不受影响、重复释放幂等）与 master 侧降级规则（旧节点 `UNIMPLEMENTED` → 等 TTL，不写台账离线原因）（验证：`grep -n "ReleaseOperatorSession" docs/rpc-spec.md` 命中方法行与语义段）
- [x] 4.2 `CLAUDE.md`：在 nc_worker 职责与「凭证与占用」相关段落补一句「待接入预占可由持有者显式释放（挂载失败时 master 自动释放）」，并说明 `nc/v1` 标识不变、旧节点免升级（验证：通读改动段落，表述与 `docs/rpc-spec.md` 一致）

## 5. 集成验证

- [x] 5.1 真机验证（`/tmp/xt-run` 六节点，重编译 nc_worker 与 master）：伪造一次 NC 中转挂载失败，确认节点侧占用被立即释放——同一主机随即可被第二把 key 打开（验证：`/tmp/xt-run/e2e-relay.py` 的占用互斥用例仍全绿，另加一条「挂载失败后立即可再申请」的用例通过）
- [x] 5.2 降级验证：把 nc 节点换成未实现新方法的旧版本（或用假节点返回 `UNIMPLEMENTED`），确认中转打开仍以可读原因失败、失败原因说明占用保留到凭证有效期结束，且节点台账离线原因不被污染（验证：真机日志中该错误未出现在节点 `last_error`，中转失败原因含降级说明）
- [x] 5.3 `go build ./...`、`gofmt -l internal pkg`、`go test ./internal/... ./pkg/...` 全绿；`openspec validate --all` 通过（29 passed / 0 failed 为既有基线，不得新增失败）（验证：三条命令的输出）

## Workflow follow-up

- 人工评审通过后按 `/opsx:archive nc-operator-session-release` 归档：delta 合并回 `openspec/specs/nc-listener/` 与 `openspec/specs/mcp-terminal-relay/`。
