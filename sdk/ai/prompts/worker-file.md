---
id: worker-file
type: project
title: 文件管理节点
---

# 项目提示词：文件管理节点（`kind=file`，`spec=file/v1`）

## 0. 使用方式（AI 必读）

- 开工前先读根目录 [`AGENTS.md`](../../AGENTS.md)，确认开发者已选定本项目与功能包。
- 本文件只覆盖项目骨架与必需方法；**数据面**（文件字节流）由功能包 `file-data-plane` 覆盖，它是文件节点「真正可用」的必备部分，不是可选装饰。
- 字段/错误语义以 [`spec/rpc/fileworker.md`](../../spec/rpc/fileworker.md)、[`spec/rpc-contract.md`](../../spec/rpc-contract.md)、[`proto/fileworker.proto`](../../proto/fileworker.proto) 为准。
- 动手前向开发者复述：要实现 13 个必需 RPC（含两个流式）+ 七桶对象存储 + 数据面；确认后开始。

## 1. 目标与交付物

实现一个 **文件管理节点**：提供七桶对象存储、元数据、三类直传授权与插件包加工；文件字节流由目标端**直连**本节点数据面，不经过 master。

交付物：

1. 节点二进制（`RunCLI` 入口）；
2. 数据面 HTTP/WebSocket 服务（与 RPC 服务同进程或独立端口，按你的实现）；
3. 配置与 `--init` 说明；
4. README/交付说明（数据面地址、路由、桶、已实现能力、已知限制、验证记录）；
5. 可选：`xt-package/1` 安装包。

最低合规 L2；暴露 curl/凭据本等可选方法要 L3；交付安装包要 L4。

## 2. 开工前必读

1. [`ai/master-contract.md`](../master-contract.md) —— master 如何调用/降级/门控。
2. [`spec/rpc-contract.md`](../../spec/rpc-contract.md) —— 通用规则、错误语义、流式例外。
3. [`spec/rpc/fileworker.md`](../../spec/rpc/fileworker.md) —— 20 个方法（必需 13 + 可选 7）、七桶、直传授权、插件加工。
4. [`docs/rpc-spec.md`](../../docs/rpc-spec.md) §6 —— 文件数据面（凭据握手、统一帧、HTTP/WS 传输、临时上传、操作员直传）。
5. [`spec/data-plane-cipher.md`](../../spec/data-plane-cipher.md) —— v3 密文与能力声明。
6. 功能包：`file-data-plane`（必做）、`curl-upload`、`credential-store`、`capability-manifest`。
7. 对照 [`beaconsdk/fsclient.go`](../../beaconsdk/fsclient.go) 与 [`beaconsdk/fsproto.go`](../../beaconsdk/fsproto.go) —— 文件面帧协议的逐字节参考实现（beacon 侧客户端；节点侧按同一帧规范实现）。

## 3. 必须实现的 RPC（`fileworker.Service`，13 个必需方法）

| 方法 | 要点 |
|---|---|
| `PutObject`（客户端流） | 按 `offset` 写入（支持乱序），`last=true` 时按实际长度截断收尾；分片建议 ≤512 KiB |
| `GetObject`（服务端流） | 对象不存在用 `codes.NotFound`；空对象也要发一个 `last=true` 终止分片 |
| `StatObject` | 返回存在性与大小；不存在 `ok=false` |
| `DeleteObject` | 不存在可幂等 `ok=true` |
| `ListObjects` | 按 bucket + 可选 prefix；结果不含内容；未知桶用 `codes.InvalidArgument`（应答无 `ok` 字段，不能 `Internal`），不隐式创建 |
| `GetPluginMeta` | 按插件名取 `{filename,filetype,executor,object_key}`；不存在 `ok=false` |
| `ListFileMeta` | 按 `FileMetaKind` 列举；`extra` 分段规则见规范 §5；BOF/PE 插件带 `manifest` |
| `DeleteFileMeta` | 不存在可幂等 |
| `RegisterFileMeta` | 登记产物/回传文件元数据；`id` 通常为对象 key |
| `GrantTransfer` | 为后门/监听器铸发 32 位十六进制一次性凭据，绑定方向+桶+对象 key；只存内存、握手即消费 |
| `GrantOperatorAccess` | 为浏览器铸发短 TTL 凭据；`capabilities`/`use_capabilities` 权限复核规则必须实现（fail-closed） |
| `ProcessPlugin` | 解包 temp 桶插件 zip、校验（BOF/PE/ELF 文件头 + `config.json`，建议直接用 `pluginsdk.ValidatePayload`）、二进制入 plugin 桶、写插件元数据（BOF/PE 还要落 `config.json.args` 派生的 manifest）；失败不删原包 |
| `GetStatus` | 由 SDK 组装；`meta_json` 必须含 `api_addr`/`public_addr_api`/`public_addr_beacon`/`routes`（7 条），`features` 必须同时含 `cred_handshake_v1` 与 `fs_proto_v2` |

错误语义：

- 一元方法业务失败 → `ok=false` + `message`；**流式方法**用 gRPC 状态（`NotFound`/`InvalidArgument`/`Internal`）。
- **应答没有 `ok` 字段的一元方法**（如 `ListObjects`）用 `codes.InvalidArgument`/`codes.NotFound` 表达业务失败，不能用 `Internal`。
- 可选方法未实现 → `codes.Unimplemented`。
- **禁止**用 `Unavailable`/`Internal`/`Unknown` 表达业务失败。

## 4. 七桶与数据面（完整功能的必备部分）

