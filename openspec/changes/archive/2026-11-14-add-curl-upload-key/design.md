# Design

## 取舍

### 1. 凭证存放在哪：扩展 transfer.Manager，而不是另起一张表

`internal/fileworker/transfer.Manager` 已经是文件节点的**唯一**内存授权表：
一把 `sync.Mutex`、一个按分钟跑的 janitor、一套 TTL 计算、`Peek`（不消费）与
`Consume`（一次性消费）语义。临时上传凭证需要的语义与它**完全同构**，只是多三个属性：

| 需求 | transfer.Manager 是否已有 |
|---|---|
| 一次性消费（并发只有一个赢家） | 有：`Consume` 在锁内完成「校验 + 摘除」 |
| TTL 过期回收 | 有：janitor 按 `Grant.ExpiresAt` 清理 |
| 凭证本体是 16 位随机值 | 有：`util.RandomKey(16)` |

另起一张表要重写一遍并发原语、TTL 与 janitor，并让 `file-transfer` 的
「两类直传凭证共用同一内存授权表」变成「三类里只有两类共用」——把一条既有 requirement 的
**语义**动摇了，而不只是措辞。扩展则只需把该 requirement 的「两类」改成「三类」。

因此 `Grant` 纯增量加四个字段（`ID`/`Class`/`CreatedAt`/`Seq`），`Manager` 加四个方法
（`GrantCurl`/`ConsumeCurl`/`ListCurl`/`RevokeCurl`）与一个 curl 类的数量上限。
既有 `Grant`/`GrantOperator`/`Peek`/`Consume` 的行为**不变**（新增字段对它们无意义）。

`Class` 用来区分三类凭证；`ID` 是非秘密的凭证标识（撤销与审计用，与 `key` 明文分离）；
`Seq` 是单调递增序号，用于 FIFO 淘汰时定位「最早创建」的那一把。

### 2. 端点挂在哪个面、什么路径

- **面**：数据面（`listen_beacon`，后门回连用的地址）。上传者是目标机，只有数据面地址是
  已知可从目标网段直达的；操作员面 `public_addr_api` 在跨网段部署里通常不可达。
- **路径**：`POST /api/v1/curl/<curl_route>`，`curl_route` 是**独立配置项**（16 位随机）。
  两个看似省事的做法都不可取：
  - 复用 `cfg.Route`——那是 7 条 RAPI 路由的公共前缀，会被写进每一个编译出的后门二进制；
    把它交给 curl 主机等于把后门命名空间一起交出去。
  - 新增第 8 条 `routes[]`——`localcfg.applyDefaults` 的 `len(Routes) != routes.DataCount`
    会让 fileworker **拒绝启动**，且 `routes[]` 是与后门的硬契约，不能动。
- 独立配置项由 `applyDefaults` 补齐；`workersdk.LoadConfig` 末尾必定 `SaveConfig`，
  所以生成后立刻落盘，重启不变（否则已发出去的 curl 地址会在重启后失效）。

### 3. 消费时机：先廉价校验，后原子消费

如果「进 handler 立即消费」，那么体积超限、文件名非法、方法不支持这些**根本没上传**的请求
也会白白烧掉一把凭证。因此顺序固定为：

```
① 路由/方法命中
② 取 key（query ?key= 或 header X-VB-Curl-Key）
③ 廉价 HTTP 校验：Content-Type 合法？Content-Length ≤ 上限？文件名合法？
   —— 失败直接 400/413/405，凭证未消费
④ ConsumeCurl：同一把锁内完成「存在？未过期？未用过？→ 摘除」
   —— 失败 401，凭证未消费
⑤ 读 body → 落盘 → Truncate
⑥ 登记 file_sync 元数据
⑦ 回 JSON
```

必须用**单次** `ConsumeCurl` 完成「校验 + 摘除」。先 `Peek` 再 `Consume` 会在两次调用之间
留下 TOCTOU 窗口，两个并发请求可能同时通过校验。

**⑤ 之后失败（磁盘满、连接中断）不恢复凭证**：恢复会让一把泄露的 key 可以被无限重试，
也让「重传」语义复杂化。失败时操作员重新申请一把即可，成本极低。

### 4. 权限档与护栏

档位用 `file:op`（用户已确认）：该档既有含义就是「文件收发与直传凭证」，
持有者本来就能往文件分区写文件，不构成提权。`file:danger` 在本项目是 admin 独占档，
锁到 admin 会让这个以「红队操作员」为目标的特性基本不可用。

护栏比档位更重要，且全部落在**文件节点侧**（master 被攻破也绕不过）：

- 有效期钳制在 60–3600 秒（缺省 600）；
- 单次体积上限（缺省 64 MiB，可配）；
- 同时存活的凭证数上限 50，超限淘汰最早创建的那把；
- 一次性消费；
- **目标分区固定为 sync，签发方不可指定**（不可选桶 = 不可写 file/plugin/trojan/shellcode）。

文件节点侧的复核沿用既有的 `capabilities`/`use_capabilities` 机制，但**单独一条策略**：
既有的 `operatorPolicy` 明确禁止对 sync 桶 PUSH（那是操作员直传的矩阵），不能复用。

### 5. 凭证保密：两条审计路径，只脱敏不省略

- **控制台路径**：走 `auditRules` 表驱动（项目主流写法）。`AuditMiddleware` 会把响应 `data`
  反序列化成 `rspData` 交给 `Describe`，并把顶层 `message` 原样写进 `user_opt_log.message`。
  因此 `Describe` **只读** `data.key_id`/`data.file_node`/`data.expires`，
  顶层 `message` **绝不带 key**。
