# Tasks

## 1. 平台资源采样（pkg/sysinfo）

- [x] 1.1 新建 `pkg/sysinfo` 的类型定义（CPU、内存、磁盘、网络、进程、主机信息）与 Linux `/proc` 解析函数，解析函数保持纯函数（输入为文本/字节）。验证：`go test ./pkg/sysinfo` 覆盖解析用例。
- [x] 1.2 实现 `Snapshot()`：两次 `/proc/stat` 与 `/proc/<pid>/stat` 采样（约 200ms）、`/proc/meminfo`、`/proc/mounts` + `statfs`、`/proc/net/dev`、`/etc/os-release`、`uname`，并加 2 秒结果缓存。验证：在 Linux 上 `go test ./pkg/sysinfo -run TestSnapshot` 返回非零 CPU/内存且缓存命中时间明显缩短。
- [x] 1.3 增加非 Linux 构建标签的降级实现，返回 `Available=false` 且不 panic。验证：`GOOS=darwin go build ./pkg/sysinfo` 通过，`go test` 含降级用例。
- [x] 1.4 补充解析器单元测试：`/proc/stat`、`/proc/meminfo`、`/proc/mounts`、`/proc/net/dev`、`/proc/<pid>/stat` 的典型行与异常行。验证：`go test ./pkg/sysinfo -run TestParse -v` 全部通过。

## 2. master 监控接口与统计表

- [x] 2.1 在 `pkg/model` 新增 `TaskStat`（日期主键、计数、更新时间）与 `DashboardDaily`（日期主键、主机总数/在线数、更新时间），实现 `TableName()` 并加入 `CenterModels`。验证：`go test ./pkg/model`，并用临时 SQLite 跑 AutoMigrate 后表存在。
- [x] 2.2 在 `pkg/model/worker.go` 为 `Worker` 增加 `DetailJSON` 列（JSON 空值兼容），确认 AutoMigrate 对旧库增量加列。验证：对现有 `master.db` 副本启动 master，`PRAGMA table_info(worker)` 出现 `detail_json` 且旧记录可读。
- [x] 2.3 在 `internal/master/api` 新增 `sysinfo` handler 并注册 `POST /api/v1/c2/sysinfo`，要求登录；返回 `pkg/sysinfo` 快照。验证：携带有效 token 调用接口返回 CPU/内存/磁盘/进程字段；无 token 返回 401 业务码。
- [x] 2.4 在 `sendTask` 成功入队后调用统计方法累加当日 `task_stat`，失败路径不计数。验证：单元测试覆盖成功/失败两个分支，或本机下发一次命令后查询 `task_stat`。
- [x] 2.5 实现 `POST /api/v1/c2/dashboard/overview`：汇总台账节点、遍历 http 节点主机（逐节点超时、失败标记 `unavailable`）、会话数、任务总数/今日数、默认文件节点产物数、OS 分布。验证：本机启动 master + 一个 http 节点 + 一个 file 节点后调用接口，JSON 字段完整；停掉一个 http 节点后接口仍成功并带不可达标记。
- [x] 2.6 在 overview 中按本地日期 upsert `dashboard_daily`，并组装最近 7 个自然日的任务计数与主机快照，缺失日期返回 null。验证：连续调用两次只产生一条当天快照；删除某天记录后接口返回 null 而非 0。
- [x] 2.7 为聚合逻辑（OS 分布、在线主机计数、趋势补空、部分失败合并）写不依赖 RPC 的单元测试。验证：`go test ./internal/master/api -run TestDashboard` 通过。

## 3. worker 台账状态详情与备注

