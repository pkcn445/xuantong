# Tasks

## 1. proto 服务改名（破坏性）

- [x] 1.1 `pkg/proto/httpworker.proto` → `pkg/proto/listenerworker.proto`：`service HttpWorkerService` 改为 `ListenerWorkerService`；**消息名与字段全部不变**；服务头注释重写为「通用监听器契约——master 拼好任务内容经本服务下发与取果；监听器与后门之间的协议、传输、加密与上线握手由实现者自行定义，本契约不约束」；删除引用不存在的 `WebSocketWorkerService` 的过时注释；`GetProfile`/`SetProfile` 标注为「可选、HTTP 专属」（验证：`grep -n "service " pkg/proto/listenerworker.proto` 显示 `service ListenerWorkerService`；消息名与改动前逐字一致）
- [x] 1.2 `pkg/proto/common.proto`：`enum WorkerKind` 的 `WORKER_HTTP` 改为 `WORKER_LISTENER`（**枚举数值不变**）（验证：`git diff pkg/proto/common.proto` 只显示标识改名）
- [x] 1.3 `pkg/proto/protogen.sh`：更新头注释与文件清单（`httpworker.proto` → `listenerworker.proto`），重新生成 `pkg/proto/listenerworker.pb.go` 与 `listenerworker_grpc.pb.go`，删除旧的 `httpworker.pb.go` / `httpworker_grpc.pb.go`（验证：`ls pkg/proto/` 只剩新文件；`go build ./pkg/proto/` 通过）
- [x] 1.4 全仓引用替换：`pb.HttpWorkerServiceClient` → `pb.ListenerWorkerServiceClient`、`pb.NewHttpWorkerServiceClient` → `pb.NewListenerWorkerServiceClient`、`pb.RegisterHttpWorkerServiceServer` → `pb.RegisterListenerWorkerServiceServer`、`pb.UnimplementedHttpWorkerServiceServer` → `pb.UnimplementedListenerWorkerServiceServer`（验证：`grep -rn "HttpWorkerService" --include="*.go" .` 零命中；`go build ./...` 通过）

## 2. 台账 kind 迁移与节点类别分派

- [x] 2.1 `pkg/model/worker.go`：`MigrateWorkerKind` 的注释更新（迁移目标类别改为监听器节点类别），确认迁移对 `spec` 的改写条件适配「http→listener 保持 spec=http/v1」（验证：单测断言迁移后 kind=listener、spec=http/v1、密钥密文与备注不变；二次执行零变更）
- [x] 2.2 `internal/master/server.go`：启动期迁移链追加 `MigrateWorkerKind("http", "listener", "http/v1", "http/v1")` 与 `MigrateWorkerKind("c2", "listener", "c2/v1", "http/v1")`（验证：启动日志打印迁移条数；带存量库的 master 启动后 `worker` 表无 `kind='http'` 行）
- [x] 2.3 `internal/master/registry/registry.go`：`KindHttp` 改为 `KindListener = "listener"`；`KindOf` 枚举映射同步（`pb.WorkerKind_WORKER_LISTENER`）；`normalizeKind` 接受 `listener` 并对自述 `http` 返回「旧版监听器、需同批升级」的可读错误（验证：`registry` 单测覆盖五类 kind 归一化与旧标识报错）
- [x] 2.4 `internal/master/registry/registry.go`：`Discover` 的探测序列用 `ListenerWorkerService` 替换原 Http 位；全部 Unimplemented 的错误文案点明旧版监听器需同批升级（验证：单测断言探测到 ListenerWorkerService 时 kind=listener）
- [x] 2.5 `internal/master/registry/registry.go`：`AddNode` 白名单换 `listener`；`CallHttp`/`CallHttpOptional` → `CallListener`/`CallListenerOptional`；`ProbeHttp` → `ProbeListener`；`HttpMetaOf` → `ListenerMetaOf`（解析家族级 `ListenerMeta`）（验证：`go build ./...` 通过；`grep -rn "CallHttp\|KindHttp" internal/` 零命中）
- [x] 2.6 `internal/master/registry/registry.go`：`applyStatus`/`StoreCapability`/`normalizeCapability`/`CapabilityOf`/`EffectiveCapability` 改按 `listener`；**`EffectiveCapability` 改为「节点自述优先」**——自述清单即该节点的操作集合，不与内置缺省合并；未自述（为空或解析失败）才回落内置缺省（验证：单测断言自述清单裁剪掉 `host.inject` 后，工具目录不含该操作；旧节点未自述时仍含内置操作）
- [x] 2.7 `internal/master/api/**`：`registry.KindHttp` 引用全部改为 `registry.KindListener`；`host.go` 的 `httpWorkerName` → `listenerName`、`EndpointList` 的类别参数同步；`worker_profile.go` 的 `resolveHttpWorker` → `resolveListenerWorker` 且改用 `ParseListenerMeta` 读 `features`（验证：`grep -rn "KindHttp" internal/` 零命中；`go build ./...` 通过）
- [x] 2.8 `internal/master/api/host.go`：`ServerAddr` 改用 `ParseListenerMeta` 读 `public_addr`（HTTP 监听器与其它协议监听器同路径）（验证：`go build ./...` 通过；单测断言 meta 解析出回连地址）

