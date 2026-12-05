# Proposal

## Why

控制台前端此前是**磁盘上的一份独立产物**：master 按 `master.static_dir` 从目录读
（缺省 `./build/dist/frontend`），发版包与容器镜像各带一份。这条链路有三个说不清的后果：

- **二进制与前端产物可能版本错位**。`master.static_dir` 指向的目录与 master 二进制是
  两份独立投递的东西，任何一次"只换了一个"的升级都会让控制台前端与后端 API 对不上：
  前端调的是新版接口、后端还是旧版，表现为白屏、菜单点不开、某个模块直接报错。
  升级说明只能靠人记住"二进制和前端产物必须一起换"——这正是最容易被漏掉的一步。
- **部署布局被前端目录绑死**。发版包必须带 `build/dist/frontend/`，容器里还必须靠
  `/data/build/dist` 软链把相对路径 `static_dir` 解析到镜像内的产物；`package.sh` 还要
  校验 `Config/master.json.example` 里的 `static_dir` 字面值与包内布局一致，对不上直接
  报错退出。为了让一个相对路径在两种交付形态下都成立，配置项与脚本里堆了一圈约束。
- **前端资源缺失时没有可读的信号**。`static_dir` 指到不存在的目录时，控制台路径下的
  静态资源全部 404，而未匹配路由又被伪装页接走，操作员看到的是一张与"前端坏了"毫无
  关系的假页面——排查方向从一开始就跑偏。

把前端产物用 `go:embed` 编译进 master 二进制，这三条一并消失：二进制即真相，
升级只换二进制，缺资源时二进制自己知道并能说清楚。

## What Changes

- **新增 `internal/master/webui` 包**：`//go:embed all:dist` 把前端产物编译进 master
  二进制；`Assets()` 返回可直接挂到 gin 的 `http.FileSystem`，并以「目录里有
  `index.html`」作为"这份二进制带前端"的判据。
- **master 控制台静态资源改为从内嵌 FS 提供**：`internal/master/server.go` 不再读
  `http.Dir(staticDir)`，改为挂载内嵌 FS。为保证换资源来源不改行为，新增
  `assetsFS` 适配层，把空路径解析成根目录（与 `http.Dir` 语义一致），并由
  `TestConsoleAssetsSameAsDisk` 逐条比对"磁盘目录"与"内嵌 FS"在同一组 URL 上的
  状态码、缓存头与响应体。
- **配置去掉 `master.static_dir`**：该字段不再有任何消费方，从 `MasterConfig` 与
  `Config/master.json.example` 删除。存量 `master.json` 里的 `static_dir` 键按未知字段
  忽略，加载与启动不受影响（`pkg/config` 的存量配置用例已覆盖）。
- **内嵌资源缺失时给出可读信号**：二进制里没有 `index.html` 时，master 启动日志打印
  告警，控制台路径返回 **503 提示页**（写明原因与 `./build.sh frontend` 的补救命令），
  而不是落进未匹配路由的伪装页或一片无提示的 404。
- **构建链跟着改**：`frontend.sh` 把产物同步到 `internal/master/webui/dist`；
  `backend.sh` 在该目录缺 `index.html` 时**拒绝编译 master**（把"发版时才发现控制台是
  提示页"提前到编译期）；Docker 的 `go-builder` 阶段把前端产物 `COPY` 进内嵌目录后
  再编译；`package.sh` 不再往发版包里带前端目录，也不再校验 `static_dir`；容器入口
  不再建 `/data/build/dist` 软链。

## Capabilities

### New Capabilities

- 无。

### Modified Capabilities

- `console-webui`：「控制台构建与静态托管约束」把"发版脚本同步到 master 的静态目录"
  改成"编译期内嵌进 master 二进制"，并补上"内嵌资源缺失时给 503 提示页并告警"这条
  行为。既有 requirement 的场景标题全部保留。
- `deployment-bootstrap`：「引导输出部署所需信息且不泄露到持久化存储」里
  "master MUST 打印……控制台静态资源目录"一项作废——内嵌之后没有静态资源目录可打印，
  改为打印控制台访问地址（含控制台路径前缀）。

## Impact

- **进程**：master（控制台静态资源来源、配置字段、启动输出）。
- **协议面**：无。控制台的 HTTP 路由、路径前缀、响应头与缓存策略均不变；
  **不动 `sdk/proto`、不动后门模板树、不动路由下标与任务类型**，因此不需要重新编译
  任何载荷。
- **配置**：`master.static_dir` 移除（存量配置里的该键被忽略，加载正常）。
- **部署形态**：裸机发版包不再带 `build/dist/frontend/`；容器镜像不再带前端目录、
  不再建 `/data/build/dist` 软链；升级只需替换 master 二进制。
- **构建链**：`frontend` 必须排在 `backend master` 之前（`backend.sh` 把关）；
  Docker 构建在 `go-builder` 阶段多一次 `COPY --from=frontend-builder`。
- **文档**：`CLAUDE.md`（配置段、构建段、目录约定）、`docs/deployment.md`（发版包结构、
  配置参考、故障排查）、`docs/rpc-spec.md` 与 `sdk/docs/rpc-spec.md`（master 配置字段
  列表）、`build/README.md`。
- **数据**：无数据库迁移。
