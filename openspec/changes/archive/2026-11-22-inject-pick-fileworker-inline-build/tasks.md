# Tasks

> 任务粒度控制在单个文件或单个函数，每项后跟一句验证方式。

## 1. 提案

- [x] 1.1 产出 `proposal.md` / `design.md` / `tasks.md` 与五份 delta（process-injection、file-transfer、process-browser、console-webui、mcp-service、trojan-builder）（验证：`openspec validate 2026-11-22-inject-pick-fileworker-inline-build --strict` 通过）
- [x] 1.2 人工评审提案与 delta，确认桶权限放宽的范围与异步受理的失败留痕方式（验证：评审意见已并入 proposal/design）

## 2. master 编排层

- [x] 2.1 `internal/master/api/inject.go`：请求体扩为 `{id, pid, fileworker}`，`fileworker` 缺失即 400；新增 `resolveInjectFileWorker()`（校验节点存在、类别为 file、features 含凭据握手能力、`meta_json` 路由条数足够）并返回该节点的 HTTP 拉取路由（验证：`internal/master/api/inject_test.go` 的 `TestInjectRejectsMissingFileworker` 与 `TestInjectRejectsIncapableFileNode`）
- [x] 2.2 `internal/master/api/inject.go`：新增 `mintInjectPushGrants()`，铸发两把推送凭据——trojan 分区一把（不绑 key）、中转分区一把并绑定本次请求独立对象 key（`vb-inject-<uuid>`，须匹配文件节点的 key 白名单正则）（验证：`internal/master/api/inject_test.go` 的 `TestMintInjectPushGrantsBindsTransferBucketAndKey`）
- [x] 2.3 `internal/master/api/inject.go`：新增 `runInjectPipeline()`——现场调用监听器 `GeneratePayload`（`windows_shellcode`，目标文件节点为所选节点）→ 向所选节点 `StatObject` 确认产物存在且大小一致 → 铸发 PULL 凭据 → `sendTaskEx` 下发五段任务内容（验证：`internal/master/api/inject_test.go` 的 `TestInjectPipelineGeneratesConfirmsAndDispatches`）
- [x] 2.4 `internal/master/api/inject.go`：`InjectShellcode` / `CloneProcess` 改为「同步校验 → 启动后台编排 → 立即返回受理结果」，同步阶段复用 `checkProcHost` / `validateTargetPID` / `ensureFileCredHandshake`（验证：`internal/master/api/inject_test.go` 的 `TestInjectAcceptsAsynchronously` 断言接口在生成未完成时即返回受理）
- [x] 2.5 `internal/master/api/inject.go`：后台编排终态写执行日志（成功与失败都写），内容只含目标 PID、所选文件节点与结果/失败原因，MUST NOT 含路由、一次性 token、载荷摘要（验证：`internal/master/api/inject_test.go` 的 `TestInjectPipelineFailureIsAuditedWithoutSecrets`）
- [x] 2.6 `internal/master/api/inject.go`：删除 `resolveShellcodeTransfer` 与按台账取产物的旧路径；`LatestPayloadArtifact` 保留（仍服务生成器流程的登记校验用例），注入链路不再调用它（验证：`go build ./...` 通过；`grep -rn "LatestPayloadArtifact" --include=*.go .` 无命中）
- [x] 2.7 `internal/master/api/audit.go`：`/api/v1/c2/inject` 与 `/api/v1/c2/clone` 的审计内容扩为「PID + 所选文件节点名」（验证：`internal/master/api/` 相关单测断言审计记录含节点名）

## 3. http_bind_worker 生成响应

- [x] 3.1 `internal/httpworker/rpcserver/payload.go`：常驻载荷那次 `beacondp.Push` 捕获返回的对象 key，用它回填 `GeneratePayloadRsp.ShellcodeObjectKey`，使响应如实反映本次落点（生成器流程仍为 `windows`）（验证：`internal/httpworker/rpcserver/` 单测断言绑定独立 key 时响应回填该 key）

## 4. fileworker 桶权限

