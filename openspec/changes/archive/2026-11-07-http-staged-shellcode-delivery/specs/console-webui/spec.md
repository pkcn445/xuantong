# Spec Delta

## ADDED Requirements

### Requirement: 主机详情提供 Shellcode 进程注入入口

主机详情页 MUST 为管理员提供「注入 Shellcode」入口：打开后 MUST 展示该主机的进程列表（有缓存直接展示，无缓存时下发 0xA2 并提示等待刷新），支持选择或输入 PID 后调用 `/api/v1/c2/inject`。无可用产物、主机离线、非 Windows x64 或后门能力不足时 MUST 展示明确错误，MUST NOT 静默失败。

#### Scenario: 选择进程并注入

- **WHEN** 管理员在 Windows x64 在线主机详情打开注入入口并选择一个 PID
- **THEN** 页面 MUST 调用 `/c2/inject` 下发 0xB4
- **AND** 成功后 MUST 刷新主机执行日志

#### Scenario: 尚无可用产物

- **WHEN** 主机所属监听器尚未生成 Windows Shellcode 或产物缺少摘要
- **THEN** 页面 MUST 展示「请先为该监听器生成 Windows Shellcode」一类的明确错误
- **AND** MUST NOT 显示任务已下发

#### Scenario: 旧后门不具备注入能力

- **WHEN** 目标主机未上报 `proc_inject_v1`
- **THEN** 页面 MUST 展示后门版本过旧的明确错误
- **AND** MUST NOT 让操作员误以为任务在等待执行

### Requirement: 任务日志隐藏分段投递令牌

主机详情的任务日志 MUST 对 0xB4 显示「注入 Shellcode」与 PID，MUST NOT 展示数据面地址、HTTP 拉取路由、一次性 token 或载荷摘要。0xA5/0xA6 的一次性 token 与 0xB3 的会话密钥 MUST 同样在前端可见内容中脱敏。

#### Scenario: 查看 0xB4 任务日志

- **WHEN** 操作员在主机详情展开一条 0xB4 任务
- **THEN** 摘要 MUST 只包含「注入 Shellcode」与 PID
- **AND** MUST NOT 出现路由、token 或 sha256

#### Scenario: 查看旧任务日志

- **WHEN** 操作员查看 0xA5、0xA6 或 0xB3 任务
- **THEN** 前端展示的摘要 MUST NOT 包含 token 或会话密钥原文
