# deployment-surface Specification

## Purpose

定义玄同在容器编排（Docker Compose）下的部署暴露面与密钥分发：哪些端口默认对宿主机外发布、master 配置在容器里的来源与生命周期、六个进程各自的接入密钥如何在编排中产生。进程级 `--init` 离线引导的语义由 deployment-bootstrap 负责，本能力只约束编排与容器入口的行为。

## Requirements

### Requirement: 编排默认只对宿主机发布业务数据面端口

容器编排 MUST NOT 默认把五类 worker 的 gRPC 管理端口（http_bind_worker 7910、pty_worker 7930、fileworker 7920、nc_worker 7940、proxy_worker 7950）发布到宿主机的所有网卡，这些管理端口 MUST 只绑定回环地址。master MUST NOT 监听进程间 gRPC，因此不存在 master 的管理端口需要发布。后门回连端口、终端数据面端口、文件操作员面与被控端数据面端口、nc 反弹端口与代理转发端口区间 MUST 继续对外发布。编排文件 MUST 以注释说明跨机部署时如何放开被收紧的管理端口。

#### Scenario: 默认编排下管理端口不可从外部主机直连

- **WHEN** 操作员按默认编排启动六个服务，并从另一台主机尝试连接某个 worker 的 gRPC 管理端口
- **THEN** 该连接不可达，因为该端口只绑定在宿主机回环地址上
- **AND** master 在编排网络内按服务名调用该 worker 的 gRPC 接口仍然可用

#### Scenario: 业务数据面端口仍然对外发布

- **WHEN** 操作员按默认编排启动六个服务
- **THEN** 后门回连端口、终端数据面端口、文件数据面端口、nc 反弹端口与代理转发端口区间在宿主机上仍可被外部主机访问

#### Scenario: 跨机部署放开管理端口

- **WHEN** 操作员需要让另一台机器上的客户端直连某个 worker 的 gRPC 服务
- **THEN** 编排文件中的注释说明了需要放开哪些端口映射以及放开方式
- **AND** 放开后该 worker 的 gRPC 服务可被外部主机访问

### Requirement: master 容器配置在首启时生成并随部署持久化

master 容器 MUST 以容器数据卷内的 `config.json` 为唯一配置来源。该配置不存在时，容器 MUST 在启动 master 前执行一次离线引导，生成随机的登录令牌密钥与台账密文密钥并落盘；引导 MUST NOT 把密钥明文写入日志、数据库或审计记录；配置已存在时引导 MUST 为幂等空操作，密钥 MUST NOT 随容器重启轮换。

#### Scenario: 全新部署首启生成配置

- **WHEN** 操作员在一个没有 master 配置的数据卷上首次启动 master 容器
- **THEN** 容器在启动 master 前生成一份 `config.json` 并落盘到数据卷
- **AND** 该配置中的登录令牌密钥与台账密文密钥为随机值而非任何内置缺省常量
- **AND** 容器随后以该配置正常启动

#### Scenario: 重启不轮换密钥

- **WHEN** 数据卷中已存在 master 配置，容器再次启动
- **THEN** 引导步骤不修改该配置，密钥与首次生成时一致
- **AND** 操作员此前的登录态与台账中的接入密钥密文仍然可用

#### Scenario: 引导输出不含密钥明文

- **WHEN** 容器首启执行引导
- **THEN** 容器日志中不出现 master 私有密钥的明文
- **AND** 引导失败时容器 MUST NOT 继续启动 master，且 MUST 输出可读的失败原因

#### Scenario: 既有部署升级后需要重新添加节点

- **WHEN** 操作员从旧版本升级到一个没有生成过 master 配置的既有数据卷
- **THEN** master 首启生成新的台账密文密钥，旧台账中已加密的接入密钥无法解密
- **AND** 操作员需要按 worker 终端输出的接入密钥重新添加节点

### Requirement: 编排不注入部署级共享令牌且各节点持有独立接入密钥

容器编排 MUST NOT 注入任何需要六个进程逐字节对齐的部署级共享令牌，也 MUST NOT 提供承载这类令牌的环境变量——进程间通讯只有一种凭据：每个节点自己的 16 位接入密钥，由节点首启时自行生成并落在本地 `key.txt`，master 在前端添加节点时按 IP、端口与该密钥登记。编排 MUST NOT 把某个节点的接入密钥分发或共享给其它节点。

