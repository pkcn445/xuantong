# Proposal

## Why

控制面 v2 的两阶段握手**只证明"客户端知道会话密钥"，不证明"客户端是这个载荷"**：

- RSA-OAEP 的公钥 `RSA_PUBLIC_KEY` 与 `BEACON_SALT` 都被编译进了后门载荷（`internal/httpworker/builder/builder.go:398-400` 写入模板的 `config/conf.go`），对任何拿到载荷的人都是公开的。
- 会话密钥由**后端自己随机生成**（`core/beaconproto.go` 的 `Handshake()` 每次生成 32 字节新密钥），监听器只是把它记下来——它没有任何办法判断"这个密钥是不是我的载荷应该持有的"。

后果是：**任何拿到载荷副本的人都能对监听器完成一次合法的握手**，用自己选的会话密钥为**任意** `beacon_id` 建立会话。而 `beacon_id` 是明文放在每一个请求头里的，链路观察者一次抓包就能看到。

`harden-beacon-session`（同一批次的另一条变更）已经把"顶替一个在线主机的活跃会话"堵住了——活跃会话不再被 pending 顶替，载荷校验通过才提升会话。但它堵不住剩下这三件事：

1. **伪造主机条目**：攻击者用自己的 `beacon_id` 完成握手并上线，监听器就在主机列表里多出一台"主机"（hostname/username 随便填）。操作员分不清哪台是真的——这直接污染战果。
2. **接管"当前离线"的主机**：真实主机暂时不在线（重启、断网、午休）时，攻击者用该主机的 `beacon_id` 完成握手即可接管；任务会发给攻击者，结果也可以由攻击者伪造。
3. **刷主机台账**：批量握手即可让主机列表与数据库膨胀（`harden-beacon-session` 的容量上限能兜住内存与库，但伪造出来的条目本身仍然是污染）。

这三件事的共同点是：**监听器没有"这个客户端是我发出去的载荷吗"的判据**。

不做的后果：被控主机列表与执行结果仍然可以被任意持有载荷副本的一方伪造或接管。对红队平台来说，这是"战果可被伪造"级别的缺陷——比崩溃更严重，因为它悄悄地产出错误的结论。

## What Changes

- **每个编译产物带一份自己的载荷密钥**：编译时为该产物生成随机 `payload_salt`（16 字节），并派生 `payload_key`（32 字节）写进载荷配置。
- **握手必须携带载荷证明**：握手材料新增 `payload_salt` 与 `proof` 两段，`proof = HMAC-SHA256(payload_key, 固定前缀 ‖ 时间戳 ‖ nonce ‖ beacon_id ‖ 会话密钥)`。监听器用自己的监听器秘密派生 `payload_key` 并常量时间校验；校验不过即拒绝握手。
- **载荷与主机身份的绑定策略可配置**：监听器持久化 `payload_salt → beacon_id` 的绑定。默认宽松（同一载荷可对应多个主机身份，绑定只作记录，保留"一份载荷投放多台"的运维习惯）；严格模式下同一载荷同时只允许一个主机标识，换标识的握手一律拒绝并记日志。
- **过渡开关**：监听器配置提供 `required`（默认）与 `optional` 两种模式；`optional` 下接受无证明的旧握手并记录告警，供存量载荷重编译期间使用。
- **破坏性变更**：默认模式下，**存量载荷必须重新生成并重新部署**（与控制面 v1→v2 升级时一样）。`optional` 模式提供过渡窗口。

## Capabilities

### New Capabilities

- `beacon-payload-proof`: 控制面握手的载荷身份证明——每载荷密钥的生成与派生、握手证明的构造与校验、一个载荷对应一个主机身份的绑定规则、以及过渡期的模式开关。本能力只约束"客户端能否证明自己是我发出去的载荷"；会话的权威关系与生命周期属 `beacon-session`，握手报文其余字段与信封格式属 `beacon-protocol`。

### Modified Capabilities

（无。控制面 v2 的规格增量仍在未归档的 `add-http-beacon-profile` 变更里，本变更不与其在同一 requirement 上产生合并冲突。）

## Non-Goals

- **不改会话密钥的生成方式**：会话密钥仍由后端随机生成、由监听器记录（属 `beacon-session`）。
- **不改信封、编码、padding、时间戳窗口与路由下标**：只扩展握手材料本身。
- **不改后门数据面**：文件直传、终端、转发隧道的数据面密文格式属 `harden-data-plane-cipher`。
- **不做载荷密钥的远程吊销**：载荷密钥的有效性只由"监听器知道正确的派生结果"保证；某个载荷的密钥泄漏后无法远程吊销（只能重编译该载荷并改绑定）。
- **不改编译产物的投递方式**：产物仍旧写 fileworker 的 `trojan`/`shellcode` 桶，下载与投递流程不变。
- **不引入双向证书或公钥基础设施**：证明用对称 HMAC，避免给载荷塞私钥。

## Impact

- **进程**：http_bind_worker（监听器握手校验、编译期密钥派生）。
- **文件**：
  - `internal/httpworker/localcfg/localcfg.go`（监听器秘密的生成与持久化、证明模式配置）
  - `internal/httpworker/builder/builder.go`（编译期生成 `payload_salt`、派生 `payload_key`、写入模板配置）
  - `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Linux,Windows}}/config/conf.go`（新增两个常量）
  - `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Linux,Windows}}/core/beaconproto.go`（`Handshake()` 计算并携带证明）
  - `internal/httpworker/httplisten/v2.go`（握手的证明校验与绑定检查）
  - `internal/httpworker/hostmgr/` 或新增小包（`payload_salt → beacon_id` 绑定与持久化）
  - `pkg/model/`（绑定表的模型）
- **协议面（CLAUDE.md 的"三处同步"规矩）**：
  - `pkg/proto/*.proto`：**无变更**——证明材料在后门与监听器之间直接传递，不经 gRPC 消息。
  - `docs/rpc-spec.md` 控制面章节：MUST 补握手的证明字段、校验规则与绑定规则。
  - Beacons 后门模板树：MUST 同步（4 棵树），并由既有的 `internal/httpworker/builder/beacon_parity_test.go` 守护一致性。
- **数据面**：无影响。
- **行为变化（对操作员可见）**：
  - 存量载荷在默认模式下会**握手失败**（表现为后门上线失败、主机不出现）→ 必须重新编译并重新部署载荷；`optional` 模式可用于过渡。
  - 同一份载荷被部署到多台主机时，默认（宽松）策略下**全部可以上线**；若操作员把绑定策略切到严格，则只有**第一台**能完成握手，其余会被拒绝并留痕（这是本变更刻意提供的可选约束，见 design.md 决策 4）。
  - 每次编译产物新增一个可追溯的载荷标识（`payload_salt` 的展示形式），便于操作员把主机与产物对应起来。
- **依赖顺序**：与 `harden-beacon-session` 一样，本变更描述的是控制面 v2 的语义，而 v2 的规格增量仍在未归档的 `add-http-beacon-profile` 变更里——**该变更必须先归档**，本变更的 delta 才能合并到已描述 v2 的基线规格上。
