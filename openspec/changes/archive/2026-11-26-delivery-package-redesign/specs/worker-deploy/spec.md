# Spec Delta

## MODIFIED Requirements

### Requirement: 部署器只部署通过本地校验的标准安装包

master MUST 在发起部署前对所选安装包做本地校验：按文件魔数识别 **tar.gz** 与 **zip** 两种归档，解包根（允许剥最多两层唯一目录外壳）MUST 含字段合法的 `package.json` 清单（schema 恒为 `xt-package/1`、kind 属五类台账类别、name/version/os/arch/binary 齐全）、`install.sh` 与清单声明的 binary；校验不通过时 MUST 逐条列出原因并拒绝部署。解包 MUST 拒绝绝对路径、`..` 穿越与符号链接/硬链接条目，并受包尺寸、文件数与解压总量上限约束。清单给出 `binary_sha256` 时 MUST 比对；`install.sh` 缺执行位 MUST 以警告表达、不阻断部署。部署时 MUST 按目标机实际架构复核清单 arch。魔数既不是 gzip 也不是 zip 的对象 MUST 以可读原因拒绝，MUST NOT 猜测格式或部分解包。

#### Scenario: 合法安装包通过校验

- **WHEN** 操作员选择文件节点 file 分区里一个含合法 `package.json`、`install.sh` 与 binary 的 tar.gz 并触发校验
- **THEN** 校验通过并返回清单摘要（kind/name/version/os/arch/binary）、整包摘要与文件数

#### Scenario: 合法 zip 安装包通过校验

- **WHEN** 操作员选择文件节点 file 分区里一个结构与 tar.gz 包相同、扩展名为 `.zip` 的安装包并触发校验
- **THEN** 校验按 zip 条目完成，结果与同内容的 tar.gz 包一致（清单摘要、警告与 binary 摘要校验都生效）
- **AND** 返回结果里标明本次归档格式

#### Scenario: 清单缺失字段被拒绝

- **WHEN** 安装包的 `package.json` 缺少 `kind` 字段或 `kind` 不属于五类台账类别
- **THEN** 校验失败并逐条列出全部错误原因，不进入部署

#### Scenario: 路径穿越被拒绝

- **WHEN** 归档内条目名含 `..` 段或以 `/` 开头（tar.gz 与 zip 两种格式都适用）
- **THEN** 解包被拒绝且不产生任何落盘内容，校验返回可读原因

#### Scenario: 符号链接被拒绝

- **WHEN** zip 条目以符号链接或硬链接方式记录（含指向解包目录之外的链接）
- **THEN** 校验失败并指出该条目，不落盘

#### Scenario: 未知归档格式被拒绝

- **WHEN** 所选对象的魔数既不是 gzip 也不是 zip
- **THEN** 校验失败并说明只接受 tar.gz 与 zip

#### Scenario: 二进制摘要不符被拒绝

- **WHEN** 清单声明了 `binary_sha256` 且与包内 binary 实际摘要不一致
- **THEN** 校验失败并指明摘要不符

#### Scenario: 安装脚本缺执行位降级为警告

- **WHEN** 包内 `install.sh` 存在但归档条目的权限位不含执行位
- **THEN** 校验以警告标注「按 sh 调用执行」，仍允许部署

### Requirement: 部署器经 SSH 口令在目标 Linux 机器自动安装

master MUST 以操作员提交的目标地址、SSH 端口、用户名与口令建立 SSH 连接（同时支持口令认证与键盘交互应答），上传安装包并执行 `install.sh` 完成安装；上传完整性 MUST 以摘要校验（目标机无相应工具时逐级降级并注明）。**所选安装包是 zip 时，master MUST 先把校验通过的解包内容重新打成 tar.gz 再上传**，使目标机只需要 `tar` 而不需要 `unzip`，且上传内容恒等于已校验内容。目标机非 Linux、CPU 架构与清单不符、磁盘或临时空间不足、认证失败或连接不可达时 MUST 返回结构化可读失败，且 MUST NOT 执行安装。目标机已存在同标识服务时 MUST 按升级处理：停旧进程、替换二进制与素材、保留既有配置/接入密钥文件/数据后重启，节点身份不变；既有系统单元的启动命令指向其他安装目录时 MUST 拒绝以防误覆盖。

#### Scenario: root 目标机走 systemd 安装

