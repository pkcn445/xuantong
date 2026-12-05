# credential-store Specification

## Purpose
TBD - created by archiving change 2026-11-28-credential-store. Update Purpose after archive.

## Requirements

### Requirement: 凭据本的存储模型与加密

文件节点 MUST 在 `cred` 桶内维护平台级凭据本：一条凭据 = 一个桶内对象（AES-256-GCM 密文，hex(nonce‖ct)，对象 key 即凭据 id）+ 一行 `file_cred` 元数据（id、username、kind、remark、created_by、created_at、last_used_at、use_count）；`file_cred` 表 MUST NOT 存在任何明文秘密或密文列——密文只存在于桶内对象。加密密钥 MUST 由节点配置 `keys.cred_secret`（32 字节随机，首次正常启动生成、绝不轮换）经域分离派生（信息域 `xt-cred/v1/store-key`），与其它任何密钥域隔离；轮换或清空 `keys.cred_secret` 会使全部凭据不可解密，该后果 MUST 在节点文档声明。凭据记录 MUST NOT 离开所属文件节点（不同步、不复制到 master 或其他节点）；`--regen-key` MUST NOT 影响凭据本（`keys.cred_secret` 与接入密钥相互独立）。

#### Scenario: 落库与元数据均无明文

- **WHEN** 新增一条凭据
- **THEN** `file_cred` 表中该行 MUST 只含元数据字段，不含明文或密文
- **AND** `cred` 桶内该 id 对象的内容 MUST 为认证加密密文，日志与审计 MUST NOT 出现明文秘密；明文只允许出现在控制台显式明文查询接口的应答里

#### Scenario: 密钥域分离

- **WHEN** 用凭据本加密密钥尝试推导或验证任何其它域的密钥材料
- **THEN** MUST NOT 产生相同密钥（域分离参数不同）

#### Scenario: 重置接入密钥不影响凭据本

- **WHEN** 文件节点执行 `--regen-key` 重置接入密钥后重启
- **THEN** 凭据本条目 MUST 仍可解密与消费
- **AND** master 台账需按既有语义重新添加节点，但凭据资产不损失

### Requirement: 凭据类型与校验

凭据本 MUST 支持 `kind` 取值 `pw`（用户名+口令）、`hash`（哈希类凭据材料）、`sshkey`（SSH 私钥，多行 PEM）；kind 缺省为 `pw`。校验 MUST 宽松：secret 非空且不超过 64 KiB 即受理，MUST NOT 强制哈希长度或 PEM 结构（宽松以容纳多种凭据材料形态）。v1 的投递消费方 MUST 仅接受 `pw`：0xB8 凭据引用指向非 `pw` 条目时，master MUST 以业务失败拒绝并提示「该凭据类型暂不支持投递消费」，MUST NOT 下发任务。

#### Scenario: 录入 sshkey 凭据

- **WHEN** 操作员录入一条多行 PEM 的 `sshkey` 凭据
- **THEN** 文件节点受理并加密落桶，列表回显该条目的元数据
- **AND** 列表与日志 MUST NOT 回显私钥正文；私钥正文只允许经控制台的显式明文查询接口按需取回

#### Scenario: 引用非口令凭据投递被拒

- **WHEN** 0xB8 请求的凭据引用指向 `hash` 或 `sshkey` 条目
- **THEN** master MUST 以业务失败拒绝并给出可读原因
- **AND** MUST NOT 铸发投递凭据或下发 0xB8

### Requirement: cred 桶对数据面凭证一律拒绝

`cred` 桶 MUST NOT 开放任何数据面访问路径：`GrantTransfer`（被控端面）与 `GrantOperatorAccess`（操作员面）遇到目标分区为 `cred` 的申请 MUST 一律拒绝签发；被控端数据面 MUST NOT 存在能命中 `cred` 桶对象的拉取或推送路径。凭据本的唯一读写路径是 `FileWorkerService` 的凭据本可选方法（控制面 gRPC，单令牌鉴权）。

#### Scenario: 被控端凭证申请被拒

- **WHEN** 任意调用方向文件节点申请目标分区为 `cred` 的传输凭证
- **THEN** 文件节点 MUST 拒绝签发并返回可读错误
- **AND** 任何被控端数据面请求 MUST NOT 取到 `cred` 桶对象

#### Scenario: 操作员直连面拒绝 cred 桶

- **WHEN** 操作员经控制台或直连接口尝试对 `cred` 桶对象申请下载或上传凭证
- **THEN** master 预过滤与文件节点独立复核 MUST 双双拒绝
- **AND** 浏览器直连路径不存在可达 `cred` 桶的凭证形态

### Requirement: 控制台路由、权限与审计