- [x] 4.1 `internal/fileworker/beaconapi/handshake.go`：`pushBucketAllowed` 增加中转分区（temp），使注入产物可推进中转分区；被控端推送仍固定落回传分区（验证：`internal/fileworker/beaconapi/` 单测断言 temp 推送握手成功、sync 之外未授权分区仍被拒）
- [x] 4.2 `internal/fileworker/beaconapi/`：确认中转分区对象在 HTTP 拉取取走末片后即被删除（既有语义回归）（验证：`internal/fileworker/beaconapi/beaconapi_test.go` 的 `TestHTTPPull`）

## 5. 前端

- [x] 5.1 `web-client/src/api/hosts.js`：`injectShellcode` / `cloneProcess` 请求体加 `fileworker`（验证：`web-client/src/api/__tests__/process.test.js` 断言请求体含该字段）
- [x] 5.2 `web-client/src/components/ProcessBrowserDialog.vue`：新增「文件管理节点选择」弹窗（复用 `NodeSelect` 的 `kind="file"`，离线节点不可选，默认选中在线节点），`injectRow` / `cloneRow` 改为先开弹窗再请求，取消不发请求（验证：`web-client/src/components/__tests__/ProcessBrowserDialog.spec.js`）
- [x] 5.3 `web-client/src/components/ProcessBrowserDialog.vue`：受理后提示结果去向（主机执行日志 / 主机任务日志），MUST NOT 表述为已完成（验证：随 5.2 的组件测试断言提示文案）

## 6. MCP

- [x] 6.1 `internal/master/api/mcp_tools_host.go`：`host.inject` / `host.clone` 增加必填参数 `fileworker` 并透传；缺参返回可读错误（验证：`internal/master/api/mcp_tools_host_plugin_test.go`）

## 7. 文档与规范同步

- [x] 7.1 `docs/rpc-spec.md`：§5 桶策略补「推送方向可落中转分区」；0xA3/0xB4 段补「现场生成 + 独立 key + 确认存在后下发」的编排口径（任务格式行不动）；「通用生成路径」段把「台账供 0xA3/0xB4 按 shellcode 桶取用」改为「台账仅服务后门生成器流程」（验证：`grep -n "中转分区" docs/rpc-spec.md` 命中推送白名单说明）
- [x] 7.2 `CLAUDE.md`：「任务类型与内容格式」段补注入编排说明；「植入端二进制生成」段把「台账供注入按 key 直取」改为「注入现场生成、中转分区独立 key」（验证：`grep -n "现场生成" CLAUDE.md` 命中）
- [x] 7.3 `openspec/config.yaml` 的 `context`：0xB4 那句补「由 `/c2/inject` 现场生成后下发，产物落中转分区独立 key」（格式本身不变）（验证：`grep -n "现场生成" openspec/config.yaml` 命中）
- [x] 7.4 `sdk/`：确认 proto 与 `sdk/spec/` 无需变更（`cd sdk && make check` 通过，无契约漂移）（验证：`cd sdk && make check`）

## 8. 收尾

- [x] 8.1 `go build ./... && go test ./internal/master/... ./internal/fileworker/... ./internal/httpworker/... ./pkg/...` 全绿（验证：命令输出无 FAIL）
- [x] 8.2 `cd web-client && npm run lint && npm run test` 全绿（验证：命令输出无 error）
- [x] 8.3 `openspec validate --all` 确认 delta 合法（验证：命令输出无 invalid）
- [x] 8.4 Linux 侧可验项已由单测覆盖：注入接口在非 Windows 主机/旧后门/非法 PID/缺文件节点时被正确拒绝；文件节点中转分区出现本次独立 key 的对象并在被控端取走后删除；监听器上报的 `shellcode_object_key` 与实际落点一致（验证：`internal/master/api/inject_test.go`、`internal/fileworker/beaconapi/inject_transfer_test.go`、`internal/httpworker/rpcserver/payload_test.go`）
- [x] 8.5 Windows 实机验收：按 `docs/verification-2026-11-22-inject-pick-fileworker-inline-build.md` 执行——选文件节点 → 现场生成 → 后端从中转分区取回 → 注入目标进程 → 中转对象被自动删除；注入与克隆均成功，结果见该文档 §4（2026-11-22，Windows 本机被控端 + Linux 测试机平台）。命令行路径 `XT_INJECT_E2E=1 go test ./internal/master/api/ -run TestInjectLiveE2E -v -count=1` 通过。
