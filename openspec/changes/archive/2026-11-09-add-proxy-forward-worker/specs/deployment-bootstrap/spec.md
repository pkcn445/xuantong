# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: 五个进程均提供离线配置引导入口`
- TO: `### Requirement: 六个进程均提供离线配置引导入口`

## MODIFIED Requirements

### Requirement: 六个进程均提供离线配置引导入口

master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker 六个进程 MUST 支持 `--init`：按命令行覆盖项生成或补齐本地 JSON 配置与（worker 的）`key.txt` 后立即退出，退出码 MUST 为 0。引导 MUST NOT 建立任何网络监听、MUST NOT 连接 Redis、MUST NOT 打开或创建业务数据库、MUST NOT 生成证书。配置已存在时，`--init` MUST 复用并补齐其中缺失的字段，MUST NOT 重置已有路由、接入密钥或公开地址。

#### Scenario: worker 在空目录执行引导

- **WHEN** 操作员在空目录执行 `xuantong-fileworker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 进程生成对应的 JSON 配置与 `key.txt` 后以 0 退出
- **AND** 进程 MUST NOT 绑定 gRPC、数据面或转发端口
- **AND** 进程 MUST NOT 创建业务数据库

#### Scenario: master 在无 Redis 环境执行引导

- **WHEN** 操作员在空目录执行 `xuantong-master --init`，且本机没有可用的 Redis
- **THEN** 进程生成 `Config/master.json` 后以 0 退出
- **AND** 进程 MUST NOT 因 Redis 不可达而失败

#### Scenario: 对已有配置执行引导

- **WHEN** 操作员对已存在的 worker 配置执行 `--init`
- **THEN** 配置中的 `route`、`routes` / `route_path`、端口区间、`keys.access_key` 与接入密钥文件 MUST 保持原值
- **AND** 只有缺失字段被按默认值补齐

### Requirement: 引导支持部署级共享密钥的命令行覆盖

引导时，master MUST 接受 `--session-key`、`--secure-key`、`--rpc-token` 覆盖；五类 worker MUST 接受 `--rpc-token` 覆盖；http_bind_worker、pty_worker、fileworker、proxy_worker MUST 接受 `--beacon-key` 覆盖（写入 `keys.key`）。覆盖值 MUST 写回配置文件；长度不合法的 `session_key`、`secure_key`、`beacon_key`（非 16 位）与空的 `rpc_token` MUST 被拒绝，且 MUST NOT 留下半成品配置文件。

#### Scenario: 五个进程用同一 rpc_token 引导

- **WHEN** 操作员以同一个 `--rpc-token <值>` 分别引导 master 与四类既有 worker
- **THEN** 五份配置中的 `rpc_token` MUST 完全一致
- **AND** 后续正常启动无需再手工对齐该字段

#### Scenario: 三个数据面进程用同一 beacon_key 引导

- **WHEN** 操作员以同一个 `--beacon-key <16 位值>` 分别引导 http_bind_worker、pty_worker、fileworker
- **THEN** 三份配置的 `keys.key` MUST 完全一致
- **AND** nc_worker 不要求该字段参与后门通讯

#### Scenario: 六个进程用同一 rpc_token 引导

- **WHEN** 操作员以同一个 `--rpc-token <值>` 分别引导 master 与五类 worker
- **THEN** 六份配置中的 `rpc_token` MUST 完全一致
- **AND** 后续正常启动无需再手工对齐该字段

#### Scenario: 四个数据面进程用同一 beacon_key 引导

- **WHEN** 操作员以同一个 `--beacon-key <16 位值>` 分别引导 http_bind_worker、pty_worker、fileworker、proxy_worker
- **THEN** 四份配置的 `keys.key` MUST 完全一致
- **AND** nc_worker 不要求该字段参与后门通讯，proxy_worker 的 `keys.key` 必须与后门编译期 `config.KEY` 一致

#### Scenario: 非法密钥长度

- **WHEN** 操作员以 15 位 `--beacon-key` 引导 http_bind_worker 或 proxy_worker
- **THEN** 进程以非 0 退出并说明密钥必须为 16 位
- **AND** 目标配置文件 MUST NOT 被创建或改写

### Requirement: 引导输出部署所需信息且不泄露到持久化存储

`--init` 成功后 MUST 打印实际使用的配置文件绝对路径；worker MUST 打印 16 位接入密钥、接入密钥文件路径、节点名、gRPC 地址与路由前缀；master MUST 打印控制台监听、gRPC 监听、数据库路径与本次生成的 `rpc_token`。引导 MUST NOT 把上述密钥写入任何数据库、日志文件或审计日志；密钥只出现在终端输出与权限为 `0600` 的配置/密钥文件中。

#### Scenario: worker 引导后可直接录入节点

- **WHEN** 操作员执行 `xuantong-pty-worker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 终端输出包含 16 位接入密钥、`key.txt` 路径、gRPC 监听地址与随机路由前缀
- **AND** 输出中提示 proxy 节点的转发绑定地址与端口区间
- **AND** 输出的接入密钥与 `key.txt` 内容一致

#### Scenario: 引导不产生审计数据

- **WHEN** 操作员执行任一进程的 `--init`
- **THEN** 进程 MUST NOT 打开业务数据库
- **AND** MUST NOT 产生执行日志或审计日志记录
