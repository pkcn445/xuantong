# Tasks

## 1. master：明文回显接口

- [x] 1.1 `pkg/model/audit.go` 增加审计动作 `cred_get`（只记 id/用户名/节点名/操作人）——验证：`go build ./...` 通过
- [x] 1.2 `internal/master/api/cred.go` 增加 `CredGet`：校验节点能力（`cred_store_v1`）、按需调 `GetCredential`、只回一条明文、写审计——验证：`go test ./internal/master/api/ -run TestCredGet`
- [x] 1.3 `internal/master/console.go` 注册 `POST /api/v1/c2/cred/get`（权限点 `host:danger`）——验证：master 启动期 `AuditPermRoutes` 自检通过（`go test ./internal/master/`）
- [x] 1.4 新增 `internal/master/api/cred_test.go`：回显成功且审计不含明文 / 缺危险档被拒且不触达节点 / 缺参数被拒 / 旧节点 fail-closed 四组用例——验证：`go test ./internal/master/api/ -run TestCredGet -v`

## 2. 控制台前端

- [x] 2.1 `web-client/src/api/files.js` 增加 `getCredentialSecret(fileworker, id)`——验证：`npm run lint`
- [x] 2.2 `web-client/src/views/file/index.vue`：凭据本分区去掉「文件名」列，新增「凭据材料」列与「明文」按钮（可复制、可再次隐藏）——验证：`npm run test`（FileManage.spec.js 断言表头不含「文件名」、含「凭据材料」）
- [x] 2.3 明文按需取回、重新拉列表即清空（`credSecrets` 只在页面内存）——验证：FileManage.spec.js「重新加载列表即清空已取回的明文」用例
- [x] 2.4 更新凭据本相关文案（侧栏提示、录入弹窗提示与占位符）——验证：`npm run lint && npm run test`

## 3. 文档与规范

- [x] 3.1 `docs/rpc-spec.md` 更新 `GetCredential` 语义行——验证：与 `sdk/proto/fileworker.proto` 的方法注释一致
- [x] 3.2 `sdk/spec/rpc/fileworker.md` 与 `sdk/CHANGELOG.md` 同步——验证：`cd sdk && make check`
- [x] 3.3 `CLAUDE.md` 更新凭据本分区描述、路由清单与审计动作——验证：与实现一致
- [x] 3.4 delta 合法——验证：`openspec validate --all`
