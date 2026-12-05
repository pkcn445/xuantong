# Tasks

## 1. MCP 工具

- [x] 1.1 `internal/master/api/mcp_tools_file.go` 注册 `file.cred.get`（参数 `file_node` + `id`，风险档 normal，权限点 `host:danger`，执行器复用 `h.CredGet`）——验证：`go test ./internal/master/api/ -run TestMcpCredGet`
- [x] 1.2 `file.cred.put` 的描述与 `secret` 参数说明改为「可用 file.cred.get 按需取回」——验证：工具目录快照 diff 只含预期描述变更
- [x] 1.3 更新 `internal/master/api/testdata/mcp_tools_list.snapshot.json`——验证：`UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot` 后快照无差异

## 2. 能力清单（SDK）

- [x] 2.1 `sdk/workersdk/capability.go` 文件节点内置清单新增 `file.cred.get`——验证：`cd sdk && go test ./workersdk/...`
- [x] 2.2 `sdk/fileworker/run.go` 的 `CredentialStore` 能力门纳入 `file.cred.get`（未实现凭据本的节点 MUST NOT 声明）——验证：`cd sdk && go test ./fileworker/...`
- [x] 2.3 主仓 vendor 同步（`go mod vendor -o` 预检后落盘 `vendor/xuantong/sdk/workersdk/capability.go`）——验证：`diff -rq /tmp/vendor-check vendor` 无差异、`go build ./...` 通过
- [x] 2.4 `sdk/CHANGELOG.md` 记录能力清单新增项与升级门槛——验证：`cd sdk && make check` 通过

## 3. 测试

- [x] 3.1 新增 `internal/master/api/mcp_tools_cred_test.go`：工具出现在目录里且能取回明文；明文不进审计与审批记录；无文件节点时工具隐藏；观察员绑定 key 被拒且不触达节点；缺 id 时拒绝——验证：`go test ./internal/master/api/ -run TestMcpCredGet -v`

## 4. 文档与规范

- [x] 4.1 `docs/mcp-tools.md` 更新工具总数（112）、受保护路由数（113）、`/c2/cred/get` 映射行与凭据本分组说明——验证：与注册表实际数量一致
- [x] 4.2 `CLAUDE.md` 更新 MCP 工具面与凭据本段落——验证：与实现一致
- [x] 4.3 delta 合法——验证：`openspec validate --all`
