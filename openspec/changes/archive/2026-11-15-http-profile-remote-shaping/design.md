# Design

## Context

约束设计的事实(探索结论):

- profile 启动时被三处快照:`httplisten.Handler`(线上形态消费)、`builder.Builder`(编译期写入模板)、`rpcserver.Server`(GetStatus 摘要);目前无任何热更新路径,唯一热更先例是 `ModConfig` 改 `public_addr`(先落盘再改内存,`cfgMu` 保护,`Persist` 回调由装配层注入)。
- 路由注册在 `httplisten/protocol.go` 的 `RegisterRoutes`:Gin 挂载前缀与 method 来自 profile,6 条随机路由值不变;控制面 HTTP 服务在 `runControlPlane` 里一次性建好 Gin 引擎交给 `ServeHTTP/ServeTLS`。
- 后门侧校验 `resp.Status != PROFILE.StatusOK`,信封字段名/编码/挂载前缀/method 均为**对称字段**(双端必须一致);`response.headers`、`payload_proof/payload_bind` 等是纯监听器侧字段。
- 路由是硬契约:6 条 `/<前缀>/<uuid>` 绝不能重生成;`padding.max_bytes` 由监听器按自身配置剥离,变小会使旧载荷的部分帧解不开。
- master→worker 按需拨号、用完即关;`CallHttpOptional` 已把 `UNIMPLEMENTED` 视为「不支持该可选能力」,不写台账离线原因。
- MCP 工具目录由 master 注册表与节点 `capability_json` 共同组装;`EffectiveCapability` 对同 spec 节点取「内置 ∪ 自述」并集——**新增内置操作若依赖新 worker RPC,必须提升 spec 标识,否则旧节点会被并集规则误判为已支持**。

## Goals / Non-Goals

**Goals:**

- 塑形配置从「登机手编 + 重启」变成 master 控制台(与 MCP)分钟级下发,监听器不重启。
- 旧 http 节点零伤害:不实现新方法的节点照常工作,前端只读提示「未升级」,不污染离线原因。
- 存量载荷默认不受影响:新塑形维度经双挂载向后兼容;`wire_break` 字段变更必须显式确认且可回推恢复。
- 四棵模板树继续被 parity 测试逐字节守护;监听器与后门对塑形字段的语义单一来源在 `pkg/beaconprofile`。

**Non-Goals:**

- 不远程管理 TLS 证书/RSA 私钥/`beacon_salt`/`keys.*`/`limits.*`:证书与身份材料变更涉及落盘文件与全量载荷身份,保留为本地运维动作。
- 不做 legacy profile 双栈解码(监听器同时按新旧两份 profile 解包):靠 `confirm_break` 拦误操作 + 回推旧值恢复即可,双栈会让防重放与 codec 复杂度翻倍。
- 不做 per-事务独立信封/编码:每个事务仍共用一份 envelope/encoding;外形差异由后缀池、method、伪装字段承载。
- 不做 fileworker 数据面(RAPI)与 stager 的形状化:C stager 不消费控制面 profile,数据面形状化是另一个能力,另开提案。
- 不做塑形配置版本历史/回滚库:回滚 = 把旧 JSON 再推一次(操作员自己留档或从 GetProfile 复制)。

## Decisions

### D1:下发是「可下发子集整份替换」,不是字段级 merge

`SetProfileReq.profile_json` 携带可下发子集的**完整 JSON**,worker 用它整体覆盖本地 profile 的对应字段,不可下发字段(TLS/RSA/beacon_salt/keys)一律保留本地值且忽略入参中的任何同名字段。

- 备选:字段级 partial merge(只推变化的路径)。**否决**——`Profile.UnmarshalJSON` 先铺默认值再解码,缺失字段会被默认值覆盖,partial 语义要另写一套 merge;且「所见即所推」让操作员从 GetProfile 拿到的就是可回推的完整事实,master diff 回显即可发现任何字段被静默丢弃。
- 代价:前端每次保存要提交全量子集。子集约 30 个字段,JSON 数 KB,可接受。

### D2:字段影响分类放在 `pkg/beaconprofile`,worker 与 master 共用一份判定

