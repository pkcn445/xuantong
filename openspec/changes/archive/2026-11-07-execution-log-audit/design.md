# Design

## Context

见 `proposal.md - Why`。技术现状与约束：

- master 独占用户库与 `user_opt_log`（`pkg/model/log_model.go`），当前只写用户管理/PTY/退出登录，无读取接口。
- 所有主机任务已由 `Handler.sendTask` 携带 `Operator` 落到 worker 的 `c2_task_log`；`GetTaskResults` 已回传 `Username`，但 master 的 `echoTaskList` 只透传原始字段，前端 `detail.vue` 又按 `0xA1` 过滤。
- 文件字节流不经 master：操作员上传/下载先经 `/c2/filegrant` 取短 TTL token，被控端文件经 `/c2/uploadtohost`、`/c2/downfileonhost` 下发任务；master 能审计到「谁发起了什么操作」，但看不到字节流完成。
- Gin 鉴权中间件在 context 写入 `username`/`role`；master 控制台是单进程、SQLite WAL，日志写入与业务共用 `model.DB`。

## Goals / Non-Goals

**Goals:**

- 一张统一执行日志表承载全部变更操作，字段足以回答「谁、何时、对什么、做了什么、结果如何」。
- 中央审计机制保证新增的 `/c2` 变更路由不会漏记；读取路径零开销、零记录。
- 主机详情执行日志在不改 proto/worker schema 的前提下展示全部任务类型与操作人。
- 敏感凭证（口令、接入密钥、一次性 token、PTY 会话密钥/ws 地址）在日志与页面中均不可见。

**Non-Goals:**

- 不改控制面/数据面路由下标、任务类型、token 传输位置、桶权限。
- 不改 `pkg/proto/*`、Beacons 模板、worker 本地库 schema 或 `docs/rpc-spec.md`。
- 不把命令/任务回显写入全局执行日志；回显仍在 worker 任务日志与主机详情页。
- 不做日志保留期、自动轮转、WebSocket 实时推送。
- 不记录只读查询（列表、详情、轮询、探活、仪表盘）。
- 不追踪文件字节流完成状态，不回溯历史登录日志到执行日志。

## Decisions

### D1：扩展现有 `user_opt_log`，而不是新建表

新增 `ip/action/target_type/target_id/target_name/message` 列，保留 `username/content/result/user_opt_log_time`。理由：`db.go` 的 `CenterModels()` 已包含该模型，GORM AutoMigrate 自动加列；旧行仍可查询；spec 中的「操作日志」语义自然扩展。备选的新表方案更干净，但会形成两张审计表、需要数据迁移与双查询，收益不足。

### D2：中央中间件 + 显式审计的混合写入

- `/c2` 下的变更路由由 `AuditMiddleware` 按 `c.FullPath()` 规则表统一记录：读请求体白名单字段、记录开始时间、包装 `ResponseWriter` 捕获 `{code,message}`，在 `c.Next()` 后（`defer`）写日志。
- 用户管理、登录/登出、PTY 保留显式 `model.AuditLog`：这些 handler 能解析 `id -> username`、区分 PTY 各失败阶段、登录时无鉴权上下文，中间件拿不到同等信息。
- 备选「纯中间件」会丢失上述上下文；「纯逐 handler」需要改 30+ 个 handler，早期返回路径多，容易漏记。

### D3：请求体读后恢复，响应只包装变更路由

`io.ReadAll(c.Request.Body)` 后立即用 `io.NopCloser(bytes.NewReader(body))` 还原；突变接口只传 JSON 元数据（文件字节直连 worker，不经 master），体积可控。响应包装只对规则表内路由生效，列表/详情等大响应零影响。日志 `Content` 入库前截断到约 8KB（按 rune），避免超长命令撑爆日志。

### D4：主机任务摘要由 master 计算，不改 proto

