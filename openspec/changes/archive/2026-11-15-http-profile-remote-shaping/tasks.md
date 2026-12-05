# Tasks

## 1. 协议面(proto 与规范文档)

- [x] 1.1 `pkg/proto/httpworker.proto`:HttpWorkerService 增加可选方法 `GetProfile(ProfileReq) returns (ProfileRsp)` 与 `SetProfile(SetProfileReq) returns (ProfileRsp)`,新增消息 `ProfileReq{}`、`ProfileRsp{ok,message,profile_json,profile_version,impact_json}`、`SetProfileReq{profile_json,confirm_break}`,注释写明可下发子集语义与 UNIMPLEMENTED 降级(验证:`grep -n "GetProfile\|SetProfile" pkg/proto/httpworker.proto` 命中方法与消息)
- [x] 1.2 运行 `pkg/proto/protogen.sh` 重新生成 pb 文件(验证:`go build ./...` 通过,`httpworker_grpc.pb.go` 出现两方法的客户端/服务端桩)
- [x] 1.3 同步更新 `docs/rpc-spec.md` §3.2:方法表加两行 + 新「塑形配置下发」小节(可下发子集与影响分类表、confirm_break、先落盘再热应用、impact/applied 回显、features 声明与降级语义)(验证:`grep -n "SetProfile" docs/rpc-spec.md` 命中方法行与小节)

## 2. 塑形 schema 与分类(pkg/beaconprofile)

- [x] 2.1 `pkg/beaconprofile/profile.go`:`Transport`/`Response` 增加 `ExtraFields map[string]string`;新增 `Shapes{Alive,Heartbeat,Result,Process,FileDir}` 与 `RouteShape{Suffixes}`、`HeartbeatShape{Suffixes,MethodGET,QueryField}`;`Default`/`ApplyDefaults`/`Normalize` 补缺省(QueryField 缺省 `q`、MethodGET 缺省 false、Suffixes 空切片)(验证:`go test ./pkg/beaconprofile/` 既有用例全绿)
- [x] 2.2 `Validate` 扩展:后缀字符集 `[A-Za-z0-9._~/-]`、禁 `..`、单条 ≤64、每池 ≤8;`QueryField` 复用信封字段字符约束;`extra_fields` 字段名与信封字段互斥且通过 header 名校验、值禁 CR/LF(验证:新增表驱动用例覆盖合法/非法后缀、互斥冲突、CRLF 注入)
- [x] 2.3 新增 `PushableRedact(p) Profile`(剔除 tls/rsa_key_file/rsa_bits/beacon_salt 并保留其余)与 `DiffClassify(old,new) map[string][]string`(listener/compile/remount/wire_break 四类;`padding.max_bytes` 变小或变化均归 wire_break;信封/编码/前缀/method/status_ok/身份头归 wire_break;shapes 归 remount;其余按 design D2 表)(验证:单测覆盖每类至少两字段与「不可下发字段变更不计入分类」)
- [x] 2.4 新增 `ProfileVersion = "profile/v2"` 常量与 `ImpactJSON` 序列化帮助函数(验证:单测断言 impact JSON 形状)

## 3. Beacons 四棵模板树(internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}})

- [x] 3.1 四棵树 `profile/profile.go`:同步 `ExtraFields`/`Shapes` 结构与访问方法(与 `pkg/beaconprofile` 同形,包名除外)(验证:`go test ./internal/httpworker/builder/ -run Parity` 全绿)
- [x] 3.2 四棵树 `config/conf.go` 默认值补新字段(空后缀池/MethodGET=false/QueryField="q"/无伪装字段)(验证:parity 与 `profile_config_test.go` 通过)
- [x] 3.3 四棵树请求构造(beaconproto/core):URL 拼接支持后缀随机选形(每次请求独立随机);心跳 MethodGET 时改 GET、上行密封数据放 `?QueryField=`、编码后超 1500 字节回落 POST(验证:各树单测或共享测试文件覆盖选形分布与回落阈值)
- [x] 3.4 四棵树请求体合成:合成 `transport.extra_fields` 进请求 JSON,解析侧忽略未知字段(既有按字段名解析天然忽略,补断言用例)(验证:新增用例证明带伪装字段的请求/响应往返不受影响)
- [x] 3.5 C stager 源码树核对无改动(不消费控制面 profile)(验证:`git diff --stat` 显示 ShellCode/C 无改动)

## 4. 监听器运行时(internal/httpworker/httplisten)

