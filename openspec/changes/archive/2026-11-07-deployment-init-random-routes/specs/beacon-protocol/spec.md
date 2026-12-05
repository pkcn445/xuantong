# Spec Delta

## MODIFIED Requirements

### Requirement: 每条路由的形状为前缀加随机标识

每条路由 MUST 是 `/<路由前缀>/<随机标识>` 形状（前缀与标识之间用一个斜杠，标识为随机 UUID）。路由前缀 MUST 在首次生成配置时由不可预测的随机字符串构成，MUST NOT 使用 `http`、`pty`、`nc`、`c2` 等固定业务语义词；配置中已有前缀 MUST 原样复用。路由 MUST 与业务语义无关，仅用于隐藏后门接口；同一 worker 的路由在重启后 MUST 复用同一批，以保证已植入的后门仍然能回连。

#### Scenario: 生成的路由形状

- **WHEN** worker 首次生成配置且路由字段为空
- **THEN** 每条路由 MUST 形如 `/<路由前缀>/<随机标识>`
- **AND** 路由前缀 MUST NOT 等于 `http`、`pty`、`nc` 或 `c2`
- **AND** 同一个 worker 生成的所有路由 MUST 共用同一个前缀
- **AND** 随机标识 MUST 逐条不同

#### Scenario: 重启后复用既有路由

- **WHEN** worker 重启且配置文件已存在
- **THEN** worker MUST 复用文件里已有的路由与前缀
- **AND** 已植入该批路由的后门 MUST 仍能回连

#### Scenario: 存量固定前缀配置不被迁移

- **WHEN** 已有配置中的 `route` 为 `c2`（或 `http` / `pty` / `nc`）且 `routes` 非空
- **THEN** worker MUST 原样保留该前缀与整批路由
- **AND** MUST NOT 因为前缀是固定语义词而自动重生成
