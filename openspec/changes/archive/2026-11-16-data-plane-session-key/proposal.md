# Proposal

## Why

控制面已经换成「RSA-OAEP 两阶段握手 + 每会话 AES-256-GCM 密封载荷」，会话密钥由后门自持、随会话轮换、对端身份由证书链承担——**数据面却一字未改**：文件投递与回传、插件取件、超级终端上下行、注入载荷拉取，全部仍用 `config.KEY` 这把**部署级共享密钥**（AES-128-CBC）加解密。

这把密钥被写进**每一份编译产物**。任何一份产物流出（磁盘拷贝、一次上传、甚至一台被缴获的主机上的文件），就等于同时拿到整个部署所有主机的数据面密钥。控制面加固了、数据面仍是「一把钥匙开所有锁」，是当前体系里最大的一处单点失效。

不做的后果：一次主机失陷（或一份产物外泄）即导致全部署数据面失守——文件直传的内容、终端会话的输入输出、注入载荷的字节全部可被解密；而且这个失效模式是**静默**的，控制台没有任何信号能提示操作员「数据面还在用共享密钥」。

## What Changes

- **每台主机一把数据面会话密钥**：后门侧密钥不再是部署级常量，而是 `D = HMAC-SHA256(dp_secret, "vb2-dp|" + beacon_id)[:16]`——由部署秘密与主机标识派生。同一台主机恒定，不同主机互不相同。`dp_secret` 只落在 master / fileworker / ptyworker 三个进程的配置里，**不进任何载荷、不进 meta_json、不进日志**。
- **新任务类型 0xB6「设置数据面密钥」（新增，破坏性）**：master 经控制面（每会话 GCM 密封）把 `D` 的十六进制文本下发给后门；后门存入内存并回执。**不采用「在既有任务内容里多加一段」的方案**——0xA5 用 `strings.SplitN(task_content, "|", 4)`、0xB3 用 `SplitN(..., 3)` 解析，加段会让存量后门**静默错位**（把 token 段与文件名段混在一起），不报错但行为错乱。
- **数据面连接带外声明密钥来源**：后门在数据面握手带上 `X-VB-Beacon-Id`（公开主机标识）与 `X-VB-DP-Key: 1`（声明本连接使用会话密钥）。文件节点/终端节点据此选密钥——**先读头再解密**，不做试解（试解在 CBC 无认证下有 1/256 误判率，终端字节流场景不可接受）。
- **终端会话走会话级密钥（例外）**：0xB3 的第 2 段会话密钥本身就是每会话一次性秘密（pty_worker 铸发、两侧各得一份），直接用作终端数据面的帧密钥即可，**不改 0xB3 内容格式**——会话密钥的**长度**编码模式（32 位十六进制 = 会话密钥模式 / 16 位字符 = 存量共享密钥模式），后门始终镜像服务端选择，不可能错配。
- **fail-closed 开关**：文件节点与终端节点配置新增 `crypto.require_session_key`（缺省 false）。开启后，未声明会话密钥或无法解析出密钥的数据面请求**一律拒绝并回报可读原因**，把「降级回共享密钥」从静默行为变成显式失败。
- **存量载荷零改动继续可用**：老后门不认识 0xB6 → 回报「不支持该功能」→ master 明确知道该主机不具备会话密钥能力 → 回落共享密钥通道；老后门不发声明头 → 节点用共享密钥解密。两条老路径的线上行为与今天完全一致。
- **密钥状态可观测**：后门在主机信息里上报「数据面密钥是否就绪」，http_bind_worker 落库并经 `GetHostInfo` 透出；master 据此决定是否补发 0xB6，而不是靠猜；节点在 `GetStatus` 的 `meta_json.features` 声明 `dp_key_v1`，供 master 判断目标节点是否支持。

## Capabilities

### New Capabilities

- `data-plane-session-key`: 数据面会话密钥的派生、控制面下发与回执、数据面连接的带外密钥声明、节点侧的共享密钥回落与 fail-closed 拒绝、以及密钥就绪状态的上报与编排。

### Modified Capabilities

