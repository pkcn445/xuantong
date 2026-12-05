# Proposal

## Why

proxy_worker 的转发监听端口（compose 默认发布 30000-30099 到公网）对任何能连上的客户端完全开放：`handleExternal` 不检查任何凭据（`internal/proxyworker/forward/manager.go`），连上即被登记为 pending 并触发 `open|<token>|<stream_key>` 控制帧——后端随即拨通目标，流量从受害主机 IP 出去。一个未经认证的公开中继就此成立：扫描器扫到区间内的端口即可借受害主机访问其可达的内网服务，且出口 IP 归属受害者，是典型的"借刀杀人"与藏匿手法。

现有的 16 位转发 key 不能复用：它是**后端侧**凭据（后端连控制隧道与数据 WebSocket 时携带），master 从不下发、列表接口明确禁止回显、控制帧里明文传输。操作员根本拿不到它，也就无法交给外部客户端——而且它是 16 位（93 bit）凭据，一旦在链路上被嗅探即可接管隧道。

## What Changes

- **per-forward 客户端凭据**：proxy_worker 在创建转发时额外铸发一把**独立**的 `client_key`（32 位十六进制、128 位），与后端侧的 `access_key` 完全分离。`client_key` 落库加密（沿用节点本地 `keys.local_key`），但只在**创建响应与一次性展示接口**里回显给操作员，列表接口永不返回。
- **外部客户端预授权端点**：proxy_worker 在既有数据面监听器（`:27006`）上新增一条鉴权端点，客户端携 `client_key` 换一张**绑定源 IP** 的短期票据（默认 60 秒、单次使用）。源 IP 绑定让转发通道保持字节透明——浏览器、curl、ssh、mstsc 都能照常用，不需要在协议首行插入任何东西（首行插入会破坏 HTTP 与 SSH 这两类主流用法）。
- **转发接入门禁**：`handleExternal` 在登记 pending、**在向后端发 `open` 控制帧之前**先校验源 IP 是否持有有效票据；无票据即关闭连接。顺序是关键——否则未经认证的连接洪水会持续触发后端拨号，把后端与目标一起拖垮。
- **master 编排与前端**：创建转发的响应里一次性回显 `client_key` 与使用说明；另提供 `POST /api/v1/c2/proxy/clientkey` 一次性展示接口（要 `proxy:danger`）供存量转发取回密钥，参照 `deploy_record` 的 `key_shown` 一次性回显先例。
- **凭据脱敏**：`client_key` 进 `pkg/taskredact` 与执行日志的排除清单，绝不入日志。
- **不改**：0xB5 任务内容格式（`控制WS地址|16位转发key|目标地址|转发ID`）、后门侧四棵 Beacons 模板树、数据 WebSocket 的帧格式、`proxy/v1` 规范标识。**客户端鉴权完全在代理节点侧完成，后端无需感知。**

## Capabilities

### New Capabilities

- 无。客户端鉴权是端口转发能力自身的信任模型演进。

### Modified Capabilities

- `proxy-forward`: 「转发外部客户端的接入语义」相关要求新增「外部客户端 MUST 先取得绑定源 IP 的票据方能使用转发」；列表与日志的密钥不回显要求扩展到 `client_key`。

## Impact

- **进程**：proxy_worker（凭据铸造、票据表、鉴权端点、接入门禁）、master（RPC 调用方、创建响应与一次性展示接口、前端）。
- **协议面**：proxy 节点的数据面 HTTP 监听器新增一条鉴权路径（additive）；**转发端口的接入行为破坏性变更**——未经授权的客户端不再能使用转发。
- **后门模板与 Beacons 源码**：**不涉及**。0xB5 内容格式不变，四棵模板树与 C stager 源码不变——客户端凭据是操作员与外部客户端之间的事，后端不参与。
- **兼容性**：proxy 节点与 master 需同批升级。存量转发在升级后需先取 `client_key` 才能被外部客户端使用；`client_key` 缺失时该转发按"未授权"处理（fail-closed），不回落到无鉴权。
- **数据**：`proxy_forward` 表新增 `client_key_cipher` 列（加列，无既有数据变更）。
- **范围外**：控制隧道与数据 WebSocket 的传输加密（当前仍是明文 `ws://`）；转发 key 的传输位置调整；外部客户端凭据与具体客户端身份的绑定（票据只绑定源 IP）。
