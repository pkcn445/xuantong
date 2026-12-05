# NcWorkerService（NC 监听器节点）

NC 节点在部署配置的多个裸 TCP 端口上接管 `nc` 反弹 shell，把每个连接登记为一条主机记录（反弹 IP/端口、监听端口、上线时间、备注、在线状态）。**终端字节流由浏览器凭一次性操作员凭证直连本节点的 WebSocket 数据面，不经过 master。**

## 1. 身份

| 项 | 值 |
|---|---|
| 服务 | `vb.NcWorkerService` |
| `kind` | `nc` |
| `spec` | `nc/v1`（固定） |
| 无必需特征 | `features` 可为空 |

## 2. 方法表

| # | 方法 | 请求 → 应答 | 必需 | 说明 |
|---|---|---|---|---|
| 1 | `GetStatus` | `Empty → WorkerStatus` | 是 | 探活与身份发现；由 SDK 组装 |
| 2 | `ListHosts` | `ListNcHostsReq → ListNcHostsRsp` | 是 | 主机列表（在线 + 离线历史） |
| 3 | `SetHostRemark` | `NcHostRemarkReq → Ack` | 是 | 修改备注；空备注清空 |
| 4 | `CloseHost` | `NcHostIdReq → Ack` | 是 | 下线：关闭裸 TCP 并置离线 |
| 5 | `RemoveHost` | `NcHostIdReq → Ack` | 是 | 删除离线记录 |
| 6 | `CreateOperatorSession` | `CreateNcSessionReq → CreateNcSessionRsp` | 是 | 铸发一次性终端凭证并预占主机 |
| 7 | `ReleaseOperatorSession` | `ReleaseNcSessionReq → Ack` | **否** | 释放尚未挂载的待接入预占 |
| 8 | `CreateAccessCredential` | `CreateNcCredentialReq → CreateNcCredentialRsp` | **否** | 铸发一次性反弹接入凭据 |

方法总数 8，必需 6，可选 2。未实现可选方法时 MUST 返回 `codes.Unimplemented`；master 按可选能力降级处理，不写台账离线原因、不改节点在线状态。
- 未实现 `ReleaseOperatorSession` 时降级为"等凭证 TTL 到期"。
- 未实现 `CreateAccessCredential` 时明确提示"该节点未升级、不支持接入鉴权"。

## 3. 主机记录

`NcHostMsg`：

| 字段 | 语义 |
|---|---|
| `id` | 连接级 UUID（审计与操作标识），MUST 非空且唯一 |
| `remote_ip` / `remote_port` | 反弹端 IP 与源端口 |
| `listen_port` | 接入的监听端口 |
| `connected_at` / `disconnected_at` | 上线/下线 Unix 秒（在线时后者为 0） |
| `alive` | 当前 TCP 是否存活 |
| `remark` | 操作员备注 |
| `occupied_by` | 当前占用终端的操作员；无人占用为空 |
| `bytes_in` | 本次连接累计接收字节（内存态） |

- 离线历史 MUST 保留（可配置上限，参考实现缺省 2000 条；超限淘汰最早上线且已离线的记录，在线记录不受影响）。
- 裸 TCP 通道本身没有认证、加密或主机标识；本服务 MUST NOT 把反弹端自报的任何内容当作可信身份。
- 节点 MUST NOT 把 `access_key` 或操作员 token 写进 `NcHostMsg`。

## 4. `CreateOperatorSession`

请求 `{host_id, username, role, ttl_seconds}`：

- `host_id` MUST 存在且在线；不存在/离线返回 `ok=false` + 可读原因。
- 节点 MUST 原子预占该主机：同一主机同一时刻只允许一个操作员。已占用时 MUST 拒绝（`ok=false`），MUST NOT 顶掉既有占用。
- 应答：

| 字段 | 语义 |
|---|---|
| `ok` / `message` | 业务结果 |
| `host_id` | 目标主机记录 ID |
| `ws_addr` | 终端端点对外 WebSocket 地址（如 `ws://1.2.3.4:27005/<前缀>/<uuid>`） |
| `operator_token` | 操作员凭证（32 位十六进制），**只在本次应答返回一次** |
| `expires` | 凭证过期时间（Unix 秒） |

- `operator_token` MUST 由密码学随机源铸发、单次使用、短 TTL、与 `host_id` 绑定；MUST NOT 复用、MUST NOT 与 `access_key` 相同。
- 凭证被浏览器消费（终端挂载）后 MUST 失效；节点 MUST NOT 在列表/日志/后续查询中回显它。
- 凭证过期或未挂载时，预占 SHOULD 自动释放；`ReleaseOperatorSession` 提供显式释放。
- 节点 MUST NOT 把自身 `access_key` 下发给浏览器。

## 5. `ReleaseOperatorSession`（可选）

请求 `{host_id, operator_token}`：

