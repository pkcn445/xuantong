# Proposal

## Why

上一轮变更（`2026-11-16-data-plane-session-key`）把数据面从部署级共享密钥换成了「每台主机一把握有的会话密钥」，但派生材料 `dp_secret` 本身是**部署级共享秘密**：master / fileworker / ptyworker 三份配置必须逐字节同值。

问题出在这三份配置分属三个独立进程、各自首启自动生成随机缺省值——**没有人手工同步，它们就永远不相等**。实测 `--init` 各生成一份：master `184c3bc8…`、fileworker `e05ef1db…`；本机三节点部署里三者也两两不等。结果是文件节点侧的数据面会话密钥永远协商不上，主机详情里的文件任务报错，而这条失败**没有任何显式信号**——操作员看到的是「文件投递失败」，根因却躺在三份互不相干的配置文件里。

更根本的是职责越界：master 为此持有派生材料并新增 0xB6 任务类型，把「资源协调者」变成了「密钥持有者」。而这恰恰是 master 不该承担的部分——它只需要替操作员向文件节点要一把临时访问凭据，然后把凭据原样转交出去。

顺带暴露的第二个问题：凭据体系本身就不统一——后门侧一次性 token 是 16 位、操作员侧 token 可复用、curl 侧 key 又是另一套长度与上限；后门与操作员两类凭据在文件节点内存里**没有数量上限**（只有 curl 类有 50），长期运行是无界增长。

不做的后果：每一套新环境都要手工把同一个 32 字节十六进制串复制进三个互不相干的配置文件，漏一处就静默失败；而后续任何「按传输隔离密钥」的需求都会继续沿共享秘密的模式扩张，把 master 与每个 worker 的关系绑得更死。

## What Changes

- **BREAKING — 取消 `dp_secret` 共享秘密**：删除派生包 `pkg/beacondp`、0xB6 任务类型、`X-VB-Beacon-Id` / `X-VB-DP-Key` 声明头、后端的 `dp_key_ready` 上报、`crypto.require_session_key` 开关，以及 master / fileworker / ptyworker 三份配置里的 `keys.dp_secret`。文件面不再存在「部署级共享密钥」这个概念。
- **BREAKING — 凭据统一为文件节点铸造的 32 位临时访问凭据**：文件节点是**唯一**铸造方；凭据只存在文件节点进程内存；被控端类凭据单次使用；三类凭据共用同一张内存授权表，统一上限 **100**，超限时淘汰「最早创建且未被会话占用」的一把（现状：被控端类与操作员类均无上限）。
- **BREAKING — 后门数据面改为「凭据即密钥」的握手**：后门把凭据当 AES-128-CBC 密钥加密首帧握手帧，文件节点遍历内存中的凭据逐把试解，命中后签发一次性会话密钥，后续分片加密改用会话密钥；部署级 `keys.key` 不再参与文件面加解密。
- **BREAKING — 文件节点规范标识 `file/v2` → `file/v3`**；文件节点能力特征 `dp_key_v1` → `cred_handshake_v1`；后门 `caps` 新增 `file_cred_v1`（`dp_key_v1` 保留但语义收窄为**终端面**会话密钥模式）。master 在编排文件类任务前做能力校验，不匹配即明确报错，**不做降级回落**。
- **BREAKING — 插件加载（0xA8）首次纳入凭据体系**：今天插件拉取凭对象 key 直取、无任何授权凭据；改为 master 先申请插件分区 PULL 凭据、再随任务下发。
- **操作员直传改用凭据头承载**：master 申请到的操作员凭据由浏览器 / AI / curl 以 `X-VB-Cred` 头携带（不再用查询串 `?token=`）；curl 面的临时上传凭据统一为 32 位。
- **master 退化为纯协调者**：只做权限与桶策略校验、向用户选定的文件节点申请凭据、把凭据原样转发或返回、记录审计；不持有任何派生材料，不参与加解密。

## Capabilities

### New Capabilities

（无——凭据模型与握手的行为分别落在既有的 `file-transfer` 与 `data-plane-cipher` 两个能力里，不另立新能力。）

### Modified Capabilities

- `file-transfer`: 凭据模型改为「文件节点铸造、32 位、只存文件节点内存、被控端类单次消费、三类共用同一张表且统一上限 100」；投递/回传/插件任务内容里的凭证段改为凭据；凭据在帧内的承载方式改为握手首帧；操作员直传改用凭据头；master 的职责收窄为纯协调。
- `data-plane-cipher`: 文件面的**密钥来源协商**由「带外声明头」改为「凭据握手」——新增凭据即密钥、首帧密文试解、一次性会话密钥三条要求；「新旧端混跑四种组合均可用」改为「直接破坏性切换」。**与既有要求「接收端 MUST NOT 通过试解推断密钥来源」直接冲突，本变更显式改写该条。**
- `beacon-protocol`: 删除「设置数据面密钥任务 0xB6」整条要求；文件与插件类任务的内容格式改为携带凭据；后门 `caps` 新增 `file_cred_v1`、`dp_key_v1` 语义收窄。
- `rpc-contract`: 删除 `HostInfoMsg.dp_key_ready` 字段及其要求；文件节点规范标识提升为 `file/v3`；文件节点能力特征改为 `cred_handshake_v1`；三个授权接口的响应改为返回凭据。
- `object-storage`: 插件分区「按对象 key 拉取、不需要一次性凭证」改为必须持有效 PULL 凭据；shellcode 常驻 key 直取在数据面关闭；temp 分区「取完即删」的凭证消费语义与凭据握手对齐。
- `curl-upload`: 临时上传凭据统一为 32 位并入统一的凭据表与 100 上限；签发、撤销、审计语义随之调整。
- `console-webui`: 文件下载/上传改用 `X-VB-Cred` 头；curl 面板展示的凭据长度与状态口径更新；任务日志的脱敏口径从「一次性 token」改为「凭据」。
- `worker-sdk`: 文件节点规范标识与能力特征语义更新；SDK 的文件节点包与示例随 grant 响应字段改名同步。

