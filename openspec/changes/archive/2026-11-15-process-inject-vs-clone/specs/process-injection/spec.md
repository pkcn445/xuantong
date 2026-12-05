# Spec Delta

## MODIFIED Requirements

### Requirement: 进程注入按监听器与产物解析数据面

master SHALL 在收到注入请求时先定位主机所属 http_bind_worker，再按该监听器从产物台账解析最新 `windows` 产物；MUST 从产物所在文件节点的台账 `meta_json` 取出 HTTP 拉取路由，向该节点申请绑定 `shellcode` 对象的 PULL 凭证，并把数据面地址、路由、凭证、PID 与摘要写入 0xB4 任务内容。字节流 MUST NOT 经过 master。0xB4 的语义 MUST 为「把载荷注入第 4 段 PID 对应的目标进程内」；master MUST NOT 以目标进程的映像再启动同名进程来替代注入。注入与进程克隆 MUST 共用同一套产物解析与数据面授权骨架（见「进程克隆的能力门禁与产物解析」）。

#### Scenario: 成功编排注入

- **WHEN** 操作员对一台在线 Windows x64 主机发起注入
- **THEN** master MUST 按主机所属监听器解析产物、取该文件节点的 HTTP 拉取路由并申请 shellcode PULL 凭证
- **AND** 下发的 0xB4 内容 MUST 为 `数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`
- **AND** 凭证 MUST 单次使用并在 TTL 后失效
- **AND** 第 4 段 PID MUST 为被注入的目标进程

#### Scenario: 文件节点不可达

- **WHEN** 产物所在文件节点离线或产物对象已被删除
- **THEN** master MUST 返回明确错误，MUST NOT 下发 0xB4

#### Scenario: 拒绝非法目标 PID

- **WHEN** 请求的 PID 不是正整数、等于后门自身 PID、为 Windows 的 0 或 4，或最近一次进程快照非空而该 PID 不在快照中
- **THEN** master MUST 拒绝并返回明确错误
- **AND** MUST NOT 下发 0xB4


### Requirement: 进程注入的能力门禁与旧后门降级

master MUST 只向在线、`OsType=Windows`、`Cpu=amd64` 且 Hostinfo `caps` 含 `proc_inject_v1` 的主机下发 0xB4。无该能力的旧后门 MUST 得到明确错误并提示重新生成后门，MUST NOT 收到永久 pending 的 0xB4 任务。注入入口 MUST 由进程浏览器承载（界面要求见 console-webui 与 process-browser 能力）；0xB4 的产物解析、数据面授权、摘要校验与日志脱敏 MUST 保持不变。master MUST 在下发前校验目标 PID：MUST 为正整数、MUST NOT 等于后门自身 PID、Windows 主机 MUST 拒绝 PID 0 与 4，最近进程快照非空时该 PID MUST 存在于快照中。旧 0xA3 的兼容注入路径 MUST NOT 保留——0xA3 的语义已改为进程克隆（见「进程克隆的能力门禁与产物解析」）。

#### Scenario: 旧后门不支持分段注入

- **WHEN** 操作员对一台未上报 `proc_inject_v1` 的主机发起注入
- **THEN** master MUST 拒绝下发 0xB4 并提示该主机后门版本过旧
- **AND** MUST NOT 以 0xA3 代替注入下发

#### Scenario: Linux 主机拒绝注入

- **WHEN** 操作员对 Linux 主机发起注入
- **THEN** master MUST 拒绝并说明仅支持 Windows x64

#### Scenario: 从进程浏览器发起注入

- **WHEN** 管理员在进程浏览器中对一台在线 Windows x64 且具备 `proc_inject_v1` 的主机选择一个 PID 执行注入
- **THEN** 前端 MUST 调用 `/api/v1/c2/inject`
- **AND** 后续 0xB4 编排、授权与脱敏 MUST 与本变更前一致

#### Scenario: 进程浏览器隐藏注入入口

- **WHEN** 主机不满足 admin、在线、Windows、amd64 或 `proc_inject_v1` 中的任一条件
- **THEN** 进程浏览器的注入动作 MUST 不可用并展示明确原因
- **AND** MUST NOT 下发 0xB4


### Requirement: 进程注入的执行日志脱敏

0xB4 任务的路由、一次性 token 与载荷摘要 MUST NOT 出现在返回给前端的任务摘要或执行日志中；任务内容回显 MUST 只保留 PID。0xA3 任务的路由、一次性 token 与载荷摘要 MUST 同样被脱敏，任务内容回显 MUST 只保留 PID。后门回报的错误消息 MUST NOT 包含这些字段。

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


## ADDED Requirements

### Requirement: 进程克隆的能力门禁与产物解析

master MUST 只向在线、`OsType=Windows`、`Cpu=amd64` 且 Hostinfo `caps` 含 `proc_clone_v1` 的主机下发 0xA3；无该能力的旧后门 MUST 得到明确错误并提示重新生成后门，MUST NOT 收到永久 pending 的 0xA3 任务。master MUST 复用注入的产物解析与数据面授权骨架：定位主机所属 http_bind_worker → 按该监听器取产物台账中最新 `windows` 产物 → 从文件节点的 `meta_json` 取出 HTTP 拉取路由 → 申请绑定 `shellcode` 对象的 PULL 凭证，并把数据面地址、路由、凭证、克隆模板 PID 与摘要写入 0xA3 任务内容；字节流 MUST NOT 经过 master。克隆 MUST 要求 `host:danger` 权限点并写入执行日志（动作 `clone_process`）；日志、任务摘要与 MCP 审批记录 MUST NOT 包含路由、一次性 token 与载荷摘要。

#### Scenario: 成功编排克隆

- **WHEN** 操作员对一台在线 Windows x64 且具备 `proc_clone_v1` 的主机发起进程克隆
- **THEN** master MUST 按主机所属监听器解析产物、取该文件节点的 HTTP 拉取路由并申请 shellcode PULL 凭证
- **AND** 下发的 0xA3 内容 MUST 为 `数据面地址|HTTP拉取路由|一次性token|PID|载荷sha256`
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