## 3. 内置 HTTP 监听器身份变更

- [x] 3.1 `internal/httpworker/rpcserver/server.go`：改嵌 `pb.UnimplementedListenerWorkerServiceServer`、注册 `pb.RegisterListenerWorkerServiceServer`；`GetStatus` 自报 `kind="listener"`、`spec="http/v1"` 不变（验证：`grep -n "kind" internal/httpworker/rpcserver/server.go` 显示 `listener`；`go build ./internal/httpworker/...` 通过）
- [x] 3.2 `internal/httpworker/rpcserver/`：能力清单 kind 改 `listener`（`workersdk.CapKindListener`），操作集与风险档不变（验证：`grep -rn "CapKindHTTP" internal/` 零命中；节点探活后台账 `capability_json` 的 `worker.kind` 为 `listener`）
- [x] 3.3 确认 `internal/httpworker/` 的 transport / hostmgr / builder / localcfg 与 `cmd/http_bind_worker` 零改动（验证：`git diff --stat internal/httpworker/` 只含 rpcserver 文件）

## 4. pkg/workersdk 底座

- [x] 4.1 `pkg/workersdk/capability.go`：`CapKindHTTP` → `CapKindListener = "listener"`；内置监听器清单的 `Worker.Kind` 改 `listener`、`Spec` 保持 `http/v1`；操作集与风险档不变（验证：`pkg/workersdk` 单测更新后全绿）
- [x] 4.2 `pkg/workersdk/meta.go`：新增家族级 `ListenerMeta{PublicAddr, Protocol, Features, Extra}` 与 `MarshalListenerMeta`/`ParseListenerMeta`（`Extra` 为 `map[string]json.RawMessage`，容忍未知字段）；`HttpMeta` 保留（内置 HTTP 监听器继续用它上报控制面路由与塑形摘要）（验证：单测断言 `HttpMeta` 与 `ListenerMeta` 两种形态都能被 `ParseListenerMeta` 解析出 `public_addr` 与 `features`）
- [x] 4.3 `pkg/workersdk/capability.go`：`BuiltinCapability` 的 kind 分派覆盖新 kind 值（验证：`grep -n "CapKindListener" pkg/workersdk/capability.go` 命中；单测断言 `BuiltinCapability(CapKindListener)` 非空且 `worker.kind == "listener"`）

## 5. SDK 包替换：sdk/httpworker → sdk/listenerworker

