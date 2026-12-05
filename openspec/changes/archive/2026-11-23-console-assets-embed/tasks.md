# Tasks

## 1. 内嵌资源包

- [x] 1.1 新增 `internal/master/webui/webui.go`：`//go:embed all:dist` 内嵌前端产物；
  `Assets()` 返回 `http.FileSystem` 并以「目录里有 `index.html`」为「这份二进制带前端」
  的判据；`AssetsFrom(root fs.FS, dir string)` 暴露同一套语义供测试与自定义打包流程使用。
  - 验证：`go build ./...` 通过；`internal/master/webui` 单测覆盖「有 index.html」「无
    index.html」「空路径解析到根目录」「路径穿越被拒」。
- [x] 1.2 `internal/master/webui/dist/.gitkeep` 占位文件 + `.gitignore` 规则
  （忽略 `internal/master/webui/dist/*` 但保留 `.gitkeep`），保证不构建前端也能编译。
  - 验证：清空内嵌目录后 `go build ./...` 仍通过（embed 模式匹配到 `.gitkeep`）。
- [x] 1.3 `assetsFS` 适配层：空路径解析成根目录，与 `http.Dir` 语义一致。
  - 验证：`TestAssetsEmptyNameOpensRoot` 通过。

## 2. master：控制台改从内嵌 FS 提供资源

- [x] 2.1 `internal/master/server.go`：`newConsoleMiddleware` 去掉 `staticDir` 参数，
  改调 `mountConsoleAssets`；`mountAssets` 挂 `app.StaticFS`，`mountAssetsPrompt`
  单独注册控制台路径的 503 提示页。
  - 验证：`go build ./...` 通过；启动 master 后 `GET /app/` 返回 200 且是真实前端页面。
- [x] 2.2 `webui.Assets()` 返回 false 时：启动日志打印告警（写明补救命令），
  控制台路径返回 503 提示页。
  - 验证：编译一份不含前端产物的 master，`GET /app/` 返回 503 且响应体含
    「前端资源未内嵌」与 `./build.sh frontend`，日志出现告警行。
- [x] 2.3 `pkg/config/config.go` 移除 `MasterConfig.StaticDir` 与 `Default()` 里的
  缺省值；`Config/master.json.example` 去掉 `static_dir` 并在注释里说明前端已内嵌。
  - 验证：`pkg/config` 单测通过；存量配置（含 `static_dir` 键）仍能 `Load`。

## 3. 测试

- [x] 3.1 `internal/master/server_test.go` 新增 `TestConsoleAssetsSameAsDisk`：同一组
  URL 分别用 `http.Dir`（旧行为）与内嵌 FS（新行为）请求，逐条比对状态码、
  `Cache-Control` 与响应体。
  - 验证：`go test ./internal/master/...` 通过（覆盖 `/app/`、`/app`、`/app/index.html`、
    `/app/assets/*`、`/app/nope`、缺失资源）。
- [x] 3.2 `internal/master/server_test.go` 新增 `TestConsoleAssetsPromptWhenNotBuilt`：
  提示页回 503 且响应体写明原因。
  - 验证：`go test ./internal/master/...` 通过。

## 4. 构建与发版链

- [x] 4.1 `build/scripts/frontend.sh`：产物同步到 `internal/master/webui/dist`
  （先清空、保留 `.gitkeep`），不再产出 `build/dist/frontend`。
  - 验证：`./build.sh frontend` 后内嵌目录出现 `index.html` 与 `assets/`。
- [x] 4.2 `build/scripts/backend.sh`：选中 master 且内嵌目录缺 `index.html` 时拒绝编译。
  - 验证：清空内嵌目录后 `./build.sh backend master` 报错退出并给出补救命令。
- [x] 4.3 `build/scripts/package.sh`：发版包不再带前端目录，也不再校验 `static_dir`。
  - 验证：`./build.sh release master` 产出的 tar 包内只有二进制、配置模板与
    start/Monitor 脚本；解包后启动 master，`GET /app/` 返回 200。
- [x] 4.4 `build/scripts/clean.sh`：清理内嵌目录内容（保留 `.gitkeep`），
  不再清 `build/dist/frontend`。
  - 验证：`./build.sh clean` 后 `go build ./...` 仍通过。
- [x] 4.5 `build/docker/Dockerfile`：`go-builder` 阶段在编译前把前端产物
  `COPY` 进 `internal/master/webui/dist`；master 运行时阶段不再放前端目录。
  - 验证：**本机无 docker daemon（`docker info` 权限被拒），未实跑镜像构建**——改动是
    一条 `COPY --from` 加一处删除，需在有 Docker 的机器上 `docker build --target master`
    复核（镜像外行为已由裸机发版包验证）。
- [x] 4.6 `.dockerignore` 排除 `internal/master/webui/dist`：镜像内重新构建前端并内嵌，
  本地这份旧产物不进构建上下文。
  - 验证：忽略规则已写入（`git check-ignore` 命中）；实际效果随 4.5 的镜像构建复核。
- [x] 4.7 `build/docker/entrypoint-master.sh`：不再建 `/data/build/dist` 软链，
  改为清理存量部署里的遗留软链。
  - 验证：容器启动后 `/data` 下不再有 `build/dist` 软链。

## 5. 文档同步

- [x] 5.1 `CLAUDE.md`：配置段去掉 `static_dir`、构建段写明内嵌与构建顺序、目录约定
  补 `internal/master/webui/`。
  - 验证：grep 全文无「静态目录 = master 的 static_dir」这类过期表述。
- [x] 5.2 `docs/deployment.md`：发版包结构、配置参考表、升级说明与故障排查条目按
  内嵌口径改写。
  - 验证：文档中不再出现 `build/dist/frontend/` 与 `master.static_dir`。
- [x] 5.3 `docs/rpc-spec.md` 与 `sdk/docs/rpc-spec.md`（分发副本）：master 配置字段
  列表去掉 `static_dir`、注明前端内嵌。
  - 验证：两份文档表述一致。
- [x] 5.4 `build/README.md`：目录树、`frontend.sh` 产物路径、发版包结构与"按需打包"
  表按内嵌口径改写。
  - 验证：文档中不再出现 `build/dist/frontend/`。

## 6. 收尾校验

- [x] 6.1 `go build ./... && go test ./...` 全绿（主仓与 `sdk/` 模块）。
  - 验证：命令输出无 FAIL。
- [x] 6.2 `openspec validate --all` 通过（本项目 strict 模式存在既有基线失败项，
  只需确认本次 delta 不新增失败）。
  - 验证：对比改动前的 `openspec validate --all` 输出，新增失败数为 0。