- **MCP 路径**：`callInternal` 直接调 handler，不过审计中间件；由 MCP 服务自己写
  `mcp_tool_call` 行（`internal/master/mcp/server.go:296`），内容是**脱敏后的入参摘要**，
  结果不落库。所以 MCP 侧天然拿不到 key。
- 因此**不叠加显式 `h.audit`**——同一路由两条日志是噪声，不是更强的留痕。

MCP 工具的参数**不能叫 `key`**：`isCredentialParam` 的遮蔽名单里没有裸 `key`，
一旦参数叫 `key`，明文就会进 `sanitizeArgs` 摘要 → `user_opt_log`。
参数一律叫 `key_id`（非秘密，允许进日志便于追溯），并顺手把 `curl_key` 补进遮蔽名单。

### 6. 规范标识提升：file/v1 → file/v2

`internal/master/registry/registry.go` 的 `EffectiveCapability` 规则是：
**节点自述的 spec 与内置缺省一致时取并集**，不同则以自述为准。
仓库在同处留了注释：

> 新增内置操作若依赖新的 worker RPC，必须同时提升该类型的 spec 标识，
> 否则旧节点会被并集规则视为已支持该操作。

`mcp-service` 的「工具目录由 master 注册表与节点能力清单共同组装」也写了同样的 MUST。

不提升的后果是具体的：老 fileworker 自述 `file/v1`，master 内置也是 `file/v1`，
并集后老节点被判定为「支持 `file.curlkey.create`」→ 工具出现在 `tools/list` →
AI 调用 → gRPC `UNIMPLEMENTED` → AI 收到天书。提升到 `file/v2` 后，老节点自述与内置不一致，
按自述清单判定，新工具对老节点**不出现**（fail-closed）。

提升的连带影响：台账里的 `spec` 与 `capability_json` 只在**探活/添加节点**时刷新
（`registry.go:353 applyStatus`），所以文件节点升级后必须在「节点管理」点一次「探活」，
新工具才会出现。这条要写进发布说明与控制台提示。

`routes[]` 仍为 7 条、后门契约完全不变，因此这是**非破坏性**的标识提升：
master 仍按 `kind` 选择 `FileWorkerService` 拨号，规范标识不同不影响已添加节点的可调用性。

### 7. 元数据登记必须自己调

`beacon.Uploaded` 回调（`internal/fileworker/server.go`）只服务**后门推送帧**。
curl 上传走的是数据面 HTTP，不是 beacon 帧——如果只写盘不登记，
文件会躺在磁盘上但控制台「回传文件」列表里看不见（典型的「文件在但看不见」故障）。
所以 curl handler 必须自己调 `meta.AddSyncFile(filename, key, sizeText)`。

`file_sync` 的记录主键（`Id`）与对象 key（`Path`）本来就是两个独立标识：
`AddSyncFile` 用 `util.CreateUUID()` 生成 `Id`，把对象 key 放进 `Path`。
前端 `syncView` 已把下载目标映射到 `item.path || item.id`，删除走 `item.id`，
所以 curl 上传的文件在前端**不需要任何特殊处理**。

`RegisterFileMeta` 不支持 `FILE_META_SYNC`（明确拒绝），curl 路径不经过它，也不需要改。

### 8. 落盘细节

- 对象 key 一律由服务端 `util.CreateUUID()` 生成：`storage.ValidKey` 的白名单是
  `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`，用户文件名（中文、斜杠、超长）不合规。
  用户提供的文件名只作**展示名**：`filepath.Base` + 去控制字符 + 截断 64 字节。
- 本地驱动的 `NewWriter` 是 `O_WRONLY|O_CREATE`，**没有 O_TRUNC** → 写完必须 `Truncate(size)`，
  否则同一对象 key 上会残留上一次的字节。
- multipart 走 `c.MultipartReader()` **流式**落盘并计数，不用 `c.FormFile`
  （后者会把整个文件落到 /tmp 临时文件再二次拷贝）。
- `httplimit.MaxBytes(c, limit)` 在读 body 前设上限；`Content-Length` 超限要在**消费凭证之前**
  返回 413。

### 9. 错误语义

上传端点的错误一律**由 handler 自己回 JSON**（401/400/413/405），
**不得落到 `ControlGin()` 的 `NoRoute` 伪装页**——否则目标机分不清「路径错了」还是「key 错了」。

反过来，**路径写错时返回伪装页是正确的**：数据面上未匹配的路由应当表现得像一个普通页面，
不能因为多了一个上传端点就把路由空间暴露出去。

## Non-Goals

- **不持久化凭证**：不落盘、不进数据库、不做 master 侧影子表。凭证的事实来源在文件节点内存，
  节点重启后列表为空即为正确（那些 key 真的死了）。master 的列表每次实时向节点问。
- **不做下载方向**：curl 只用于「把文件送出来」，不提供「从节点拉文件到目标机」的能力。
- **不改后门协议**：不动控制面 API[6]、数据面 RAPI[7]、路由下标、任务类型、
  token 在帧内的传输位置、后门侧桶白名单；四棵 Beacons 模板树一行不改。
- **不新增分区**：curl 上传固定落 sync，不引入第七个逻辑分区，不新建桶。
- **不给 `file_sync` 加「来源」列**：curl 上传与后门回传在控制台里完全同构，
  操作员不需要区分两者。
- **不做 key 的分享/多人复用**：一把 key 绑一个申请人，一次上传即焚。
- **不引入新的权限点**：复用既有的 `file:view` / `file:op`。
- **不实现断点续传**：失败重铸一把 key 重传即可。
- **不做审计内容的「来源标记」**：`user_opt_log` 只记 key 的 id、节点名与有效期。
