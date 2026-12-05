# Verification — 实施记录

> 对应 OpenSpec change `2026-11-26-lateral-movement-standard`。
> 本轮已完成叶子载荷编译、TCP 与 SMB 链路运行、UI/MCP 与级联；全部已知功能闭环。

## 已实现

### 协议/SDK

- `sdk/proto/listenerworker.proto`：4 个可选方法 + `LateralInfo`/链路消息；已重新生成
  `listenerworker.pb.go`/`_grpc.pb.go`。
- `sdk/lateral`：`xt-lateral/v1` 握手、AES-256-GCM 帧、stream 多路复用、TCP
  传输、`net.Conn` 适配；单测覆盖握手、错密钥、多 stream、512 KiB 流控。
- `sdk/listenerworker.LateralProvider`、`workersdk.FeatureLateralV1`；启动期
  `lateral_v1 ⇒ builder_v1` 校验。
- `sdk/conformance` 可选方法清单、`sdk/spec/rpc-manifest.json`、`sdk/spec/rpc/listenerworker.md`、
  `sdk/spec/README.md`、`sdk/spec/lateral-movement.md`、`sdk/CHANGELOG.md`、`sdk/VERSION` 同步。

### 监听器节点

- `pkg/model/lateral.go`（`lateral_link` 表）、`HostInfo.LateralJSON`。
- `internal/httpworker/lateral`：链路台账、密钥派生、中继 WebSocket、`hello`/`ready`、
  `xt-lateral/v1` 终止、stream → `net.Conn` 虚拟监听器（含可选 TLS）、会话接管。
- `httplisten`：`alive` 从 context 取 `link_id` 写入 host 元数据；`HostInfoMsg.lateral`。
- `rpcserver`：四个 RPC、`GetStatus` 的 `lateral_v1` 特征。
- `localcfg`：`lateral` 配置段与随机 `route`，启动回写 `route`。
- `CreateLateralLink` 现在会调用本节点 Builder：
  - 写入 `LATERAL` 配置（link id/key/transport/direction/address）；
  - 用 master 指定的文件节点数据面信息编译叶子；
  - 经 `push_grants` 把产物推到文件节点 `trojan` 分区；
  - 返回 object key/filename/sha256/size。

### 父级与叶子后门模板

- 四棵 HTTP 模板树均加入：
  - `core/relay.go`：0xB6/0xB7、WebSocket 中继、TCP bind/reverse、SMB bind、
    双向字节泵、按 `link_id` 去重。
  - `core/lateral`：`sdk/lateral` 的模板内副本。
  - `core/lateral_leaf.go`：控制面 `http.Transport.DialContext` 走 link stream；
    Linux TCP bind/reverse，Windows 额外 SMB 管道服务器（`CreateNamedPipe`）。
  - `config/lateral.go`：`LateralConfig` 类型与默认零值；builder 用 `init` 写入实际值。
- Linux/Windows 四棵树交叉编译通过。
- `TestLateralLeafCompiles` / `TestLateralLeafCompilesWindows` 真实编译叶子产物，
  断言 `link_key`/`link_id` 在产物内、监听器秘密不在产物内。

### master 与前端

- `internal/master/api/lateral.go`：`list/create/start/close/remove`；
  create 选择文件节点、申请 PUSH 凭据、传 `fileworker/file_rpc_addr/file_meta_json`，
  校验父级在线/caps/平台。
- `console.go` 五条路由；审计动作；0xB6 `relay_key` 掩码；0xB6/B7 摘要。
- `web-client/src/api/lateral.js` + [LateralDialog.vue](../../../web-client/src/components/LateralDialog.vue)：
  主机详情「横向链路」弹窗（列表、启动、断开、删除、创建/生成载荷）；
  主机列表「内网」标识。
- MCP 新增 `host.lateral.{list,create,start,close,remove}`；create/remove 为
  dangerous，走人工审批。
- 级联：`Manager.RevokeByHost` 在 `RemoveHost` 时关闭父级/子级链路，
  父级链路置 `orphaned`、子级链路置 `closed`。
- `docs/rpc-spec.md`、`docs/mcp-tools.md` 同步。

## 验证结果

- `go build ./...`：通过。
- `cd sdk && go test ./...`：全部通过。
- `go test ./internal/httpworker/lateral/ ./internal/httpworker/rpcserver/ ./internal/httpworker/httplisten/ ./internal/httpworker/localcfg/ ./internal/httpworker/`：通过。
- `go test ./internal/master/api/ ./internal/master/`：通过。
- `go test ./pkg/taskredact/`：通过。
- `go test ./internal/httpworker/builder/ -run 'TestLateralLeafCompiles|TestLateralLeafCompilesWindows|TestFileCredHandshakeTemplatesStayInSync'`：通过。
- 四棵模板树交叉编译：通过。
- `openspec validate --all`：37/37 通过。

