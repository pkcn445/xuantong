# Tasks

## 1. 后门模板树：终端面与会话密钥唯一化

- [x] 1.1 改 `internal/httpworker/builder/beacons/http/Linux/core/pty.go` 的 `ptyFrameKey`：只接受 32 个十六进制字符（解码后 16 字节），删除 `case 16: return config.KEY, nil` 分支，长度不符返回「会话密钥长度非法（应为 32 个十六进制字符）」——验证：`grep -n "config.KEY" internal/httpworker/builder/beacons/http/Linux/core/pty.go` 无输出
- [x] 1.2 改 `internal/httpworker/builder/beacons/http/Windows/core/pty.go` 的 `ptyFrameKey`，与 1.1 同语义（Windows 树是平台差异实现，函数体与 Linux 版逐字相同，需分别改）——验证：同上 grep 在 Windows 树无输出
- [x] 1.3 确认 `internal/httpworker/builder/beacons/http/ShellCode/Linux/core/pty.go` 与 `ShellCode/Windows/core/pty.go` 的 `ptyFrameKey` 与 1.1/1.2 一致，若存在独立实现则同步修改——验证：`grep -rn "config.KEY" internal/httpworker/builder/beacons/http/ShellCode/` 无输出
- [x] 1.4 删四棵树 `config/conf.go` 的 `var KEY = ""` 及其注释块（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Linux,ShellCode/Windows}/config/conf.go`）——验证：`grep -rn "var KEY" internal/httpworker/builder/beacons/http/` 无输出
- [x] 1.5 同步更新 `internal/httpworker/builder/beacons/http/Linux/core/send.go` 与 `Windows/core/send.go` 的 `h.Caps` 字符串，新增 `proxy_stream_key_v1` 能力标识（`dp_key_v1` 保留）——验证：`grep -rn "proxy_stream_key_v1" internal/httpworker/builder/beacons/http/` 四棵树均有命中
- [x] 1.6 更新 `internal/httpworker/builder/beacon_parity_test.go`：新增断言「两棵 Linux 树的 `core/proxy.go` 逐字节一致」「两棵 Windows 树的 `core/proxy.go` 逐字节一致」「四棵树 `core/pty.go` 不含 `config.KEY`」「四棵树 `config/conf.go` 不含 `var KEY`」——验证：`go test ./internal/httpworker/builder/ -run TestBeacon -count=1` 通过

## 2. 后门模板树：代理面 per-stream 密钥

- [x] 2.1 改 `internal/httpworker/builder/beacons/http/Linux/core/proxy.go`：控制帧 `open|<token>` 解析改为三段 `open|<token>|<stream_key>`，`tools.DeriveKey(config.KEY, accessKey, token)` 改为直接用下发的 `stream_key`（hex 解码得 16 字节），段数或格式不符时回报可读错误控制帧而非静默断开——验证：`grep -n "DeriveKey\|config.KEY" internal/httpworker/builder/beacons/http/Linux/core/proxy.go` 无输出
- [x] 2.2 改 `internal/httpworker/builder/beacons/http/Windows/core/proxy.go`，与 2.1 同语义——验证：同上 grep 在 Windows 树无输出
- [x] 2.3 把 2.1 的改动同步到 `ShellCode/Linux/core/proxy.go` 与 `ShellCode/Windows/core/proxy.go`，保持同平台两棵树逐字节一致——验证：`diff internal/httpworker/builder/beacons/http/Linux/core/proxy.go internal/httpworker/builder/beacons/http/ShellCode/Linux/core/proxy.go` 仅差 import 行
- [x] 2.4 在四棵树 `tools/aestools.go` 保留 `DeriveKey`（供其他调用方与 parity 守护），但移除其注释中「派生每流密钥」的表述并更新为不再用于代理面——验证：`grep -rn "派生每流密钥" internal/httpworker/builder/beacons/http/` 无输出
- [x] 2.5 `go build ./internal/httpworker/builder/...` 与 `go test ./internal/httpworker/builder/ -count=1` 通过——验证：命令退出码 0

## 3. 编译链：删除后门配置项 KEY

- [x] 3.1 删 `internal/httpworker/builder/builder.go` 的 `Builder.Key` 字段与其长度校验（`len(b.Key) != 16` 分支）——验证：`grep -n "b.Key" internal/httpworker/builder/builder.go` 无输出
- [x] 3.2 删 `internal/httpworker/builder/builder.go` 中 `sb.WriteString("var KEY=" + strconv.Quote(b.Key) + "\n")` 这一行——验证：`grep -n "var KEY" internal/httpworker/builder/builder.go` 无输出
- [x] 3.3 删 `internal/httpworker/server.go` 中 `Key: cfg.Keys.Key` 的装配——验证：`grep -n "cfg.Keys.Key" internal/httpworker/server.go` 无输出
- [x] 3.4 删 `internal/httpworker/localcfg/localcfg.go` 的 `Keys.Key` 字段、`if c.Keys.Key == ""` 的缺省填充与长度校验——验证：`go test ./internal/httpworker/localcfg/ -count=1` 通过且首启生成的配置不再含 `keys.key`
- [x] 3.5 `go build ./... && go test ./internal/httpworker/... -count=1` 通过——验证：命令退出码 0

## 4. pty_worker：会话密钥唯一化

- [x] 4.1 改 `internal/ptyworker/pty/pty.go`：删 `Manager.commKey` 字段，`NewManager(commKey string, ttl)` 改为 `NewManager(ttl)`——验证：`grep -n "commKey" internal/ptyworker/pty/pty.go` 无输出
- [x] 4.2 同文件：删 `SharedKeyMode` 常量与 `Create`（共享密钥模式入口），只保留按会话铸发 32 位 hex 的构造路径；`Session.DataKey` 语义变为恒非空——验证：`grep -n "SharedKeyMode" internal/ptyworker/pty/pty.go` 无输出
- [x] 4.3 同文件：`serveTrojan` 的 `cipherKey := m.commKey; if len(s.DataKey) == 16 {...}` 改为直接用 `s.DataKey`；随机源失败时不再回落共享模式，改为返回创建失败——验证：`go test ./internal/ptyworker/... -count=1` 通过
- [x] 4.4 改 `internal/ptyworker/rpcserver/server.go`：删 `RequireSessionKey` 字段与相关拒绝分支，`CreateSession` 无条件铸发 32 位 hex 会话密钥——验证：`grep -rn "RequireSessionKey" internal/ptyworker/` 无输出
- [x] 4.5 改 `internal/ptyworker/server.go`：`pty.NewManager(cfg.Keys.Key, 0)` 改为 `pty.NewManager(0)`，删 `RequireSessionKey` 装配与相关启动日志——验证：`go build ./internal/ptyworker/...` 通过
- [x] 4.6 改 `internal/ptyworker/localcfg/localcfg.go`：删 `Keys.Key` 字段、缺省填充与长度校验，删 `CryptoConfig`（`require_session_key`）整个结构及其校验——验证：`go test ./internal/ptyworker/localcfg/ -count=1` 通过且首启生成的配置不再含 `keys.key` 与 `crypto`
- [x] 4.7 改 `internal/ptyworker/pty/` 下的测试（若无则新建 `pty_test.go`）：断言铸发的 `BeaconKey` 恒为 32 位 hex、`DataKey` 恒非空——验证：`go test ./internal/ptyworker/pty/ -count=1` 通过

## 5. proxy_worker：per-stream 密钥与本地落库密钥

- [x] 5.1 改 `internal/proxyworker/forward/manager.go`：`pendingClient` 增加 `streamKey` 字段；`handleExternal` 为每个外部连接铸发 `util.RandomHex(16)` 并登记——验证：`grep -n "streamKey" internal/proxyworker/forward/manager.go` 有命中
- [x] 5.2 同文件：控制帧由 `"open|" + token` 改为 `"open|" + token + "|" + streamKey`——验证：`grep -n '"open|"' internal/proxyworker/forward/manager.go` 显示三段拼接
- [x] 5.3 改 `internal/proxyworker/forward/data.go`：`handleData` 从 `pendingClient` 取 `streamKey`，`s.key` 改为该密钥解码后的 16 字节，不再调用派生式——验证：`grep -n "deriveStreamKey" internal/proxyworker/forward/data.go` 无输出
- [x] 5.4 删 `internal/proxyworker/forward/crypt.go` 的 `deriveStreamKey` 函数（该文件若只剩空内容则整个删除）——验证：`grep -rn "deriveStreamKey" internal/proxyworker/` 无输出
- [x] 5.5 改 `internal/proxyworker/localcfg/localcfg.go`：`Keys.Key` 改为 `Keys.LocalKey`（32 字节随机 hex，首启生成写本地配置，缺失即生成）——验证：`go test ./internal/proxyworker/localcfg/ -count=1` 通过且首启生成的配置含 `local_key` 且不含 `key`
- [x] 5.6 改 `internal/proxyworker/server.go`：`CommKey: cfg.Keys.Key` 改为 `LocalKey: cfg.Keys.LocalKey`；`internal/proxyworker/forward/manager.go` 的 `Config.CommKey` 改为 `LocalKey`，落库加解密改用它——验证：`grep -rn "CommKey" internal/proxyworker/` 无输出
- [x] 5.7 改 `internal/proxyworker/forward/manager.go` 的 `Restore()`：解密失败文案改为「转发密钥解密失败（节点本地密钥可能已变更）」——验证：文案在源码中出现
- [x] 5.8 改 `internal/proxyworker/rpcserver/server.go`：`GetStatus` 的 `meta_json` 上报 `proxy_stream_key_v1` 特征（新增 `Features` 字段透传）——验证：`grep -n "proxy_stream_key_v1\|FeatureProxyStreamKeyV1" internal/proxyworker/rpcserver/server.go` 有命中
- [x] 5.9 在 `internal/proxyworker/forward/` 下的测试（若无则新建）断言控制帧为三段格式、每个 stream 密钥独立——验证：`go test ./internal/proxyworker/... -count=1` 通过

## 6. SDK：能力常量、配置项与 proto

- [x] 6.1 改 `sdk/workersdk/meta.go`：调整 `FeatureDPKeyV1` 的文档语义为「终端面会话密钥模式（唯一模式）」，新增 `FeatureProxyStreamKeyV1 = "proxy_stream_key_v1"`——验证：`grep -n "FeatureProxyStreamKeyV1" sdk/workersdk/meta.go` 有命中
- [x] 6.2 删 `sdk/workersdk/config.go` 的 `DefaultBeaconKey` 常量及其注释——验证：`grep -rn "DefaultBeaconKey" sdk/ --include=*.go` 无输出（vendor 目录除外）
- [x] 6.3 改 `sdk/proto/ptyworker.proto`：`CreateSessionReq` 删 `data_key_mode` 字段（字段号 5 保留不用），更新注释说明会话密钥为唯一形式——验证：`grep -n "data_key_mode" sdk/proto/ptyworker.proto` 无输出
- [x] 6.4 重新生成 `sdk/proto/ptyworker.pb.go` 与 `ptyworker_grpc.pb.go`——验证：`go build ./sdk/...` 通过且 `grep -n "DataKeyMode" sdk/proto/ptyworker.pb.go` 无输出
- [x] 6.5 同步 `vendor/xuantong/sdk/proto/ptyworker.pb.go` 与 `ptyworker_grpc.pb.go`——验证：`go build ./...` 通过（主仓用 vendor 的 SDK 副本）
- [x] 6.6 改 `sdk/ptyworker/sdk.go` 与 `sdk/ptyworker/run.go`：`dp_key_v1` 特征说明改为「唯一模式」语义；`sdk/ptyworker/example_test.go` 与 `server_test.go` 的特征断言同步——验证：`go test ./sdk/ptyworker/ -count=1` 通过
- [x] 6.7 在 `sdk/proxyworker/` 的 SDK 包中补 `proxy_stream_key_v1` 特征上报（`sdk.go` 的 `Features` 与 `run.go` 的 `featureBindings`）——验证：`go test ./sdk/proxyworker/ -count=1` 通过
- [x] 6.8 `go build ./... && go test ./sdk/... -count=1` 通过——验证：命令退出码 0

## 7. master：fail-closed 编排

- [x] 7.1 改 `internal/master/api/dataplane.go`：删 `dataKeyModeShared` 常量，调整 `capDataPlaneKey` 的语义说明为「终端面会话密钥模式（唯一模式）」——验证：`grep -n "dataKeyModeShared" internal/master/api/` 无输出
- [x] 7.2 在 `internal/master/api/dataplane.go` 新增 `ensurePtySessionKey(hostID, ptyWorkerName string) error`：主机 caps 须含 `dp_key_v1` 且 pty 节点 features 须含 `dp_key_v1`，任一不满足返回可读错误（参照既有 `ensureFileCredHandshake` 的写法）——验证：`go test ./internal/master/api/ -count=1` 通过
- [x] 7.3 在同文件新增 `ensureProxyStreamKey(hostID, proxyWorkerName string) error`：主机 caps 须含 `proxy_stream_key_v1` 且代理节点 features 须含该特征——验证：同上
- [x] 7.4 改 `internal/master/api/pty.go`：删共享密钥模式回落逻辑，改为先调 `ensurePtySessionKey` 再建立会话；能力不足时返回可读错误且不下发 0xB3——验证：`go test ./internal/master/api/ -count=1` 通过
- [x] 7.5 改 `internal/master/api/proxy.go`：在 `CreateForward` 编排中先调 `ensureProxyStreamKey`，能力不足时返回可读错误且不创建转发、不下发 0xB5——验证：同上
- [x] 7.6 复核 `internal/master/api/cmd.go` 的 `redactTaskContent`：0xB3 第 2 段（会话密钥）与 0xB5 第 0/1 段已是 `***`，确认无需改动；per-stream 密钥不经任务内容故无需脱敏——验证：`grep -n '"0xB3"\|"0xB5"' internal/master/api/cmd.go` 两处均为 `***` 脱敏
- [x] 7.7 在 `internal/master/api/` 的测试中新增用例：主机 caps 缺 `dp_key_v1` 时终端编排被拦截、缺 `proxy_stream_key_v1` 时代理编排被拦截（参照既有 `filemgr_test.go` 的写法）——验证：`go test ./internal/master/api/ -count=1` 通过

## 8. 配置与命令行清理

- [x] 8.1 处理 `cmd/pty_worker/main.go`、`cmd/proxy_worker/main.go`、`cmd/fileworker/main.go` 的 `--beacon-key`：不再消费该参数，改为**同名旗标显式拒绝桩**（传入即非 0 退出并说明已移除），删除长度校验与「keys.key 仍为内置默认值」的提示日志——验证：带 `--beacon-key` 启动退出码非 0；`grep -rn "beacon-key" cmd/` 仅命中拒绝桩（对应 deployment-bootstrap「MUST 不再被接受并说明已移除」场景）
- [x] 8.2 同 8.1 处理 `cmd/http_bind_worker/main.go` 的 `--beacon-key`——验证：带参数启动退出码非 0，且不创建/改写配置文件
- [x] 8.3 改 `internal/fileworker/localcfg/localcfg.go`：删 `Keys.Key` 字段与长度校验——验证：`grep -n "Keys.Key" internal/fileworker/` 无输出
- [x] 8.4 改 `internal/ncworker/localcfg/localcfg.go`：删 `Keys.Key` 字段与缺省填充——验证：`grep -n "Keys.Key" internal/ncworker/` 无输出
- [x] 8.5 确认存量配置中残留的 `keys.key` 字段被忽略而非报错（缺失即缺省），存量配置文件仍可启动——验证：`go test ./internal/fileworker/localcfg/ ./internal/ncworker/localcfg/ -count=1` 通过

## 9. 文档同步

- [x] 9.1 改 `CLAUDE.md` 的「部署约定」段：删除 http_bind_worker / pty_worker / proxy_worker 三者 `keys.key` 必须一致的要求，说明各节点不再持有需要跨进程对齐的通讯密钥——验证：`grep -n "keys.key" CLAUDE.md` 无「必须一致」类表述
- [x] 9.2 改 `CLAUDE.md` 的任务类型表：0xB3 第 2 段说明为「32 位十六进制会话密钥（pty_worker 按会话铸发）」，0xB5 说明数据帧密钥由代理节点按 stream 下发——验证：表中两项表述与 `docs/rpc-spec.md` 一致
- [x] 9.3 改 `CLAUDE.md` 的「后门协议契约」段：补充终端面与代理面的密钥来源说明（节点铸发、master 只转发）——验证：段落存在且与实现一致
- [x] 9.4 改 `docs/rpc-spec.md`：更新 0xB3 / 0xB5 的密钥来源章节与数据面密钥来源总述——验证：`grep -n "config.KEY\|部署级 keys.key" docs/rpc-spec.md` 无过时表述
- [x] 9.5 同步 SDK 分发副本 `sdk/docs/rpc-spec.md`——验证：`diff` 对应章节与 `docs/rpc-spec.md` 一致
- [x] 9.6 检查前端是否硬编码了 `dp_key_v1` 或共享密钥模式展示（`grep -rn "dp_key_v1\|共享密钥" web-client/src/`），如有则同步——验证：grep 无命中或前端展示与新语义一致
- [x] 9.7 改 `docs/deployment.md`：删除 `--beacon-key` 的引导示例与参数表条目，补充「已移除、传入即报错」说明——验证：`grep -n "beacon-key" docs/deployment.md` 仅剩拒绝说明，不再把它列为可用参数

## 10. 一致性校验与收尾

- [x] 10.1 跑一致性 grep 确认**生产代码无引用**：`config.KEY` 仅命中 `beacon_parity_test.go` 的防回归断言串；`dp_secret` / `DefaultBeaconKey` / `SharedKeyMode` / `commKey` / `CommKey` / `keys.key` 在 `internal/`、`pkg/`、`sdk/` 均无命中；`cmd/` 中的 `beacon-key` 仅命中显式拒绝桩提示——验证：grep 结果符合上述范围，无真实消费点
- [x] 10.2 跑 `go build ./... && go test ./... -count=1`：构建通过；VM（Linux）全量测试 37 个包通过，仅 `internal/master/deploy` 的 `TestUploadWritesAndVerifies` / `TestUploadDetectsChecksumMismatch` 报 EOF——该包本变更零改动（`git diff c2e5a14..d239801 -- internal/master/deploy` 为空），属 `add-worker-deployer` 既有测试问题，记入验收报告
- [x] 10.3 跑 `openspec validate --all` 确认 delta 合法——验证：命令退出码 0
- [x] 10.4 Windows 实机补验（2026-11-20 完成）：平台部署在 Ubuntu 测试虚拟机 `192.168.178.155`，被控端为本机 Windows 11 amd64（`DESKTOP-1AM242Q`）。终端面 0xB3 会话密钥为 32 位十六进制、命令回显正常；代理面 0xB5 控制帧为三段 `open|<token>|<stream_key>`、两条并发 stream 各自回显且密文抓包无明文；用改造前载荷上线后终端/代理编排均被 fail-closed 拦截且无任务/会话副作用。证据见 `docs/verification-2026-11-20-remove-deployment-beacon-key.md`——验证：报告逐项给出可复核的命令输出与库查询结果
- [x] 10.5 修复 `internal/httpworker/httplisten/e2e_beacon_test.go` 中两处已删除字段 `builder.Builder.Key` 的赋值（`-tags e2e` 编译回归）——验证：`go vet -tags e2e ./internal/httpworker/httplisten/` 退出码 0
- [x] 10.6 归档后复核基线规格，修正 delta 未覆盖的三处旧表述：`rpc-contract` 的 `CreateSessionReq.data_key_mode` 段、`pty-terminal` 的“16 位连接密钥”与“按编码形式选模式”、`console-webui` 的“16 位会话密钥”措辞——验证：`openspec validate --all` 31/31 通过

## Workflow follow-up

- 实施完成后按项目规范执行 `/opsx:archive remove-deployment-beacon-key`，把 delta 合并回 `openspec/specs/` 成为新的事实来源；归档后 grep 基线确认旧标识（`config.KEY`、`共享密钥模式`、`--beacon-key`）已无残留。**已执行**（2026-11-20）：归档为 `2026-11-20-remove-deployment-beacon-key`，delta 已合并进 `beacon-protocol` / `data-plane-cipher` / `deployment-bootstrap` / `proxy-forward` / `pty-terminal`；归档后 `openspec validate --all` 31/31 通过。
- 实机端到端验证（需用户环境配合）：终端面申请超级终端应正常；代理管理页新建转发后外部客户端应双向通；拿旧载荷申请终端/代理应被拦截并提示重新编译。**已完成**（2026-11-20 Windows 实机，见 `docs/verification-2026-11-20-remove-deployment-beacon-key.md`），失败路径与无副作用复核均已通过。
