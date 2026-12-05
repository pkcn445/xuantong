# deployment-bootstrap Specification

## Purpose

定义玄同六个进程在部署前的离线配置引导能力：操作员只通过命令行即可生成或补齐本地 JSON 配置与接入密钥、覆盖本机私有的会话与台账密钥，并在不启动监听、不建立任何外部会话连接、不打开业务库、不生成证书的前提下拿到部署所需信息。

## Requirements

### Requirement: 六个进程均提供离线配置引导入口

master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker 六个进程 MUST 支持 `--init`：按命令行覆盖项生成或补齐本地 JSON 配置与（worker 的）`key.txt` 后立即退出，退出码 MUST 为 0。引导 MUST NOT 建立任何网络监听、MUST NOT 打开或创建业务数据库、MUST NOT 生成证书。配置已存在时，`--init` MUST 复用并补齐其中缺失的字段，MUST NOT 重置已有路由、接入密钥或公开地址。生成或补齐的配置 MUST NOT 包含任何需要跨进程对齐的部署级共享秘密。

引导的目标配置文件 MUST 是该进程的配置路径（缺省 `./config.json`，可用 `-c` 或 `--config` 指定）。目标配置不存在而能按该进程的旧配置名找到既有配置时，引导 MUST 认领该文件而不是生成一份内容为空的配置；旧文件 MUST 原地保留。

#### Scenario: worker 在空目录执行引导

- **WHEN** 操作员在空目录执行 `xuantong-fileworker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 进程生成对应的 `config.json` 与 `key.txt` 后以 0 退出
- **AND** 进程 MUST NOT 绑定 gRPC、数据面或转发端口
- **AND** 进程 MUST NOT 创建业务数据库

#### Scenario: master 在无 Redis 环境执行引导

- **WHEN** 操作员在空目录执行 `xuantong-master --init`
- **THEN** 进程生成 `config.json` 后以 0 退出
- **AND** 进程 MUST NOT 因任何外部依赖不可达而失败

#### Scenario: 对已有配置执行引导

- **WHEN** 操作员对已存在的 worker 配置执行 `--init`
- **THEN** 配置中的 `route`、`routes` / `route_path`、端口区间、`keys.access_key` 与接入密钥文件 MUST 保持原值
- **AND** 只有缺失字段被按默认值补齐

#### Scenario: 引导配置不含部署级共享秘密

- **WHEN** 操作员引导 master 或任一 worker
- **THEN** 生成的配置 MUST NOT 含任何需要其它进程对齐才能工作的共享令牌字段
- **AND** 操作员 MUST NOT 需要用同一个参数引导多个节点

#### Scenario: 引导时认领旧配置而不是重建

- **WHEN** 操作员在存有旧名配置文件的目录里对任一进程执行 `--init`
- **THEN** 该旧配置文件 MUST 被认领为该进程的 `config.json`
- **AND** 其中的路由、接入密钥与其它既有字段 MUST 保持原值
- **AND** 进程 MUST NOT 生成一份内容为空的配置
- **AND** 旧配置文件 MUST 原地保留

### Requirement: 引导支持本机密钥的命令行覆盖

引导时，master MUST 接受 `--session-key`、`--secure-key` 覆盖；长度不合法的 `session_key`、`secure_key`（非 16 位）MUST 被拒绝，且 MUST NOT 留下半成品配置文件。引导 MUST NOT 提供部署级共享令牌的命令行选项——各节点不再持有需要跨进程对齐的通讯密钥；此类选项 MUST 被移除，被传入时进程 MUST 以非 0 退出并说明该选项已移除。

引导 MUST NOT 提供针对单个配置字段的覆盖参数：此类参数 MUST 被移除，被传入时进程 MUST 以非 0 退出并说明该参数已移除、对应字段改在配置文件中设置。通用覆盖参数 `--set <JSON路径>=<值>` MUST 可用于引导与正常启动，被覆盖的值 MUST 写回配置文件。

#### Scenario: 部署级共享令牌选项被拒绝

- **WHEN** 操作员以 `--rpc-token <值>` 引导 master 或任一 worker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 部署级通讯密钥选项被拒绝

- **WHEN** 操作员以 `--beacon-key <16 位值>` 引导 http_bind_worker、pty_worker、fileworker 或 proxy_worker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 单项字段覆盖选项被拒绝

- **WHEN** 操作员以 `--public-addr 1.2.3.4:27001` 引导 http_bind_worker
- **THEN** 该命令行选项 MUST 不再被接受，进程 MUST 以非 0 退出并说明该选项已移除、对应字段改在配置文件中设置
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 非法密钥长度

- **WHEN** 操作员以 15 位 `--session-key` 引导 master 或以 15 位 `--secure-key` 引导 master
- **THEN** 进程以非 0 退出并说明密钥必须为 16 位
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 无需引导通讯密钥

- **WHEN** 操作员引导 http_bind_worker、pty_worker 或 proxy_worker
- **THEN** 生成配置中 MUST NOT 出现需要跨节点对齐的通讯密钥字段
- **AND** 操作员 MUST NOT 需要用同一个参数引导多个节点以对齐该密钥

#### Scenario: 引导时通用覆盖生效

- **WHEN** 操作员以 `--set name=node-a` 引导任一 worker
- **THEN** 生成或认领后的配置中 `name` MUST 为 `node-a`

### Requirement: master 引导默认不覆盖已有配置

master `--init` 在目标配置文件已存在时 MUST NOT 覆盖，MUST 打印现有配置路径并正常退出；只有显式携带 `--force` 时才允许重写。`--force` MUST 先把现有配置备份为同目录下的 `config.json.bak`（覆盖旧备份）再写入新配置，并 MUST 在输出中警告 `secure_key` 变化会使既有登录态与 worker 台账中的接入密钥密文失效。

#### Scenario: 已有 master 配置时重复引导

- **WHEN** `config.json` 已存在且操作员执行 `xuantong-master --init`
- **THEN** 配置文件内容 MUST 保持不变
- **AND** 进程以 0 退出并提示使用 `--force` 才会重写

#### Scenario: 显式强制重写 master 配置

- **WHEN** 操作员执行 `xuantong-master --init --force`
- **THEN** 原文件 MUST 被备份为 `config.json.bak`
- **AND** 新配置文件写入随机生成的 `session_key` 与 `secure_key`，且 MUST NOT 写入任何部署级共享令牌
- **AND** 输出 MUST 警告既有登录态与台账密钥密文将失效

### Requirement: 引导输出部署所需信息且不泄露到持久化存储

`--init` 成功后 MUST 打印实际使用的配置文件绝对路径；worker MUST 打印 16 位接入密钥、接入密钥文件路径、节点名、gRPC 地址与路由前缀；master MUST 打印控制台监听、数据库路径与控制台访问地址（控制台前端已内嵌进二进制，不再存在静态资源目录，MUST NOT 要求运维配置或查看该目录）。引导 MUST NOT 把上述密钥写入任何数据库、日志文件或审计日志；密钥只出现在终端输出与权限为 `0600` 的配置/密钥文件中。

#### Scenario: worker 引导后可直接录入节点

- **WHEN** 操作员执行 `xuantong-pty-worker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 终端输出包含 16 位接入密钥、`key.txt` 路径、gRPC 监听地址与随机路由前缀
- **AND** 输出中提示 proxy 节点的转发绑定地址与端口区间
- **AND** 输出的接入密钥与 `key.txt` 内容一致

#### Scenario: 引导不产生审计数据

- **WHEN** 操作员执行任一进程的 `--init`
- **THEN** 审计日志中 MUST NOT 出现任何引导记录
