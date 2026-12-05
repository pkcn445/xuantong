# lateral-credential Specification（Delta）

## REMOVED Requirements

### Requirement: 凭据的存储模型与加密

（凭据本持有方由监听器节点迁移到文件节点并升级为平台级资产：密文落 `cred` 桶对象、元数据表无密文列、域分离信息域换 `xt-cred/v1/store-key`。由 `credential-store` 能力的「凭据本的存储模型与加密」接管。）

### Requirement: 凭据本的 RPC 契约与降级

（四个可选方法从 `ListenerWorkerService` 迁移到 `FileWorkerService`，特征由 `lateral_cred_v1` 换为 `cred_store_v1`。由 `rpc-contract` 的「FileWorkerService 凭据本四个可选方法」与 `credential-store` 的「控制台与消费边界」接管。）

### Requirement: 控制台与消费边界

（master 路由由 `/c2/lateral/cred/*` 换为 `/c2/cred/*`，数据源由监听器换为文件节点，0xB8 凭据引用解析对象随之切换。由 `credential-store` 的「控制台与消费边界」「监听器凭据本退役」接管。）
