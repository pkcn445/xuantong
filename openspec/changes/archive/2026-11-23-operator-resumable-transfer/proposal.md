# Proposal

## Why

操作员直传面（浏览器 ↔ 文件节点 `/api/v1/object`）号称支持断点续传，实际并不支持：

- **下载是整份重来**。`GET /api/v1/object` 只回 200 + 全量 body，不解析 `Range`、不回 206。链路一抖，几十 MB 的后门产物（`shellcode/windows` 载荷、stager）、插件包与存储文件就得从头再下一遍。`internal/fileworker/api/object.go` 的注释写着「凭据在 TTL 内可多次使用（下载工具断点续传/重试）」——但「多次使用」只是**重下**，不是**续传**；`openspec/specs/file-transfer` 的「下载方向在有效期内可重复使用以支持续传」同样是一句没有对应实现的承诺。
- **上传没有续传口径**。分片上传按 `index` 落偏移、按已写最大偏移收尾截断，但服务端从不知道、也不告诉客户端「已经收到多少字节」。客户端只知道自己发过哪些分片，连接中途断掉后只能凭自己的记忆猜着补发；分片序号与实际已落盘字节数之间没有可核对的真值。
- **上传允许空洞**。服务端不校验分片偏移与已落盘长度是否连续，客户端可以直接 POST `index=5` 在 5MB 处写出稀疏空洞，读回来是一段零字节——控制台看不出异常，直到投递到主机才暴露。
- **凭证窗口太短**。操作员直传凭据缺省 5 分钟（`transfer.GrantOperator`），大文件在慢链路上传/下载一次都未必跑完，续传更是无从谈起——即便实现了续传语义，凭证也会先过期。

不做的后果：文件管理页面对大文件的收发体验等同于「一次性成败」，操作员在弱网/高时延现场只能反复重试；产物类文件基本没法稳定取回。已有的 spec 承诺与实现之间的这道口子，会在下一次核查里再次被当成文档漂移提出来。

## What Changes

- **操作员面下载支持 HTTP Range 续传**：`GET /api/v1/object` 解析 `Range: bytes=…`，命中时回 **206 Partial Content** + `Content-Range`，并在对应响应上带 `Accept-Ranges: bytes` 与 `ETag`；范围不可满足回 **416** + `Content-Range: bytes */<size>`；`Range` 语法非法按 RFC 忽略该头、回 200 全量。`If-Range` 与当前 `ETag` 不一致时回 200 全量（对象已变，不得续旧偏移）。
- **操作员面上传支持按偏移续传**：`POST /api/v1/object` 除既有的 `index`（分片序号）外接受 `offset`（字节偏移）；响应回带服务端真值 `received`（已落盘的连续字节数）。**偏移越过已收长度（空洞）一律拒绝**，回 409 并给出期望偏移——避免续传把文件写成带零字节空洞的坏对象。
- **新增 `HEAD /api/v1/object`**：按凭据方向返回元信息——下载方向给 `Content-Length`/`ETag`/`Accept-Ranges`，上传方向给 `X-VB-Received`（已收字节数）。客户端据此在断线后与服务端对齐真值再续。
- **ETag 与对象指纹绑定**：由「分区 + 对象 key + 大小 + 修改时间」派生，覆盖写后指纹变化，续传据此判定「对象已变」。
- **操作员直传凭据有效期延长**：master 签发时显式约定 30 分钟（文件节点缺省仍为 5 分钟），让慢链路上的续传窗口覆盖一次完整的大文件收发。
- **CORS 放开续传所需的头与方法**：共享基座 `pkg/controlgin` 的 `Access-Control-Allow-Methods` 增加 `HEAD`，`Access-Control-Allow-Headers` 增加 `Range`/`If-Range`，并新增 `Access-Control-Expose-Headers` 暴露 `Content-Range`/`ETag`/`X-VB-Received`（跨源响应默认只暴露简单响应头，浏览器读不到 `Content-Range` 就无法续传）。
- **控制台前端落地续传**：`web-client/src/api/files.js` 的下载改为 fetch 流式读取 + 失败后按已收字节带 `Range` 重连；上传改为按服务端 `received` 对齐的字节级续传（不再依赖客户端记忆）。
- **不改**：被控端数据面（后门拉取/回传）、后门模板树、`sdk/proto`、路由下标布局、任务类型与任务内容格式、凭据握手与密文格式。

## Capabilities

### New Capabilities

- 无。

### Modified Capabilities

- `file-transfer`: 「操作员字节流直连文件节点且元数据走控制面」补上 Range/206/416/ETag/If-Range 与上传偏移续传、409 空洞拒绝、`HEAD` 查询的 HTTP 语义；「操作员直传凭证由 master 校验后签发」把「凭据在有效期内可重复使用以支持续传」从一句承诺落成可核对的语义（有效期由 master 显式约定，覆盖一次完整大文件收发）。既有 requirement 的场景标题全部保留。

## Impact

- **进程**：fileworker（操作员直传面全部收发路径）、master（操作员直传凭据有效期）、控制台前端（`web-client/src/api/files.js`）。
- **协议面**：操作员直传面的 HTTP 语义（新增 `Range`/`206`/`416`/`ETag`/`If-Range`/`HEAD`、上传 `offset` 与 `received`）。**被控端数据面与后门协议零改动**——不动 `sdk/proto`、不动后门模板树、不动路由下标与任务类型，因此**不需要重新编译任何载荷**。
- **共享基座**：`pkg/controlgin` 的 CORS 头（所有内置 worker 的控制面共用，只放宽跨源头与方法白名单，不新增路由、不放宽鉴权）。
- **兼容性**：浏览器直连下载的既有调用方不受影响——不带 `Range` 的 GET 仍是 200 全量；带 `index` 的旧式分片上传仍按原语义工作；MCP 侧的 `file.store.upload` 与 `file.object.grant` 走同一条链路，行为兼容。
- **文档**：`docs/rpc-spec.md` §5（操作员直传协议）、`CLAUDE.md`「文件直传」相关表述。
- **数据**：无数据库迁移，无 proto 变更。
