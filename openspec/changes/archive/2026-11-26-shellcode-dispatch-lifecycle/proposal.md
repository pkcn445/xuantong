# Proposal

## Why

进程注入（0xB4）与进程克隆（0xA3）需要监听器现场生成一份 windows 载荷，推到操作员选定的文件管理节点，再由被控端凭一次性凭据取回。这份**分发副本**当前落 fileworker 的 temp 分区、对象 key 形如 `vb-inject-<uuid>`（`internal/master/api/inject.go`），并同时写入 trojan 分区登记产物元数据——「像生成后门一样存放」已经是现行行为，但它的**生命周期没有任何规范**：

- **没有短 TTL**：分发物被取走后即删（`internal/fileworker/beaconapi/transfer.go` 的 `finishPull`），但若目标主机始终不来取件——心跳慢、主机掉线、编排后无人执行——对象只能等孤儿清扫兜底，保留期是 `temp_gc_seconds` 缺省 **7200 秒（2 小时）**。一份几十 MB 的载荷白占文件节点磁盘两小时。
- **没有容量上限**：temp 分区没有任何总量封顶，也没有 FIFO 淘汰。操作员连续编排注入/克隆，每次都在选定文件节点上留一份新分发物，这些对象在两小时内可以无界堆积；同一条链路编译一次要数分钟，攻击者只需反复触发编排即可把节点磁盘占满。
- **凭据与对象寿命不对齐**：master 铸发的注入 PULL 凭据 TTL 取 `credentialTTL(sleep)`，范围 900–3600 秒（`internal/master/api/dataplane.go`）。若给分发物设一个短于凭据的寿命，被控端会拿到仍然有效却已无载荷的凭据，只能收到一条含糊的取件失败。

不做的后果是双重的：文件节点磁盘被无主载荷长期占用且无上界；第三方实现文件节点时没有任何规范可依——`sdk/spec/rpc/fileworker.md` 的六桶表只写了 temp 桶「取走即删」，完全没提过期与容量，`sdk/spec/listener-builder.md` 还把常驻 key 说成「注入/克隆链路的取件地址」，与主仓 spec「注入 MUST NOT 取用常驻 key」直接冲突。

## What Changes

- **注入分发物的规范定义**：把「监听器生成 → 落到文件节点 temp 分区本次请求独立 key → 被控端凭 PULL 凭据取回」这条链路正式定义为**注入分发物**（dispatch artifact），规定它与后门产物一样存放在文件管理节点上（同一节点、同一数据面直传、字节流不经 master），并以对象 key 前缀 `vb-inject-` 作为识别依据（重启后仍可识别）。
- **文件节点侧 30 分钟自动失效**：temp 分区内的分发物自最后修改时间起满 **30 分钟**即自动失效并被清理（节点周期清扫，周期不超过 5 分钟一轮）。取走即删语义保留且优先。
- **文件节点侧 100 MiB 容量上限**：temp 分区内**分发物**合计上限 **100 MiB**；新分发物落地即核算，超限则按最后修改时间**从最老开始淘汰**，直至回到上限以内。单份分发物自身超过上限时照常落地并清空全部更老分发物，节点日志留痕。
- **master 侧凭据 TTL 钳制**：注入/克隆的 PULL 凭据 TTL MUST 不超过 1800 秒（取 `min(credentialTTL(sleep), 1800)`），保证「凭据不比分发物活得久」——凭据失效即意味着取件窗口关闭，不会出现「凭据还在、载荷已被清理」的错配。
- **过期/被淘汰后的取件必须明确报错**：被控端取件失败时 MUST 回报可读原因（分发物已失效或已被淘汰），MUST NOT 表现为永久 pending。
- **SDK 规范同步**：`sdk/spec/rpc/fileworker.md` 补 temp 分区分发物的识别、失效与容量淘汰语义；`sdk/spec/listener-builder.md` 补「`shellcode_credential` 绑定非常驻 key（注入/克隆流程）时产物 MUST 落绑定 key 且 `shellcode_object_key` 如实回填」，并改正「常驻 key 是注入/克隆取件地址」的错误表述；`sdk/CHANGELOG.md` 记录条目。
- **不改**：`sdk/proto/*.proto`（无消息/方法变化）、`sdk/spec/rpc-manifest.json`（方法集未变）、后门路由下标布局（`sdk/routes/layout.go`）、控制面 API[6] 与数据面 RAPI[7]、任务类型集合与 0xB4/0xA3 的五段内容格式、一次性凭据在任务内容中的位置、六桶清单与桶权限矩阵、Beacons 模板树（四棵 Go 树与 C stager）。

## Capabilities

### New Capabilities

- 无。本次不引入新的能力边界——分发物是既有注入/克隆链路在文件节点上的存放形态，其失效与容量规则归属既有的对象存储能力。

### Modified Capabilities

- `object-storage`: 新增「temp 分区注入分发物的自动失效与容量淘汰」要求——分发物的识别方式（`vb-inject-` 前缀）、30 分钟自动失效与周期清扫、100 MiB 合计上限与最老优先淘汰、单份超限的处置、日志留痕，以及分发物之外的 temp 对象（插件包等）仍按既有保留期。
- `process-injection`: 新增「注入分发物的存储与取件窗口」要求——分发物的存放口径（落文件节点 temp 分区独立 key、与后门产物同一存放链路）、PULL 凭据 TTL 钳制、过期或被淘汰后取件必须明确报错、编排失败仍显式清理。
- `worker-sdk`: 新增「SDK 规范同步注入分发物生命周期」要求——`sdk/spec/` 的桶语义与产物推送语义 MUST 载明上述生命周期规则并与主仓一致。

## Impact

- **进程**：fileworker（temp 分区清扫与容量核算、分发物识别、淘汰留痕）、master（注入/克隆的 PULL 凭据 TTL 钳制）。
- **文件**：新增 `internal/fileworker/tempgc` 的分发物清扫与容量核算（或等价新包）、`internal/fileworker/beaconapi` 推送收尾的容量核算挂点、`internal/fileworker/server.go` 的接线、`internal/master/api/inject.go` 的 TTL 钳制；对应单测在 `internal/fileworker/tempgc/tempgc_test.go` 与 `internal/master/api/inject_test.go`。
- **协议面**：仅涉及数据面内 temp 分区对象的生命周期语义与容量策略。**不涉及** proto 消息/方法、控制面与数据面路由下标、任务类型、令牌传输位置、桶权限矩阵——因此**无需同步 Beacons 模板树**（`internal/httpworker/builder/beacons/http/*/config/conf.go` 与四棵模板树均无改动），也无需重新生成 `sdk/spec/rpc-manifest.json`。
- **文档**：`docs/rpc-spec.md`（§5.2 桶表、§6.5 产物推送凭据章节）补生命周期与容量规则；`sdk/docs/rpc-spec.md` 作为分发副本同步；`sdk/spec/rpc/fileworker.md`、`sdk/spec/listener-builder.md`、`sdk/CHANGELOG.md` 同步；`CLAUDE.md` 的「文件存储」与「插件加载的执行期约束」相关段落按需校准描述。
- **兼容性**：失效与淘汰是新增的兜底行为，存量分发物（key 形如 `vb-inject-`）自动适用；存量文件节点不升级则继续按 2 小时保留期运行（master 侧 TTL 钳制会让凭据先于对象失效，行为仍是安全的）。
