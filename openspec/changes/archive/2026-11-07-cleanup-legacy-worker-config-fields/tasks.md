# Tasks

## 1. http_bind_worker 配置清理

- [x] 1.1 `internal/httpworker/localcfg/localcfg.go`：删除 `Config.MasterRPC`、`Config.Standalone` 字段，以及 `applyDefaults` 中的 `MasterRPC` 默认值填充。验证：`go build ./...` 通过，`grep -rn "MasterRPC\|Standalone" internal/httpworker/localcfg` 无输出。
- [x] 1.2 `cmd/http_bind_worker/main.go`：删除 `--master`、`--standalone` 两个 flag 及对应覆盖块。验证：`go build ./cmd/http_bind_worker` 通过；`go run ./cmd/http_bind_worker -h` 不再列出这两个参数，传 `--master=127.0.0.1:7900` 以非零码退出。
- [x] 1.3 新增 `internal/httpworker/localcfg/localcfg_test.go`：写入含 `master_rpc` 与 `standalone` 的旧配置，断言 `LoadOrCreate` 成功、回写文件不再含这两个键、`routes` 与 `key.txt` 正常生成。验证：`go test ./internal/httpworker/localcfg/` 通过。
- [x] 1.4 `CLAUDE.md`：更新 `http_bind_worker.json` 字段清单，去掉 `master_rpc(废弃)` 与 `standalone(废弃)`。验证：该配置清单行不再命中 `master_rpc` / `standalone`。

## 2. fileworker 配置清理

- [x] 2.1 `internal/fileworker/localcfg/localcfg.go`：删除 `Config.MasterRPC` 字段与 `applyDefaults` 中的默认值填充。验证：`go build ./...` 通过，`grep -rn "MasterRPC" internal/fileworker/localcfg` 无输出。
- [x] 2.2 `cmd/fileworker/main.go`：删除 `--master` flag 及覆盖块。验证：`go build ./cmd/fileworker` 通过；`go run ./cmd/fileworker -h` 不再列出该参数。
- [x] 2.3 新增 `internal/fileworker/localcfg/localcfg_test.go`：写入含 `master_rpc` 的旧配置，断言 `LoadOrCreate` 成功且回写文件不再含该键。验证：`go test ./internal/fileworker/localcfg/` 通过。
- [x] 2.4 `CLAUDE.md`：更新 `fileworker.json` 字段清单与「启动参数」说明，写明 `--master` / `--standalone` 已删除、旧脚本需去掉参数。验证：`grep -n "master_rpc" CLAUDE.md` 无输出；`standalone` 仅出现在「已删除」说明行。

## 3. 协议文档同步

- [x] 3.1 `docs/rpc-spec.md` §2：把「旧版 `standalone` 配置项与参数保留解析但已废弃」改为已删除，说明旧启动脚本需移除 `--master` / `--standalone`。验证：`grep -n "保留解析但已废弃" docs/rpc-spec.md` 无输出。

## 4. 集成验证

- [x] 4.1 `go build ./...` 与 `go test ./internal/httpworker/... ./internal/fileworker/... ./pkg/workersdk/...` 全部通过。
- [x] 4.2 用临时目录和含旧键的配置启动 `cmd/http_bind_worker --regen-key`，确认退出后配置文件不再含 `master_rpc` / `standalone` 且 `key.txt` 已生成。
- [x] 4.3 `grep -rn -- "--master\|--standalone" build/ deploy/` 无输出（发布脚本不依赖已删除参数）。
- [x] 4.4 `openspec validate --all` 通过。

## Workflow follow-up

- 评审通过后执行 `/opsx:apply cleanup-legacy-worker-config-fields`。
- 完成后按项目要求 `/opsx:archive cleanup-legacy-worker-config-fields`。
