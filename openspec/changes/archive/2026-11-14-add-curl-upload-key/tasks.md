# Tasks

## 1. 协议（纯增量）

- [x] 1.1 `pkg/proto/fileworker.proto` 追加 `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload` 三个方法与配套消息（`GrantCurlUploadReq{username,ttl_seconds,capabilities,use_capabilities}`、`GrantCurlUploadRsp{ok,message,key,key_id,upload_url,expires,evicted}`、`ListCurlUploadsReq{}`、`ListCurlUploadsRsp{items,limit}`、`CurlUploadMsg{id,username,created_at,expires,state}`、`RevokeCurlUploadReq{id}`），MUST NOT 改动任何既有字段号与方法签名；验证：`git diff --stat pkg/proto` 只显示新增行，无删除/修改。
- [x] 1.2 运行 `sh pkg/proto/protogen.sh` 重新生成 Go 代码；验证：`go build ./pkg/proto/` 通过，生成物只含新增类型。
- [x] 1.3 `pkg/proto/common.proto` 复用既有 `Ack` 与 `Empty`，MUST NOT 新增重复消息；验证：撤销方法返回 `Ack`。

## 2. 文件节点：第三类直传凭证

- [x] 2.1 `internal/fileworker/transfer/transfer.go`：`Grant` 追加 `ID`/`Class`/`CreatedAt`/`Seq` 字段（纯增量，既有 `Grant`/`GrantOperator`/`Peek`/`Consume` 行为不变）；`Manager` 追加 curl 类的数量上限与单调序号；验证：`go test ./internal/fileworker/transfer/` 通过。
- [x] 2.2 同文件新增 `GrantCurl`（16 位 `util.RandomKey(16)`、TTL 独立于 Manager 缺省 TTL、超上限按 `Seq` 淘汰最早创建者）、`ConsumeCurl`（同一把锁内完成「存在？未过期？未用过？→ 摘除」）、`ListCurl`（MUST NOT 返回 token）、`RevokeCurl(id)`；验证：新增单测覆盖「恰好 16 位」「第 51 个淘汰最早者」「消费一次后失效」「过期失效」「列表无 token」「撤销生效」「curl 类 TTL 不被缺省 TTL 截断」。
- [x] 2.3 `internal/fileworker/localcfg/localcfg.go`：新增配置项 `curl_route`（16 位随机，`applyDefaults` 补齐且落盘）、`curl_key_limit`（缺省 50）、`curl_key_ttl_seconds`（缺省 600）、`curl_max_bytes`（缺省 64 MiB）；`routes[]` 仍为 7 条不变；验证：首次启动生成的配置含上述字段且 `len(routes)==routes.DataCount`，重启后 `curl_route` 不变。

## 3. 文件节点：数据面上传端点

- [x] 3.1 新建 `internal/fileworker/curlapi/handler.go`：路由 `/api/v1/curl/<curl_route>`，接受 `POST`/`PUT`；MUST 先做廉价校验（方法、`Content-Type`、`Content-Length` ≤ 上限、展示文件名合法）再原子消费凭证；失败一律由 handler 自回结构化 JSON，MUST NOT 落到 `ControlGin()` 的 `NoRoute` 伪装页；验证：`internal/fileworker/curlapi/handler_test.go` 覆盖「好 key 成功」「裸 body 成功」「multipart（`-F file=@f`）成功」「超限 413 且凭证未被消费」「坏 key 401 且凭证未被消费」「用过的 key 再传 401」「错误响应是 JSON 不是伪装页」。
- [x] 3.2 同文件：对象 key 一律由服务端 `util.CreateUUID()` 生成，客户端文件名只作展示名（`filepath.Base` + 去控制字符 + 截断 64 字节）；裸 body 用 `httplimit.MaxBytes` 限流后 `io.Copy` 落盘，multipart 用 `c.MultipartReader()` 流式落盘（MUST NOT 用 `c.FormFile`）；写完 MUST `Truncate(size)`（本地驱动 `NewWriter` 无 `O_TRUNC`）；验证：落盘文件字节与源文件逐字节一致。
- [x] 3.3 同文件：接收完整后调用 `meta.AddSyncFile(filename, key, sizeText)` 登记 `file_sync`；验证：`file_sync` 新增一条记录，其记录主键与对象 key 为两个不同标识，路径字段为对象 key。
- [x] 3.4 文件节点日志纪律：只允许出现凭证**标识**、桶、对象 key、大小与用户名；MUST NOT 出现凭证本体或带 `?key=` 的完整上传地址；验证：`grep` 文件节点 `system_log` 表与 stdout 日志，凭证明文零命中。

## 4. 文件节点：gRPC 与装配

