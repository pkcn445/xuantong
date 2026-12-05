# Tasks

## 1. master 会话树聚合

- [x] 1.1 `internal/master/api/host.go`：`hostQuery` 增加 `Via`；`hostView` 增加 `Entry`、`EntryAddr`、`LateralParent`、`LateralRoot`、`LateralLink`（omitempty）；`toHostView` 按 `lateral.link_id` 填写 `entry` 与可推导的入口地址；平铺路径在 `Via` 非空时改为全量列举 + master 侧过滤分页，未设置 `Via` 时保持既有 worker 分页。验证：`go test ./internal/master/api/ -run 'TestHostPage|TestHostVia'`
- [x] 1.2 新增 `internal/master/api/host_tree.go`：`HostTree`、`collectHostTree`、父子建树、过滤与 `matched/context` 计算、根入口分页、排序、1000 台截断与 `degraded` 标记。验证：`go test ./internal/master/api/ -run TestHostTree`
- [x] 1.3 `internal/master/console.go` 注册 `POST /c2/host/tree`（`host:view`）。验证：启动 `go run ./cmd/master` 后 `AuditPermRoutes` 无报错；`curl` 调用返回 200
- [x] 1.4 `HostByID` 对叶子主机富化父级/根/链路摘要（`ListLateralLinks` + `GetHostInfo` 尽力而为，失败不影响详情）。验证：`go test ./internal/master/api/ -run TestHostByIDLateral`
- [x] 1.5 单测覆盖：父子树、父级缺失提升为根、根入口分页、关键字只命中叶子时保留祖先链、状态/入口过滤、旧节点 `UNIMPLEMENTED` 降级、超 1000 台截断、应答不含密钥字段。验证：`go test ./internal/master/api/ -run TestHostTree`

## 2. 拓扑聚合后端

- [x] 2.1 `internal/master/api/topology.go`：节点增加 `entry`、`entry_addr`；统计增加 `direct`、`max_depth`；目标伪节点与边的 `target_addr` 改用链路目标地址解析（SMB 取 UNC 主机、TCP 取 `host:port`），不再使用 `\\.\pipe\...`。验证：`go test ./internal/master/api/ -run TestTopologyGraph`
- [x] 2.2 扩充 `topology_test.go`：直连/内网分类、未知 local_ip 的入口地址回填、pending 伪节点标签、`direct`/`max_depth` 统计、目标地址语义。验证：`go test ./internal/master/api/ -run TestTopologyGraph`

## 3. 前端受控主机会话树

- [x] 3.1 `web-client/src/api/hostQuery.js` / `hosts.js`：新增 `buildHostTreeQuery`、`listHostSessionTree`，递归归一化 `children`；统一 `readHostPage` 兼容根分页与主机分页。验证：`npm run test -- hostQuery`
- [x] 3.2 `web-client/src/api/normalize.js`：新增 `sessionHostView`、入口角色/技术/状态/父级标签纯函数；`hostView` 增加 `entry`/`entryAddr`/横向摘要字段。验证：`npm run test -- normalize`
- [x] 3.3 `web-client/src/views/host/index.vue`：会话树/平铺切换、树表、直连/内网角色徽标、父级跳转、入口筛选、直连/内网/最大深度统计、截断自动回退、空态与响应式。验证：`npm run lint && npm run test`
- [x] 3.4 e2e：新增会话树夹具与断言（直连根、内网子级、父级跳转、入口筛选、平铺切换）。验证：`npm run test:e2e -- hosts.spec.js`

## 4. 前端网络拓扑

- [x] 4.1 `web-client/src/api/normalize.js`：`buildTopologyOption(graph, focus)` 计算分层树坐标、节点形状/颜色/富文本标签、边标签与方向、聚焦淡化；新增角色/技术标签纯函数。验证：`npm run test -- normalize`
- [x] 4.2 `web-client/src/components/TopologyGraph.vue`：全部/仅直连/仅内网聚焦开关、直连/内网/最大深度统计、新图例、空态与降级提示；保留监听器过滤、刷新、自动刷新与点击跳转。验证：`npm run lint && npm run test`
- [x] 4.3 e2e：拓扑夹具增加内网节点与目标伪节点，断言新图例、统计与聚焦控件存在。验证：`npm run test:e2e -- topology.spec.js`

## 5. 主机详情入口横幅

- [x] 5.1 `web-client/src/views/host/detail.vue`：叶子主机顶部显示入口横幅（父级/根/深度/传输/方向/技术/状态）与父级详情跳转；基本信息补充入口方式。验证：`npm run lint && npm run test`，实机打开叶子详情截图
- [x] 5.2 e2e：叶子详情夹具断言横幅与父级跳转。验证：`npm run test:e2e -- hosts.spec.js`

## 6. 文档

- [x] 6.1 更新 `CLAUDE.md` 的 `#/host` 数据源与网络拓扑说明（会话树接口、平铺回退、拓扑角色区分）。验证：人工核对
- [x] 6.2 写 `docs/verification-2026-11-28-lateral-session-views.md`：接口断言、前端断言、实机截图、门禁结果与遗留问题。验证：文档中的命令可复跑
- [x] 6.3 `openspec validate --all` 通过。验证：命令输出

## 7. 验证与收尾

- [x] 7.1 后端门禁：`go build ./internal/master/...`、`go vet ./internal/master/... ./pkg/...`、`go test ./internal/master/... ./pkg/...`。验证：master/api/deploy/mcp/termrelay/webui 全绿；`registry` 的 Locate 离线用例与 `pkg/model` 的 WAL 清理用例为本机既有 flake（干净 HEAD 同样复现，见验收记录）
- [x] 7.2 前端门禁：`npm run lint`、`npm run test`、`npm run test:e2e`。验证：命令全绿
- [x] 7.3 真实环境：在测试 C2（192.168.178.155）上验证叶子主机（父级 dev-PC + 两台内网主机）在会话树与拓扑中的呈现，截图存档。验证：`docs/verification-2026-11-28-lateral-session-views.md`
- [x] 7.4 归档变更：`openspec archive` 合并 delta，确认基线规格与实现一致。验证：`openspec validate --all`（39 passed, 0 failed）
