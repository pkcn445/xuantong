# rpc-contract Specification（Delta）

## REMOVED Requirements

### Requirement: 凭据本四个可选方法

（凭据本持有方由监听器节点换为文件节点；`ListenerWorkerService` 侧四方法整体下线，由 ADDED 的 FileWorkerService 侧要求接管。）

### Requirement: 凭据本消息形状

（同上——消息形状随方法迁移到 FileWorkerService，由 ADDED 的镜像要求接管。）

## ADDED Requirements

### Requirement: FileWorkerService 凭据本四个可选方法

`FileWorkerService` MUST 新增可选方法 `PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential`（语义见 `credential-store` 能力）；配套消息形状见「FileWorkerService 凭据本消息形状」要求。全部请求携带 `operator` 供节点审计。业务失败 MUST 以 `ok=false` 应答；未实现 MUST 回 `UNIMPLEMENTED` 且 master 不得写离线原因（可选能力探测不污染节点离线原因的既有口径）。文件节点 MUST 在 `GetStatus` 的 `meta_json.features` 自述特征 `cred_store_v1`，实现与声明 MUST 启动期一致性校验；规范标识保持 `file/v3` 不变（可选新方法不升规范标识）。

#### Scenario: 业务失败不用 gRPC 错误码

- **WHEN** `PutCredential` 收到空 username
- **THEN** 应答 MUST 为 `ok=false` 带可读 message
- **AND** MUST NOT 返回 gRPC 错误状态

#### Scenario: secret 应答不落日志

- **WHEN** master 调用 `GetCredential` 成功
- **THEN** master 与节点两侧日志 MUST NOT 出现 secret 值
- **AND** secret 仅存在于编排线程内存直至拼入 0xB8 内容

#### Scenario: 旧文件节点降级

- **WHEN** master 向未实现凭据方法的文件节点调用 `ListCredentials`
- **THEN** 节点 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示「文件节点未升级」，MUST NOT 写台账离线原因

### Requirement: FileWorkerService 凭据本消息形状

四个凭据方法的配套消息 MUST 为：`PutCredentialReq`（fileworker 节点定位由连接本身承载，不含节点名字段；id 可空表示新建、username、kind、secret、remark、operator）→ `CredentialAck`（ok/message/id）；`ListCredentialsReq`（无过滤，v1 全量）→ `CredentialList`（`CredentialMsg` 仅元数据：id/username/kind/remark/created_by/created_at/last_used_at/use_count，MUST NOT 含明文或密文）；`GetCredentialReq`（id、operator）→ `CredentialSecretRsp`（ok/message/username/kind/secret）；`DelCredentialReq`（id、operator）→ `Ack`。

#### Scenario: 消息与 manifest 一致

- **WHEN** `cd sdk && make spec` 重生成清单
- **THEN** `rpc-manifest.json` 的方法请求/应答类型 MUST 与上述消息一一对应
- **AND** 四方法 MUST 标注可选