- [x] 4.1 `Handler` 的 `Profile` 并发安全化:RWMutex(或 atomic 指针)+ `profile()` 访问器与 `SetProfile` 写入,codec/v2/handlers/protocol 里 `h.Profile` 直接引用机械替换(验证:`go test -race ./internal/httpworker/httplisten/` 全绿)
- [x] 4.2 `RegisterRoutes`:每条控制面路由同时挂载 exact 与 `api[i]/*suffix` 两份;心跳路由(IdxHeartbeat)在 MethodGET 时额外挂载 GET(GET handler 从 query 取 `QueryField` 后走既有解码路径);未匹配路由仍回落伪装页(验证:单测覆盖 exact/带后缀/GET/POST 四组合均完成加解密往返)
- [x] 4.3 `codec.go` 响应信封合并 `response.extra_fields`(验证:单测断言伪装字段出现在响应体且信封字段不变)
- [x] 4.4 `RegisterRoutes` 支持在新 Gin 引擎上重复调用(为热重挂载准备;Handler 实例与 Hosts/DB 复用)(验证:单测在同一 Handler 上先后注册两个引擎并各自通过往返用例)

## 5. worker 装配与 rpcserver(internal/httpworker/{server.go,rpcserver,localcfg})

- [x] 5.1 装配层控制面服务改为可换引擎:`dispatcher{atomic.Value}` 实现 http.Handler 包住 Gin 引擎,`SetProfile` 触发重挂载时重建引擎原子切换;TLS 层不动(验证:单测在运行中调用重挂载后新前缀立即可达、旧前缀 404)
- [x] 5.2 `rpcserver` 实现 `GetProfile`:返回 `PushableRedact` 后的 profile JSON + `ProfileVersion`(验证:单测断言应答不含 beacon_salt/tls/rsa 字段)
- [x] 5.3 `rpcserver` 实现 `SetProfile`:解析→Validate→`DiffClassify`→wire_break 且未 confirm_break 则拒(回列字段)→注入的 `SaveProfile` 先落盘→热应用(handler profile、buildMu 下 builder.Profile、rpcServer 快照、按需重挂载)→应答回显 applied+impact;全程在扩展后的 `cfgMu` 内(验证:单测覆盖拒绝路径不落盘、落盘失败内存不变、成功路径 impact 正确)
- [x] 5.4 装配层注入 `SaveProfile func(beaconprofile.Profile) error`(写 `http_bind_worker.json`,失败回滚内存);`GetStatus` 的 `HttpMeta.Features = ["profile_push"]`(验证:单测断言 GetStatus meta_json 含 features;persist 失败路径单测)
- [x] 5.5 `pkg/workersdk/meta.go`:`HttpMeta` 增加 `Features []string`(旧 master 宽松解析自动忽略)(验证:`go test ./pkg/workersdk/` 全绿)

## 6. master 控制台(internal/master)

- [x] 6.1 `internal/master/api` 新增 handler:`WorkerProfileGet`(入参 worker 名,空取最早添加 http 节点;台账 features 未声明时直接返回未升级提示不拨号)与 `WorkerProfileSet`(透传 profile_json/confirm_break;`CallHttpOptional` 调用,UNIMPLEMENTED 转可读文案);set 成功写执行日志 `worker_profile_set`(content 记 impact 摘要),get 不审计(验证:单测用假节点覆盖声明门控、透传、审计写入与 UNIMPLEMENTED 文案)
- [x] 6.2 `internal/master/console.go` 注册路由:`permPost(c2, "/worker/profile/get", api.PermWorkerView, ...)` 与 `"/worker/profile/set", api.PermWorkerOp`;`AuditPermRoutes` 自检通过(验证:`go test ./internal/master/ -run TestConsoleAuth` 全绿)
- [x] 6.3 `internal/master/api/host.go` 的 `workerList`:http 节点透出 `features`(验证:单测断言列表项含 features)

## 7. MCP 面(internal/master/{mcp,api})

- [x] 7.1 `internal/master/mcp/catalog.go` 注册 `worker.profile.get`(safe,worker:view)与 `worker.profile.set`(dangerous,worker:op,参数含 worker/profile_json/confirm_break)(验证:快照测试失败→按指引更新 `testdata/mcp_tools_list.snapshot.json` 后全绿)
- [x] 7.2 `internal/master/api/mcp_exec.go`(或新文件)实现执行器:两工具均先查台账 features 门控;set 落审批记录(`args_exec_json` 存完整 profile_json),批准重放走同一 handler;结果不含密钥材料(验证:单测覆盖未声明门控、审批落库、exec_json 全文重放)
- [x] 7.3 同步更新 `docs/mcp-tools.md`(新增两工具的路由映射与风险档)(验证:`grep -n "worker.profile" docs/mcp-tools.md` 命中)

## 8. 前端(web-client/src/views/worker/)

- [x] 8.1 http 节点详情抽屉:声明 `profile_push` 时渲染分组塑形编辑表单(监听器响应/新载荷形态/路由形状/对称字段/策略五组,字段映射 GetProfile 子集;含后缀池/伪装字段的 key-value 编辑与心跳 GET 开关);未声明时保留只读摘要 + 未升级提示(验证:`npm run build` 通过 + DOM 冒烟断言编辑器出现/不出现的两种态)
- [x] 8.2 保存流程:前端 diff 出 wire_break 组变更时先弹强确认(列明失联后果与可回推恢复),确认后携带 `confirm_break: true` 调 set;成功 toast 展示 impact 分类摘要并刷新节点摘要(验证:冒烟用例覆盖「无 wire_break 变更直接保存」与「有变更先弹确认、取消不产生请求」)
- [x] 8.3 响应式:编辑器在 `isMobile/isTablet` 下可用(mixin 既有 `responsive.js`,不重复绑 resize)(验证:窄视口冒烟断言表单可操作)

