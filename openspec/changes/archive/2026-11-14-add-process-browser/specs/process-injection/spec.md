# Spec Delta

## MODIFIED Requirements

### Requirement: 进程注入的能力门禁与旧后门降级

master MUST 只向在线、`OsType=Windows`、`Cpu=amd64` 且 Hostinfo `caps` 含 `proc_inject_v1` 的主机下发 0xB4。无该能力的旧后门 MUST 得到明确错误并提示重新生成后门，MUST NOT 收到永久 pending 的 0xB4 任务；旧 0xA3 注入接口 MUST 继续保留作为兼容路径。注入入口 MUST 由进程浏览器承载（界面要求见 console-webui 与 process-browser 能力）；0xB4 的产物解析、数据面授权、摘要校验与日志脱敏 MUST 保持不变。

#### Scenario: 旧后门不支持分段注入

- **WHEN** 操作员对一台未上报 `proc_inject_v1` 的主机发起注入
- **THEN** master MUST 拒绝下发 0xB4 并提示该主机后门版本过旧
- **AND** 旧 `/c2/fakeproc`（0xA3）MAY 继续使用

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
