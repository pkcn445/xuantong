# Spec Delta

## Purpose

定义 master 与五类 worker 之间的进程间通讯契约：内部调用的 Bearer 令牌归属、worker 服务端的准入集合、进程间传输的加密边界、按需拨号的调用模型、五类 gRPC 服务的职责划分、对象读写与编译产物推送的分片语义、以及版本演进按规范标识路由的规则。本能力只覆盖**进程间控制面**；被控端↔节点的数据面凭据与加密属 `file-transfer`，节点纳管与台账属 `worker-registry`，后门协议属 `beacon-protocol`。

## RENAMED Requirements

- FROM: `### Requirement: worker 服务端接受双令牌且任一匹配即放行`
- TO: `### Requirement: worker 服务端只接受自身接入密钥`

- FROM: `### Requirement: gRPC 服务按职责划分为六套`
- TO: `### Requirement: gRPC 服务按职责划分为五套`

## ADDED Requirements

### Requirement: 进程间 gRPC 明文传输且不提供对端身份保证

master 与五类 worker 之间的进程间 gRPC MUST 使用明文传输，不做加密，也 MUST NOT 加载、校验或比对任何进程间证书。五类 worker MUST NOT 在各自配置中保留进程间证书目录；http_bind_worker 保留的 `cert_dir` 只服务后门控制面 TLS 与后门 RSA 私钥，与进程间通讯无关。

进程间通道 MUST NOT 被当作对端身份保证：链路中间人可以直接读到明文 Bearer 令牌，从而取得对应节点的完全控制权。部署 MUST 把 gRPC 管理端口限制在受信网络内（容器编排下默认只绑回环），跨机部署 MUST 走内网 / VPN / SSH 隧道。

#### Scenario: 进程间调用以明文建立

- **WHEN** master 拨号调用某 worker 的 gRPC 接口
- **THEN** 该连接以明文建立，服务端不加载 TLS 凭据
- **AND** 调用方不校验对端证书链，也不比对证书指纹

#### Scenario: 链路中间人可直接取得节点令牌

- **WHEN** 处在 master 与节点之间的攻击者被动嗅探 gRPC 流量
- **THEN** 该节点的 access_key 以明文 Bearer 形式出现在流量中
- **AND** 攻击者可用该令牌冒充该节点发起调用

#### Scenario: 控制面 TLS 与进程间通讯互不影响

- **WHEN** http_bind_worker 启用了后门控制面 profile TLS
- **THEN** 控制面自签证书与后门 RSA 私钥仍照常生成与使用
- **AND** 进程间 gRPC 仍为明文，不加载这些证书

## MODIFIED Requirements

### Requirement: 三类调用的令牌归属相互独立

令牌归属 MUST 严格区分：master 调用某个 worker 的业务接口 MUST 使用该 worker 自己的接入密钥 access_key，该密钥由操作员在添加节点时录入；worker MUST NOT 接受任何部署级共享令牌作为准入凭据。master MUST NOT 暴露任何接受 worker 调用的 gRPC 服务端——不存在 worker→master 的进程间调用方向。编译产物从监听器节点推向文件节点 MUST 不使用文件节点的接入密钥，而 MUST 使用文件节点铸造的一次性推送凭据（见 `file-transfer`）。

#### Scenario: master 调 worker 与 http_bind_worker 推产物各带各的令牌

- **WHEN** master 拨号调用某 http_bind_worker 的命令下发接口
- **THEN** 该请求携带的是这个 http_bind_worker 自己的 access_key，而非任何部署级共享令牌
- **AND** http_bind_worker 把编译产物推送到 fileworker
- **THEN** 该请求携带的是文件节点铸造的一次性推送凭据，而非 fileworker 的 access_key

#### Scenario: 添加节点时录入的密钥成为 master 调用凭据

- **WHEN** 操作员在添加节点时输入某节点终端输出的 16 位接入密钥
- **THEN** master 用该密钥完成添加时的鉴权，并以密文形式落库
- **AND** 后续 master 调用该节点时使用该密钥解密后的明文作为 Bearer 令牌

#### Scenario: worker 不接受部署级共享令牌

- **WHEN** 任意调用方携带一个部署级共享令牌（无论其值是否已知）调用某 worker 的 gRPC 服务
- **THEN** 调用被拒绝，worker 不为任何部署级共享秘密提供准入

### Requirement: worker 服务端只接受自身接入密钥

worker 的 gRPC 服务端 MUST 只接受自身 access_key 一个令牌，携带该令牌的调用 MUST 被放行，缺失令牌或令牌不匹配 MUST 被拒绝。允许集合为空时 MUST 拒绝全部调用，MUST NOT 因缺少令牌而放行任何调用。

#### Scenario: 两种来源的调用都被放行

- **WHEN** master 携带某 worker 自身的 access_key 调用它的业务接口
- **THEN** 调用被放行并正常执行
- **AND** 携带任何其它来源凭据的调用（包括部署级共享令牌）不被放行

#### Scenario: 错误令牌被拒绝

- **WHEN** 调用方携带的令牌不等于该 worker 自身的 access_key
- **THEN** 调用被拒绝，调用方收到鉴权失败错误而非业务响应

#### Scenario: 允许集合为空时拒绝全部调用