- **WHEN** 操作员对一台有 systemd 的 root Linux 机器发起部署且包校验通过
- **THEN** master 经 SSH 上传安装包、校验摘要、执行 `install.sh`，系统单元被创建并启动，进程随系统单元常驻

#### Scenario: zip 包在 master 侧转封装后上传

- **WHEN** 操作员用 zip 安装包发起部署
- **THEN** master 上传的远端文件是 tar.gz 形态，目标机只调用 `tar` 解包
- **AND** 上传内容只含校验通过的解包条目

#### Scenario: 非 root 目标机回退自管进程

- **WHEN** 目标机 SSH 用户无 systemd 权限或系统无 systemd
- **THEN** `install.sh` 以自管方式启动进程并附加看护循环，部署结果标注服务方式为自管

#### Scenario: 认证失败返回可读错误

- **WHEN** 提交的 SSH 用户名或口令错误
- **THEN** 部署在连接阶段失败，返回可读的认证失败原因，目标机无任何落盘

#### Scenario: 架构不符拒绝部署

- **WHEN** 目标机 `uname -m` 对应的架构不在清单 `arch` 集合内
- **THEN** 部署在预检阶段被拒绝并说明目标架构与包支持的架构

#### Scenario: 重复部署按升级处理

- **WHEN** 同一目标机再次部署同一节点且安装目录一致
- **THEN** 旧进程被停止、二进制与素材被替换，既有配置、接入密钥文件与数据保留，部署后节点接入密钥不变

## ADDED Requirements

### Requirement: 安装包可携带节点初始配置

安装包 MAY 在包根携带 `config.json`（节点初始配置模板）。目标机**没有**既有配置（且没有可认领的旧名配置）时，`install.sh` MUST 把包内模板落盘为 `config.json`（`0600`）并另存一份 `config.json.template`；目标机**已有**配置时 MUST NOT 用包内模板覆盖它。模板 MUST NOT 含任何真实密钥，节点自身的接入密钥与控制面路由 MUST 由目标机在安装时生成。

#### Scenario: 全新目标机落地包内配置

- **WHEN** 目标机上没有任何既有节点配置，安装包携带 `config.json`
- **THEN** 安装后的 `config.json` 保留模板里的取值（如监听地址、存储根、端口区间）
- **AND** `--init` 只补齐模板缺失的字段与节点自身密钥
- **AND** 该文件权限为 `0600`

#### Scenario: 升级不覆盖既有配置

- **WHEN** 目标机已有该节点的 `config.json` 与 `key.txt`，再次安装同一包
- **THEN** 既有配置与接入密钥原样保留，包内模板不影响它们
- **AND** 安装结果里的接入密钥与升级前一致

### Requirement: 安装包可携带编译工具链与对外地址

包内带 `tools/` 时，`install.sh` MUST 把工具链摊开到安装目录并把 `builder.go`/`builder.garble`/`builder.upx`/`builder.mangle`/`builder.beacons_dir` 写成实际绝对路径；`tools/go.tar.gz` MUST 被解开为 `tools/go` 并删除压缩包；服务环境 MUST 带 `GOROOT` 与含工具链目录的 `PATH`。工具链不可执行时 MUST 以可读警告记录并继续安装。包内模板的对外地址为空时，`install.sh` MAY 按目标机默认路由源地址与监听端口推导并写回，显式取值 MUST 优先。

#### Scenario: 工具链随包装好即可编译

- **WHEN** 安装好带 `tools/` 的监听器节点包
- **THEN** 节点配置里的 `builder.*` 指向安装目录内的工具链绝对路径
- **AND** 节点进程环境包含 `GOROOT` 与工具链 `PATH`
- **AND** 探活时该节点自述 `builder_v1` 能力

#### Scenario: 工具链不可执行时降级

- **WHEN** 包内 Go 工具链在目标机无法执行（如架构或运行库不兼容）
- **THEN** 安装仍然成功并启动节点
- **AND** 安装输出与部署结果给出可读警告，操作员可改用系统 Go

#### Scenario: 对外地址按默认路由推导

- **WHEN** 包内模板的对外地址为 `""` 且未显式指定
- **THEN** 安装后的配置写入「默认路由源地址 + 本节点监听端口」
- **AND** 安装输出说明推导出的地址

#### Scenario: 显式指定对外地址优先

- **WHEN** 安装时给出显式对外地址（或包内模板已填值）
- **THEN** 配置使用该值，推导逻辑不覆盖它
