# PtyWorkerService（终端节点）

终端节点承载**超级终端**的会话中继：浏览器与被控端各自直连本节点的终端 WebSocket 端点，节点按会话标识把两条连接对接成双向管道。**字节流不经 master，也不经本 RPC 服务。**

## 1. 身份

| 项 | 值 |
|---|---|
| 服务 | `vb.PtyWorkerService` |
| `kind` | `pty` |
| `spec` | `pty/v1`（固定） |
| 必需特征 | `dp_key_v1`（终端面会话密钥模式） |

## 2. 方法表

| # | 方法 | 请求 → 应答 | 必需 | 说明 |
|---|---|---|---|---|
| 1 | `GetStatus` | `Empty → WorkerStatus` | 是 | 探活与身份发现；由 SDK 组装 |
| 2 | `CreateSession` | `CreateSessionReq → CreateSessionRsp` | 是 | 预建会话并铸发双侧凭证 |
| 3 | `CloseSession` | `SessionIdReq → Ack` | 是 | 主动结束会话，回收凭证 |

方法总数 3，全部必需，无可选方法。

## 3. `CreateSession`

请求：

| 字段 | 语义 |
|---|---|
| `host_id` | 目标主机 ID（审计与日志） |
| `username` | 申请操作员（审计绑定） |
| `role` | `admin` / `operator`（仅展示/审计） |
| `ttl_seconds` | 会话 TTL；0 取节点缺省 |

应答：

| 字段 | 语义 |
|---|---|
| `ok` / `message` | 业务结果 |
| `session_id` | 会话标识，浏览器与被控端配对用 |
| `ws_addr` | 终端端点对外 WebSocket 地址（如 `ws://1.2.3.4:27004/<前缀>/<uuid>`） |
| `beacon_key` | 后门侧会话密钥：**32 位十六进制**（解码 16 字节） |
| `operator_token` | 操作员侧凭证（交给浏览器） |
| `expires` | 过期时间（Unix 秒） |

强制要求：

- `ws_addr` MUST 是浏览器与被控端都能直接拨号的绝对地址（含 scheme 与主机端口），MUST NOT 是相对路径。
- `beacon_key` MUST 为 32 位十六进制、由节点按会话铸发（密码学随机源），MUST NOT 复用、MUST NOT 由部署级秘密派生。
- `operator_token` MUST 单次使用、短 TTL、与 `session_id` 绑定；MUST NOT 与 `beacon_key` 相同。
- 两侧凭证 MUST 各自单次使用、先到先配对；凭证被消费后 MUST 失效。
- `beacon_key` 只允许出现在本次 `CreateSession` 应答中；节点 MUST NOT 把它写入日志、列表或后续查询应答。
- 节点 MUST NOT 把自身 `access_key` 下发给被控端或浏览器。
- 会话 TTL 到期、任一端断开、`CloseSession` 调用都会结束会话；节点 SHOULD 回收另一侧凭证。
- 业务失败（如不支持的主机、凭证容量满）返回 `ok=false` + 原因，不得用 gRPC 错误。

## 4. `CloseSession`

请求 `{session_id}`；节点 MUST 结束该会话、关闭两侧连接（若已接入）并使未消费凭证失效。

- 会话不存在时 SHOULD 幂等返回 `ok=true`；不得返回节点故障。
- master 在编排失败（`SendCommand(0xB3)` 失败）时会调用本方法回收已铸发凭证；节点 MUST NOT 因此报错。

## 5. `GetStatus` 与能力声明

- `kind=pty`、`spec=pty/v1`。
- `meta_json` MUST 含：
  - `public_addr`：终端数据面对外地址（浏览器与被控端拨号用）；
  - `route_path`：终端端点随机路径（两段拼成 `ws://<addr><route_path>`）；
  - `features`：MUST 含 `dp_key_v1`。
- `capability_json` MUST 合法 `xt-caps/v1`，`worker.kind=pty`、`worker.spec=pty/v1`；至少声明 `host.terminal.open`（及 `host.terminal.relay.open` 如支持 AI 中转）。
- 未声明 `dp_key_v1` 时 master MUST fail-closed，不编排超级终端；节点 MUST NOT 为了"看起来支持"而声明。

## 6. 数据面边界

- 终端 WebSocket 端点、帧格式、配对握手、浏览器侧 token 鉴权、后门侧会话密钥鉴权都属于**数据面**，不在本服务内；按 `docs/rpc-spec.md` 的终端面章节实现。
- 本服务 MUST NOT 承载终端字节流；MUST NOT 在 `CreateSession` 应答里返回会话密钥之外的长期秘密。
- 节点 MUST NOT 把终端数据面的鉴权材料写进 `meta_json`/`capability_json`/任务日志。

## 7. SDK 对应物

| SDK 符号 | 说明 |
|---|---|
| `ptyworker.Service` | `CreateSession` + `CloseSession` |
| `ptyworker.Options.PublicAddr` / `RoutePath` | 终端数据面地址与路径 |
| `ptyworker.Options.Features` | 必须含 `workersdk.FeatureDPKeyV1`（否则启动失败） |
| `ptyworker.Options.ExtraCapability` | 在内置能力清单上追加操作 |
| `ptyworker.Kind` / `ptyworker.Spec` | 固定 `pty` / `pty/v1` |

## 8. 合规检查要点

1. 错误密钥被拒绝；正确密钥放行；
2. `GetStatus.kind=pty`、`spec=pty/v1`、`meta_json` 含 `public_addr`/`route_path`，`features` 含 `dp_key_v1`；
3. `capability_json` 合法且身份一致；
4. `CreateSession` 返回非空 `session_id`/`ws_addr`/`beacon_key`/`operator_token`，`beacon_key` 为 32 位十六进制；
5. `CloseSession` 对存在与不存在的会话都返回业务应答；
6. 应答中不出现节点 `access_key`。

## 9. 反例

- `beacon_key` 用固定值或复用旧会话。
- `ws_addr` 返回相对路径或回环地址。
- `CreateSession` 返回 `ok=false` 却同时带凭证。
- 把 `access_key` 当作 `beacon_key` 下发。
- 未声明 `dp_key_v1` 却实现会话密钥模式（master 看不到能力，节点白做）。
