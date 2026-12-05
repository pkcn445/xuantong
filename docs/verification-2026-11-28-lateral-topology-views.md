# 横向拓扑视图与进程树实机验收（lateral-topology-views）

- 日期：2026-11-28
- 类型：新增功能（拓扑图 / 进程树 / 投递台账 / SDK 契约），**协议零改动**
- 平台：master + http_bind_worker（其余四类 worker 不涉及）
- OpenSpec 变更：`2026-11-28-lateral-topology-views`
- 执行者：外部 AI agent；本文每段给出**前置条件 → 操作 → 预期 → 失败排查**

> 文中所有命令在**仓库根目录**执行。Windows 实机段需要两台 Windows 目标机
> （一台做父级、一台做叶子）与一个文件管理节点。

## 0. 本次验收覆盖什么

| 能力 | 验收点 |
|---|---|
| 投递台账 | 一键投递受理即落 `accepted`；终态回写 `succeeded`/`failed`；结论脱敏 |
| 拓扑聚合 API | `/c2/topology/graph` 返回节点/边/统计；伪节点；节点不可达跳过；规模截断 |
| 拓扑 Tab | 关系图渲染、状态着色区分、点击跳详情、过滤与刷新、空态 |
| 进程树 | v2 默认树视图；后门进程链高亮并展开；搜索保留祖先；旧格式降级 |
| MCP | `host.topology` 出现在 `tools/list`，返回拓扑，无密钥 |
| SDK 契约 | `sdk/lateral` 状态词表与 `HostLateral`；`sdk/spec/lateral-movement.md` 第 15 章 |

**不在本次范围**：UAC 提权、票据、报告导出、拓扑上的编排操作（建链/投递仍走既有入口）。

---

## 1. A 段：本机（Linux）必测

### A.0 前置：构建与部署

```bash
# 1) 前端产物必须先于 master 构建（前端已 go:embed 进二进制）
cd web-client && npm ci && npm run build
cd .. && ./build.sh frontend          # 同步到 internal/master/webui/dist
cd .. && go build -o /tmp/xt-master ./cmd/master
```

- **预期**：`/tmp/xt-master` 生成成功；`internal/master/webui/dist/index.html` 存在。
- **失败排查**：前端构建报 node 版本错 → 用 mise 的 node 22；`build.sh frontend` 报缺 index.html → 先跑 `npm run build`。

启动六节点联调环境（本机布局：`/tmp/xt-run`，每节点独立配置目录，脚本 `start-all.sh`）：

```bash
cd /tmp/xt-run && ./stop-all.sh 2>/dev/null; ./start-all.sh
```

- **预期**：master 监听 `:8080`，五个 worker 各自起服务并打印 16 位接入密钥。
- **注意**：Windows 后门有 **180 秒反沙箱延时**（`antisandbox.go`），首次上线要等；Linux 后门也有同类启发式，实测时预留等待。

> 若 `/tmp/xt-run` 不存在或配置已过期，可从 `build/release/` 的交付包起环境；
> 也可只用 master + http_bind_worker 两个进程手工跑。

### A.1 API 冒烟：拓扑聚合

取会话令牌：

```bash
export XT_BASE=http://127.0.0.1:8080/api/v1
# 管理员初始口令在 master 配置同目录的 admin_bootstrap.txt（没有公开默认口令）
TOKEN=$(curl -s -X POST "$XT_BASE/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"admin\",\"password\":\"$(cat /data/admin_bootstrap.txt 2>/dev/null | head -1)\"}" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["token"])')
echo "${TOKEN:0:8}…"
```

查询拓扑：

```bash
curl -s -X POST "$XT_BASE/c2/topology/graph" -H "Authorization: $TOKEN" \
  -H 'Content-Type: application/json' -d '{}' | python3 -m json.tool
```

- **预期**：`code=200`；`data.nodes` 至少 1 个元素（已上线的后门主机），`data.stats.hosts` ≥ 1；
  `data.edges` 为空数组（还没有横向链路时），`data.truncated=false`，`data.skipped` 为空数组。
- **失败排查**：
  - `code=403` → 令牌绑定的账号没有 `host:view`（用 admin 或改角色）。
  - `code=401` → 令牌过期，重新登录。
  - `data.nodes` 为空但控制台「受控主机」有主机 → 确认节点 kind 是 `listener`（台账里的 `listener` 类别），且节点的 gRPC 端口可达。

### A.2 API 冒烟：主机信息带横向元数据

```bash
curl -s -X POST "$XT_BASE/c2/gethostinfo?worker=<监听器节点名>&page=1&page_size=5" \
  -H "Authorization: $TOKEN" -H 'Content-Type: application/json' -d '{}' \
  | python3 -c 'import json,sys; d=json.load(sys.stdin)["data"]; print([(h["id"], h.get("lateral")) for h in d])'
```

- **预期**：直连主机 `lateral` 为 `None`（字段缺省即 `null`/缺省）；叶子主机（有横向链路的）`lateral` 为
  `{"link_id": ..., "parent_host_id": ..., "root_host_id": ..., "depth": 1, "transport": "smb", "direction": "bind", "state": "active"}`。
