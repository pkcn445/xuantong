# Spec Delta

## Purpose

定义 Windows 后门的分段 Shellcode 进程注入：产物台账、数据面解析、能力门禁与审计脱敏，使注入可追踪、可授权、可拒绝。

## ADDED Requirements

### Requirement: 分段载荷产物台账

master SHALL 在每次 shellcode 生成成功后记录一条 `payload_artifact`，包含监听器名、文件节点名、产物类型、对象 key、文件名、字节数、SHA256、生成人与生成时间。产物类型为 `windows` 的记录 MUST 以监听器为维度取最新一条作为注入载荷；`sha256` 为空的记录 MUST NOT 用于注入。

#### Scenario: 生成成功后登记产物

- **WHEN** master 编排 http_bind_worker 成功生成 `windows` Shellcode 并推送到文件节点
- **THEN** master MUST 写入一条 `payload_artifact`，记录监听器、文件节点、对象 key、字节数与 SHA256
- **AND** 写台账失败 MUST 只记录日志并继续返回生成结果与下载凭证

#### Scenario: 注入选取最新产物

- **WHEN** 同一监听器先后生成两次 `windows` Shellcode
- **THEN** 注入解析 MUST 使用后一次生成的记录
- **AND** 前一条记录 MAY 保留用于审计，但 MUST NOT 被自动选中

#### Scenario: 产物缺少摘要

- **WHEN** 最新 `windows` 记录的 `sha256` 为空（旧 http_bind_worker 未返回摘要）
- **THEN** master MUST 拒绝注入并提示重新生成 Windows Shellcode

### Requirement: 进程注入按监听器与产物解析数据面

master SHALL 在收到注入请求时先定位主机所属 http_bind_worker，再按该监听器从产物台账解析最新 `windows` 产物；MUST 从产物所在文件节点的台账 `meta_json` 取出 HTTP 拉取路由，向该节点申请绑定 `shellcode` 对象的 PULL 凭证，并把数据面地址、路由、凭证、PID 与摘要写入 0xB4 任务内容。字节流 MUST NOT 经过 master。

#### Scenario: 成功编排注入

- **WHEN** 操作员对一台在线 Windows x64 主机发起注入
- **THEN** master MUST 按主机所属监听器解析产物、取该文件节点的 HTTP 拉取路由并申请 shellcode PULL 凭证
- **AND** 下发的 0xB4 内容 MUST 为 `数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`
- **AND** 凭证 MUST 单次使用并在 TTL 后失效

#### Scenario: 文件节点不可达

- **WHEN** 产物所在文件节点离线或产物对象已被删除
- **THEN** master MUST 返回明确错误，MUST NOT 下发 0xB4

### Requirement: 进程注入的能力门禁与旧后门降级

master MUST 只向在线、`OsType=Windows`、`Cpu=amd64` 且 Hostinfo `caps` 含 `proc_inject_v1` 的主机下发 0xB4。无该能力的旧后门 MUST 得到明确错误并提示重新生成后门，MUST NOT 收到永久 pending 的 0xB4 任务；旧 0xA3 注入接口 MUST 继续保留作为兼容路径。

#### Scenario: 旧后门不支持分段注入

- **WHEN** 操作员对一台未上报 `proc_inject_v1` 的主机发起注入
- **THEN** master MUST 拒绝下发 0xB4 并提示该主机后门版本过旧
- **AND** 旧 `/c2/fakeproc`（0xA3）MAY 继续使用

#### Scenario: Linux 主机拒绝注入

- **WHEN** 操作员对 Linux 主机发起注入
- **THEN** master MUST 拒绝并说明仅支持 Windows x64

### Requirement: 进程注入的执行日志脱敏

0xB4 任务的路由、一次性 token 与载荷摘要 MUST NOT 出现在返回给前端的任务摘要或执行日志中；任务内容回显 MUST 只保留 PID。后门回报的错误消息 MUST NOT 包含这些字段。

#### Scenario: 主机详情日志

- **WHEN** 前端读取包含 0xB4 的任务日志
- **THEN** 摘要 MUST 显示「注入 Shellcode」与 PID
- **AND** 原始任务内容 MUST NOT 包含路由、token 或 sha256

#### Scenario: 后门回报失败

- **WHEN** 后门拉取或校验失败并回报结果
- **THEN** 结果文本 MUST 只描述失败原因，MUST NOT 回显 token/路由/sha256
