# Design

## Context

- 现有 `web-client/` 是 Vue CLI 4 + Vue 2.6 + Element UI 的浅色后台，接口层按旧版 `/api/v1` 直接调用；页面结构、术语与当前四进程架构不一致。参见 `proposal.md` 的 Why。
- 原型 `原型/` 是 Vue 2.7 + Vite 5 + Element UI + ECharts 的深色控制台，含五个模块与 mock 适配器；原型 README 已说明只需替换 axios 适配器即可接真实后端。
- master 控制台接口统一为 `/api/v1`，成功业务码为 200（不是原型的 0）；鉴权令牌放 `Authorization` 头且无前缀；主机列表必须带 `?worker=<http 节点名>`；文件字节流经 `GrantOperatorAccess` 凭证由浏览器直连 fileworker。
- `WorkerStatus.detail_json` 字段已存在但 http/ws 未使用，fileworker 仅用它上报分区用量；master 台账目前不持久化该字段。
- 后端使用 `vendor/`，不引入新的 Go 依赖；部署目标为 Linux 容器。
- 构建链 `build/scripts/frontend.sh` 固定消费 `web-client/dist/index.html` 并同步到 `build/dist/frontend`；master 的 `static_dir` 与该路径绑死。

## Goals / Non-Goals

**Goals:**

- 原地替换 `web-client/`，保持发版脚本、静态目录与 `/<console_path>/` 访问方式不变。
- 用真实 master API 驱动五个模块；所有旧接口的字段差异集中在前端 API 归一化层处理。
- 以最小后端改动补齐仪表盘所需资源采样、聚合统计与节点状态详情，不引入新 gRPC 方法与 proto 变更。
- 保持安全边界：接入密钥不回显、文件字节流不经 master、管理员接口继续由 master 复核。
- 不改变后门控制面/数据面路由、任务类型、token 传输位置与 Beacons 模板。

**Non-Goals:**

- 不迁移用户管理、登录日志、独立插件管理/加载、超级终端、进程管理/伪造、执行程序、压缩、重命名、云函数配置等旧页面。
- 不提供任意对象浏览、目录树、新建文件夹、重命名或通用对象上传；文件页只围绕回传、插件、后门产物三类元数据与插件包上传。
- 不实现跨平台资源采样；非 Linux 明确标记不可用。
- 不为 7 日趋势回填历史数据，也不伪造缺失日期。
- 不在后门生成器中提供 mutex、通信密钥、重连间隔、抖动、持久化方式、附加 JSON 等后端不支持的参数，也不展示 SHA256。
- 除 `HostInfoMsg.current_process` 这一非破坏性 additive 字段外，不新增/修改 `pkg/proto/*.proto` 的 RPC 契约；不改 Beacons 模板与后门源码树。
- 不支持修改已添加节点的地址、密钥或备注；需要变更时移除后重新添加。
- 不改变 worker 启动不注册、无周期心跳、master 按需拨号的连接模型。

## Decisions

### 1. 原地替换 web-client，采用 Vue 2.7 + Vite 5

替换 `web-client/package.json`、构建配置与 `src/`，保留目录名、`dist` 输出与 `build/scripts/frontend.sh` 的消费路径。Vue 2.7 保留 Element UI 2.x 兼容性，Vite 5 支持 Node 22 与更快的构建；hash 路由与 `base: './'` 保证在 `/<console_path>/` 子路径下无需 SPA 回退即可访问（master 的 `NoRoute` 返回伪装页，history 模式会 404）。

替代方案：新建 `web-console/` 目录并在构建脚本中切换路径——会撕裂 `Config/master.json`、`package.sh`、Docker 构建上下文与文档，收益低；升级 Vue 3 + Element Plus——重写成本高，且与原型技术栈不符。

### 2. 前端直接使用真实 API，不保留原型 mock

原型的 mock 网关按 `/api/workers` 等原型路径设计，与本变更的 `/api/v1/c2/*` 归一化契约不同；为避免维护两套数据模型，删除了 `src/mock`。本地 UI 联调直接连 master（本地可用最小 Redis 替身）。接口归一化集中在 `src/api/`，视图不直接依赖 master 的旧字段名。

替代方案：保留 mock 并另写适配层——需要为每个真实端点维护一份 mock 数据与转换，收益低且容易与真实契约漂移。

### 3. 节点类型按真实后端映射，不虚构 builder

`http_bind_worker` 显示为“监听器节点”，同时具备后门编译能力；`websocket_bind_worker` 显示为“终端通道节点”（骨架期标注未启用）；`fileworker` 显示为“文件节点”。后门生成器页直接选择监听器节点作为编译节点。原型中的 builder 类型不再出现。