- [x] 3.1 扩展 `registry.AddNode` 入参以接收 `detailJSON` 与备注，更新 master 添加节点调用点；旧字段行为保持不变。验证：`go test ./internal/master/registry` 与 `go test ./internal/master/api` 通过。
- [x] 3.2 在 `ProbeHttp` / `ProbeWs` / `ProbeFile` 成功路径把 `detail_json` 写回台账；失败路径保持原详情不变。验证：单元测试断言探活后台账 `detail_json` 更新、失败时不覆盖。
- [x] 3.3 `workerList` 响应增加 `detail_json`（无记录时返回 `{}`），`WorkerAdd` 接受可选 `remark` 并在重新添加时按规范保留/覆盖备注。验证：httptest 覆盖空详情、填写备注、重新添加无备注三条用例。
- [x] 3.4 增加台账详情/备注的存储层测试，确认旧记录缺列值不报错。验证：`go test ./internal/master/...` 全部通过。

## 4. 三类 worker 的状态详情

- [x] 4.1 http_bind_worker 的 `GetStatus` 用 `pkg/sysinfo` 生成 `detail_json` 系统摘要（OS/架构/CPU 核/内存/负载/磁盘/运行时长）。验证：`go test ./internal/httpworker/rpcserver` 断言 `detail_json` 可解析且含系统字段。
- [x] 4.2 websocket_bind_worker 的 `GetStatus` 同样返回系统摘要，保持 `ws/v1` 与空 `meta_json` 不变。验证：`go test ./internal/wsworker/rpcserver` 通过。
- [x] 4.3 fileworker 的 `statusJSON` 改为对象 `{"buckets":[...],"system":{...}}`，保留五个分区的计数与字节数。验证：`go test ./internal/fileworker/rpcserver` 断言对象含 `buckets` 与 `system`。
- [x] 4.4 更新三个 worker 的状态测试，覆盖旧 master 忽略新增字段、空 `detail_json` 可解析。验证：`go test ./internal/httpworker/... ./internal/wsworker/... ./internal/fileworker/...` 全部通过。
- [x] 4.5 在 `HostInfoMsg` 增加非破坏性的 `current_process` 字段（新字段号），由 http_bind_worker 的 `toProto` 填充、master 的 `toHostView` 透出，并同步 `docs/rpc-spec.md`。验证：重新生成 `httpworker.pb.go`；`go test ./internal/httpworker/... ./internal/master/...` 通过；本机 `gethostinfo` 返回 `current_process`。

## 5. 前端工程替换与构建

- [x] 5.1 用原型的 `package.json`、`vite.config.js`、`index.html`、`.env.development`、`.env.production` 替换 `web-client/` 对应文件，保留项目名与构建产物路径 `dist/`。验证：Node 22 下 `cd web-client && npm install && npm run build` 生成 `dist/index.html`。
- [x] 5.2 把原型 `src/` 的布局、组件、样式与五个视图迁入 `web-client/src`，删除旧 vue-admin 视图、图标与遗留 mock 页面（保留原型可选的 mock 适配器）。验证：`npm run build` 无未解析导入，产物不含旧页面 chunk。
- [x] 5.3 配置 Vite `base: './'`、hash 路由、端口 9528 与 `/api/v1` 开发代理到 `http://localhost:8080`。验证：`npm run dev` 后访问 `http://localhost:9528/#/login`，登录请求被代理到 master。
- [x] 5.4 更新 `mise.toml`：Node 从 16 改为 22，`frontend` 任务保持 `cd web-client && npm run dev`，openspec 任务可直接使用默认 Node。验证：`mise x -- node -v` 输出 v22，`mise run frontend` 能启动。
- [x] 5.5 更新 `build/scripts/frontend.sh` 为 `npm run build` 并保留 `dist/index.html` 校验与同步到 `build/dist/frontend`。验证：`./build.sh frontend` 成功后 `build/dist/frontend/index.html` 存在。
- [x] 5.6 更新 `web-client/README.md`（若保留）说明 Node 22、开发/构建、mock 开关与真实后端地址。验证：按 README 命令逐条执行可启动与构建。

## 6. 前端鉴权、API 层与数据归一化

