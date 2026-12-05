# node-config-layout Specification

## Purpose
定义玄同六个进程统一的配置布局与启动契约：每个进程在自己的目录里持有一份 `config.json`，该文件是本进程全部可调参数的唯一来源，进程启动只需 `-c config.json`。本能力同时约束旧配置文件的认领规则与节点运行期回写配置的方式，避免运维的手工修改被节点覆盖。

## Requirements

### Requirement: 六个进程使用统一的配置文件名与启动参数

master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker 六个进程 MUST 使用同一个配置文件名 `config.json`，缺省路径 MUST 为当前工作目录下的 `./config.json`。六个进程 MUST 接受 `-c <路径>` 与 `--config <路径>` 两种写法并将其视为等价（指向同一个配置路径），MUST NOT 因写法不同而产生不同的行为。

#### Scenario: 不带参数启动时使用缺省配置路径

- **WHEN** 操作员在进程目录内直接运行任一进程且未传配置路径
- **THEN** 进程 MUST 读取当前工作目录下的 `config.json`
- **AND** 该文件不存在时 MUST 按各进程既有的首启引导规则生成一份

#### Scenario: 两种参数写法指向同一份配置

- **WHEN** 操作员以 `-c ./config.json` 启动任一进程
- **AND** 另一台机器上以 `--config ./config.json` 启动同一进程
- **THEN** 两个进程 MUST 读取同一份配置文件
- **AND** 配置路径 MUST NOT 因参数写法不同而被解析成两个位置

#### Scenario: 显式指定配置路径

- **WHEN** 操作员以 `-c /etc/xuantong/config.json` 启动任一进程
- **THEN** 进程 MUST 只使用该路径，不在缺省位置另建一份配置

### Requirement: 配置路径参数是唯一的配置入口

六个进程 MUST NOT 再提供针对单个配置字段的命令行覆盖参数。既有覆盖参数（节点名、各类监听地址、对外地址、gRPC 地址、反弹端口、转发端口区间、存储根目录等）对应的字段 MUST 保留在各自 `config.json` 中且字段名不变。进程 MUST 提供一个通用覆盖参数 `--set <JSON路径>=<值>`，用于在启动时定点覆盖配置中的单个字段。

#### Scenario: 单项覆盖参数不再被接受

- **WHEN** 操作员以 `--public-addr 1.2.3.4:27001` 启动任一进程
- **THEN** 进程 MUST 以非 0 退出并说明该参数已移除、对应字段改在配置文件中设置
- **AND** 目标配置文件 MUST NOT 被创建或改写

#### Scenario: 通用覆盖参数写入指定字段

- **WHEN** 操作员以 `--set public_addr=1.2.3.4:27001` 启动 http_bind_worker
- **THEN** 启动后的配置文件中 `public_addr` MUST 为 `1.2.3.4:27001`
- **AND** 其余字段 MUST 保持原值

#### Scenario: 通用覆盖参数按 JSON 类型解析值

- **WHEN** 操作员以 `--set port_min=30000 --set shell_ports=4444,5555` 启动相应节点
- **THEN** `port_min` MUST 被写成一个数值而不是字符串
- **AND** `shell_ports` MUST 被写成端口号数组而不是逗号分隔的字符串

#### Scenario: 覆盖的值与字段类型不符

- **WHEN** 操作员以 `--set port_min=abc` 启动 proxy_worker
- **THEN** 进程 MUST 以非 0 退出并说明该字段应为数值
- **AND** 目标配置文件 MUST NOT 被改写

#### Scenario: 覆盖不存在的字段

- **WHEN** 操作员以 `--set no_such_field=1` 启动任一进程
- **THEN** 进程 MUST 以非 0 退出并说明该字段不存在

### Requirement: 旧配置文件被自动认领而不是重建

进程启动时若目标 `config.json` 不存在、但能按该进程的旧配置名找到既有配置文件，MUST 认领该文件作为自己的配置，MUST NOT 新建一份内容为空的配置。master 的旧配置名 MUST 包含 `Config/master.json`，其余五个进程 MUST 各自认领同目录下的 `http_bind_worker.json` / `pty_worker.json` / `fileworker.json` / `nc_worker.json` / `proxy_worker.json`。认领 MUST 保留旧配置的全部内容，包括路由、接入密钥与塑形快照；旧文件 MUST 原地保留，进程 MUST 在日志中说明旧文件的位置与可删除。

#### Scenario: 存量 worker 配置被认领

- **WHEN** 操作员在一个存有 `http_bind_worker.json`（含已生成的 `routes`）的目录里用新版本启动 http_bind_worker
- **THEN** 该文件 MUST 被认领为 `config.json`
- **AND** 认领后的 `routes` MUST 与认领前逐项相同
- **AND** 该节点的 16 位接入密钥 MUST 保持不变

#### Scenario: 存量 master 配置被认领

- **WHEN** 操作员在一个存有 `Config/master.json` 的目录里用新版本启动 master
- **THEN** 该文件 MUST 被认领为当前目录下的 `config.json`
- **AND** `session_key` 与 `secure_key` MUST 保持不变，既有登录态与台账中的接入密钥密文 MUST 仍然可用
- **AND** 用户库文件的位置 MUST 不变
- **AND** 旧的 `Config/master.json` MUST 原地保留

#### Scenario: 目标配置已存在时不认领

- **WHEN** 操作员在同时存在 `config.json` 与旧名配置文件的目录里启动进程
- **THEN** 进程 MUST 使用 `config.json`
- **AND** 旧名配置文件 MUST 保持原样不被改写

#### Scenario: 认领后可用旧版本二进制回滚

- **WHEN** 操作员在认领完成后换回旧版本二进制，并在同一目录启动
- **THEN** 旧版本二进制 MUST 仍能读到旧名配置文件
- **AND** 节点的路由与接入密钥 MUST 与认领前一致

#### Scenario: 找不到旧配置时按首启规则生成

- **WHEN** 操作员在一个空目录里启动任一进程
- **THEN** 进程 MUST 按各进程既有的首启引导规则生成 `config.json`（worker 同时生成接入密钥文件）

### Requirement: 运行期回写配置只改自己负责的字段

节点在运行期需要把自身状态写回配置文件时（例如监听器节点记录塑形配置生效快照、监听器节点被 master 改写对外地址），MUST 只改写自己负责的那一个字段，MUST NOT 用进程内存里的整份配置覆盖磁盘上的文件。运维在节点运行期间对配置文件做的其它修改 MUST 在下一次回写后仍然保留。

#### Scenario: 监听器节点记录塑形快照时保留手工修改

- **WHEN** 操作员在 http_bind_worker 运行期间修改了配置文件里的塑形配置段
- **AND** 该节点随后重启并记录本次生效的塑形快照
- **THEN** 塑形快照 MUST 被写入配置文件
- **AND** 操作员修改的塑形配置内容 MUST 保持不变

#### Scenario: 对外地址变更只改对外地址字段

- **WHEN** master 通过 ModConfig 改写 http_bind_worker 的对外地址
- **THEN** 配置文件中的对外地址字段 MUST 被更新
- **AND** 配置文件的其余字段 MUST 保持不变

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