已知与本改动无关的环境性失败：

- `internal/httpworker/builder` 的 `TestBOFLoaderTemplatesStayInSync`（既有 CRLF/LF 差异）。
- `pkg/model` 的 `TestCheckpointTruncatesWAL`（Windows 临时文件占用）。
- `internal/master/registry` 的 `TestLocateScanMarksUnreachableNodeOffline`（偶发，重跑通过）。

## 完整链路运行验证（本机 Windows + VM Linux）

2026-11-27 在本机起全套进程：

- `xuantong-master.exe`：`127.0.0.1:18080`
- `xuantong-http-bind-worker.exe`：控制面 `127.0.0.1:27001`、gRPC `:7910`
- `xuantong-fileworker.exe`：`127.0.0.1:27002/27003`、gRPC `:7920`
- 父级后门：master 生成、本机运行，`beacon_id=403a9cae8f28d85835a13df72a0b7d71`，
  上报 `lateral_parent_v1/lateral_tcp_v1/lateral_smb_v1`
- 叶子后门：通过 `POST /c2/lateral/create`（Linux/amd64、tcp/bind、
  `192.168.178.155:19998`）由节点编译并推 fileworker；投递到 VM 运行

结果：

- 创建链路 `a0ff7607c5e63e3097b37e81f81dd9ed`，master 返回 object key/sha256；
- `POST /c2/lateral/start` 下发 0xB6 后，VM 叶子经父级中继上线；
- `lateral_link.state=active`，`child_host_id=8cd3f6e6490d44644a2ef1cbca36f96a`，`depth=1`；
- master 主机列表出现子主机 `dev`（Linux，`local_ip=192.168.178.155`，online）；
- 通过 master 下发 `id; hostname`，子主机返回：

```text
命令执行成功!
uid=0(root) gid=0(root) groups=0(root)
dev
```

这证明 **master → listener → 父级 0xB6 中继 → 叶子 link stream → 子主机任务回传**
全链路可用。

先前本机 Windows 的 lab 验证（`LAB LINK OK` + `POST /api/v1/c2/a`）也保留为
叶子单独运行证据。

## 本机桌面生产模板全链路验证（同一台机器）

2026-11-27 在本机桌面目录 `C:\Users\15277\Desktop\xt-e2e` 起 master /
http_bind_worker / fileworker，父级与叶子都直接运行在桌面（杀软排除目录），
**使用生产模板、anti-sandbox 保持 180 秒**，未打补丁：

- 父级：`284879db6ddaa8aded0dfab5318053df`
- 叶子：`tcp/bind → 127.0.0.1:19997`，节点编译并推 fileworker
- 链路：`be9c27fbca634e8ac9977c69080ade4a`
- 子主机：`1bc1a1a28c18f209b509694e89f61843`

结果：

- `lateral_link.state=active`，`child_host_id=1bc1a1a2...`，`depth=1`；
- master 主机列表出现第二个本机主机（同 hostname、不同 beacon_id）；
- 对子主机下发 `whoami && hostname`：

```text
命令执行成功!
desktop-1am242q\15277
DESKTOP-1AM242Q
```

同机场景使用每链路独立 `BEACON_SALT`（`lateralBeaconSalt(linkID)`），避免父级与
叶子 `beacon_id` 冲突。

SMB 链路测试（overlapped/IOCP 修复后；测试期间 anti-sandbox 临时缩短到 1 秒）：
`smb/bind → \\.\pipe\smbover` 链路 `5980b4bb62512e10f27d6fb976f443fc` 进入
`active`，子主机 `11d4113722c2124b0158a3dbb7e533d7` 上线；对子主机执行
`whoami && hostname` 返回：

```text
命令执行成功!
desktop-1am242q\15277
DESKTOP-1AM242Q
```

## 未完成

- 无已知功能缺口。剩余为 OpenSpec 归档（`openspec archive`）与发布打包。
- 远程 SMB 的 445/防火墙/管道 ACL 未在跨机 Windows 上单独压测；本机命名管道
  数据面与 `\\.\pipe` 路径已闭环。

## 其他验证

- **前端 e2e**：`npm run test:e2e` 24 项全部通过（Playwright）；lint、124 项
  单元测试与生产构建也通过。
- **级联状态**：`RevokeByHost` 现在同时把子 host 的 `lateral_json.state` 改为
  `orphaned`，有单测覆盖。

## 结论

TCP 与 SMB 横向链路都已在本机 Windows 上完成真实闭环（同一台机器、独立
beacon_id），包含叶子载荷编译、文件节点投递、0xB6 父级中继、子主机上线与
命令回传；VM Linux 闭环也已验证。SMB 的关键修复是把命名管道两端改为
`FILE_FLAG_OVERLAPPED`，让 Go 的 `os.File` 走 IOCP 驱动并发读写。
