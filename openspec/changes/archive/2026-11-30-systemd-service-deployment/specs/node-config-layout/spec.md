# Spec Delta

## ADDED Requirements

### Requirement: 配置目录布局、相对路径基准与 systemd 单元

每个进程的运行目录 MUST 同时容纳该进程的可执行文件、`config.json`、该进程的数据库、接入密钥文件与日志。配置中的相对路径 MUST 继续相对进程的工作目录解析；因此进程的启动工作目录 MUST 是它自己的运行目录。

发版形态 MUST 按节点切分：每个节点的安装包**包根即该节点的运行目录**，安装后落盘的目录结构 MUST 与包内结构一致。worker 包内的 `config.json` MUST 被视为**初始配置**：仅在目标机没有既有配置时落盘，升级时 MUST 保留既有配置。发版包 MUST NOT 出现任何带真实密钥的配置文件或 `key.txt`。

节点的启动工作目录 MUST 由该节点的 systemd 单元的 `WorkingDirectory=` 指定；单元 MUST 随该节点的交付包分发，MUST 由交付包内的单元安装器渲染安装，MUST NOT 由运维手工编写。单元的 `ExecStart=` MUST 以绝对路径指向该运行目录内的二进制与 `config.json`，使相对路径的解析基准与手工启动时一致。

#### Scenario: 相对路径相对工作目录解析

- **WHEN** 操作员在 `/opt/xt/fileworker` 目录里启动 fileworker，其配置里的存储根目录为 `./data`
- **THEN** 文件对象 MUST 落在 `/opt/xt/fileworker/data` 下

#### Scenario: 交付包按节点切分

- **WHEN** 操作员解开某个节点的交付包（单节点 zip）
- **THEN** 包根 MUST 含该节点的可执行文件与 `config.json`
- **AND** 包根 MUST NOT 出现任何带真实密钥的配置文件或 `key.txt`

#### Scenario: 安装后目录结构与包内一致

- **WHEN** 操作员把某个 worker 包安装到 `/opt/xuantong/<节点名>`
- **THEN** 该目录 MUST 同时含二进制、`config.json`、`key.txt`（首次安装生成）与素材目录
- **AND** 系统单元的启动工作目录 MUST 是该目录

#### Scenario: 单元的工作目录绑定节点运行目录

- **WHEN** 操作员安装该节点的 systemd 单元
- **THEN** 单元的 `WorkingDirectory=` 是该节点的运行目录，`ExecStart=` 指向该目录内的二进制与 `config.json`
- **AND** 单元由交付包内的单元安装器生成，MUST NOT 要求操作员手工编写

## REMOVED Requirements

### Requirement: 配置目录布局与相对路径基准

**Reason**: 六节点合包形态（`APP.tar.gz` 与每节点 tar.gz）已从发版脚本中移除，交付物只有按节点切分的 zip 一种形态，该 requirement 里的「发版包按节点分目录」场景描述的合包目录结构不再存在。同时本变更把节点的启动工作目录从「运维手工启动时的当前目录」改为「systemd 单元的 `WorkingDirectory=`」，需要把单元与运行目录的绑定写进 requirement。

**Migration**: 由本变更新增的「配置目录布局、相对路径基准与 systemd 单元」整体取代：保留「相对路径相对工作目录解析」「交付包按节点切分」「安装后目录结构与包内一致」三个场景，去掉只对合包形态成立的「发版包按节点分目录」，新增「单元的工作目录绑定节点运行目录」。存量 `/APP` 布局的部署不受影响（不生成覆盖它们的单元），但需按部署文档迁到按节点切分的安装目录或自建单元。
