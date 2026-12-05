# Tasks

## 1. 能力清单与参数校验

- [x] 1.1 `pkg/workersdk/capability.go`：HTTP 清单补 `host.exit/remark/settime/proc.fake/exec/file.zip/dir.create/file.rename/tasklog.clear/terminal.open`、`plugin.load`、`proxy.forward.create`、`worker.server.get/set`。验证：`go test ./pkg/workersdk/` 内置清单自校验通过。
- [x] 1.2 同文件：file 清单补 `plugin.list/plugin.info/plugin.load`；pty/nc/proxy 清单从空清单改为声明各自业务操作。验证：`TestBuiltinCapabilityOperations` 覆盖 nc/proxy/pty 关键操作风险档。
- [x] 1.3 同文件：跨类型操作（`host.terminal.open`、`plugin.load`、`proxy.forward.create`）在涉及的两类清单里参数一致；放开参数级 `object` 类型（自由结构、不递归校验）。验证：`TestBuiltinCapabilityParity`、`TestCapabilityAllowsObjectParam` 通过。
- [x] 1.4 `internal/master/mcp/server.go`：`validateArgs` 支持 `object` 参数类型。验证：`plugin.load` 用对象参数调用成功，非对象被参数校验拒绝。

## 2. NC 反弹主机

- [x] 2.1 新增 `mcp_tools_nc.go`：`nc.host.list/remark/close/remove/session`，按 `nc` 节点过滤，列表支持 offset/limit。验证：`TestMcpNcHostTools` 覆盖列表/备注/下线/终端凭证。
- [x] 2.2 `nc.host.remove` 风险档 `dangerous`：未审批不下发，批准后调用 RemoveHost。验证：同用例断言审批前后 `removed` 计数。
- [x] 2.3 终端凭证（ws 地址 + operator token）只进响应；执行日志检索不到。验证：同用例扫描 `user_opt_log`。

## 3. 端口转发

- [x] 3.1 新增 `mcp_tools_proxy.go`：`proxy.forward.list/create/close/remove/remark/redispatch`；`create` 依赖 proxy+http 两类节点。验证：`TestMcpProxyForwardTools` 覆盖创建时下发 0xB5、列表不泄露 key/ws。
- [x] 3.2 `proxy.forward.remove` 危险档；`redispatch` 仅重新下发，不回显控制凭据。验证：同用例断言审批后删除与第二次 0xB5。

## 4. 超级终端

- [x] 4.1 新增 `mcp_tools_pty.go`：`host.terminal.open`，依赖 http+pty；未指定终端节点时取最早添加的节点。验证：`TestMcpPtyOpen` 断言 0xB3 下发、会话铸发与凭证回带。

## 5. 节点与监听器配置

- [x] 5.1 `mcp_tools_platform.go`：`platform.worker.list` 增加可选 `kind` 过滤（覆盖旧 getendpoints/getresources）；新增 `platform.sysinfo`。验证：`TestMcpWorkerTools` 断言 kind 过滤；`TestMcpAdminTools` 断言 sysinfo 返回 data。
- [x] 5.2 新增 `mcp_tools_worker.go`：`worker.add/remove/probe/server.get/server.set/yunfunc.get/yunfunc.set`；添加节点的接入密钥参数名用 `access_key` 以命中审计掩码。验证：`TestMcpWorkerTools` 断言台账写入、ModConfig、云函数读写、移除审批，并扫描日志无接入密钥。

## 6. 主机操作

- [x] 6.1 `mcp_tools_host.go` 新增 `host.exit/remark/settime/proc.fake/exec/file.zip/dir.create/file.rename/tasklog.clear`，任务类统一透传 `task_id`。验证：`TestMcpHostOps` 断言 0x001/0x002/0xA3/0xB2/0xA9/0xB1/0xB0 内容。
- [x] 6.2 `host.exit` 与 `host.tasklog.clear` 危险档；批准后才执行。验证：同用例审批路径。
- [x] 6.3 `internal/master/api/cmd.go`：建目录拼路径改为「父目录 + 新目录名」；Linux 路径用 `path` 拼接，避免 Windows master 生成反斜杠路径。验证：`host.dir.create` 用例断言 `0xB1|/tmp/d`；`host.file.rename` 断言 `/tmp/a,/tmp/b`。

## 7. 插件

- [x] 7.1 新增 `mcp_tools_plugin.go`：`plugin.list/info/load`；`load` 支持 BOF 的 `params` 对象与非 BOF 的 `arguments` 字符串，参数正文不入审计。验证：`TestMcpPluginTools` 断言 0xA8 五段内容、base64 打包与日志无参数正文。
- [x] 7.2 测试假文件节点补 `ProcessPlugin` 与插件元数据列表。验证：同用例 plugin.info 调用计数。

## 8. 执行日志、用户、角色与 MCP 自身

- [x] 8.1 新增 `mcp_tools_log.go`：`log.system.list/log.audit.list/log.audit.clear`（清空危险档）。验证：`TestMcpAdminTools` 覆盖查询与清空审批。
- [x] 8.2 新增 `mcp_tools_admin.go`：8 个用户工具 + 5 个角色工具；用户列表剔除 `password`；删除类危险档。验证：`TestMcpAdminTools` 覆盖增删改查、口令回显与日志扫描。
- [x] 8.3 新增 `mcp_tools_mcp.go`：`mcp.status/stats/setting/key.list/key.add/key.del/approval.decide`；审批决定只允许 reject 且限定本 key 记录。验证：同用例断言他人记录不可见、approve 被参数枚举拒绝、reject 生效。
- [x] 8.4 `internal/master/api/mcp_common.go`：补参数简写、分页、字段剔除与字符串数组助手。验证：`go build ./...` 与工具用例通过。

## 9. 装配、快照与文档

- [x] 9.1 `internal/master/api/mcp_exec.go`：注册 12 组工具并更新职责注释。验证：`tools/list` 快照生成成功（http+file 环境 71 个工具）。
- [x] 9.2 `internal/master/api/testdata/mcp_tools_list.snapshot.json` 重新生成，`TestMcpToolsListGroupsRegistered` 补新分组。验证：`UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot` 后不带环境变量重跑通过。
- [x] 9.3 新增 `docs/mcp-tools.md`：88 条受保护路由 → 工具映射、风险档与凭证口径；更新 `docs/rpc-spec.md` 能力清单说明与 `CLAUDE.md` MCP 章节。验证：文档中的工具 id 与快照一致。

## 10. 验证与交付

- [x] 10.1 本机门禁：`go build ./...`、`go vet ./internal/master/... ./pkg/workersdk/` 通过。
- [x] 10.2 Linux 验证机（Ubuntu 26.04 / Go 1.20.5）：`go test ./...` 全绿（含 `internal/master/api` 与 `pkg/workersdk`）。
- [x] 10.3 核对协议同步：本变更不涉及 `pkg/proto`、`docs/rpc-spec.md` 的线格式、路由下标、任务类型、token 位置与桶权限；Beacons 四棵模板树核对后无需改动。
