# Spec Delta

## ADDED Requirements

### Requirement: 编排以通用覆盖参数注入部署相关字段

容器编排 MUST NOT 再依赖针对单个配置字段的命令行参数来表达部署相关取值（如对外地址、gRPC 拨号地址、操作员面与数据面地址、存储根目录、反弹端口、转发端口区间）。编排 MUST 改用通用覆盖参数 `--set <JSON路径>=<值>` 注入这些字段；被注入的字段 MUST 写入该节点数据卷内的 `config.json`，使配置文件始终是该节点配置的唯一来源。

#### Scenario: 编排注入对外地址与拨号地址

- **WHEN** 操作员按默认编排启动六个服务并设置了 `XT_PUBLIC_HOST`
- **THEN** 监听器节点配置中的对外地址 MUST 为 `<XT_PUBLIC_HOST>:27001`
- **AND** 该节点的 gRPC 拨号地址 MUST 为编排内的服务名与端口
- **AND** 这些值 MUST 落在该节点数据卷内的配置文件中

#### Scenario: 编排不再使用单项覆盖参数

- **WHEN** 操作员检查容器编排文件
- **THEN** 其中 MUST NOT 出现针对单个配置字段的覆盖参数
- **AND** 部署相关取值 MUST 只经通用覆盖参数注入

## MODIFIED Requirements

### Requirement: master 容器配置在首启时生成并随部署持久化

master 容器 MUST 以容器数据卷内的 `config.json` 为唯一配置来源。该配置不存在时，容器 MUST 在启动 master 前执行一次离线引导，生成随机的登录令牌密钥与台账密文密钥并落盘；引导 MUST NOT 把密钥明文写入日志、数据库或审计记录；配置已存在时引导 MUST 为幂等空操作，密钥 MUST NOT 随容器重启轮换。

#### Scenario: 全新部署首启生成配置

- **WHEN** 操作员在一个没有 master 配置的数据卷上首次启动 master 容器
- **THEN** 容器在启动 master 前生成一份 `config.json` 并落盘到数据卷
- **AND** 该配置中的登录令牌密钥与台账密文密钥为随机值而非任何内置缺省常量
- **AND** 容器随后以该配置正常启动

#### Scenario: 重启不轮换密钥

- **WHEN** 数据卷中已存在 master 配置，容器再次启动
- **THEN** 引导步骤不修改该配置，密钥与首次生成时一致
- **AND** 操作员此前的登录态与台账中的接入密钥密文仍然可用

#### Scenario: 引导输出不含密钥明文

- **WHEN** 容器首启执行引导
- **THEN** 容器日志中不出现 master 私有密钥的明文
- **AND** 引导失败时容器 MUST NOT 继续启动 master，且 MUST 输出可读的失败原因

#### Scenario: 既有部署升级后需要重新添加节点

- **WHEN** 操作员从旧版本升级到一个没有生成过 master 配置的既有数据卷
- **THEN** master 首启生成新的台账密文密钥，旧台账中已加密的接入密钥无法解密
- **AND** 操作员需要按 worker 终端输出的接入密钥重新添加节点

### Requirement: 仓库与发版包不携带可用的 master 配置

仓库 MUST NOT 包含可用的 master 配置文件（含真实密钥）。仓库只允许保留一份密钥留空的占位模板（`Config/config.json.example`），直接以该模板启动 master MUST 被拒绝。裸机发版包 MUST NOT 包含 `config.json`、`admin_bootstrap.txt` 或任何 `*.db` 文件。

首次启动时，容器入口与裸机 `start.sh` MUST 在启动 master 前执行一次 `--init` 生成配置，`session_key` 与 `secure_key` MUST 由密码学随机源生成且逐部署不同。生成的文件权限 MUST 为 `0600`；加载存量配置时若组或其他用户可读，MUST 收紧为 `0600`，无法收紧时 MUST 拒绝启动。

#### Scenario: 从仓库直接启动 master

- **WHEN** 操作员在未执行 `--init` 的仓库里启动 master
- **THEN** master 以非 0 退出并提示配置文件不存在或需要引导
- **AND** 启动过程 MUST NOT 生成任何带固定密钥的配置文件

#### Scenario: 用占位模板启动 master

- **WHEN** 操作员把 `Config/config.json.example` 复制为 `config.json` 后直接启动 master
- **THEN** master 以非 0 退出，指出 `session_key` / `secure_key` 必须为 16 位
- **AND** 占位模板 MUST NOT 包含任何可用密钥

#### Scenario: 裸机发版包首启生成配置

- **WHEN** 操作员把发版包解包到两台机器并分别执行 `/APP/start.sh`
- **THEN** 每台机器在启动 master 前各生成一份 `config.json`（`0600`）
- **AND** 两份配置的 `session_key` 与 `secure_key` 互不相同
- **AND** 用一份部署的 `secure_key` MUST NOT 解开另一份部署 `master.db` 中的口令密文

#### Scenario: 发版包内容不含运行时密钥

- **WHEN** 操作员解开 `APP.tar.gz` 检查包内文件
- **THEN** 包内 MUST NOT 出现 `config.json`、`admin_bootstrap.txt`、`*.db`、`*.db-wal`、`*.db-shm` 或 `key.txt`
- **AND** 占位模板目录下的文件名 MUST 为 `config.json.example`

#### Scenario: 存量部署的宽松配置权限被收紧

- **WHEN** 操作员用旧版发版包留下的 `0644` 配置文件启动新 master
- **THEN** master 启动时把该文件收紧为 `0600`
- **AND** 无法收紧时 master 以非 0 退出，不带着其他用户可读的密钥继续运行
