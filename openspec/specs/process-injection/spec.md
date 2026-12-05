# process-injection Specification

## Purpose

定义 Windows 后门的分段 Shellcode 进程注入：产物台账、数据面解析、能力门禁与审计脱敏，使注入可追踪、可授权、可拒绝。

## Requirements

### Requirement: 进程注入的能力门禁与旧后门降级

master MUST 只向在线、`OsType=Windows`、`Cpu=amd64` 且 Hostinfo `caps` 含 `proc_inject_v1` 的主机下发 0xB4。无该能力的旧后门 MUST 得到明确错误并提示重新生成后门，MUST NOT 收到永久 pending 的 0xB4 任务。注入入口 MUST 由进程浏览器承载（界面要求见 console-webui 与 process-browser 能力）；0xB4 的产物解析、数据面授权、摘要校验与日志脱敏 MUST 保持不变。master MUST 在下发前校验目标 PID：MUST 为正整数、MUST NOT 等于后门自身 PID、Windows 主机 MUST 拒绝 PID 0 与 4，最近进程快照非空时该 PID MUST 存在于快照中。旧 0xA3 的兼容注入路径 MUST NOT 保留——0xA3 的语义已改为进程克隆（见「进程克隆的能力门禁与产物解析」）。

注入请求 MUST 携带操作员选定的文件管理节点名；master MUST 校验该节点已添加、类别为 file、自述 features 含凭据握手能力，且其台账 `meta_json` 的数据面路由条数足够取到 HTTP 拉取路由；任一条件不满足 MUST 返回明确错误并 MUST NOT 受理本次注入。所选节点与目标主机之间 MUST 通过凭据握手能力互校（MUST NOT 在能力不匹配时下发必然失败的任务）。

#### Scenario: 旧后门不支持分段注入

- **WHEN** 操作员对一台未上报 `proc_inject_v1` 的主机发起注入
- **THEN** master MUST 拒绝下发 0xB4 并提示该主机后门版本过旧
- **AND** MUST NOT 以 0xA3 代替注入下发

#### Scenario: Linux 主机拒绝注入

- **WHEN** 操作员对 Linux 主机发起注入
- **THEN** master MUST 拒绝并说明仅支持 Windows x64

#### Scenario: 从进程浏览器发起注入

- **WHEN** 管理员在进程浏览器中对一台在线 Windows x64 且具备 `proc_inject_v1` 的主机选择一个 PID 执行注入
- **THEN** 前端 MUST 先让管理员选定文件管理节点，再调用 `/api/v1/c2/inject`
- **AND** 后续 0xB4 编排、授权与脱敏 MUST 与本变更前一致

#### Scenario: 进程浏览器隐藏注入入口

- **WHEN** 主机不满足 admin、在线、Windows、amd64 或 `proc_inject_v1` 中的任一条件
- **THEN** 进程浏览器的注入动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 下发 0xB4

#### Scenario: 未选定文件管理节点

- **WHEN** 注入请求未携带文件管理节点名，或该节点未添加、不是文件节点、自述不支持凭据握手、数据面路由不足
- **THEN** master MUST 返回明确错误并说明原因
- **AND** MUST NOT 受理本次注入，MUST NOT 下发 0xB4

### Requirement: 进程注入的执行日志脱敏

0xB4 任务的路由、一次性 token 与载荷摘要 MUST NOT 出现在返回给前端的任务摘要或执行日志中；任务内容回显 MUST 只保留 PID。0xA3 任务的路由、一次性 token 与载荷摘要 MUST 同样被脱敏，任务内容回显 MUST 只保留 PID。后门回报的错误消息 MUST NOT 包含这些字段。

master 记录的注入编排结果（异步准备阶段的终态）MUST NOT 包含路由、一次性 token 与载荷摘要；其内容 MUST 只描述目标 PID、所选文件节点与结果或失败原因。审计记录 MUST 能标识本次注入选择的文件管理节点，以便追溯落点。

#### Scenario: 主机详情日志

- **WHEN** 前端读取包含 0xB4 的任务日志
- **THEN** 摘要 MUST 显示「注入 Shellcode」与 PID
- **AND** 原始任务内容 MUST NOT 包含路由、token 或 sha256

#### Scenario: 克隆任务日志

- **WHEN** 前端读取包含 0xA3 的任务日志
- **THEN** 摘要 MUST 显示「进程克隆」与 PID
- **AND** 原始任务内容 MUST NOT 包含路由、token 或 sha256

#### Scenario: 后门回报失败

- **WHEN** 后门拉取或校验失败并回报结果
- **THEN** 结果文本 MUST 只描述失败原因，MUST NOT 回显 token/路由/sha256

#### Scenario: 异步准备阶段失败

