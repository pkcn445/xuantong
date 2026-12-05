# Spec Delta

## ADDED Requirements

### Requirement: ProxyWorkerService 端口探测方法

`ProxyWorkerService` MUST 提供可选方法 `ProbePort(ProbePortReq) returns (ProbePortRsp)`，并 MUST 在节点 `features` 中以 `port_probe_v1` 声明其实现。`port=0` MUST 表示「推荐」：从节点内单调游标出发，跳过 `port_min..port_max` 中已被 active 转发占用、节点自身端口与试绑失败的端口，返回第一个可绑定端口（游标回绕），应答 `available` MUST 为 true；`port>0` MUST 表示「检查」：越界、节点保留端口、已被 active 转发占用、试绑失败均返回 `available=false` 与可读 `reason`，MUST NOT 因检查而长期占用端口、MUST NOT 改写任何转发记录。应答 MUST 带 `port`、`port_min`、`port_max` 与可选的当前占用端口 `taken_ports`。

#### Scenario: 推荐端口

- **WHEN** master 以 `port=0` 调用 ProbePort
- **THEN** 应答 `ok=true`、`port` 为区间内第一个可绑定端口、`available=true`，并带回 `port_min`/`port_max`
- **AND** 探测结束后该端口 MUST 不被节点继续占用；探测与真实创建之间的竞态 MUST 由创建时的真实绑定结果兜底（创建失败回 `bind_error`）

#### Scenario: 校验端口不可用

- **WHEN** master 以 `port>0` 检查一个越界、节点自身端口或已被 active 转发占用的端口
- **THEN** 应答 `ok=true`、`available=false` 与可读 `reason`
- **AND** MUST NOT 留下占用的监听器或改变既有转发

#### Scenario: 非法参数与区间配置非法

- **WHEN** master 以 `port<0` 调用 ProbePort，或节点的端口区间配置非法
- **THEN** 应答 MUST 为业务失败（`ok=false` 与可读原因）
- **AND** MUST NOT 用本机错误码拒绝

### Requirement: ProxyWorkerService 转发可达性探测方法

`ProxyWorkerService` MUST 提供可选方法 `ProbeForwardTarget(ProbeForwardReq) returns (ProbeForwardRsp)`，探测一条 `active` 转发的目标可达性并返回往返时延。`mode=socks5` 时 MUST 以完整 SOCKS5 客户端身份连接本机监听口（用户名=转发 ID、口令=该转发外部客户端凭据）并 CONNECT 到 `target`；`mode=port` 时 MUST 由节点为自身来源地址签发一张票据、连接本机监听口，并以数据通道配对成功作为可达、失败或超时作为不可达。转发不存在、已关闭、端口异常、无客户端凭据或目标不可达时 MUST 返回 `ok=false` 与可读原因；成功时 MUST 返回非负 `rtt_ms`。

#### Scenario: 经 SOCKS5 转发探测目标

- **WHEN** master 以某条 SOCKS5 转发的 `forward_id` 与目标 `host:port` 调用 ProbeForwardTarget
- **THEN** 节点通过本机 SOCKS5 监听口完成认证与 CONNECT，成功时返回 `ok=true` 与 `rtt_ms`
- **AND** 失败时返回可读原因；应答 MUST NOT 含客户端凭据、stream 密钥或控制 WS 地址

#### Scenario: 经固定目标转发探测自身目标

- **WHEN** master 以某条 `mode=port`、`active` 转发的 `forward_id` 调用 ProbeForwardTarget
- **THEN** 节点自签票据连接本机监听口，数据通道配对成功时返回 `ok=true` 与 `rtt_ms`
- **AND** 后门回报目标不可达或等待数据通道超时时返回 `ok=false` 与可读原因；探测 MUST NOT 改变转发记录与状态，自签票据 MUST 只被探测连接消费

#### Scenario: 不可探测的转发被拒绝

- **WHEN** master 对已关闭、端口异常或没有客户端凭据的转发调用 ProbeForwardTarget
- **THEN** 应答 MUST `ok=false` 并说明状态不可探测
- **AND** MUST NOT 触发任何目标拨号

#### Scenario: 参数与超时

- **WHEN** `target` 不是合法 `host:port`，或 `timeout_ms` 未指定、≤0、小于 1 秒
- **THEN** 非法目标 MUST 返回 `ok=false` 与可读原因
- **AND** 超时 MUST 依次取 10 秒、10 秒、1 秒

## REMOVED Requirements

### Requirement: ProxyWorkerService 端口探测与经转发目标探测方法

**Reason**: `ProbeForwardTarget` 扩展到固定目标转发后，「非 SOCKS5 转发一律拒绝」的场景不再成立；原要求同时承载端口探测与转发探测两种行为，拆为两条要求。

**Migration**: 旧代理节点仍按原语义拒绝固定目标转发并返回可读原因，master 与控制台按「节点未升级」降级展示；SOCKS5 转发的探测语义与 `ProbePort` 语义不变。`sdk/proto` 与 `rpc-manifest.json` 不变，可选方法集合不变。
