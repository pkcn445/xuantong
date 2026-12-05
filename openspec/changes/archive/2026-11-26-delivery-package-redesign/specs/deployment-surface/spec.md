# Spec Delta

## ADDED Requirements

### Requirement: 交付物按节点切分为带版本号的 zip 目录

发版脚本 MUST 产出以版本号命名的交付目录（缺省 `build/dist/xuantong_release_v1.0.0/`），内含 `master.zip`、五个 worker zip（`http_bind_worker.zip`、`fileworker.zip`、`pty_worker.zip`、`nc_worker.zip`、`proxy_worker.zip`）、`SDK.zip`、交付说明 `README.md` 与逐包校验和 `SHA256SUMS.txt`。每个 worker zip MUST 是合法的 `xt-package/1` 安装包；`master.zip` 与 `SDK.zip` MUST NOT 含 `install.sh`。所有包 MUST NOT 含 `admin_bootstrap.txt`、`*.db`、`*.db-wal`、`*.db-shm`、`key.txt` 或带真实密钥的配置。

#### Scenario: 交付目录内容齐全

- **WHEN** 操作员执行发版命令
- **THEN** 产出 `xuantong_release_<版本>/` 目录，内含 master.zip、五个 worker zip、SDK.zip、README.md 与 SHA256SUMS.txt
- **AND** 每份 zip 的文件名与节点运行目录同名
- **AND** `SHA256SUMS.txt` 覆盖每一份 zip

#### Scenario: worker zip 可直接被安装器消费

- **WHEN** 操作员把某个 worker zip 上传到文件节点的 file 分区并用控制台的自动部署校验它
- **THEN** 校验通过，返回该节点的 kind/name/version/os/arch

#### Scenario: master 包与 SDK 包不带安装脚本

- **WHEN** 操作员解开 master.zip 与 SDK.zip
- **THEN** 两者都不含 `install.sh`

#### Scenario: 监听器包携带模板树与编译工具链

- **WHEN** 操作员解开 `http_bind_worker.zip`
- **THEN** 包内含 `beacons/` 后门模板树与 `tools/`（`go.tar.gz`、`garble`、`upx`、`Mangle`）
- **AND** Go 工具链以压缩包形态入包，包内不摊开其全部源码文件

#### Scenario: 交付包不含运行时密钥

- **WHEN** 操作员解开任一 zip 检查包内文件
- **THEN** 包内 MUST NOT 出现 `admin_bootstrap.txt`、`*.db`、`key.txt`
- **AND** 包内 `config.json` 的密钥字段为空字符串

## MODIFIED Requirements

### Requirement: 仓库与发版包不携带可用的 master 配置

仓库 MUST NOT 包含可用的 master 配置文件（含真实密钥）。仓库只允许保留密钥留空的占位模板（`Config/config.json.example`）。**发版包 MAY 包含 `config.json`，但它 MUST 是不含任何密钥的模板**（`session_key` 与 `secure_key` 为空字符串），MUST NOT 含 `admin_bootstrap.txt` 或任何数据库文件。直接以该模板启动 master（不经离线引导）MUST 仍被拒绝。

首次启动时，容器入口与发版包的 master 启动脚本 MUST 在启动 master 前执行一次 `--init`：配置不存在时生成一份完整配置；配置存在但两个密钥为空时 MUST 用密码学随机源补齐为 16 位并写回；密钥非空时 MUST 保持原值不变（幂等，不轮换）。补齐与生成的密钥 MUST 逐部署不同，文件权限 MUST 为 `0600`；加载存量配置时若组或其他用户可读，MUST 收紧为 `0600`，无法收紧时 MUST 拒绝启动。

#### Scenario: 从仓库直接启动 master

- **WHEN** 操作员在未执行 `--init` 的仓库里启动 master
- **THEN** master 以非 0 退出并提示配置文件不存在或需要引导
- **AND** 启动过程 MUST NOT 生成任何带固定密钥的配置文件

#### Scenario: 用占位模板启动 master

- **WHEN** 操作员把 `Config/config.json.example`（或发版包里的 `config.json` 模板）复制为运行配置后**直接启动** master
- **THEN** master 以非 0 退出，指出 `session_key` / `secure_key` 必须为 16 位
- **AND** 占位模板 MUST NOT 包含任何可用密钥

#### Scenario: 裸机发版包首启生成配置

- **WHEN** 操作员把发版包的 master 包解包到两台机器并分别执行包内 `start.sh`
- **THEN** 每台机器在启动 master 前各补齐一份 `config.json`（`0600`）
- **AND** 两份配置的 `session_key` 与 `secure_key` 互不相同且均为 16 位随机值
- **AND** 用一份部署的 `secure_key` MUST NOT 解开另一份部署 `master.db` 中的口令密文

#### Scenario: 发版包内容不含运行时密钥

- **WHEN** 操作员解开交付目录里的任一 zip
- **THEN** 包内 MUST NOT 出现 `admin_bootstrap.txt`、`*.db`、`*.db-wal`、`*.db-shm` 或 `key.txt`
- **AND** 包内 `config.json` 的密钥字段为空字符串

#### Scenario: 补齐是幂等的

- **WHEN** 操作员对已有完整密钥的配置再次执行 `--init`（或包内 `start.sh`）
- **THEN** 两个密钥保持原值
- **AND** 既有登录态与台账中的接入密钥密文仍然可用

#### Scenario: 存量部署的宽松配置权限被收紧

- **WHEN** 操作员用旧版发版包留下的 `0644` 配置文件启动新 master
- **THEN** master 启动时把该文件收紧为 `0600`
- **AND** 无法收紧时 master 以非 0 退出，不带着其他用户可读的密钥继续运行
