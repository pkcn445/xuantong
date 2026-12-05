---
id: file-data-plane
type: pack
title: 文件数据面（凭据握手 + 统一帧）
---

# 功能包：文件数据面（凭据握手 + 统一帧 + v3）

## 适用项目

`worker-file`（节点侧）或 `beacon`（客户端侧）。**按你的当前项目只实现对应一侧**，不要两套都写。

## 它解决什么

文件、插件、注入等链路的字节流必须由目标端**直连文件节点数据面**，不经 master、不经监听器。master 的职责到「向文件节点申请一次性凭据 + 把地址和凭据写进任务内容」为止。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 文件节点控制面（授权/桶/方法） | `spec/rpc/fileworker.md` |
| 数据面协议（凭据握手、统一帧、HTTP/WS、stage、操作员直传、临时上传） | `docs/rpc-spec.md` §6 |
| beacon 侧对接义务 | `spec/beacon-development.md` §5 |
| 密文格式/协商 | `spec/data-plane-cipher.md` |
| beacon 参考实现（帧 + HTTP 客户端） | `beaconsdk/fsproto.go`、`beaconsdk/fsclient.go` |
| 特征/能力 | 节点 `cred_handshake_v1`（必需）、`fs_proto_v2`；beacon caps `file_cred_v1`、`file_proto_v2` |

## 通用线格式

### 1. 数据面路由（节点生成、写进后门 RAPI）

`routes[]` 固定 **7 条**随机路径，与 `/api/v1` 拼接使用；索引是硬契约：

| 下标 | 用途 | 承载 |
|---|---|---|
| `RAPI[0]` | 拉取对象（0xA5 落地文件、shellcode 产物） | WS |
| `RAPI[1]` | **拉取插件（0xA8 固定走这里）** | WS |
| `RAPI[2]` | 推送回传文件（0xA6） | WS |
| `RAPI[3]` | HTTP 拉取（0xA5 HTTP 形态、0xA3/0xB4 任务第 2 段） | HTTP |
| `RAPI[4]` | HTTP 推送（0xA6 HTTP 形态） | HTTP |
| `RAPI[5]` | stage 分段拉取（C stager，CRC32 链） | HTTP |
| `RAPI[6]` | 保留 | — |

不得重排或改变索引语义（破坏性变更，存量后门会失联）。路由由 SDK 生成并重启复用。

### 2. 凭据握手

```
客户端 ── hello（以一次性凭据 AES-128-GCM 加密，AAD="vb2fs|req|"）──▶ 节点
       ◀─ helloack（同凭据加密；回带会话标识 + 一次性会话密钥 + 对象总长/对象key）──
```

- 凭据：32 位十六进制（16 字节 AES-128 密钥）、单次使用、TTL（参考 600 秒）、握手即消费；**不得出现在 URL、请求头、请求体明文或错误信息里**。
- 会话密钥：16 字节；握手后所有帧用它加密；HTTP 通道每请求带 `X-VB-Session: <会话标识>`（公开标识）。
- 被拒时明文回 `{"code":"400","message":"..."}`，让操作员能区分「凭据无效 / 分区不开放」。

### 3. 统一帧（file-plane v2）

```
包   = AES-128-GCM(nonce12 ‖ enc(明文) ‖ tag16)   nonce 每包随机
明文 = [4B 大端帧头长][帧头 JSON][原始数据]
AAD  = "vb2fs|<方向 req/rsp>|<会话标识>"
帧类型 = hello / helloack / open / openok / get / chunk / chunkok / end / endok / err
```

- 帧头整体加密（偏移/长度/文件名不上链路）；写入按帧内 `offset` 定位，同偏移重传幂等。
- 包上限：HTTP 512 KiB、WS 1 MiB；分片块长 = 上限 − 32 字节协议开销 − 1 KiB 帧头预算。
- **文件面只有 v3 内嵌认证加密，没有协商**；不要复用终端/代理面的 `vb3|` 命名空间。

## 节点侧（文件节点实现者）

