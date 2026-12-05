# Tasks

## 1. 组合权限与节点依赖判定

- [x] 1.1 `internal/master/mcp/catalog.go`：`Op` 增加 `ExtraPerms []string` 字段与 `RequiredPerms()` 方法，`PermKey` 保留兼容；重复权限点去重。验证：`go test ./internal/master/mcp/` 新增单测（多权限去重、单权限兼容）通过。
- [x] 1.2 `internal/master/mcp/server.go`：`tools/list`、`tools/call`、`ExecuteApproved` 改用 `RequiredPerms()` 全量判定，权限不足错误列出缺失权限点名。验证：新增表驱动单测——缺任一权限点时 list 隐藏、call 返回 403 语义、审批执行前重校验失败。
- [x] 1.3 `pkg/workersdk/capability.go`：file 内置清单补 `host.file.upload`/`host.file.download` 声明（schema 与 HTTP 清单同源）。验证：`go test ./pkg/workersdk/` 五类内置清单自校验用例更新后通过。
- [x] 1.4 `internal/master/api/mcp_exec.go`：`HasCapableMcpNode` 改为按 `RequiredKinds` 逐类型 ALL 检查。验证：新增单测覆盖 HTTP-only、file-only、双节点齐备、某类型节点自述清单缺项四种组合的可见性。
- [x] 1.5 `host.file.upload` 注册处声明 `ExtraPerms=[file:op]`；确认 fileworker `operatorPolicy` 对该路径的 `file:op` 复核不再撞墙。验证：`go test ./internal/master/api/` 组合权限集成用例通过。

## 2. 任务标识与精确查询（协议 additive）

- [x] 2.1 同步更新 proto：`pkg/proto/common.proto` 的 `Ack` 增加 `string task_id = 3;`；`pkg/proto/httpworker.proto` 的任务结果查询请求增加可选 `task_id/type/time_from/time_to/limit/offset` 字段；运行 protogen 重新生成 pb。验证：`go build ./...` 通过，`common.pb.go` 含 `TaskId` 字段且既有字段号未变。
- [x] 2.2 `internal/httpworker/rpcserver/server.go`：`SendCommand` 成功入队后把 `c2_task_log` 的 UUID 填入 `Ack.task_id`；`GetTaskResults` 支持过滤字段与稳定排序（`task_time` 倒序、同秒按 ID）。验证：新增 rpcserver 单测——下发回传 UUID、按 task_id 精确查询只回一条、同秒多任务分页不重不漏。
- [x] 2.3 同步更新 `docs/rpc-spec.md`：`Ack.task_id` 语义（UUID、旧 worker 空=降级）与 `GetTaskResults` 过滤字段说明，标注 additive。验证：文档可检索到两处字段说明，字段号与 proto 一致。
- [x] 2.4 同步核对 Beacons 模板：确认 `internal/httpworker/builder/beacons/http/` 四棵树无需改动（task_id 不进后门线格式）。验证：`git status` 显示 Beacons 目录无改动，交付说明记录核对结论。
- [x] 2.5 `internal/master/api/handler.go`：重构 `sendTask`/`task` 透出 `task_id`（新签名返回 `(bool, string, string)`），保留旧签名的包装函数；`GetProcess` 等直呼路径同步取任务标识。验证：`go build ./...` 与 `go test ./internal/master/api/` 通过，旧签名调用点行为不变。
- [x] 2.6 `internal/master/api/mcp_exec.go`：任务类工具响应统一携带 `task_id`（空值时标明降级并指引 `host.tasklog`）；新增 `host.task.get(host_id, task_id, offset, limit)`（master 二次过滤，结果分片）；`host.tasklog` 增加可选 `task_id/type` 过滤。验证：新增单测——同秒双任务各自取回、跨主机未找到、未知 ID 明确报错、旧 worker（mock 空 task_id）降级路径。
- [x] 2.7 `dsh-plugin-xuantong/`：便捷 action 与 `call` 结果解析兼容 `task_id` 字段（存在性判断，不破坏旧响应）。验证：插件 Node 测试新增 task_id 存在/缺失两用例通过。

## 3. 响应白名单、分页与参数审计