替代方案：新增独立 builder 节点概念——需要改架构与 worker 类型，本变更范围外；把同一 http 节点同时显示为 listener 与 builder——会让台账与统计重复计数。

### 4. 主机 PID 使用 additive proto 字段

worker 的主机库里已保存后门上报的 `current_process`（PID），但 `HostInfoMsg` 只定义了
`process`（0xA2 进程列表缓存），master 的主机列表与详情拿不到 PID。为满足控制台展示，
在 `HostInfoMsg` 追加字段号 15 的 `current_process`，由 http_bind_worker 的 `toProto`
填充、master 的 `hostView` 透出；`process` 字段语义保持不变。新字段对旧调用方不可见，
不改变服务方法与路由，Beacons 无需改动。

替代方案：复用 `process` 字段——会让列表的 PID 与详情的进程列表缓存语义冲突；
去掉 PID 展示——与原型和主机排查需求不符。

### 5. 节点列表不透出接入密钥，不提供编辑

原型中的“RPC Key”列改为规范标识/版本；添加节点表单要求输入 IP、端口、16 位密钥与备注，密钥只用于提交，不在列表/详情/探活响应中出现。已添加节点不支持改地址或改密钥；需要变更时移除后重新添加。master 侧继续按密文落库、按需解密拨号。

替代方案：提供“查看密钥”接口——扩大密钥泄露面；提供编辑接口——需要重新鉴权与重新发现，语义等同重新添加。

### 6. 节点状态详情复用 detail_json 并持久化到台账

master 在添加/探活成功时把 `WorkerStatus.detail_json` 写入 `worker.detail_json` 列（AutoMigrate 新增，旧记录为空），节点列表原样透出该字段。http/ws/file 三类 worker 都用共享的 `pkg/sysinfo` 生成系统摘要；fileworker 把原有分区用量与系统摘要合并为一个 JSON 对象。前端按“对象/数组/空”三种形态兼容解析，避免旧数据导致页面崩溃。

替代方案：新增 proto 字段承载系统信息——需要改 `common.proto`、重新生成代码并同步 RPC 文档，属破坏性协议演进；master 每次列表都逐节点探活——N 个节点产生 N 次 RPC，列表不再是零 RPC。

### 7. 资源采样使用标准库读取 Linux /proc

新增 `pkg/sysinfo`：CPU 使用率与进程 CPU 通过两次 `/proc/stat`、`/proc/<pid>/stat` 采样（约 200ms 间隔）；内存来自 `/proc/meminfo`；磁盘来自 `/proc/mounts` + `statfs`；网络来自 `/proc/net/dev`；操作系统与内核来自 `/etc/os-release` 与 `uname`。结果缓存约 2 秒，短时间重复请求复用缓存。进程监听端口不实现（需要 socket inode 映射），前端显示为“-”。

替代方案：引入 gopsutil——需要更新 `go.mod`/`vendor`，与离线构建约束冲突；后台常驻采样协程——增加生命周期与并发复杂度，收益有限。

### 8. 任务统计落在 master，不新增 worker RPC

在 master 的 `sendTask` 成功入队后按本地日期累加 `task_stat`；`dashboard/overview` 读取总数与今日数。7 日趋势使用 `task_stat` 的任务计数与 `dashboard_daily` 的每日在线主机快照；快照在每次聚合请求时按日 upsert，缺失日期返回 null。计数只覆盖经 master 下发的任务，独立操作员 CLI 直连 worker 的任务不计入。

替代方案：新增 `GetTaskStats` RPC 从 worker 汇总——需要 proto 变更与三类 worker 实现，且要按主机逐个查询；从 worker 任务日志实时聚合——每次仪表盘刷新产生大量 RPC。

### 9. 仪表盘聚合接口逐节点容错

`dashboard/overview` 遍历台账中的 http 节点，逐节点调用 `ListHosts`，单节点超时（约 5 秒）或失败只记录到响应的 `unavailable` 列表，不使整体失败；文件节点产物数通过默认文件节点统计，不可用时按 0 处理。前端每 15 秒刷新汇总、每 5 秒刷新资源。

替代方案：前端逐节点调用 `/c2/gethostinfo`——把聚合逻辑与容错散落到浏览器；全部节点串行且无超时——一个离线节点会拖垮仪表盘。

### 10. 文件管理改为“桶 + 元数据”，不做目录树

