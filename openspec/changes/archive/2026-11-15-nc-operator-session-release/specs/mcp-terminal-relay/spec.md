# Spec Delta

## MODIFIED Requirements

### Requirement: AI 终端中转由 master 承载

master MUST 提供进程内的 AI 终端中转：以操作员客户端身份直连终端节点的既有终端 WebSocket 端点，为中转会话维护输出滚动缓冲。浏览器终端路径 MUST 保持直连终端节点、字节流不经 master；仅 AI 中转路径的终端字节流经过 master。中转 MUST NOT 要求终端节点升级，MUST NOT 改变既有终端节点 RPC 的语义、线上协议或后门任务格式；MAY 为「打开失败后立即释放占用」新增可选的、向后兼容的管理面调用，旧节点未实现该调用时 MUST 降级而非中断。`pty/v1` / `nc/v1` / `http/v1` 节点 MUST 无需升级即可被中转使用。

#### Scenario: 浏览器终端不受影响

- **WHEN** AI 中转会话存在的同时操作员用浏览器打开同一主机的超级终端
- **THEN** 浏览器路径仍直连终端节点，行为与无中转时一致

#### Scenario: 旧节点直接可用

- **WHEN** master 升级后台账中仍是 `pty/v1` 与 `nc/v1` 的既有节点
- **THEN** 中转工具对该节点可用，节点无需升级或重新探活

## ADDED Requirements

### Requirement: NC 中转打开失败时释放主机占用

AI 中转打开 NC 终端时，若在挂载阶段失败（master 未能把终端 WebSocket 挂上），master MUST 请求节点释放本次申请所预占的主机占用，使人工操作员与 AI 重试都无需等待凭证到期。释放请求失败或节点不支持该调用时 MUST 降级为等待凭证到期，并在失败原因中说明占用保留到节点侧凭证有效期结束；该降级 MUST NOT 把节点标记为离线。

#### Scenario: 挂载失败即释放占用

- **WHEN** AI 打开 NC 中转时终端 WebSocket 挂载失败
- **THEN** master 请求节点释放本次预占，主机占用立即解除，人工操作员可立即接入

#### Scenario: 节点未支持释放调用时降级

- **WHEN** 节点未实现释放调用的旧版本，master 的释放请求被拒绝
- **THEN** 中转打开仍以可读原因失败，原因中说明占用保留到凭证有效期结束，且节点在线状态与台账离线原因不受影响

#### Scenario: 释放失败不掩盖原始失败原因

- **WHEN** 挂载失败后释放请求本身也失败
- **THEN** 返回给调用方的失败原因仍以挂载失败为主，释放失败只作为附加说明