- **失败排查**：叶子主机的 `lateral` 为空 → 监听器节点未升级到带横向元数据的版本（`HostInfoMsg.lateral` 是 proto 字段 20）。

### A.3 前端冒烟：拓扑 Tab 与进程树

用无头 Chrome 打开控制台（参考仓库既有的前端冒烟做法）：

```bash
cd web-client && npm run dev     # :9528，代理到 http://localhost:8080
```

浏览器（无头）：

```bash
chromium --headless=new --disable-gpu --no-sandbox \
  --remote-debugging-port=9222 --window-size=1440,900 http://localhost:9528/#/login
```

用 CDP 驱动（示例脚本）：

```javascript
// 1) 登录：填账号口令 → 点登录
// 2) 进 #/host → 点「网络拓扑」Tab
// 3) 断言：请求 /api/v1/c2/topology/graph 已发出；
//    画布容器 .topology .base-chart 存在且非零尺寸；
//    统计条含「台主机」「条链路」；
//    图例含「在线主机」「活跃链路」。
// 4) 进 #/host/<主机id> → 打开「进程浏览器」
// 5) 断言：树容器 .pb-tree 存在；树里能看到后门进程名与祖先进程名；
//    树里恰有 1 个 .pb-beacon 标记；
//    点「列表」单选 → 出现「注入」「终止」按钮；
//    切回「进程树」→ 上述按钮消失。
```

- **预期**：以上断言全部成立。
- **失败排查**：
  - Tab 不出现 → 权限：`host:view`；确认路由 `/c2/topology/graph` 已注册（master 启动日志无 `AuditPermRoutes` 报错）。
  - 画布空白但统计有值 → ECharts 容器高度为 0：`BaseChart` 需要父容器有确定高度；确认 `.topology .base-chart` 的 computed height 不为 0。
  - 树里看不到子进程 → 快照是旧格式（无 PPID）：弹窗顶部会有「只回报旧版进程列表」的提示条，此时树视图按钮应为禁用态。

### A.4 投递台账写入路径（不依赖实机横向）

一键投递需要真实父级与凭据。**若本机没有可投递的目标**，用单测覆盖该路径（已实现，无需实机）：

```bash
go test ./internal/master/api/ -run "LateralDelivery|Topology|McpTopology" -v -count=1
```

- **预期**：全部 PASS。其中 `TestLateralDeliveryLedgerAccepted` 断言受理即落 `accepted`，
  `TestLateralDeliveryLedgerSucceeded` 断言终态回写且受理时间不被覆盖，
  `TestLateralDeliveryLedgerFailedNoSecret` 断言失败结论只取结果首行且不含凭据/路由/摘要。

### A.5 MCP 工具

```bash
curl -s -X POST http://127.0.0.1:8080/mcp -H "Authorization: Bearer <16 位 MCP key>" \
  -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}' \
  | python3 -c 'import json,sys; t=json.load(sys.stdin)["result"]["tools"]; print(len(t)); print([x["name"] for x in t if "topology" in x["name"]])'
```

- **预期**：工具总数 **111**；列表含 `host.topology`。
- 再调用一次：

```bash
curl -s -X POST http://127.0.0.1:8080/mcp -H "Authorization: Bearer <key>" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"host.topology","arguments":{}}}'
```

- **预期**：返回 `nodes`/`edges`/`stats`；全文不含 `link_key`/`relay_key`/`credential`。
- **失败排查**：工具不出现 → 该 MCP key 绑定账号缺 `host:view`，或台账里没有 `kind=listener` 的节点
  （节点依赖工具按「有效能力清单」过滤）。执行日志会出现一条 `mcp_tool_call` 审计（这是既有口径，**不是**缺陷）。

### A.6 质量门禁

```bash
go build ./... && go test ./internal/... ./pkg/...
cd sdk && make check
cd ../web-client && npm run lint && npm run test && npm run test:e2e
cd .. && openspec validate --all
```

- **预期**：全部通过。已知基线噪声：`internal/master/api` 的 `TestLateralExecDispatchAndAutoStart`
  在整包并发跑时可能受**其它测试残留的投递管线 goroutine**影响（节点名唯一化已缓解）；
  若偶发失败，单独跑该用例确认。

---

## 2. B 段：Windows 实机（全量）

### B.0 前置

- 两台 Windows 目标机：`WIN-PARENT`（父级，做 Windows 侧操作台）与 `WIN-LEAF`（叶子，横向投递的落点）。
  建议 Win7 SP1 或 2012 R2（覆盖老系统链路），另备一台 Win10/11 做新版对照。
- 一个 Linux 监听器节点（master 所在机的 `http_bind_worker`）与一个文件管理节点。
- 目标机与监听器节点网络互通；目标机能被 ADMIN$ 访问（父子共享账号或已建同名账号）。
- 已用 master 的「后门生成器」为 `WIN-PARENT` 生成并部署了后门（**带 `lateral_parent_v1` 能力**）。

### B.1 父级上线并确认能力