- [x] 4.1 `internal/fileworker/rpcserver/server.go` 实现三个新 RPC；`GrantCurlUpload` 按 `capabilities`/`use_capabilities` **独立复核**（须持文件管理操作权限点，照 `operatorPolicy`/`capabilityPolicy` 的写法单列一条 `curlUploadPolicy`——`operatorPolicy` 明确禁止对 sync 桶 PUSH，MUST NOT 复用）；签发参数 MUST NOT 包含桶、对象 key 或方向字段；验证：能力清单缺该权限点时被拒绝并返回可读原因。
- [x] 4.2 同文件：`upload_url` 由数据面公开地址与 `curl_route` 拼出（`public_addr_beacon` 为空时返回「本节点未配置数据面地址」失败语义）；`ListCurlUploads` 只回元数据；`RevokeCurlUpload` 按标识撤销；`Server` 结构体加 `CurlRoute` 字段；验证：单测断言 `upload_url` 前缀为数据面地址、路径含 `curl_route`。
- [x] 4.3 `internal/fileworker/server.go`：数据面注册 `POST /api/v1/curl/<curl_route>`（与 `PUT` 同 handler）；`const Spec` 由 `file/v1` 改为 `file/v2`；把 transfer.Manager 与 `CurlRoute` 挂进 rpcserver 与 curlapi；验证：`go build ./internal/fileworker/` 通过，`GetStatus` 自述 `file/v2`。
- [x] 4.4 `internal/fileworker/rpcserver/server_test.go` 与 `pkg/workersdk/capability_test.go` 的规范标识 fixture 同步到 `file/v2`；验证：`go test ./internal/fileworker/... ./pkg/workersdk/` 通过。

## 5. master 控制台

- [x] 5.1 新建 `internal/master/api/curlkey.go`：`CurlKeyCreate`（调 `GrantCurlUpload`，回 `{key,key_id,upload_url,expires}`）、`CurlKeyList`（只回元数据）、`CurlKeyRevoke`（按标识撤销）；验证：`go build ./internal/master/` 通过。
- [x] 5.2 同文件：执行期节点能力复核——目标 file 节点的有效能力清单不含该操作时，返回可读提示「该文件节点未升级到支持临时上传凭证的版本（规范标识 file/v1），请升级后点『探活』刷新，或改用其他文件节点」；`fileworker` 参数为空时优先选有效能力含该操作的节点；gRPC `codes.Unimplemented` 转中文「文件节点版本过低，不支持临时上传凭证」；验证：单测用内嵌 `pb.UnimplementedFileWorkerServiceServer` 的假节点断言返回中文提示而非原始 gRPC 错误。
- [x] 5.3 `internal/master/console.go` 用 `permPost` 注册 `/api/v1/c2/curlkey/create`（`PermFileOp`）、`/api/v1/c2/curlkey/list`（`PermFileView`）、`/api/v1/c2/curlkey/revoke`（`PermFileOp`）；MUST NOT 新造权限点；验证：master 启动日志出现三条路由且「路由权限声明自检通过」。
- [x] 5.4 `internal/master/api/audit.go` 的 `auditRules` 追加 create/revoke 两条：`Describe` 只读 `data.key_id`/`data.file_node`/`data.expires`，顶层 `message` MUST NOT 带 key；list 为只读路由，MUST NOT 写执行日志；MUST NOT 叠加显式 `h.audit`（MCP 路径已有 `mcp_tool_call` 留痕，叠加会双写）；验证：创建后 `user_opt_log` 中只出现凭证标识、节点名与有效期。
- [x] 5.5 `pkg/model/audit.go` 新增 `AuditActionCurlKeyCreate = "curl_key_create"`、`AuditActionCurlKeyRevoke = "curl_key_revoke"` 并加入 `AuditActions` 有序切片（前端筛选下拉依赖它）；验证：`go build ./pkg/model/` 通过。
- [x] 5.6 新增 `internal/master/api/curlkey_test.go`：老节点返回中文「版本过低」；新节点正常签发；`user_opt_log` 中 key 明文零命中；list 响应不含 key；revoke 后再上传被拒；无 `file:op` → 403；验证：`go test ./internal/master/api/` 通过。

## 6. MCP 暴露（4 处注册，漏一处不生效）

