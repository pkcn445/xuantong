# Spec Delta

## Purpose

定义玄同六个进程在部署前的离线配置引导能力：操作员只通过命令行即可生成或补齐本地 JSON 配置与接入密钥、覆盖本机私有的加密密钥，并在不启动监听、不打开业务库、不生成证书的前提下拿到部署所需信息。本能力只覆盖引导这条离线链路；节点纳管与台账属 `worker-registry`，进程间令牌与传输约定属 `rpc-contract`。

## RENAMED Requirements

- FROM: `### Requirement: 引导支持部署级共享密钥的命令行覆盖`
- TO: `### Requirement: 引导支持本机密钥的命令行覆盖`

## MODIFIED Requirements

### Requirement: 六个进程均提供离线配置引导入口

master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker 六个进程 MUST 支持 `--init`：按命令行覆盖项生成或补齐本地 JSON 配置与（worker 的）`key.txt` 后立即退出，退出码 MUST 为 0。引导 MUST NOT 建立任何网络监听、MUST NOT 连接 Redis、MUST NOT 打开或创建业务数据库、MUST NOT 生成证书。配置已存在时，`--init` MUST 复用并补齐其中缺失的字段，MUST NOT 重置已有路由、接入密钥或公开地址。生成或补齐的配置 MUST NOT 包含任何需要跨进程对齐的部署级共享秘密。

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

#### Scenario: 引导配置不含部署级共享秘密

- **WHEN** 操作员引导 master 或任一 worker
- **THEN** 生成的配置 MUST NOT 含任何需要其它进程对齐才能工作的共享令牌字段
- **AND** 操作员 MUST NOT 需要用同一个参数引导多个节点

### Requirement: 引导支持本机密钥的命令行覆盖

引导时，master MUST 接受 `--session-key`、`--secure-key` 覆盖；长度不合法的 `session_key`、`secure_key`（非 16 位）MUST 被拒绝，且 MUST NOT 留下半成品配置文件。引导 MUST NOT 提供部署级共享令牌的命令行选项——各节点不再持有需要跨进程对齐的通讯密钥；此类选项 MUST 被移除，被传入时进程 MUST 以非 0 退出并说明该选项已移除。

#### Scenario: 五个进程用同一 rpc_token 引导

- **WHEN** 操作员以同一个 `--rpc-token <值>` 分别引导 master 与四类既有 worker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 六个进程用同一 rpc_token 引导

- **WHEN** 操作员以同一个 `--rpc-token <值>` 分别引导 master 与五类 worker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 三个数据面进程用同一 beacon_key 引导

- **WHEN** 操作员以同一个 `--beacon-key <16 位值>` 分别引导 http_bind_worker、pty_worker、fileworker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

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

### Requirement: master 引导默认不覆盖已有配置

master `--init` 在目标配置文件已存在时 MUST NOT 覆盖，MUST 打印现有配置路径并正常退出；只有显式携带 `--force` 时才允许重写。`--force` MUST 先把现有配置备份为同目录下的 `master.json.bak`（覆盖旧备份）再写入新配置，并 MUST 在输出中警告 `secure_key` 变化会使既有登录态与 worker 台账中的接入密钥密文失效。

#### Scenario: 已有 master 配置时重复引导

- **WHEN** `Config/master.json` 已存在且操作员执行 `xuantong-master --init`
- **THEN** 配置文件内容 MUST 保持不变
- **AND** 进程以 0 退出并提示使用 `--force` 才会重写

#### Scenario: 显式强制重写 master 配置

- **WHEN** 操作员执行 `xuantong-master --init --force`
- **THEN** 原文件 MUST 被备份为 `Config/master.json.bak`
- **AND** 新配置文件写入随机生成的 `session_key` 与 `secure_key`，且 MUST NOT 写入任何部署级共享令牌
- **AND** 输出 MUST 警告既有登录态与台账密钥密文将失效

### Requirement: 引导输出部署所需信息且不泄露到持久化存储

`--init` 成功后 MUST 打印实际使用的配置文件绝对路径；worker MUST 打印 16 位接入密钥、接入密钥文件路径、节点名、gRPC 地址与路由前缀；master MUST 打印控制台监听、数据库路径与控制台静态资源目录。引导 MUST NOT 把上述密钥写入任何数据库、日志文件或审计日志；密钥只出现在终端输出与权限为 `0600` 的配置/密钥文件中。

#### Scenario: worker 引导后可直接录入节点

- **WHEN** 操作员执行 `xuantong-pty-worker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 终端输出包含 16 位接入密钥、`key.txt` 路径、gRPC 监听地址与随机路由前缀
- **AND** 输出中提示 proxy 节点的转发绑定地址与端口区间
- **AND** 输出的接入密钥与 `key.txt` 内容一致

#### Scenario: 引导不产生审计数据

- **WHEN** 操作员执行任一进程的 `--init`
- **THEN** 审计日志中 MUST NOT 出现任何引导记录
