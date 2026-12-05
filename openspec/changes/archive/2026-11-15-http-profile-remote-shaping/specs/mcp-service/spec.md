# Spec Delta

## ADDED Requirements

### Requirement: MCP 暴露监听器塑形配置工具

master MUST 提供 `worker.profile.get` 与 `worker.profile.set` 工具,权限点与控制台一致(`worker:view` / `worker:op`);`worker.profile.set` 的风险档 MUST 为 `dangerous`(下发可能使存量载荷失联),按既有危险操作审批流执行,批准后按 `args_exec_json` 全文忠实重放(profile_json 超过摘要截断长度时 MUST NOT 以截断摘要重放)。执行器 MUST 以台账 `features` 声明为门控:目标节点未声明 `profile_push` 时 fail-closed 返回「节点未升级」,MUST NOT 拨号调用;`confirm_break` 参数透传给节点,由节点强制判定。工具结果与审计 MUST NOT 出现密钥材料;下发成功的结果 MUST 携带影响分类摘要。

#### Scenario: 读取塑形配置

- **WHEN** AI 对声明 profile_push 的节点调用 worker.profile.get
- **THEN** 返回可下发子集全文与 profile_version
- **AND** 结果不含 beacon salt、RSA 私钥或部署密钥

#### Scenario: 下发走审批并全文重放

- **WHEN** AI 调用 worker.profile.set 修改对称字段
- **THEN** 落 pending 审批记录并返回 approval_id
- **AND** 操作员批准后按 args_exec_json 的完整 profile_json 与 confirm_break 重放

#### Scenario: 未升级节点 fail-closed

- **WHEN** 目标节点台账未声明 profile_push
- **THEN** 工具返回「节点未升级,不支持配置下发」且不发起 RPC
- **AND** 节点台账离线原因不受影响
