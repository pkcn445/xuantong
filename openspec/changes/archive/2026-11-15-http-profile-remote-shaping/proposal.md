# Proposal

## Why

http_bind_worker 的控制面塑形 profile(`pkg/beaconprofile`)覆盖面已接近 CobaltStrike malleable C2(挂载前缀、method、UA、静态请求头、信封字段、编码、padding、响应头/状态码、调度),但它只存在于监听器本地的 `http_bind_worker.json`:每次调整流量外形都要登机器手编配置并重启进程,master 只能看只读摘要(`meta_json.profile`),既不知道改了什么,也无法在值守期间快速响应检测侧的特征变化。

不做的后果:监听器外形调整始终是「离线运维动作」——重启窗口内全部存量载荷掉线、任务积压;多监听器部署时逐台登机改配置,配置漂移无从审计;红队作业里「换外形」本是分钟级动作,现在是一次变更窗口。

## What Changes

- **塑形配置远程下发(RPC,additive 可选方法)**:`HttpWorkerService` 增加 `GetProfile(ProfileReq) → ProfileRsp` 与 `SetProfile(SetProfileReq) → ProfileRsp`。master 把「可下发字段子集」整份下发给监听器,监听器校验后**先落盘再热应用**,应答回显生效配置与变更影响分类。`http/v1` 规范标识不变,旧节点回 `UNIMPLEMENTED`,master 按既有「可选能力探测不污染节点离线原因」降级提示「节点未升级」。
- **能力声明**:http 节点在 `GetStatus` 的 `meta_json` 增加 `features` 数组,支持配置下发的节点上报 `["profile_push"]`;台账随添加/探活刷新,前端据此显隐编辑入口。
- **字段影响分类(单一来源 `pkg/beaconprofile`)**:listener(立即热生效)/ compile(仅新载荷)/ remount(重建路由,存量兼容)/ wire_break(存量载荷失联,须 `confirm_break` 显式确认)四类 + 不可下发清单(TLS、RSA、beacon_salt 等本地材料)。
- **新塑形维度(编译进新载荷,监听器侧双挂载保证存量兼容)**:
  - `shapes.*.suffixes`:控制面路由 URI 后缀池(如 `jquery.min.js`),后门每次请求随机选形,流量外形像取静态资源;
  - `transport.extra_fields` / `response.extra_fields`:请求体/响应体伪装字段;
  - `shapes.heartbeat.method_get`:心跳事务(路由下标 1)GET 化,上行密封数据放 query,超长自动回落 POST。
- **master 控制台**:新增 `POST /api/v1/c2/worker/profile/get`(`worker:view`)与 `/worker/profile/set`(`worker:op`);节点管理页对声明 `profile_push` 的 http 节点提供分组塑形编辑器,wire_break 变更强确认;下发写执行日志 `worker_profile_set`。
- **MCP 工具**:`worker.profile.get`(safe)与 `worker.profile.set`(dangerous,走审批、按 `args_exec_json` 忠实重放);执行按台账 `features` 门控,旧节点 fail-closed 报「未升级」。

## Capabilities

### New Capabilities

(无——不引入新的能力边界,塑形配置属既有 `http-beacon-profile` 能力的运营化扩展。)

### Modified Capabilities

- `http-beacon-profile`:profile 增加 `shapes`(后缀池/心跳 GET)与请求/响应 `extra_fields`;新增「可下发子集与影响分类」「远程读取与下发」「能力声明」的要求;既有「profile 并入 worker 本地配置」不变(下发的终态仍是这份本地 json)。
- `rpc-contract`:HttpWorkerService 增加两个可选方法与消息;`meta_json` 增加 `features` 能力特征声明。
- `worker-registry`:台账透出节点能力特征 `features` 供前端判定。
- `console-webui`:节点管理提供监听器塑形配置编辑器。
- `mcp-service`:暴露 `worker.profile.get/set` 工具。

## Impact

- **协议面三处同步(硬规矩)**:
  1. `pkg/proto/httpworker.proto`:新增 `GetProfile`/`SetProfile` 方法与 `ProfileReq`/`ProfileRsp`/`SetProfileReq` 消息;`pkg/proto/httpworker*.pb.go` 由 `protogen.sh` 重新生成。
  2. `docs/rpc-spec.md` §3.2:方法表新增两行 + 新「塑形配置下发」小节(可下发子集、影响分类、confirm_break、降级语义、features 声明)。
  3. **Beacons 四棵模板树**(`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}`):`profile/profile.go` 结构、`config/conf.go` 默认值、URL 构造(后缀随机选形)、心跳 GET/超长回落、请求 `extra_fields` 合成——由既有 parity 测试守护逐字节一致。C stager 源码树不消费控制面 profile,不改动。
- **控制面行为面**:`pkg/routes/layout.go` 路由下标、`API[6]` 数量、任务类型、token 位置、桶权限**全部不变**;后缀池只追加在既有路由路径之后,监听器对每条控制面路由 exact + `/*suffix` 双挂载,存量载荷(无后缀、POST)照常命中。
- **进程**:http_bind_worker(`pkg/beaconprofile`、`internal/httpworker/{httplisten,rpcserver,localcfg,server.go}`、builder)、master(`internal/master/{console.go,api,registry 透出}`、MCP catalog/exec)、前端 `web-client/src/views/worker/`。
- **破坏性说明**:新塑形维度对**新编译载荷**生效,存量载荷不受影响(双挂载兼容);`wire_break` 字段(挂载前缀/method/信封/编码/status_ok/身份头等)在线变更会使**存量载荷失联**,由 `confirm_break` 强确认拦截、可回推旧值恢复(路由不变)。
- **文档**:`docs/rpc-spec.md` §3.2、`docs/mcp-tools.md`(新工具两枚)、`CLAUDE.md`(监听器职责与节点管理页描述、发布说明「升级后需探活一次刷新 features」)。