- [x] 5.1 新建 `sdk/listenerworker/sdk.go`：`Kind = "listener"` 常量；`Service` 接口九方法不变（`ListHosts`/`GetHostInfo`/`RemoveHost`/`SetHostRemark`/`SendCommand`/`GetTaskResults`/`ClearTaskResults`/`GetFileDir`/`ModConfig`）；包文档明示「SDK 只覆盖 master RPC 控制面，监听器与后门的交互（协议、传输、加密、上线握手）完全由实现者定义」（验证：`go build ./sdk/listenerworker` 通过；`go doc` 可见）
- [x] 5.2 `sdk/listenerworker/sdk.go`：`Options` 去掉 `Routes`/`Profile`，新增 `Protocol`（必填，形如 `<协议名>/v<主版本>`）、`ExtraMeta`（协议专属公开元数据）；`Capability` 语义为**整体采用**（nil → 基础清单；非 nil → 整份校验）；`Features` 与 `Stats` 保留（验证：单测断言 `Protocol` 缺失或格式非法时启动失败并给出格式要求与示例）
- [x] 5.3 `sdk/listenerworker/sdk.go`：可选接口只保留 `PagedLister` 与 `Builder`（协议无关）；**`ProfileService` 移除**（HTTP 塑形专属，内置节点能力，不进通用 SDK）（验证：`grep -rn "ProfileService" sdk/listenerworker/` 零命中；`grep -rn "ProfileService" sdk/` 仅其它包无命中）
- [x] 5.4 `sdk/listenerworker/server.go`：适配层注册 `pb.ListenerWorkerServiceServer`；`GetStatus` 组装 `kind=listener`、`spec=Options.Protocol`、`meta_json` 用 `MarshalListenerMeta`（含 `public_addr`/`protocol`/`features`/`extra`）、`capability_json` 按整体采用语义产出；未实现的可选接口回 `codes.Unimplemented`（验证：契约测试逐个断言未实现时返回 `UNIMPLEMENTED`、实现后正常转发）
- [x] 5.5 `sdk/listenerworker/run.go`：`Config` 只含 `node.Base`（去掉 `Routes`）；缺省配置文件 `./listener_sdk.json`、缺省 `rpc_listen` 独立端口；`Run`/`New`/`RegenKey` 两层入口保留；`featureBindings` 只剩 `builder_v1` 一条（验证：`go build ./sdk/listenerworker` 通过；`Run` 在测试里起真实监听并能被 `pkg/rpc` 客户端打通）
- [x] 5.6 `sdk/listenerworker/server_test.go` + `example_test.go`：契约测试（`GetStatus` 组装 kind=listener/spec=声明的协议、能力清单合法性与类别/协议一致性、未实现可选接口回 `UNIMPLEMENTED`、错令牌 `Unauthenticated` 正确令牌放行）+ 可编译示例（用 `tcp/v1` 演示最小接入）（验证：`go test ./sdk/listenerworker` 全绿）
- [x] 5.7 删除 `sdk/httpworker/` 目录（验证：`ls sdk/` 无 `httpworker`；`grep -rn "sdk/httpworker" .` 零命中）
- [x] 5.8 `sdk/internal/node/node.go`：`CapabilityJSON` 增加「整体采用」入口（校验 kind/spec 一致性 + `ValidateCapabilityManifest`，不与内置合并），保留既有并集合并入口供其余四包使用（验证：其余四包测试不受影响；`sdk/internal/node` 单测断言自述 kind 不符时启动失败）

## 6. 前端

- [x] 6.1 `web-client/src/utils/format.js`：类别集合与标签映射更新（`http` → `listener`，标签「监听器节点」）（验证：`npm run lint` 通过；单测断言新 kind 的标签正确）
- [x] 6.2 `web-client/src/store/index.js`：`listeners` getter 改按 `kind === 'listener'` 过滤（验证：`npm run test` 通过）
- [x] 6.3 `web-client/src/views/host/index.vue`、`views/log/index.vue`：kind 判定改为 `listener`（验证：`npm run lint && npm run test` 通过）
- [x] 6.4 `web-client/src/views/worker/index.vue`：kind 判定改为 `listener`；HTTP 专属面板（流量塑形配置编辑器、控制面路由摘要）按 `spec === 'http/v1'` 收窄，其它协议监听器节点只展示通用信息与协议标识（验证：`npm run lint && npm run test` 通过；e2e 覆盖节点列表渲染）
- [x] 6.5 更新前端单测与 e2e 夹具里的 worker kind 桩数据（`http` → `listener`）（验证：`npm run test` 与 `npm run test:e2e` 全绿）

