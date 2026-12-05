# Proposal

## Why

MCP 接入面目前只覆盖 28 个工具，对照 `internal/master/console.go` 的 88 条受保护路由，NC 反弹主机、端口转发、超级终端、节点生命周期（添加/移除/探活/回连地址/云函数）、主机文件与程序操作、插件、执行日志、用户与角色、MCP 自身管理都没有出口。AI 在真实任务里只能做到「发现节点 → 下发命令」，一旦要开终端、建转发、投递插件、清理主机或做运营治理就必须回到控制台人工操作。能力缺口让 MCP 的审批与审计只覆盖半条链路：控制台里的同名操作有执行日志，MCP 面却没有入口，操作员也无法把整套流程交给 AI 并保留同等把关。

不补齐这些出口，MCP 对外承诺的「AI 可调用平台能力」与实际能力长期不一致，且每新增一个控制台路由都要再补一次工具，漂移会继续扩大。

## What Changes

- **NC 反弹主机（5 条）**：新增 `nc.host.list/remark/close/remove/session`，复用 NcWorkerService 与控制台 handler；终端凭证由 master 铸发、单次使用，凭证不入日志。
- **端口转发（6 条）**：新增 `proxy.forward.list/create/close/remove/remark/redispatch`；创建仍经 0xB5 编排，失败回收；16 位转发 key 与控制 WS 地址不回显、不入日志。
- **超级终端（1 条）**：新增 `host.terminal.open`，复用 CreateSession → 0xB3 → 操作员凭证编排。
- **节点生命周期（9 条中的 7 条 + 2 条兼容映射）**：新增 `worker.add/remove/probe/server.get/server.set/yunfunc.get/yunfunc.set`；旧 `getendpoints/getresources` 由 `platform.worker.list` 的 `kind=http|file` 覆盖，不再注册重复工具。
- **主机操作（9 条）**：新增 `host.exit/remark/settime/proc.fake/exec/file.zip/dir.create/file.rename/tasklog.clear`。
- **插件（3 条）**：新增 `plugin.list/info/load`；BOF 参数用 object 参数接收，由 bofmeta 打包，参数正文不入审计。
- **执行日志（3 条）**：新增 `log.system.list/log.audit.list/log.audit.clear`。
- **用户 / 角色（13 条）**：新增 8 个用户工具与 5 个角色工具；用户列表剔除口令密文，创建/重置的一次性口令只在响应回显。
- **MCP 自身（8 条）**：新增 `mcp.status/stats/setting/key.list/key.add/key.del` 与 `mcp.approval.decide`；审批决定在 MCP 面**只允许撤回（reject）**，批准必须回控制台完成，避免 AI 自批危险操作。
- **仪表盘（1 条）**：新增 `platform.sysinfo`，暴露 `/c2/sysinfo` 的 /proc 资源明细。
- **能力清单**：`pkg/workersdk/capability.go` 的五类内置清单补齐上述节点级操作（pty/nc/proxy 从空清单变为有声明）；参数类型允许 `object`（自由结构提示，不递归校验）。
- **风险档口径**：`dangerous` 只用于不可逆/破坏性操作（删除、清空、终止、移除、服务关闭）；创建用户/key、重置口令、建转发等追加型操作按 `normal` 直接执行，但权限点仍与控制台路由一一对应。
- **缺陷修复**：`host.dir.create` 改为把新目录拼到传入的父目录下（原实现取父目录的父目录）；Linux 远端路径改用 `path` 拼接，不随 master 所在平台产生反斜杠。
- 受影响进程：**仅 master**（`internal/master/api`、`internal/master/mcp`、`pkg/workersdk`）。RPC/proto、控制面/数据面后门线格式、路由下标、任务类型、token 位置、桶权限矩阵全部不变，Beacons 四棵模板树无需改动。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `mcp-service`：工具目录从 28 个扩展到 83 个；节点依赖工具要求五类能力清单声明对应操作；审批决定在 MCP 面只开放撤回；新增凭证类结果的脱敏与审计口径。

## Impact

- 代码：`pkg/workersdk/capability.go`、`internal/master/mcp/server.go`、`internal/master/api/{mcp_exec.go,mcp_common.go,cmd.go}` 与新增的 `mcp_tools_{nc,proxy,pty,worker,plugin,log,admin,mcp}.go`。
- 文档：新增 `docs/mcp-tools.md`（88 条路由 → 工具映射与语义）；更新 `docs/rpc-spec.md` 能力清单说明与 `CLAUDE.md` MCP 章节。
- 测试：`internal/master/api/testdata/mcp_tools_list.snapshot.json` 重新生成（71 个可见工具，全节点 83 个）；新增 NC/代理/终端/主机/插件/节点/治理面 MCP 集成用例。
- 兼容性：全部 additive；旧 worker 无需升级（同 spec 能力清单取并集，master 内置清单即时生效）；旧 MCP 客户端不受影响（原有工具 id、参数与响应形状不变；`platform.worker.list` 仅新增可选 `kind`）。
- 数据库：无表结构变更。