- 只释放「待接入」预占（凭证已铸发、终端尚未挂载）。
- MUST 只认凭证本身：`operator_token` 与 `host_id` 不匹配 MUST 拒绝，避免一次调用踢掉别人的占用。
- 终端已挂载（凭证已被消费）时 MUST 拒绝释放——挂载后的占用随连接断开释放。
- 释放成功后凭证立即失效；重复释放 SHOULD 幂等返回 `ok=true` 或 `ok=false` + 原因，不得用节点故障表达。

## 6. `CreateAccessCredential`（可选）

请求 `{listen_port, subject, ttl_seconds}`：

- 凭据 MUST 由节点自行生成（MUST NOT 由 master 生成或转交）；master 只转发调用与结果。
- `listen_port` MUST 属于本节点已配置的反弹端口，否则返回 `ok=false` + 可读原因。
- 凭据 MUST 具备不低于 128 位的随机强度，MUST 单次使用，MUST 有到期时间（有效期上限 10 分钟），MUST 绑定到请求的反弹端口。
- 凭据 MUST 只存在于节点进程内存：MUST NOT 落库，MUST NOT 出现在系统日志、主机记录或任何列表响应中。
- 凭据在响应里回显一次（`credential`），这是它唯一的出口。

应答 `{ok, message, credential, expires}`。

## 7. `ListHosts` / `SetHostRemark` / `CloseHost` / `RemoveHost`

- `ListHosts{alive_only}`：`true` 只返回在线；`false` 返回在线 + 离线历史。排序 SHOULD 在线优先、再按 `connected_at` 倒序。
- `SetHostRemark{host_id, remark}`：备注为空串表示清空；目标不存在返回 `ok=false`。
- `CloseHost{host_id}`：关闭该主机的裸 TCP、置离线、断开占用；历史记录保留。已离线时 SHOULD 幂等。
- `RemoveHost{host_id}`：删除一条**离线**记录；在线记录 MUST 拒绝删除（应先 `CloseHost`）。
- 以上方法的目标不存在/状态冲突一律用 `ok=false`，不得用 gRPC 错误。

## 8. `GetStatus` 与能力声明

- `kind=nc`、`spec=nc/v1`。
- `meta_json` MUST 含：
  - `public_addr`：操作员终端数据面对外地址；
  - `route_path`：终端端点路径（如 `/<前缀>/<uuid>`）；
  - `shell_ports`：部署配置的裸 TCP 反弹监听端口数组。
- `capability_json` MUST 合法，`worker.kind=nc`、`worker.spec=nc/v1`；至少声明 `nc.host.list`、`nc.host.session` 等 NC 业务操作。
- 节点 MUST NOT 在 `meta_json` 中放 `access_key`、操作员 token 或终端数据面密钥。

## 9. 数据面边界

- 终端 WebSocket 端点、浏览器侧 `?type=c&key=<token>` 鉴权、终端挂载与占用管理属于数据面，不在本服务内；按 `docs/rpc-spec.md` 的 NC 章节实现。
- 本服务 MUST NOT 承载终端字节流；`bytes_in` 等统计只读。
- 关闭操作员终端只断开操作员，MUST NOT 终止反弹 shell（那是 `CloseHost` 的职责）。

## 10. SDK 对应物

| SDK 符号 | 说明 |
|---|---|
| `ncworker.Service` | 6 个必需方法 |
| `ncworker.SessionReleaser` | 可选：`ReleaseOperatorSession` |
| `ncworker.AccessCredentialIssuer` | 可选：`CreateAccessCredential` |
| `ncworker.Options.PublicAddr` / `RoutePath` / `ShellPorts` | `meta_json` 来源 |
| `ncworker.Options.ExtraCapability` | 追加能力操作 |
| `ncworker.Kind` / `ncworker.Spec` | 固定 `nc` / `nc/v1` |

## 11. 合规检查要点

1. 鉴权 fail-closed；
2. `GetStatus.kind=nc`、`spec=nc/v1`、`meta_json` 含 `public_addr`/`route_path`/`shell_ports`；
3. 6 个必需方法可调用；
4. `ReleaseOperatorSession` 返回业务结果或 `UNIMPLEMENTED`；
4.1 `CreateAccessCredential` 返回业务结果或 `UNIMPLEMENTED`；非法反弹端口返回 `ok=false`；
5. `CreateOperatorSession` 的 `operator_token` 非空且为 32 位十六进制，列表/日志不回显；
6. `CloseHost` 对在线记录生效，`RemoveHost` 拒绝在线记录。

## 12. 反例

- `CreateOperatorSession` 允许两个操作员同时占用同一主机。
- `operator_token` 用固定值或与 `access_key` 相同。
- `ListHosts` 回显 `operator_token`。
- `ReleaseOperatorSession` 只凭 `host_id` 释放，不校验凭证。
- 把 `CloseHost` 实现成只改数据库状态、不关裸 TCP。
- `CreateAccessCredential` 的凭据落库、写日志或出现在列表响应里。
- `CreateAccessCredential` 铸发的凭据可重复使用或超过 10 分钟有效期。