## 7. 文档同步

- [x] 7.1 `docs/rpc-spec.md`：服务改名 `HttpWorkerService` → `ListenerWorkerService`；kind 改为 `listener`、spec 承载协议身份；契约表述重构（master 不关心监听器与后门的交互方式）；补充同批升级注意与旧节点探测错误提示（验证：通读 §3 与升级章节，与 proto 逐条一致）
- [x] 7.2 `CLAUDE.md`：进程表与 RPC 规范清单更新（`HttpWorkerService` → `ListenerWorkerService`、监听器节点 kind 说明）；`pkg/proto` 说明同步（验证：全仓 `grep -rn "HttpWorkerService" *.md docs/` 零命中或仅历史说明）
- [x] 7.3 `sdk/README.md`：包表更新（`sdk/listenerworker` 行：类别 `listener`、规范标识由开发者声明、服务 `ListenerWorkerService`）；边界章节强调监听器与后门交互自定；可选能力与特征表更新（去掉 `ProfileService` 行）（验证：示例代码与实际 API 逐字一致，能被 `go vet` 编译）
- [x] 7.4 同步更新 `openspec/specs/worker-sdk/spec.md` 等既有规格中引用旧包名与旧服务名的段落（在归档阶段由 delta 合并覆盖，必要时人工校订）（验证：`openspec validate --all` 通过）

## 8. 集成验证

- [x] 8.1 `go build ./...`、`go vet ./...`、`go test ./...` 全绿；`gofmt -l sdk internal pkg` 无输出（验证：三条命令输出）
- [x] 8.2 `cd web-client && npm run lint && npm run test` 全绿；涉及节点/主机/生成器页面交互 → `npm run test:e2e`（验证：命令输出）
- [x] 8.3 全仓无残留旧标识：`grep -rn "HttpWorkerService\|KindHttp\|sdk/httpworker" --include="*.go" --include="*.vue" --include="*.js" --include="*.md" .` 零命中（验证：grep 输出）
- [x] 8.4 手工端到端（内置 HTTP 监听器）：起 master + http_bind_worker → 台账自动迁移为 `kind=listener` → 探活后节点在线 → 主机列表、命令下发、任务日志、生成器菜单、流量塑形配置编辑器全链路走通（验证：控制台逐项确认）
- [x] 8.5 手工端到端（第三方协议监听器）：用 SDK 写一个最小 `tcp/v1` mock 监听器 → master 前端添加成功（识别为监听器节点、规范标识 tcp/v1）→ 假主机出现在主机管理 → 下发指令与取回结果成功 → 未实现分页/编译时对应入口降级且不污染离线原因 → MCP 工具目录按其自述能力清单出现（验证：控制台逐项确认）
- [x] 8.6 `openspec validate --all` 通过（既有 5 个 spec 的 strict 基线失败不得新增）（验证：命令输出中无本次新增的失败项）

## 9. 塑形配置回归监听器自治（移除 master 下发通道）