| 分类 | 判定 | 热应用行为 |
|---|---|---|
| `listener` | `response.{headers,extra_fields,status_error,status_invalid_session}`、`crypto.{payload_proof,payload_bind,timestamp_skew_seconds,replay_ttl_seconds,persist_session}` | 只换 handler 内的 profile,立即生效 |
| `compile` | `transport.{user_agent,headers,extra_fields,content_type,timeout_seconds,host_header,proxy}`、`scheduler.*`、`name` | 换 handler/builder/rpcServer 三处快照,新载荷生效 |
| `remount` | `shapes.*`(后缀池/心跳 GET) | 重建路由引擎原子切换;exact+wildcard 双挂载,存量兼容 |
| `wire_break` | `mount_prefix`、`transport.method`、`envelope.*`、`encoding`、`response.status_ok`、`crypto.{id_header,handshake_header}`、`padding.max_bytes` 变小 | 同 remount,但存量载荷失联;须 `confirm_break` |

`padding.max_bytes` 变**大**不影响旧帧(旧载荷按旧上限填充,新上限照剥),变**小**会让旧帧剥不净——按保守口径整字段归 `wire_break`,不引入「只在一个方向上危险」的细分。

### D3:`confirm_break` 由 worker 侧强制,master 只透传

worker 对比新旧 profile,命中 `wire_break` 且 `confirm_break=false` 时返回业务失败(`ok=false`)并列出变更字段,不落盘、不应用。前端据此弹强确认框后携带 `confirm_break=true` 重发。

- 备选:master 侧预判。**否决**——master 拿到的可能是几秒前的快照,worker 内存里才是权威现状;判定放 worker 还能让独立模式下的自研 CLI 直连 gRPC 时获得同等的防误操作保护。
- 恢复路径:wire_break 变更后回推旧值即可恢复存量载荷(路由值从不重生成,只有前缀/形态切换)。

### D4:热应用 = 先落盘 → 三处快照替换 → 按需原子重挂载

沿用 `ModConfig` 的次序:先 `cfg.Save`(失败即中止,内存不动),再在 `cfgMu` 内替换 `httplisten.Handler`、`builder.Builder`(与编译共用 `buildMu`)、`rpcserver.Server` 的 profile 快照。`mount_prefix`/`transport.method`/`shapes.*` 变更需要重挂载:控制面 HTTP 服务的 Handler 换成一个 `dispatcher{atomic.Value}`,`SetProfile` 用同一 Handler 实例在新 Gin 引擎上重跑 `RegisterRoutes` 后原子切换——Hosts/DB/密钥材料全部复用,TLS 层不动。

- `httplisten.Handler.Profile` 从裸字段改为 RWMutex 保护的访问器,codec/v2/handlers 里的直接引用机械替换;不存在长事务持锁路径(每请求读一次快照)。

### D5:路由形状化用「exact + wildcard 双挂载」,绝不改路由值

每条控制面路由同时注册 `api[i]`(旧载荷,无后缀)与 `api[i]/*suffix`(新载荷,后缀池选形);心跳路由(下标 1)在 `method_get=true` 时额外注册 GET(POST 保留)。未知后缀命中 wildcard 后按正常信封校验拒绝,与 exact 路径的失败语义一致;未匹配路由仍回落伪装页。

- 备选:把后缀编进路由值(重生成 routes)。**否决**——路由值是「worker + 后门」硬契约,重生成会让全部存量载荷失联。

### D6:心跳 GET 化只做下标 1,超长回落 POST

上行密封数据放 `?QueryField=`,下行任务仍在响应体(带 `Content-Length` 的普通 JSON)。GCM 密封 + base64 后超过 1500 字节时后门自动改走 POST——监听器对下标 1 双 method 挂载,两种形态天然共存。握手(下标 0,RSA 材料)与结果/进程回报(下标 2/3,载荷可能很大)不做 GET。

- 风险:query 会被中间代理记录。这与 CS http-get.metadata 放 URI/header 的暴露面一致,由操作员按场景决定是否开启(默认关闭)。

### D7:能力声明走 `meta_json.features`,不进 xt-caps 内置清单

