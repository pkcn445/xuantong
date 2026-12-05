# Tasks

> 实施顺序：worker 侧能力声明 → 协议删除（worker+master 同步）→ master 收敛 → 前端 → 文档 → 验收。
> 删除类任务先做声明类，保证任何中间提交点上「新能力」与「旧路径删除」不互相依赖。

## 1. 编译能力声明（additive，先行）

- [x] 1.1 `pkg/workersdk/meta.go` 新增 `const FeatureBuilderV1 = "builder_v1"`（对齐 `FeatureProfilePush` 的注释风格）。验证：`go build ./pkg/workersdk/`。
- [x] 1.2 `internal/httpworker/rpcserver/server.go` 的 GetStatus features 构造改为现算：`exec.LookPath("go")` 成功且 `BeaconsDir` 模板树存在（复用 `menu.go` 的 `toolAvailable` LookPath 模式与 Builder 的模板目录配置）时加入 `builder_v1`；garble/upx/mangle/mingw 不参与判定。新增单测覆盖「工具链在/不在、模板树在/不在」四象限。验证：`go test ./internal/httpworker/rpcserver/ -count=1`。
- [x] 1.3 master `internal/master/api/builder.go`：`BuilderMenu` 与 `BuilderGenerate` 经台账读所选监听器的 features（复用 `Registry.HttpMetaOf`），未声明 `builder_v1` 时在响应 message 追加提示文本，不改变调用与校验流程。新增单测断言「未声明 → message 含提示且菜单照常返回」「已声明 → 无提示」。验证：`go test ./internal/master/api/ -count=1`。

## 2. 旧生成路径删除（破坏性，worker 与 master 同步动）

- [x] 2.1 `pkg/proto/httpworker.proto` 删除 `GenerateTrojan`/`GenerateShellcode` 两个 rpc 与配套 message，跑 `protogen.sh` 重生成；确认其余消息字段编号未变（diff 审查）。验证：`go build ./...`。
- [x] 2.2 `internal/httpworker/rpcserver/server.go` 删除两个 handler 及仅被它们引用的辅助函数/字段；全仓 grep `GenerateTrojan|GenerateShellcode` 无代码残留（仅文档与 specs 允许暂存）。验证：`go build ./... && go test ./internal/httpworker/... -count=1`。
- [x] 2.3 master 删除 `internal/master/api/trojan.go`、`internal/master/api/shellcode.go`、`internal/master/api/shellcode_test.go`；`internal/master/console.go` 删除 `/createtrojan`、`/shellcode`、`/stagershellcode`、`/linuxshellcode` 四条 `permPost` 注册（保留 `/getalltrojan`、`/deltrojan`）。验证：`go build ./cmd/master/`，且 `AuditPermRoutes` 启动自检随注册表自动收敛（受保护路由 93→89）。
- [x] 2.4 全仓确认无其它旧路由/旧 RPC 引用（`grep -rn "createtrojan\|stagershellcode\|linuxshellcode\|/c2/shellcode" --include="*.go" --include="*.js" --include="*.vue" internal/ cmd/ web-client/src/`）；`go test ./internal/master/... -count=1`。

## 3. 前端与 MCP

- [x] 3.1 删除 `web-client/src/api/files.js` 中引用旧路由的死封装函数（先全仓确认无 import 调用方）。验证：`cd web-client && npm run build`。
- [x] 3.2 节点列表为 features 含 `builder_v1` 的监听器节点加能力徽标（对齐 `profile_push` 的展示方式）；后门生成器页监听器下拉标注编译能力。验证：dev 起前端对照节点台账目视核对（或按 `web-client-smoke-harness` 记忆的无头 Chrome 冒烟法）。实测（Vite dev :9529 代理到冒烟 master :18080，无头 Chrome CDP 断言）：节点列表 http-smoke 行 tag = `["编译"]`；生成器页监听器下拉项 tag = `["监听器","编译"]`；生成器页「可用监听器节点」面板 tag = `["编译","在线"]`。
- [x] 3.3 MCP `implant.*` 工具描述补一句「依赖具备编译能力（builder_v1）的监听器节点」；跑 snapshot 测试核对工具清单不变（`go test ./internal/master/api/ -run TestMcp -count=1`），`docs/mcp-tools.md` 路由映射表删除四条旧路由行并核对总数表述。

