# Tasks

## 1. 模型与审计写入

- [x] 1.1 扩展 `pkg/model/log_model.go` 的 `UserOptLog`：新增 `Ip/Action/TargetType/TargetId/TargetName/Message` 字段，`Action` 与 `UserOptLogTime` 加索引，保留既有字段与 `TableName()`。验证：`go build ./...`，启动 master 后 `PRAGMA table_info(user_opt_log)` 能看到新列
- [x] 1.2 新建 `pkg/model/audit.go`：`AuditRecord`、`AuditLog`（含 `DB==nil` 保护、Content 截断）、`QueryAuditLogs`、`ClearAuditLogs`（删除全部并写入 `log_clear` 墓碑）；`pkg/model/logs.go` 的 `UserOptLogs` 改为委托 `AuditLog` 保持兼容签名。验证：新增 `pkg/model/audit_test.go` 覆盖写入/过滤/分页/清空/旧行，`go test ./pkg/model/...` 通过

## 2. 中央审计中间件

- [x] 2.1 新建 `internal/master/api/audit.go`：动作常量与中文标签表、`auditRule` 规则表（完整 `c.FullPath()` 为 key）、请求体读后恢复、响应 writer 包装、`{code,message,data}` 解析、`AuditMiddleware`（`defer` 落日志、无 username 跳过、写失败只打系统日志）。验证：`go build ./...`，新增单测断言 handler 仍能绑定请求体且响应体不被吞
- [x] 2.2 在 `internal/master/console.go` 的 `v1` 组挂载 `h.AuditMiddleware()`；规则表覆盖 `/c2/cmd`、`fakeproc`、`executefile`、`zipfile`、`createdir`、`renamefile`、`delfileonhost`、`uploadtohost`、`downfileonhost`、`settime`、`hostexit`、`setremark`、`hostremove`、`cleartasklog`、`modserverip`、`updateyunfunc`、`filegrant`、`syncfiledel`、`fileinfo`、`filedel`、`plugininfo`、`delplugin`、`loadplugin`、`createtrojan`、`deltrojan`、`shellcode`、`stagershellcode`、`linuxshellcode`、`worker/add`、`worker/remove`；只读与 `getproc`/`getfilelist` 不入表。验证：`go test ./internal/master/api/...` 覆盖命令/文件/节点三类路由落库与只读路由不落库
- [x] 2.3 升级显式审计：`internal/master/api/user.go` 的 12 处 `UserOptLogs` 改用带 action/target/ip 的 `h.audit(...)`；`login.go` 登录成功/失败与登出写 `login/login_failed/logout`；`pty.go` 的 `auditPty` 补 `pty_open`、主机与终端节点。验证：单测断言字段正确，且 `worker/add` 的 16 位 key、`modpwd` 的口令、`0xA5/0xA6/0xB3` 的 token/会话密钥不出现在任何日志字段

## 3. 主机任务摘要

- [x] 3.1 新建 `internal/master/api/tasksummary.go`：按 `0x001/0x002/0xA1-0xB3` 生成 `action`（中文名）与 `summary`（脱敏摘要），`0xA5/0xA6` 丢弃地址与 token，`0xB3` 丢弃 ws 地址与 16 位会话密钥，格式异常不回显原文。验证：新增 `tasksummary_test.go`，逐类型断言摘要且断言 token/密钥不出现
- [x] 3.2 修改 `internal/master/api/cmd.go` 的 `echoTaskList`，在 `taskItem` 增加 `action`/`summary`，其余字段与顺序不变。验证：单测解析响应，断言全任务类型字段齐全、命令原文保留

## 4. 查询与清空 API

- [x] 4.1 新建 `internal/master/api/audit_query.go`：`OptLogList`（分页、操作人/动作/关键字/时间范围、时间倒序、返回 `total/items/actions`，不加 admin 门槛）与 `OptLogClear`（`requireAdmin`、事务删除 + 墓碑、失败返回业务码）；在 `internal/master/console.go` 的 `user` 组注册 `POST /user/optlog` 与 `POST /user/optlog/clear`。验证：新增 `audit_query_test.go` 覆盖分页/筛选/普通操作员可读/清空权限与墓碑，`go test ./internal/master/api/...` 通过

## 5. 前端 API 与归一化

- [x] 5.1 新建 `web-client/src/api/logs.js`（`listOptLogs`、`clearOptLogs`）并在 `web-client/src/api/index.js` 导出。验证：`cd web-client && npm run build` 通过
- [x] 5.2 扩展 `web-client/src/api/normalize.js`：`taskView` 增加 `action`/`summary`，新增 `optLogView`（`result === 'true'`、`actionLabel`、`timeText`）；扩展 `web-client/src/api/__tests__/normalize.test.js`。验证：`npm run test` 通过

## 6. 全局执行日志页

- [x] 6.1 新建 `web-client/src/views/log/index.vue`：时间/操作人/IP/操作/目标/详情/结果列，关键字/操作类型/操作人/时间范围筛选，服务端分页，自动刷新开关，admin 清空二次确认，主机目标名称映射与 `#/host/<id>` 跳转。验证：`npm run build` 通过，dev 环境 `#/log` 可打开并完成一次筛选/翻页/刷新
- [x] 6.2 在 `web-client/src/router/index.js` 增加 `/log` 子路由（`meta.title = '执行日志'`），确认侧边栏自动出现菜单且高亮正确。验证：`npm run build` 通过，dev 环境菜单可见

## 7. 主机详情执行日志改造

- [x] 7.1 改造 `web-client/src/views/host/detail.vue`：`cmdLogs` 改为全量任务 + `logFilter`（全部/命令/文件/其他）；`lines` 每条输出秒级时间、操作人、动作与摘要，`0xA1` 保留多行回显，其他类型显示结果或等待状态；标题改「主机执行日志」并显示条数；清空仍仅 admin。验证：`npm run build` 通过，dev 环境对一台主机能看到命令/投递/回传等任务与操作人，页面不出现 token/会话密钥

## 8. 文档与收尾

- [x] 8.1 更新 `CLAUDE.md`：Web UI 表增加 `#/log` 与数据来源；数据库说明补充 `user_opt_log` 新列、审计范围与清空策略；明确无协议/Beacons 变更。验证：文档与实现一致，`grep user_opt_log CLAUDE.md` 有对应说明
- [x] 8.2 全量验证：`go test ./...`、`cd web-client && npm run test && npm run build`、`openspec validate --all` 全部通过。验证：三条命令退出码为 0
- [x] 8.3 端到端联调：Redis 替身 + master + http_bind_worker，执行命令/投递/回传/建目录/生成后门/添加节点/用户管理/登录登出，检查全局页与主机页的记录、时间、用户名、结果与脱敏；普通操作员清空返回权限无效。验证：页面与数据库记录符合 spec 场景

## Workflow follow-up

- 人工评审提案与 delta 后，再进入实施。
- 实施完成、tasks 逐项勾选后运行 `openspec archive "execution-log-audit"`，并同步 `openspec/specs/console-webui/spec.md` 的 Purpose（如仍写五个模块则改为六个）。
- 归档后复跑 `openspec validate --all`。