文件页按 fileworker 的逻辑分区展示：回传（sync）、插件（plugin）、后门产物（trojan）；列表来自现有元数据接口，下载走 `filegrant` + 浏览器直连，删除走现有元数据删除接口（admin），插件包上传走 temp 直传 + `plugininfo` 加工（admin）。分区用量来自节点 `detail_json`。不新增对象列举接口，因此 shellcode 分区只展示用量、不展示对象列表；其产物在生成响应中直接取得下载凭证。

替代方案：新增 `ListObjects` 代理接口做通用对象浏览器——会暴露对象 key、扩大权限面与后端改动；按元数据展示已覆盖操作员真正需要的文件。

### 11. 主机文件管理复用现有 0xA4/0xA5/0xA6 链路

- 主机目录浏览：`/c2/getfilelist`（缓存命中直接展示；未命中下发 0xA4 并轮询 `/c2/gettasklog`）。
- 投递到主机：浏览器先上传到 temp 分区取得对象 key，再调用 `/c2/uploadtohost` 下发 0xA5。
- 从主机回传：调用 `/c2/downfileonhost` 下发 0xA6，回传完成后在 sync 元数据列表中下载。
- 删除/新建目录：`/c2/delfileonhost`、`/c2/createdir`。

不新增主机文件树接口，也不把字节流引到 master。替代方案：新增统一的主机文件浏览 API——与现有 worker 缓存和任务模型重复。

### 12. 鉴权存储与 401 处理

令牌保存在浏览器 localStorage（键名独立于旧站），请求拦截器统一设置 `Authorization`；业务码 401 时清除令牌并跳转登录页。登录请求不依赖外部 IP 查询服务，来源 IP 由 master 记为未知，避免控制台访问第三方站点。

替代方案：沿用 Cookie——后端只读 Authorization 头，需要额外封装且容易与旧站键名冲突；sessionStorage——关闭标签页即失效，操作体验较差。

### 13. 构建与部署

`mise.toml` 的 Node 版本从 16 升到 22；`build/scripts/frontend.sh` 改为执行 `npm run build` 并继续校验/同步 `web-client/dist`；Vite 开发服务器把 `/api/v1` 代理到 `http://localhost:8080`，端口沿用 9528。发版包中的前端路径与 master `static_dir` 不变。

替代方案：保留 Vue CLI 构建原型源码——需要为 Vite 语法与 Vue 2.7 补 webpack 配置，且 Node 16 无法运行 Vite 5。

## Risks / Trade-offs

- [容器内 /proc 反映宿主或 cgroup 之外的资源] → 资源面板标注为“master 所在主机”，不承诺容器限额；数值异常时以不可用/说明呈现，不伪造。
- [聚合接口随 http 节点数量线性增加 RPC 延迟] → 逐节点超时 + 部分失败标记 + 前端 15 秒刷新；节点很多时可后续加缓存。
- [任务统计只覆盖 master 下发] → 界面文案使用“任务下发”，不宣称覆盖全部 worker 任务；独立 CLI 任务不计入。
- [7 日趋势首日无历史] → 明确以空档展示，不插值；随着使用逐日累积。
- [fileworker detail_json 从数组变为对象] → 前端兼容数组与对象；当前 master 未透出该字段，无已知外部消费者。
- [旧页面功能缺失] → 在提案与交付说明中列出未迁移页面；用户管理、PTY、插件加载等需后续提案补齐。
- [localStorage 令牌的 XSS 暴露面] → 服务端会话固定 3 小时、无第三方脚本；后续可加 CSP。替代的 Cookie 方案同样无法消除 XSS 风险。
- [Node 16 → 22 影响其他脚本] → 同步更新 `mise.toml` 与文档；openspec CLI 也可直接使用默认 Node 22。
- [Element UI 深色层为手写覆盖] → 设计令牌集中在 `element-dark.css`，新增组件优先复用现有覆盖，避免散落样式。

## Migration Plan

1. 先提交/备份旧 `web-client` 与当前 `build/dist/frontend`，作为回滚基线。
2. 发布 master：新增表与 `worker.detail_json` 由 AutoMigrate 增量创建；新接口对旧前端无影响。
3. 发布三类 worker：`GetStatus.detail_json` 增加系统摘要；旧 master 会忽略新增内容。
4. 构建并发布新前端：`./build.sh frontend` → `build/dist/frontend`；验证登录、节点列表、主机列表、命令下发、文件授权、仪表盘资源与聚合。
5. 回滚：恢复旧 `build/dist/frontend` 与旧 `web-client` 即可；新增表/列与 detail_json 对旧前端无害，无需回滚数据库。
6. 操作员通知：旧页面 URL 不再可用，控制台入口改为 `/<console_path>/#/dashboard`；节点重新添加需要终端输出的 16 位密钥。