- **WHEN** 注入的异步准备阶段失败并写入执行日志
- **THEN** 该记录 MUST 包含目标 PID、所选文件节点与可读的失败原因
- **AND** MUST NOT 包含路由、一次性 token 与载荷摘要

### Requirement: 通用生成路径按 artifact_role 登记产物台账

master MUST 在通用 `GeneratePayload` 成功且响应 `artifact_role` 非空时登记一条 `payload_artifact`，记录监听器、文件节点、产物类型、`shellcode_object_key` 作为对象 key、文件名、字节数、SHA256、生成人与时间。`artifact_role` 为空时 MUST NOT 登记可注入台账；role 非空但常驻 key 或 SHA256 缺失/非法时 MUST NOT 登记。该台账仅服务「后门生成器」流程：注入与进程克隆 MUST NOT 从台账取用历史产物作为载荷。

#### Scenario: 通用生成 Windows shellcode 后登记

- **WHEN** master 通过通用生成成功获得 `artifact_role=windows` 的 shellcode
- **THEN** 台账写入以 `shellcode_object_key` 为对象 key 的 `windows` 记录

#### Scenario: 通用生成 stager 后登记

- **WHEN** master 通过通用生成成功获得 `artifact_role=stager` 的加载器
- **THEN** 台账写入以 `stager` 常驻 key 为对象 key 的 `stager` 记录

#### Scenario: 可注入元信息缺失

- **WHEN** 通用生成响应声明 `artifact_role` 但缺少 `shellcode_object_key` 或 SHA256
- **THEN** master MUST NOT 写入可注入台账

#### Scenario: 注入流程不写台账

- **WHEN** 注入流程现场生成载荷
- **THEN** master MUST NOT 为本次注入写入 `payload_artifact`
- **AND** 该产物的可追溯性 MUST 由 trojan 分区的后门产物元数据承担

### Requirement: 进程克隆的能力门禁与产物解析

master MUST 只向在线、`OsType=Windows`、`Cpu=amd64` 且 Hostinfo `caps` 含 `proc_clone_v1` 的主机下发 0xA3；无该能力的旧后门 MUST 得到明确错误并提示重新生成后门，MUST NOT 收到永久 pending 的 0xA3 任务。master MUST 复用注入的产物解析与数据面授权骨架：由操作员在请求中指定文件管理节点 → master 校验该节点可用 → 在主机所属监听器上现场生成 windows 载荷并推送到该节点 → 确认产物对象存在 → 从该节点的 `meta_json` 取出 HTTP 拉取路由 → 申请绑定该产物的 PULL 凭证，并把数据面地址、路由、凭证、克隆模板 PID 与摘要写入 0xA3 任务内容；字节流 MUST NOT 经过 master。克隆 MUST 要求 `host:danger` 权限点并写入执行日志（动作 `clone_process`）；日志、任务摘要与 MCP 审批记录 MUST NOT 包含路由、一次性 token 与载荷摘要。

#### Scenario: 成功编排克隆

- **WHEN** 操作员对一台在线 Windows x64 且具备 `proc_clone_v1` 的主机发起进程克隆
- **THEN** master MUST 按请求指定的文件节点现场生成产物、确认产物存在、取该节点的 HTTP 拉取路由并申请 PULL 凭证
- **AND** 下发的 0xA3 内容 MUST 为 `数据面地址|HTTP拉取路由|临时拉取凭据|PID|载荷sha256`
- **AND** 第 4 段 PID MUST 为克隆模板的来源进程
- **AND** 凭证 MUST 单次使用并在 TTL 后失效

#### Scenario: 旧后门不具备克隆能力

- **WHEN** 操作员对一台未上报 `proc_clone_v1` 的主机发起进程克隆
- **THEN** master MUST 拒绝下发 0xA3 并提示该主机后门版本过旧
- **AND** MUST NOT 下发任何 0xA3 任务

#### Scenario: 拒绝非法克隆模板 PID

- **WHEN** 请求的 PID 不是正整数、等于后门自身 PID、为 Windows 的 0 或 4，或最近一次进程快照非空而该 PID 不在快照中
- **THEN** master MUST 拒绝并返回明确错误
- **AND** MUST NOT 下发 0xA3

#### Scenario: 克隆的审计留痕

- **WHEN** 进程克隆编排成功下发
- **THEN** 执行日志 MUST 新增一条 `clone_process` 记录，含操作人、主机与 PID
- **AND** 该记录 MUST NOT 包含路由、一次性 token 或载荷摘要

### Requirement: 注入载荷现场生成

