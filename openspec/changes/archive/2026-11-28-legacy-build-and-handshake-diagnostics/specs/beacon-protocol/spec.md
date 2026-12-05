# Spec Delta

## ADDED Requirements

### Requirement: 握手拒绝必须留下可读诊断

控制面 MUST 在握手被拒时记录一条诊断并写一条节点系统日志：记录至少包含时间、原因码、
来源 IP 与主机标识前缀；时间戳越界时 MUST 额外记录偏差秒数。系统日志 MUST 包含可读
说明（例如「目标机比监听器慢 N 秒，请先校正目标机时间」）。

原因码 MUST 保持稳定英文 token（`stale handshake` / `replayed handshake` /
`bad payload proof` / `payload proof required` / `payload binding conflict` 等）。
诊断记录 MUST NOT 包含握手材料、会话密钥、载荷证明或任何密文。

记录 MUST 发生在拒绝路径上、回写错误响应之前；拒绝判定本身的顺序与语义
（时间戳窗口、nonce 防重放、载荷证明、绑定策略）MUST NOT 改变。

#### Scenario: 目标机时钟偏移

- **WHEN** 目标机时间比监听器慢 601 秒（窗口 ±300 秒）并发起握手
- **THEN** 握手 MUST 被拒绝
- **AND** 节点系统日志 MUST 出现 `stale handshake` 与偏差秒数
- **AND** 日志 MUST 带来源 IP 与主机标识前缀

#### Scenario: 时钟恢复后不再新增

- **WHEN** 目标机时间被校正并重新握手成功
- **THEN** 该主机 MUST 正常上线
- **AND** 后续握手 MUST NOT 因历史记录被拒

### Requirement: 探活详情上报最近被拒握手

控制面 MUST 在内存中保留最近 20 条拒绝记录（固定容量、环形覆盖，不得随请求数增长），
并在 `GetStatus` 的 `detail_json` 中以 `handshake_rejects` 上报其中最近 10 条（新的在前）。
无拒绝记录时 MUST NOT 出现该字段。

字段 MUST 为 `time` / `reason` / `ip` / `beacon`（前 12 位）/ `skew_seconds`
（仅时间戳越界）/ `detail`（可读说明）。该字段是既有 `detail_json` 的 additive 扩展，
MUST NOT 改变 `meta_json`、`capability_json` 或任何 RPC 方法集。

#### Scenario: 探活看到拒绝原因

- **WHEN** 目标机因时钟偏移被拒后，操作员对节点探活
- **THEN** `detail_json.handshake_rejects` MUST 出现 `reason="stale handshake"`
- **AND** 记录 MUST 带 `skew_seconds≈601`、来源 IP 与主机标识前缀
- **AND** `system` 字段 MUST 与既有格式一致

#### Scenario: 无拒绝时的探活详情

- **WHEN** 节点启动后没有任何握手被拒
- **THEN** `detail_json` MUST NOT 包含 `handshake_rejects` 字段

#### Scenario: 记录容量有界

- **WHEN** 连续发生 25 次拒绝
- **THEN** 内存中 MUST 只保留最近 20 条
- **AND** 上报给 master 的 MUST 是其中最近的 10 条且新的在前
