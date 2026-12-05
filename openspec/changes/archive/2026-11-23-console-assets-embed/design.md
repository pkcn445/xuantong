# Design

## 取舍

### 内嵌目录放在 `internal/master/webui/dist`，而不是 `web-client/dist`

`go:embed` 的模式不能含 `..`，也不能跨出包目录。前端源码在 `web-client/`，产物在
`web-client/dist`，两者都不是 Go 包目录，所以必须有一份"产物落到某个包目录里"的
中转。选 `internal/master/webui/dist` 而不是仓库根或 `pkg/` 下：

- 只有 master 提供控制台，资源不进 SDK 模块（`sdk/` 是独立 Go 模块，不该带控制台资源）。
- `internal/` 明确它不是对外契约（第三方 worker 用不到控制台前端）。
- 放在 `internal/master/` 下面，读代码的人从 `server.go` 的 import 就能找到它。

代价是多一次拷贝（`web-client/dist` → `internal/master/webui/dist`）。这份拷贝由
`frontend.sh` 承担，且**必须在编译 master 之前**完成——`backend.sh` 在内嵌目录缺
`index.html` 时直接拒绝编译 master，把"控制台只是个提示页"这种事故挡在编译期。

### 仓库里留一个 `.gitkeep` 占位

`go:embed` 的模式必须匹配到至少一个文件，否则**整个模块编译不过**——包括
`go build ./...`、`go vet ./...` 与所有单测。不构建前端就无法编译任何 Go 代码，
这对只想跑后端单测的人是不可接受的。

解法是 `internal/master/webui/dist/.gitkeep`（配合 `all:` 前缀把点文件纳入匹配），
仓库里只留这一个占位文件；构建脚本同步产物时先清空目录（保留 `.gitkeep`）再拷入，
`.gitignore` 保证产物不入库。

### 「有没有前端」以 `index.html` 为判据

内嵌目录里有一堆文件不代表这是一份可用的前端。判据取 `index.html` 存在与否：
它是控制台的入口，缺了它控制台一定不可用，而 chunk/样式文件缺失只会在浏览器控制台
报错。这个判据同时用于两处——`webui.Assets()` 的返回值与"是否给出提示页"的分支。

### 保留 `http.Dir` 的空路径语义

gin 的静态路由对 `/<console_path>`（无斜杠）会把空路径传给文件系统。`http.Dir.Open("")`
会打开根目录（控制台首页靠它 301 到带斜杠的地址），而 `fs.FS` 不接受空路径
（`fs.ValidPath` 拒绝），直接换成 `http.FS` 会让首页 404。`assetsFS` 适配层把空路径
映射成根目录，把这条差异抹平。

适配层只做这一件事，不做别的加工：内嵌 FS 的路径校验（拒绝 `..`）由 `fs.FS` 自己负责，
适配层不绕过它。

### 缺资源时给 503 提示页，而不是 404

未匹配路由由 `noRoute` 伪装页接管（返回 200 + 一张无关的假页面）。若提示页挂在
同一路由上，操作员永远看不到它。提示页因此单独注册在控制台路径下并回 **503**，
启动日志同时打印告警——两处信号指向同一个原因（构建漏了前端）。

### 不保留磁盘覆盖开关

保留 `static_dir` 作为"优先读磁盘、读不到再回内嵌"能照顾本地开发，但它同时保留了
这次要消灭的那个失败模式：磁盘上的旧产物被优先命中，二进制与前端再次错位，而且
这次连"升级要一起换"这条人工约定都保不住（配置里还留着 `static_dir` 的旧值）。

因此**彻底移除**：没有磁盘覆盖，没有开发态热替换。前端改动后重新走
`frontend` → `backend master` 即可，与 `go build` 的常规心智一致。

## Non-Goals

- 不做前端的热更新/按需下发：控制台前端随二进制发布。
- 不改前端框架、构建配置（Vite）与前端代码本身。
- 不改控制台的路由、路径前缀、缓存策略与任何 API。
- 不动后门协议、路由下标、任务类型与 Beacons 模板树。
- 不给 master 加"从外部下载前端"的机制。
- 不为 SDK 模块分发控制台资源（`sdk/` 不含控制台前端）。

## 兼容性

- 存量 `Config/master.json` 里的 `static_dir` 键按未知字段忽略，`Load` 正常，启动正常。
- 控制台对外行为逐条对齐：首页 200、`/app` 301 到 `/app/`、`/app/index.html` 301、
  `/app/assets/*` 200 + immutable、`/app/nope` 走伪装页——由
  `TestConsoleAssetsSameAsDisk` 对着 `http.Dir` 逐条比对。
- 升级只换二进制；旧目录 `build/dist/frontend/` 留在机器上不再被读取（无害残留）。
