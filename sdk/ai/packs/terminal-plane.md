---
id: terminal-plane
type: pack
title: 终端数据面（0xB3）
---

# 功能包：终端数据面（超级终端，0xB3）

## 适用项目

`worker-pty`（节点侧）或 `beacon`（被控端侧）。只实现与你项目匹配的一侧。

## 它解决什么

超级终端：浏览器与被控端各自直连终端节点的 WebSocket 端点，节点按会话把两条连接对接成双向管道；**终端字节流不经 master，也不经 RPC 服务**。

master 的职责：调用 `CreateSession` 拿双侧凭证 → 把 `0xB3` 任务下发给主机（内容含终端 WS 地址 + 后门侧会话密钥 + 可执行路径）→ 把操作员 token 交给浏览器。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| RPC 语义与凭证模型 | `spec/rpc/ptyworker.md` |
| 数据面协议 | `docs/rpc-spec.md` §5.3 |
| 密文格式与 v3 能力声明 | `spec/data-plane-cipher.md` |
| beacon 侧义务 | `spec/beacon-development.md` §7 |
| SDK | `ptyworker.Service` / `workersdk.FeatureDPKeyV1`；beacon 侧 `beaconsdk.ParseTerminal` |
| 门控 | 节点 `features` 与主机 `caps` 都必须含 `dp_key_v1`（master fail-closed） |

## 线格式

- 连接形状：`ws://<终端节点地址><随机路由>?type=t|c&key=<对应凭证>`（`type=t` 后门侧 / `type=c` 浏览器侧）。
- 凭证：`CreateSession` 按会话铸发两条**独立、单次使用**凭证：
  - 后门侧会话密钥：恒为 **32 位十六进制**（16 字节帧密钥）；
  - 操作员侧 token：交给浏览器。
- 配对窗口：默认 10 分钟（`ttl_seconds` 可覆盖）；两侧各使用一次即配对；**任一侧未接入则整个会话回收**；双侧配对成功后不再受 TTL 约束，直到任一端断开或 `CloseSession`。配对顺序不限。
- 帧：浏览器输入用**文本帧**，输出用**二进制帧**（终端输出可能含任意字节）；浏览器空文本帧不转发；节点不做魔术字符串匹配（输入 `exit` 只是普通输入）。
- 健壮性：节点每 25 秒 ping，60 秒无 pong 判失联；单次写超时 10 秒；单帧 ≤1 MiB；任一端断开立即结束会话并回收凭证。
- resize：浏览器发二进制控制帧 `{"t":"resize","c":<cols>,"r":<rows>}`；节点把最新尺寸转成 Ping 载荷 `vbpty1:resize:<cols>:<rows>` 下发后门；后门接入时用 Ping 载荷 `vbpty1:hello:resize` 声明能力，未声明者不收 resize。

## 节点侧（pty）

1. `CreateSession` 预建会话、铸发双侧凭证、返回绝对 `ws_addr`（`meta_json.public_addr + route_path`）与 `expires`。
2. 终端 WS 服务按 `type` 分派：先到者挂起，两侧到齐后配对；凭证即秘密，按凭证反查会话，消费即失效。
3. 后门侧帧是 AES 密文：按 `spec/data-plane-cipher.md` 协商 v3（后门连上后第一条消息是加密的能力声明帧，明文 `XVB3CAP|<版本>`；AAD = `vb3|req|rsp|<SHA-256(会话密钥) 前 8 字节 hex>`）；未声明/旧端按旧格式。节点能解两种上行格式。
4. 浏览器侧明文转发（节点解密后以二进制帧转发明文）。
5. `CloseSession` 结束会话、关闭两侧连接、回收未消费凭证；会话不存在可幂等 `ok=true`。
6. `features` 必须含 `dp_key_v1`；`meta_json` 含 `public_addr` + `route_path`。

## 被控端侧（beacon，0xB3）

1. 解析 0xB3 三段：`终端ws地址|32hex会话密钥|可执行路径`（`beaconsdk.ParseTerminal`）。
2. 主动出站连接终端 WS（HTTP 轮询的 beacon 一样可以发起出站 WS）。
3. 连上后**先发一条加密的能力声明帧**：明文 `XVB3CAP|3`，以会话密钥做 v3 GCM，AAD = `vb3|req|<SHA-256(会话密钥) 前 8 字节 hex>`；旧服务端解不开按旧格式处理。
4. 之后双向终端字节流：v3 帧（AAD 同上，方向 req/rsp），浏览器侧另一半由 pty 节点对接。
5. 在目标机拉起可执行路径（缺省 shell），把管道与 WS 对接；会话密钥单次使用、TTL 10 分钟，0xB3 下发后尽快接入。
6. 能力：caps 含 `dp_key_v1` 才会被下发；resize 用 Ping 载荷 `vbpty1:hello:resize` 声明。
7. 失败回报原因（网络/凭据类），不回报会话密钥或 WS 地址。

## 验收

节点侧：

- [ ] `workercheck -kind pty` 通过；`features` 含 `dp_key_v1`；
- [ ] `CreateSession` 返回 32 位 hex `beacon_key`、非空 `operator_token`、绝对 `ws_addr`；
- [ ] 双侧模拟连接可配对并互发字节；单侧断开另一侧收到结束；
- [ ] 凭证单次、不落库/日志；`CloseSession` 回收；
- [ ] v3 协商生效；弱格式在声明 v3 后被拒；
- [ ] resize 控制帧/ Ping 载荷行为正确。

beacon 侧：

- [ ] 0xB3 解析正确；出站 WS 连接、能力声明帧、字节流回显正常；
- [ ] caps 含 `dp_key_v1`；会话密钥不回显/不写日志；
- [ ] 会话结束后进程与连接清理正确。

## 常见错误

- 把 `access_key` 当会话密钥下发；`ws_addr` 用回环或相对路径。
- 双侧凭证复用/长期有效；一侧断开不回收另一侧。
- 浏览器侧输出用文本帧（非 UTF-8 输出会触发 1007 断连）。
- 节点把空文本帧当输入转发（空明文加密后无法与解密失败区分）。
- 声明 v3 后仍接受弱格式（降级攻击面）。
- beacon 把 0xB3 的会话密钥/WS 地址写进任务结果。