#### Scenario: 默认编排下各节点密钥互不相同

- **WHEN** 操作员按默认编排启动六个服务
- **THEN** 每个 worker 的接入密钥由该节点自行生成，六个节点互不相同
- **AND** master 与 worker 之间、worker 与 worker 之间的内部调用鉴权各自按对方节点的密钥正常通过

#### Scenario: 编排文件不含共享令牌锚点

- **WHEN** 操作员检查编排文件与环境变量模板
- **THEN** 其中不存在承载部署级共享令牌的环境变量，也不存在向进程传递该令牌的命令行参数

### Requirement: 仓库与发版包不携带可用的 master 配置

仓库 MUST NOT 包含可用的 master 配置文件（含真实密钥）。仓库只允许保留密钥留空的占位模板（`Config/config.json.example`）。**发版包 MAY 包含 `config.json`，但它 MUST 是不含任何密钥的模板**（`session_key` 与 `secure_key` 为空字符串），MUST NOT 含 `admin_bootstrap.txt` 或任何数据库文件。直接以该模板启动 master（不经离线引导）MUST 仍被拒绝。

首次启动时，容器入口与发版包 master 的 systemd 单元 MUST 在启动 master 前执行一次 `--init`（单元以 `ExecStartPre=` 承担）：配置不存在时生成一份完整配置；配置存在但两个密钥为空时 MUST 用密码学随机源补齐为 16 位并写回；密钥非空时 MUST 保持原值不变（幂等，不轮换）。补齐与生成的密钥 MUST 逐部署不同，文件权限 MUST 为 `0600`；加载存量配置时若组或其他用户可读，MUST 收紧为 `0600`，无法收紧时 MUST 拒绝启动。

#### Scenario: 从仓库直接启动 master

- **WHEN** 操作员在未执行 `--init` 的仓库里启动 master
- **THEN** master 以非 0 退出并提示配置文件不存在或需要引导
- **AND** 启动过程 MUST NOT 生成任何带固定密钥的配置文件

#### Scenario: 用占位模板启动 master

- **WHEN** 操作员把 `Config/config.json.example`（或发版包里的 `config.json` 模板）复制为运行配置后**直接启动** master
- **THEN** master 以非 0 退出，指出 `session_key` / `secure_key` 必须为 16 位
- **AND** 占位模板 MUST NOT 包含任何可用密钥

#### Scenario: 裸机发版包首启生成配置

- **WHEN** 操作员把发版包的 master 包解包到两台机器并分别通过 systemd 单元启动 master
- **THEN** 每台机器在启动 master 前各补齐一份 `config.json`（`0600`）
- **AND** 两份配置的 `session_key` 与 `secure_key` 互不相同且均为 16 位随机值
- **AND** 用一份部署的 `secure_key` MUST NOT 解开另一份部署 `master.db` 中的口令密文

#### Scenario: 发版包内容不含运行时密钥

- **WHEN** 操作员解开交付目录里的任一 zip
- **THEN** 包内 MUST NOT 出现 `admin_bootstrap.txt`、`*.db`、`*.db-wal`、`*.db-shm` 或 `key.txt`
- **AND** 包内 `config.json` 的密钥字段为空字符串

#### Scenario: 补齐是幂等的

- **WHEN** 操作员对已有完整密钥的配置再次执行 `--init`（含经 systemd 单元的 `ExecStartPre=` 反复启动 master）
- **THEN** 两个密钥保持原值
- **AND** 既有登录态与台账中的接入密钥密文仍然可用

#### Scenario: 存量部署的宽松配置权限被收紧

- **WHEN** 操作员用旧版发版包留下的 `0644` 配置文件启动新 master
- **THEN** master 启动时把该文件收紧为 `0600`
- **AND** 无法收紧时 master 以非 0 退出，不带着其他用户可读的密钥继续运行

### Requirement: 编排以通用覆盖参数注入部署相关字段

