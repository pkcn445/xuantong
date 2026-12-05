# Proposal

## Why

控制面 v2 的会话状态机把"客户端自选的会话密钥"直接当成可信凭据：监听器在 RSA 握手里登记一个 pending 会话，随后**优先**取 pending 密钥去解封上线载荷，并且在载荷校验**之前**就把 pending 提升为 active。这带来两个后果。

其一，任何知道 `beacon_id` 的人都能顶掉真实主机——`beacon_id` 以明文出现在每一个请求头里，一次链路观测或一次日志泄露就足够。攻击者自己选一个会话密钥走完"握手 + 上线"，pending 被提升为 active，真实后端的会话随即失效（它会被判定会话无效而下线），操作员看到的是一台被接管的主机和一份伪造的执行结果。

其二，监听器会为任意随机 `beacon_id` 建立会话并在 `c2_hostinfo` 里建行，而会话表与主机表都没有任何上限：一次脚本化扫描就能让 worker 的内存与 SQLite 库无界增长。监听器成了放大器。

不做的后果：被控端列表与执行结果不再可信——对红队场景这直接污染战果；同时一台暴露在公网的监听器可以被廉价地灌满。

## What Changes

- **控制面会话以已激活会话为准**
  - pending 会话 MUST NOT 顶替已存在的活跃会话。
  - 上线载荷 MUST 先通过 GCM 解封与防重放校验，才允许把 pending 提升为 active（`ActivateSession` 从解封之前移到解封之后）。
  - 真实后端进程重启后用新密钥重新握手时，其新会话在旧会话仍然有效期间不被接受；旧会话按 TTL 淘汰后自动恢复（该期间后端持续重试，不需要操作员介入）。

- **会话与主机台账有界**
  - 活跃会话按 TTL 淘汰，TTL 由该主机的 sleep 与 jitter 余量推导并设下限与上限；会话表设容量上限，超限时淘汰最久未见者。
  - `c2_hostinfo` 设容量上限：超限时先清理最久未上线的离线主机行；仍超限则拒绝新建并记录日志。

- **异常会话可观测**
  - 对"已有活跃会话却重新握手""握手登记后未完成上线""因容量上限拒绝建行"三类事件写 worker 系统日志。

- **不动线上握手格式**：本变更不改 RSA 握手报文结构，存量 v2 载荷继续可用（每载荷密钥是独立提案）。

## Capabilities

### New Capabilities

- `beacon-session`: 控制面会话的身份与生命周期——pending 与 active 的权威关系、载荷校验与会话提升的先后顺序、会话与受控主机台账的容量上限与淘汰策略、异常会话的可观测性。本能力不覆盖握手报文的格式与加密算法本身（属 beacon-protocol），也不覆盖编译期调度与在线判定语义（属 beacon-scheduling）。

### Modified Capabilities

（无。本变更不改动 beacon-protocol 与 beacon-scheduling 的既有 requirement，避免与尚未归档的 `add-http-beacon-profile` 变更在同一 requirement 上产生合并冲突。）

## Impact

- **进程**：http_bind_worker（控制面会话管理器 `internal/httpworker/hostmgr`、控制面处理器 `internal/httpworker/httplisten`）。
- **文件**：`internal/httpworker/hostmgr/manager.go`、`internal/httpworker/httplisten/v2.go`、`internal/httpworker/httplisten/codec.go`、`internal/httpworker/rpcserver/server.go`（主机列表的在线判定随之变化）、`pkg/model/c2.go`（主机台账容量治理所需的查询辅助）。
- **协议面**：**不改**控制面/数据面路由下标、任务类型、token 传输位置、桶权限与 RSA 握手报文结构；`pkg/proto/*.proto` 无字段变更；**Beacons 后门模板树无需同步改动**（后端侧状态机变更，线上格式不变）。
- **数据面**：无影响。
- **行为变化（对操作员可见）**：
  - 后端进程重启后，其主机在旧会话 TTL 到期前显示为离线（TTL 由 sleep/jitter 推导，通常数分钟），到期后自动恢复；
  - `c2_hostinfo` 超过容量上限时会自动清理最久未上线的离线主机行，人工备注与该主机的历史任务日志随行删除——操作员需知悉。
- **依赖顺序**：本变更描述的是控制面 v2 的语义，而 v2 的规格增量目前仍在未归档的 `add-http-beacon-profile` 变更里。**该变更必须先归档**，本变更的 delta 才能合并到已描述 v2 的基线规格上。