## 9. 集成验证与收尾

- [x] 9.1 e2e 扩展(`internal/httpworker/httplisten/e2e_beacon_test.go`):同一监听器下旧形态(exact/POST/无伪装字段)与新形态(后缀池/GET 心跳/伪装字段)并存互通;SetProfile 热改 response.headers 立即生效;wire_break 未确认被拒、确认后重挂载生效、回推旧值恢复(验证:`go test -tags e2e -run TestBeacon -timeout 30m ./internal/httpworker/httplisten/` 全绿)
- [x] 9.2 真机联调(`/tmp/xt-run` 布局,重编译 http_bind_worker 与 master):旧版本节点只读提示→升级后探活→编辑下发→生成载荷→新载荷带后缀上线→改响应头热生效→改前缀强确认后旧载荷失联、回推恢复;MCP 面走一次 set 审批流
  - 实测记录(2026-11-15,脚本 `/tmp/xt-run/e2e-profile-push.py`、`e2e-profile-mcp.py`):
    - 门控:探活后台账 `features=["profile_push"]`;清空 features 后 `/c2/worker/profile/get` 回「节点未升级，不支持塑形配置远程下发」(不拨号、不污染离线原因),探活后恢复
    - 下发:新形态配置(alive 后缀池 + 心跳 GET 化 + 请求/响应伪装字段 + 响应头)一次下发成功,影响分类为 `compile:transport.extra_fields` / `listener:response.extra_fields,response.headers` / `remount:shapes.*`;节点落盘 `http_bind_worker.json` 且本地材料(beacon_salt/rsa_bits)原样保留
    - 热生效:控制面响应即时带上 `Server: nginx` 与 `X-Probe: hot`,响应体带伪装字段 `ret:"0"`(信封字段不变)
    - 新形态上线:控制台生成 Linux 载荷 → 真实后门上线,中继抓到上线请求走 `POST /api/v1/<alive-uuid>/jquery.min.js`、心跳走 `GET /api/v1/<heartbeat-uuid>/app.css?q=<密封数据>`
    - 对称字段:改挂载前缀未确认被拒(`wire_break: mount_prefix`,不落盘不重挂载);带确认后新前缀生效、旧前缀落伪装页、存量载荷失联;把旧值原样推回后存量载荷重新上线
    - MCP 面:`worker.profile.get` 直执行;`worker.profile.set` 落审批(记录带截断摘要与 `args_exec_json` 全文),控制台批准后按全文重放生效;执行日志留痕(`mcp_intercept`/`mcp_approve`/`mcp_tool_call`/`worker_profile_set`)
- [x] 9.3 Windows 实测项移交用户补验(本机仅 Linux):Windows 后门模板树编译产物在新形态(后缀/GET 心跳)下的真机往返
  - 待验清单(交付用户):
    1. Windows x64 trojan 在 `shapes.alive.suffixes` + `shapes.heartbeat.method_get=true` 下编译并上线:上线请求走带后缀路径、心跳走 GET 且上行密文落 `?query_field=`
    2. 密封后上行数据超 1500 字节时自动回落 POST(大主机信息或大结果回报场景)
    3. `transport.extra_fields` 请求伪装字段在 Windows 载荷上生效,监听器侧解析不受影响
    4. 改挂载前缀后存量 Windows 载荷失联、回推旧值后恢复
    5. Windows ShellCode 模板树(`beacons/http/ShellCode/Windows`)走同一套新形态配置(与 Linux 树行为一致)
- [x] 9.4 `go build ./...`、`gofmt -l internal pkg`、`go test ./internal/... ./pkg/...` 全绿;`openspec validate --all` 不新增失败(既有 strict 基线 5 处失败不视为回归)
  - 实测(2026-11-15):`go build ./...` 通过;`gofmt -l internal pkg cmd` 无输出;`go test ./internal/... ./pkg/...` 43 个包全绿无 FAIL;`openspec validate --all` 30 passed / 0 failed
  - `--strict` 下 6 处失败:beacon-protocol、console-webui、mcp-service、proxy-forward、rpc-contract(与既有基线一致)与 object-storage——后者是 HEAD 里「插件包加工解包并登记」这条 requirement 超过 500 字的既有告警(来自早前的 linux-memfd 变更),本变更的 delta 不涉及 object-storage
- [x] 9.5 `CLAUDE.md` 同步:监听器职责补「塑形配置可远程下发」、节点管理页描述更新、发布说明补「升级 http 节点后需探活一次刷新 features」(验证:通读与 rpc-spec.md 口径一致)

## Workflow follow-up

- 实施完成、tasks 全勾后按 `/opsx:archive http-profile-remote-shaping` 归档(CLI `openspec archive http-profile-remote-shaping -y`),delta 合并回五份能力规格。