```bash
curl -s -X POST "$XT_BASE/c2/gethostinfo?worker=<监听器节点名>&page=1&page_size=50" \
  -H "Authorization: $TOKEN" -H 'Content-Type: application/json' -d '{}' \
  | python3 -c 'import json,sys; [print(h["id"], h["hostname"], h["caps"]) for h in json.load(sys.stdin)["data"]]'
```

- **预期**：`WIN-PARENT` 在线，`caps` 含 `lateral_parent_v1` 与 `lateral_exec_psexec_v1`。
- **失败排查**：caps 缺 `lateral_parent_v1` → 需重新编译部署带横向能力的后门。

### B.2 一键投递（psexec）并观察拓扑状态迁移

在控制台「主机管理 → 受控主机」打开 `WIN-PARENT` 的**详情页** → 「横向链路」入口 → 投递方式选 **psexec**，
填目标地址/账号口令/文件管理节点 → 提交。

同时打开另一个终端持续观察拓扑 API：

```bash
watch -n 2 'curl -s -X POST "$XT_BASE/c2/topology/graph" -H "Authorization: $TOKEN" \
  -H "Content-Type: application/json" -d "{}" \
  | python3 -c "import json,sys; d=json.load(sys.stdin)[\"data\"]; print(d[\"stats\"]); print([(e[\"link_id\"],e[\"state\"],e.get(\"delivery\")) for e in d[\"edges\"]])"'
```

- **预期序列**（本次验收的核心断言）：
  1. 投递受理瞬间：出现一条 `state=pending` 的边，其 `target` 是**以 `target:` 开头的伪节点 id**，
     `delivery.state="accepted"`；
  2. 投递成功后：`delivery.state="succeeded"`；子级载荷上线接入后（本机实测约 10 秒，受反沙箱延时影响可能更久）
     边变为 `state=active`，`target` 变成**真实叶子主机 id**（不再是 `target:` 前缀），
     伪节点消失，`delivery.state="succeeded"`；叶子主机作为新节点出现在 `nodes` 里且 `online=true`，
     其 `lateral.link_id` 等于该边的 `link_id`；
  3. 投递失败时：边保持 `pending`（链路留待重试），`delivery.state="failed"`，
     `delivery.detail` 是**可读的失败原因行**（如「投递失败：启动服务失败：1053」；不是「投递开始」序言行），
     且 `detail` 里**不含**凭据、路由或 sha256。

- **失败排查**：
  - 边一直 `pending` 且 `delivery.state` 停在 `accepted` → 后台管线没等到结果：查 master 系统日志与该主机的任务日志（0xB8 结果）。
  - `delivery.detail` 里出现路由或摘要 → 脱敏回归，停下报告。
  - 叶子主机上线但边没变 `active` → 监听器未把 `LateralJSON` 写进主机记录；查监听器系统日志与 `c2_hostinfo.lateral_json`。

### B.3 拓扑图交互（控制台）

1. 进「主机管理 → 网络拓扑」Tab：
   - **预期**：父级与叶子各一个节点；父子之间一条**实线**边；叶子节点为在线色。
   - 悬停边 → tooltip 显示链路参数（传输/方向/技术/状态/深度）、投递终态与结论。
   - 点击叶子节点 → **跳转该主机详情页**（URL 变为 `#/host/<叶子 id>`）。
2. 切换监听器下拉 → **预期**：图按所选节点重新聚合（请求体 `worker` 字段随之变化）。
3. 停止自动刷新（关掉开关）→ **预期**：不再周期性发出请求。

### B.4 进程树（叶子主机）

在叶子主机详情页打开「进程浏览器」：

- **预期**：
  - 默认是**进程树**视图（v2 快照）；
  - 树里能看到后门进程（带 `Beacon` 标记，恰 1 个）及其祖先链（如 `services.exe` → `svchost.exe` → 后门）；
  - 后门链上的节点默认展开；
  - 搜索后门进程名 → 命中节点与其祖先仍可见；
  - 切回「列表」→ 出现「注入」「克隆」「终止」等行级操作；切回「进程树」→ 这些入口消失。

- **失败排查**：
  - 树是平的（所有节点同级）→ 快照 `process_json` 里没有 `ppid` 字段或全为 -1（旧后门）；此时应看到「旧版进程列表」提示条。
  - 找不到 `Beacon` 标记 → 主机信息的 `current_process` 为空或与快照 PID 不一致；核对 `whoami /priv` 与进程列表。

### B.5 孤儿级联（父级被移除）

把父级主机从控制台移除（或直接 kill 父级后门进程并等会话过期）：

- **预期**：拓扑图上对应边变为**点线**（`state=orphaned`），叶子节点呈孤儿色；
  `GET /c2/lateral/list` 里该链路状态为 `orphaned`；叶子主机仍在节点列表里（台账保留，供人工清理）。
- **失败排查**：边没有变化 → 移除主机的路径没触发 `RevokeByHost` 级联；查监听器系统日志。

### B.6 失败路径（错误口令）

用**错误口令**再投一次到同一目标：

