# Tasks

## 1. 路由工具与随机前缀

- [x] 1.1 在 `pkg/routes/routes.go` 新增 `RandomPrefix()`（8 位、复用 `util.RandomKey`）与 `PrefixOf(path)`（从 `/<前缀>/<标识>` 提取前缀，非法输入返回空串）；验证：`go test ./pkg/routes` 通过。
- [x] 1.2 新增 `pkg/routes/routes_test.go`：覆盖 `RandomPrefix` 非空、字符合法且不等于 `http`/`pty`/`nc`/`c2`，`PrefixOf` 对合法路由与非法路由的返回值；验证：`go test ./pkg/routes` 通过。
- [x] 1.3 修改 `internal/httpworker/localcfg/localcfg.go`：`Route` 为空时，若已有 `Routes` 用 `routes.PrefixOf(Routes[0])` 回填，否则用 `routes.RandomPrefix()`；验证：`go test ./internal/httpworker/localcfg` 通过，新增用例断言新配置前缀不同于固定词且二次加载不变。
- [x] 1.4 修改 `internal/ptyworker/localcfg/localcfg.go`：`Route` 为空时，若已有 `RoutePath` 用 `routes.PrefixOf` 回填，否则用 `routes.RandomPrefix()`；验证：`go test ./internal/ptyworker/localcfg` 通过，用例断言 `route_path` 为随机前缀且重启复用。
- [x] 1.5 修改 `internal/fileworker/localcfg/localcfg.go`：`Route` 为空时按 `Routes` 回填或生成随机前缀；验证：`go test ./internal/fileworker/localcfg` 通过，用例断言 7 条路由共用随机前缀。
- [x] 1.6 修改 `internal/ncworker/localcfg/localcfg.go`：`Route` 为空时按 `RoutePath` 回填或生成随机前缀；验证：`go test ./internal/ncworker/localcfg` 通过，更新原先断言 `/nc/` 的用例为“两段形状 + 非固定词”。
- [x] 1.7 四棵后门模板 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Linux,ShellCode/Windows}/config/conf.go` 的 `ROUTE` 默认字面量由 `"c2"` 改为 `""`；验证：`grep -rn 'var ROUTE = "c2"' internal/httpworker/builder/beacons` 无输出，且 `go test ./internal/httpworker/builder` 通过。
- [x] 1.8 确认协议面无变更：`pkg/proto/*.proto` 与 `pkg/routes/layout.go` 的 API[6]/RAPI[7] 下标、条数均不动；验证：`git diff -- pkg/proto pkg/routes/layout.go` 为空，`go test ./pkg/routes ./internal/httpworker/builder` 通过。

## 2. 四类 worker 的 --init

- [x] 2.1 `cmd/http_bind_worker/main.go` 新增 `--init`、`--rpc-token`、`--beacon-key`；覆盖值在 `Save` 前写入配置，`--init` 在保存成功后打印配置路径、16 位接入密钥、`key.txt` 路径、gRPC 地址与路由前缀并提前返回；验证：临时目录运行 `go run ./cmd/http_bind_worker --init --config /tmp/xt-init-http/http.json`，退出码 0、生成 JSON 与 `key.txt`、不生成 `http_bind_worker.db`。
- [x] 2.2 `cmd/pty_worker/main.go` 新增 `--init`、`--rpc-token`、`--beacon-key` 并同样早退；验证：临时目录运行 `go run ./cmd/pty_worker --init --config /tmp/xt-init-pty/pty.json`，退出码 0、生成 JSON 与 `key.txt`、不监听 `:27004`。
- [x] 2.3 `cmd/fileworker/main.go` 新增 `--init`、`--rpc-token`、`--beacon-key` 并同样早退；验证：临时目录运行 `go run ./cmd/fileworker --init --config /tmp/xt-init-file/file.json`，退出码 0、生成 JSON 与 `key.txt`、不创建 `fileworker.db` 与 `data/`。
- [x] 2.4 `cmd/nc_worker/main.go` 新增 `--init`、`--rpc-token` 并同样早退（`--beacon-key` 不参与 nc 数据面）；验证：临时目录运行 `go run ./cmd/nc_worker --init --config /tmp/xt-init-nc/nc.json`，退出码 0、生成 JSON 与 `key.txt`、不监听 `:4444`/`:27005`。
- [x] 2.5 为四个 worker 的 `--init` 增加“非法密钥长度不落盘”验证：以 15 位 `--beacon-key` 运行 http 节点、以空 `--rpc-token` 运行任一 worker；验证：命令非 0 退出且目标配置文件不存在或保持原内容。

## 3. master 的 --init

- [x] 3.1 在 `pkg/config/config.go` 增加缺省配置构造、`Validate()` 导出、`Save()`（0600、自动建父目录）与 `Bootstrap(path, force)`：文件不存在时写入随机 `session_key`/`secure_key`/`rpc_token`；文件存在且 `force=false` 时加载返回；`force=true` 时先复制为 `master.json.bak` 再写新配置；验证：`go test ./pkg/config` 通过。
- [x] 3.2 新增 `pkg/config/config_test.go`：覆盖首次生成（密钥长度、默认监听与 `static_dir` 契约）、已有文件不覆盖、`force` 生成 `.bak` 且密钥变化；验证：`go test ./pkg/config` 通过。
- [x] 3.3 `cmd/master/main.go` 新增 `--init`、`--force`、`--session-key`、`--secure-key`、`--rpc-token`；`--init` 时调用 `Bootstrap`、应用覆盖、`Validate` 后保存并打印配置绝对路径、监听地址、数据库路径与生成的 `rpc_token`，在证书准备与 `master.Run` 之前返回；验证：无 Redis 的临时目录运行 `go run ./cmd/master --init --config /tmp/xt-init-master/Config/master.json`，退出码 0、不生成 `master.db`/`Config/certs`。
- [x] 3.4 master 引导的覆盖保护验证：已有配置文件时 `--init` 内容不变；`--init --force` 生成 `master.json.bak` 并输出 `secure_key` 轮换警告；验证：对比两次执行前后的文件哈希与备份文件存在性。

## 4. 文档同步

- [x] 4.1 更新 `docs/rpc-spec.md`：把 `/http/<uuid>`、`/pty/<uuid>`、`/nc/<uuid>`、`/c2/<uuid>` 示例改为随机前缀示例，并说明“前缀首次生成随机、存量前缀原样复用”；验证：`grep -nE '/(c2|http|pty|nc)/<uuid>' docs/rpc-spec.md` 无输出。
- [x] 4.2 更新 `docs/deployment.md`：新增 `--init` 用法（含五个进程成组生成与共享密钥对齐示例）、配置表补充随机前缀说明、§8.4 参数表补充 `--init` / `--rpc-token` / `--beacon-key` / `--force` / `--session-key` / `--secure-key`；验证：按文档命令在临时目录执行一遍，产物与文档描述一致。
- [x] 4.3 更新 `README.md`：快速开始与本地开发部分加入 `--init` 入口与随机路由前缀说明；验证：文档中的命令可直接复制执行且不需要 Redis。
- [x] 4.4 更新 `CLAUDE.md`：配置章节补充 `--init` 与“路由前缀首次生成随机、存量不动”的约定；验证：`grep -n '\-\-init\|随机前缀' CLAUDE.md` 命中新增说明。

## 5. 集成验证

- [x] 5.1 在空目录用同一 `--rpc-token` 与 `--beacon-key` 依次引导五个进程，核对五份 JSON 的 `rpc_token` 一致、http/pty/file 的 `keys.key` 一致、四类 worker 的 `route` 前缀互不相同且非固定词；验证：`jq` 对比字段，四份 `key.txt` 权限为 `0600`。
- [x] 5.2 用已有配置启动四类 worker（不清理配置），核对启动日志中的路由与接入密钥与升级前一致、未触发重生成；验证：对比启动前后 JSON 的 `route`/`routes`/`route_path`。
- [x] 5.3 跑全量后端测试并校验 OpenSpec delta；验证：`go test ./...` 通过，`openspec validate --all` 通过。

## Workflow follow-up

- 提案评审通过后，按 `/opsx:apply deployment-init-random-routes` 实施。
- 实施完成、tasks 全部勾选后，按 `/opsx:archive deployment-init-random-routes` 归档。
