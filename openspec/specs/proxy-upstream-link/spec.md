# proxy-upstream-link Specification

## Purpose
定义代理节点之间的「互联通道」（upstream link）：下游代理节点 A 保存上游代理节点 B 的 SOCKS5 出口地址与凭据，A 上的转发以 `exit_mode=upstream` 声明经 B 的 SOCKS5 出口拨目标，从而让「A 网络里的工具 → 代理节点 A → 代理节点 B → B 网络里的目标」成立；B 的转发本身也可以是 `exit_mode=upstream`，形成多级接力。本能力覆盖创建编排、凭据加密落库与不回显、数据面 SOCKS5 客户端语义、健康状态与删除编排；下游转发自身的模式矩阵与 0xB5 语义属于 `proxy-forward`，RPC 方法契约属于 `rpc-contract`。

## Requirements

### Requirement: 互联通道的创建编排与凭据加密落库

互联通道 MUST 由 master 编排创建，MUST NOT 由操作员直接提交上游地址与口令。创建流程 MUST 为：在**上游**代理节点 B 上创建一条 `mode=socks5`、`exit_mode=worker` 的转发（`listener_worker`/`host_id` 为空、目标为 `-`、端口由 B 的 `ProbePort` 推荐），取得 B 的 `public_addr`、`forward_id` 与一次性 `client_key`；再在**下游**代理节点 A 上调用 `CreateUpstreamLink`，携带 `link_id`（master 生成，幂等键）、`name`、`peer_addr`（B 的 SOCKS5 出口地址）、`peer_forward_id`、`username`（等于 B 的 `forward_id`）、`password`（等于 B 转发的 `client_key`）、`created_by` 与 `remark`。

A MUST 校验 `link_id` 非空、`peer_addr` 为合法 `host:port`、`peer_forward_id` 非空、`password` 非空；随后 MUST 以一次真实 SOCKS5 握手 + CONNECT（探测目标取上游代理节点自身地址）验证通道可用。验证失败 MUST 返回业务失败且 MUST NOT 落记录，由 master 回滚：删除 B 上刚创建的转发，并删除 A 上可能已存在的同 `link_id` 记录。验证通过后 A MUST 用节点本地密钥 `keys.local_key`（16 位）对 `password` 做 AES 加密，MUST 只在内存保留明文，MUST 在 `proxy_upstream` 表落 `password_cipher` 等元数据（`id`、`name`、`peer_addr`、`peer_forward_id`、`username`、`status=active`、`created_by`、`created_at`、`remark`、`last_ok_at`），MUST NOT 落任何明文口令。

同一 `link_id` 幂等重试且参数一致时 A MUST 返回既有记录，MUST NOT 重复握手或重复落库；参数（含口令）不一致时 MUST 返回冲突错误，MUST NOT 覆盖原记录。`CreateUpstreamLink` 的请求与应答、`ListUpstreamLinks` 与 `RemoveUpstreamLink` 的应答 MUST NOT 回显 `password`；`username` MAY 展示（即 `peer_forward_id`）。master 在创建流程中得到的一次性 `client_key` MUST 只用于写入 A 的加密记录，MUST NOT 写入审计、执行日志、审批结果或浏览器响应。

#### Scenario: 创建互联通道成功

- **WHEN** 操作员选择下游代理节点 A 与上游代理节点 B 创建互联通道
- **THEN** master 在 B 上创建 `mode=socks5, exit_mode=worker` 转发并取得 `public_addr`/`forward_id`/`client_key`
- **AND** master 在 A 上创建加密落库的互联通道，A 完成一次 SOCKS5 握手 + CONNECT 验证
- **AND** 返回链路元数据（id、name、两端地址、状态），响应与审计中不含口令

#### Scenario: 验证失败回滚

- **WHEN** A 连接 B 的 SOCKS5 出口、握手或 CONNECT 验证失败
- **THEN** A MUST 返回业务失败且不落记录
- **AND** master MUST 删除 B 上刚创建的转发并返回可读错误，MUST NOT 留下半条链路

#### Scenario: 幂等与冲突

- **WHEN** master 用同一 `link_id` 与相同参数重试创建，或参数不一致
- **THEN** 参数一致时 A MUST 返回既有记录且不重复握手
- **AND** 参数或口令不一致时 MUST 返回冲突错误且不覆盖原记录

#### Scenario: 口令落库为密文

- **WHEN** 互联通道创建成功后检查 `proxy_worker.db` 与节点日志
- **THEN** 库中 MUST 只有用 `keys.local_key` 加密的 `password_cipher`
- **AND** 数据库、系统日志、列表应答与 master 审计中 MUST NOT 出现口令明文

### Requirement: 经互联通道的上游 SOCKS5 出口

`exit_mode=upstream` 的转发 MUST 经互联通道把每条外部连接交给上游 SOCKS5 出口：对固定目标转发（`mode=port`）MUST 以转发目标作为 CONNECT 目标；对 SOCKS5 转发（`mode=socks5`）MUST 以客户端请求中给出的目标作为 CONNECT 目标。A MUST 对每条外部连接（或每个 SOCKS5 CONNECT）建立到 `peer_addr` 的 SOCKS5 客户端连接，完成 `username`/`password` 认证后发送 CONNECT，并把上游应答的 REP 原样回报给本地客户端（固定转发无 SOCKS5 应答，上游失败即关闭本地连接）。连接建立后 A MUST 只做字节透传，MUST NOT 解密、改写或缓存业务字节。