- **预期**：接口仍回「已受理」（受理与终态分离）；随后 `delivery.state="failed"`，
  `detail` 含可读原因（如「投递失败：登录失败」），**不含**口令本身；
  边保持 `pending`；`lateral_delivery` 表里该 link_id 是终态 `failed`。
- **失败排查**：接口直接回 400 → 预检阶段就拒了（父级不在线/caps 缺失/平台矩阵不符），不是投递失败路径。

### B.7 台账直接查（可选）

```bash
sqlite3 /opt/xt/master/master.db \
  "select link_id, worker, target, technique, state, detail, accepted_at, finished_at from lateral_delivery order by accepted_at desc limit 5;"
```

- **预期**：每条一键投递一行；`state` 取 `accepted/succeeded/failed/timeout`；
  `detail` 无凭据/路由/摘要；`accepted_at` 早于 `finished_at`。

---

## 3. 回填

验收 agent 请把结果回填到本文件末尾的「验收记录」小节，逐项写 **通过 / 失败 / 未执行（原因）**，
失败项附上实际输出（API JSON 片段、截图路径、master/监听器系统日志片段）。

**未执行项也要写明原因**（例如没有 Windows 实机环境），不要留空。

---

## 4. 验收记录（2026-11-28 实机执行）

- 执行者：外部 AI agent（DeepSeek Harness，root agent `lead`）
- 执行时间：2026-11-28 13:11–14:00（Asia/Shanghai）；平台侧日志为 UTC（05:xx）
- 被测代码：本地 HEAD `7855daa`（LF 干净导出，含本次验证后追加的 1 处缺陷修复）
- **结论：通过（含 1 处实机缺陷，已修复并复验）**

### 4.0 执行环境

| 角色 | 实际环境 |
|---|---|
| Linux 测试平台（本机段） | `dev` / Ubuntu 26.04.1 LTS / 192.168.178.155；Go 1.27.4（`/opt/go1.27.4`，CGO）；Node 22.23.3；部署根 `/opt/xtrel/deploy` |
| 监听器节点 | `xuantong-http`，控制面 `:27001`、gRPC `:7910`、规范标识 `http/v1` |
| 文件节点 | `xuantong-file`，`:27002`/`:27003`/`:7920`，规范标识 `file/v3` |
| Windows 父级 `WIN-PARENT` | `DEV-PC`，Win7 SP1 x64，192.168.124.45；后门 `C:\xtlab\b3.exe`（SYSTEM，PID 448） |
| Windows 叶子 `WIN-LEAF` | `WIN-1BRV0QGD3AI`，Windows Server 2012 R2，192.168.124.47 |

- **网络补充**：Windows 目标在 192.168.124.0/24，Linux 平台在 VMnet8（192.168.178.155），目标侧无法直连。
  现场以宿主机用户态 TCP 中继把 `192.168.124.2:{27001,27003}` 转发到 `192.168.178.155` 同端口，
  监听器 `public_addr` 维持 `192.168.124.2:27001`、文件节点 `public_addr_beacon` 维持 `192.168.124.2:27003`。
- **凭据补充（重要）**：两台 Windows 的 SSH 账号 `admin/admin123` 是 WinSSHD 虚拟账户（Win7 映射 `dev`、
  Win2012 映射 `Administrator`），**不是** SMB/ADMIN$ 口令。实验机真实本地管理员口令为独立的实验口令
  （下文写为 `<LAB-ADMIN-PASS>`，不落文档）；B.2/B.6 的凭据均按 `192.168.124.47\Administrator` + 该口令验证。
- **前端构建**：仓库 checkout 在 Windows 开发机（Node 22.23.4），`npm run build`（Vite 5.4.21）后把
  `web-client/dist` 同步到 `internal/master/webui/dist`，随 master 的 `go:embed` 一起构建；Go 构建/测试在 Linux 平台执行。

### 4.1 结论总表

| 段 | 验收项 | 结果 |
|---|---|---|
| A.0 | 构建与部署 | 通过（补充：必须 `CGO_ENABLED=1`，见 4.2） |
| A.1 | 拓扑聚合 API 冒烟 | 通过 |
| A.2 | 主机信息带横向元数据 | 通过（在 B.2 产生真实叶子后复验） |
| A.3 | 前端冒烟（拓扑 Tab + 进程树） | 通过 |
| A.4 | 投递台账写入路径单测 | 通过 |
| A.5 | MCP 工具 `host.topology` | 通过 |
| A.6 | 质量门禁 | 通过（1 次既有 pty 用例抖动，非本次变更，见 4.5） |
| B.0 | Windows 前置 | 通过 |
| B.1 | 父级上线并确认能力 | 通过 |
| B.2 | 一键投递 + 拓扑状态迁移 | 通过 |
| B.3 | 拓扑图交互 | 通过 |
| B.4 | 进程树（叶子主机） | 通过 |
| B.5 | 孤儿级联 | 通过 |
| B.6 | 失败路径（错误凭据） | **首次失败 → 修复后通过**（见 4.4 缺陷 1） |
| B.7 | 投递台账直接查询 | 通过 |

### 4.2 A 段明细

#### A.0 构建与部署 —— 通过（含一处流程补充）