- [x] 9.1 `pkg/proto/listenerworker.proto`：从 `service ListenerWorkerService` 删掉 `rpc GetProfile` / `rpc SetProfile` 两行与其注释块，删掉 `ProfileReq` / `ProfileRsp` / `SetProfileReq` 三个消息（验证：`grep -n "Profile" pkg/proto/listenerworker.proto` 只剩一行说明性注释）
- [x] 9.2 跑 `pkg/proto/protogen.sh` 重新生成 `listenerworker.pb.go` / `listenerworker_grpc.pb.go`（验证：`go build ./pkg/proto/` 通过；`grep -rn "ProfileReq" pkg/proto/` 零命中）
- [x] 9.3 SDK 清理：`sdk/listenerworker/server.go` 删两个 `UNIMPLEMENTED` 桩方法、`server_test.go` 删对应断言、`sdk/internal/node/node.go` 注释里的 `FeatureProfilePush` 示例改为 `FeatureBuilderV1`（验证：`go test ./sdk/...` 全绿；`grep -rn "Profile" sdk/` 只剩 README 文字）
- [x] 9.4 `internal/httpworker/rpcserver/server.go`：删 `GetProfile` / `SetProfile` 两个方法与 `Server` 上的 `Profile` / `SaveProfile` / `ApplyProfile` 三个字段；`GetStatus` 去掉塑形摘要，`features` 只留 `builder_v1`（验证：`go test ./internal/httpworker/...` 全绿）
- [x] 9.5 `internal/httpworker/server.go`：删注入的 `SaveProfile` / `ApplyProfile` 闭包与 `Profile:` 赋值，保留启动期的应用路径（`handler.SetProfile` / `bld.SetProfile` / `remountControlPlane`）（验证：`go build ./internal/httpworker/...` 通过）
- [x] 9.6 `internal/httpworker/localcfg/localcfg.go` + `server.go`：加 `profile_applied` 快照段与启动比对告警（对称字段变更 → 系统日志点名失联字段并提示重新生成载荷）（验证：`internal/httpworker/profile_snapshot_test.go` 三个用例全绿：对称字段变更告警、仅编译期字段不告警、重启后不重复告警）
- [x] 9.7 `pkg/beaconprofile`：`push.go` → `impact.go`，删 `PushableRedact` / `KeepLocalMaterial` / `PushableJSON` / `ImpactJSON` / `ParseImpact` 与 `Summary` / `Profile.Summary()` / `ProfileVersion`，保留 `DiffClassify`（验证：`go test ./pkg/beaconprofile/` 全绿）
- [x] 9.8 `pkg/workersdk/meta.go`：删 `HttpMeta.Profile` 字段与 `FeatureProfilePush` 常量（验证：`go test ./pkg/workersdk/` 全绿）
- [x] 9.9 master：删 `internal/master/api/worker_profile.go`(+test)、`console.go` 的两条 `permPost`、`audit.go` 的审计映射、`pkg/model/audit.go` 的动作常量与标签、`mcp_tools_worker.go` 的两个 MCP 工具、`host.go` 的塑形摘要透出（验证：`grep -rn "worker/profile\|WorkerProfile\|AuditActionWorkerProfileSet" internal/ pkg/` 零命中；`go test ./internal/master/...` 全绿）
- [x] 9.10 重新生成 MCP 工具目录快照（验证：`go test ./internal/master/api/ -run TestMcpToolsListSnapshot` 通过；快照里无 `worker.profile`）
- [x] 9.11 前端：删 `ProfileShapingEditor.vue`、`utils/profileImpact.js`、`api/workers.js` 的两个 API 函数、`api/normalize.js` 的 `profile` 映射、`views/worker/index.vue` 的编辑器块与相关计算属性/方法/样式（验证：`npm run lint && npm run test` 通过）
- [x] 9.12 前端夹具与单测：清理 `e2e/fixtures/{index.js,mockApi.js}` 与 `api/__tests__/normalize.test.js`（验证：`npm run test:e2e` 全绿）
- [x] 9.13 文档：`docs/rpc-spec.md`（删塑形下发节，改写为「监听器本地配置 + 重启生效」）、`docs/mcp-tools.md`（删两个工具，工具数 98→96、受保护路由 89→87）、`CLAUDE.md`、`sdk/README.md`、`docs/architecture_gen.py` + `docs/architecture.svg` 同步（验证：全仓 `grep -rn "profile_push\|worker.profile\|GetProfile\|SetProfile" *.md docs/ sdk/` 零命中，除历史归档目录）
- [x] 9.14 OpenSpec：按 F1-F8 更新 proposal / design / deltas 与本组任务（验证：`openspec validate --all` 通过，无新增 strict 基线失败）
