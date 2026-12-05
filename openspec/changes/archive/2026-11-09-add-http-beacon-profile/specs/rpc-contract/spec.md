# Spec Delta

## MODIFIED Requirements

### Requirement: worker 状态查询返回节点身份与公开端点信息

worker 的 GetStatus MUST 返回节点名称、类型、规范标识、版本与 `meta_json`。`meta_json` MUST 为 JSON 文本：http 节点包含 `public_addr`、6 条控制面路由与 `profile` 摘要（name/scheme/mount_prefix/encoding/sleep_seconds/jitter_percent/max_retry/tls_enabled/pin_sha256/user_agent）；file 节点包含 `api_addr`、`public_addr_api`、`public_addr_beacon` 与 7 条数据面路由；pty 节点包含 `public_addr` 与 `route_path`；nc 节点包含 `public_addr`、`route_path` 与 `shell_ports`；proxy 节点包含 `public_addr`、`route_path`、`forward_bind`、`forward_public_host`、`port_min` 与 `port_max`。`profile` 摘要 MUST NOT 包含 beacon salt、RSA 私钥、部署密钥或任何会话凭证。master MUST 仅依赖该应答完成添加节点时的类型与公开端点发现。

#### Scenario: 添加 http 节点时取得公开端点

- **WHEN** master 向 http_bind_worker 请求 GetStatus
- **THEN** 应答包含节点名、`http` 类型、`http/v1` 规范标识、版本，以及含 public_addr、6 条 routes 与 profile 摘要的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续生成后门时据此取回连地址与路由

#### Scenario: profile 摘要不含密钥材料

- **WHEN** master 读取 http 节点的 meta_json.profile
- **THEN** 摘要 MUST 只包含名称、scheme、前缀、编码、调度参数、TLS 开关、pin 与 UA 等非敏感字段
- **AND** MUST NOT 出现 beacon salt、RSA 私钥、部署密钥或会话密钥

#### Scenario: 添加 file 节点时取得公开端点

- **WHEN** master 向 fileworker 请求 GetStatus
- **THEN** 应答包含节点名、`file` 类型、`file/v1` 规范标识、版本，以及含 api_addr、public_addr_api、public_addr_beacon 与 7 条 routes 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续文件直传编排从台账读取数据面地址与路由

#### Scenario: ws 骨架返回空端点对象

- **WHEN** master 向已删除的 ws 骨架服务请求 GetStatus（仅历史兼容路径）
- **THEN** 该服务已不存在，master 不再对 ws 类型发起调用
- **AND** pty 与 nc 节点分别返回完整的终端端点 meta_json，不再有空端点对象

#### Scenario: 添加 pty 节点时取得终端端点

- **WHEN** master 向 pty_worker 请求 GetStatus
- **THEN** 应答包含节点名、`pty` 类型、`pty/v1` 规范标识、版本，以及含 public_addr 与 route_path 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续超级终端编排从台账读取终端端点地址

#### Scenario: 添加 nc 节点时取得终端端点与反弹端口

- **WHEN** master 向 nc_worker 请求 GetStatus
- **THEN** 应答包含节点名、`nc` 类型、`nc/v1` 规范标识、版本，以及含 public_addr、route_path 与 shell_ports 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续 NC 终端编排从台账读取终端端点地址，节点详情展示反弹监听端口

#### Scenario: 添加 proxy 节点时取得转发端点

- **WHEN** master 向 proxy_worker 请求 GetStatus
- **THEN** 应答包含节点名、`proxy` 类型、`proxy/v1` 规范标识、版本，以及含 public_addr、route_path、forward_bind、forward_public_host、port_min 与 port_max 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续代理转发编排从台账读取隧道地址与端口区间
