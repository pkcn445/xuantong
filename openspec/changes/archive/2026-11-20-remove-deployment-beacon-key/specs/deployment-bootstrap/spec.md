# Spec Delta

## MODIFIED Requirements

### Requirement: 引导支持部署级共享密钥的命令行覆盖

引导时，master MUST 接受 `--session-key`、`--secure-key`、`--rpc-token` 覆盖；五类 worker MUST 接受 `--rpc-token` 覆盖。覆盖值 MUST 写回配置文件；长度不合法的 `session_key`、`secure_key`（非 16 位）与空的 `rpc_token` MUST 被拒绝，且 MUST NOT 留下半成品配置文件。引导 MUST NOT 提供覆盖后门通讯密钥的命令行选项——各节点不再持有需要跨进程对齐的通讯密钥。

#### Scenario: 五个进程用同一 rpc_token 引导

- **WHEN** 操作员以同一个 `--rpc-token <值>` 分别引导 master 与四类既有 worker
- **THEN** 五份配置中的 `rpc_token` MUST 完全一致
- **AND** 后续正常启动无需再手工对齐该字段

#### Scenario: 三个数据面进程用同一 beacon_key 引导

- **WHEN** 操作员以同一个 `--beacon-key <16 位值>` 分别引导 http_bind_worker、pty_worker、fileworker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 六个进程用同一 rpc_token 引导

- **WHEN** 操作员以同一个 `--rpc-token <值>` 分别引导 master 与五类 worker
- **THEN** 六份配置中的 `rpc_token` MUST 完全一致
- **AND** 后续正常启动无需再手工对齐该字段

#### Scenario: 四个数据面进程用同一 beacon_key 引导

- **WHEN** 操作员以同一个 `--beacon-key <16 位值>` 分别引导 http_bind_worker、pty_worker、fileworker、proxy_worker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 非法密钥长度

- **WHEN** 操作员以 15 位 `--session-key` 引导 master 或以 15 位 `--secure-key` 引导 master
- **THEN** 进程以非 0 退出并说明密钥必须为 16 位
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 无需引导通讯密钥

- **WHEN** 操作员引导 http_bind_worker、pty_worker 或 proxy_worker
- **THEN** 生成配置中 MUST NOT 出现需要跨节点对齐的通讯密钥字段
- **AND** 操作员 MUST NOT 需要用同一个参数引导多个节点以对齐该密钥