## 4. 文档

- [x] 4.1 `docs/rpc-spec.md`：`HttpWorkerService` 方法清单删除 deprecated 两行、生成章节补 `builder_v1` 特征与「生成仅经菜单+通用生成」的单一入口表述；升级注意写明「master 与 http 节点必须同批升级」。
- [x] 4.2 `CLAUDE.md`：后门生成器模块行删除「旧接口 `/c2/createtrojan`、`/shellcode`、`/stagershellcode`、`/linuxshellcode` 保留兼容」；节点管理段落提及 `builder_v1` 徽标与「升级后探活刷新」；MCP 段路由计数 93→89 核对（工具总数以 snapshot 为准）。验证：与 `docs/rpc-spec.md`、`docs/mcp-tools.md` 表述一致。

## 5. 集成验收

- [x] 5.1 协议三处同步自查：`pkg/proto` 与 `docs/rpc-spec.md` 一致；Beacons 四棵模板树本变更零改动——工作区里 `internal/httpworker/builder/beacons/` 的 19 个文件改动是用户自己第 1 轮 beacon 清理留下的既有工作区内容（会话开始的 git status 即有），不属于本变更；且这些改动**不涉及 `API[]`/`RAPI[]` 下标布局**（`git diff … | grep -E '^[+-].*(API\[|RAPI\[)'` 为空），不构成协议面冲突。
- [x] 5.2 全仓回归：`go test ./... -count=1` 全绿，`gofmt -l internal pkg cmd` 无输出。
- [x] 5.3 真机冒烟（按 `/tmp/xt-run` 六节点布局）：起 master + http 节点 → 探活一次确认节点列表出现 `builder_v1` 徽标 → 生成器页生成 trojan 与 windows shellcode 各一次 → 确认产物出现在文件管理「后门产物」、`payload_artifact` 有新行、响应无任何下载凭证 → 用旧路由 `POST /api/v1/c2/createtrojan` 确认 404。
  - 实测（隔离部署 `/tmp/xt-smoke/`：master :18080 / http :27101+gRPC :17910 / file :27102+:27103+gRPC :17920）：节点探活后 `features=["profile_push","builder_v1"]`、`spec=http/v1`；菜单接口返回 `builder-menu/v1`；生成 trojan 7.69 MB 与 windows shellcode 15.36 MB 均成功，响应只带文件名/对象 key/大小/摘要，**无任何下载凭证**；shellcode 产物 `artifact_role=windows` 且 `artifact_recorded=true`，master 库 `payload_artifact` 新增一行；产物出现在 `/c2/getalltrojan`（文件管理「后门产物」），fileworker 的 trojan/shellcode 桶均有对象（shellcode 桶含常驻 `windows` key）。
  - 旧路由已注销：`POST /api/v1/c2/createtrojan` 等四条落到 master 的 `noRoute` 伪装页（安全狗 HTML），不是业务 JSON——按本仓库「未匹配路由返回伪装页是预期行为」的既有约定，等价于路由不存在（该任务原文写「确认 404」不准确，以本行为准）。
- [x] 5.4 Windows 实机行为不受影响（本变更不动模板树，无新增待验项；如 5.3 全过即视为闭环）。
  - 本变更对 Beacons 模板树零改动（见 5.1），协议新增字段均为 additive 且只走 master↔worker 的既有链路，Windows 后门的编译产物内容与运行行为不变；5.3 里 windows shellcode 在**当前工作区模板树上**已成功编译出 15.36 MB 产物（证明编译链路与模板现状兼容）。本机为 Linux，无法补 Windows 实机运行验证，但本次变更不触及 Windows 专属代码路径，无新增待验项。

## Workflow follow-up

- 评审通过后 `/opsx:apply generation-path-convergence` 实施；完成并逐项勾选后 `/opsx:archive generation-path-convergence`。
- 归档时 `rpc-contract`（含新增 `builder_v1` requirement 与移除的两条）、`file-transfer`、`trojan-builder` 的 delta 合并回基线；与 `data-plane-session-key` 无同 requirement 修改冲突，先后归档顺序不限。
