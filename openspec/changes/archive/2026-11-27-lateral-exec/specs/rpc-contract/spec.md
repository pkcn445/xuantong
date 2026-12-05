# Spec Delta

## ADDED Requirements

### Requirement: CreateLateralLink 的投递扩展字段

`CreateLateralLinkReq` MUST 新增 additive 字段 `LateralExecOptions exec_options`（remote_name、cleanup、self_delete、ssh_port、credential_kind），`technique` 字段允许 `psexec`/`ssh`（既有 `manual` 语义不变）。`CreateLateralLinkRsp` MUST 新增 additive 字段 `temp_object_key`：technique 非 manual 且二次推送成功时为 temp 桶对象 key（`vb-lateral-<link_id>`），manual 时为空。旧 master 不传新字段时行为与现状完全一致；旧 worker 忽略新字段。

#### Scenario: manifest 同步

- **WHEN** `cd sdk && make spec` 重新生成清单
- **THEN** `rpc-manifest.json` MUST 包含 exec_options 字段与四个凭据方法且方法标注可选
- **AND** 规范标识 `http/v1` MUST NOT 变更（可选方法不升版）

### Requirement: 凭据本四个可选方法

`ListenerWorkerService` MUST 新增可选方法 `PutLateralCredential` / `ListLateralCredentials` / `GetLateralCredential` / `DelLateralCredential`（语义见 `lateral-credential` 能力）；配套消息形状见「凭据本消息形状」要求。全部请求携带 `operator` 供节点审计。业务失败 MUST 以 `ok=false` 应答；未实现 MUST 回 `UNIMPLEMENTED` 且 master 不得写离线原因。

#### Scenario: 业务失败不用 gRPC 错误码

- **WHEN** `PutLateralCredential` 收到空 username
- **THEN** 应答 MUST 为 `ok=false` 带可读 message
- **AND** MUST NOT 返回 gRPC 错误状态

#### Scenario: secret 应答不落日志

- **WHEN** master 调用 `GetLateralCredential` 成功
- **THEN** master 与节点两侧日志 MUST NOT 出现 secret 值
- **AND** secret 仅存在于编排线程内存直至拼入 0xB8 内容

### Requirement: 凭据本消息形状

四个凭据方法的配套消息 MUST 为：`PutLateralCredentialReq`（id 可空表示新建、username、kind、secret、remark、operator）→ `CredentialAck`（ok/message/id）；`ListLateralCredentialsReq`（无过滤，v1 全量）→ `LateralCredentialList`（`LateralCredentialMsg` 仅元数据：id/username/kind/remark/created_by/created_at/last_used_at/use_count）；`GetLateralCredentialReq`（id、operator）→ `LateralCredentialSecretRsp`（ok/message/username/secret）；`DelLateralCredentialReq`（id、operator）→ `Ack`。

#### Scenario: 消息与 manifest 一致

- **WHEN** `cd sdk && make spec` 重生成清单
- **THEN** `rpc-manifest.json` 的方法请求/应答类型 MUST 与上述消息一一对应
- **AND** 四方法 MUST 标注可选
