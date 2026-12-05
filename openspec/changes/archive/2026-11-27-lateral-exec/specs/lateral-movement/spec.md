# Spec Delta

## ADDED Requirements

### Requirement: 横向投递技术 psexec 与 ssh

`CreateLateralLinkReq.technique` 除 `manual` 外 MUST 支持 `psexec` 与 `ssh` 两种自动投递技术。平台矩阵 MUST 满足：`psexec` 仅允许 Windows 父级与 Windows 目标、且传输为 `smb`；`ssh` 仅允许 Linux 父级与 Linux 目标、且传输为 `tcp`。父级 MUST 已声明对应能力标识（`lateral_exec_psexec_v1` / `lateral_exec_ssh_v1`），master 与节点两侧 MUST 各自校验并在不符时以业务失败拒绝。跨平台混合投递（Windows 父级经 ssh 打 Linux 目标等）MUST NOT 在 v1 提供。

#### Scenario: 平台矩阵不符被拒

- **WHEN** 操作员对 Windows 父级创建 `technique=ssh` 的链路
- **THEN** master MUST 在预检阶段以业务失败拒绝并说明矩阵约束
- **AND** MUST NOT 编译叶子或下发任何任务

#### Scenario: 父级能力缺失被拒

- **WHEN** 父级 `caps` 不含 `lateral_exec_psexec_v1`，操作员请求 `technique=psexec`
- **THEN** master MUST 拒绝并提示需重新编译部署后门
- **AND** MUST NOT 下发 0xB8

### Requirement: 自动投递的叶子载荷二次推送

`technique` 不为 `manual` 时，监听器节点在把叶子载荷推送 `trojan` 桶的同时，MUST 把同一份字节以 `vb-lateral-<link_id>` 为对象 key 二次推送 `temp` 桶（master 铸发 temp 推送凭据），并在 `CreateLateralLinkRsp` 的 `temp_object_key` 字段返回。temp 对象沿用既有 temp 桶语义：被控端凭 PULL 凭据取走即删。master MUST 经 `GrantTransfer` 为该对象铸发 PULL 凭据用于 0xB8 内容，MUST NOT 改变任何桶的权限策略。

#### Scenario: temp 对象取走即删

- **WHEN** 父级按 0xB8 内容中的 PULL 凭据取走 `vb-lateral-<link_id>` 对象
- **THEN** 文件节点 MUST 删除该对象
- **AND** 后续同凭据再次拉取 MUST 失败

#### Scenario: 推送失败回滚

- **WHEN** temp 桶二次推送失败
- **THEN** 监听器节点 MUST 撤销该链路（与现有编译失败回滚一致）
- **AND** 响应 MUST 为业务失败并带可读原因

### Requirement: master 一键投递编排

`POST /api/v1/c2/lateral/exec`（权限 `host:danger`）MUST 按以下顺序编排：预检（父级在线、平台矩阵、能力标识、深度与链路上限、所选文件节点在线）→ 铸 trojan+temp 双推送凭据 → `CreateLateralLink`（带 technique 与 exec_options）→ 为 temp 对象铸 PULL 凭据 → 拼装 0xB8 并下发父级 → 同步返回「已受理」。接口 MUST NOT 同步等待投递完成。后台管线 MUST 轮询 0xB8 任务结果：成功且 `auto_start=true`（缺省真）时自动下发 0xB6；失败或超时 MUST 写审计终态，链路保持 pending 供重试或手工处理。

#### Scenario: 受理即返回

- **WHEN** 预检全部通过并下发 0xB8
- **THEN** 接口 MUST 立即返回受理结果（含 link_id 与产物元数据）
- **AND** MUST NOT 等待父级拉取或投递完成

#### Scenario: 投递成功自动启动

- **WHEN** 0xB8 结果为成功且请求 `auto_start` 未显式置否
- **THEN** 后台管线 MUST 自动下发 0xB6
- **AND** 审计 MUST 记录 `lateral_exec` 成功终态（含 link_id、技术、目标）

#### Scenario: 投递失败不连坐

- **WHEN** 0xB8 结果为失败或轮询超时
- **THEN** 后台管线 MUST 写失败审计且 MUST NOT 下发 0xB6
- **AND** 链路 MUST 保持 pending 状态

### Requirement: 目标侧执行与清理语义

父级执行 0xB8 时 MUST 先校验 sha256 再投递，MUST NOT 在结果正文回显口令、凭据或任务内容。`psexec` 技术 MUST 依次：建立目标 `ADMIN$` 会话（显式口令或当前模拟令牌）→ 写入载荷 → 创建服务 → 启动 → 按 `cleanup` 清理；任一步失败 MUST 逐级回滚（删服务、尽力删文件）并回报到达步骤与可读错误。`ssh` 技术 MUST 经口令认证连接目标、写入文件、赋执行位、以脱离会话的方式启动。`cleanup` 取值 `full`（缺省，删服务与尽力删文件）/ `service`（仅删服务）/ `none`；Windows 运行中的载荷文件受映像锁约束、`full` 对文件为尽力语义，该限制 MUST 在文档明示。

#### Scenario: 服务启动失败回滚

- **WHEN** `psexec` 服务创建成功但启动失败
- **THEN** 父级 MUST 删除该服务并尽力删除已写入的载荷文件
- **AND** 结果 MUST 回报失败步骤与 Win32/系统错误的可读文本

#### Scenario: 结果不泄露凭据

- **WHEN** 0xB8 以任意方式结束（成功或失败）
- **THEN** 任务结果正文 MUST NOT 含口令、PULL 凭据或 0xB8 原始内容
- **AND** MUST 含目标侧落点/服务名等可清理线索

#### Scenario: ssh 脱离会话启动

- **WHEN** `ssh` 技术写入载荷并启动
- **THEN** 叶子进程 MUST 在会话断开后继续运行
- **AND** 编译期声明 `SelfDelete` 的叶子 MUST 在启动时删除自身二进制