master MUST 提供 `POST /api/v1/c2/cred/{list,get,put,del}`：list 需 `host:view`，get/put/del 需 `host:danger`；请求体 MUST 携带目标文件节点选择（模式对齐注入编排的显式选节点）。put/del MUST 写审计（动作 `cred_put` / `cred_del`，只记 id、username、节点名与操作人，MUST NOT 记明文或密文）；get MUST 写审计（动作 `cred_get`，只记 id、username、节点名与操作人，MUST NOT 记明文）。创建与替换凭据的响应 MUST 只回 id 与元数据。列表接口 MUST NOT 携带明文；明文 MUST 只经显式的按需查询接口提供——控制台路由 `get` 与 MCP 工具 `file.cred.get` 都一次只回一条，MUST 在该次应答后即失效（master MUST NOT 缓存、落库或写日志）。MCP 面除 `file.cred.get` 外的凭据本工具结果 MUST NOT 携带明文。

#### Scenario: 创建不回显

- **WHEN** 操作员新增凭据成功
- **THEN** 响应 MUST 只含 id 与元数据
- **AND** 列表接口与除 `file.cred.get` 外的 MCP 工具 MUST NOT 再携带该凭据的明文；明文只经显式明文查询接口按需取回

#### Scenario: 按需回显明文

- **WHEN** 具备 `host:danger` 的操作员请求显式明文查询接口并指定凭据 id
- **THEN** 接口 MUST 返回该条凭据的明文与元数据
- **AND** MUST 只返回这一条，MUST NOT 批量返回
- **AND** 审计 MUST 出现 `cred_get` 动作，内容只含 id、username、节点名，MUST NOT 含明文

#### Scenario: 缺权限不回显

- **WHEN** 不具备 `host:danger` 的账号请求显式明文查询接口
- **THEN** 接口 MUST 回权限不足（业务码 403）
- **AND** MUST NOT 触达文件节点

#### Scenario: 审计不含秘密

- **WHEN** 操作员新增或删除一条凭据
- **THEN** 执行日志 MUST 出现 `cred_put` / `cred_del` 动作，content 只含 id、用户名、节点名
- **AND** 明文与密文 MUST NOT 出现在任何持久化记录

### Requirement: 消费边界与降级

0xB8 编排 MUST 支持凭据引用形态：master 先向所选文件节点 `GetCredential` 取明文、在编排进程内存中拼装任务内容，MUST NOT 持久化明文；明文经 master→节点 gRPC 传输的边界与 `relay_key` 相同（管理网络必须受信）。每次 `GetCredential` MUST 在文件节点写系统日志（含凭据 id 与操作员）并更新 last_used_at 与 use_count。所选文件节点未自述 `cred_store_v1` 特征时，master MUST fail-closed 提示「文件节点未升级（探活后生效）」，MUST NOT 写台账离线原因、MUST NOT 改变节点在线状态。

#### Scenario: 引用消费内存态

- **WHEN** 0xB8 请求携带凭据引用（cred_ref）
- **THEN** master MUST 在编排进程内存中向所选文件节点解析并嵌入任务内容
- **AND** 任务落库与展示 MUST 按脱敏规则掩码该段

#### Scenario: 消费留痕与计数

- **WHEN** master 调用 `GetCredential` 解析凭据引用
- **THEN** 文件节点系统日志 MUST 记录读取事件（凭据 id 与操作员）
- **AND** 该条目的 use_count 递增、last_used_at 更新并在列表可见

#### Scenario: 明文回显复用读取通道

- **WHEN** 操作员经控制台显式明文查询接口取回凭据明文
- **THEN** master MUST 复用文件节点的 `GetCredential` 通道，MUST NOT 新增节点侧方法或旁路解密
- **AND** 该条目的 use_count 与 last_used_at MUST 同步更新，节点侧 MUST 记录这次读取（含凭据 id 与操作员）

#### Scenario: 旧文件节点降级

- **WHEN** master 向未实现凭据方法的文件节点调用凭据本操作
- **THEN** 节点 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示「文件节点未升级」，MUST NOT 写台账离线原因

### Requirement: 监听器凭据本退役

凭据本的持有方 MUST 唯一化为文件节点：`ListenerWorkerService` 的 `PutLateralCredential` / `ListLateralCredentials` / `GetLateralCredential` / `DelLateralCredential` 四个可选方法、SDK 可选接口 `LateralCredentialProvider`、特征 `lateral_cred_v1` 与 master 旧路由 `/c2/lateral/cred/{list,put,del}` MUST 移除；`lateral_credential` 表 MUST 退出监听器的启动迁移清单（存量数据留在库文件中不动，不迁移、不解读）。存量监听器凭据本条目 MUST 由操作员人工重录进文件节点凭据本（master 拿不到监听器密文，无法自动迁移）。

#### Scenario: 旧路由下线

- **WHEN** 升级后的 master 收到 `POST /api/v1/c2/lateral/cred/list`
- **THEN** 路由 MUST 不再存在（未匹配路由按既有行为处理）
- **AND** 控制台与 MCP MUST 不再出现以监听器为数据源的凭据本入口

#### Scenario: 监听器不再暴露凭据方法

- **WHEN** 升级后的监听器收到凭据本方法调用
- **THEN** gRPC 服务 MUST 不再注册该方法（方法不存在）
- **AND** 监听器能力清单与特征 MUST 不再包含 `lateral_cred_v1`
