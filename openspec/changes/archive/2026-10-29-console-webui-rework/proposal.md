# Proposal

## Why

现有 `web-client/` 仍是 vue-admin-template 时代的浅色后台，页面与当前四进程架构脱节：节点管理仍按旧概念展示、仪表盘没有平台侧可观测性、文件页按主机目录而非 fileworker 的对象分区组织，也无法体现按需拨号、直传凭证等现行约束。继续沿用会让操作员在授权测试中难以判断节点、主机与文件节点的真实状态；仅把原型静态搬入又会因数据来自 mock 而不可用。因此需要以原型为设计基准重做控制台，并把原型依赖、当前后端缺失的可观测性与节点状态接口补齐。

## What Changes

- 替换 `web-client/` 为原型技术栈：Vue 2.7 + Vite 5 + Element UI + ECharts 深色控制台，hash 路由、相对资源路径、开发代理指向 master。
- 新增登录页与会话接入：沿用 master 的 `/login`、`/user/info`、`/user/logout`，Authorization 头携带令牌，业务码 401 统一回登录；保留管理员/普通操作员角色提示。
- 五个模块：
  - 仪表盘：节点/主机/会话/任务统计、master 资源（CPU/内存/磁盘/网络/进程 TOP10）、近 7 日趋势、OS 分布，5 秒刷新资源、15 秒刷新汇总。
  - 节点管理：按台账展示 http/ws/file 三类节点（监听器/终端通道/文件），支持添加（IP、端口、16 位接入密钥、备注）、按需探活、移除；**不提供节点编辑，不回显接入密钥**。
  - 主机管理：按监听器节点筛选；本地/出口 IP、主机名、账户、系统、PID、在线状态、睡眠倒计时、备注；下线/删除/批量操作。
  - 主机详情：基本信息、命令执行（异步任务 + 任务日志轮询）、文件投递/回传与主机目录浏览（经所选文件节点中转）。
  - 后门生成器：按真实 `CreateTrojan` 入参生成（系统/架构/UPX/garble/nocgo/http_set），选择监听器（编译节点）与文件节点（产物落点），展示生成历史与下载；保留 shellcode/stager/loader 生成入口。
  - 文件管理：按 fileworker 的桶组织（回传/插件/后门产物），元数据列表、凭直传凭证下载、管理员删除、管理员上传插件包、分区用量；不再使用目录树/新建文件夹。
- 后端补齐：
  - 新增 `pkg/sysinfo`（Linux `/proc` 采样，无新依赖）与 `POST /api/v1/c2/sysinfo`。
  - 新增 `POST /api/v1/c2/dashboard/overview`，聚合台账、各 http 节点主机、任务统计、文件节点产物数、OS 分布与近 7 日趋势。
  - master 新增 `task_stat`、`dashboard_daily` 两张本地表；任务成功入队时累加当日计数，汇总接口按日快照在线主机数。
  - `worker` 台账持久化 `detail_json` 并在节点列表返回；三类 worker 的 `GetStatus.detail_json` 增加系统资源摘要（fileworker 保留分区用量）。
  - 添加节点支持可选备注。
  - `HostInfoMsg` 增加非破坏性的 `current_process` 字段，把 worker 已保存的当前 PID 透出给主机列表与详情（新字段号，旧调用方忽略即可）。
- 移除/不迁移：旧用户管理、登录日志、独立插件管理/加载页、独立文件同步/木马列表页、进程管理/进程伪造/执行程序/压缩/重命名面板、云函数配置页、超级终端页。
- **BREAKING**（对操作员可见）：旧页面的 URL 与交互不再存在；控制台入口仍为 `/<console_path>/#/...`。旧 web-client 的构建命令从 `build:prod` 改为 Vite `build`。

## Capabilities

### New Capabilities

- `console-webui`: 控制台前端行为：登录与会话、五模块的展示与交互、与 master 控制台 API 的契约、构建与静态托管约束。
- `platform-monitoring`: master 侧平台资源采样、仪表盘聚合、任务/主机日统计接口与数据留存语义。

### Modified Capabilities

- `worker-registry`: 节点台账持久化并透出 `detail_json`、添加节点可带备注、节点列表仍不回显接入密钥。
- `rpc-contract`: `HostInfoMsg` 增加非破坏性的 `current_process` 字段，随主机列表与详情返回当前 PID。

## Impact

- 进程：master（新接口/新表/台账字段/任务计数）、http_bind_worker/websocket_bind_worker/fileworker（`GetStatus.detail_json` 增加系统摘要）、web-client（整体替换）、构建脚本。
- 代码：`web-client/**`、`internal/master/api/{dashboard,sysinfo,host}.go`、`internal/master/console.go`、`internal/master/registry/registry.go`、`pkg/model/{worker,stat,db}.go`、`pkg/sysinfo/**`、三个 worker 的 `rpcserver/server.go`、`mise.toml`、`build/scripts/frontend.sh`、`CLAUDE.md`、`openspec/config.yaml` 的前端技术栈描述。
- 数据：master 库新增 `task_stat`、`dashboard_daily`；`worker` 表新增 `detail_json` 列（AutoMigrate，向后兼容）。无 Redis/worker 库结构变化。
- 协议面：**不改** 控制面/数据面路由下标、任务类型、token 传输位置、桶权限；**不改** Beacons 模板与后门源码树。`HostInfoMsg` 新增 `current_process` 字段（新字段号，非破坏性），并扩展 `WorkerStatus.detail_json` 的 JSON 内容（proto 字段已存在）与控制台 HTTP 接口。
- 依赖：前端新增 Vite 5 构建链（原型已带），Node 需 18+（本项目改用 22）；后端仅用标准库，`vendor/` 不新增依赖。
- 兼容性：旧 `worker` 台账记录缺 `detail_json` 时按空对象处理；fileworker 旧 `detail_json` 为数组的格式由前端兼容解析；旧控制台 URL 不存在，需告知操作员。
- 风险：平台资源监控为 Linux-only，非 Linux 明确返回不可用；7 日趋势从本次上线起按日累积，历史空档以空值展示，不伪造数据。