master MUST 在编排进程注入或进程克隆时，于主机所属监听器上**为本次请求现场生成**一份 windows 载荷，并推送到请求指定的文件管理节点；MUST NOT 取用历史产物或产物台账中的既有记录作为本次注入的载荷。现场生成 MUST 使用监听器当前的 profile、编译选项与工具链，使注入出的载荷与监听器当下形态一致。

现场生成的产物 MUST 同时写入所选文件节点的后门产物分区并登记后门产物元数据（含本次构建专属的载荷标识），作为该次注入的可追溯依据。生成响应 MUST 携带非空 SHA256 与字节数；摘要缺失时 master MUST 拒绝下发。

注入产物 MUST 落在所选文件节点的**中转分区**下的**本次请求独立对象 key**（不得复用常驻对象 key，不得覆盖同一文件节点上其它请求或 stager 的常驻载荷）。

#### Scenario: 注入使用本次现场生成的产物

- **WHEN** 操作员对主机发起注入并指定了一个文件管理节点
- **THEN** master MUST 在该主机所属监听器上以该节点为目标文件节点生成 windows 载荷
- **AND** 该载荷 MUST NOT 来自产物台账中的历史记录

#### Scenario: 注入产物落中转分区独立 key

- **WHEN** 现场生成的载荷被推送到所选文件节点
- **THEN** 该载荷 MUST 写入中转分区下本次请求独立的对象 key
- **AND** MUST NOT 覆盖该节点上 shellcode 分区的常驻对象 key

#### Scenario: 载荷摘要缺失

- **WHEN** 现场生成的响应缺少 SHA256 或字节数
- **THEN** master MUST 拒绝下发注入指令
- **AND** MUST 记录可读的失败原因

#### Scenario: 产物对象不存在

- **WHEN** master 在下发前向所选文件节点确认产物对象时，对象不存在或大小与生成响应不符
- **THEN** master MUST 拒绝下发注入指令
- **AND** MUST 记录可读的失败原因

### Requirement: 进程注入按指定文件节点解析数据面

master MUST 从注入请求中取操作员指定的文件管理节点，从**该节点**的台账 `meta_json` 取 HTTP 拉取路由，并向**该节点**申请绑定本次注入产物的 PULL 一次性凭证，把该节点的数据面地址、拉取路由、凭证、目标 PID 与载荷摘要写入 0xB4 任务内容。凭证 MUST 单次使用并在 TTL 后失效。0xB4 的任务内容 MUST 保持 `数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256` 五段格式不变，后端 MUST 继续按任务给定的路由取回载荷并校验摘要后注入。字节流 MUST NOT 经过 master。

第 4 段 PID MUST 为被注入的目标进程；master MUST NOT 以目标进程的映像再启动同名进程来替代注入。

#### Scenario: 成功编排注入

- **WHEN** 操作员对一台在线 Windows x64 主机发起注入并指定了文件管理节点
- **THEN** master MUST 从该节点取 HTTP 拉取路由并申请绑定本次产物的 PULL 凭证
- **AND** 下发的 0xB4 内容 MUST 为 `数据面地址|HTTP拉取路由|临时拉取凭据|PID|载荷sha256`
- **AND** 凭证 MUST 单次使用并在 TTL 后失效
- **AND** 第 4 段 PID MUST 为被注入的目标进程

#### Scenario: 所选文件节点不可用

- **WHEN** 所选文件节点离线、不可达或其数据面未配置公开地址
- **THEN** master MUST 返回明确错误，MUST NOT 下发 0xB4

#### Scenario: 拒绝非法目标 PID

- **WHEN** 请求的 PID 不是正整数、等于后门自身 PID、为 Windows 的 0 或 4，或最近一次进程快照非空而该 PID 不在快照中
- **THEN** master MUST 拒绝并返回明确错误
- **AND** MUST NOT 下发 0xB4

### Requirement: 注入编排为异步受理

注入与进程克隆接口 MUST 在同步阶段完成全部前置校验（权限、主机在线与能力、目标 PID、所选文件节点可用性、双方凭据握手能力）后立即返回受理结果，MUST NOT 等待载荷编译完成。实际编排（铸发推送凭据 → 现场生成 → 确认产物存在 → 铸发 PULL 凭据 → 下发任务）MUST 在后台完成。

后台编排的终态 MUST 写入执行日志：成功 MUST 记录已下发，失败 MUST 记录可读的失败原因；两类记录 MUST NOT 包含数据面路由、一次性 token 与载荷摘要。准备阶段失败 MUST NOT 让目标主机收到任何注入或克隆任务。

#### Scenario: 校验通过即受理

- **WHEN** 注入请求的权限、主机、PID 与所选文件节点校验全部通过
- **THEN** 接口 MUST 立即返回受理结果，MUST NOT 等待载荷编译
- **AND** 编排 MUST 在后台继续完成