多级接力 MUST 通过「上游转发自身也配置 `exit_mode=upstream`」实现：B 收到来自 A 的 SOCKS5 CONNECT 后按其自身转发模式继续按上游出口拨号，形成 A→B→C 链；链上每个中间节点只搬字节，最终出口由链末节点决定。A MUST NOT 在通道不可用时回落到本机直连或其它出口（fail-closed），MUST 以可读错误结束本次连接。

A MUST 维护链路健康状态：上游握手与 CONNECT 应答成功（即使 REP 非 0 表示目标不可达）MUST 记为协议层健康并把状态置 `active`、刷新 `last_ok_at`、清空 `last_error`；连接上游、认证或 CONNECT 协议层失败 MUST 把状态置 `error` 并写入可读 `last_error`（不含口令）。链路 MUST 统计运行期累计流量与活动连接数（下游→上游、上游→下游两个方向），计数 MUST NOT 落库为业务元数据。

#### Scenario: 固定转发经上游出口

- **WHEN** `mode=port, exit_mode=upstream` 的转发收到外部连接
- **THEN** A MUST 连到 `peer_addr`、完成 SOCKS5 认证并 CONNECT 转发目标
- **AND** 成功后透传双向字节，失败则关闭本地连接并记录链路错误

#### Scenario: SOCKS5 转发经上游出口

- **WHEN** `mode=socks5, exit_mode=upstream` 的转发收到 CONNECT 请求
- **THEN** A MUST 以客户端请求的目标向上游发起 CONNECT
- **AND** 上游的 REP MUST 原样回给客户端，成功则透传字节

#### Scenario: 多级接力

- **WHEN** B 上的转发同样配置为 `exit_mode=upstream` 指向 C
- **THEN** A 的外部连接经 B 的 SOCKS5 出口继续转到 C 的 SOCKS5 出口
- **AND** 每一跳只搬运字节，最终目标由链末节点拨号

#### Scenario: 不回落直连

- **WHEN** 互联通道记录缺失、口令不可用或上游不可达
- **THEN** A MUST 以可读错误结束连接，MUST NOT 改为本机直连目标
- **AND** 链路状态置 `error` 并记录原因

### Requirement: 互联通道的列举、健康状态与删除编排

A MUST 提供互联通道列表，返回 `id`、`name`、`peer_addr`、`peer_forward_id`、`status`（`active`/`error`）、`last_error`、`created_at`、`created_by`、`remark`、运行期 `bytes_in`/`bytes_out`/`active_conns` 与 `last_ok_at`；MUST NOT 返回 `password`、`password_cipher` 或任何可还原口令的材料。进程重启后 A MUST 从库中恢复互联通道并解密口令到内存；解密失败时 MUST 把该链路置 `error` 并写入可读 `last_error`，MUST NOT 回落默认口令、MUST NOT 静默删除记录。

删除编排 MUST 为：A 执行 `RemoveUpstreamLink` 成功后，master 再删除 B 上对应的 SOCKS5 转发；顺序 MUST NOT 颠倒（避免 A 继续指向上游已删除的出口）。A MUST 拒绝删除仍被非 closed 转发引用的互联通道，返回可读原因并提示先删除引用它的转发（fail-closed）。B 上转发删除失败时，master MUST 返回可读错误并 MUST 在错误信息中给出遗留的 `forward_id` 以便人工清理；A 侧链路已删除时 master MUST NOT 留下指向已删除转发的引用。

master MUST 为列举、创建、删除提供受权限点保护的控制台接口：`/c2/proxy/link/list` 要求 `proxy:view`，`/c2/proxy/link/create` 与 `/c2/proxy/link/remove` 要求 `proxy:danger`；创建/删除 MUST 写执行日志 `proxy_link_create`/`proxy_link_remove`（含 A/B 节点名与 `link_id`，不含口令、`client_key` 或上游转发 key）。

#### Scenario: 列表不含口令

- **WHEN** 操作员或 MCP 列举某代理节点的互联通道
- **THEN** 返回元数据、状态、最近成功时间与运行期流量/连接数
- **AND** MUST NOT 出现口令、`client_key`、上游转发 key 或密文

#### Scenario: 删除被引用的通道

- **WHEN** 一条互联通道仍被某个 active 转发引用时执行删除
- **THEN** A MUST 拒绝删除并返回「请先删除引用该通道的转发」类可读原因
- **AND** 链路记录与上游转发均保持不变

#### Scenario: 删除编排

- **WHEN** 操作员删除一条未被引用的互联通道
- **THEN** master 先让 A 删除链路，再删除 B 上的 SOCKS5 转发
- **AND** B 上转发删除失败时返回的错误 MUST 包含该 `forward_id` 供人工清理

#### Scenario: 重启后恢复

- **WHEN** 代理节点进程重启且库中存在互联通道
- **THEN** A MUST 恢复链路记录并把解密出的口令只保存在内存
- **AND** 口令解密失败时 MUST 置 `error` 并给出可读原因，由操作员删除/重建