`HttpMeta.Features=["profile_push"]` 随 GetStatus 上报,台账在添加/探活时落库,前端与 MCP 执行器据此门控。**不**把 profile 操作加进 `pkg/workersdk/capability.go` 的 http 内置清单:`EffectiveCapability` 对同 spec(`http/v1`)节点取「内置 ∪ 自述」并集,加了就会被并集规则判成「旧节点也支持」,而旧节点实际回 `UNIMPLEMENTED`——违背「新增内置操作依赖新 RPC 必须升 spec」的既有约束。master 侧 features 门控是 spec 不升级前提下的正确兜底。

- 后果:features 只在添加/探活时刷新,升级节点后要**点一次探活**前端才出现编辑入口(与 `capability_json` 的既有刷新口径一致,发布说明写明)。

### D8:应答回显 applied + impact,防代际静默丢字段

`ProfileRsp` 携带 `profile_version`(当前 `"profile/v2"`)、生效后配置全文 `profile_json` 与 `impact_json`(分类 → 变更字段列表)。master/前端 diff 回显值与提交值,不一致即告警——未来 worker 落后于 master schema 时(新字段被旧 worker 丢弃),这一层能把静默半应用变成显式失败。

### D9:审计与脱敏

可下发子集不含任何密钥材料,`worker_profile_set` 的执行日志 content 记 impact 分类摘要 + 变更字段名清单即可,无脱敏负担;`worker:op` 档位与 `modserverip`/`updateyunfunc` 的「平台配置修改」先例一致。MCP `worker.profile.set` 判 dangerous:profile_json 可能超过 `args_json` 的 512 字符摘要截断,审批重放必须走 `args_exec_json` 全文(既有机制,不新增脱敏规则)。

## Risks / Trade-offs

- **[wire_break 误操作致存量失联]** → worker 侧 confirm_break 强制 + 前端强确认弹窗列明后果;回推旧值即恢复(路由不变);不勾确认的请求连落盘都不会发生。
- **[热切换与在途请求竞态]** → handler 每请求取 profile 快照,切换点之后的请求全按新配置;GCM 会话密钥与 profile 无关,在途会话不因切换丢密钥。
- **[重挂载瞬间的新连接]** → dispatcher 原子切换,新引擎就绪后才 Store;旧引擎对象被在途请求引用至请求结束,GC 回收,无半注册状态。
- **[旧 master + 新 worker]** → GetStatus 多出的 `features` 字段被旧 master 的 `ParseHttpMeta` 忽略(JSON 宽松解析),零影响。
- **[新 master + 旧 worker]** → features 缺失 → 前端只读 + 未升级提示;SetProfile 得 `UNIMPLEMENTED` → 可读失败、不写台账离线原因。
- **[后缀池被用作扫描探测面]** → wildcard 命中后的信封/加解密校验与 exact 完全一致,探测者拿到的失败响应形状相同;路由 uuid 本身仍是准入门。
- **[GET 心跳被代理日志记录]** → 默认关闭;开启属于操作员的风险决策,design D6 已写明暴露面。

## Migration Plan

1. 升级顺序任意:http_bind_worker 与 master 可独立升级(旧节点 UNIMPLEMENTED 降级、旧 master 忽略 features)。
2. 无数据库迁移;存量 `http_bind_worker.json` 的 profile 缺 `shapes`/`extra_fields` 时由 `ApplyDefaults` 补空值,行为与升级前完全一致。
3. 升级 http 节点后在 master 前端对该节点**点一次探活**,台账刷新 `features` 后编辑入口出现。
4. 回滚:worker 回滚后 profile 停留在最后一次下发的落盘值(合法旧 schema,缺省字段补齐),master 回滚后编辑入口消失,其余无感。

## Open Questions

无——可下发子集、影响分类、confirm_break 语义、能力声明载体(meta_json.features 与 MCP 门控口径)与协议三处同步范围均已在 proposal 与 specs 中定稿。唯一留给实施期的自由度:前端编辑表单的字段排布(以「按影响分组」为约束,具体控件形态由实施时按 Element UI 既有模式决定)。
