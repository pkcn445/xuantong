# Spec Delta

## ADDED Requirements

### Requirement: 横向面板的投递方式与凭据本

主机详情「横向链路」面板 MUST 新增「投递方式」选择：`manual`（现状不变）/ `psexec` / `ssh`，选项按父级平台与 caps 过滤（Windows 父级且含 `lateral_exec_psexec_v1` 才出现 psexec；Linux 父级且含 `lateral_exec_ssh_v1` 才出现 ssh）。自动投递时 MUST 提供凭据输入（即用即弃，提示「不保存在任何位置」）或从所选监听节点的凭据本选取（节点未声明 `lateral_cred_v1` 时该入口降级为不可用并提示）；MUST 提供 cleanup 与 auto_start 选项。面板 MUST 内嵌「凭据本」管理子面板：按节点列出凭据元数据（id、用户名、备注、创建人、最近使用），支持新增（提交后不回显明文）与删除。

#### Scenario: 投递方式按能力过滤

- **WHEN** 父级为 Windows 且 caps 含 `lateral_exec_psexec_v1`
- **THEN** 投递方式下拉 MUST 出现 psexec 选项
- **AND** ssh 选项 MUST NOT 出现

#### Scenario: 凭据本降级提示

- **WHEN** 所选监听器节点未声明 `lateral_cred_v1`
- **THEN** 凭据本入口 MUST 显示不可用与「节点未升级」提示
- **AND** 即用即弃的内联凭据输入 MUST 仍可用

### Requirement: 投递与令牌任务的结果展示

0xB8 任务日志 MUST 显示脱敏后的摘要（技术、目标、落点/服务名、link_id、成败），凭据与 PULL 凭据段显示为 `***`；0xB9 任务日志显示子动作与目标（PID/用户名），口令段显示为 `***`。主机详情 MUST 为 Windows 父级提供令牌操作入口（steal 从进程浏览器选 PID、make 填凭据、revert、status），入口按 `token_ops_v1` 过滤。

#### Scenario: 0xB8 摘要可读

- **WHEN** 0xB8 任务完成并回看任务日志
- **THEN** 摘要 MUST 含技术、目标、link_id 与成败原因
- **AND** MUST NOT 出现口令或凭据原文
