# Tasks

## 1. 协议原语与 fileworker 数据面

- [x] 1.1 `pkg/routes/layout.go` 增加 `IdxStage = 5` 与注释「stage 分段拉取」，`DataCount` 保持 7，验证：`go build ./pkg/routes` 通过且 `grep -n IdxStage pkg/routes/layout.go` 显示下标 5。
- [x] 1.2 `pkg/proto/httpworker.proto` 的 `GenerateShellcodeRsp` 增加 `int64 size_bytes = 5`、`string sha256 = 6`，`HostInfoMsg` 增加 `string caps = 16`，运行 `bash pkg/proto/protogen.sh` 重新生成，验证：`go build ./pkg/proto` 通过且生成物包含 `SizeBytes`/`Sha256`/`Caps`。
- [x] 1.3 `internal/fileworker/server.go` 的 `runBeacon` 注册 `v1.GET(r[routes.IdxStage], h.StagePull)`，验证：启动 fileworker 后对随机 RAPI[5] 路由发起 GET 不返回安全狗伪装页。
- [x] 1.4 `internal/fileworker/beaconapi/stage.go` 新增 `StagePull`：512 KiB 分片、CRC32 IEEE 前缀校验、`X-Stage-Total`/`X-Stage-Offset`/`X-Stage-CRC32`、显式 `Content-Length`、诱饵与索引 single-flight，验证：`go build ./internal/fileworker/beaconapi` 通过。
- [x] 1.5 `internal/fileworker/beaconapi/stage_test.go` 覆盖首片、校验和续传、错误校验和诱饵、缺载荷、非对齐/越界 offset、大载荷无 chunked、索引失效、`CRC32("123456789")==0xCBF43926`，验证：`go test ./internal/fileworker/beaconapi -run TestStage -v` 全部通过。
- [x] 1.6 `internal/fileworker/rpcserver/server.go` 的 `pullableBucket` 增加 `storage.BucketShellcode`，`GenerateShellcode` 回包填 `SizeBytes` 与 `Sha256`，验证：`go test ./internal/fileworker/rpcserver` 通过且 shellcode PULL 授权不再返回「该分区不开放被控端拉取」。
- [x] 1.7 `internal/fileworker/beaconapi/pull.go` 在 `streamObject` 完成后关闭连接（`return`），并补测试，验证：`go test ./internal/fileworker/beaconapi -run TestWSPull` 通过，客户端读取以连接关闭结束。

## 2. stager 编译与 C 源码

- [x] 2.1 `internal/httpworker/builder/builder.go` 的 `checkDataPlane` 增加数据面路由条数/下标保护，`internal/httpworker/builder/shellcode.go` 的 `ShellcodeStager` 用 `"/api/v1" + b.Data[routes.IdxStage]` 替换 `ROUTESTRING`，验证：`go test ./internal/httpworker/builder` 通过。
- [x] 2.2 `internal/httpworker/builder/beacons/http/ShellCode/C/shellcode.c` 重写为多请求分段：CRC32 增量、`offset/checksum` 查询、`Content-Length`/`X-Stage-Total`/`X-Stage-Offset`/`X-Stage-CRC32` 解析、`SO_RCVTIMEO/SNDTIMEO`、重试、最终 CRC 校验、旧 `/getcode` 回退，验证：`x86_64-w64-mingw32-gcc` 编译通过（本机无 mingw，以 2.3 的源码断言替代，最终由 Docker 的 http_bind_worker 构建验证）。
- [x] 2.3 `internal/httpworker/builder` 增加 stager 生成测试：断言源码被替换为含 RAPI[5] 的路径、路由不足时返回错误、旧 JSON 回退分支存在，验证：`go test ./internal/httpworker/builder -run TestStager` 通过。

## 3. 四棵 Beacons 模板树

- [x] 3.1 `internal/httpworker/builder/beacons/http/Windows/core/send.go` 增加 Hostinfo `caps:"proc_inject_v1"`、`0xB4` 分支与未知任务默认回报，验证：模板目录内 `go build ./...` 通过。
- [x] 3.2 `internal/httpworker/builder/beacons/http/Windows/core/fileopt.go` 新增 `HttpPullToMemory`：按任务路由调用 `sendRequest` 的 check/work/end、流式 hex 解码（奇数半字节）、原始 hex SHA256、64 MiB 上限、HTTP 超时，验证：模板目录内 `go build ./...` 通过。
- [x] 3.3 `internal/httpworker/builder/beacons/http/Windows/core/process.go` 新增 `InjectShellcode`（五段解析、sha 校验后复用同名子进程注入），并修复 `GetRemoteShellCode` 按 `Totalsize` 终止，验证：模板目录内 `go build ./...` 通过。
- [x] 3.4 `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/{send.go,fileopt.go,process.go}` 同步 3.1–3.3，验证：两棵 Windows 树的对应文件/函数 `diff` 一致（`core/bof` 保持逐字节一致）。
- [x] 3.5 `internal/httpworker/builder/beacons/http/{Linux,ShellCode/Linux}/core/send.go` 增加 `0xB4` 明确回报「Linux暂不支持该功能！」与未知任务默认回报，验证：两棵 Linux 模板目录内 `go build ./...` 通过且 `grep -n 0xB4` 显示拒绝分支。
- [x] 3.6 `internal/httpworker/builder` 增加模板一致性测试：两棵 Windows 树 `process.go`/`send.go` 的 0xB4 与 caps 行为一致、两棵 Linux 树拒绝 0xB4，验证：`go test ./internal/httpworker/builder -run TestBeacon` 通过（实际测试名 `TestProcInjectTemplatesStayInSync` / `TestLinuxTemplatesRejectProcInject`）。

