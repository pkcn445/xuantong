# Proposal

## Why

部署级共享密钥 `keys.key`（后门通讯 AES 密钥）是本平台最后一块跨进程共享秘密，与上一轮已退役的 `dp_secret` 属同一类问题，且更严重：

- **缺省值是公开常量** `pkcnpkcnpkcnpkcn`（`sdk/workersdk/config.go`），出厂即等于无密钥保护；
- **要求多份独立配置逐字节同值**（http_bind_worker / pty_worker / proxy_worker），各节点首启各生成随机缺省，实际部署中永远配不上；
- **失配完全静默**：代理面数据帧解密失败只关闭 stream 且无任何日志，操作员看到的是「转发建了但不通」；终端面报「终端会话密钥不匹配」，不提示是配置不一致；
- **密钥直接进了所有已编译载荷的字节**（`config.KEY`），任一载荷泄露即泄露部署级密钥。

文件数据面已在 `2026-11-20-file-credential-handshake` 中完成同构改造（文件节点独家铸发凭据 → master 只转发 → 加解密不经 master）。本次把终端面与代理面对齐到同一模式，拆除 `keys.key` 这一共享秘密。

不做的后果：`keys.key` 继续以公开常量出厂、继续要求人工跨节点对齐、继续在失配时静默失败，且与文件面已确立的架构原则相互矛盾——master 只做协调、各节点自持凭据这一原则在本平台只落实了三分之二。

## What Changes

- **BREAKING** 终端面（0xB3）取消「存量共享密钥模式」：pty_worker 只按会话铸发 32 位十六进制会话密钥，后端侧 `ptyFrameKey` 只接受该形式，删除 `config.KEY` 分支。master 不再按能力回落共享模式，改为 fail-closed 拦截并提示重新编译载荷。
- **BREAKING** 代理面（0xB5）数据帧密钥不再由部署级密钥派生：代理节点在控制帧 `open|<token>` 后追加下发一把 per-stream 密钥，后端直接用作帧密钥，删除 `DeriveKey(config.KEY, access_key, stream_token)` 派生式与后门侧 `config.KEY` 依赖。
- **BREAKING** 删除后门编译配置项 `config.KEY` 及 `Builder.Key`：四棵后门模板树的 `config/conf.go` 不再写入 `KEY`，编译产物不再携带部署级通讯密钥。
- **BREAKING** 删除各节点配置项 `keys.key`（http_bind_worker / pty_worker / fileworker / nc_worker / proxy_worker）与 `--beacon-key` 命令行覆盖：部署约定中不再存在「三节点 `keys.key` 同值」这一条。
- 代理节点转发密钥的落库加密改用**节点本地密钥**（proxy_worker 自持、仅存本地配置），不再依赖部署级共享秘密；存量转发因密文解不开标记为 `bind_error`，操作员经「重新下发」重建。
- master 新增终端面与代理面的能力校验（对齐文件面 `ensureFileCredHandshake` 的 fail-closed 范式），后门或节点不具备对应能力时明确报错，不下发必然失败的任务。
- 代理节点 `GetStatus` 上报新能力特征 `proxy_stream_key_v1`；`dp_key_v1` 语义收敛为「终端面会话密钥模式（唯一模式）」。

## Capabilities

### New Capabilities

无。本次改造是把既有能力（终端面、代理面）的密钥来源换成与文件面同构的模型，不引入新的系统能力边界。

### Modified Capabilities

- `pty-terminal`: 「后门侧连接密钥按会话铸发且一次性消费」删除共享密钥模式与长度承载模式的约定；「终端字节流不经 master 中转」删除共享密钥模式分支；「master 跨节点编排终端会话」由按能力回落改为 fail-closed 拦截。
- `proxy-forward`: 「转发数据使用按转发与 stream 派生的 AES 密钥加密」改为由代理节点下发 per-stream 密钥，不再派生自部署级 `keys.key`。
- `beacon-protocol`: 0xB5 控制帧格式由 `open|<stream_token>` 扩展为 `open|<stream_token>|<stream_key>`，数据帧密钥改用下发的 per-stream 密钥；`config.KEY` 从后门配置中移除。
- `deployment-bootstrap`: 删除 `--beacon-key` 命令行覆盖与「多份配置 `keys.key` 完全一致」的引导场景。
- `data-plane-cipher`: 「文件面凭据握手为破坏性切换且不保留双栈」中「终端面与代理面的既有加密方式 MUST NOT 受本条影响」的限定随本次改造失效，改为三者统一为节点铸发凭据的破坏性切换。

## Impact

**协议面**

- 后门任务类型 `0xB3`（终端会话）：内容第 2 段由「16 字符共享密钥或 32 位 hex 会话密钥」收敛为**仅** 32 位 hex 会话密钥。
- 后门任务类型 `0xB5`（端口转发）：任务内容四段格式不变（`控制WS地址|16位转发key|目标地址|转发ID`）；变化在**控制隧道帧格式**——`open|<stream_token>` 扩展为 `open|<stream_token>|<stream_key>`，由代理节点下发、后端消费。

**进程与代码**

- master（`internal/master/api/`）：`pty.go` 编排、`proxy.go` 编排、`dataplane.go` 能力常量与校验、`cmd.go` 任务内容脱敏复核。
- http_bind_worker（`internal/httpworker/`）：`builder/builder.go` 编译配置生成、`builder/beacons/http/*/` 四棵模板树、`localcfg/localcfg.go`、`server.go`。
- pty_worker（`internal/ptyworker/`）：`pty/pty.go` 会话密钥、`rpcserver/server.go`、`server.go`、`localcfg/localcfg.go`。
- proxy_worker（`internal/proxyworker/`）：`forward/manager.go`、`forward/data.go`、`forward/crypt.go`、`rpcserver/server.go`、`server.go`、`localcfg/localcfg.go`。
- fileworker / nc_worker（`internal/fileworker/localcfg/`、`internal/ncworker/localcfg/`）：删除从未消费的 `keys.key` 残留字段。

**RPC 与 SDK**

- `sdk/proto/ptyworker.proto`：`CreateSessionReq.data_key_mode` 字段退役（字段号 5 保留不用），重新生成 `sdk/proto/ptyworker.pb.go` 并同步 `vendor/xuantong/sdk/proto/`。
- `sdk/workersdk/meta.go`：能力常量 `dp_key_v1` 语义调整、新增 `proxy_stream_key_v1`。
- `sdk/workersdk/config.go`：删除 `DefaultBeaconKey` 常量。

**后门模板（Beacons 源码同步改动）**

- `internal/httpworker/builder/beacons/http/Linux/core/pty.go` 与 `Windows/core/pty.go`：`ptyFrameKey` 只接受 32 位 hex。
- `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/Windows,ShellCode/Linux}/core/proxy.go`：控制帧解析与帧密钥来源。
- `internal/httpworker/builder/beacons/http/*/config/conf.go`：删除 `var KEY`。
- `internal/httpworker/builder/beacon_parity_test.go`：新增分组一致性断言与「不含 `config.KEY`」防回归断言。

**文档**

- `CLAUDE.md`：部署约定、任务类型表 0xB3/0xB5、后门协议契约段。
- `docs/rpc-spec.md` 与 SDK 分发副本 `sdk/docs/rpc-spec.md`：数据面密钥来源章节。

**升级要求**：master 与全部五类 worker、以及所有已编译载荷 MUST 同批升级——存量载荷的终端面与代理面能力均失效，master 会 fail-closed 拦截并提示重新编译。