1. **数据面服务**：在 `listen_beacon`（被控端）与 `public_addr_beacon` 上提供 WS/HTTP 端点；`routes[]` 由 SDK 配置；`listen_api`/`public_addr_api` 提供操作员数据面 `/api/v1/object`。
2. **凭据校验**：记录 `GrantTransfer` 铸发的凭据（方向、桶、对象 key、类别、TTL）；握手时校验并**消费**；`cred` 桶一律拒绝；过期/已用返回可读错误。
3. **拉取流程**：`hello(pull) → helloack{session, key, obj, total}`；循环 `get{off} → chunk`；`off≥total` 回 `end`。PULL 的 `temp` 对象取完即删，`file` 对象保留。
4. **推送流程**：`hello(push) → helloack{obj}`；`open{name,total} → openok{obj,total}`；`chunk×N → chunkok`；`end → endok`；落盘并按凭据绑定类别登记元数据。
5. **插件拉取**：0xA8 固定走 WS `RAPI[1]`（即使文件传输配置选了 HTTP）；按凭据绑定的 plugin 对象返回。
6. **注入/克隆**：0xA3/0xB4 的载荷拉取固定走任务指定的 HTTP 路由 `RAPI[3]`；`temp` 桶 `vb-inject-` 分发物遵守 30 分钟失效 / 100 MiB 容量 / 周期清扫；取件成败可读、不挂起。
7. **操作员直传**：`/api/v1/object` 支持断点续传（Range→206、`If-Range`、416、`HEAD` 只读、上传 `offset`→`received`、越界 409），按 `docs/rpc-spec.md` §6.6。
8. **stager**：`RAPI[5]` 分段拉取，512 KiB 分片、CRC32（IEEE）前缀校验、显式 `Content-Length`、失败返回同形诱饵。
9. **能力/特征**：`features` 必须同时含 `cred_handshake_v1` 与 `fs_proto_v2`（文件面协议 v2 是唯一形态，master 在文件投递/回传与注入链路 fail-closed 校验）；与主机 caps 双侧匹配，任一不满足 master 拒绝编排（**不做降级回落**）。

## 客户端侧（beacon 实现者）

1. 声明 caps：`file_cred_v1,file_proto_v2`（只在真的实现时声明）。
2. 用 `beaconsdk.FSClient`：

```go
cli := beaconsdk.NewFSClient(addr, route) // addr = 任务第 1 段；route 由你的编译期配置给出
if err := cli.Handshake(credential, beaconsdk.FSOpPull); err != nil { ... }
defer cli.Close()
n, err := cli.PullObject(filename, targetDir)      // 0xA5
// 或 cli.PushObject(localPath, remoteName)          // 0xA6
// 或 cli.PullVerifiedHex(rawHexRoute, sha256)        // 0xA3/0xB4
```

3. 任务内容解析：`beaconsdk.ParseDeliver`（0xA5 四段）、`ParseExfil`（0xA6 三段）、`ParsePluginLoad`（0xA8 五段，参数段保留 `|`）、`ParsePayloadFetch`（0xA3/0xB4 五段）。
4. 0xA5/0xA6 用 `FSClient`；0xA8 的插件拉取固定 WS `RAPI[1]`（`FSClient` 只覆盖 HTTP 形态，WS 形态按统一帧规范自行实现，帧编解码相同）；0xA3/0xB4 拉取后必须校验 sha256 再解码/注入。
5. 失败回报只描述原因，**不得回显凭据、路由、sha256**。
6. 文件面没有 v1/v2 协商：统一帧内嵌 GCM；但旧后门/新节点不互通，需同批升级。

## 验收

节点侧：

- [ ] `workercheck -kind file` 通过；`features` 含 `cred_handshake_v1` / `fs_proto_v2`；
- [ ] 用 `beaconsdk.FSClient` 跑通 PULL 与 PUSH；抓包无明文文件名/偏移；
- [ ] 凭据单次使用、TTL、错误可读；`cred` 桶对任何数据面凭据拒绝；
- [ ] `temp` 分发物过期/超限清理生效；取走即删优先；
- [ ] 操作员直传 Range/HEAD/offset 行为符合 §6.6；
- [ ] 0xA8 插件拉取走 `RAPI[1]`；stage 分段拉取 CRC32 校验生效。

beacon 侧：

- [ ] caps 如实声明；0xA5/0xA6 实机成功；
- [ ] 0xA8 插件加载成功（或明确记录依赖）；
- [ ] 0xA3/0xB4 拉取后 sha256 校验通过才执行；
- [ ] 凭据/路由/sha256 不出现在结果与日志。

## 常见错误

- 节点只实现控制面、不做数据面 → master 能编排但后门永远拉不到文件（最常见的「看起来完成」）。
- 凭据写进 URL/请求头明文/日志；或校验后不消费（可重放）。
- 用密文长度判断版本（必须只看 ASCII 前缀 `v2:`/`v3:`；文件面则固定统一帧）。
- 推送不按 offset 定位、依赖分片长度常量 → 乱序/重传时数据错位。
- 0xA8 也走「文件传输编译期选择的 HTTP 路由」（必须固定 `RAPI[1]` WS）。
- 未声明 `fs_proto_v2` 却按新协议通信，master 拒绝编排时误以为节点故障。
