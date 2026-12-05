# Spec Delta

## REMOVED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且不对端证书做身份校验

（本次由「进程间 RPC 传输使用 TLS 且校验对端证书链」取代：原先「内部客户端 MUST NOT 校验对端证书链、MUST NOT 固定或比对对端证书的 SPKI 指纹」这条约束把「通道不认证对端」固化成了永久约束，使得链路上的攻击者可以自签证书冒充节点并截走节点接入密钥。新要求改为由部署级种子派生进程间 CA 并严格校验对端证书链，其余约束——跨机部署不依赖分发 CA 私钥、准入仍由 metadata 令牌承担、调试明文开关不声称已认证对端——原样保留。）

## ADDED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且校验对端证书链

master、http_bind_worker、pty_worker、fileworker、nc_worker 与 proxy_worker 之间的所有 gRPC 通讯 MUST 使用 TLS 加密。进程间 CA MUST 由部署级共享种子确定性派生（六进程已共有的部署级 rpc_token），客户端 MUST 以该 CA 为信任根校验对端证书链与服务端名 `xuantong`，MUST NOT 跳过对端证书校验。每个进程 MUST 在各自的证书目录内签发服务端证书并在后续启动复用，证书缺失或与派生 CA 不匹配时自动重签。跨机部署 MUST NOT 以分发 CA 私钥为前提。进程间调用的准入控制 MUST 仍由调用携带的 metadata 令牌承担（节点 16 位接入密钥或部署级 rpc_token）：缺少令牌或令牌错误的调用 MUST 被拒绝。各进程 MUST 提供仅用于本机调试的关闭 TLS 开关（默认关闭），开启后服务端 MUST NOT 加载 TLS 凭据、客户端 MUST 改用明文连接，且该连接 MUST NOT 被视为已校验对端身份。

#### Scenario: 节点首启签发证书并被严格校验的客户端接入

- **WHEN** 某 worker 首次启动且证书目录内不存在 CA 与服务端证书
- **THEN** 该进程用派生 CA 签发服务端证书（写入本机监听地址与公网地址）并以加密方式提供 gRPC 服务
- **AND** 另一进程以该派生 CA 为信任根连接该 worker
- **THEN** 加密通道建立成功，且服务端身份被证书链校验

#### Scenario: 本机调试关闭 TLS

- **WHEN** 进程以关闭 TLS 的调试开关启动
- **THEN** 该进程的 gRPC 服务端不加载 TLS 凭据，内部客户端改用明文连接
- **AND** 该连接 MUST NOT 被视为已校验对端身份

#### Scenario: 对端证书变化后仍可连接

- **WHEN** 某节点重新签发服务端证书（换机器、删除证书目录后重启）后，master 对该节点发起调用
- **THEN** 内部客户端 MUST 正常建立加密连接并完成该次调用
- **AND** MUST NOT 因对端证书与此前不同而拒绝连接
- **AND** MUST NOT 把该节点标记为因证书原因不可用

#### Scenario: 部署级种子变更后旧证书失效

- **WHEN** 部署级 rpc_token 被变更而某个节点仍持有旧种子签发的证书
- **THEN** master 对该节点的调用 MUST 失败并给出可读的证书校验失败原因
- **AND** 该节点 MUST NOT 被静默放行

#### Scenario: 缺少或错误令牌的调用被拒绝

- **WHEN** 某进程不带 metadata 令牌、或携带错误的接入密钥 / rpc_token 调用 worker 的 gRPC 接口
- **THEN** 服务端 MUST 拒绝该次调用并返回未授权
- **AND** MUST NOT 仅凭 TLS 握手成功就放行调用

#### Scenario: 链路上的自签证书无法冒充节点

- **WHEN** 处在 master 与节点之间的攻击者用自行签发的证书冒充该节点
- **THEN** 客户端 MUST 因证书链不受信任而拒绝建立连接
- **AND** 节点接入密钥 MUST NOT 因此泄漏给攻击者
