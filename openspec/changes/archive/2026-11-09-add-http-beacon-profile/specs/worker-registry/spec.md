# Spec Delta

## MODIFIED Requirements

### Requirement: 添加节点时自动发现节点类型与公开端点

master MUST 依次尝试目标地址上的 HttpWorkerService、PtyWorkerService、FileWorkerService、NcWorkerService 与 ProxyWorkerService 的状态查询，并以实际应答的服务确定节点类型；MUST 从应答读取名称、规范标识、版本与 `meta_json`，把公开端点信息随台账保存。http 节点的 `profile` 摘要 MUST 随 `meta_json` 保存并透出，且 MUST NOT 包含任何密钥材料。应答自述类型与应答服务不一致、名称为空或公开端点无法解析时，master MUST 拒绝添加。

#### Scenario: 自动识别 http 与 file 节点

- **WHEN** 操作员添加的地址分别属于 http_bind_worker、pty_worker、fileworker 与 nc_worker
- **THEN** master 按实际应答的服务分别落库为 `http`、`pty`、`file` 与 `nc` 类型
- **AND** 台账保存的状态应答包含 http 的 `public_addr` + `routes` + `profile` 摘要、pty 的 `public_addr` + `route_path`、file 的 `api_addr` / `public_addr_api` / `public_addr_beacon` + `routes`，或 nc 的 `public_addr` / `route_path` / `shell_ports`

#### Scenario: 自动识别 proxy 节点

- **WHEN** 操作员添加的地址属于 proxy_worker
- **THEN** master 落库为 `proxy` 类型
- **AND** 台账保存的状态应答包含 `public_addr` / `route_path` / `forward_bind` / `forward_public_host` / `port_min` / `port_max`

#### Scenario: profile 摘要随探活刷新

- **WHEN** 某 http_bind_worker 修改了 profile 并重启，操作员随后探活该节点
- **THEN** master MUST 用状态应答中的新 `meta_json` 覆盖台账中的公开端点与 profile 摘要
- **AND** 节点详情 MUST 展示新的非敏感摘要

#### Scenario: 密钥材料不回显

- **WHEN** 操作员查看节点台账或节点详情
- **THEN** 响应 MUST NOT 出现 beacon salt、RSA 私钥、部署密钥、会话密钥或接入密钥
- **AND** 页面 MUST NOT 提供修改已添加节点地址、密钥或 profile 的入口

#### Scenario: 自述类型与应答服务不一致

- **WHEN** 目标节点由 HttpWorkerService 应答，但状态应答自述类型为 `file`
- **THEN** master 拒绝添加并返回类型不一致的可读错误
- **AND** 台账中不出现该节点记录

#### Scenario: 名称为空的状态应答

- **WHEN** 目标节点状态应答中的名称为空
- **THEN** master 拒绝添加并返回节点名不能为空的可读错误
- **AND** 台账中不出现该节点记录
