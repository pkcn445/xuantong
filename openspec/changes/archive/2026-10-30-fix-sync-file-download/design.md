# Design

## Context

回传文件在存储层只有两个标识：对象 key（`file_sync.path`，对象在 `data/sync/` 下的落盘名）与记录主键（`file_sync.id`，元数据行的主键）。写库时两者由两次独立的 UUID 生成，于是天然不相等。

读取链路有两处踩空：

1. 文件节点列举元数据时用 `Select("id","filename","size","sync_file_time")` 裁剪了查询列，`path` 根本没被查出来，`Path` 字段恒空；
2. 文件节点把 `Path` 回填给 master 的 `Key` 字段，master 的 `SyncList` 再把它作为 `path` 下发给控制台——于是控制台拿到的 `path` 是空串；
3. 控制台下载按钮传 `scope.row.id`（记录主键），master 的 `FileGrant` 把 `id` 原样当作 `ObjectKey` 下发给文件节点签发凭证，文件节点按该 key 查不到对象，凭证签发被拒。

同一套下载代码在 trojan 类上是通的，因为 trojan 记录的主键就是对象 key，列举时 worker 直接 `Key: it.Id`。所以这是一处「两类资源标识语义不同、但前端与后端都按同一种假设写」的错位。

## Goals / Non-Goals

**Goals:**

- 让控制台在列举结果中拿到回传文件的对象 key，与记录主键区分开。
- 修通回传文件的下载链路：控制台申请凭证 → 文件节点按对象 key 定位 → 浏览器直连取回。
- 把「记录主键用于定位元数据记录、对象 key 用于存储寻址与凭证绑定」这条区分写进 spec，避免同类资源再错位。

**Non-Goals:**

- 不改动直传协议本身（0xA6 任务格式、数据面帧格式、token 传递位置一律不动）。
- 不改动 proto，不新增字段：`FileMetaMsg` 已有 `Id` 与 `Key` 两个字段，语义本就分开，只是 sync 类型没把真实对象 key 填进 `Key`。
- 不改动 trojan / plugin / temp 三类资源的列举与下载行为，尤其不动 trojan 的 `Key: it.Id`。
- 不改动删除链路：删除走 `GetSyncFile`（不做列裁剪）取 `Path` 删对象，本来就是对的。
- 不做数据迁移：既有 `file_sync` 记录的 `path` 列本来就有值，缺的只是查询列，无需回填。

## Decisions

**决定一：修列举的查询列，而不是改列举接口的返回结构。**

`FileMetaMsg` 已经有 `Id` 与 `Key` 两个字段，master 的 `SyncList` 也已经把 `Key` 映射成 `path` 下发。链路缺的就是 `ListSyncFiles` 少查了 `path` 一列。补上这一列即可让整条链路自洽，无需动 proto、无需动 master、无需动 worker 的列举逻辑。

**决定二：前端下载改用 `scope.row.path`，master 的 `FileGrant` 接口不动。**

master 的 `FileGrant` 入参 `id` 的注释本就写着「对象 key（列表项的 id/key）」——即约定前端传的应该是对象 key，trojan 类恰好可以用 `id` 顶替，sync 类必须用 `path`。前端按资源类型选字段即可，不必给 master 加参数。

**决定三：删除行为的正确性作为回归项验证，不作为改动项。**

删除走 `GetSyncFile` 全字段查询取 `Path`，与列举无关。本次只改列举的列裁剪，删除不受影响；但列裁剪是同类代码，需在验证时确认删除仍能删掉对象。

**决定四：不引入统一的「资源标识」抽象。**

sync 与 trojan 的主键语义差异是既成事实，抽一层抽象会牵动 trojan/plugin 的列举与删除，超出本次缺陷修复的范围。若后续要收敛，另开变更。

## Risks / Trade-offs

- **风险：同步修改前后端，若只改一端会静默失效。** 修完列举但前端仍传 `id` 时，凭证签发仍会失败，且失败信息是「文件不存在」，容易被误判为对象真被删了。任务清单里把前后端改动绑在同一组，并在验证步骤里明确覆盖下载成功路径。
- **风险：列裁剪变更影响其它调用方。** `ListSyncFiles` 目前只有列举元数据一处使用，改列裁剪不会波及其它路径；但 `file_sync` 的 `path` 列参与 `ListFileMeta` 的 `Key` 回填，需要确认没有别处依赖「`Path` 为空」这个副作用。
- **权衡：不改 proto 意味着前端要按资源类型区分字段。** 换来的是零协议变更、零兼容性问题；代价是前端新增一处分支，属于可接受的局部复杂度。