- [x] 6.1 重写 `src/api/request.js`：真实 axios 实例、`VITE_API_BASE`（默认 `/api/v1`）、Authorization 头、业务码 200 成功、401 清会话跳登录、其他错误统一提示；原型 mock 网关不保留。验证：手工写入无效 token 后请求接口跳回登录页（已用无头浏览器验证）。
- [x] 6.2 实现令牌存储、路由守卫、用户信息 store 与登录重定向。验证：未登录打开 `#/host` 跳登录，登录后回到 `#/host`。
- [x] 6.3 新增深色登录页，调用 `/login` 并在成功后加载 `/user/info`。验证：用 `admin/12306.com` 登录进入仪表盘，顶栏显示用户名与角色。
- [x] 6.4 顶栏用户菜单接入 `/user/logout`，退出后清除令牌并回到登录页。验证：点击退出后浏览器返回登录页，再访问业务路由仍被拦截。
- [x] 6.5 编写 `src/api` 真实接口封装与归一化函数：节点台账、主机列表/详情、任务日志、文件元数据、凭据申请、后门生成/历史、仪表盘聚合与资源。验证：归一化函数用 Node 内置 test runner 覆盖，`npm run test` 通过。
- [x] 6.6 实现按需探活、添加节点、移除节点、主机备注/下线/删除、任务日志轮询、文件授权与直传下载/分片上传等调用封装。验证：本机已实测添加/探活、文件授权与直传下载命中正确路径。

## 7. 五个页面与交互

- [x] 7.1 仪表盘接入 overview 与 sysinfo：统计卡片、节点类型分布、CPU/内存曲线（前端 30 点历史）、磁盘/网络、进程 TOP10、7 日趋势与 OS 分布；5 秒刷新资源、15 秒刷新汇总。验证：本机启动 master 后页面数据与接口 JSON 一致（已截图核对）。
- [x] 7.2 节点管理页接入真实台账：http/ws/file 映射与标签、在线状态、规范/版本、最后在线、备注、资源摘要；添加对话框仅 IP/端口/16 位密钥/备注；测试与移除按钮。验证：本机添加 http/file 节点、探活并核对列表与详情（已截图）。
- [x] 7.3 主机管理页按监听器节点加载主机：本地/出口 IP、主机名、账户、系统、PID、最后心跳、睡眠倒计时、备注；状态按“当前时间 − 最后心跳 < 睡眠间隔”判定；备注保存、下线、删除、批量操作。验证：用模拟主机检查字段、PID 与倒计时（已截图）。
- [x] 7.4 主机详情基本信息与命令执行：异步下发、任务日志轮询、0xA1 结果渲染、执行中状态、管理员清除日志、修改睡眠间隔。验证：页面与接口已联调；成功回显需真实后门，本机以 `sendTask` 单测覆盖下发成功/失败分支。
- [x] 7.5 主机详情文件管理：选择文件节点、主机目录浏览（0xA4 缓存/轮询）、上传到 temp 后下发 0xA5、下发 0xA6 并从回传分区下载、删除主机文件、新建目录。验证：页面与授权/下载链路已联调；0xA4/0xA5/0xA6 的真实后门回显需真实主机。
- [x] 7.6 后门生成器接入真实参数：系统/架构/UPX/garble/nocgo/http_set、监听器（编译）与文件节点、生成中状态、产物历史、管理员下载、shellcode/stager/Linux 加载器入口。验证：本机实际生成 Windows x64 样本（7.41 MB）并出现在历史中，下载凭证链路已验证。
- [x] 7.7 文件管理页按桶展示：回传/插件/后门产物元数据列表、下载凭证直连、管理员删除、管理员插件包上传与加工、分区用量与节点信息；无目录树/新建文件夹/通用上传。验证：本机列出后门产物并直连下载 7.2 MB 对象；回传文件使用对象 key 下载（修复 `ListSyncFiles` 漏查 path）；插件上传复用既有 ProcessPlugin 链路。
- [x] 7.8 统一深色主题与响应式：将原型设计令牌、Element UI 深色覆盖、表格/表单/弹窗样式整理到 `styles/`，在 1280 与 1920 宽度下检查五个页面无布局溢出。验证：已用无头浏览器截图核对；主机表在窄屏隐藏次要列并保持关键信息。
- [x] 7.9 节点下拉组件与 store 改为真实台账数据：监听器、文件节点、终端通道分类正确，离线节点带标记且不可选或给出提示。验证：本机台账中的三类节点在各页面下拉正确分类，离线项禁用。

