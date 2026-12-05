# Proposal

## Why

文件节点与被控端之间的「文件收发」目前有两套并行实现：WebSocket 通道用帧结构 `FileSend`，HTTP 通道用 `FileInfo` + 伪装信封，握手也分 `wsCredHandshake` / `httpCredHandshake` 两份；被控端模板树里同样并存 WS 版与 HTTP 版两套收发代码，靠编译期常量 `config.HTTP` 二选一。分片大小口径散落在四个文件里（服务端 `ChunkSize`/`httpChunkSize` 与后端各自的 `1024*1024`/`1024*512`），WebSocket 推送侧服务端还按 `Index*ChunkSize` 定位写入——把「发送方分片必须恰好等于 1 MiB」变成了隐含契约。密文侧三档格式（v1 CBC / v2 随机 IV / v3 GCM）并存并带降级协商，握手应答只能用旧格式加密（因为 v3 的 AAD 要绑会话标识，而会话标识就在应答里）是一个明写的妥协。

结果是：同一次「投递文件到主机」在代码里有四条路径要同时维护，改一处协议要在四个文件里同步，任何一侧漏改都会表现为「文件通道整体失效且极难定位」；操作员也无法按部署场景选择传输（纯 HTTP 环境走 WebSocket 会留下明显的 Upgrade 特征，纯 WebSocket 环境走 HTTP 则每片一次往返），编译选项里那个名为「HTTP 上线」的复选项语义含混，实际控制的却是文件收发走哪种传输。

## What Changes

- **BREAKING** 文件面数据面改为**一套统一帧协议**（二进制包：帧头 JSON + AES-128-GCM 密文），HTTP 与 WebSocket 两种传输共用同一套帧编解码与同一套状态机词汇，取代现有的 `FileSend` / `FileInfo` 双份帧结构与双份握手实现。
- **BREAKING** 文件面线上包大小有明确上限：HTTP ≤ 512 KiB、WebSocket ≤ 1 MiB（超限服务端直接拒绝）；写入一律按帧内偏移定位，去掉「发送方分片必须等于固定块长」的隐含耦合。
- **BREAKING** 文件面密文只用认证加密格式（AES-128-GCM），握手帧同样用认证加密密封，删除文件面的 v1/v2 降级协商与「握手应答只能用旧格式」的妥协；AAD 改用独立命名空间，与既有数据面帧互不接受。
- **BREAKING** 传输方式在**编译期**由后门生成菜单选定：编译选项新增「文件传输」单选组（HTTP / WebSocket），后门配置写入 `FILE_TRANSPORT`；被控端只保留所选传输的一条文件收发路径，旧的 `config.HTTP` 分支与两套重复实现删除。
- 文件节点只认新协议：存量被控端与新文件节点之间不再互通，master 在编排文件类任务前按能力位 fail-closed 拦截并给出可读原因（被控端新增 `file_proto_v2` 能力标识，文件节点新增 `fs_proto_v2` 行为特征）。
- 监听器节点推送编译产物到文件节点的通道（走 HTTP 数据面）改用同一套新帧，产物推送与被控端回传保持同构。
- 生成参数菜单的编译选项支持**互斥单选组**（proto 新增 additive 字段 `exclusive_group`），控制台把该组渲染为单选而非复选；master 与监听器节点两侧都校验同组最多选一项。

## Capabilities

### New Capabilities

（无。本变更不引入新的能力边界，文件面协议的行为约束归入既有的 `file-transfer`。）

### Modified Capabilities

- `file-transfer`: 文件面协议由「WS 与 HTTP 两套帧结构并存」改为「一套统一帧协议 + 两种传输」；新增线上包大小上限、按帧内偏移写入、编译期传输选择、破坏性切换与能力位拦截的要求；被控端数据面字节流不经过 master、桶白名单、临时对象取完即删等既有要求保持不变。
- `data-plane-cipher`: 文件面 MUST 只使用认证加密格式，MUST NOT 再降级协商；新增文件面 AAD 命名空间与既有数据面帧隔离的要求；凭据即首帧密钥、握手签发一次性会话密钥、凭据握手帧以认证加密密封、声明后拒绝降级等既有要求保持不变。
- `builder-menu`: 编译选项新增互斥单选组语义（同组最多选一项，master 与节点双向校验）；菜单驱动生成的既有要求保持不变。

## Impact

- **协议面**：仅文件数据面（`docs/rpc-spec.md` §6.1 / §6.3 / §6.4）。控制面、RPC 面、操作员直传面（`/api/v1/object`）、stage 分段拉取（RAPI[5]）、终端面与代理面均不变。
- **后门模板（四棵树，必须同步）**：`internal/httpworker/builder/beacons/http/{Windows,Linux,ShellCode/Windows,ShellCode/Linux}/` 的 `core/fileopt.go`（0xA5 / 0xA6 / 0xA3 / 0xB4 的拉取路径）、`core/credhandshake.go`（握手合并为一份）、`core/plugin.go` 与 `core/plugin_bof.go`（插件拉取跟随统一帧，通道与路由不变）、`core/send.go`（按编译期传输分派）、`config/conf.go`（`FILE_TRANSPORT` 取代 `HTTP`）、`tools/`（新增帧协议副本与原始字节 GCM 助手）。四棵树之间以及与 `pkg/beacondp` 的逐字节一致性由 parity 测试守护。
- **文件节点**：`internal/fileworker/beaconapi/`（`http.go` / `pull.go` / `push.go` / `common.go` / `handshake.go` 全部改走新帧）、`pkg/beacondp/`（帧协议包与产物推送客户端）、`internal/fileworker/server.go`（`features` 增加 `fs_proto_v2`）。
- **监听器与编译**：`internal/httpworker/builder/builder.go`（`Options` 与生成配置）、`internal/httpworker/rpcserver/menu.go`（编译选项单选组）、`internal/httpworker/rpcserver/payload.go`（选项映射与互斥校验）。
- **master**：`internal/master/api/dataplane.go`（能力位 fail-closed 校验）、`internal/master/api/builder.go`（同组互斥校验）。
- **SDK**：`sdk/proto/listenerworker.proto`（`BuilderOption` 新增 `exclusive_group`，additive）→ 重新生成 `sdk/proto/listenerworker.pb.go`、`sdk/spec/rpc-manifest.json`（`cd sdk && make spec`）与 `sdk/CHANGELOG.md`；`sdk/workersdk/builder_menu.go`（菜单校验与互斥组 helper）、`sdk/workersdk/meta.go`（`fs_proto_v2` 特征常量）。
- **前端**：`web-client/src/components/BuilderMenuForm.vue`（单选组渲染）、`web-client/src/utils/builderMenu.js`（选项归一化与刷新后保留语义）。
- **文档与规范**：`docs/rpc-spec.md` §6.1/§6.3/§6.4 重写、`sdk/docs/rpc-spec.md` 同步副本、`CLAUDE.md`（数据面协议段与编译选项说明）、`openspec/specs/{file-transfer,data-plane-cipher,builder-menu}/spec.md` 的 delta 随归档合并。
- **升级顺序**：先升文件节点，再重新编译并部署全部被控端；被控端与文件节点 MUST 同批升级（协议为破坏性切换，不保留双栈）。
