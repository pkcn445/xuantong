# Spec Delta

## MODIFIED Requirements

### Requirement: 交付物按节点切分为带版本号的 zip 目录

发版脚本 MUST 产出以版本号命名的交付目录（缺省 `build/dist/xuantong_release_v1.0.0/`），内含 `master.zip`、五个 worker zip（`http_bind_worker.zip`、`fileworker.zip`、`pty_worker.zip`、`nc_worker.zip`、`proxy_worker.zip`）、`SDK.zip`、交付说明 `README.md` 与逐包校验和 `SHA256SUMS.txt`。每个 worker zip MUST 是合法的 `xt-package/1` 安装包；`master.zip` 与 `SDK.zip` MUST NOT 含 `install.sh`。所有包 MUST NOT 含 `admin_bootstrap.txt`、`*.db`、`*.db-wal`、`*.db-shm`、`key.txt` 或带真实密钥的配置。

**发版脚本 MUST NOT 再产出旧合包形态**（六节点合包 `APP.tar.gz` 与每节点 tar.gz 两种旧产物）：交付物只有按节点切分的 zip 这一种形态。

每个节点 zip MUST 携带该节点的 systemd 单元模板与单元安装器；`master.zip` 的单元安装器即其手工安装入口，`master.zip` MUST NOT 含 `xt-package/1` 的 `install.sh`。

#### Scenario: 交付目录内容齐全

- **WHEN** 操作员执行发版命令
- **THEN** 产出 `xuantong_release_<版本>/` 目录，内含 master.zip、五个 worker zip、SDK.zip、README.md 与 SHA256SUMS.txt
- **AND** 每份 zip 的文件名与节点运行目录同名
- **AND** `SHA256SUMS.txt` 覆盖每一份 zip

#### Scenario: worker zip 可直接被安装器消费

- **WHEN** 操作员解开某个 worker zip 并读取包内 `package.json` 清单
- **THEN** 清单的 schema 为 `xt-package/1`，kind/name/version/os/arch 字段齐全有效

#### Scenario: master 包与 SDK 包不带安装脚本

- **WHEN** 操作员解开 master.zip 与 SDK.zip
- **THEN** 两者都不含 `install.sh`
- **AND** `master.zip` 内含 systemd 单元模板与单元安装器 `install-systemd.sh`

#### Scenario: 监听器包携带模板树与编译工具链

- **WHEN** 操作员解开 `http_bind_worker.zip`
- **THEN** 包内含 `beacons/` 后门模板树与 `tools/`（`go.tar.gz`、`garble`、`upx`、`Mangle`）
- **AND** Go 工具链以压缩包形态入包，包内不摊开其全部源码文件

#### Scenario: 交付包不含运行时密钥

- **WHEN** 操作员解开任一 zip 检查包内文件
- **THEN** 包内 MUST NOT 出现 `admin_bootstrap.txt`、`*.db`、`key.txt`
- **AND** 包内 `config.json` 的密钥字段为空字符串

#### Scenario: 旧合包形态不再产出

- **WHEN** 操作员执行发版命令（无论是否附带旧形态的参数）
- **THEN** 交付目录只含按节点切分的 zip，MUST NOT 出现六节点合包归档或每节点 tar.gz
