# Tasks

## 1. 节点侧凭据表与接入校验

- [x] 1.1 在 `internal/ncworker/hub/` 新增接入凭据表：节点铸发 32 位十六进制凭据（单次使用、TTL ≤ 10 分钟、绑定反弹端口、内存态、容量上限 256、超限淘汰最早条目）。验证：新增单测覆盖铸发、重复使用被拒、过期被拒、端口不匹配被拒。
- [x] 1.2 在 `internal/ncworker/hub/hub.go` 的 `capture` 里插入首行认证：读首行（`XVB1 <token>\n`，≤128 字节、8 秒超时），校验通过才继续；失败/超时即关闭连接且不写库、不建会话、不留主机记录。验证：新增单测断言无凭据连接不产生 `nc_host` 行、有效凭据连接正常登记。
- [x] 1.3 保证首行被从字节流里剥离：凭据不进入操作员终端的回显缓冲，也不进节点系统日志。验证：新增单测断言挂载终端后的回显里不含凭据串，且 `system_log` 无凭据记录。
- [x] 1.4 接入连接数设上限（复用 `maxPendingConns` 思路），超限即关闭连接，防止并发建连耗尽 goroutine 与内存。验证：新增单测断言超过上限的连接被拒且不影响已登记主机。

## 2. RPC 契约与 SDK

- [x] 2.1 在 `sdk/proto/ncworker.proto` 新增 `CreateAccessCredential` 可选方法与配套 `CreateNcCredentialReq` / `CreateNcCredentialRsp` message（不动既有 message 的字段编号）。验证：`cd sdk && make spec` 重新生成 `sdk/spec/rpc-manifest.json` 后 `openspec validate --all` 通过。
- [x] 2.2 重新生成 proto Go 代码并让 `sdk/conformance` 把新方法登记为可选方法。验证：`cd sdk && make check` 通过。
- [x] 2.3 在 `sdk/spec/rpc/ncworker.md` 补方法表行与「可选=是」的降级语义说明，并更新方法计数。验证：`cd sdk && make check` 的契约漂移检查通过。
- [x] 2.4 在 `sdk/CHANGELOG.md` 记录新增可选方法。验证：人工复核条目描述与 proto 一致。

## 3. nc_worker 实现新方法

- [x] 3.1 在 `internal/ncworker/rpcserver/server.go` 实现 `CreateAccessCredential`：校验请求的反弹端口属于本节点已配置端口，调用 hub 铸发凭据并返回凭据与到期时间；凭据不得写日志、不进响应以外的任何通道。验证：新增单测断言非法端口被拒、响应含凭据与到期时间。

## 4. master 编排与接口

- [x] 4.1 在 `internal/master/registry` 增加调用入口，走 `CallNcOptional`，使旧节点回 `UNIMPLEMENTED` 时不写台账离线原因。验证：新增单测断言 UNIMPLEMENTED 路径不改写节点的 `last_error` 与在线状态。
- [x] 4.2 新增 `POST /api/v1/c2/nc/credential`（要 `host:op`）：入参 nc 节点名与反弹端口，经节点铸发凭据，返回凭据、到期时间与可直接使用的反弹命令。master 不落库任何凭据。验证：新增单测断言成功返回凭据与命令、无权限账号被拒且不向节点发起调用。
- [x] 4.3 在 `internal/master/console.go` 注册该路由并声明权限点。验证：`internal/master/console_auth_test.go` 的路由自检通过。
- [x] 4.4 把「旧节点不支持」翻译成明确提示（该节点未升级、不支持接入鉴权），不得静默失败。验证：新增单测断言该分支的响应文案。

## 5. 凭据脱敏

- [x] 5.1 在 `pkg/taskredact` 为 0xA1 增加「命令串内嵌接入凭据」的脱敏规则：命中 `XVB1 <token>` 形态即替换为 `***`，与既有分段脱敏共用同一张表。验证：新增单测断言 0xA1 内容中的凭据被掩码、普通命令串不受影响。

## 6. 前端入口

- [x] 6.1 在主机详情页增加「NC 反弹接入」入口：选 nc 节点与反弹端口 → 调 `POST /api/v1/c2/nc/credential` → 弹窗展示可复制的反弹命令与凭据到期时间。验证：`cd web-client && npm run lint && npm run test` 通过。
- [x] 6.2 提供「把命令下发到本机」按钮，按 0xA1 任务下发当前主机。验证：前端单测断言命令下发走 0xA1 接口。
- [x] 6.3 对旧节点的降级提示在界面上明确呈现（节点未升级，不支持接入鉴权）。验证：前端单测断言该分支的提示文案。

## 7. 文档与规范同步

- [x] 7.1 同步 `docs/rpc-spec.md` §3.4：新增可选方法 `CreateAccessCredential` 的语义与老节点降级规则，并改写「裸 nc 通道无认证」的表述。验证：文档描述与 proto 一致。
- [x] 7.2 同步 `sdk/docs/rpc-spec.md`（分发副本）。验证：两份文档的相关章节内容一致。
- [x] 7.3 同步 `CLAUDE.md` 中 nc 节点的职责描述与反弹接入流程。验证：人工复核与实现一致。
- [x] 7.4 同步 `docs/deployment.md` 中 nc 节点的上线与命令使用说明。验证：人工复核。
- [x] 7.5 运行 `openspec validate --all` 确认 delta 合法。验证：命令输出无失败项。

## 8. 端到端验收

- [x] 8.1 本机起 nc 节点与 master：未带凭据的连接被拒且主机列表无新增记录；带凭据的连接正常登记并可打开终端。验证：手工走查两条路径并截图/记录。
- [x] 8.2 确认凭据不出现在 master 执行日志、nc 节点系统日志与主机任务日志中。验证：查三处日志检索凭据串，结果为空。
- [x] 8.3 确认 nc 节点与 master 同批升级后，既有受害端需改用新命令；旧命令连上即被拒属预期。验证：手工验证并记录在交付说明。

## Workflow follow-up

- 归档：`openspec archive nc-ingress-credential -y`，归档前确认 tasks 全部勾选、代码已合入、proto 与文档已同步。
