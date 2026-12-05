# Proposal

## Why

红队行动中经常落到「只有 curl」的目标环境：没有后门、没有文件通道、连交互式会话都开不出来，
但往往需要把主机上的某个文件（配置、凭据、日志）取回管控端做进一步分析。

当前平台的所有文件回传路径都要求后门参与：

- `0xA6` 回传任务需要后门在线并主动向文件节点推送，后门不在就完全不可用；
- 操作员直传（`/api/v1/object`）需要浏览器持有短期 token 并实现分片上传协议，
  是给「浏览器 → 文件节点」设计的，不是给「目标机上的 shell → 文件节点」设计的；
- nc 反弹 shell 只提供交互式终端，文件仍然只能靠人工在目标机上敲命令回显。

不做的后果是：在最常见的一类「无后门」场景里，平台对文件回传完全无能为力，
操作员只能退回到「在目标机上 base64 编码后逐段粘贴到聊天窗口」这种既慢又留痕的做法；
而一旦要绕过限制临时开一个上传通道，通常意味着在目标网段临时暴露一个无管控的 HTTP 服务。

已有的「操作员直传凭证」也不可复用：它绑定桶与对象 key，由 master 铸发、发给浏览器，
目标机既拿不到浏览器的 token，也无法理解分片协议。

## What Changes

- **fileworker 新增第三类直传凭证「临时上传凭证」**：文件节点用密码学随机源铸发 16 位 key，
  由操作员（或 AI）转交目标机，目标机用 `curl` 把文件直接推到文件节点的数据面；
  凭证一次上传后即失效，文件落 **回传文件（sync）分区** 并自动登记元数据，
  与被控端回传的文件在控制台「回传文件」列表里完全同构，可照常下载、删除、投递到其它主机。
- **凭证数量上限 50**：文件节点内存中的临时上传凭证数量有上限，超限时自动淘汰**最早创建**的那一把，
  保证节点不会因为操作员反复申请而无限积累可用凭证。
- **新增 FileWorkerService 三条 RPC（纯增量）**：`GrantCurlUpload`（铸发）、`ListCurlUploads`（列举元数据）、
  `RevokeCurlUpload`（按 id 撤销）。新方法对旧 worker 返回 UNIMPLEMENTED，master 侧优雅降级。
- **新增数据面上传端点**：挂在文件节点**数据面**（后门回连用的那个地址，目标网段可达），
  路径为独立配置项 `curl_route`（16 位随机）派生的 `/api/v1/curl/<curl_route>`；
  同时接受裸 body（`curl --data-binary @f`）与 `multipart/form-data`（`curl -F file=@f`）。
- **master 控制台新增三条路由**：`/c2/curlkey/create`（`file:op`）、`/c2/curlkey/list`（`file:view`）、
  `/c2/curlkey/revoke`（`file:op`）；文件管理页新增「curl 上传凭证」面板，
  创建成功后**一次性**回显 key 与可直接粘贴的 curl 命令。
- **MCP 暴露**：新增 `file.curlkey.create`（normal）、`file.curlkey.list`（safe）、`file.curlkey.revoke`（normal）
  三个工具，AI 可自行申请凭证、把 curl 命令交给目标机执行、再从 `file.sync.list` 取回文件。
- **file 规范标识由 `file/v1` 提升为 `file/v2`**：新增内置操作依赖新的 worker RPC 时，
  必须提升该类型的规范标识，否则旧节点会被能力清单并集规则误判为已支持该操作
  （见 `mcp-service` 的工具目录 requirement 与 `internal/master/registry/registry.go` 的同款注释）。

**破坏性说明**：新增三条 RPC 与一个数据面 HTTP 端点；file 规范标识由 `file/v1` 提升为 `file/v2`
（旧节点因此按自身自述清单判定，新工具对旧节点不出现）。**控制面 API[6]、数据面 RAPI[7]、
路由下标、任务类型、token 在帧内的传输位置、后门侧桶白名单与 Beacons 模板树均不变**。

## Capabilities

