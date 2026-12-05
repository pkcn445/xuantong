# Spec Delta

## MODIFIED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且证书自签

master、http_bind_worker、pty_worker、fileworker、nc_worker 与 proxy_worker 之间的所有 gRPC 通讯 MUST 使用 TLS 加密。每个进程 MUST 在各自的证书目录内自签生成 CA 与服务端证书并在后续启动复用，证书缺失时自动补齐。内部客户端 MUST 校验对端证书的 SPKI 指纹：指纹不匹配时 MUST 拒绝建立连接并给出可读原因；指纹未固定时 MUST 在首次成功握手时捕获并固定该指纹。跨机部署 MUST NOT 以分发 CA 私钥为前提——指纹由操作员从对端进程的启动输出核对获取。内部调用携带的 metadata 令牌 MUST NOT 被视为对端身份的凭据（令牌随每次调用在隧道内明文出现，通道本身 MUST 提供对端身份保证）。各进程 MUST 提供仅用于本机调试的关闭 TLS 开关（默认关闭），开启后服务端 MUST NOT 加载 TLS 凭据、客户端 MUST 改用明文连接，且该模式下 MUST NOT 声称已校验对端身份。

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

#### Scenario: 指纹不匹配时拒绝连接

- **WHEN** 内部客户端连接的节点，其握手证书的 SPKI 指纹与已固定的指纹不一致
- **THEN** 客户端 MUST 拒绝建立该次连接
- **AND** MUST 返回可读原因，指明是证书指纹不匹配
- **AND** MUST NOT 退化为"跳过校验继续调用"

#### Scenario: 未固定指纹时按首次握手固定

- **WHEN** 内部客户端连接的节点尚未固定证书指纹
- **THEN** 客户端 MUST 在首次成功握手时捕获对端证书的 SPKI 指纹并固定该指纹
- **AND** 此后对该节点的每次连接 MUST 校验该指纹

#### Scenario: 明文调试模式下不声称已认证对端

- **WHEN** 进程以关闭 TLS 的调试开关启动并与对端建立明文连接
- **THEN** 该连接 MUST NOT 被视为已校验对端身份
- **AND** 未开启该开关的默认部署
- **THEN** 进程间通讯全程加密
