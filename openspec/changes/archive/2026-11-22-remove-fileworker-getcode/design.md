# Design

## 设计取舍

### D1：直接删除固定路径，而不是给它加凭据

备选是保留 `/getcode` 并加一次性凭据或 HMAC 头，但这需要 C stager 也实现同样的凭据握手（当前 C 侧无 AES、无凭据协议），且固定路径本身仍是最容易被扫描与穷举的入口。文件节点已经有专为 C stager 设计的 RAPI[5] 分段通道（随机路由、CRC32 校验和链、诱饵响应），把载荷下发统一到它上面，既减少一个对外入口，也不新增协议。

代价是旧 stager 失去兜底：RAPI[5] 不可用时不再有任何下载通道。这是可接受的——兜底路径正是攻击者不需要任何信息就能命中的那一条。

### D2：`ResidentPayloadKey` 迁到 `common.go`

常量原来定义在被删除的 `getcode.go` 里，但 `stage.go`（RAPI[5]）与测试仍在用。迁到 `common.go` 并保留原注释语义：`windows` 是全量 Windows 载荷，`stager` key 保存 stager 加载器本身。

### D3：用路由表测试防回潮

`/getcode` 被删除后没有任何编译期约束阻止它被重新挂上。新增 `internal/fileworker/server_test.go` 直接检查 `newBeaconRouter` 的路由表：出现 `/api/v1/getcode` 即失败，同时确认 stage 路由与 curl 上传端点仍在。为此把路由装配从 `runBeacon` 抽成 `newBeaconRouter`，行为不变。

### D4：C stager 失败即退出

删除 legacy 后，`stage_download` 返回非 0 时 `main` 直接 `EXIT_FAILURE`，`MUST NOT` 执行任何未通过最终 CRC 校验的字节。响应缺少 `X-Stage-Total`（例如命中伪装页）按失败处理，不重试到别的路径。

## Non-Goals

- 不改造 RAPI[5] 的鉴权模型（仍是随机路由 + CRC 链，不引入凭据握手）。
- 不改 `payload_bind` 的缺省策略（仍为 `loose`），不改载荷内 RSA 公钥 / `PAYLOAD_KEY` 的派生与下发方式。
- 不引入新的载荷下发通道，不改 `shellcode/windows` 的生成、推送与常驻 key 语义。
- 不处理历史遗留的已投放 stager 的兼容性兜底（没有可用的兜底路径）。