## 4. master 台账、注入接口与审计

- [x] 4.1 `pkg/model/payload.go` 新增 `PayloadArtifact`（监听器索引、文件节点、kind、对象 key、文件名、Size、SHA256、生成人/时间），`pkg/model/db.go` 加入 `CenterModels()`，验证：`go test ./pkg/model` 通过且 AutoMigrate 后存在 `payload_artifact` 表。
- [x] 4.2 `pkg/model/audit.go` 增加 `AuditActionInjectShellcode` 与「注入 Shellcode」标签，验证：`go test ./pkg/model` 通过且 `AuditActionLabel` 返回中文标签。
- [x] 4.3 `pkg/model/c2.go` 的 `HostInfo` 增加 `Caps` 列，`internal/httpworker/httplisten/handlers.go` 的上线更新写入 `caps`，验证：`go test ./internal/httpworker/httplisten -run TestAlive` 通过。
- [x] 4.4 `internal/httpworker/rpcserver/server.go` 的 `toProto` 透出 `Caps`，验证：`go test ./internal/httpworker/rpcserver` 通过。
- [x] 4.5 `internal/master/api/shellcode.go` 生成成功后先写 `payload_artifact` 台账（监听器、文件节点、size_bytes、sha256），失败只记日志，验证：`go test ./internal/master/api -run TestShellcode` 通过。
- [x] 4.6 新增 `internal/master/api/inject.go` 与 `internal/master/api/console.go` 路由：`GetHostInfo` 校验在线/Windows amd64/caps、按监听器取最新产物、取文件节点 HTTP 拉取路由、`GrantTransfer` 铸发 shellcode PULL token、下发五段 0xB4，验证：`go test ./internal/master/api -run TestInject` 覆盖成功、无产物/无摘要、旧后门、Linux、节点不可达。
- [x] 4.7 `internal/master/api/tasksummary.go` 增加 0xB4 摘要，`internal/master/api/cmd.go` 扩展任务内容脱敏（0xB4 只留 PID；0xA5/0xA6/0xB3 凭证段打码），`internal/master/api/audit.go` 增加 `/c2/inject` 规则，验证：`go test ./internal/master/api` 通过且断言响应不含 token/路由/sha。

## 5. 控制台

- [x] 5.1 `web-client/src/api/hosts.js` 新增 `injectShellcode(id, pid)` 与进程列表获取封装，验证：`cd web-client && npm test` 通过。
- [x] 5.2 `web-client/src/views/host/detail.vue` 增加「注入 Shellcode」入口与进程选择弹窗，成功后刷新任务日志，验证：`cd web-client && npm run build` 通过。
- [x] 5.3 `web-client/src/api/normalize.js` 与测试：0xB4 任务内容只显示 PID，0xA5/0xA6/0xB3 凭证段脱敏，验证：`cd web-client && npm test` 通过。

## 6. 文档、协议同步与集成验证

- [x] 6.1 `docs/rpc-spec.md` 更新 RAPI[5] 下标语义、stage 分段协议、0xB4 五段内容、caps 字段、`GrantTransfer` shellcode 策略与 `WSPull` 收尾，验证：`grep -n 'IdxStage\|0xB4\|X-Stage\|caps' docs/rpc-spec.md` 显示新增说明。
- [x] 6.2 `CLAUDE.md` 更新数据面下标、任务类型与内容、shellcode 桶策略、stager 生成顺序与注入流程，验证：`grep -n '0xB4\|RAPI\[5\]\|stage' CLAUDE.md` 显示更新后的表述。
- [x] 6.3 全量验证：`go build ./...`、`go test ./...`、`openspec validate --all`、`cd web-client && npm test && npm run build` 全部通过，验证：命令退出码为 0。
- [x] 6.4 确认同步面完整：`git diff --stat` 包含 `pkg/proto/`、`docs/rpc-spec.md`、四棵模板树与 `ShellCode/C`，验证：diff 清单与 proposal 的 Impact 一致。

## Workflow follow-up

- 实施前完成 `stager-windows-payload-binding` 的 4.3 控制台回归并归档；建议同时归档已 30/30 的 `pty-worker-super-terminal`，以同步主 spec 的 0xB3 文本。
- 本变更的 MODIFIED delta 已合并 `windows-bof-loader` 的模板树文本与 pty delta 的 0xB3 文本；实施期间该变更若归档，需复核主 spec 再合并。
- 实施完成、tasks 全部勾选后运行 `/opsx:archive "http-staged-shellcode-delivery"`，归档摘要说明行为变化而非文件清单。
