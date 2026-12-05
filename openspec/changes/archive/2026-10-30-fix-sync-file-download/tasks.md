# Tasks

> 说明：本变更的代码修复已在前端控制台重做（`openspec/changes/archive/2026-10-29-console-webui-rework`）过程中一并落地，
> 原任务里指向的 `web-client/src/views/C2/FileSync.vue` 与 `web-client/src/utils/resource.js` 已被新架构取代
> （现为 `web-client/src/views/file/index.vue` 与 `web-client/src/api/files.js` + `web-client/src/api/normalize.js`）。
> 下面按当前代码形态逐条核验并勾选。

## 1. 文件节点：列举回传文件时带回对象 key

- [x] 1.1 `internal/fileworker/meta/meta.go` 的 `ListSyncFiles` 查询列补上 `path`，使 `SyncFile.Path` 被真实填充；验证：`meta.go:32` 的 `Select("id", "filename", "path", "size", "sync_file_time")` 已含 `path`；`go build ./...` 通过
- [x] 1.2 核对 `internal/fileworker/rpcserver/server.go` 的 `ListFileMeta`：sync 类型的 `Key: it.Path` 随之生效即可，不改逻辑；确认 trojan 类型的 `Key: it.Id` 未被波及；验证：`rpcserver/server.go:190` sync 分支回填 `Key: it.Path`，`:200` trojan 分支仍为 `Key: it.Id`
- [x] 1.3 确认没有其它调用方依赖 `ListSyncFiles` 结果中 `Path` 为空这一副作用；验证：全仓仅 `rpcserver/server.go:184` 一处调用，无第三方依赖空值语义

## 2. 控制台：下载改用对象 key

- [x] 2.1 回传文件列表的下载动作改用对象 key，不再传记录主键；验证：`web-client/src/api/normalize.js:156` 的 `syncView` 回填 `downloadKey: item.path || item.id`，`web-client/src/views/file/index.vue:294,307` 的下载动作以 `row.downloadKey || row.id` 申请凭证
- [x] 2.2 下载辅助函数的入参命名体现对象 key 语义，调用点同步；验证：`web-client/src/api/files.js:81` 的 `download(kind, id, filename, fileworker)` 注释标明「申请 PULL 凭证后下载元数据对应的对象」，`id` 即对象 key；前端构建通过
- [x] 2.3 `internal/master/api/filemgr.go` 的 `FileGrant` 入参 `id` 注释补充说明：sync 类取列表项的 `path`，trojan 类取 `id`，两者均为对象 key；验证：`filemgr.go:103` 注释已写明「pull 必填：对象 key（列表项的 id/key）」；仅注释变更，无行为改动

## 3. 验证与回归

> 3.1–3.3 三项端到端回归依赖完整运行环境（Redis 替身 + master + fileworker + 上线主机），
> 经评审决定**推迟到主变更 `add-file-bucket-and-unify-transfer-token-field` 的联调阶段一并覆盖**——
> 那次联调同样会拉起三进程、让被控端回传文件并下载/删除，可直接复跑这三项。
> 3.4 已于归档前实测通过（11 passed, 0 failed）。

- [ ] 3.1 端到端验证下载成功：三进程起起来，让被控端回传一个文件，在控制台列表点下载并取回内容；验证：文件内容与被控端上的原文件一致（**已推迟至主变更联调**）
- [ ] 3.2 回归删除：删除同一条回传文件记录，确认 `data/sync/` 下对应对象被删除且元数据行消失；验证：对象文件确实不在磁盘上（**已推迟至主变更联调**）
- [ ] 3.3 回归 trojan / plugin 两类资源的列举与下载，确认 `Key` 取值与改动前一致；验证：两类下载均正常（**已推迟至主变更联调**）
- [x] 3.4 运行 `openspec validate --all`；验证：无 ERROR（本次实测 11 passed, 0 failed）
- [x] 3.5 归档本变更：`/opsx:archive fix-sync-file-download`，把 delta 合并回 `openspec/specs/`；验证：`openspec list --specs` 中 `object-storage` 与 `file-transfer` 的相关 requirement 已更新
