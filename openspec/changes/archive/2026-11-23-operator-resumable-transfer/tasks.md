# Tasks

## 1. 文件节点：授权表支持按类别查凭据

- [x] 1.1 `internal/fileworker/transfer/transfer.go` 增加 `PeekOperatorAny`：只接受**操作员类**凭据且未过期，不区分方向（HEAD 查询要按方向分流，但方向本身由授权记录给出）。
  - 验证：`go test ./internal/fileworker/transfer/...` 通过；curl 凭据与产物推送凭据查不到。

## 2. 文件节点：下载支持 Range 续传

- [x] 2.1 `internal/fileworker/api/handler.go` 增加 Range 解析（`bytes=start-end` / `bytes=start-` / `bytes=-suffix`）、对象指纹（ETag）派生与 `Content-Range` 组装；非法 Range 忽略、范围越界回 416。
  - 验证：`go test ./internal/fileworker/api/...` 新增用例覆盖 206/416/非法 Range 三条。
- [x] 2.2 `internal/fileworker/api/object.go` 的 `ObjectGet` 改为走带 Range 的分发：无 `Range` 回 200 全量，命中回 206，`If-Range` 与当前 ETag 不一致回 200 全量；全量与 206 响应都带 `Accept-Ranges` 与 `ETag`。
  - 验证：单测断言 206 的 `Content-Range`、`Content-Length` 与响应体切片逐字节等于原对象的对应区间。

## 3. 文件节点：上传支持按偏移续传

- [x] 3.1 `internal/fileworker/api/object.go` 的 `ObjectPost` 接受 `offset`（字节偏移）与既有 `index`（分片序号），两者语义等价；写入位置越过对象当前长度时回 409 并给出期望偏移。
  - 验证：单测断言顺序写入成功、越界写入回 409 且对象内容无空洞。
- [x] 3.2 成功写入后按对象实际长度回带 `received`；收尾截断语义改为「截断到本次写入的结束偏移」（空洞检查已保证写入位置不超过已收长度，两者只在同一把凭据先传长内容再传短内容时有别）。
  - 验证：既有 `TestObjectPostTruncatesOverwrittenObject` 仍通过；新增用例断言 `received` 与对象长度一致。

## 4. 文件节点：新增只读查询

- [x] 4.1 `internal/fileworker/api/object.go` 增加 `HEAD` 处理器：按凭据方向分流——下载方向回 `Content-Length`/`ETag`/`Accept-Ranges`/`Content-Disposition`，上传方向回 `X-VB-Received`；不修改目标对象。
  - 验证：单测断言上传方向 HEAD 返回的 `X-VB-Received` 等于已收字节数，且对象长度不变。
- [x] 4.2 `internal/fileworker/server.go` 抽出 `newOperatorRouter` 并注册 `HEAD /api/v1/object` 路由。
  - 验证：`go build ./...` 通过；`internal/fileworker/server_test.go` 的 `TestOperatorPlaneResumeOverRealRoutes` 走真实路由断言 HEAD 可用。

## 5. 共享基座：CORS 放行续传所需的头与方法

- [x] 5.1 `pkg/controlgin` 的 CORS 增加 `HEAD`（`Access-Control-Allow-Methods`）、`Range`/`If-Range`（`Access-Control-Allow-Headers`）、`Content-Range`/`ETag`/`X-VB-Received`（`Access-Control-Expose-Headers`）。
  - 验证：`go test ./pkg/controlgin/...` 断言预检放行 HEAD 与 Range，且响应暴露 `Content-Range`。

## 6. master：操作员直传凭据有效期

- [x] 6.1 `internal/master/api/filemgr.go` 的 `FileGrant` 显式向文件节点约定操作员直传凭据有效期 30 分钟（文件节点缺省仍为 5 分钟；MCP 的 `file.object.grant` 复用同一入口，MCP 的小文件上传 `storeFileObject` 另行补上同一约定）。
  - 验证：`go test ./internal/master/api/...` 通过；单测断言发往文件节点的 `GrantOperatorAccessReq.TtlSeconds` 为 1800。

## 7. 控制台前端：下载断点续传

- [x] 7.1 `web-client/src/api/files.js` 的 `downloadGrant` 改为 fetch + `ReadableStream` 逐块累积，记录已收字节；连接中断时带 `Range: bytes=<已收>-` 重连（有限次重试），服务端不支持 Range 时（回 200 全量）自动回落为整份下载。
  - 验证：`npm run lint && npm run test` 通过；单测覆盖「首次 206」「断流后带 Range 重连」「服务端忽略 Range 回 200」三条。

## 8. 控制台前端：上传断点续传

- [x] 8.1 `web-client/src/api/files.js` 的 `uploadToBucket` 改为字节级续传：以服务端回带的 `received`（必要时用 `HEAD` 查询）为下一次写入位置，失败后重新对齐真值再续；不再按客户端记忆推算起点。
  - 验证：`npm run lint && npm run test` 通过；单测覆盖「按 received 续写」「409 后重新对齐」两条。

## 9. 文档同步

- [x] 9.1 `docs/rpc-spec.md` §5 补齐操作员直传面的续传语义（Range/206/416/ETag/If-Range、HEAD、上传 `offset`/`received`/409、凭据有效期 30 分钟、CORS 头清单），并新增 §5.3「操作员面断点续传」小节；`sdk/docs/rpc-spec.md` 同步同一内容（分发副本）。
  - 验证：文档描述与实现逐条对得上（响应码、头名、字段名）。
- [x] 9.2 `CLAUDE.md` 中「文件直传」相关表述与 `internal/fileworker/api/object.go` 里「凭据可重复使用以支持断点续传」的注释改成实现后的真实口径（此前是「重下」被写成「续传」）。
  - 验证：grep 全文再无「可重复使用＝续传」这类无实现支撑的表述。
- [x] 9.3 `sdk/CHANGELOG.md` 记一条：操作员直传面的续传语义（该端点按 `sdk/fileworker/sdk.go` 的约定不在 SDK 范围内，不改 proto 与 `spec/rpc-manifest.json`）。
  - 验证：`cd sdk && make check` 通过。

## 10. 收尾校验

- [x] 10.1 `go build ./... && go test ./...` 全绿。
  - 验证：命令输出无 FAIL。
- [x] 10.2 `cd web-client && npm run lint && npm run test` 全绿。
  - 验证：命令输出无 error。
- [x] 10.3 `openspec validate --all` 通过（本项目 strict 模式存在既有基线失败项，只需确认本次 delta 不新增失败）。
  - 验证：对比改动前的 `openspec validate --all` 输出，新增失败数为 0。
- [x] 10.4 `cd sdk && make check` 通过。
  - 验证：gofmt / vet / 单测 / 契约漂移全过。