- [x] 3.1 `internal/master/api/mcp_exec.go`：`callInternal` 增加按工具的字段白名单包装（默认仍 `message+data`）；`host.proc.list` 白名单加 `format/process_json/process_at`。验证：新增单测断言进程结果含三个 v2 字段且无其他顶层字段。
- [x] 3.2 分页助手：任务结果与长列表支持 `offset/limit`，响应回带 `next_offset/truncated`，rune 边界截断；未传分页参数响应形状不变。验证：新增单测——翻页拼回与原文一致、中文结果无截半字符、无分页参数时字段与旧形状一致。
- [x] 3.3 `host.dir.list` 增加 `fresh` 参数映射 `isupdate`；`host.proc.list(fresh=true)` 返回旧基线与新任务 `task_id`。验证：`go test ./internal/master/api/` 参数映射用例通过。
- [x] 3.4 参数审计：`Op` 增加 `AuditArgs` 提取（缺省 `sanitizeArgs`），normal 及以上工具把命令/PID/路径/对象 key/节点名写入审计 content；`content_base64` 与凭证类参数掩码；批准后真实执行结果写审计且不重复计数。验证：新增单测——命令入日志、base64 不入日志、批准执行只新增审计不再计数。

## 4. 文件对象闭环

- [x] 4.1 `internal/master/api/mcp_exec.go`：拆 `mcpUploadToHost` 为「上传并登记 file 对象」+「0xA5 编排」两步，上传成功后调 `FileRegister`；登记失败走对象删除补偿，任务失败保留文件记录并回带对象 key。验证：新增单测覆盖登记失败补偿与任务失败可重投递两条路径。
- [x] 4.2 新增 `file.store.upload`（Base64 ≤3 MiB）与 `file.store.register`（登记已直传对象）：复用 `grantOperator`/`uploadObject`/`FileRegister`。验证：上传后 `file.store.list` 可见、重复 dispatch 无需重传的集成用例通过。
- [x] 4.3 新增 `host.file.dispatch(file_node, object_key, host_id, target_dir)`：复用 `UpFileToHost`，file 桶 PULL token 语义不变。验证：与 4.2 连通的闭环用例通过。
- [x] 4.4 新增 `file.object.grant(bucket, object_key, direction)`：复用 `FileGrant`/`GrantOperatorAccess`，桶与方向双重复核；响应含短 TTL 直连信息；token 不入日志与审批摘要。验证：新增用例——各桶各方向权限矩阵、越权拒绝、留痕检索无 token。
- [x] 4.5 `docs/rpc-spec.md` §5：补 MCP 面申请操作员直传凭证的说明（与控制台同链路）。验证：文档与 file-transfer delta 表述一致。

## 5. 载荷发现与产物列表

- [x] 5.1 新增 `implant.menu(listener)`：复用 `BuilderMenu`，透传五段菜单、禁用原因与默认值。验证：fake http worker 单测断言菜单键可直接用于 `implant.generate`。
- [x] 5.2 新增 `implant.artifact.list(file_node)`：复用 `GetAllTrojan`，同时给出删除用记录 ID 与下载用对象 key；`implant.artifact.delete` 与 `file.object.grant(bucket=trojan)` 标识不混用。验证：生成→列表→授权下载→删除的 fake 双节点集成用例通过，受保护源码包拒绝删除。
- [x] 5.3 `internal/master/api/mcp_exec.go` 注册逻辑按 host/file/implant 拆分为 `mcp_tools_host.go`/`mcp_tools_file.go`/`mcp_tools_implant.go`，共享 `callInternal` 与分页助手。验证：`go build ./...`、`go vet ./...` 通过，拆分前后 `tools/list` 输出一致（快照测试）。

## 6. 集成验证与归档准备

- [x] 6.1 核对 `openspec/changes/complete-mcp-core-workflows/specs/` 三份 delta 与最终实现一致（工具名、字段名、权限点）。验证：`openspec validate --all` 通过。
- [x] 6.2 全量代码门禁：`go build ./...`、`go vet ./...`、`go test ./internal/master/... ./internal/httpworker/... ./pkg/workersdk/ ./pkg/model/`、`go test -race ./internal/master/mcp ./internal/master/api`。验证：命令输出全部无错误。
- [x] 6.3 本机六节点联调（/tmp/xt-run）：真实 key 经 `POST /mcp` 走通——同秒双命令精确取回、上传→登记→投递→回传→grant 下载 SHA-256 一致、菜单→生成→列表→下载→删除闭环、双节点工具在单节点台账下隐藏。验证：联调命令输出与执行日志留痕符合预期，敏感信息扫描（access_key/token/base64）零命中。
