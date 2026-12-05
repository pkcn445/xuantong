# Spec Delta

## Purpose

定义 master 编排 0xA8 插件加载的行为：操作员显式选择文件管理节点、下发前完成全部前置校验、确认插件对象存在、以单次凭据绑定取件，并留下可追溯的审计记录；不改变 0xA8 五段内容格式与后门取件路径。

## ADDED Requirements

### Requirement: 插件加载必须显式指定文件管理节点

master MUST 要求每次插件加载请求携带文件管理节点名；请求体字段为 `fileworker`，查询串 `fileworker` 仅作为旧控制台的兼容回落。两者都为空时 master MUST 返回「请先选择文件管理节点」并 MUST NOT 回落到台账中最早添加的文件节点。

master MUST 校验所选节点已添加、类别为 `file`、`features` 含 `cred_handshake_v1`、`meta_json.public_addr_beacon` 非空；任一条件不满足 MUST 返回明确错误并 MUST NOT 继续编排。

#### Scenario: 未选择文件节点

- **WHEN** 加载请求既无请求体 `fileworker` 也无查询串 `fileworker`
- **THEN** master MUST 返回可读错误
- **AND** MUST NOT 查询插件元数据、MUST NOT 铸发凭据、MUST NOT 下发 0xA8

#### Scenario: 节点不是文件节点或能力不符

- **WHEN** 所选节点未添加、类别不是 `file`、未自述 `cred_handshake_v1`，或未上报数据面地址
- **THEN** master MUST 返回可读错误
- **AND** MUST NOT 下发 0xA8

### Requirement: 插件加载先校验后铸发凭据

master MUST 在向文件节点申请任何一次性凭据之前完成以下校验，且顺序固定为「节点 → 插件元数据 → 主机 → 参数包 → 对象存在 → 铸凭据 → 下发」：

- 目标主机存在且在线；
- `filetype=bof` 时主机 MUST 为 Windows 且 `cpu=amd64`；`filetype=elf` 时主机 MUST 为 Linux；
- 主机 `caps` MUST 含 `file_cred_v1`；
- 插件元数据 MUST 存在且属于所选节点；
- BOF 插件 MUST 能解析出合法 manifest，参数 MUST 能按 CS `bof_pack` 规则打包；非 BOF 插件参数 MUST 为字符串。

任一校验不通过时 master MUST 返回可读错误，MUST NOT 铸发凭据、MUST NOT 下发 0xA8。

#### Scenario: 参数非法不消耗凭据

- **WHEN** BOF 请求缺少必填参数、参数类型不符或参数值越界
- **THEN** master MUST 在校验阶段拒绝
- **AND** MUST NOT 向文件节点申请 PULL 凭据
- **AND** MUST NOT 下发 0xA8

#### Scenario: 主机离线

- **WHEN** 目标主机不在线
- **THEN** master MUST 返回「主机不在线」并 MUST NOT 下发任务

#### Scenario: 平台不符

- **WHEN** 对 Linux 主机加载 BOF，或对非 amd64 的 Windows 主机加载 BOF，或对非 Linux 主机加载 ELF
- **THEN** master MUST 拒绝并说明目标平台要求

### Requirement: 插件对象存在性确认与单次凭据

master MUST 在下发前向所选文件节点查询 `plugin` 分区中该插件对象的存在性；对象不存在或大小不大于 0 时 MUST 拒绝下发并提示重新上传加工插件。

确认通过后 master MUST 申请绑定该对象的 PULL 一次性凭据，凭据 TTL MUST 按目标主机心跳间隔放大并限制在 900–3600 秒；master MUST 把数据面地址、凭据、文件类型、执行方式与参数按 0xA8 五段格式下发，MUST NOT 把凭据、对象 key 或参数正文写入日志。

#### Scenario: 插件对象已被删除

- **WHEN** 插件元数据存在但对象已被清理
- **THEN** master MUST 返回可读错误
- **AND** MUST NOT 铸发凭据、MUST NOT 下发 0xA8

#### Scenario: 正常加载

- **WHEN** 节点、主机、manifest、参数与对象全部校验通过
- **THEN** master MUST 铸发绑定插件对象的单次 PULL 凭据
- **AND** 下发的 0xA8 内容 MUST 为 `数据面地址|凭据|文件类型|执行方式|参数`
- **AND** BOF 的第四段 MUST 为入口符号、第五段 MUST 为 base64(bof_pack 字节)

### Requirement: 插件加载审计包含所选节点

master MUST 在执行日志中记录插件加载动作，内容 MUST 至少包含插件标识与所选文件管理节点名；凭据、对象 key、参数正文与 base64 参数 MUST NOT 出现在执行日志、接口响应摘要或 MCP 审计参数中。

#### Scenario: 加载成功留痕

- **WHEN** 一次插件加载成功下发
- **THEN** 执行日志 MUST 出现「加载插件 `<pluginid>` @ `<文件节点>`」
- **AND** 该记录 MUST NOT 包含凭据或参数正文