### Removed Capabilities

- `data-plane-session-key`: **整个能力退役**。它的全部要求（派生规则、0xB6 下发、带外声明、fail-closed 开关、就绪状态观测、存量载荷回落）都建立在 `dp_secret` 之上，随本次改写一并移除；本变更的 `.openspec.yaml` 已置 `retire_capabilities: true`，归档时该主规格文件被删除。终端面（0xB3）的会话密钥模式由 `pty-terminal` 与 `rpc-contract` 承担，不随本能力退役。

## Impact

- **协议面三处同步（硬规矩）**：
  1. `sdk/proto/fileworker.proto`：三个授权接口的响应字段由 `token` / `key` 改为 `credential`（32 位十六进制）；`sdk/proto/listenerworker.proto`：`dp_key_ready`（字段 19）改为 `reserved 19;`（不重用字段号）。两份 `.pb.go` 重新生成，并同步 `vendor/xuantong/sdk/**`（当前两份逐字节一致，构建走 `-mod=vendor`）。
  2. `docs/rpc-spec.md` 与分发副本 `sdk/docs/rpc-spec.md`：文件数据面章节改写为「凭据 + 握手 + 会话密钥」，任务类型表删 0xB6 一行、0xA5/0xA6/0xA8/0xA3/0xB4 的内容格式同步。
  3. **Beacons 四棵模板树**（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}`）：`core/fileopt.go`（握手帧、会话密钥选取、删除两个声明头）、`core/plugin.go` 与 `core/plugin_bof.go`（插件/载荷拉取走同一握手）、`core/send.go`（删 0xB6 分支、caps 增 `file_cred_v1`）、`core/beaconproto.go`（删 `DpKeyReady` 上报）、`core/datakey.go`（**整文件删除**）——由既有 parity 测试守护跨树一致。**C stager 源码树不消费数据面密文（`ShellCode/C/shellcode.c` 内无任何 AES 调用），不改动**；`RAPI[5]` 的 stage 分段拉取（CRC32 校验和链）不在本次范围，保持原样。
- **任务类型变更（破坏性）**：**删除** 0xB6。0xA5 / 0xA6 / 0xA8 / 0xA3 / 0xB4 的**段数与分隔符位置不变**，只是对应位置的凭证段换成 32 位凭据（0xA8 的第 2 段由「插件对象 key」变为「凭据」，是唯一的位置语义变化）。**路由下标不变**（`API[6]` / `RAPI[7]` 布局不动）、**桶权限矩阵不变**。
- **进程与配置**：master（`internal/master/api/{file,plugin,inject,filemgr,curlkey,tasksummary,cmd,host}.go` 编排与脱敏；`internal/master/api/dpkey.go` **删除**）、http_bind_worker（`internal/httpworker/httplisten/v2.go` 与 `pkg/model/c2.go` 删就绪字段；`internal/httpworker/builder` 模板树）、fileworker（`internal/fileworker/transfer` 凭据表重写；`internal/fileworker/beaconapi` 握手与选钥；`internal/fileworker/rpcserver` 规范标识与能力特征；`internal/fileworker/api` 与 `internal/fileworker/curlapi` 凭据头）、ptyworker（`internal/ptyworker/localcfg` 与 `internal/ptyworker/server.go` 删除**从未被消费**的 `keys.dp_secret`）。配置连带：`Config/master.json`、`fileworker.json`、`ptyworker.json` 的 `keys.dp_secret` 全部删除；`keys.key` 的部署约定由「http / pty / file / proxy 四者同值」收敛为「http_bind_worker / pty_worker / proxy_worker 三者同值」（文件面不再消费它）。
- **能力标识与升级判定**：文件节点 `spec` 提升为 `file/v3`、`features` 改为 `cred_handshake_v1`；后门 `caps` 新增 `file_cred_v1`。两者**只在添加/探活时刷新**，因此升级后需在「节点管理」点一次探活，master 才能识别新节点能力——升级说明必须写明这一点，并要求 master / http_bind_worker / fileworker 同批升级 + 重新编译全部载荷。
- **依赖**：不引入新的第三方依赖。`pkg/crypto` 与四棵模板树的 `tools/aestools.go` 保持逐字节一致（`cipher_parity_test.go` 守护），握手所需的加解密能力复用既有实现，**不改这两处**。
- **不在本提案范围（Non-Goals，详见 design.md）**：浏览器侧载荷加密 / 端到端加密；0xB5 代理隧道与 0xB3 终端面的密钥体系；`RAPI[5]` stage 分段拉取；旧协议双栈兼容；监听器规范标识（`http/v1`）的提升。