```
$ /opt/go1.27.4/bin/go version  -> go version go1.27.4 linux/amd64
$ node -v                       -> v22.23.3
$ npm run build                 -> ✓ built in 9.75s（2322 modules）
$ ls internal/master/webui/dist -> index.html + assets/（index-DDGOuK9p.js）
$ go build ./cmd/master ...     -> 6 个二进制（master 约 50MB）
$ strings deploy/master/xuantong-master | grep -c 'topology/graph' -> 4
```

- **流程补充（runbook 缺口）**：`go-sqlite3` 依赖 CGO。首次按 A.0 直接 `go build`（环境默认 `CGO_ENABLED=0`）能编过但
  启动即失败：`打开用户库失败：Binary was compiled with 'CGO_ENABLED=0', go-sqlite3 requires cgo to work. This is a stub`。
  改为 `CGO_ENABLED=1 go build` 后正常；已验证 6 个节点全部启动、`/app/` 返回 200（前端已内嵌）。
- 部署方式：`/opt/xtrel/deploy` 原地升级（保留 `config.json`/路由/接入密钥），清空六份 `*.db` 后重建，
  五个 worker 经 `/c2/worker/add` 重新登记，master 生成新的 `admin_bootstrap.txt`。
- **未执行**：无。

#### A.1 拓扑聚合 API —— 通过

```
POST /api/v1/c2/topology/graph   {}
{"code":200,"message":"获取数据成功！","data":{
  "nodes":[{"id":"6617b8a3…","kind":"host","worker":"xuantong-http","hostname":"dev-PC","online":true,…},
           {"id":"f00072be…","kind":"host",…,"hostname":"WIN-1BRV0QGD3AI","online":true,…}],
  "edges":[], "stats":{"hosts":2,"online":2,"offline":0,"leaves":0,"orphaned":0,
  "links":0,"active_links":0,"pending":0,"targets":0,"deliveries":0},
  "truncated":false,"skipped":[],"workers":["xuantong-http"],"total_nodes":2}}
```

- 断言全部成立：`code=200`、`nodes` 2 个、`stats.hosts=2`、`edges=[]`、`truncated=false`、`skipped=[]`。
- 未执行：无。

#### A.2 主机信息带横向元数据 —— 通过

`GET /c2/gethostinfo?worker=xuantong-http` 中叶子主机（B.2 投递产生）：

```
{"id":"99617c72dc47a5460f7e75eb99ea8bb2","hostname":"WIN-1BRV0QGD3AI","online":true,
 "lateral":{"link_id":"7510cc1ad8b021f9218dda17abaf7d32",
   "parent_host_id":"6617b8a3d55db2ae1eba657944c8c3d6",
   "root_host_id":"6617b8a3d55db2ae1eba657944c8c3d6","depth":1,
   "transport":"smb","direction":"bind","state":"active"}}
```

- 直连主机（`dev-PC`）无 `lateral` 字段；叶子字段齐全、`state=active`。
- **执行顺序说明**：A 段先跑时环境中没有横向叶子，A.2 在 B.2 投递出真实叶子后复验（同一 API，无 mock）。
- 未执行：无。

#### A.3 前端冒烟 —— 通过

用 Playwright + 本机 Chrome（headless）驱动真实控制台 `http://192.168.178.155:8080/app/`（替代 runbook 示例里的原始 CDP 脚本，断言等价）：

- 登录：`admin` + 引导文件口令 → `#/dashboard`。
- `#/host` 三个 Tab：`["受控主机","NC 反弹主机","网络拓扑"]`；点「网络拓扑」发出 `POST /c2/topology/graph`。
- 画布：`.topology .base-chart` 存在，实测 `1148×600`，`canvas` 1 个。
- 统计条：`3 台主机 | 3 在线 | 1 内网 | 1 条链路 | 1 活跃 | 0 待接入`；图例含「在线主机 / 活跃链路 / 待接入」。
- 节点/边浮层：画布像素定位 3 个节点，逐个悬停从 tooltip 读到 3 个真实主机 id；边悬浮 tooltip：
  `传输：smb / bind / 技术：psexec / 状态：active（深度 1）/ 投递：投递成功 / 结论：投递成功`。
- 点击叶子节点 → URL 变为 `#/host/99617c72dc47a5460f7e75eb99ea8bb2`。
- 进程浏览器（叶子主机）：默认 `.pb-tree` 树视图；`Beacon` 标记恰 1 个（`2808 cd4fe36c.exe`，SYSTEM）；
  祖先链 `services.exe`、`wininit.exe` 可见且默认展开；搜索后门进程名后仍保留祖先（3 个节点）；
  切「列表」出现注入/克隆/终止（各 36 个），切回「进程树」操作列消失（0 个）。
- 截图（已入库）：`docs/verification-artifacts/2026-11-28-lateral-topology-views/02-topology.png`、`03-node-tooltip.png`、
  `04-edge-tooltip.png`、`05-leaf-detail.png`、`07-process-tree.png`、`08-process-tree-search.png`、`09-process-list.png`。
- 未执行：无。

#### A.4 投递台账写入路径单测 —— 通过