### 4.1 七桶

| 桶 | 用途 |
|---|---|
| `temp` | 操作员上传给后门的中转文件、注入分发物（取走即删；`vb-inject-` 分发物有 30 分钟/100 MiB 生命周期规则） |
| `sync` | 后门回传、curl 临时上传 |
| `plugin` | 插件包与插件二进制 |
| `trojan` | 后门产物 |
| `shellcode` | shellcode/stager 常驻载荷（`windows`/`stager` 固定 key） |
| `file` | 操作员上传的任意文件（投递取件库） |
| `cred` | 凭据本密文对象（只允许控制面凭据方法读写；**任何数据面凭据都必须拒绝 cred 桶**） |

### 4.2 数据面（读 `ai/packs/file-data-plane.md` 实现）

- **凭据握手**：一次性凭据（32 位 hex）加密 hello → 节点回 helloack（会话标识 + 一次性会话密钥 + 对象总长）；之后所有帧用会话密钥加密。
- **统一帧**：`AES-128-GCM(nonce12 ‖ enc(明文) ‖ tag16)`，明文 = `[4B 帧头长][帧头 JSON][数据]`；AAD = `vb2fs|req|rsp|<会话标识>`；帧头整体加密。
- **路由**：`routes[]` 固定 7 条，由 SDK 生成并在重启后复用；索引是硬契约（`RAPI[0]` WS 拉、`[1]` 插件拉、`[2]` WS 推、`[3]` HTTP 拉、`[4]` HTTP 推、`[5]` stage、`[6]` 保留）。不要重排或改语义。
- **操作员直传**：浏览器直连 `public_addr_api` 的 `/api/v1/object`（断点续传、HEAD、Range 等按 `docs/rpc-spec.md` §6.6）；该面不在 SDK RPC 内，需要你实现。
- **临时上传**（若选 `curl-upload`）：独立随机 `curl_route` 端点，**不占用** `routes[]` 下标、不出现在后门二进制里。
- **v3 能力**：节点与对端都声明 v3 才用 v3；声明后必须拒绝弱格式（fail-closed）。

## 5. 实施步骤（逐步验收）

1. **骨架**：Go 模块 + `replace xuantong/sdk`；实现 `fileworker.Service` 空实现；`fileworker.RunCLI` 启动，终端打印接入密钥。
   - 验收：`go vet ./...` 通过；`workercheck -kind file` 退出 0（形状级）。
2. **存储与元数据**：落盘存储 + 桶/元数据表；实现对象读写、Stat/Delete/List、元数据 CRUD。
   - 验收：单测覆盖乱序分片、短内容覆盖、空对象、未知桶拒绝；workercheck 必需方法 PASS。
3. **直传授权**：`GrantTransfer` / `GrantOperatorAccess` 凭据铸发与消费；权限复核 fail-closed。
   - 验收：凭据 32 位 hex、单次使用、列表/日志不出现；空 capabilities + `use_capabilities=true` 必须拒绝。
4. **插件加工**：`ProcessPlugin` 解包与校验（BOF/ELF/PE 文件头、config.json、单顶层目录、无路径穿越/链接）；失败保留 temp 包。
   - 验收：合法包加工成功、非法包拒绝且不删原包。
5. **数据面**：读 `ai/packs/file-data-plane.md`，实现凭据握手 + 统一帧 + 7 路由 + 操作员直传 + v3。
   - 验收：用 `beaconsdk.FSClient` 或真实后门跑一次 PULL 与 PUSH；抓包确认无明文文件名/偏移；v3 声明后弱格式被拒。
6. **联调 master**：添加节点、探活；上传文件到 file 桶并投递到在线主机；从主机回传文件。
   - 验收：控制台文件页/主机任务日志两端数据一致；`fs_proto_v2`/`cred_handshake_v1` 在台账正确。
7. **收尾**：`go test ./...`、`workercheck`、交付说明；需要安装包转 `ai/prompts/package.md`。

## 6. 验收清单

- [ ] `go build ./...` / `go vet ./...` / `go test ./...` 通过；
- [ ] `workercheck -kind file` 退出码 0（目标等级）；
- [ ] 13 个必需方法可调用；两个流式方法能建立流并正确结束；
- [ ] `features` 同时含 `cred_handshake_v1` 与 `fs_proto_v2`；实现凭据本时含 `cred_store_v1`；
- [ ] `meta_json` 四字段 + 7 条路由正确；
- [ ] 凭据只存内存/单次使用/不落日志；`cred` 桶拒绝一切数据面凭据；
- [ ] 数据面 PULL/PUSH 实机通过；v3 协商与 fail-closed 生效；
- [ ] 未实现 curl/凭据本时不声明 `file.curlkey.*` / `file.cred.*`；
- [ ] master 控制台完成一次上传→投递→回传闭环。

## 7. 常见错误

- 流式方法用 `ok=false` 表达对象不存在（应 `codes.NotFound`），或 `GetObject` 对空对象不发终止分片。
- 上传允许调用方指定任意路径/key，覆盖他人对象。
- `ListCurlUploads` 回显 `credential`/`upload_url`；`GrantOperatorAccess` 在空 capabilities 时放行。
- 把凭据写进节点数据库/日志；把 `access_key` 放 `meta_json`。
- 重排 `routes[]` 或改变索引语义（破坏性变更，后门会失联）。
- 只实现 RPC 控制面、不实现数据面，导致 master 能编排但后门始终拉不到文件（本项目最常见的「看起来完成」陷阱）。
