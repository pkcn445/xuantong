---
id: worker-proxy
type: project
title: 端口转发代理节点
---

# 项目提示词：端口转发代理节点（`kind=proxy`，`spec=proxy/v1`）

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目与功能包。
- 字段语义以 [`spec/rpc/proxyworker.md`](../../spec/rpc/proxyworker.md)、[`spec/rpc-contract.md`](../../spec/rpc-contract.md) 与 [`proto/proxyworker.proto`](../../proto/proxyworker.proto) 为准；数据面细节见 [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §5.5 与 [`spec/beacon-development.md`](../../spec/beacon-development.md) §8。
- 动手前向开发者复述：7 个必需方法 + 6 个可选方法 + 模式/出口矩阵 + 控制/数据隧道 + 外部客户端凭据，确认后开始。

## 1. 目标与交付物

实现一个**端口转发代理节点**：

- 操作员指定监听端口（或让节点推荐空闲端口）与出口方式，你绑定监听端口并铸发 per-forward 的 16 位转发 key；
- master 把控制 WS 地址、转发 key、目标、转发 ID、**模式**与**传输方式**作为 `0xB5` 任务下发给后门；
- 后门凭 16 位 key 建立控制隧道，外部客户端流量经加密数据 WS 到达目标；
- **转发字节流经后门与代理节点的数据隧道，不经过 master**；
- 外部客户端使用转发端口前，必须先凭**客户端凭据**换一张绑定源 IP 的短期票据（或对 SOCKS5 监听口用用户名/口令认证）。

**两种监听模式**：

| `mode` | 语义 |
|---|---|
| `port`（缺省） | 固定目标：监听口是裸 TCP，只把连接转发到 `target` |
| `socks5` | RFC 1928 CONNECT 动态目标：每个 CONNECT 的目标经控制帧 `open` 下发给后门；支持 RFC 1929 用户名/口令（用户名=转发 ID、口令=`client_key`）或源 IP 票据认证 |

**三种出口（`exit_mode`）**：

| `exit_mode` | 谁去拨目标 | 依赖 |
|---|---|---|
| `beacon`（缺省） | 后门 | 后门 caps 含 `proxy_stream_key_v1`（socks5 另需 `proxy_socks_v1`；lateral 传输另需 `proxy_relay_v1`） |
| `worker` | 本代理节点本机 | 节点声明 `upstream_v1`（本机出口与上游出口同一特征） |
| `upstream` | 上游代理节点的 SOCKS5 出口 | 节点声明 `upstream_v1`，并已建互联通道 |

**传输方式（`relay_transport`）**：`direct`（缺省，后门直拨）/ `lateral`（经横向链路 `OPEN(connect)` 承载控制与数据 WS，仅内网叶子后门）。

交付物：节点二进制（`RunCLI`）+ 控制/数据 WS 数据面 + 转发监听 + 配置说明 + 交付说明。

最低合规 L2；实现任一可选能力要 L3（可选方法未实现必须回 `UNIMPLEMENTED`）。

## 2. 开工前必读

1. [`ai/master-contract.md`](../master-contract.md)。
2. [`spec/rpc-contract.md`](../../spec/rpc-contract.md) —— 通用规则；`CreateForward` / `CreateUpstreamLink` 幂等要求。
3. [`spec/rpc/proxyworker.md`](../../spec/rpc/proxyworker.md) —— 13 个方法（必需 7 + 可选 6）的完整语义。
4. [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §5.5 —— 控制隧道、数据 WS、密钥、客户端凭据换票。
5. [`spec/data-plane-cipher.md`](../../spec/data-plane-cipher.md) —— v3 密文与 AAD（代理面内容标识 = stream token）。
6. 功能包：`capability-manifest`、`proxy-tunnel`。

## 3. 必须实现的 RPC（`proxyworker.Service`，7 个必需方法）

| 方法 | 要点 |
|---|---|
| `CreateForward` | **按 `forward_id` 幂等**：同 ID 同参数返回既有记录与同一把 key，不重复绑定端口/不换 key；同 ID 不同参数 `ok=false` 冲突；端口必须在 `port_min`–`port_max` 且未占用；`mode`/`exit_mode`/`upstream_link_id`/`relay_transport` 取值与组合必须校验（非法组合 `ok=false`，如 `relay_transport=lateral` 配非 `beacon` 出口）；返回 `control_ws_addr`、16 位 `access_key`、`public_addr`、`client_key`、实际生效的 `mode`/`exit_mode`、`status` |
| `CloseForward` | 停止监听、关闭隧道、状态置 closed，**记录保留**；幂等 |
| `RemoveForward` | 关停并删除记录（创建失败回滚/清理）；不存在可幂等 |
| `ListForwards` | `alive_only` 过滤；**不得返回 `access_key` / `control_ws_addr` / `client_key`**；带回 `mode`/`exit_mode`/`upstream_link_*`/`socks5`/`relay_transport` 展示字段 |
| `SetForwardRemark` | 空备注清空；不存在 `ok=false` |
| `GetForwardTask` | 只对 **active、`exit_mode=beacon` 且控制隧道尚未连接** 的转发返回**六段**内容：`控制WS地址\|16位key\|目标地址或 -\|转发ID\|模式\|传输方式`（与 0xB5 逐字一致）；`mode=socks5` 时目标段固定 `-`；`exit_mode=worker/upstream` 返回可读的「该转发不依赖后门，无需重新下发」 |
| `GetStatus` | 由 SDK 组装；`meta_json` 含 `public_addr`/`route_path`/`forward_bind`/`forward_public_host`/`port_min`/`port_max`，`features` 必须含 `proxy_stream_key_v1` |

关键约束：

- `access_key` 必须 16 位、密码学随机、仅绑定这一条转发；只在 `CreateForward` 与 `GetForwardTask` 应答中出现；不得写入列表/日志/`meta_json`/错误信息。
- `client_key` 必须 128 位随机（密码学随机源）、绑定这一条转发；只在 `CreateForward` 与 `GetClientKey` 应答中出现，列表/日志/错误信息不得回显。
- 节点自身的 gRPC `access_key` **不得**用于转发，也不得下发给后门。
- `mode=port` 监听口不得允许调用方在连接期改目标；`mode=socks5` 的目标只允许来自合法 SOCKS5 CONNECT（或 `ProbeForwardTarget` 探测）。
- 关闭/删除必须让对应转发 key 与客户端凭据立即失效。

## 4. 可选 RPC（`proxyworker` 可选接口，6 个）

| 方法 | SDK 接口 | 语义要点 |
|---|---|---|
| `GetClientKey` | `ClientKeyProvider` | 取回外部客户端凭据；只对有客户端凭据的转发生效，存量转发返回可读失败（不回落无鉴权） |
| `ProbePort` | `PortProber` | `port=0` 在 `port_min–port_max` 内推荐空闲端口；`port>0` 校验是否可用（越界/节点保留端口/已被转发占用/试绑失败都给可读原因）；「不可用」是 `ok=true + available=false + reason`，不长期占用端口 |
| `ProbeForwardTarget` | `ForwardTargetProber` | 探测一条 **active** 转发的目标可达性：`mode=socks5` 以 SOCKS5 客户端 CONNECT 到 `target`；`mode=port` 的 `target` 必须等于该转发自己的固定目标（节点为自身回连地址自签票据、连本机监听口探测，`exit_mode=worker/upstream` 以直拨成功为可达）。返回 `rtt_ms`，不得改变转发记录/状态 |
| `CreateUpstreamLink` | `UpstreamLinkProvider` | 建「代理节点互联通道」：`link_id` 幂等；`peer_addr` 是上游 SOCKS5 出口，`peer_forward_id` 是上游 `mode=socks5`/`exit_mode=worker` 转发 ID，`username=peer_forward_id`、`password=上游 client_key`；`password` MUST 用节点 `local_key` 加密落库、不回显；创建后必须做一次 SOCKS5 握手 + CONNECT 验证，失败 `ok=false` 供 master 回滚 |
| `ListUpstreamLinks` | `UpstreamLinkProvider` | 只返回元数据与运行状态（`status`/`last_error`/流量），**MUST NOT** 返回 `password` |
| `RemoveUpstreamLink` | `UpstreamLinkProvider` | 删记录并关闭该通道上的上游连接；被 active 转发引用时 `ok=false`；不存在可幂等 |

未实现的可选能力必须回 `codes.Unimplemented`，master 走降级路径（不写台账离线原因）。实现了就必须在能力清单声明对应操作、并在 `features` 声明对应特征（见下节）。

## 5. 特征（`meta_json.features`）与门控

| 特征 | 何时声明 | 不声明时 master 行为 |
|---|---|---|
| `proxy_stream_key_v1` | **必需**：支持 per-stream 密钥 | fail-closed，不编排端口转发 |
| `socks5_v1` | 监听口支持 SOCKS5 动态目标（实现 `mode=socks5`） | fail-closed：拒绝创建 `mode=socks5` 转发 |
| `upstream_v1` | 支持本机出口与互联通道（`exit_mode=worker/upstream`、实现 `UpstreamLinkProvider`） | fail-closed：拒绝 `exit_mode=worker/upstream` 与互联通道编排 |
| `port_probe_v1` | 实现 `PortProber` | 新建转发的端口推荐/校验入口降级为手填端口 |

规则：**实现与声明必须一致**。SDK 启动期会校验「端口探测/互联通道特征 ↔ 可选接口」的一致性；`socks5_v1` 属数据面行为，由使用者自己保证声明与实现相符。能力清单里的可选操作（`proxy.port.*`/`proxy.forward.probe`/`proxy.link.*`）由 SDK 按实际接口自动裁剪，不需要手写。

主机侧 caps 由 master 前置检查：`proxy_stream_key_v1`（所有转发）、`proxy_socks_v1`（socks5 模式）、`proxy_relay_v1` + 主机是内网叶子（lateral 传输）。

## 6. 装配方式

```go
opts := proxyworker.Options{
    ConfigPath:        "./config.json",
    Name:              "my-proxy",
    PublicAddr:        "10.0.0.5:27006", // 控制/数据隧道对外地址
    Listen:            ":27006",         // 隧道本地监听（SDK 不启动服务）
    RoutePath:         "/proxy/8f3c1d2e",// 隧道端点随机路径，重启复用
    ForwardBind:       "0.0.0.0",        // 转发监听绑定地址
    ForwardPublicHost: "10.0.0.5",       // 外部访问展示主机
    PortMin:           20000,
    PortMax:           60000,
    // 必需特征 + 按实现追加可选特征
    Features: []string{
        workersdk.FeatureProxyStreamKeyV1,
        workersdk.FeatureSocksV1,     // 实现 mode=socks5 时
        workersdk.FeatureUpstreamV1,  // 实现本机/上游出口时
        workersdk.FeaturePortProbeV1, // 实现 PortProber 时
    },
}
err := proxyworker.RunCLI(context.Background(), myService{}, opts)
```

配置文件字段：`name`、`rpc_listen`、`rpc_addr`、`public_addr`、`listen`、`route_path`、`forward_bind`、`forward_public_host`、`port_min`、`port_max`、`keys.access_key`。互联通道 `password` 的本地加密密钥由实现者自管（SDK 不提供 `keys.local_key` 字段；等价于内置实现的同名配置，且 MUST NOT 轮换）。

## 7. 数据面实现要点（必做）

先读 [`ai/packs/proxy-tunnel.md`](../packs/proxy-tunnel.md)，再实现：

1. **控制隧道**：后门连 `ws://<public_addr><route_path>`，首帧 `hello|proxyv1[|<密文版本>]`；节点校验 16 位转发 key 后回 `ready|<forward_id>|<listen_port>[|<节点密文版本>]`。
2. **外部客户端接入**：固定目标转发校验源 IP 票据；SOCKS5 监听口按 RFC 1928 实现 CONNECT（只支持 `0x01`，BIND/UDP 回 `0x07`），认证用 RFC 1929 或票据。**授权必须在发送 `open` 之前完成**，未授权连接不得触发后门向目标拨号。
3. **open 控制帧**：`mode=port` 为 `open|<stream_token>|<stream_key>`；`mode=socks5` 为 `open|<stream_token>|<stream_key>|<target>`；协商 v3 时末尾追加密文版本。后门拨号失败回 `error|<stream_token>|<reason>`，节点只更新 `last_error`、不改状态。
4. **数据帧**：按 stream 加密；v3 用 AAD `vb3|req|rsp|<stream_token>`；双方声明 v3 后必须拒收更弱格式；未声明时回落 AES-128-CBC（v1/v2 形态）。
5. **半关闭**：任一方向 EOF 发 `vbfwd1:fin` 文本帧。
6. **生命周期**：控制断开保持监听并 5 秒重试同一 key；`4001/4002/4003` 或握手 `401` 永久退出（转发已撤销/key 已换）。
7. **出口**：`beacon` 由后门拨目标；`worker` 由本机拨目标；`upstream` 经互联通道走上游 SOCKS5 出口；`relay_transport=lateral` 时控制与每条数据 WS 都经 `OPEN(connect, 代理节点 host:port)` 承载（`wss:` 回报不支持）。
8. **客户端凭据换票**：外部客户端凭 `GetClientKey` 返回的 128 位 hex 客户端凭据，先换一张**绑定来源 IP 的短期票据**（TTL 60 秒、单次使用、内存态），才能使用固定转发端口；没有票据或票据失效一律拒绝；**存量转发（无客户端凭据）按未授权处理，不回落无鉴权**。

## 8. 实施步骤（逐步验收）

1. **骨架**：Go 模块 + `replace xuantong/sdk`；实现空 `Service`；`RunCLI` 启动并打印密钥。
   - 验收：`workercheck -kind proxy` 退出 0（形状级）。
2. **转发台账与幂等**：`CreateForward`/`CloseForward`/`RemoveForward`/`ListForwards`/`SetForwardRemark` + 端口区间校验 + 幂等 + 模式矩阵校验。
   - 验收：同 ID 重试 key 不变；重复绑定失败；列表不含 key；关闭后 key 失效；非法模式组合被拒。
3. **转发监听与隧道**：按 `target`/SOCKS5 绑定端口、控制 WS、数据 WS、stream 加密、半关闭、重试/永久退出码。
   - 验收：用模拟后门 + 外部 TCP 客户端打通一次转发；SOCKS5 CONNECT 打通一次；断开/重连行为符合规范。
4. **端口探测与目标探测**：`ProbePort` + `ProbeForwardTarget`（port/socks5 两种模式）。
   - 验收：推荐端口不占坑；检查越界/占用返回可读原因；probe 不改转发状态。
5. **客户端凭据与互联通道**：`GetClientKey` + 换票 + 票据校验（IP 绑定、单次、TTL）；`CreateUpstreamLink`/`ListUpstreamLinks`/`RemoveUpstreamLink`（加密落库、创建即验、列表无凭据）。
   - 验收：无票据连接被拒；票据只能用一次；源 IP 不符被拒；列表不含 password；创建失败可回滚。
6. **联调 master**：添加节点、探活；创建转发（两种模式、三种出口）、重新下发、关闭、删除；在在线主机上实际建立 0xB5；端口推荐、TOP 编排探测。
   - 验收：外部客户端能访问目标；控制台列表/统计正确；key 不出现在日志/列表；模式/出口字段正确回显。
7. **收尾**：`go test ./...`、`workercheck`、交付说明。

## 9. 验收清单

- [ ] `go build ./...` / `go vet ./...` / `go test ./...` 通过；
- [ ] `workercheck -kind proxy` 退出码 0（实现可选方法应 L3）；
- [ ] `CreateForward` 同 ID 幂等、key 16 位随机；列表不含 `access_key`/`control_ws_addr`/`client_key`；
- [ ] `GetForwardTask` 六段内容正确，且只对 active、`exit_mode=beacon`、未连接开放；`worker/upstream` 返回「无需重新下发」；
- [ ] `meta_json` 五字段 + `features` 含 `proxy_stream_key_v1` 与所实现能力的特征；
- [ ] 控制/数据隧道实机通过；v3 协商与 fail-closed 生效；SOCKS5 CONNECT 与固定目标转发各跑通一次；
- [ ] 外部客户端无票据/票据失效被拒；SOCKS5 监听口未认证不触发 `open`；存量转发不回落无鉴权；
- [ ] 互联通道：password 加密落库、创建即握手验证、列表与日志无凭据；
- [ ] 关闭/删除后转发 key 立即失效。

## 10. 常见错误

- 同 `forward_id` 重试时重新绑定端口或换 key / 换 `client_key`。
- `ListForwards` 回显 `access_key` / `control_ws_addr` / `client_key`。
- `GetForwardTask` 对已连接/已关闭的转发仍返回内容，或仍按四段拼装（应为六段，旧四段只作兼容）。
- 允许区间外端口或已被占用端口；`ProbePort` 为「检查可用」长期占坑。
- 未声明 `proxy_stream_key_v1` 却实现 per-stream 密钥；实现 socks5/upstream 却不声明对应特征（master 不编排）。
- 外部客户端无需换票即可使用固定转发端口；SOCKS5 监听口在发 `open` 前未完成认证。
- `mode=port` 的监听口把任意 SOCKS5 报文当业务数据转发，或反过来把固定转发当 SOCKS5 处理。
- `CreateUpstreamLink` 明文保存 password、回显 password 或跳过握手验证。
- `relay_transport=lateral` 在主机不是内网叶子或缺失 `proxy_relay_v1` 时仍被接受。
- 节点 `access_key` 被当作转发 key 下发。
