# Proposal

## Why

控制台的「回传文件」列表点下载必然失败，这条链路自直传协议改成「元数据走控制面、字节流走数据面」之后就一直是断的。

根因是同一条回传记录上存在两个互不相同的标识：文件节点写入 `file_sync` 时，`Id` 字段是另起的一个 UUID（记录主键，用于删除时定位记录），而对象 key 存在 `Path` 字段里。列举接口 `ListSyncFiles` 的查询列只有 `id`、`filename`、`size`、`sync_file_time`，**没有 `path` 这一列**，于是回传到控制台的 `path` 字段恒为空串；而控制台列表里的下载按钮传的是 `scope.row.id`（记录主键），master 的 `FileGrant` 又把 `id` 原样当作对象 key 下发给文件节点签发下载凭证——文件节点按一个不存在的 key 去查对象，凭证签发直接被拒，用户只会看到「文件不存在或已删除」。

对照后门产物（trojan）那一类可以看出为什么这个缺陷一直没被发现：trojan 记录的主键本身就是对象 key，列举时 worker 直接以 `Key: it.Id` 回填，所以同一条下载链路在 trojan 上是通的，只有 sync 这一类因为多了两个标识而错位。

之所以一直没被当成缺陷，是因为现有文档里既没有写清「记录主键与对象 key 是两个东西」，也没有一条契约规定列举结果必须携带对象 key，拿到这份 spec 之后按契约逐条比对才暴露出来。本次变更先把契约补进 spec，再把链路修通。

## What Changes

- 文件节点列举回传文件元数据时，必须把该记录的对象 key 一并返回，使控制台能区分「记录主键」与「对象 key」两个标识。
- 控制台申请回传文件下载凭证时，必须以对象 key 为目标，不得用元数据记录主键代替。
- 前端回传文件列表的下载动作改用对象 key，不再传记录主键。
- 在 spec 中明确：记录主键只用于删除与定位元数据记录，对象 key 用于存储寻址与下载凭证绑定，两者在回传文件这一类上不相等。

## Capabilities

### New Capabilities

（无，本次是缺陷修复，不引入新能力。）

### Modified Capabilities

- `object-storage`: 元数据列举必须返回对象 key，使存储寻址标识对控制台可见，删除寻址与下载寻址分离。
- `file-transfer`: 操作员下载凭证必须绑定对象 key，控制台不得以元数据记录主键充当凭证目标对象。

## Impact

- `internal/fileworker/meta/meta.go`：`ListSyncFiles` 的查询列补上 `path`，否则 `Path` 恒空。
- `internal/fileworker/rpcserver/server.go`：`ListFileMeta` 对 sync 类型的 `Key: it.Path` 回填随之生效，无需改逻辑；顺带核对 trojan 类型的 `Key: it.Id` 语义差异不要被一并改掉。
- `internal/master/api/filemgr.go`：`FileGrant` 的 `id` 入参语义本来就是「对象 key（列表项的 id/key）」，本次不改接口，但要在注释里点明 sync 与 trojan 两类取值来源不同。
- `web-client/src/views/C2/FileSync.vue`：下载按钮改传 `scope.row.path`。
- `web-client/src/utils/resource.js`：`downloadFile` 的入参命名从 `id` 调整为对象 key 语义（形参改名，不改行为）。
- proto 无字段变更，Beacons 后门模板不涉及，`docs/rpc-spec.md` 的协议描述不受影响。
- 回归重点：删除回传文件的既有逻辑走 `GetSyncFile`（不带列裁剪）取 `Path` 删对象，不依赖列举结果，本次修列举不影响删除；修完后删除仍须正常。
