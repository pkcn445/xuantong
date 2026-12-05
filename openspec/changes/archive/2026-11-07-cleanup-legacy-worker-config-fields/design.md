# Design

## Context

见 `proposal.md` - Why。当前事实：

- `pkg/workersdk.LoadConfig` 每次加载都会在 `applyDefaults` 之后 `SaveConfig` 回写，所以配置结构体不再包含某字段时，旧 JSON 里的同名键在首次启动后自然消失。
- `encoding/json` 默认忽略未知键，删除结构体字段不会让旧配置加载失败。
- `master_rpc` / `standalone` 自注册流程移除后已无任何读取点：`grep` 确认除字段声明、默认值填充、启动参数覆盖与文档外，没有业务代码使用。
- 四个 worker 里只有 http_bind_worker 有 `standalone`，http_bind_worker 与 fileworker 有 `master_rpc`；pty_worker / nc_worker 从未有过这两个字段。

## Goals / Non-Goals

**Goals:**

- 部署配置里不再出现已无行为的 `master_rpc` / `standalone`，结构体、默认值、启动参数、文档四处一致。
- 存量配置零手工迁移：旧文件可直接加载，首次启动自动回写干净版本。
- 删除动作局限在配置层，不动 master、proto、后门模板与路由契约。

**Non-Goals:**

- 不清理 `baidu_yun` 云函数链路（另开提案）。
- 不清理 `rpc_addr`、`api_addr`、`route` 等弱化字段（另开提案）。
- 不删除 `c2worker.json` / `c2worker.db` 的首启更名迁移逻辑（升级兼容垫片，刻意保留）。
- 不改变任何 gRPC、HTTP、数据面或后门行为。

## Decisions

### D1：直接删除字段，不做隐藏兼容字段

选择：从 `localcfg.Config` 删除 `MasterRPC`、`Standalone`，同时删除 `applyDefaults` 里的默认值填充。

理由：两者已不参与任何行为，继续保留只会让配置 schema 与当前架构不符。旧 JSON 的未知键由 `encoding/json` 忽略，且 `LoadConfig` 每次启动都会回写，字段会自动消失，不需要一次性迁移代码。

备选：保留字段但加 `json:"-"` 或标注 `omitempty` —— 拒绝。字段仍在代码里制造“可能需要配置”的错觉，且 `omitempty` 只隐藏零值，不解决语义问题。

### D2：直接删除启动参数，不保留隐藏 no-op 参数

选择：删除 http_bind_worker 的 `--master`、`--standalone` 与 fileworker 的 `--master`，同时删除对应的覆盖块。

理由：参数自 2026-10-29 起已标记废弃，继续解析等于默默接受一个无效旋钮。Go `flag` 对未定义参数会以非零码退出，这是明确的“脚本需要更新”信号，优于静默忽略。发布包内的 `start.sh` / `Monitor.sh` 与 `build/` 脚本经检索均未使用这些参数，仓库内无破坏面。

备选：保留参数并打印废弃警告 —— 拒绝。与本次“把旧架构参数从部署面清掉”的目标相反，警告会长期存在。

### D3：不为旧键单独加迁移告警

选择：不扫描原始 JSON、不为残留键打印警告。

理由：残留键无行为影响，且下一次 `SaveConfig` 就会删除；为一次性场景增加解析分支不划算。

### D4：文档与代码同批更新

选择：同一变更内更新 `CLAUDE.md` 的配置清单/启动参数说明与 `docs/rpc-spec.md` §2 的“保留解析但已废弃”表述。

理由：这三处是操作员实际照着部署的入口；只改代码会让文档继续声称参数“保留兼容”。

## Risks / Trade-offs

- **旧启动脚本传 `--master` / `--standalone` 会启动失败** → 属预期破坏性变更，proposal 已标 **BREAKING**，文档同步写明；仓库内脚本已确认未使用。
- **外部自动化解析 worker JSON 时预期旧键存在** → 影响极低；旧键本来只是静态默认值，回写后的 schema 更贴近当前架构。
- **回滚到旧二进制** → 旧二进制会重新写入默认的 `master_rpc` / `standalone`，不影响台账、密钥或数据库，可安全回滚。
- **误删仍被引用的字段** → 实施前以 `grep -rn "MasterRPC\\|Standalone"` 复核；编译与单测是最终闸门。

## Migration Plan

1. 部署新二进制并启动 worker；旧 JSON 加载时忽略残留键，启动过程自动回写为不含旧键的新配置。
2. 从启动脚本中删除 `--master` / `--standalone`；未使用这两个参数的部署无需任何操作。
3. 回滚策略：换回旧二进制即可，旧字段会以默认值重新出现，不涉及数据迁移。

## Open Questions

（无。）
