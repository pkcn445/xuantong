# Design

## Context

见 proposal.md 的 Why。现状基线：`internal/wsworker/pty/pty.go` 是从旧单机版搬入的中继包（会话预建、双 WS 对接、后门侧 AES），未接线；旧版后门 `core/pty.go`（Linux creack/pty、Windows 隐藏管道）在 1.9 拆分时被丢弃，本次从 git 历史（commit 2cb7b50）移植。后门 vendor 树已含 gorilla/websocket，无新后门依赖。约束：连接模型（不注册/无心跳/按需拨号）、任务内容由 master 拼好、API[6]/RAPI[7] 布局不可变。

## Goals / Non-Goals

Goals：

- 终端能力与后门传输方式解耦：任何 http 后门可出站直连 pty_worker 建立 PTY 会话
- 会话凭证按会话铸发、短 TTL、先配对先用，节点 access_key 永不落到被控端
- 复用既有模式：workersdk 装配、随机路由 + safedog 伪装、GrantTransfer 式内存授权表、按需拨号

Non-Goals：

- 不做 Windows 真 ConPTY（沿用旧管道实现，无 terminfo 级交互是已知取舍）
- 不做 ws 传输后门族（`beacons/websocket` 占位树不动，另立提案）
- 不做多终端节点调度/负载均衡（操作员手选节点）
- 不做终端会话录制、回放、多标签
- 不做终端内文件传输（走既有 0xA5/0xA6 任务）
- 不做 ShellCode/C stager 树改动（C stager 不解析任务，0xB3 由其拉起的宿主后门处理）

## Decisions

### D1：中继模型沿用旧实现——shell 在后门侧起，pty_worker 只做对接

后门收到 0xB3 后本地 spawn 可执行文件（Linux `creack/pty` 挂 tty，Windows 隐藏窗口管道），与 pty_worker 建 WS；浏览器直连同一节点。pty_worker 把两条连接按会话对接成双向管道，后门方向帧用部署级 `keys.key` AES 解密/再加密，浏览器方向明文文本帧。备选「pty_worker 上起 shell」不成立——shell 必须运行在被控主机上。`internal/wsworker/pty` 整包搬入 `internal/ptyworker/pty`，改动仅限：会话创建入口从「本进程 RPC」改为「PtyWorkerService.CreateSession」、凭证从单一 UUID 改为双凭证（见 D2）。

### D2：会话凭证 = 双侧独立凭证，均短 TTL；会话由凭证反查

`CreateSession` 时 pty_worker 生成：会话 ID（UUID，仅用于审计与日志）、后门侧 16 位随机密钥（数字字母，对齐项目 16 位密钥审美）、操作员侧随机 token。连接形状：`ws://<public_addr><随机路由>?type=t|c&key=<对应凭证>`——`type=t` 后门 / `type=c` 浏览器。**凭证本身即秘密，节点按凭证反查会话**，会话标识不上线路径（少一个可枚举的标识，也省掉浏览器与后门各自拼 id 的负担）。配对成功后两侧凭证一并标记已用；任一凭证只允许成功连接一次；TTL 统一 10 分钟（沿用旧 `sessionTTL`，覆盖默认心跳节奏绰绰有余）。备选「双端共用一个凭证」（旧版方案）：被控端与浏览器持同串，泄露面叠加；分离成本为零。`exec` 不进 CreateSession——中继不关心 shell 路径，它只属于 0xB3 任务内容（保持「任务内容 master 拼、worker 不解析」的硬约束）。

### D3：0xB3 内容 `终端节点ws地址|16位会话密钥|可执行路径`；编排顺序固定 CreateSession → SendCommand

ws 地址必须由 pty_worker 在 `CreateSession` 应答里返回（public_addr 是 worker 的部署知识，可能经 NAT/域名映射，master 台账里只有 rpc 拨号地址）。master 编排序：① 校验会话与入参 → ② Locate 主机归属 http 节点 → ③ 拨号所选 pty 节点 CreateSession → ④ 经归属节点 SendCommand 下发 0xB3 → ⑤ 应答浏览器 `{ws_addr, session_id, operator_token}`。②③④⑤ 任一步失败即中止并返回可读错误；③失败不下发任务，④失败则调 CloseSession 收回会话。exec 缺省由 master 按主机平台填 `/bin/bash` / `cmd.exe`。

### D4：proto 直接删 wsworker.proto、新增 ptyworker.proto，不走并行服务过渡

rpc-contract 的版本演进策略要求破坏性演进新增并行服务；但 `ws/v1` 从未暴露任何业务方法（骨架仅 GetStatus）、无存量调用方依赖其语义，并行保留一个空壳服务没有过渡价值，直接替换。PtyWorkerService 三方法：`GetStatus`（kind `pty` / spec `pty/v1`，meta_json 带终端端点公开地址）、`CreateSession(host_id, operator) returns (session_id, ws_addr, beacon_key, operator_token, expires_at)`、`CloseSession(session_id)`。