- **WHEN** 某个 worker 的 gRPC 服务端在启动时接入密钥为空
- **THEN** 任何调用都被拒绝，调用方收到鉴权失败错误
- **AND** 该 worker 进程保持运行，不因鉴权失败而退出

### Requirement: gRPC 服务按职责划分为五套

gRPC 契约 MUST 划分为五套服务并只承载本域职责：ListenerWorkerService 由监听器节点实现、供 master 编排主机、任务、结果与植入物生成，MUST NOT 含终端会话方法（0xB3/0xB5 对它只是普通任务中转）；PtyWorkerService 由 pty_worker 实现、供 master 状态查询与创建/关闭终端会话，pty 会话凭证仅在该服务面铸发；FileWorkerService 由 fileworker 实现、供 master 与监听器节点读取对象、查询元数据与申请直传授权；NcWorkerService 由 nc_worker 实现、供 master 管理 nc 反弹主机与铸发操作员终端凭证，nc 终端凭证仅在该服务面铸发；ProxyWorkerService 由 proxy_worker 实现、供 master 管理端口转发、铸发 16 位转发 key 与重新下发任务内容，转发凭证仅在该服务面铸发。任一服务 MUST NOT 代理其他服务的职责。master MUST NOT 实现任何供 worker 调用的 gRPC 服务，MUST NOT 监听进程间 gRPC 端口。

#### Scenario: 文件投递不经 master 中转字节流

- **WHEN** master 编排一次文件投递
- **THEN** 字节流在被控端与文件节点之间直接流动，master 只传递地址与一次性凭据

#### Scenario: ws 服务面仅状态查询

- **WHEN** 节点以历史 ws 类别被纳管
- **THEN** 该记录被一次性清理，不保留任何服务面

#### Scenario: NC 终端凭证与数据面职责分离

- **WHEN** master 为 nc 反弹主机铸发操作员终端凭证
- **THEN** 凭证只经 NcWorkerService 铸发，nc 数据面不承载该职责

#### Scenario: 代理转发凭证与数据面职责分离

- **WHEN** master 创建端口转发
- **THEN** 转发凭证只经 ProxyWorkerService 铸发

#### Scenario: 监听器契约不约束后门交互方式

- **WHEN** 第三方实现监听器节点
- **THEN** 其与后门的交互方式由实现者自定，master 不感知

#### Scenario: 旧 worker 的注册请求被拒绝

- **WHEN** 未升级的 worker 二进制向 master 发起注册调用
- **THEN** master 不提供任何接受 worker 调用的 gRPC 服务端，该调用无处可去
- **AND** master 台账 MUST NOT 因该请求新增或修改任何记录

#### Scenario: master 不再暴露进程间 gRPC 服务端

- **WHEN** 检查 master 的监听面
- **THEN** master 只有控制台 HTTP 面，不存在任何接受 worker 调用的 gRPC 监听

### Requirement: 对象读写走流式 RPC 并固定分片语义

文件节点的对象读取 MUST 走流式 RPC 并固定分片语义：单片上限 512 KiB，流式调用 MUST 在对象投递完成后由服务端关闭连接，MUST NOT 永久挂起。编译产物从监听器节点推向文件节点 MUST NOT 走对象读写 RPC，MUST 走文件节点数据面的一次性推送凭据链路（见 `file-transfer`），字节流 MUST NOT 经过 master。

#### Scenario: 编译产物按分片推送到文件节点

- **WHEN** 监听器节点编译出产物并按 master 下发的一次性凭据推送
- **THEN** 产物经文件节点数据面分片写入指定分区
- **AND** 凭据在握手通过时即被消费，产物不经过任何对象读写 RPC

### Requirement: 内部调用通过 metadata 携带 Bearer 令牌

所有内部 gRPC 调用 MUST 在 metadata 的 authorization 键上携带 `Bearer <token>` 形式的令牌。服务端 MUST 以拦截器同时校验一元调用与流式调用；缺失令牌或令牌不匹配时 MUST 拒绝该调用。进程间 gRPC MUST NOT 依赖传输层加密提供对端身份保证，节点身份 MUST 仅由令牌本身承担。

#### Scenario: 缺失或错误令牌被拒绝

- **WHEN** 客户端调用时未携带 authorization metadata
- **THEN** 服务端拦截器拒绝该调用，调用方收到 gRPC 错误而非业务响应
- **AND** 客户端携带了服务端接受的令牌
- **THEN** 请求进入业务处理并正常返回

## REMOVED Requirements

### Requirement: 进程间 RPC 传输使用 TLS 且校验对端证书链

**Reason**: 进程间传输的信任根来自部署级共享令牌 `rpc_token` 派生的 CA，而该令牌的缺省值是公开常量——默认部署下这层保护任何人都能自行复算，付出的代价却是"六份配置必须逐字节对齐同一个秘密"（改一次令牌要六进程一起重启）。部署级共享令牌与进程间 TLS 一并下线：全局只剩每节点自己的 16 位接入密钥，进程间通讯改为明文单令牌。

**Migration**: 由本变更新增的「进程间 gRPC 明文传输且不提供对端身份保证」取代。节点准入仍由 metadata Bearer 令牌承担，fail-closed 语义不变；控制台自签证书（`ssl.enabled`）与后门控制面 profile TLS 属另外两条链路，不受影响。
