# Proposal

## Why

当前平台无法回答「谁在什么时间对哪台主机/哪个文件做了什么操作」：master 的 `user_opt_log` 只记录用户管理、PTY 与退出登录，主机命令、文件投递/回传、文件库上传下载、后门/插件生成、节点台账等操作完全没有操作人留痕；主机详情页的「执行日志」只渲染 `0xA1` 命令任务，worker 任务日志里已有的操作人字段也未展示。发生误操作、越权或需要复盘时审计链断裂，多人协作时无法区分操作归属。

不做的后果：所有主机与文件操作只能靠 worker 本地任务日志零散追溯，跨节点、跨文件库的操作无法统一复盘；普通操作员与管理员之间缺少互相可见的操作记录，无法满足授权测试场景的基本审计要求。

## What Changes

- **扩展 master 的 `user_opt_log` 为统一执行日志**：新增来源 IP、动作、目标类型/标识/名称、结果消息字段；保留 `username`、`content`、`result`、秒级时间戳与旧行兼容。仅 master.db 扩列，不改 worker 本地库。
- **新增 master 审计中间件**：挂在 `/api/v1` 鉴权组上，按路由规则表对主机命令/文件操作、文件库收发、产物生成/删除、节点台账等变更操作统一记录操作人、来源 IP、目标、详情、成功/失败与响应消息；读请求与轮询不计。用户管理、登录/登出、PTY 保留显式审计（上下文更完整），写入同一张表与同一套动作常量。
- **新增执行日志查询/清空 API**：所有已登录操作员可分页查询（按操作人/动作/关键字/时间范围筛选）；仅管理员可清空，清空动作本身写一条 `log_clear` 留痕。
- **新增前端全局「执行日志」页**：侧边栏新页面，展示时间（精确到秒）、操作人、IP、操作类型、目标、详情、结果，支持筛选、服务端分页、自动刷新与管理员清空。
- **改造主机详情执行日志**：由只显示 `0xA1` 命令改为展示该主机全部任务类型（命令、投递/回传文件、目录、插件、终端等），每条带时间（秒）、操作人、中文动作名与脱敏摘要；新增全部/命令/文件/其他筛选，命令仍保留多行回显。
- **脱敏硬约束**：口令、worker 16 位接入密钥、文件一次性 token、PTY 会话密钥及其 ws 地址不得进入执行日志或主机摘要。
- **不涉及**控制面/数据面路由下标、任务类型、token 传输位置、桶权限、`pkg/proto/*`、Beacons 模板与 worker 本地库 schema。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `auth-session`: 审计日志要求从「用户管理类关键操作」扩展到全部变更类操作，补充时间/操作人/来源 IP/动作/目标/详情/结果字段与脱敏约束；新增执行日志查询与管理员清空要求。
- `console-webui`: 主机详情执行日志改为展示全部任务类型、操作人与秒级时间；新增全局执行日志页（筛选、分页、自动刷新、管理员清空）。

## Impact

- **master 进程**：`pkg/model/log_model.go`（扩列）、`pkg/model/audit.go`（新增统一写入/查询/清空）、`pkg/model/logs.go`（兼容包装）、`internal/master/api/audit.go`（新增审计中间件与规则表）、`internal/master/api/audit_query.go`（新增查询/清空 handler）、`internal/master/api/tasksummary.go`（新增任务摘要/脱敏）、`internal/master/api/{cmd,user,login,pty,host,file,filemgr,plugin,trojan,shellcode}.go`（接入审计或升级现有写日志）、`internal/master/console.go`（挂中间件与两条新路由）。
- **前端**：`web-client/src/api/logs.js`（新增）、`api/normalize.js`（`taskView` 扩展与 `optLogView`）、`views/log/index.vue`（新增全局页）、`views/host/detail.vue`（执行日志改造）、`router/index.js`（新增 `/log` 路由）。
- **协议面**：无。控制面 API[6]/RAPI[7] 布局、任务类型与内容格式、token 传输位置、桶权限均不变；`docs/rpc-spec.md` 与 Beacons 模板无需同步。
- **数据与兼容性**：master.db 的 `user_opt_log` 由 GORM AutoMigrate 自动加列；旧行新列为空，仍可在全局页按「历史/其他」展示。worker 的 `c2_task_log` 不改 schema，主机页仅增加 master 侧计算的 `action`/`summary` 字段。
- **风险**：审计中间件需读请求体并包装响应以判断成功/失败，仅对变更类路由生效；日志写失败只打系统日志，不改变业务响应。
