# Tasks

## 1. RPC 契约与机读清单

- [x] 1.1 在 `sdk/proto/listenerworker.proto` 追加可选方法 `ConsoleExec` 与 `ConsoleExecReq`/`ConsoleExecRsp` message（业务失败用 `ok=false + message`，不动既有字段编号）。验证：`cd sdk/proto && ./protogen.sh` 生成成功，`go build ./...` 通过。
- [x] 1.2 在 `sdk/conformance/contract.go` 的 listener 条目 `optional` 切片登记 `ConsoleExec` 并重新生成机读契约。验证：`cd sdk && make spec` 后 `make check` 的漂移测试通过。
- [x] 1.3 同步 `sdk/spec/rpc/listenerworker.md`（方法表第 14 行、总数改「14，必需 10，可选 4」、可选方法小节补 ConsoleExec 语义）、`sdk/spec/rpc-contract.md` §1 表、`sdk/spec/rpc/README.md` 索引。验证：`grep -c "ConsoleExec" sdk/spec/rpc-manifest.json sdk/spec/rpc/*.md` 各处均出现。
- [x] 1.4 在 `sdk/CHANGELOG.md` [Unreleased] 记 Added 条目。验证：人工复核描述与 proto 注释一致。

## 2. workersdk 控制台执行器

- [x] 2.1 新建 `sdk/workersdk/console.go`：`FeatureConsoleV1` 常量（meta.go 特征区）、`ConsoleCommand`/`ConsoleRegistry`（启动期校验：名称形状、保留名 help、重名、Summary/Run 非空）。验证：新增单测断言各类非法注册各自报错。
- [x] 2.2 实现 `ConsoleExecutor.Exec`：行解析（单/双引号与转义）、固定 help（列表 + 单命令用法）、预算 `min(剩余 deadline−1s, 25s)`、goroutine 内 panic recover、64KiB 截断、执行前 logf 记命令与操作员。验证：单测覆盖空命令/超长/未知命令/引号未闭合/panic 不外泄/超时不挂起。
- [x] 2.3 `cd sdk && make check` 全绿。验证：fmt/vet/单测/漂移全部通过。

## 3. listenerworker SDK 包

- [x] 3.1 `sdk/listenerworker/sdk.go` 新增可选接口 `ConsoleProvider`，`run.go` 的 `featureBindings` 加 `console_v1` 绑定、`New()` 构建注册表并注入 server。验证：单测断言「实现未声明特征 / 声明未实现」两个方向都拒绝启动。
- [x] 3.2 `sdk/listenerworker/server.go` 加 ConsoleExec 转发（未实现回 UNIMPLEMENTED）。验证：单测断言最小 Service 实现调 ConsoleExec 得 `codes.Unimplemented`，实现 ConsoleProvider 后回显 ok=true。
- [x] 3.3 `sdk/examples/listener-tcp/main.go` 加演示命令（如 `peers`）。验证：`go build ./examples/listener-tcp`。

## 4. 内置 http_bind_worker

- [x] 4.1 新建 `internal/httpworker/rpcserver/console.go`：status/hosts/sessions/version 四条只读命令 + ConsoleExec 转发。验证：单测断言 help 输出含四条命令、status 输出含节点名。
- [x] 4.2 `GetStatus` 的 features 追加 `console_v1`。验证：既有 features 测试同步后 `go test ./internal/httpworker/...` 通过。

## 5. master 侧

- [x] 5.1 新建 `internal/master/api/workerconsole.go`：`WorkerConsole` handler（worker:danger、kind=listener 校验、`h.rpcTimeout()` 超时、`CallListenerOptional`、UNIMPLEMENTED 降级提示）。验证：单测覆盖权限 403、UNIMPLEMENTED 不写 last_error、业务失败 data.ok=false 透传。
- [x] 5.2 `internal/master/console.go` 注册路由 + `pkg/model/audit.go` 加 `worker_console_exec` 常量与标签 + `audit.go` 加审计规则（白名单读取，不读 output）+ `pkg/perm/perm.go` 微调 worker:danger 描述。验证：`go test ./internal/master/...` 与 console_auth_test 路由自检通过；审计单测断言 content 含命令行、不含输出正文。

## 6. MCP 工具

- [x] 6.1 `sdk/workersdk/capability.go` 内置监听器清单加 `worker.console.exec` 操作。验证：`HasCapableMcpNode` 对内置清单节点返回 true（单测）。
- [x] 6.2 `internal/master/api/mcp_tools_worker.go` 注册工具（PermKey=worker:danger、Risk=normal、RequiredKinds=[listener]、RiskCheck=commandRiskCheck）。验证：`mcp_execrisk_wiring_test.go` 工具清单加入后测试通过。

## 7. 前端

- [x] 7.1 `src/api/workers.js` 加 `execWorkerConsole`；`src/views/worker/index.vue` 操作列加「控制台」按钮（listener + canManage）与 `console_v1` 徽标。验证：Vitest 断言按钮按 kind/权限显隐。
- [x] 7.2 新建 `WorkerConsoleDialog.vue`（行式终端：横幅 + 自动 help、in/out/err 分色、busy、↑/↓ 历史、清屏）。验证：组件测试覆盖打开自动 help、提交渲染输出、ok=false 渲染 err 行。
- [x] 7.3 `npm run lint && npm run test` 全绿。验证：门禁命令输出无 error。

## 8. 主仓文档同步

- [x] 8.1 `docs/rpc-spec.md` 监听器方法表与超时约定补 ConsoleExec；`docs/mcp-tools.md` 加路由→工具映射。验证：人工核对两文档与 proto 一致。
- [x] 8.2 `CLAUDE.md` 同步：ListenerWorkerService 方法列表、Web UI worker 模块、权限表 worker:danger 描述、MCP 工具计数、rpc_timeout 接线措辞。验证：`grep` 各处表述一致。

## 9. 收尾

- [x] 9.1 `openspec validate --all` 通过，tasks 全部勾选。验证：CLI 输出无 invalid。