## 8. 文档、配置与兼容说明

- [x] 8.1 更新 `CLAUDE.md`：前端技术栈改为 Vue 2.7 + Vite 5 + Node 22；补充五个模块、新控制台 API（sysinfo/overview）、节点类型映射、未迁移页面与仪表盘数据语义。验证：文档中的命令与路径已对照仓库检查。
- [x] 8.2 更新 `openspec/config.yaml` 的 `context` 前端技术栈描述（Vue CLI → Vue 2.7 + Vite，Node 22），不加入临时内容。验证：`openspec context` 正常，`openspec validate --all` 通过。
- [x] 8.3 更新 `build/README.md` 与 `deploy/` 相关说明：前端构建命令、Node 版本、静态目录、发版包结构。验证：文档命令与 `./build.sh frontend`/`package` 行为一致。
- [x] 8.4 在 `docs/rpc-spec.md` 补充 `detail_json` 系统摘要与 `HostInfoMsg.current_process` 的说明（仅新增 additive 字段，不新增 RPC）。验证：文档与三个 worker 实际 JSON 一致；proto 仅新增 `current_process`。
- [x] 8.5 更新 `.gitignore` 与仓库说明，确保 Vite 缓存（`web-client/.vite` 等）不入库。验证：`git status --short` 不出现构建缓存。

## 9. 集成验证与交付检查

- [x] 9.1 运行后端全量测试：`go test ./...`，修复因台账字段、状态详情与统计表引入的回归。验证：命令全部通过。
- [x] 9.2 运行前端测试与构建：`cd web-client && npm run test && npm run build`。验证：10 项归一化测试通过，`dist/index.html` 生成。
- [x] 9.3 运行 `mise x node@22 -- openspec validate --all`，确认 delta 合法、无遗留占位。验证：9/9 通过。
- [x] 9.4 本机联调冒烟：启动 master、http_bind_worker、fileworker（按本地 Redis 替身），前端添加节点，逐项验证登录、节点探活、主机列表、命令下发、文件授权、仪表盘资源/聚合。验证：登录、添加/探活节点、主机列表、文件授权直连下载（7.2 MB）、仪表盘资源/聚合、Windows 样本生成均已实测；命令成功回显需真实后门，未在本机验证（下发成功/失败分支由 `sendTask` 单测覆盖）。
- [x] 9.5 完整打包冒烟：`./build.sh` 产出 `build/dist/APP.tar.gz`，检查包内前端 `index.html`、四个二进制与 Config 齐全。验证：`tar -tzf` 已确认 67 MB 包内四个二进制、Config、beacons 与前端 index.html 齐全，无临时 seed 页。
- [x] 9.6 协议面核对：`pkg/proto` 仅允许 `HostInfoMsg.current_process` 这一处 additive 字段变更；控制面/数据面路由、任务类型常量与 Beacons 模板无改动。验证：仓库中 `pkg/proto` 与 `beacons` 当前为未跟踪目录，`git diff` 为空；人工核对 proto 仅新增 `current_process` 并重新生成，Beacons 模板未改动。

## Workflow follow-up

- 提案评审通过后再执行 `/opsx:apply console-webui-rework`。
- 实施完成、tasks 全部勾选后执行 `/opsx:archive console-webui-rework`。
- 发版前通知操作员：旧页面 URL 不再可用，控制台入口改为 `/<console_path>/#/dashboard`；重新添加节点需要终端输出的 16 位接入密钥。