```
$ go test ./internal/master/api/ -run 'LateralDelivery|LateralFailureDetail' -v -count=1
--- PASS: TestLateralDeliveryLedgerAccepted (0.10s)
--- PASS: TestLateralDeliveryLedgerSucceeded (5.24s)
--- PASS: TestLateralDeliveryLedgerFailedNoSecret (5.25s)
--- PASS: TestLateralFailureDetailPicksReasonLine (0.00s)
--- PASS: TestLateralDeliveryLedgerPendingWithoutResult (0.60s)
ok  xuantong/internal/master/api
```

- 说明：`TestLateralDeliveryLedgerFailedNoSecret` 在实机缺陷修复后加严为「结果首行是投递序言」的真实形状，
  断言结论取失败原因行且不含凭据/路由/摘要。拓扑聚合用例（`TestTopologyGraph*`）同批通过。
- 未执行：无。

#### A.5 MCP 工具 —— 通过

```
tools/list -> tool count: 111, topology tools: ["host.topology"]
tools/call host.topology -> 成功（无 isError 字段）
  返回 nodes/edges/stats；响应全文不含 link_key / relay_key / credential / payload_secret / access_key
$ POST /api/v1/mcp/status -> {"enabled":true,"key_count":1,…}
```

- 前置：新库默认 MCP 服务关闭，先 `POST /api/v1/mcp/setting {"enabled":true}`（预期行为，非缺陷）。
- 审计侧按既有口径落 `mcp_tool_call`。
- 未执行：无。

#### A.6 质量门禁 —— 通过（1 条既有抖动）

```
$ go build ./...                                  -> exit 0
$ go test ./internal/... ./pkg/...                -> 全部 ok（含 internal/master/api 42.8s）
$ cd sdk && make check                            -> gofmt/vet/test 全通过，conformance 通过
$ cd web-client && npm run lint                   -> exit 0
$ npm run test                                    -> Test Files 26 passed, Tests 156 passed
$ npm run test:e2e                                -> 27 passed (24.3s)
$ openspec validate --all                         -> 40 passed, 0 failed
```

- **环境备注 1（已排除）**：首次 `sdk make check` 报 `TestManifestMatchesProto` 失败，原因是验证用源码包从
  Windows checkout `git archive` 导出时带 CRLF（`rpc-manifest.json` 9269 → LF 8922 字节），属**传输工件**，
  换成 LF 导出后通过；不是仓库缺陷。
- **环境备注 2（既有抖动，与本次变更无关）**：首次整包 `go test` 有
  `internal/ptyworker/pty` 的 `TestCipherV3CapabilityFrameEnablesAuthenticatedFormat` /
  `TestCipherV3CapabilityFrameNotEchoedAsInput` 失败（`cipher_test.go:217 回帧解密失败`）；
  单独重跑该用例 5/5 通过，随后的整包重跑通过。该包本次变更未触碰，记为基线抖动。
- 未执行：无。

### 4.3 B 段明细

#### B.0 前置 —— 通过

- 两台 Windows 目标与监听器（经宿主机中继）互通：目标可连 `192.168.124.2:27001`；
  `ADMIN$` 可用 `192.168.124.47\Administrator` + 实验口令访问（`net use … /user:…` 成功、`dir \\…\ADMIN$\System32\ntdll.dll` 成功）。
- 监听器节点与文件节点已登记；父级后门为带横向能力的实验载荷（见 B.1）。

#### B.1 父级上线并确认能力 —— 通过

```
POST /c2/gethostinfobyid {"id":"6617b8a3d55db2ae1eba657944c8c3d6"}
{"id":"6617…","hostname":"dev-PC","username":"NT AUTHORITY\\SYSTEM","os_type":"windows","cpu":"amd64",
 "online":true,"current_process":"448",
 "caps":"proc_list_v2,…,lateral_parent_v1,lateral_tcp_v1,lateral_smb_v1,lateral_exec_psexec_v1,token_ops_v1"}
```

- `lateral_parent_v1`、`lateral_exec_psexec_v1` 均在；`current_process=448`。

#### B.2 一键投递（psexec）与拓扑状态迁移 —— 通过

投递参数：父级 `6617…`（dev-PC/SYSTEM），目标 `192.168.124.47`，`psexec + smb + bind`，文件节点 `xuantong-file`，
`auto_start=true`，凭据 `192.168.124.47\Administrator`。链路 `7510cc1ad8b021f9218dda17abaf7d32`。

| 时刻（UTC） | 拓扑边 | 投递台账 | 说明 |
|---|---|---|---|
| 05:29:55 | — | — | 提交 `/c2/lateral/exec` |
| 05:29:57 | `pending`，target=`target:xuantong-http:7510…` | `accepted` | 受理即出现 pending 边 + 目标伪节点 |
| 05:30:12 | `pending` | `succeeded`（detail「投递成功」） | 0xB8 结果到达；子级尚未接入 |
| 05:30:19 | `active` | `succeeded` | 子级开始接入（该 3s 采样里 target 还是伪节点 id） |
| 05:30:22 | `active`，target=`99617c72…`，`targets=0` | `succeeded` | 伪节点消失；叶子节点 online=true，`lateral.link_id` 与边一致 |