容器编排 MUST NOT 再依赖针对单个配置字段的命令行参数来表达部署相关取值（如对外地址、gRPC 拨号地址、操作员面与数据面地址、存储根目录、反弹端口、转发端口区间）。编排 MUST 改用通用覆盖参数 `--set <JSON路径>=<值>` 注入这些字段；被注入的字段 MUST 写入该节点数据卷内的 `config.json`，使配置文件始终是该节点配置的唯一来源。

#### Scenario: 编排注入对外地址与拨号地址

- **WHEN** 操作员按默认编排启动六个服务并设置了 `XT_PUBLIC_HOST`
- **THEN** 监听器节点配置中的对外地址 MUST 为 `<XT_PUBLIC_HOST>:27001`
- **AND** 该节点的 gRPC 拨号地址 MUST 为编排内的服务名与端口
- **AND** 这些值 MUST 落在该节点数据卷内的配置文件中

#### Scenario: 编排不再使用单项覆盖参数

- **WHEN** 操作员检查容器编排文件
- **THEN** 其中 MUST NOT 出现针对单个配置字段的覆盖参数
- **AND** 部署相关取值 MUST 只经通用覆盖参数注入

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

### Requirement: 节点服务由 systemd 单元托管

裸机部署的六个进程 MUST 由 systemd 单元托管，MUST NOT 依赖任何自管看门狗脚本（轮询 `pgrep` 后重拉进程一类的自启动循环）。

单元内容 MUST 入库到仓库（`deploy/systemd/`）并随各节点的交付包分发，成为单元内容的唯一来源；目标机上的单元 MUST 由交付包内的单元安装器渲染生成并写入 `/etc/systemd/system/<单元名>.service`。

单元 MUST 以该节点的运行目录为 `WorkingDirectory=`，使配置中的相对路径（数据库、存储根、证书目录、模板树）继续落在该目录一层；配置路径 MUST 以绝对路径出现在 `ExecStart=` 里。

单元 MUST 声明 `Restart=always` 与 `RestartSec=`，使进程异常退出后被 systemd 拉起；MUST 以 `SIGTERM` 停止并给出足够的停止超时（六个进程都监听 `SIGTERM` 并优雅退出）。

单元 MUST NOT 把任何密钥材料写进日志或 journal。监听器节点 MUST 在单元里带上编译工具链的 `GOROOT`/`GOPATH`/`GOCACHE`/`PATH`——systemd 单元没有 `HOME`，缺失时 `go build` 会以 `GOCACHE is not defined` 直接失败。

安装器 MUST 是幂等的：重复执行只覆盖单元并重启服务，MUST NOT 重建配置、接入密钥或数据。

目标机没有 systemd，或安装身份不是 root（写 `/etc/systemd/system` 需要 root）时，安装 MUST 明确失败并说明原因，MUST NOT 回退到自管进程或看护循环。

#### Scenario: 单元随节点包分发且入库

- **WHEN** 操作员解开任一节点交付包
- **THEN** 包内含该节点的 systemd 单元模板与单元安装器
- **AND** 该单元模板与仓库里 `deploy/systemd/` 下的同名文件一致

#### Scenario: 单元的工作目录指向节点运行目录

- **WHEN** 操作员在目标机上安装该节点的单元
- **THEN** 单元的 `WorkingDirectory=` 是该节点的运行目录
- **AND** 单元的 `ExecStart=` 指向该目录内的二进制并以该目录内的 `config.json` 为配置

#### Scenario: 进程退出后由 systemd 拉起

- **WHEN** 节点进程被强制结束
- **THEN** systemd 在配置的间隔后重新拉起该进程
- **AND** 该节点的配置、接入密钥与数据不受影响

#### Scenario: 单元不把密钥写进日志

- **WHEN** 节点以单元方式启动并完成首次配置引导
- **THEN** 单元的输出日志与 journal 中 MUST NOT 出现节点的接入密钥或其它密钥材料

#### Scenario: 无 systemd 环境明确失败

- **WHEN** 目标机没有 systemd，或安装身份不是 root
- **THEN** 安装以可读原因失败并说明 systemd 是节点服务的唯一托管方式
- **AND** 目标机 MUST NOT 留下自管进程或看护脚本

#### Scenario: 重复安装保持节点身份

- **WHEN** 操作员对同一安装目录重复执行单元安装
- **THEN** 单元被覆盖安装并重启，既有配置、接入密钥与数据保持不变
