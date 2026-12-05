---
id: nc-ops
type: pack
title: NC 操作员会话与接入凭据
---

# 功能包：NC 操作员会话与接入凭据（`ReleaseOperatorSession` / `CreateAccessCredential`）

## 适用项目

`worker-nc`。

## 它解决什么

NC 节点的两个可选方法：

- `ReleaseOperatorSession`：待接入预占的**显式释放**（master 的 AI 终端中转挂载失败时调用，避免占用干等到 TTL）；
- `CreateAccessCredential`：为反弹连接铸发**一次性接入凭据**（`XVB1 <token>` 首行），让反弹端口不再接受任意匿名连接。

两个方法未实现时 master 走既有降级，不写离线原因；`nc/v1` 标识不变。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 方法语义 | `spec/rpc/ncworker.md` §5/§6 |
| 数据面（裸 TCP、接入鉴权、WS 终端） | `docs/rpc-spec.md` §5.4 |
| SDK 接口 | `ncworker.SessionReleaser` / `ncworker.AccessCredentialIssuer` |
| 能力操作 | 无固定要求（按你的完整清单声明 NC 业务操作） |

## 节点侧实现

### 1. 操作员会话与占用

- `CreateOperatorSession`：校验主机在线 → **原子预占**（同一主机同一时刻只允许一个操作员）→ 铸发 32 位一次性 `operator_token`（TTL 有界，参考默认 60 秒、10 秒–10 分钟）→ 返回 `ws_addr` + `expires`。
- WS 连接形状：`ws://<nc节点地址><route_path>?type=c&key=<operator_token>`。
  - 文本帧是操作员输入，二进制帧是原始输出；**没有 resize 控制帧**（nc 没有 PTY）；
  - worker **不解释**魔术字符串 `exit`；关闭 WebSocket 只 detach，**不关闭反弹 shell**（终止必须 `CloseHost`）；
  - 读循环始终 drain 裸 TCP，输出入有界 ring buffer（参考 64 KiB）供挂载回放；某操作员写队列拥塞时断开该操作员，不阻塞反弹端；
  - 节点每 25 秒 ping、60 秒无 pong 判失联；单帧 ≤1 MiB。
- 挂载成功转为已挂载；操作员断开、主机下线或凭证过期释放占用。

### 2. `ReleaseOperatorSession`（可选）

请求 `{host_id, operator_token}`：

- **只认凭证本身**：`operator_token` 与 `host_id` 不匹配必须拒绝（否则一次调用能踢掉别人的占用）。
- **只释放待接入预占**：终端已挂载（凭证已消费）或正在接入时拒绝；挂载后的占用随连接断开释放。
- 幂等：凭证未知/已过期/已释放/已消费时返回可读失败，不改变任何占用状态。
- 成功写节点系统日志留痕；日志只记主机标识与结果，**不含凭证本体**。

### 3. `CreateAccessCredential`（可选）

请求 `{listen_port, subject, ttl_seconds}`：

- 凭据由节点**自行生成**（不得由 master 生成/转交）；`listen_port` 必须是本节点已配置的反弹端口，否则 `ok=false`。
- 凭据 ≥128 位随机强度、**单次使用**、有效期上限 10 分钟、绑定请求的反弹端口。
- 只存在于节点进程内存：**不落库、不进系统日志、不出现在主机记录或任何列表响应**；唯一出口是铸发响应（`credential` 字段回显一次）。
- 接入流程：反弹连接首行 `XVB1 <token>\n`（≤128 字节、8 秒超时）→ 校验通过后**剥离该行**再登记主机；校验失败/超时/非凭据行关闭连接，**不写主机记录、不建会话**；端口不匹配**不消费**凭据。
- 反弹命令形态：Linux `printf 'XVB1 <token>\n'; nc <host> <port>`；Windows `cmd /c "echo XVB1 <token>| ncat <host> <port>"`。
- 建议同时实现来源 IP 限流、在线槽位封顶、并发认证封顶（参考值见 `docs/rpc-spec.md` §5.4），避免连接洪水顶掉真实主机。

## 验收

- [ ] `workercheck -kind nc` 对两个方法报 `PASS`（不实现时 `DEGRADED` 合规）；
- [ ] 同一主机单占用不被顶掉；`ReleaseOperatorSession` 只按凭证释放未挂载预占、重复释放可读失败；
- [ ] `CreateAccessCredential` 返回 ≥128 位随机凭据、TTL ≤10 分钟、只在响应出现一次；
- [ ] 带 `XVB1 <token>` 首行的反弹连接可登记主机，且首行不回显进操作员终端；
- [ ] 无凭据/错凭据/超时连接被关闭且不产生主机记录；
- [ ] 主机列表/日志/系统日志中无 token 本体；
- [ ] master 控制台：nc 终端可打开、单占用生效、AI 中转失败后占用即刻释放。

## 常见错误

- `ReleaseOperatorSession` 只凭 `host_id` 释放，不校验凭证。
- 释放已挂载的终端（应随连接断开释放）。
- 接入凭据落库/写日志/出现在列表；可重复使用或超过 10 分钟。
- 首行凭据不剥离 → 回显进操作员终端/日志。
- 端口不匹配仍消费凭据（导致自己的端口上也失效）。
- 未实现接入凭据却对外声称有接入鉴权。