### D5：pty_worker 复用 workersdk，进程形态对齐三兄弟

`cmd/pty_worker` + `internal/ptyworker/{server,rpcserver,pty,localcfg}`。gRPC 经 `workersdk.NewWorkerRPCServer` 双令牌装配；终端数据面是独立 Gin（挂 1 条随机路由 + safedog 兜底），不复用 ControlGin（那是 http 控制面的装配）。配置 `pty_worker.json`：`{name, listen, public_addr, rpc_listen, rpc_addr, route, db, cert_dir, keys{key, access_key, rpc_token}}` + 旁挂 `key.txt`。默认端口：数据面 `:27004`（27001-27003 已占）、gRPC `:7930`（沿用被删 ws worker 的端口，单机端口预算不变）。`keys.key` 加入「必须一致」集合（现为 http/ws/file 三处，改为 http/file/pty）。数据库仅 `pty_worker.db` = `system_log`，会话纯内存（对齐 GrantTransfer 内存授权表）。

### D6：前端 xterm 直连，终端面板用全屏 Dialog

新增依赖 `@xterm/xterm@5`（xterm 5.x 的新包名，旧名 `xterm` 已废弃）+ `@xterm/addon-fit`（原生库，不用 Vue 封装——依赖轻、API 稳）。主机详情新增「超级终端」按钮 → 全屏 Dialog：在线 pty 节点下拉（来自台账 list）+ 可执行路径输入（按主机平台预填 `/bin/bash` / `cmd.exe`）→ 调 `POST /api/v1/c2/pty` → 成功后 `new WebSocket(ws_addr + '?type=c&key=<操作员凭证>')` 并挂 xterm。浏览器与 pty_worker 通常不同源（:9528/:27004），pty 侧 upgrader 已放行任意 Origin（现状如此）。断线时 xterm 打印状态并允许重开。

> 实施补充：`@xterm/addon-fit` 的 peer 依赖是 `@xterm/xterm`（不是旧包名 `xterm`），混用会装进两份 xterm，因此统一用新包名。

### D7：窗口尺寸用 WebSocket Ping 控制帧同步

终端尺寸是从浏览器到被控端 PTY 的控制信息，不能混进终端输入流（用户输入是任意文本，魔法前缀有碰撞可能），也不能新增数据帧类型（旧版后门会把未知控制帧当输入写进 shell）。因此在 beacon↔pty_worker 链路上用 **WebSocket Ping 载荷**承载：后门连上后发 `vbpty1:hello:resize` 声明能力，pty_worker 收到浏览器尺寸后回 `vbpty1:resize:<cols>:<rows>`，后门在 PingHandler 里用 `pty.Setsize` 调整 PTY 行列数并原样回 Pong。Ping/Pong 是 RFC 6455 控制帧，旧 pty_worker 的 gorilla 读循环会自动回 Pong 且不会把载荷交给应用，旧后门同样只会自动回 Pong——双向兼容，不会污染终端数据。浏览器→pty_worker 用二进制数据帧发 JSON（浏览器 JS 无法主动发 Ping）；文本帧仍专用于键盘输入。Windows 后门用管道模拟终端、没有真 PTY，不声明该能力。

## Risks / Trade-offs

- [浏览器侧 WS 明文] 与 fileworker 操作员直传（http :27002）现状一致；`cert_dir` 机制已预留 TLS 化空间 → 保持明文，TLS 化独立提案处理。
- [0xB3 内容明文落任务库] 内容含 ws 地址与 16 位密钥，与 0xA5/0xA6 一次性 token 明文落库同待遇；传输层有会话密钥信封加密，密钥用后即焚限制暴露窗口 → 可接受。
- [心跳慢于会话 TTL 的主机取不到任务] sleep_time 超过 10 分钟的极端主机，后门取任务时会话已回收 → 后门回报连接失败，操作员在前端看到超时提示后重试；不为极端配置拉长 TTL。
- [WS 半开连接检测缺失] 旧实现无 ping/pong，拔线场景依赖 TCP 超时与 janitor → 沿用现状，主动保活列入后续优化，不阻塞本变更。
- [删除 WebSocketWorkerService 是破坏性 proto 变更] 无存量业务调用方（骨架未接线）、台账自动清理 → 风险可控；若有第三方按 ws/v1 对接（不存在）则需并行期。

## Migration Plan

部署顺序：① 停用并移除 websocket_bind_worker 及其 json/db（如有部署）；② 部署 pty_worker（首启自动生成配置与 key.txt，终端输出 16 位接入密钥）；③ 升级 master（启动时自动清理 `kind='ws'` 台账记录）；④ 重新构建前端；⑤ 操作员在前端添加 pty 节点；⑥ 用新版模板生成后门（识别 0xB3）。存量后门不重生成也能继续用，仅超级终端会收到「不支持」回报。回滚：master + 前端回退即可，pty_worker 独立进程可单独停用，不影响其他能力；ws 骨架无需恢复（从未承载业务）。
