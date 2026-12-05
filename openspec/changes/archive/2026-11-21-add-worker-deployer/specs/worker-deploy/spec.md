# Spec Delta

## Purpose

定义 master 控制台的 worker 节点自动部署器：标准安装包 `xt-package/1` 的格式与本地校验、经 SSH 口令在目标 Linux 机器上的自动安装、部署结果 `xt-deploy/1` 的结构化回读、部署成功后的台账自动登记、部署全链路的口令与令牌机密性，以及部署任务的状态机与部署记录。本能力只覆盖部署器这条新增链路；节点纳管语义属 `worker-registry`（本能力复用其登记路径），安装包存储复用 `object-storage` 的 file 分区，控制台页面行为属 `console-webui`。

## ADDED Requirements

### Requirement: 部署器只部署通过本地校验的标准安装包

master MUST 在发起部署前对所选安装包做本地校验：tar.gz 解包根（允许剥最多两层唯一目录外壳）MUST 含字段合法的 `package.json` 清单（schema 恒为 `xt-package/1`、kind 属五类台账类别、name/version/os/arch/binary 齐全）、`install.sh` 与清单声明的 binary；校验不通过时 MUST 逐条列出原因并拒绝部署。解包 MUST 拒绝绝对路径与 `..` 穿越，并受包尺寸、文件数与解压总量上限约束。清单给出 `binary_sha256` 时 MUST 比对；`install.sh` 缺执行位 MUST 以警告表达、不阻断部署。部署时 MUST 按目标机实际架构复核清单 arch。

#### Scenario: 合法安装包通过校验

- **WHEN** 操作员选择文件节点 file 分区里一个含合法 `package.json`、`install.sh` 与 binary 的 tar.gz 并触发校验
- **THEN** 校验通过并返回清单摘要（kind/name/version/os/arch/binary）、整包摘要与文件数

#### Scenario: 清单缺失字段被拒绝

- **WHEN** 安装包的 `package.json` 缺少 `kind` 字段或 `kind` 不属于五类台账类别
- **THEN** 校验失败并逐条列出全部错误原因，不进入部署

#### Scenario: 路径穿越被拒绝

- **WHEN** tar.gz 内条目名含 `..` 段或以 `/` 开头
- **THEN** 解包被拒绝且不产生任何落盘内容，校验返回可读原因

#### Scenario: 二进制摘要不符被拒绝

- **WHEN** 清单声明了 `binary_sha256` 且与包内 binary 实际摘要不一致
- **THEN** 校验失败并指明摘要不符

#### Scenario: 安装脚本缺执行位降级为警告

- **WHEN** 包内 `install.sh` 存在但 tar 模式不含执行位
- **THEN** 校验以警告标注「按 sh 调用执行」，仍允许部署

### Requirement: 部署器经 SSH 口令在目标 Linux 机器自动安装

master MUST 以操作员提交的目标地址、SSH 端口、用户名与口令建立 SSH 连接（同时支持口令认证与键盘交互应答），上传安装包并执行 `install.sh` 完成安装；上传完整性 MUST 以摘要校验（目标机无相应工具时逐级降级并注明）。目标机非 Linux、CPU 架构与清单不符、磁盘或临时空间不足、认证失败或连接不可达时 MUST 返回结构化可读失败，且 MUST NOT 执行安装。目标机已存在同标识服务时 MUST 按升级处理：停旧进程、替换二进制与素材、保留既有配置/接入密钥文件/数据后重启，节点身份不变；既有系统单元的启动命令指向其他安装目录时 MUST 拒绝以防误覆盖。

#### Scenario: root 目标机走 systemd 安装

- **WHEN** 操作员对一台有 systemd 的 root Linux 机器发起部署且包校验通过
- **THEN** master 经 SSH 上传安装包、校验摘要、执行 `install.sh`，系统单元被创建并启动，进程随系统单元常驻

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

### Requirement: 部署结果按 xt-deploy/1 结构化回读

`install.sh` MUST 在安装目录写 0600 权限的 `deploy-result.json`（schema 恒为 `xt-deploy/1`，含 status/step/message/kind/name/binary/install_dir/config_path/access_key/rpc_listen/service/started_at/finished_at），并在标准输出末行回显同构 JSON。master MUST 优先读取结果文件、不可得时从安装输出末行兜底解析，把部署情况结构化返回给操作员；两路都不可解析时 MUST 返回脱敏后的输出尾部并把结果标记为未知，MUST NOT 静默当作成功。

#### Scenario: 结果文件读取成功

- **WHEN** `install.sh` 正常完成并在安装目录写出了结果文件
- **THEN** master 返回文件中的全部字段：状态、节点名、gRPC 监听地址、接入密钥与服务方式

#### Scenario: 结果文件缺失时从输出兜底

- **WHEN** 结果文件不可读但安装输出末行是合法结果 JSON
- **THEN** master 从末行解析出部署情况，且解析出的接入密钥不进入日志尾部明文

#### Scenario: 两路都不可解析标记未知

- **WHEN** 结果文件与输出末行都无法解析
- **THEN** 部署状态标记为结果未知并附脱敏输出尾部，不判定为成功

### Requirement: 部署成功后经既有登记路径自动注册台账

部署成功且操作员选择自动注册时，master MUST 以部署结果中的 gRPC 监听端口与 16 位接入密钥，走与手动添加节点相同的登记路径（状态探测自动发现→台账 upsert）完成登记，语义等同操作员添加。注册失败（如 master 到目标机 gRPC 端口不可达）MUST NOT 回滚或停止已部署节点，MUST 记录失败原因并向操作员提示手动添加所需的密钥与端口。

