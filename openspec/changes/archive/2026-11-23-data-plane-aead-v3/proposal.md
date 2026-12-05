# Proposal

## Why

三条数据面（文件直传、超级终端、代理转发）的密文都用 **AES-CBC 且没有任何认证**：文件面与终端面用 `pkg/crypto` 的固定 IV 旧格式或随机 IV 的 v2 格式，代理转发隧道至今只用固定 IV 的旧格式。CBC 没有认证，后果有三层：

1. **内容可篡改**。攻击者在链路上翻转密文位即可改变明文——文件直传里可以改 `Index`/`Offset`/`Status` 字段，让文件节点在攻击者指定偏移写入攻击者指定的内容；终端面里可以改操作员输入；代理面里可以改被代理的流量。对象 key 与凭据是服务端强制的（改不了），但**对象内容**可以。
2. **可被用作 padding oracle**。解密成功与失败的返回路径不同（成功继续、失败关闭 stream），攻击者据此逐字节试探可还原明文。
3. **格式可被降级**。回包格式由**客户端提供的请求头** `X-VB-Cipher` 决定（`internal/fileworker/beaconapi/common.go`），中间人剥掉该头即可让整条会话退回固定 IV 的旧格式——旧格式下相同明文产生相同密文，等于给攻击者一个等值判定。

这些都发生在**认证之前**：数据面连接在凭据握手之前是开放的，而凭据握手本身用的也是无认证的 CBC（`internal/fileworker/beaconapi/handshake.go` 的逐把试解，命中与否还带 1/256 的 padding 命中概率）。

## What Changes

- **新增 v3 认证加密格式**：`"v3:" + hex(nonce12‖ciphertext‖tag16)`，AES-128-GCM，AAD 绑定方向与对象/流标识。格式前缀自动判别（v3 → v2 → v1），既有 `AESDecryptSafe` 的判别逻辑保持"只看前缀、不看长度"的既有约定。
- **能力通告从客户端可控的请求头移入受保护的握手**：v3 能力声明随**凭据握手帧**传递（该帧用一次性凭据加密，攻击者无法在链路上伪造），不再依赖可被剥掉的 `X-VB-Cipher` 请求头。请求头降级为仅供参考的提示。
- **后端 fail-closed**：后端一旦声明支持 v3，收到的回包不是 v3 即拒绝该会话（宁可断连也不降级）。
- **凭据握手帧改用 GCM 密封**（**经复核后取消**）：原判断是握手帧逐把试解 CBC 会形成 padding oracle。复核结论：服务端对所有候选凭据的失败路径完全一致（都是 `continue`，最终统一返回同一错误），链路观察者**无法区分**「某候选解出合法填充」与「所有候选都解不出」，因此不存在可观察的 oracle。握手帧另有 Magic 与凭据指纹校验，篡改本就会被拒。改为记录该复核结论，不做此改动。
- **AAD 绑定内容标识**：v3 帧的 AAD 绑定方向与对象/流标识，使被篡改的帧无法跨对象/跨方向重放。
- **代理转发隧道纳入**：代理面此前完全没有协商、永久使用旧格式；本次一并升级（现有 parity 测试 `TestProxyTunnelKeepsLegacyCipher` 明确禁止代理面用新格式，需改写）。
- **兼容存量后门**：不支持 v3 的后端继续用 v1/v2 互通，服务端按对端声明选择回包格式；后端 fail-closed 只在**自己声明了 v3** 时生效，不影响旧后端。
- **不改**：控制面协议（已是 AES-256-GCM 且有 AAD）、0xB5 任务内容格式、路由下标布局、`sdk/proto`。

## Capabilities

### New Capabilities

- 无。v3 是既有数据面密文能力的版本演进。

### Modified Capabilities

- `data-plane-cipher`: 现有「能力通告必须走带外通道（请求头）」的要求被推翻——改为「能力声明 MUST 走受保护的凭据握手，MUST NOT 由客户端可控的请求头决定回包格式」；新增 v3 认证加密格式要求与后端 fail-closed 要求；保留「新旧两端混跑期四种组合都能工作」的兼容承诺。
- `pty-terminal`: 终端面的能力协商规则随数据面密文要求一并调整；保留「旧版后端连接新版 pty_worker 时以旧格式回帧」的兼容承诺。
- `proxy-forward`: 数据 WebSocket 的帧格式要求从「AES-128-CBC-PKCS7」改为「带版本标记的认证加密格式，存量后端仍可用旧格式」。

## Impact

- **进程**：fileworker（数据面全部收发路径、凭据握手）、pty_worker（终端面加解密）、proxy_worker（转发数据通道）、master 侧的产物推送客户端（`pkg/beacondp`）。
- **协议面**：数据面密文格式新增第三种（v3）；**能力协商机制破坏性变更**——回包格式不再由客户端请求头决定。旧后端不受影响（它们不声明 v3，服务端继续回 v1/v2）。
- **后门模板与 Beacons 源码**：**必须同步**。`pkg/crypto/crypto.go` 与四棵模板树的 `tools/aestools.go` 必须逐字节一致（由 `internal/httpworker/builder/cipher_parity_test.go` 守护），`tools/aestools_test.go` 与 `pkg/crypto/crypto_test.go` 同样。四棵树的 `core/fileopt.go`（文件面）、`core/credhandshake.go`（握手）、`core/pty.go`（终端面）、`core/proxy.go`（代理面）、`core/plugin_bof.go`（Windows 插件）需按新格式调整。
- **兼容性**：存量后门（无 v3 能力）与新节点互通，走 v1/v2 既有路径，**无需重新编译**。新后门连旧节点时也回落到 v1/v2（后端的 fail-closed 只在自身声明 v3 时生效）。代理面是例外：现有 parity 测试禁止代理面使用非旧格式，且代理隧道没有协商机制——本次需为它补上协商。
- **数据**：无数据库迁移，无 proto 变更。
- **范围外**：控制面协议本身（已是 GCM + AAD，本次不动）；操作员/浏览器直连面（`/api/v1/object`，当前是明文 + token，不在数据面密文范围内）；终端面与代理面的 TLS 传输加密。