### New Capabilities

- `curl-upload`: 临时上传凭证的铸造与生命周期（一次性消费、TTL、数量上限与 FIFO 淘汰、按 id 撤销）、
  数据面上传端点的请求契约与错误语义、固定落回传分区、字节流不经 master、
  文件节点侧权限复核、控制台与 MCP 双入口的凭证保密要求。

### Modified Capabilities

- `file-transfer`: 「两类直传凭证共用同一内存授权表」改为三类共用同一张表、同一把锁、同一个回收器，
  并追加第三类凭证的规则；「操作员直传权限矩阵双端复核」补充临时上传凭证的双端复核要求。
- `object-storage`: 「sync 分区只接受被控端推送」改为 sync 分区接受被控端推送与经临时上传凭证的
  curl 直传，两者同分区同元数据；「操作员直传按分区与方向执行权限矩阵」补充临时上传凭证固定只写 sync。
- `worker-registry`: file 节点自述规范标识由 `file/v1` 更新为 `file/v2`。
- `rpc-contract`: 规范标识集合与服务选择规则更新为 `file/v2`；FileWorkerService 新增三条 RPC 与 curl 上传端点契约。
- `console-webui`: 文件管理页新增 curl 上传凭证面板；节点类别按规范标识区分的展示口径更新为 `file/v2`。
- `mcp-service`: 工具目录新增三个 `file.curlkey.*` 工具，工具总数与节点能力依赖同步更新。

## Impact

- **fileworker**：`internal/fileworker/transfer/transfer.go`（第三类凭证与 FIFO 淘汰）、
  `internal/fileworker/curlapi/`（新，上传 handler）、`internal/fileworker/rpcserver/server.go`（三条 RPC + 权限复核）、
  `internal/fileworker/localcfg/localcfg.go`（`curl_route` 等配置项）、`internal/fileworker/server.go`（数据面挂载 + 规范标识）。
- **master**：`internal/master/api/curlkey.go`（新）、`internal/master/console.go`（三条路由）、
  `internal/master/api/audit.go`（执行日志规则）、`internal/master/api/mcp_tools_file.go`（三个 MCP 工具）、
  `pkg/model/audit.go`（两个审计动作）。
- **协议面（三处同步）**：`pkg/proto/fileworker.proto`（纯增量追加三条 RPC 与消息，
  `pkg/proto/protogen.sh` 重新生成）+ `docs/rpc-spec.md`（§3.1 规范标识、§3.3 方法表、新增 curl 上传端点一节）
  + **Beacons 后门模板：无同步改动**——本变更不触碰后门契约：路由下标不变（`routes[]` 仍 7 条，
  `curl_route` 是独立配置项且不进入 `routes[]`）、任务类型不变、token 在帧内的传输位置不变、
  后门侧桶白名单不变；curl 上传走独立 HTTP 通道，不经后门帧。
- **共享层**：`pkg/workersdk/capability.go`（file 内置能力清单新增三个操作 + 规范标识改为 `file/v2`）。
- **前端**：`web-client/src/views/file/index.vue`（curl 上传凭证面板 + 一次性回显弹窗）、
  `web-client/src/api/files.js`（三个接口封装）。
- **数据库**：无新表。`file_sync` 沿用既有表；master 台账无新列（`spec` 与 `capability_json` 由探活刷新）。
- **配置**：`fileworker.json` 新增 `curl_route` / `curl_key_limit` / `curl_key_ttl_seconds` / `curl_max_bytes`，
  缺省值自动补齐并落盘，既有部署零改动启动。
- **文档**：`docs/rpc-spec.md`、`docs/mcp-tools.md`、`CLAUDE.md`。
- **风险边界**：上传端点位于数据面且对任何来源可达，安全性完全依赖 16 位 key 的不可猜测性与一次性语义；
  key 明文只在创建响应里出现一次，但会经操作员或 AI 手工转交到目标机；
  数据面默认明文 HTTP，文件内容在传输途中不加密（与既有数据面行为一致）。
