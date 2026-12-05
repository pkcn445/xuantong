# Spec Delta

## REMOVED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且证书自签

**Reason**: 该 requirement 把"对端身份由证书 SPKI 指纹保证"写成了进程间传输的硬约束。指纹固定机制带来的运维成本（加节点需人工跨机器抄 64 位十六进制、节点重签自签证书即被拒并需重新添加）超过其在当前部署模型下的收益，且它只覆盖 master→worker 一段链路。移除指纹校验后，TLS 仍全程加密，节点准入改由 metadata 令牌承担。

**Migration**: 进程间 gRPC 仍是 TLS 加密、仍是自签证书、仍保留 `-insecure-rpc` 本机调试开关；变化只在"不再比对/固定对端证书指纹"。调用方无需改动任何协议字段：proto、后门模板、路由下标、任务类型、token 位置与桶权限均未变动。节点准入的信任来源从"证书指纹"变为"16 位接入密钥 / 部署级 rpc_token"，缺少或错误令牌的调用照旧被 fail-closed 拒绝。

## ADDED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且不对端证书做身份校验

master、http_bind_worker、pty_worker、fileworker、nc_worker 与 proxy_worker 之间的所有 gRPC 通讯 MUST 使用 TLS 加密。每个进程 MUST 在各自的证书目录内自签生成 CA 与服务端证书并在后续启动复用，证书缺失时自动补齐。内部客户端 MUST NOT 校验对端证书链，也 MUST NOT 固定或比对对端证书的 SPKI 指纹——TLS 通道只提供机密性与完整性，MUST NOT 被当作对端身份保证。跨机部署 MUST NOT 以分发 CA 私钥为前提。进程间调用的准入控制 MUST 由调用携带的 metadata 令牌承担（节点 16 位接入密钥或部署级 rpc_token）：缺少令牌或令牌错误的调用 MUST 被拒绝。各进程 MUST 提供仅用于本机调试的关闭 TLS 开关（默认关闭），开启后服务端 MUST NOT 加载 TLS 凭据、客户端 MUST 改用明文连接。

#### Scenario: 节点首启自签证书并被不校验证书链的客户端接入

- **WHEN** 某 worker 首次启动且证书目录内不存在 CA 与服务端证书
- **THEN** 该进程自签生成 CA 与服务端证书（写入本机监听地址与公网地址）并以加密方式提供 gRPC 服务
- **AND** 另一进程以不校验证书链的客户端连接该 worker
- **THEN** 加密通道建立成功，连接不会因证书链不受信任而失败

#### Scenario: 本机调试关闭 TLS

- **WHEN** 进程以关闭 TLS 的调试开关启动
- **THEN** 该进程的 gRPC 服务端不加载 TLS 凭据，内部客户端改用明文连接
- **AND** 未开启该开关的默认部署
- **THEN** 进程间通讯全程加密

#### Scenario: 对端证书变化后仍可连接

- **WHEN** 某节点重新自签证书（换机器、删除证书目录后重启）后，master 对该节点发起调用
- **THEN** 内部客户端 MUST 正常建立加密连接并完成该次调用
- **AND** MUST NOT 因对端证书与此前不同而拒绝连接
- **AND** MUST NOT 把该节点标记为因证书原因不可用

#### Scenario: 缺少或错误令牌的调用被拒绝

- **WHEN** 某进程不带 metadata 令牌、或携带错误的接入密钥 / rpc_token 调用 worker 的 gRPC 接口
- **THEN** 服务端 MUST 拒绝该次调用并返回未授权
- **AND** MUST NOT 仅凭 TLS 握手成功就放行调用

#### Scenario: 明文调试模式下不声称已认证对端

- **WHEN** 进程以关闭 TLS 的调试开关启动并与对端建立明文连接
- **THEN** 该连接 MUST NOT 被视为已校验对端身份
- **AND** 未开启该开关的默认部署
- **THEN** 进程间通讯全程加密
