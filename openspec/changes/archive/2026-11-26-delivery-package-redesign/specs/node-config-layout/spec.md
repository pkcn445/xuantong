# Spec Delta

## MODIFIED Requirements

### Requirement: 配置目录布局与相对路径基准

每个进程的运行目录 MUST 同时容纳该进程的可执行文件、`config.json`、该进程的数据库、接入密钥文件与日志。配置中的相对路径 MUST 继续相对进程的工作目录解析；因此进程的启动工作目录 MUST 是它自己的运行目录。

发版形态 MUST 按节点切分：每个节点的安装包**包根即该节点的运行目录**，安装后落盘的目录结构 MUST 与包内结构一致。worker 包内的 `config.json` MUST 被视为**初始配置**：仅在目标机没有既有配置时落盘，升级时 MUST 保留既有配置。发版包 MUST NOT 出现任何带真实密钥的配置文件或 `key.txt`。

#### Scenario: 相对路径相对工作目录解析

- **WHEN** 操作员在 `/opt/xt/fileworker` 目录里启动 fileworker，其配置里的存储根目录为 `./data`
- **THEN** 文件对象 MUST 落在 `/opt/xt/fileworker/data` 下

#### Scenario: 发版包按节点分目录

- **WHEN** 操作员解开合包形态的发版包
- **THEN** 包内 MUST 为每个节点各有一个目录，目录里含该节点的可执行文件
- **AND** 包内 MUST NOT 出现任何带真实密钥的配置文件

#### Scenario: 交付包按节点切分

- **WHEN** 操作员解开某个节点的交付包（单节点 zip）
- **THEN** 包根 MUST 含该节点的可执行文件与 `config.json`
- **AND** 包根 MUST NOT 出现任何带真实密钥的配置文件或 `key.txt`

#### Scenario: 安装后目录结构与包内一致

- **WHEN** 操作员把某个 worker 包安装到 `/opt/xuantong/<节点名>`
- **THEN** 该目录 MUST 同时含二进制、`config.json`、`key.txt`（首次安装生成）与素材目录
- **AND** 系统单元的启动工作目录 MUST 是该目录
