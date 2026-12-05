# Spec Delta

## ADDED Requirements

### Requirement: 部署器经 SSH 口令在目标 Linux 机器安装并托管节点服务

master MUST 以操作员提交的目标地址、SSH 端口、用户名与口令建立 SSH 连接（同时支持口令认证与键盘交互应答），上传安装包并执行 `install.sh` 完成安装；上传完整性 MUST 以摘要校验（目标机无相应工具时逐级降级并注明）。**所选安装包是 zip 时，master MUST 先把校验通过的解包内容重新打成 tar.gz 再上传**，使目标机只需要 `tar` 而不需要 `unzip`，且上传内容恒等于已校验内容。目标机非 Linux、CPU 架构与清单不符、磁盘或临时空间不足、认证失败或连接不可达时 MUST 返回结构化可读失败，且 MUST NOT 执行安装。目标机已存在同标识服务时 MUST 按升级处理：停旧进程、替换二进制与素材、保留既有配置/接入密钥文件/数据后重启，节点身份不变；既有系统单元的启动命令指向其他安装目录时 MUST 拒绝以防误覆盖。

**服务化 MUST 收敛到 systemd**：`install.sh` MUST 安装交付包内随带的 systemd 单元（由交付包内的单元安装器渲染并写入 `/etc/systemd/system/`），MUST NOT 自建看护循环或以其它方式自管进程。目标机没有 systemd，或 SSH 身份不是 root（写 `/etc/systemd/system` 需要 root）时，MUST 以可读原因明确失败，MUST NOT 回退到自管进程。

#### Scenario: root 目标机走 systemd 安装

- **WHEN** 操作员对一台有 systemd 的 root Linux 机器发起部署且包校验通过
- **THEN** master 经 SSH 上传安装包、校验摘要、执行 `install.sh`，系统单元被创建并启动，进程随系统单元常驻

#### Scenario: zip 包在 master 侧转封装后上传

- **WHEN** 操作员用 zip 安装包发起部署
- **THEN** master 上传的远端文件是 tar.gz 形态，目标机只调用 `tar` 解包
- **AND** 上传内容只含校验通过的解包条目

#### Scenario: 非 root 或无 systemd 目标机明确失败

- **WHEN** 目标机 SSH 用户不是 root，或目标机没有 systemd
- **THEN** `install.sh` 以可读原因失败并说明 systemd 是节点服务的唯一托管方式
- **AND** 目标机上 MUST NOT 留下自管进程或看护脚本

#### Scenario: 认证失败返回可读错误

- **WHEN** 提交的 SSH 用户名或口令错误
- **THEN** 部署在连接阶段失败，返回可读的认证失败原因，目标机无任何落盘

#### Scenario: 架构不符拒绝部署

- **WHEN** 目标机 `uname -m` 对应的架构不在清单 `arch` 集合内
- **THEN** 部署在预检阶段被拒绝并说明目标架构与包支持的架构

#### Scenario: 重复部署按升级处理

- **WHEN** 同一目标机再次部署同一节点且安装目录一致
- **THEN** 旧进程被停止、二进制与素材被替换，既有配置、接入密钥文件与数据保留，部署后节点接入密钥不变

## MODIFIED Requirements

### Requirement: 部署结果按 xt-deploy/1 结构化回读

`install.sh` MUST 在安装目录写 0600 权限的 `deploy-result.json`（schema 恒为 `xt-deploy/1`，含 status/step/message/kind/name/binary/install_dir/config_path/access_key/rpc_listen/service/started_at/finished_at），并在标准输出末行回显同构 JSON。master MUST 优先读取结果文件、不可得时从安装输出末行兜底解析，把部署情况结构化返回给操作员；两路都不可解析时 MUST 返回脱敏后的输出尾部并把结果标记为未知，MUST NOT 静默当作成功。

`service` 字段 MUST 取 `systemd:<单元名>` 形态——服务托管只有 systemd 一条路径，不再有自管进程或看护循环的取值。

#### Scenario: 结果文件读取成功

- **WHEN** `install.sh` 正常完成并在安装目录写出了结果文件
- **THEN** master 返回文件中的全部字段：状态、节点名、gRPC 监听地址、接入密钥与服务方式

#### Scenario: 结果文件缺失时从输出兜底

- **WHEN** 结果文件不可读但安装输出末行是合法结果 JSON
- **THEN** master 从末行解析出部署情况，且解析出的接入密钥不进入日志尾部明文

#### Scenario: 两路都不可解析标记未知

- **WHEN** 结果文件与输出末行都无法解析
- **THEN** 部署状态标记为结果未知并附脱敏输出尾部，不判定为成功

## REMOVED Requirements

### Requirement: 部署器经 SSH 口令在目标 Linux 机器自动安装

**Reason**: 该 requirement 把「服务托管方式」写死为 systemd 优先、自管看护回退兜底。看门狗式自管进程被 systemd 取代——自管循环按进程名匹配会误判、多实例会互相打架、且没有开机自启。保留自管回退等于让同一部署存在两套互不相干的进程托管语义，因此整条 requirement 换名重写。

**Migration**: 由本变更新增的「部署器经 SSH 口令在目标 Linux 机器安装并托管节点服务」整体取代：保留「root 目标机走 systemd 安装」「zip 包在 master 侧转封装后上传」「认证失败返回可读错误」「架构不符拒绝部署」「重复部署按升级处理」五个场景，把「非 root 目标机回退自管进程」换成「非 root 或无 systemd 目标机明确失败」。操作员需在自动部署对话框里填 root 账号，或手工以 root 运行包内的 `install.sh`。
