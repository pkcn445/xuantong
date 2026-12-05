# worker-package Specification

## Purpose
定义玄同 worker 节点标准安装包（`xt-package/1`）的包结构与清单字段，以及包内安装脚本
`install.sh` 的落地契约：节点初始配置的落盘与不覆盖规则、编译工具链的摊开与对外地址推导、
节点服务由 systemd 单元托管、安装结果按 `xt-deploy/1` 结构化输出。

本能力只描述**交付物与安装脚本本身**——包该长什么样、装到机器上会发生什么。
「谁在什么场景下安装它」不属本能力（手工安装的操作步骤见 `docs/deployment.md`）；
节点纳管语义属 `worker-registry`；交付目录形态属 `deployment-surface`。

## Requirements

### Requirement: 标准安装包的结构与清单

标准安装包 MUST 是 `tar.gz` 或 `zip` 归档（扩展名只用于列表展示），解包根（允许剥最多两层
唯一目录外壳）MUST 含 `package.json` 清单（schema 恒为 `xt-package/1`）、`install.sh` 与清单
声明的 binary。`package.json` MUST 含字段合法的 kind（属五类台账类别 `listener`/`pty`/`file`/
`nc`/`proxy`）、name、version、os、arch 与 binary。清单 MAY 给出 `binary_sha256`（给出时 MUST
与包内 binary 的实际摘要一致）与 `config.json` 初始配置模板（模板 MUST NOT 含任何真实密钥）。
归档 MUST NOT 含绝对路径条目、`..` 穿越条目或符号链接/硬链接条目。

#### Scenario: 标准包结构与清单字段齐备

- **WHEN** 交付脚本打出一个 worker 节点的安装包
- **THEN** 包根含 `package.json`、`install.sh` 与清单声明的 binary
- **AND** `package.json` 的 schema 为 `xt-package/1`，kind 属五类台账类别，其余必填字段齐全

#### Scenario: 清单记录包内 binary 的实际摘要

- **WHEN** 打包期组装清单
- **THEN** `binary_sha256` 字段取自包内 binary 的实际摘要

#### Scenario: 非 ELF 二进制被拒出包

- **WHEN** 清单 `os` 含 linux 而包内 binary 不是 ELF 格式
- **THEN** 打包期拒绝出包并说明目标平台需要 ELF 二进制

#### Scenario: 归档不含危险条目

- **WHEN** 打包期组装归档
- **THEN** 归档内不含绝对路径条目、`..` 穿越条目与符号链接/硬链接条目

### Requirement: 安装脚本落盘节点初始配置

安装包 MAY 在包根携带 `config.json`（节点初始配置模板）。目标机**没有**既有配置（且没有可
认领的旧名配置）时，`install.sh` MUST 把包内模板落盘为 `config.json`（`0600`）并另存一份
`config.json.template`；目标机**已有**配置时 MUST NOT 用包内模板覆盖它。模板 MUST NOT 含任何
真实密钥，节点自身的接入密钥与控制面路由 MUST 由目标机在安装时生成。

#### Scenario: 全新目标机落地包内配置

- **WHEN** 目标机上没有任何既有节点配置，安装包携带 `config.json`
- **THEN** 安装后的 `config.json` 保留模板里的取值（如监听地址、存储根、端口区间）
- **AND** `--init` 只补齐模板缺失的字段与节点自身密钥
- **AND** 该文件权限为 `0600`

#### Scenario: 升级不覆盖既有配置

- **WHEN** 目标机已有该节点的 `config.json` 与 `key.txt`，再次安装同一包
- **THEN** 既有配置与接入密钥原样保留，包内模板不影响它们
- **AND** 安装结果里的接入密钥与升级前一致

### Requirement: 安装脚本摊开编译工具链与推导对外地址

包内带 `tools/` 时，`install.sh` MUST 把工具链摊开到安装目录并把 `builder.go`/`builder.garble`/
`builder.upx`/`builder.mangle`/`builder.beacons_dir` 写成实际绝对路径；`tools/go.tar.gz` MUST 被
解开为 `tools/go` 并删除压缩包；服务环境 MUST 带 `GOROOT` 与含工具链目录的 `PATH`。工具链不可
执行时 MUST 以可读警告记录并继续安装。包内模板的对外地址为空时，`install.sh` MAY 按目标机默认
路由源地址与监听端口推导并写回，显式取值 MUST 优先。

#### Scenario: 工具链随包装好即可编译

- **WHEN** 安装好带 `tools/` 的监听器节点包
- **THEN** 节点配置里的 `builder.*` 指向安装目录内的工具链绝对路径
- **AND** 节点进程环境包含 `GOROOT` 与工具链 `PATH`
- **AND** 探活时该节点自述 `builder_v1` 能力

#### Scenario: 工具链不可执行时降级

- **WHEN** 包内 Go 工具链在目标机无法执行（如架构或运行库不兼容）
- **THEN** 安装仍然成功并启动节点
- **AND** 安装输出与安装结果给出可读警告，操作员可改用系统 Go

#### Scenario: 对外地址按默认路由推导

- **WHEN** 包内模板的对外地址为 `""` 且未显式指定
- **THEN** 安装后的配置写入「默认路由源地址 + 本节点监听端口」
- **AND** 安装输出说明推导出的地址

#### Scenario: 显式指定对外地址优先

- **WHEN** 安装时给出显式对外地址（或包内模板已填值）
- **THEN** 配置使用该值，推导逻辑不覆盖它

### Requirement: 安装脚本按 systemd 托管节点服务

`install.sh` MUST 安装交付包内随带的 systemd 单元（由交付包内的单元安装器渲染并写入
`/etc/systemd/system/`），MUST NOT 自建看护循环或以其它方式自管进程。目标机没有 systemd，
或安装身份不是 root（写 `/etc/systemd/system` 需要 root）时，MUST 以可读原因明确失败，
MUST NOT 回退到自管进程。

#### Scenario: 手工安装在 root 目标机走 systemd

- **WHEN** 操作员以 root 身份在一台有 systemd 的 Linux 机器上执行包内 `install.sh`
- **THEN** 系统单元被创建并启动，节点进程随系统单元常驻

#### Scenario: 非 root 或无 systemd 目标机明确失败

- **WHEN** 安装身份不是 root，或目标机没有 systemd
- **THEN** `install.sh` 以可读原因失败并说明 systemd 是节点服务的唯一托管方式
- **AND** 目标机上 MUST NOT 留下自管进程或看护脚本

### Requirement: 安装结果按 xt-deploy/1 结构化输出

`install.sh` MUST 在安装目录写 0600 权限的 `deploy-result.json`（schema 恒为 `xt-deploy/1`，含
status/step/message/kind/name/binary/install_dir/config_path/access_key/rpc_listen/service/
started_at/finished_at），并在标准输出末行回显同构 JSON。`service` 字段 MUST 取
`systemd:<单元名>` 形态——服务托管只有 systemd 一条路径，不再有自管进程或看护循环的取值。

#### Scenario: 结果文件与标准输出同构

- **WHEN** `install.sh` 执行完毕
- **THEN** 安装目录下有 0600 权限的 `deploy-result.json`
- **AND** 标准输出末行是与之同构的 `xt-deploy/1` JSON
- **AND** 其中的 `service` 字段形如 `systemd:<单元名>`

#### Scenario: 安装失败也给出结构化结果

- **WHEN** 安装在任一步骤失败
- **THEN** `install.sh` 仍以 `xt-deploy/1` JSON 报告失败（`status` 标明失败、含失败步骤与原因）