```
05:30:23 links 1 active 1 pending 0 targets 0 hosts 3 online 3
  [{"link":"7510…","state":"active","target":"99617c72dc47a5460f7e75eb99ea8bb2",
    "delivery":"succeeded","detail":"投递成功"}]
lateral_delivery: 7510… | succeeded | 投递成功 | accepted_at=1795843797 finished_at=1795843812
```

- 三条核心断言全部成立（受理→pending+伪节点；成功后→succeeded；子级接入→active+真实叶子 id+伪节点消失）。
- 时序补充：**投递成功（台账 succeeded）早于链路 active**——子级载荷上线接入才把链路置 active，
  runbook 已按实测措辞微调（见 B.2 第 2 条）。
- 未执行：无。

#### B.3 拓扑图交互 —— 通过

- 父级、叶子、另一台 Win2012 直连主机各一个节点；父子之间一条**实线**边（状态 active，tooltip 验明）。
- 悬停边：tooltip 显示 `传输：smb / bind`、`技术：psexec`、`状态：active（深度 1）`、`投递：投递成功`、`结论：投递成功`。
- 点击叶子节点：URL 变为 `#/host/99617c72dc47a5460f7e75eb99ea8bb2`（跳转主机详情）。
- 监听器下拉切到 `xuantong-http`：随后请求体为 `{"worker":"xuantong-http"}`（图按节点重新聚合）。
- 关闭「自动刷新」后 33 秒内请求数不增（`afterToggle=2 → after33s=2`）。
- 截图：`06-topology-filtered.png` 等（见 A.3 清单）。
- 未执行：无。

#### B.4 进程树（叶子主机） —— 通过

```
.pb-tree=1, radios=["列表","进程树"], pb-beacon=1, pb-tree-node.beacon=1
beacon 文本: "2808 cd4fe36c.exe Beacon NT AUTHORITY\\SYSTEM"
树文本含 services.exe / wininit.exe；树可见节点 24（后门链默认展开）
搜索 "cd4fe36c.exe": 命中 + 祖先保留（services.exe 可见），节点数 3
切「列表」: inject=36 clone=36 kill=36；切回「进程树」: inject=0
```

- 与 runbook 预期一致（快照 v2 `{"version":2,"total":36,"entries":[…]}`；后门链 `2808 → services.exe(476) → wininit.exe(376)`）。
- 未执行：无。

#### B.5 孤儿级联 —— 通过

父级 `6617…` 经 `/c2/hostremove` 移除后（05:44:20 UTC）：

```
/c2/lateral/list: 7510… state=orphaned（另一条失败链路 62c07… 同为 orphaned）
topology: stats {"orphaned":1,…}; NODE 99617… lateral.state=orphaned; EDGE 7510… state=orphaned
host list: 99617… 仍在（online 状态随后转 false，台账保留）
worker db: lateral_link.state=orphaned；c2_hostinfo.lateral_json.state=orphaned
UI: 橙色孤儿节点 1 个（#e6a23c，tooltip 标识=99617…，含「链路：7510… / 父级：6617… / 深度：1」）；
    橙色虚线边 tooltip「状态：orphaned（深度 1）/ 投递：投递成功 / 结论：投递成功」
```

- 与预期一致：边点线/孤儿色、叶子节点孤儿色、链路状态 orphaned、叶子主机仍在列表。
- 备注：父级 beacon 在移除后约 10 秒重新注册（拓扑里父级节点回到 online），链路状态保持 orphaned——
  这是「移除主机」只清台账与链路、不阻断后门重连的既有语义，不影响级联断言。
- 未执行：无。

#### B.6 失败路径（错误凭据） —— 首次失败，修复后通过

**首次执行（修复前）**：接口仍回「已受理」，边保持 pending、`delivery.state=failed`，但

```
DELIVERY_DETAIL = 横向投递(psexec)开始：目标 192.168.124.47 链路 62c07b…（口令认证）
```

即台账/拓扑「结论」显示的是 0xB8 结果的**第一行序言**，不是失败原因——与 runbook「可读原因」断言不符。
根因：`runLateralExecPipeline` 用 `firstLine(result)` 落台账与审计；而 0xB8 结果首行是「开始」序言，
真实失败在后续行。见 4.4 缺陷 1。

**修复后复验**（master 换入修复二进制，`internal/master/api` 单测同步加严）：

```
提交 -> {"code":200,…,"link_id":"7ac99ac21597d218b23750ec3c8087fb"}
受理 -> 边 pending / target=target:xuantong-http:7ac99ac2… / delivery=accepted
终态 -> 边 pending（链路留待重试）/ delivery=failed
DELIVERY_DETAIL = 投递失败：建立 \\192.168.124.45\ADMIN$ 会话失败：WNet 错误 1326：
                  The user name or password is incorrect.（检查凭据与 445 可达）
lateral_delivery: 7ac99ac2… | failed | 同一行结论 | accepted_at=1795844651 finished_at=1795844656
密文扫描：detail 与日志中均无口令标记 WrongPassMarker987
```

