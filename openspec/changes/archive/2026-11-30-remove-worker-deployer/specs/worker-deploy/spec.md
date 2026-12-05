# Spec Delta

## Purpose

本能力（master 控制台的 worker 节点自动部署器）整体退役：经 SSH 口令在目标机自动安装、
部署结果回读、部署成功后自动登记台账、目标机口令的内存态机密性、部署任务状态机、部署记录与
接入密钥一次性回显，全部随功能下线而消失。

仍然存活的「标准安装包格式与 `install.sh` 契约」由新能力 `worker-package` 承接。

## REMOVED Requirements

### Requirement: 部署器只部署通过本地校验的标准安装包

**Reason**: 本 requirement 的主体是 master 对**不可信来源**（文件节点 file 分区里的对象）做解包校验——路径穿越、符号链接、解压总量上限、魔数判别等约束都建立在「master 会替操作员解开这个包」这个前提上。自动部署器下线后 master 不再解开、也不再上传任何安装包，这条安全边界整体消失。

**Migration**: 安装包本身的格式（`xt-package/1` 的包结构与 `package.json` 清单字段）由 `worker-package` 能力承接；解包校验不再是平台行为，改为交付打包期（`build/scripts/package.sh`）的自证。

### Requirement: 部署结果按 xt-deploy/1 结构化回读

**Reason**: 「回读」的主体是 master 读 `deploy-result.json` 或兜底解析安装输出末行、并把结果结构化返回给操作员——读的主体是 master。master 不再发起安装，这段读取无处可依。

**Migration**: `install.sh` 侧的行为（写 `deploy-result.json`、标准输出末行回显同构 JSON、`service` 字段取 `systemd:<单元名>`）由 `worker-package` 能力的「安装结果按 xt-deploy/1 结构化输出」承接；手工安装时由操作员直接看安装输出。

### Requirement: 部署成功后经既有登记路径自动注册台账

**Reason**: 自动注册的前提是 master 拿到了部署结果里的 gRPC 端口与 16 位接入密钥。自动部署器下线后没有这条链路，台账纳管回到「操作员在前端添加节点」这一唯一路径。

**Migration**: 无需迁移。节点纳管语义本就属 `worker-registry`，该能力不受本变更影响。

### Requirement: SSH 口令全链路机密

**Reason**: 该 requirement 服务于「master 接收目标机 SSH 口令」这一动作。功能下线后 master 进程内不再存在目标机口令的解密能力，本条要求的对象不复存在。

**Migration**: 无需迁移。master 侧的会话令牌与台账密文机密性属既有能力，不受影响。

### Requirement: 部署链路不传递任何部署级共享秘密

**Reason**: 部署链路（master 经 SSH 向目标机下发安装命令与安装包）整体消失，本要求约束的对象不复存在。

**Migration**: 「不传递部署级共享秘密」这一原则对存活路径仍然成立，但已由既有能力承担——`deployment-surface` 的「编排不注入部署级共享令牌且各节点持有独立接入密钥」、以及各节点自行铸发接入密钥的既有约定。

### Requirement: 部署任务的状态机与并发控制

**Reason**: 部署任务、步骤时间线、取消、全局与同主机并发上限、总超时、master 重启后的补偿，全部是「master 发起远程安装」这一动作的配套机制，功能下线后无对象可管。

**Migration**: 无需迁移。

### Requirement: 部署记录与接入密钥一次性回显

**Reason**: 部署记录表（`deploy_record`）与「部署产生的接入密钥的一次性回显」都是自动部署的产物。本变更删除该表模型与自动登记链路，平台不再读写这张表。

**Migration**: 存量 master.db 里的 `deploy_record` 表保留不删（非破坏性），历史部署记录不再被平台读取或展示。

### Requirement: 安装包可携带节点初始配置

**Reason**: 该 requirement 的行为主体是包内 `install.sh`，并非自动部署器；随能力整条下线会误删仍然存活的行为。

**Migration**: 由 `worker-package` 能力的「安装脚本落盘节点初始配置」承接，行为不变。

### Requirement: 安装包可携带编译工具链与对外地址

**Reason**: 同上——行为主体是包内 `install.sh`，不是自动部署器。

**Migration**: 由 `worker-package` 能力的「安装脚本摊开编译工具链与推导对外地址」承接，行为不变。

### Requirement: 部署器经 SSH 口令在目标 Linux 机器安装并托管节点服务

**Reason**: requirement 主体是 master 经 SSH 建立连接、上传安装包、执行 `install.sh`；前半段（SSH 连接与上传）随自动部署器下线。

**Migration**: 其中「服务托管只有 systemd 一条路径」这半段仍然成立——`install.sh` 安装交付包内随带的 systemd 单元、无 systemd 或非 root 时明确失败——由 `worker-package` 能力的「安装脚本按 systemd 托管节点服务」承接，行为不变。
