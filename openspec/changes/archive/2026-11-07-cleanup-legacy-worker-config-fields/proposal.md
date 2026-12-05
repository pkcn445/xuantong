# Proposal

## Why

2026-10-29 的「master 发起节点管理」变更删除了 worker 启动注册，`master_rpc` 与 `standalone` 从此不再影响任何行为；但两者仍出现在每份自动生成的 worker 配置里，`--master` / `--standalone` 也仍被接受。操作员会误以为 worker 仍需要指向 master，或可以切回独立注册模式，增加部署误配与排障成本。该变更的 design 明确把字段清理留给后续提案（`openspec/changes/archive/2026-10-29-master-initiated-node-management/design.md` 的 Decisions 第 9 条与 Non-Goals），本提案执行这次清理。

## What Changes

- **http_bind_worker**：从 `Config` 删除 `master_rpc`、`standalone` 字段；`applyDefaults` 不再写入 `master_rpc` 默认值；删除 `--master`、`--standalone` 启动参数及对应的覆盖逻辑。
- **fileworker**：从 `Config` 删除 `master_rpc` 字段；`applyDefaults` 不再写入默认值；删除 `--master` 启动参数及覆盖逻辑。
- **BREAKING**：仍传 `--master` / `--standalone` 的启动脚本会在 flag 解析阶段报 `flag provided but not defined` 并退出；改为直接启动即可。现有 JSON 里的这两个键会被 `encoding/json` 静默忽略，`LoadConfig` 每次启动都会回写配置，因此首次启动后字段自动消失，无需手工迁移。
- 文档同步：`CLAUDE.md` 的配置清单与启动参数说明、`docs/rpc-spec.md` §2 中「保留解析但已废弃」的表述一并删除。
- 不变：`Config/master.json`、`pty_worker.json`、`nc_worker.json`、proto、路由下标、任务类型、后门模板与 `key.txt` 均不受影响。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

（无。被删除的字段与参数自注册流程移除后就是 no-op，删除它们不改变任何可观察行为；本变更按 `skip_specs: true` 处理。）

## Impact

**受影响代码**

- `internal/httpworker/localcfg/localcfg.go`：`Config` 字段与 `applyDefaults`
- `internal/fileworker/localcfg/localcfg.go`：`Config` 字段与 `applyDefaults`
- `cmd/http_bind_worker/main.go`：两个废弃 flag 及其覆盖块
- `cmd/fileworker/main.go`：一个废弃 flag 及其覆盖块
- `CLAUDE.md`、`docs/rpc-spec.md`

**不受影响**

- master（`Config/master.json`、`pkg/config`、`cmd/master`）
- `pkg/proto/*.proto` 与 `docs/rpc-spec.md` 中的 RPC 契约
- 后门模板、`pkg/routes/layout.go`、任务类型、数据库结构
- 存量 `c2worker.json` / `c2worker.db` 的升级迁移逻辑（刻意保留，不在本次范围）

**兼容性**

- 旧 JSON 配置可直接加载，残留键在首次回写时自动移除。
- 旧启动脚本中的 `--master` / `--standalone` 会失败，需要删除这两个参数。