- [x] 6.1 `internal/master/api/mcp_tools_file.go` 的 `fileMcpTools()` 新增 `file.curlkey.create`（normal/`file:op`）、`file.curlkey.list`（safe/`file:view`）、`file.curlkey.revoke`（normal/`file:op`），均依赖 `registry.KindFile`；executor 走 `h.callInternal(...)`；验证：`go test ./internal/master/api/` 通过。
- [x] 6.2 `pkg/workersdk/capability.go` 的 `builtinFileCapability()`：补上**同名**的三个 `capabilityOp`（否则 `tools/list` 永不出现），并把 `emptyCapability(CapKindFile, "file/v1")` 改为 `"file/v2"`（否则旧节点被并集规则误判为已支持）；验证：`pkg/workersdk/capability_test.go` 通过。
- [x] 6.3 `internal/master/api/mcp_tools_snapshot_test.go` 与 `testdata/mcp_tools_list.snapshot.json`：为 `groups["file"]` 补三个 id；`UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot` 重生成；验证：快照测试通过。
- [x] 6.4 `internal/master/live/mcp_e2e_test.go`：期望出现列表与无节点时隐藏列表各补三个 id；`internal/master/api/mcp_exec_test.go` 的「同 spec 取并集」fixture 改为 `file/v2`、「不同 spec 以自述为准」fixture 改为 `file/v9`；验证：`go test ./internal/master/...` 通过。
- [x] 6.5 `internal/master/mcp/server.go` 的 `isCredentialParam` 遮蔽名单追加 `curl_key`；MCP 工具参数 MUST NOT 命名为裸 `key`（该名不在遮蔽名单内，会明文进 `sanitizeArgs` 摘要 → `user_opt_log`），一律用非秘密的 `key_id`；验证：创建后 `user_opt_log` 与 `mcp_call_stat` 中 key 明文零命中。
- [x] 6.6 断言三个工具**不产生任何 `mcp_approval` 行**（create/revoke 为 normal 档直接执行）；验证：单测或端到端检查审批表行数不变。

## 7. 前端

- [x] 7.1 `web-client/src/api/files.js` 新增 `createCurlKey`、`listCurlKeys`、`revokeCurlKey` 三个封装；验证：`npm run build` 通过。
- [x] 7.2 `web-client/src/views/file/index.vue` 右侧新增「curl 上传凭证」面板：文件节点选择、「申请上传 key」按钮（需 `file:op`）、可选 TTL 与默认文件名；验证：DOM 断言按钮在有/无 `file:op` 时的可见性符合权限。
- [x] 7.3 同文件：创建成功弹窗**一次性**回显 key + 完整 curl 命令 + 复制按钮（照搬 `#/mcp` 页的 `warn-box`/`key-show`/`copyText` 模式）；关闭后 MUST NOT 能从列表再次读到 key；验证：DOM 断言弹窗内容与列表不含 key 字段。
- [x] 7.4 同文件：凭证列表展示标识、申请人、创建时间、剩余有效期、状态与「撤销」按钮；节点版本过低时展示可读提示；验证：DOM 断言列表列头与提示文案。
- [x] 7.5 「回传文件」Tab MUST NOT 因来源不同而区分展示（curl 上传产出的是标准 `file_sync` 行，`syncView` 已把下载目标映射到 `item.path || item.id`）；验证：端到端上传后该文件出现在回传文件列表并可下载。

## 8. 文档

- [x] 8.1 `docs/rpc-spec.md`：§3.1 规范标识改 `file/v2`、§3.3 补三条 RPC、新增「curl 上传凭证协议」一节（路径、鉴权取 key 的两种位置、体积上限、TTL、错误语义、固定落 sync）；验证：文中路径与代码一致。
- [x] 8.2 `docs/mcp-tools.md`：补三条路由 → 工具映射，计数由 87 条 `permPost` 路由 / 83 个工具更新为 90 / 86；验证：文末计数与 `internal/master/console.go` 的路由数、`mcp_tools_*.go` 的工具数一致。
- [x] 8.3 `CLAUDE.md`：文件管理菜单行补三个接口与权限点；fileworker 职责补「临时上传凭证」；MCP 工具数 83 → 86；file 规范标识 `file/v1` → `file/v2`；sync 桶语义补 curl 直传；补**发布说明**——文件节点升级后需在「节点管理」点一次「探活」才会刷新台账里的 `spec` 与 `capability_json`。
- [x] 8.4 `openspec validate --all` 通过；验证：`openspec validate add-curl-upload-key --strict` 输出合法。

## 9. 端到端验证

- [x] 9.1 重建本机六节点环境 `/tmp/xt-run`（六份独立配置目录 + `start-all.sh`）；验证：六个进程起来并输出 16 位接入密钥。
- [x] 9.2 控制台建 key → 取 curl 命令 → 本机 `curl --data-binary @文件` 打过去；断言：文件出现在「回传文件」Tab、可下载、字节一致。
- [x] 9.3 断言：**同一 key 第二次上传被拒**（401）；断言：连铸 51 把 key，第 51 把使第 1 把失效。
- [x] 9.4 密钥零命中：`grep` master 执行日志 / 系统日志 / MCP 调用统计 / 审批记录 / **fileworker 自己的 `system_log` 表与 stdout 日志**，凭证明文零命中。
- [x] 9.5 MCP：`file.curlkey.create` / `list` / `revoke` 跑通；`tools/list` 可见；`mcp_call_stat` 计数正确；三个工具不产生任何 `mcp_approval` 行。
- [x] 9.6 `go build ./...`、`go test ./...`、`go vet ./...` 通过；`cd web-client && npm run build` 通过。
