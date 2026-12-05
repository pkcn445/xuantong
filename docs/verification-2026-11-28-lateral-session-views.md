# 验收记录：横向会话视图（受控主机会话树 + 直连/内网拓扑）

- 日期：2026-11-28
- 变更：`2026-11-28-lateral-session-views`
- 类型：控制台展示重构（master 只读聚合接口 + web-client），**协议零改动**（无 proto / RPC / Beacons 模板 / 任务类型 / 路由下标变更）
- 测试环境：C2 `192.168.178.155:8080`（master + 5 worker），监听器节点 `xuantong-http`
  - 直连父级：`dev-PC`（192.168.124.45，host id `6617b8a3…`）
  - 内网叶子：两台 `WIN-1BRV0QGD3AI`（入口地址 192.168.124.47，link `6929e15e…` / `52af03a0…`，均 psexec + SMB bind）
  - 另一台直连主机：`f00072be…`（192.168.124.47 的直连 beacon）
- 截图：`docs/verification-artifacts/2026-11-28-lateral-session-views/`

## 1. 后端接口

### 1.1 会话树

```bash
curl -s -X POST 'http://127.0.0.1:8080/api/v1/c2/host/tree?worker=xuantong-http' \
  -H "Authorization: $(cat /opt/xtrel/test/token)" -H 'Content-Type: application/json' -d '{}'
```

实测（只看关键字段）：

```json
{
  "total": 2, "all": 4, "online": 4, "offline": 0,
  "direct": 2, "lateral": 2, "max_depth": 1, "page_hosts": 4,
  "truncated": false, "degraded": false,
  "data": [
    { "id": "f00072be…", "entry": "direct" },
    {
      "id": "6617b8a3…", "hostname": "dev-PC", "entry": "direct",
      "children": [
        {
          "id": "28358b68…", "entry": "lateral", "entry_addr": "192.168.124.47",
          "lateral_parent": { "hostname": "dev-PC", "local_ip": "192.168.124.45" },
          "lateral_link": { "technique": "psexec", "transport": "smb", "direction": "bind", "state": "active" }
        },
        { "id": "8d35260c…", "entry": "lateral", "entry_addr": "192.168.124.47" }
      ]
    }
  ]
}
```

断言：
- `total` 是**入口根**数（2），`all` 是命中主机数（4）；`direct + lateral == all`。
- 父级与两个叶子在同一个根分组内返回，子级带 `lateral_parent` / `lateral_link` / `entry_addr`。
- 应答中没有 `link_key` / `relay_key` / 任何凭据字段。

### 1.2 平铺富化

```bash
curl -s -X POST \
  'http://127.0.0.1:8080/api/v1/c2/gethostinfo?worker=xuantong-http&page=1&page_size=10' \
  -H "Authorization: $(cat /opt/xtrel/test/token)" -H 'Content-Type: application/json' -d '{}'
```

实测：4 行；两台叶子均带 `entry: "lateral"`、`entry_addr: "192.168.124.47"`、`lateral_parent.hostname: "dev-PC"`、`lateral_link.technique: "psexec"`。说明平铺视图也会补齐父级与技术，不再是「技术未知 / 父级 6617b8a3」。

### 1.3 拓扑聚合

```bash
curl -s -X POST 'http://127.0.0.1:8080/api/v1/c2/topology/graph' \
  -H "Authorization: $(cat /opt/xtrel/test/token)" -H 'Content-Type: application/json' -d '{}'
```

实测统计：

```json
{ "hosts": 4, "online": 4, "offline": 0, "direct": 2, "leaves": 2,
  "orphaned": 0, "max_depth": 1, "links": 2, "active_links": 2,
  "pending": 0, "targets": 0, "deliveries": 0 }
```

断言：
- 父级节点 `entry=direct`，叶子节点 `entry=lateral` 且 `entry_addr=192.168.124.47`。
- 边 `target_addr=192.168.124.47`（SMB UNC 主机），不是 `\\.\pipe\...`。
- 节点/边/统计中无密钥字段。

## 2. 控制台页面

### 2.1 受控主机会话树

- 默认进入「会话树」；统计条显示 `4 台主机 / 4 在线 / 2 直连 / 2 内网 / L1 最深 / 2 入口`。
- `dev-PC` 为直连入口根，行内显示「2 个内网子级」；两台叶子缩进挂在它下面，左侧紫色竖条 + 淡紫底。
- 叶子行显示：`内网 L1`、入口路径 `psexec · SMB · bind · 活跃`、父级 `dev-PC`（可点击）、入口地址 `192.168.124.47`、`父级 dev-PC（192.168.124.45）`。
- 内网行不再显示父级出口 IP 作为自身出口；直连行显示「直连 / 入口根」。
- 「入口」筛选全部/直连/内网；「视图」可在会话树/平铺之间切换；平铺按主机分页且保留内网标识与父级/技术。
- 搜索、在线状态、入口类型筛选均下推服务端并回到第一页。

### 2.2 网络拓扑