- 断言成立：受理与终态分离（接口 200、边 pending）、`delivery.state=failed`、`detail` 为可读原因、
  不含口令、台账 `failed`。
- 未执行：无。

#### B.7 台账直接查询 —— 通过

```
$ sqlite3 /opt/xtrel/deploy/master/master.db \
  "select link_id,state,detail,accepted_at,finished_at from lateral_delivery order by accepted_at desc limit 5;"
7510cc1a… succeeded 投递成功                                  1795843797 1795843812
62c07b56… failed    横向投递(psexec)开始：…（修复前旧记录）     1795844250 1795844270
7ac99ac2… failed    投递失败：建立 \\192.168.124.45\ADMIN$…     1795844651 1795844656
```

- 每条一键投递一行；`state` 取 accepted/succeeded/failed；`accepted_at < finished_at`；
  修复后的失败结论无凭据/路由/摘要（62c07… 为修复前旧记录，保留用于对照）。
- 未执行：无。

### 4.4 实机发现与修复

#### 缺陷 1（已修复）：失败投递的台账/拓扑「结论」取错行，操作员看不到失败原因

- 现象：B.6 首次执行，`delivery.detail` =「横向投递(psexec)开始：目标 …（口令认证）」——0xB8 结果首行序言。
- 根因：`internal/master/api/lateral_exec.go` 的 `runLateralExecPipeline` 用 `firstLine(result)` 写审计与台账；
  0xB8 实机结果为多行（首行序言、末行才是「投递失败：…」）。
- 修复：新增 `lateralFailureDetail(result)`——取首条含「失败」的非空行，缺省回落末行，再回落首行；
  失败分支的审计 content 与 `lateral_delivery.detail` 统一用它（成功分支仍写「投递成功」）。
- 同步：`TestLateralDeliveryLedgerFailedNoSecret` 改为真实多行形状并断言取失败原因行；新增
  `TestLateralFailureDetailPicksReasonLine`；delta spec / design / tasks 的「结果首行」措辞同步改为「失败原因行」。
- 复验：B.6 第二次执行通过（结论为 1326 登录失败的可读行，且不含口令）。
- 影响面：拓扑边 tooltip 的「结论」、`/c2/lateral/list` 的台账结论、执行日志审计文本。
- 说明：修复前写入的旧记录不会回填（detail 已在库中）；新投递按新口径写入。

#### 验证 runbook 修正（本次回填同步）

1. B.2 的控制台入口是**主机详情页 →「横向链路」按钮**（`/host/:id`），不是受控主机列表页；
   `LateralDialog` 挂在详情页。
2. A.0 未写明 `CGO_ENABLED=1`（go-sqlite3 必需），已在本记录 4.2 补充。
3. B.2 的「投递成功后边变 active」应理解为「子级载荷上线接入后」——投递成功与链路 active 之间有一个子级接入步骤。
4. B.6 的「可读首行结论」改为「可读失败原因行」（与修复后的实现一致）。

### 4.5 偏差、环境备注与未执行项

| 项 | 说明 |
|---|---|
| A.3 工具 | 用 Playwright + 本机 Chrome headless 驱动真实控制台，替代 runbook 示例的原始 CDP 断言脚本；断言点一一对应 |
| A.6 前端门禁 | 前端构建/lint/test/e2e 在 Windows 开发机执行（仓库 checkout 所在），Go/sdk/openspec 在 Linux 平台执行 |
| B.2 / B.6 触发方式 | 通过 `/c2/lateral/exec` 直接触发（与控制台「横向链路」提交是同一接口）；控制台入口与渲染在 B.3 单独验证 |
| A.2 顺序 | 依赖真实横向叶子，安排在 B.2 之后 |
| 源码传输 | Linux 构建使用 `git archive` 的 LF 导出；首次 CRLF 导出导致 `sdk make check` 的 manifest 比对失败，属传输工件，已排除 |
| pty 用例抖动 | 首次整包 `go test` 有 2 个既有 `internal/ptyworker/pty` 用例失败；隔离重跑 5/5 通过、整包重跑通过；本次变更未触碰该包 |
| 未执行项 | 无（runbook 3 节全部条目均已执行；UAC 提权/票据/导出等本就不在范围） |

### 4.6 证据位置

- 截图（随仓库）：`docs/verification-artifacts/2026-11-28-lateral-topology-views/`（10 张，含拓扑、节点/边 tooltip、
  叶子详情、进程树/搜索/列表、孤儿节点与孤儿边）。
- 平台侧运行日志：`/opt/xtrel/verify/b2.log`（状态迁移全过程）、`b5.log`、`b6.log`（两轮失败路径）；
  `/opt/xtrel/deploy/master/logs/run.log`、`/opt/xtrel/deploy/http_bind_worker/logs/run.log`。
- UI 断言 JSON（执行机工作副本）：`.tmp-verify/ui-report2.json`、`.tmp-verify/ui-orphan-report.json`。
- 单测/门禁输出见 4.2 各段；`openspec validate --all` 40 passed / 0 failed。