- `beacon-protocol`: 新增任务类型 0xB6 的内容格式与解析规则；`caps` 能力项新增 `dp_key_v1`；主机信息新增数据面密钥就绪状态字段。
- `data-plane-cipher`: 密文的**密钥来源**从「部署级通讯密钥」扩展为「每主机会话密钥（可选）」；带外能力通告通道扩展为承载密钥来源声明。
- `pty-terminal`: 后门侧帧的加密密钥从部署级通讯密钥改为「按会话铸发的会话密钥（可选）」；会话密钥的长度同时承载加密模式。
- `rpc-contract`: `HostInfoMsg` 增加数据面密钥就绪状态字段（additive）；`CreateSessionReq` 增加数据面密钥模式字段（additive）；`meta_json.features` 增加 `dp_key_v1` 能力特征。

## Impact

- **协议面三处同步（硬规矩）**：
  1. `pkg/proto/httpworker.proto`：`HostInfoMsg` 新增 `dp_key_ready`（字段 19，additive）；`pkg/proto/ptyworker.proto`：`CreateSessionReq` 新增 `data_key_mode`（字段 5，additive）。两处 `.pb.go` 由 `protogen.sh` 重新生成。
  2. `docs/rpc-spec.md`：新增「数据面会话密钥」小节（派生规则、0xB6 任务、两个声明头、节点侧回落与拒绝语义、会话密钥模式编码）；任务类型表新增 0xB6 一行。
  3. **Beacons 四棵模板树**（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}`）：`core/send.go`（0xB6 分发）、`core/fileopt.go`（数据面声明头与会话密钥选用）、`core/plugin.go`、`core/pty.go`（会话密钥模式）、`core/beaconproto.go`（主机信息上报字段）——由既有 parity 测试守护跨树一致。**C stager 源码树不消费数据面密文（`ShellCode/C/shellcode.c` 内无任何 AES 调用），不改动**。
- **任务类型变更（破坏性）**：新增 0xB6。存量后门不认识该类型 → 走既有默认分支回报「不支持该功能」→ master 回落共享密钥通道。**路由下标不变**（`API[6]`/`RAPI[7]` 布局、`pkg/routes/layout.go` 不动）、**token 传输位置不变**（一次性 token 仍留在帧的独立字段内，不搬到明文头）、**桶权限不变**。
- **既有任务内容格式不变**：0xA5 仍是四段、0xA6 仍是三段、0xA8 仍是五段、0xB3 仍是三段。**唯一例外是 0xB3 第 2 段会话密钥的长度**（会话密钥模式下为 32 位十六进制，存量模式仍为 16 位字符），段数与分隔符位置不变。
- **进程与配置**：master（`internal/master/api/{file,plugin,host}.go` 编排 0xB6 与下发前检查；`internal/master/console.go` 路由不变）、http_bind_worker（`internal/httpworker/hostmgr` 落库新列、`rpcserver` 透出）、fileworker（`internal/fileworker/beaconapi` 选密钥与拒绝、`rpcserver` 能力声明）、ptyworker（`internal/ptyworker/pty` 会话模式与选密钥）。新增配置项：`master.json`/`fileworker.json`/`ptyworker.json` 的 `keys.dp_secret`（32 字节十六进制，三进程一致），`fileworker.json`/`ptyworker.json` 的 `crypto.require_session_key`（布尔，缺省 false）。
- **部署约定**：`dp_secret` 与 `rpc_token` 一样是**部署级共享秘密**，必须在 master / fileworker / ptyworker 三进程配置中一致；三者不一致时数据面解密失败（表现为主机详情里文件投递与终端连接报错），属可诊断的失败而非静默降级。
- **不在本提案范围（Non-Goals，详见 design.md）**：0xB5 代理隧道（已按 stream 派生独立密钥，有 parity 测试守护）；master 存储侧密钥（接入密钥、会话令牌）；操作员直传数据面（浏览器 ↔ 文件节点，用途决定了它必然是共享密钥）；控制面加密（已是 v2）；密钥轮换与吊销体系（另立项）。