#### Scenario: 部署成功并自动注册

- **WHEN** 安装成功且目标机 gRPC 端口对 master 可达、自动注册开启
- **THEN** 台账新增或原地更新该节点（类型、名称、规范标识、版本与公开端点），与手动添加结果一致

#### Scenario: gRPC 不可达时不回滚

- **WHEN** 安装成功但 master 到目标机的 gRPC 端口不可达
- **THEN** 部署记录标注注册失败原因，目标机上的节点进程不被停止，操作员可凭一次性回显的密钥手动添加

### Requirement: SSH 口令全链路机密

master MUST 在进程内维护内存态 RSA 密钥对并经控制台端点下发公钥；部署创建接口 MUST 只接受 RSA-OAEP(SHA-256) 密文口令字段，解密失败 MUST 拒绝请求。解密后的口令 MUST 仅存在于部署线程的内存中，线程结束 MUST 清零，任何结构体 MUST NOT 在任务生命周期外持有口令。口令 MUST NOT 出现在数据库任何表、系统日志、执行日志、部署记录、任务进度日志或任何接口响应中。

#### Scenario: 密文口令解密成功

- **WHEN** 前端以端点下发的公钥加密口令并提交部署
- **THEN** master 解密得到口令并用于本次 SSH 连接，部署完成后口令内存清零

#### Scenario: 部署线程结束后口令清零

- **WHEN** 任一部署任务进入终态（成功、失败或取消）
- **THEN** 该任务持有的口令字节被清零，后续任何接口都无法再取回口令

#### Scenario: 全链路检索不到口令

- **WHEN** 部署完成后在部署记录表、执行日志与任务进度日志中检索口令内容
- **THEN** 任何一处都不出现口令明文或密文

#### Scenario: 非密文口令字段被拒绝

- **WHEN** 部署请求携带未加密的口令字段
- **THEN** master 拒绝该请求并说明仅接受 RSA 密文口令

### Requirement: 部署链路不传递任何部署级共享秘密

master MUST NOT 经 SSH 会话向目标机传递任何需要跨进程对齐的共享秘密（部署级令牌、进程间证书派生种子等）；安装命令与安装包中 MUST NOT 出现这类值。目标节点的 16 位接入密钥 MUST 由目标机自身在安装时生成并落在本机 `key.txt`，master MUST NOT 指定该值；master MUST 从部署结果中回读该密钥，走既有登记路径完成台账登记，并按既有的加密落库与一次性回显规则处理它。

#### Scenario: 部署完成即可拨号

- **WHEN** 部署成功且 master 随即对目标机发起状态探测
- **THEN** master 以部署结果中回读的目标机接入密钥完成鉴权，登记或探活不因凭据失败

#### Scenario: 部署链路不传共享秘密

- **WHEN** 检查部署过程下发给目标机的安装命令与安装包
- **THEN** 其中不含任何部署级共享令牌或证书派生种子
- **AND** 目标机的接入密钥由目标机自身生成，master 不指定该值

### Requirement: 部署任务的状态机与并发控制

master MUST 以异步任务方式执行部署，向操作员提供步骤时间线、脱敏日志尾部、取消与分页历史。全局同时运行的部署任务数 MUST 受上限约束，同一目标主机同时 MUST 只允许一个部署任务，超限请求 MUST 被拒绝并说明占用。每个部署任务 MUST 有总超时；取消 MUST 终止 SSH 会话与远端命令并尽力清理远端临时文件，MUST NOT 回滚已启动的服务。master 重启时 MUST 把仍在运行的部署记录标记为失败并提示人工检查目标机。

#### Scenario: 进行中任务可查进度

- **WHEN** 部署任务运行中操作员查询状态
- **THEN** 返回当前步骤、已完成步骤的时间线与脱敏后的日志尾部

#### Scenario: 同主机并发被拒

- **WHEN** 某目标主机已有部署任务运行中，再次对同一主机发起部署
- **THEN** 新请求被拒绝并提示该主机已有任务进行中

#### Scenario: 取消不回滚服务

- **WHEN** 操作员在安装阶段取消一个部署任务
- **THEN** SSH 会话与远端临时文件被清理，任务标记为已取消；若服务已启动则不被停止，界面提示人工确认目标机状态

#### Scenario: master 重启补偿

- **WHEN** master 在部署任务运行中重启
- **THEN** 该记录在启动时被标记为失败并注明需人工检查目标机

### Requirement: 部署记录与接入密钥一次性回显

每次部署 MUST 落一条部署记录（来源文件节点、对象 key、包摘要、目标、操作人、状态、步骤时间线、注册结果），表中 MUST NOT 存在任何口令字段。部署产生的目标机接入密钥 MUST 以 master 加密主密钥加密保存，MUST 仅对持有节点管理危险档权限的操作员显式请求时一次性回显，回显后 MUST NOT 再次可读；查看类部署接口对节点管理查看档开放且 MUST NOT 返回接入密钥。

#### Scenario: 危险档一次性回显

- **WHEN** 持有节点管理危险档权限的操作员在部署成功后显式请求显示接入密钥
- **THEN** 响应携带接入密钥并标记已回显，同一记录的后续请求不再返回密钥

#### Scenario: 查看档不可见密钥

- **WHEN** 仅持有节点管理查看档权限的操作员查询部署状态或历史
- **THEN** 响应不含接入密钥，显式回显请求被忽略或拒绝
