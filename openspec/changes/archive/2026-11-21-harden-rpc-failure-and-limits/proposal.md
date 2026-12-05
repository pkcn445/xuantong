# Proposal

## Why

一次 RPC 链路架构审查（master 编排层、五类 worker 服务端、SDK 共享底座、三条数据面）查出约 21 项缺陷。抛开单点实现问题，它们收敛到三个反复出现的根因，且三个根因都已经是**规范与代码长期脱节**的结果：

**其一，节点故障判定挂在一个手工维护的白名单上。**

master 用单一 `worker.last_error` 字段承载「节点是否可用」，而「这次失败算不算节点故障」由 `internal/master/registry/registry.go` 的 `isNodeAnswer` 判定——它枚举了 `NotFound`/`InvalidArgument`/`FailedPrecondition`/`AlreadyExists`/`PermissionDenied` 五个业务状态码，**其余一切错误码都被当成通信失败写进 `last_error`**，前端据此把节点显示成离线。

这份白名单漏一个状态码就是一个静默故障。已经漏了两个：

- `ResourceExhausted`：gRPC 客户端的实际收包上限是 gRPC 默认的 4 MiB（`sdk/rpc/auth.go` 只给服务端设了 16 MiB，`Dial()` 没设 `MaxCallRecvMsgSize`）。某台主机的任务日志一多，`GetTaskResults` 的全量响应就超 4 MiB → master 收包失败 → 节点被标成离线。一个主机的日志量问题，传染成整台监听器节点掉线。
- `Unimplemented`：旧版节点回「方法未实现」，同样被写成离线原因。

更糟的是白名单模型本身是**开错的默认值**：gRPC 每增加一个状态码，默认落点就是「节点故障」。未来新增任何一个我们没预料到的码，节点又会被误标离线——而这类故障的症状是「节点莫名离线」，排查成本极高。

同时，规范基线与代码已经打架：`openspec/specs/worker-registry/spec.md` 的「调用结果写回台账用于呈现节点可用性」写的是「失败时 MUST 记录失败原因原文」，没有任何「业务应答不算故障」的例外；而代码与 `CLAUDE.md` 早已按「业务应答不算离线」实现。这条语义必须被写进规范，而不是继续留在代码的注释里。

**其二，节点侧资源没有上限，单个操作员或一次外部连接就能放大到打爆节点。**

- 监听器节点的单主机任务队列无条数与字节上限（`hostmgr.Queue`），而任务内容本身可以很大（0xA8 插件参数是 base64，可达数 MB）。主机心跳仍在线但不取任务时（进程挂起、TCP 半开），连续下发即可让节点内存无界增长——只需 `host:op` 权限，却能连带打掉该节点上的全部受控主机。
- 文件节点的操作员直传面（`:27002`）**没有任何请求体上限**（curl 面有 `httplimit.MaxBytes`，操作员面没有），持 `file:op` 凭据者可把节点磁盘写满；分片序号 `index` 只校验 `>= 0`，`index=1073741824` 会在 1 TiB 处写出表观 1 TB 的稀疏文件。
- 数据面会话表超过 1024 条时**整体清空**（`beaconapi/sessionRegistry.put`），而过期会话在 `get()` 里只判过期不删除——一次批量会话就能把**所有**客户端的在途会话一次性作废。
- nc 反弹端口对外暴露（compose 默认发布 4444），每接入一条裸 TCP 就无条件写一行 `nc_host`，没有任何速率或条数限制，只有操作员手工删除一条路径。扫描器持续建连/断开即可让节点库无限增长，随后 `ListHosts` 全量回灌 master。

**其三，代码偏离了规范已经写明的行为。**

- 浏览器直传（控制台文件管理页的上传/下载）在**浏览器里根本发不出去**：文件节点操作员面的 CORS 预检响应是 `Access-Control-Allow-Headers: Content-Type, Authorization`，不含 `X-VB-Cred`；而前端按 `docs/rpc-spec.md` §5 与 `file-transfer` 能力的约定，把凭据放在 `X-VB-Cred` 请求头里跨源请求。带自定义头的跨源请求必须先过预检，浏览器按 Fetch 规范直接拒绝。前端 e2e 用 `page.route` 拦截 `/api/v1/**`，永远碰不到文件节点，所以测试也测不出来。
- 操作员 PUSH 的对象 key **可由调用方指定**：`GrantOperatorAccess` 只在 key 为空时才服务端生成，而 master 把前端的 `id` 无条件透传成 `ObjectKey`。配合直传面写句柄缺 `O_TRUNC`、收尾不截断，操作员可以就地覆盖他人文件，得到「前半新、后半旧」的混合文件，而元数据（文件名/大小/上传者）完全不变。这与 `docs/rpc-spec.md` §5 和 `file-transfer` 能力里「上传方向由服务端生成对象 key」「浏览器不可自行指定对象 key」直接冲突。

不做的后果：节点在线状态无法作为运维依据（一个主机的日志量能让整个监听器节点显示离线）；单个低权限操作员或一次外部扫描即可让节点 OOM 或磁盘写满；浏览器直传这条主链路处于不可用状态，而所有自动化测试都看不到它。

## What Changes

### 1. 节点故障判定改为「默认已应答」

- master 侧的 `isNodeAnswer` 白名单**反转**为 `isNodeFault` 显式枚举：只有 `UNAVAILABLE` / `DEADLINE_EXCEEDED` / `CANCELED` / `UNAUTHENTICATED` / `UNKNOWN` 算通信失败；其余一切（含 `RESOURCE_EXHAUSTED`、`UNIMPLEMENTED`、`INTERNAL`、业务类状态码）一律算「节点已应答」，只刷新最后成功时间，**不写失败原因、不改变在线状态**。
- 新增的状态码默认落在「已应答」一侧；通信失败集合以显式枚举维护。
- 规范侧修订 `worker-registry` 的「调用结果写回台账用于呈现节点可用性」，把这条语义写成 requirement（当前基线文本与代码早已脱节）。

