# plugin-load Specification

## Purpose
定义 master 编排 0xA8 插件加载的行为：操作员显式选择文件管理节点、下发前完成全部前置校验、确认插件对象存在、以单次凭据绑定取件，并留下可追溯的审计记录；不改变 0xA8 五段内容格式与后门取件路径。

## Requirements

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
- `filetype=bof` 时主机 MUST 为 Windows 且 `cpu=amd64`；`filetype=elf` 时主机 MUST 为 Linux；`filetype=pe` 时主机 MUST 为 Windows、`cpu=amd64` 且 `caps` 含 `bof_pe_v1`；
- 主机 `caps` MUST 含 `file_cred_v1`；
- 插件元数据 MUST 存在且属于所选节点；
- BOF 与 PE 插件 MUST 能解析出合法 manifest，参数 MUST 能按 CS `bof_pack` 规则打包；非 BOF/PE 插件参数 MUST 为字符串。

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

- **WHEN** 对 Linux 主机加载 BOF，或对非 amd64 的 Windows 主机加载 BOF，或对非 Linux 主机加载 ELF，或对无 `bof_pe_v1` 能力 / 非 Windows amd64 的主机加载 PE
- **THEN** master MUST 拒绝并说明目标平台要求（PE 需重新编译部署后门时 MUST 如实提示）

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
- **AND** BOF 与 PE 的第四段 MUST 为入口符号/导出名、第五段 MUST 为 base64(bof_pack 字节)

### Requirement: 插件加载审计包含所选节点

master MUST 在执行日志中记录插件加载动作，内容 MUST 至少包含插件标识与所选文件管理节点名；凭据、对象 key、参数正文与 base64 参数 MUST NOT 出现在执行日志、接口响应摘要或 MCP 审计参数中。

#### Scenario: 加载成功留痕

- **WHEN** 一次插件加载成功下发
- **THEN** 执行日志 MUST 出现「加载插件 `<pluginid>` @ `<文件节点>`」
- **AND** 该记录 MUST NOT 包含凭据或参数正文

### Requirement: 插件声明架构必须与目标主机匹配

master MUST 在申请任何一次性凭据之前比对插件声明的架构与目标主机的架构：插件声明了架构且与目标主机不一致时 MUST 拒绝下发并说明插件架构与目标主机架构，MUST NOT 铸发凭据、MUST NOT 下发 0xA8。插件未声明架构时 master MUST 跳过该前置校验，由后端在执行前按插件真实字节校验，master MUST NOT 因此拒绝。

架构比对的取值 MUST 归一化到主机上报的架构口径（`x64`/`x86_64`/`amd64` 视为同一架构，`aarch64`/`arm64` 视为同一架构），MUST NOT 因声明写法不同而误判。

#### Scenario: 架构不符被拒绝

- **WHEN** 插件声明的架构与目标主机架构不一致
- **THEN** master MUST 拒绝下发并说明插件架构与目标主机架构
- **AND** MUST NOT 向文件节点申请 PULL 凭据
- **AND** MUST NOT 下发 0xA8

#### Scenario: 未声明架构时跳过前置校验

- **WHEN** 插件未声明架构
- **THEN** master MUST 继续按既有编排校验节点、主机与对象
- **AND** MUST NOT 因缺少声明而拒绝下发

#### Scenario: 声明写法不同但架构一致

- **WHEN** 插件声明 `x64` 或 `x86_64` 而目标主机架构为 `amd64`
- **THEN** master MUST 视为架构一致并继续编排

### Requirement: 插件清单与参数打包必须使用 SDK 的共享实现

master 与文件节点在插件链路上对 `config.json` 的解析、BOF/PE 清单的校验、CS `bof_pack` 参数打包与架构别名归一化 MUST 使用插件 SDK 提供的共享实现，主仓 MUST NOT 保留第二份实现。共享实现 MUST 与 SDK 对外暴露的同一份代码一致，插件作者 MUST 能用同一实现本地预览参数包字节。

#### Scenario: 平台侧只有一份实现

- **WHEN** 检查 master 的插件下发路径与文件节点的插件加工路径
- **THEN** 二者的清单解析、参数打包与架构归一化 MUST 调用 SDK 的共享实现
- **AND** 主仓 MUST NOT 存在等价的第二份实现

#### Scenario: 作者预览与平台下发一致

- **WHEN** 插件作者用 SDK 预览一组 BOF 参数的打包字节
- **THEN** 该字节 MUST 与 master 对同一组参数打包后写入 0xA8 第五段的内容一致
- **AND** 两端 MUST NOT 因各自维护实现而漂移

### Requirement: 插件治理编排 0xAB

master MUST 提供插件治理编排：`POST /api/v1/c2/plugin/list`（权限 `host:view`）与 `POST /api/v1/c2/plugin/kill`（权限 `host:danger`），请求体携带 `id`（主机标识），kill 额外携带 `plugin`（十进制插件编号）。

编排口径与既有任务类接口一致：master MUST 校验目标主机存在且在线、主机 `caps` 含 `plugin_ctl_v1`（fail-closed：缺失即返回「需重新编译部署后门」类可读错误且 MUST NOT 下发），kill 的插件编号 MUST 为正十进制数；通过后经主机归属监听器 `SendCommand` 下发 0xAB（list 内容 `list`，kill 内容 `kill|<编号>`），接口 MUST 以受理语义即回（携带本次任务标识 `task_id`），MUST NOT 阻塞等待后门执行。主机离线 MUST 拒绝并返回可读原因。

结果回流 MUST 复用任务日志通道：0xAB 的任务结果（list 为 JSON、kill 为人读文案）由前端与 MCP 凭任务日志读取，master MUST NOT 为 0xAB 新建带外回报通道或缓存表。任务内容无凭据，摘要与任务日志 MUST 原样回显。

审计：`plugin/list` 为只读语义 MUST NOT 写执行日志（对齐进程列表）；`plugin/kill` MUST 写执行日志，动作 `plugin_kill`，内容至少包含主机标识与插件编号，MUST NOT 包含凭据类字段（0xAB 内容本身无凭据）。MCP 工具与前端面板的暴露归 `mcp-service` 与 `console-webui` 能力。

#### Scenario: 列出运行中插件受理即回

- **WHEN** 持有 `host:view` 的操作员对一台在线且 `caps` 含 `plugin_ctl_v1` 的主机调用 `/c2/plugin/list`
- **THEN** master 下发内容为 `list` 的 0xAB 任务并即回受理与 `task_id`
- **AND** 前端凭任务日志读取到该任务的 JSON 结果

#### Scenario: 无能力的旧后门被拒绝

- **WHEN** 目标主机 `caps` 不含 `plugin_ctl_v1`
- **THEN** master MUST 返回可读错误且 MUST NOT 下发 0xAB
- **AND** 该错误 MUST 提示需重新编译部署后门

#### Scenario: 终止插件留痕

- **WHEN** 持有 `host:danger` 的操作员调用 `/c2/plugin/kill {id, plugin:3}`
- **THEN** master 校验通过后下发内容为 `kill|3` 的 0xAB 任务并即回受理
- **AND** 执行日志 MUST 出现动作 `plugin_kill` 的记录，含主机标识与插件编号 3

#### Scenario: 编号非法被拒绝

- **WHEN** kill 请求的 `plugin` 不是正十进制数（空、负数、含非数字字符）
- **THEN** master MUST 返回可读错误且 MUST NOT 下发任务