- 工具栏显示 `4 台主机 / 4 在线 / 2 直连 / 2 内网 / L1 最深 / 2 条链路 / 2 活跃 / 0 待接入`。
- 直连 `dev-PC`、`WIN-1BRV0QGD3AI`（f000…）为绿色圆角矩形；两台内网叶子为紫色圆形；边为绿色实线并带 `SMB · psexec` 标签与箭头。
- 分层布局：入口根在左，叶子按深度右移；两台叶子纵向排列；直连 2012 beacon 作为第二棵树单独排布。
- 节点标签同时显示主机名、地址与 `直连` / `内网 L1` 角色徽标；`dev-PC` 与叶子标签不重叠。
- 「仅内网」聚焦：直连节点淡化但保留位置与低透明度标签，叶子保持高亮，用于表明「谁接入了谁」。
- 图例明确写出形状含义：方形=直连、圆形=内网、菱形=待接入、灰色=离线保留形状。
- 点击主机节点跳转详情；目标伪节点不可点。

### 2.3 主机详情

- 叶子详情顶部出现紫色「内网」横幅：`经父级横向链路接入 dev-PC（192.168.124.45）`，副行显示 `SMB · bind · psexec · 链路 活跃 · 深度 L1 · 入口 192.168.124.47`；右侧「查看父级」可跳转。
- 基本信息新增「接入方式」与「父级主机」两行；侧栏「链路拓扑」按 `master → 监听器 → 父级 → 内网叶子` 绘制，不再把叶子的出口 IP 显示成父级 NAT 地址。
- 直连主机不显示入口横幅。

## 3. 自动化门禁

| 项 | 命令 | 结果 |
|---|---|---|
| 后端编译 | `go build ./internal/master/...` | 通过 |
| 后端 vet | `go vet ./internal/master/... ./pkg/...` | 通过 |
| 后端单测（master API） | `go test ./internal/master/api/ -count=1` | 通过（39s） |
| 后端单测（master 其余包） | `go test ./internal/master/... -count=1` | `master` / `api` / `deploy` / `mcp` / `termrelay` / `webui` 通过；`registry` 为既有 flake |
| 后端单测（registry） | `go test ./internal/master/registry/ -count=1` | 本机存在既有 flake：`TestLocateScanMarksUnreachableNodeOffline` 偶发「端口被复用导致拨号未失败」；在干净 HEAD worktree 上同样复现，与本次改动无关 |
| 后端单测（pkg/model） | `go test ./pkg/model/ -count=1` | 本机存在既有 Windows flake：`TestCheckpointTruncatesWAL` 的 `TempDir RemoveAll` 因 SQLite 句柄未释放而清理失败；单独重跑仍复现，`pkg/model` 未被本变更修改 |
| 前端 lint | `cd web-client && npm run lint` | 通过 |
| 前端单测 | `cd web-client && npm run test` | 27 文件 / 173 测试通过 |
| 前端 e2e（主机 + 拓扑） | `npx playwright test e2e/hosts.spec.js e2e/topology.spec.js` | 12 测试通过 |
| OpenSpec | `openspec validate --all` | 见变更目录 |

新增覆盖：
- `internal/master/api/host_tree_test.go`：父子建树、根入口分页、关键字保留祖先链、状态/入口筛选、旧节点降级、父级缺失升根、1000 台截断、平铺富化、详情富化。
- `internal/master/api/topology_test.go`：直连/内网分类、入口地址回填、目标伪节点地址、`direct`/`max_depth` 统计、链路明细失败仍保留主机。
- `web-client/src/api/__tests__/normalize.test.js`：`sessionHostView` 递归、角色标签、拓扑分层坐标、环保护。
- `web-client/src/components/__tests__/TopologyGraph.spec.js`：形状/边框色、标签、边标签、聚焦淡化、聚焦不重新请求。
- `web-client/e2e/hosts.spec.js`：会话树、内网父级跳转、平铺回退、入口筛选、叶子详情横幅。
- `web-client/e2e/topology.spec.js`：新统计、图例与聚焦控件。

## 4. 部署记录

- 构建机源树：`/opt/xtrel/verify/src-cred`（与仓库 HEAD 对齐，含凭据本修复）
- 构建命令：`go build -mod=vendor -trimpath -o /opt/xtrel/build-lateral/bin/master ./cmd/master`（Go 1.27.4 + cgo）
- 部署：停旧 master → 备份为 `/opt/xtrel/deploy/master/xuantong-master.bak-session-views` → 覆盖新二进制 → `setsid ./xuantong-master -c config.json`。
- 启动自检：`路由权限声明自检通过`、控制台监听 `:8080`；登录与 `/c2/host/tree` 正常。
- 测试脚本：`/opt/xtrel/test/restart-master.sh`、`/opt/xtrel/test/xt_api.py`（仅测试机，不入库）。

## 5. 已知限制

1. 会话树为还原父子关系，master 每次按监听器全量 `ListHosts` + 可选 `ListLateralLinks`；分页单位是入口根。主机数超过 1000 时返回 `truncated`，前端自动切平铺。
2. 平铺视图在页内出现内网主机时额外做一次 `ListHosts` + `ListLateralLinks` 富化；链路方法不可用时技术显示为「技术未知」、父级回退为 ID，但主机与统计不受影响。
3. 拓扑初始缩放按结构深度估算；极深/极宽拓扑需要手动缩放。节点拖拽位置不持久化，刷新后回落到分层布局。
4. 拓扑仍沿用 500 节点上限；超限时返回截断标记并要求按监听器过滤。
