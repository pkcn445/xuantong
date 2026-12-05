---
id: worker-nc
type: project
title: NC 反弹主机节点
---

# 项目提示词：NC 反弹主机节点（`kind=nc`，`spec=nc/v1`）

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目与功能包。
- 本项目 RPC 面较小，**工作重点是裸 TCP 接管 + 操作员终端数据面 + 单占用/接入凭据语义**。
- 字段语义以 [`spec/rpc/ncworker.md`](../../spec/rpc/ncworker.md)、[`spec/rpc-contract.md`](../../spec/rpc-contract.md) 与 [`proto/ncworker.proto`](../../proto/ncworker.proto) 为准；数据面细节见 [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §5.4。
- 动手前向开发者复述：6 个必需方法 + 2 个可选方法 + 裸 TCP/WS 数据面，确认后开始。

## 1. 目标与交付物

实现一个 **NC 节点**：在配置的多个裸 TCP 端口上接管 `nc` 反弹 shell，把每次连接登记为一条主机记录（反弹 IP/端口、监听端口、上线时间、备注、在线状态）；操作员浏览器凭一次性凭证直连本节点的 WebSocket 终端端点，**字节流不经 master**。

交付物：节点二进制（`RunCLI`）+ 裸 TCP 监听 + 操作员 WS 数据面 + 配置说明 + 交付说明。

最低合规 L2。

## 2. 开工前必读

1. [`ai/master-contract.md`](../master-contract.md)。
2. [`spec/rpc-contract.md`](../../spec/rpc-contract.md) —— 通用规则与错误语义。
3. [`spec/rpc/ncworker.md`](../../spec/rpc/ncworker.md) —— 8 个方法（必需 6 + 可选 2）。
4. [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §5.4 —— 裸 TCP 接管、接入鉴权、WS 终端、单占用、降级。
5. 功能包：`capability-manifest`、`nc-ops`（终端数据面 + 两个可选方法）。

## 3. 必须实现的 RPC（`ncworker.Service`，6 个必需方法）

| 方法 | 要点 |
|---|---|
| `ListHosts` | `alive_only` 过滤；在线 + 离线历史；按在线优先、`connected_at` 倒序；离线历史有上限（参考 2000，超出淘汰最早上线且已离线的记录） |
| `SetHostRemark` | 空备注清空；记录不存在 `ok=false` |
| `CloseHost` | 关闭该主机的裸 TCP、置离线、断开占用；历史保留；已离线可幂等 |
| `RemoveHost` | 只允许删除**离线**记录；在线记录必须拒绝（先 `CloseHost`） |
| `CreateOperatorSession` | 校验主机在线 → **原子预占**（同一主机同一时刻只允许一个操作员）→ 铸发 32 位一次性 `operator_token`（TTL 有界）→ 返回 `ws_addr` |
| `GetStatus` | 由 SDK 组装；`meta_json` 必须含 `public_addr`、`route_path`、`shell_ports` |

关键约束：

- `NcHostMsg.id` 是连接级 UUID，非空唯一；同 IP 重连创建新记录，不按 IP 合并。
- `operator_token` 由密码学随机源铸发、单次使用、与 `host_id` 绑定，**只在本次应答回显一次**；不得等于 `access_key`。
- 已占用时拒绝新操作员，**不得顶掉**既有占用。
- 业务失败一律 `ok=false` + 可读原因；不得用 gRPC 错误码。
- 裸 nc 通道没有加密/主机标识；不得把反弹端自报内容当可信身份。

## 4. 装配方式

```go
opts := ncworker.Options{
    ConfigPath: "./nc_sdk.json",
    Name:       "my-nc",
    PublicAddr: "10.0.0.5:27005", // 操作员数据面对外地址 -> meta_json.public_addr
    Listen:     ":27005",         // 操作员 WS 本地监听（SDK 不启动服务）
    RoutePath:  "/nc/8f3c1d2e",   // 终端端点随机路径，重启复用
    ShellPorts: []int{4444, 5555},// 裸 TCP 反弹监听端口 -> meta_json.shell_ports
}
err := ncworker.RunCLI(context.Background(), myService{}, opts)
```

配置文件字段：`name`、`rpc_listen`、`rpc_addr`、`public_addr`、`listen`、`route_path`、`shell_ports`、`keys.access_key`。端口冲突/越界时进程应拒绝启动。

## 5. 数据面实现要点（必做）

1. **裸 TCP 监听**：在 `shell_ports` 每个端口 accept；读首行（≤128 字节、8 秒超时）：
   - 若实现了 `CreateAccessCredential`：首行必须是 `XVB1 <token>\n`，校验通过后**剥离该行**再登记主机；校验失败/超时/非凭据行 → 关闭连接，不写主机记录、不建会话；端口不匹配不消费凭据。
   - 未实现接入凭据时：连接即登记（规范允许，但要如实说明没有接入鉴权）。
2. **主机记录**：连接级 UUID、远端 IP/端口、监听端口、上下线时间、`alive`、备注、占用状态、累计字节；连接断开置离线并保留历史；进程重启把遗留 `alive=1` 记录置离线。
3. **操作员 WS 终端**：`ws://<public_addr><route_path>?type=c&key=<operator_token>`；文本帧是输入，二进制帧是原始输出；没有 resize 控制帧；worker **不解释** `exit`；关闭 WS 只 detach，不关闭反弹 shell（终止必须 `CloseHost`）。
4. **输出缓存与回放**：始终 drain 裸 TCP，输出进入有界 ring buffer（参考 64 KiB）供挂载回放；某操作员写队列拥塞时断开该操作员，不阻塞反弹端。
5. **单占用**：铸发凭证时原子预占；挂载成功转为已挂载；操作员断开、主机下线或凭证过期释放占用。`ReleaseOperatorSession` 只按凭证释放**未挂载**预占。
6. **限流与容量**：端口对公网开放，建议实现来源 IP 令牌桶、在线槽位封顶、并发认证封顶（参考值见 `docs/rpc-spec.md` §5.4），避免连接洪水顶掉真实主机。

## 6. 实施步骤（逐步验收）

1. **骨架**：Go 模块 + `replace xuantong/sdk`；实现空 `Service`；`RunCLI` 启动并打印密钥。
   - 验收：`workercheck -kind nc` 退出 0（形状级）。
2. **裸 TCP 接管**：多端口 accept、连接记录、离线历史、重连新记录、重启清理。
   - 验收：`nc` 连上后 `ListHosts` 出现在线记录；断开后变离线；重启后不虚假在线。
3. **操作员会话**：单占用、token 铸发、WS 挂载、输入/输出、detach、`CloseHost`。
   - 验收：同一主机第二个操作员被拒；关闭 WS 后 shell 仍活；`CloseHost` 后连接断开且变离线。
4. **可选能力**：按 `ai/packs/nc-ops.md` 实现 `ReleaseOperatorSession`、`CreateAccessCredential`。
   - 验收：释放只认凭证、幂等；`XVB1` 接入鉴权通过后主机才登记；凭据单次/10 分钟上限/不落库。
5. **联调 master**：添加节点、探活；操作员在 NC Tab 打开终端、备注、下线、删除。
   - 验收：master 侧任务日志与节点状态一致；凭证/WS 地址不出现在日志。
6. **收尾**：`go test ./...`、`workercheck`、交付说明。

## 7. 验收清单

- [ ] `go build ./...` / `go vet ./...` / `go test ./...` 通过；
- [ ] `workercheck -kind nc` 退出码 0；
- [ ] `meta_json` 含 `public_addr`/`route_path`/`shell_ports`；
- [ ] 同一主机单占用不被顶掉；token 32 位 hex、单次、不日志；
- [ ] `CloseHost` 真正关闭裸 TCP；`RemoveHost` 拒绝在线记录；
- [ ] 接入凭据：首行 `XVB1 <token>` 校验、剥离、单次、10 分钟上限、只在铸发响应出现；
- [ ] master NC Tab 完成终端交互与下线/删除操作。

## 8. 常见错误

- `CreateOperatorSession` 允许两个操作员同时占用同一主机。
- token 固定/复用/等于 `access_key`；`ListHosts` 回显 token。
- `CloseHost` 只改数据库状态、不关裸 TCP。
- `RemoveHost` 允许删除在线记录。
- `ReleaseOperatorSession` 只凭 `host_id` 释放、不校验凭证（会把单占用退化成可抢）。
- 接入凭据落库、写日志、出现在列表；或首行凭据不剥离导致回显进操作员终端。
- 未实现接入凭据却声称有接入鉴权。