#### Scenario: 前置校验不通过不受理

- **WHEN** 权限、主机在线与能力、目标 PID 或所选文件节点的任一校验不通过
- **THEN** 接口 MUST 返回明确错误
- **AND** MUST NOT 启动后台编排，MUST NOT 下发任何任务

#### Scenario: 准备阶段失败被留痕

- **WHEN** 后台编排在生成、确认或下发任一环节失败
- **THEN** 执行日志 MUST 新增一条记录，含目标 PID、所选文件节点与可读的失败原因
- **AND** MUST NOT 包含路由、一次性 token 与载荷摘要
- **AND** 目标主机 MUST NOT 收到任何注入或克隆任务

### Requirement: 注入分发物落文件节点并与后门产物同一存放链路

监听器为进程注入或进程克隆现场生成的 windows 载荷，投放到文件管理节点的那一份副本 MUST 定义为**注入分发物**。分发物 MUST 落在所选文件节点的 temp 分区下的本次请求独立对象 key，MUST 与后门产物经同一条数据面推送链路写入文件节点，字节流 MUST NOT 经过 master。分发物 MUST NOT 落回 shellcode 分区的常驻对象 key，MUST NOT 覆盖同一节点上其它请求的分发物或 stager 的常驻载荷。分发物在文件节点上的失效与容量规则由对象存储能力规定。

#### Scenario: 分发物落在所选文件节点的独立 key

- **WHEN** 操作员指定某个文件管理节点发起注入或克隆
- **THEN** 分发物 MUST 写入该节点的 temp 分区下的本次请求独立对象 key
- **AND** 该对象 key MUST 以 `vb-inject-` 前缀开头

#### Scenario: 分发物与后门产物同一存放链路

- **WHEN** 监听器把现场生成的载荷推送到所选文件节点
- **THEN** 分发物 MUST 与后门产物一样经文件节点数据面写入该节点
- **AND** 字节流 MUST NOT 经过 master

#### Scenario: 分发物不占用常驻对象 key

- **WHEN** 注入或克隆的分发物写入所选文件节点
- **THEN** 该分发物 MUST NOT 写入 shellcode 分区的常驻对象 key
- **AND** MUST NOT 覆盖同一节点上 stager 的常驻载荷

### Requirement: 注入取件凭据的有效期不得长于分发物寿命

master 为注入或克隆铸发的 PULL 凭据，其有效期 MUST 不超过 **1800 秒**，且 MUST NOT 超过按主机心跳间隔推算的既有凭据窗口。凭据的失效 MUST 不晚于其绑定分发物的失效：MUST NOT 出现「凭据仍然有效但分发物已被清理」的错配窗口。被控端的取件窗口随分发物寿命一并关闭。

#### Scenario: 凭据有效期被钳制到上限

- **WHEN** 目标主机的心跳间隔推算出的凭据窗口超过 1800 秒
- **THEN** master MUST 按 1800 秒铸发该 PULL 凭据
- **AND** MUST NOT 按更大的窗口铸发

#### Scenario: 心跳较慢的主机不被放大窗口

- **WHEN** 目标主机的心跳间隔推算出的凭据窗口小于 1800 秒
- **THEN** master MUST 沿用既有窗口，不因分发物寿命而延长

#### Scenario: 凭据先于分发物失效

- **WHEN** 注入或克隆的下发完成，分发物与凭据同时存在
- **THEN** 凭据 MUST 不晚于分发物失效
- **AND** 凭据失效后 MUST NOT 留下任何可取走分发物的有效凭据

### Requirement: 分发物失效或被淘汰后取件必须明确报错

被控端凭注入或克隆的 PULL 凭据取件时，若目标分发物已被时效清理、被容量淘汰或此前已被取走，文件节点 MUST 返回可读的失败原因，MUST NOT 长时间挂起等待该对象出现。master MUST NOT 因此重铸凭据或重新编排本次注入与克隆；后门 MUST 回报可读的失败原因而非停留在等待态。

#### Scenario: 分发物已被时效清理

- **WHEN** 被控端在分发物已过 30 分钟时效后凭凭据取件
- **THEN** 文件节点 MUST 返回可读的失败原因
- **AND** MUST NOT 长时间挂起等待

#### Scenario: 分发物已被容量淘汰

- **WHEN** 被控端凭凭据取一个已被容量淘汰的分发物
- **THEN** 文件节点 MUST 返回可读的失败原因
- **AND** master MUST NOT 重铸凭据或重新编排本次注入

#### Scenario: 取件失败回报到任务结果

- **WHEN** 被控端取件失败并回报结果
- **THEN** 结果 MUST 描述失败原因
- **AND** MUST NOT 停留在等待态或永久 pending
