# Tasks

> 任务粒度控制在单个文件或单个函数，每项后跟一句验证方式。

## 1. 提案

- [x] 1.1 产出 `proposal.md` / `design.md` / `tasks.md` 与三份 delta（plugin-load、console-webui、mcp-service）（验证：`openspec validate 2026-11-22-plugin-load-validate-first --strict` 通过）
- [ ] 1.2 人工评审提案与 delta，确认「不复制插件对象到中转分区」与「保持同步下发」两个取舍（验证：评审意见已并入 proposal/design）

## 2. master 编排层

- [x] 2.1 `internal/master/api/plugin.go`：`PluginLoad` 请求体新增 `fileworker`，查询串作为旧客户端回落；两者都为空返回「请先选择文件管理节点」，删除对「最早添加文件节点」的缺省回落（验证：`TestPluginLoadRequiresFileworker`）
- [x] 2.2 `internal/master/api/plugin.go`：新增 `resolvePluginFileWorker()`，校验节点已添加、类别 file、`features` 含 `cred_handshake_v1`、`public_addr_beacon` 非空，并返回 features（验证：`TestPluginLoadRejectsIncapableFileNode`）
- [x] 2.3 `internal/master/api/plugin.go`：新增 `checkPluginHost()`，校验主机在线、BOF 仅 Windows amd64、ELF 仅 Linux、`caps` 含 `file_cred_v1`（验证：`TestPluginLoadRejectsOfflineHost`、`TestPluginLoadBOFRejectsPlatform`）
- [x] 2.4 `internal/master/api/plugin.go`：把 manifest 解析与 `bofmeta.Pack` 前移到铸凭据之前，返回本次请求的文件类型/入口/参数段；非 BOF 仍要求字符串参数（验证：`TestPluginLoadBOFValidation` 断言失败请求不产生 GrantTransfer 调用）
- [x] 2.5 `internal/master/api/plugin.go`：新增 `confirmPluginObject()`，下发前对 `plugin` 分区 `StatObject` 确认对象存在且大小大于 0；失败返回「插件对象不存在或已删除，请重新上传并加工插件」（验证：`TestPluginLoadRejectsMissingObject`）
- [x] 2.6 `internal/master/api/plugin.go`：新增 `grantPluginPull()`，凭据绑定插件对象 key，TTL 复用注入链路的 sleep 放大口径；0xA8 五段内容与旧实现逐字节一致（验证：`TestPluginLoadBOFSuccess` 断言内容 `地址|凭据|bof|入口|base64`）
- [x] 2.7 `internal/master/api/audit.go`：`/api/v1/c2/loadplugin` 的审计内容改为「加载插件 `<pluginid>` @ `<fileworker>`」（验证：`TestPluginLoadAuditIncludesFileworker`）

## 3. 前端

- [x] 3.1 `web-client/src/api/files.js`：`loadPlugin` 把 `fileworker` 放进请求体，不再拼查询串（验证：`web-client/src/api/__tests__/plugin.test.js` 断言请求体字段）
- [x] 3.2 `web-client/src/components/BofLoadDialog.vue`：未选文件节点时禁止提交；按钮改为「校验并下发」；对话框提示「下发前校验目标平台、插件对象与参数，所选节点为插件取件来源」；成功提示「插件加载任务已下发（已校验）」（验证：`BofLoadDialog.spec.js` 断言未选节点不触发请求、成功提示文案）

## 4. MCP

- [x] 4.1 `internal/master/api/mcp_tools_plugin.go`：`plugin.load` 的 `file_node` 改为必填，请求体携带 `fileworker`，缺参返回可读错误且不执行动作（验证：`TestMcpPluginTools` 缺参用例）
- [x] 4.2 `internal/master/api/mcp_tools_plugin.go`：工具描述与 `AuditArgs` 同步新口径（节点参与编排、参数正文省略）（验证：随 4.1 的快照测试）

## 5. 文档与规范同步

- [x] 5.1 `docs/bof-plugin.md`：第 3 节改为请求体含 `fileworker`，说明「校验节点/主机/参数 → 确认对象 → 铸 PULL 凭据 → 下发」的顺序；0xA8 内容第 2 段是凭据而不是对象 key（验证：`grep -n "fileworker" docs/bof-plugin.md`）
- [x] 5.2 `docs/rpc-spec.md`：0xA8 说明移除「不走一次性 token」，补充本次编排口径；任务表格式行不变（验证：`grep -n "0xA8" docs/rpc-spec.md` 命中新口径）
- [x] 5.3 `CLAUDE.md`：「主机详情提供加载插件入口」段补节点必选与先校验后下发；0xA8 任务表行不动（验证：`grep -n "先校验" CLAUDE.md`）
- [x] 5.4 `openspec/config.yaml` 的 `context`：0xA8 相关句补「下发前校验节点/平台/参数并确认插件对象存在」（验证：`grep -n "0xA8" openspec/config.yaml`）
- [x] 5.5 `sdk/`：确认无契约漂移（验证：`cd sdk && make check`）

## 6. 收尾

- [x] 6.1 `go build ./... && go test ./internal/master/... ./internal/fileworker/... ./internal/httpworker/... ./pkg/...` 全绿（验证：命令输出无 FAIL；Windows 本机 `TestInstallScriptHasUnixLineEndings` 的 CRLF checkout 与 `TestCheckpointTruncatesWAL` 的 Windows 文件占用清理属环境用例，与本变更无关，已在验收文档记录）
- [x] 6.2 `cd web-client && npm run lint && npm run test` 全绿（验证：命令输出无 error）
- [x] 6.3 `openspec validate --all` 确认 delta 合法（验证：命令输出无 invalid）
- [x] 6.4 部署新 master 与前端到测试机 `192.168.178.155`，在在线 Windows 主机的真实 `hello` BOF 上验证：缺节点/离线主机/非法参数/不存在插件均被拒且不产生 0xA8；正常加载返回任务标识并输出 BOF 回显（验证：实机 curl + 主机任务日志）
- [x] 6.5 新增 `internal/master/api/plugin_e2e_test.go`（`XT_PLUGIN_E2E=1` 门槛），跑通「加载 → 轮询 0xA8 结果」并记录到验收文档（验证：`go test ./internal/master/api/ -run TestPluginLiveE2E -v`）
- [x] 6.6 新增 `docs/verification-2026-11-22-plugin-load-validate-first.md`，记录实机步骤与结果（验证：文档包含 §实际结果）