`echoTaskList` 按任务类型解析 `task_content`，新增 `action`（中文动作名）与 `summary`（脱敏摘要）；`0xA5/0xA6` 丢弃数据面地址与 token，`0xB3` 丢弃 ws 地址与 16 位会话密钥，格式异常时不回显原文。原始 `task_content` 仍按现有行为返回，兼容旧调用方；前端只展示 `summary`。备选「给 `TaskResult` 加字段」需要 proto/文档/生成代码联动，且无必要。

### D5：主机详情保留终端式日志，并加类型筛选

继续用现有 terminal 行渲染（贴近 Cobalt Strike 的 beacon 控制台），每条先输出 `MM-DD HH:MM:SS + 操作人 + 动作 + 摘要`；`0xA1` 保留多行回显，其他类型显示结果摘要或等待状态。新增全部/命令/文件/其他筛选，避免目录/进程类任务淹没命令回显。备选的 `el-table` 展开行会丢掉命令输出的连续阅读感。

### D6：全局页用表格 + 服务端分页 + 轮询

日志量随时间增长，筛选与分页下推服务端；自动刷新用 5 秒轮询（无 WebSocket 基础设施，且日志页不需要亚秒实时）。备选的客户端全量过滤只适合小数据量，不可持续。

### D7：主机名由前端映射

master 不存主机名，审计记录只存 `host_id`。全局页复用现有 `listWorkers('http') + listHosts(worker)` 建 `id -> hostname/remark` 映射；离线/已删除主机回退显示短 ID。备选的「记录时额外 RPC 查主机名」会把审计变成双倍 RPC，且离线时仍拿不到。

### D8：清空为「全删 + 墓碑」事务

管理员清空时在同一事务内删除全部行并写入一条 `log_clear` 记录（操作人、时间、成功），使清空动作本身可审计；不提供单条删除，避免掩盖个别操作。备选的软删除/保留期留待后续需求。

### D9：登录事件同时进登录日志与执行日志

登录成功/失败继续写 `user_login_log`（既有行为不变），同时写一条 `user_opt_log` 的 `login/login_failed`，满足「全局执行日志包含登录/登出」的产品决策。备选的查询时 union 两表会让分页/筛选复杂化。

## Risks / Trade-offs

- [中间件包装响应失败] → 仅包装规则表内的小响应；`defer` 落日志，handler panic 也不漏记；只解析 JSON，解析失败按失败记录。
- [请求体被消费导致 handler 绑定失败] → 读后立即还原；单测断言 handler 仍能正常 `ShouldBindJSON`。
- [日志写入阻塞/失败] → 写在响应之后；`AuditLog` 对 `model.DB == nil` 与写入错误做保护，只打 `system_log`，不改变业务响应。
- [同秒多条排序不稳定] → 按 `user_opt_log_time desc` 排序；展示精确到秒，满足需求，同秒内顺序不作为契约。
- [主机名解析依赖在线节点] → 离线/已删除回退短 ID，不阻塞页面；主机目标仍可点击跳详情。
- [来源 IP 受代理影响] → 使用 `c.ClientIP()`，仅作展示字段，不作为安全边界；不引入可信代理配置。
- [长耗时操作/进程崩溃] → 记录发起时间，完成后再落库；崩溃时该次操作无记录（v1 接受）。
- [清空不可恢复] → 仅管理员可见/可调用，二次确认，并留下 `log_clear` 墓碑。
- [旧行缺少新列] → 全局页按「历史/其他」展示，筛选动作时旧行不命中，属预期。

## Migration Plan

1. master 启动时 `model.AutoMigrate` 自动为 `user_opt_log` 加列与索引；旧行保留，新列为空。
2. 部署 master 与前端即可；worker 无需升级，proto/Beacons/worker 库无改动。
3. 回滚：回退 master/前端二进制即可；新增列对旧代码无害。注意「清空执行日志」是不可逆操作，回滚不能恢复已清空记录。

## Open Questions

无。剩余实现细节（规则表字段、前端列宽、轮询间隔）不改变 spec 或任务拆分，可在实现中确定。