### 2. gRPC 客户端收包上限与服务端对齐

- `sdk/rpc` 的 `Dial()` 补 `grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(MaxMessageSize))`，客户端收包上限从 4 MiB 提到与服务端一致的 16 MiB。

### 3. 节点侧写入与资源上限（内置常量，零配置面变更）

- 监听器节点：单主机任务队列加条数与字节上限，超限时 `SendCommand` 返回可读错误。
- 文件节点：操作员直传面加请求体上限；分片序号加硬上限；分片上传收尾按实际写入长度截断（覆盖写不留旧尾巴）。
- 文件节点：数据面会话表改为按过期时间逐条淘汰，不再整体清空。
- nc 节点：离线主机历史设保留上限，超限时淘汰最早上线且已离线的记录；在线记录不淘汰。

### 4. 直传面契约回归规范

- 文件节点 `GrantOperatorAccess` 的 PUSH 分支**忽略**调用方指定的 `object_key`，一律服务端生成。
- 规范侧新增 `file-transfer` 的「操作员直传面有写入上限且不留残缺内容」，并把「客户端指定的对象 key 被忽略」写成显式要求。

### 5. 顺带修掉同链路上的一批同源缺陷

- 监听器节点 `SendCommand` 改为**先落库成功再入队**（现在落库失败时任务照样被执行，但操作员看到「下达失败」、结果无处回写）。
- 监听器节点生成路径的编译锁与状态还原改用 `defer`（现在一次 panic 永久锁死该节点的生成能力，且 builder 状态停在失败请求的目标值上）。
- proxy 节点幂等创建对 `bind_error` 转发返回失败与可读原因（现在返回「成功」并回显转发 key，但监听器根本没起来，控制台却显示一切正常）。
- 终端节点的帧解密判据区分「解密失败」与「合法空明文」，并去掉硬编码的 `"exit"` 魔术字符串（它劫持终端输入通道，粘贴 `exit` 即杀会话）。
- nc 节点升级失败路径的租约清理不再以 `s.pending` 是否仍指向自己为前提（并发路径可能已改掉它，留下 `used=true` 的孤儿租约占住主机到 TTL 结束）。
- 监听器节点的会话密钥恢复路径修复竞态（恢复失败时返回的是一把「并未成为会话密钥」的旧密钥，导致一次心跳或结果回报被丢弃）。

### Capabilities

#### New Capabilities

（无。）

#### Modified Capabilities

- `worker-registry`: 修订「调用结果写回台账用于呈现节点可用性」——区分「节点已应答」与「通信失败」，只有后者写失败原因并翻转在线态；判定默认落在「已应答」。
- `nc-listener`: 修订「裸 nc 通道的信任边界明确」——v1 仍不做来源白名单、加密与连接数限制，但**离线主机历史设保留上限**。
- `file-transfer`: 新增「操作员直传面有写入上限且不留残缺内容」——请求体与分片序号有上限、覆盖写不留旧尾巴、上传方向的对象 key 一律由文件节点生成。

## Impact

- **协议面**：**无 proto 变更**。`sdk/proto/*.proto` 与 `docs/rpc-spec.md` 的方法签名、消息字段、路由下标、任务类型全部不动；本次只改既有方法的行为与既有字段的取值口径。
- **控制面（master ↔ worker，gRPC）**：
  - `internal/master/registry/registry.go`：错误分类反转、主机归属扫描改为逐节点独立超时。
  - `internal/master/api/builder.go`：生成链路改用「可选方法不污染离线原因」的调用方式。
  - `internal/master/api/filemgr.go`：PUSH 方向不再透传调用方指定的对象 key。
  - `internal/httpworker/rpcserver/`：任务下发顺序、生成路径的锁与状态还原、数据面路由长度校验。
  - `internal/fileworker/rpcserver/`：PUSH 对象 key 服务端生成、产物登记校验对象存在、流式写入的收尾与失败清理。
  - `internal/proxyworker/forward/manager.go`：幂等创建对 `bind_error` 的判定。
- **数据面（浏览器 / 后门 ↔ 目标节点）**：
  - `internal/fileworker/api/object.go`：请求体与分片序号上限、覆盖写截断。
  - `internal/fileworker/beaconapi/handshake.go`：会话表逐条淘汰。
  - `internal/ptyworker/pty/pty.go`：帧解密判据、零长度输入帧、去掉 `"exit"` 魔术字符串。
  - `internal/ncworker/hub/hub.go`：租约清理、离线历史保留上限。
- **后门模板（Beacons）**：`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Windows,ShellCode/Linux}/core/pty.go` 的终端帧解密判据同步修改。**后端侧行为变更需重新编译并重新部署载荷才生效**，存量载荷仍按旧逻辑运行。`tools/aestools.go` 不动——`cipher_parity_test.go` 守护它与 `pkg/crypto/crypto.go` 逐字节一致，且所需的安全版解密函数已存在。
- **SDK 分发面**：`sdk/rpc/auth.go` 与 `sdk/internal/node/node.go`。`sdk/` 是独立模块，主仓以 `replace` 引用并 vendor 了它，改完必须回主仓根执行 `go mod vendor` 同步副本。
- **配置面**：**无变更**。新增上限全部为内置常量，不改 `http_bind_worker.json` / `fileworker.json` / `master.json` 的结构，不影响第三方 SDK 的配置结构。
- **前端**：**无变更**（本次不引入任务日志分页，那属于独立改动）。
