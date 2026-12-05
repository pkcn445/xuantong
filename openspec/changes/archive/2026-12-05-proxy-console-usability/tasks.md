# Tasks

## 1. master：探测路由与换票地址（阶段 A）

- [x] 1.1 在 `internal/master/console.go` 的 `c2` 分组注册 `permPost(c2, "/proxy/probe", api.PermProxyView, h, h.ProxyForwardProbe)`。验证：`go build ./... && go test ./internal/master/ -run TestConsoleRoutesCarrySessionMiddleware -count=1` 通过，且 `grep -c 'permPost(' internal/master/console.go` 为 127。
- [x] 1.2 在 `internal/master/api/proxy.go` 新增 `proxyClientKeyAuthURL(w *model.Worker, forwardID string) string`（由 `workersdk.ParseProxyMeta(w.MetaJSON)` 的 `PublicAddr` 与 `RoutePath` 组装 `http(s)://<public_addr>/<route_path>/auth?forward_id=<id>`，scheme 归一，任一缺失返回空串），并在 `ProxyForwardCreate` 的响应里加 `client_key_auth_url`。验证：新增 `TestProxyClientKeyAuthURL` 覆盖 `ws://`、`wss://`、无 scheme、字段缺失四种输入，`go test ./internal/master/api/ -run 'TestProxyClientKeyAuthURL|TestProxyCreateReturnsClientKey' -count=1` 通过。
- [x] 1.3 在 `internal/master/api/proxy_clientkey.go` 的响应里加 `client_key_auth_url`（复用 1.2 的函数）。验证：`go test ./internal/master/api/ -run 'TestProxyClientKey' -count=1` 通过，且断言响应与审计内容不含 `client_key` 本体。

## 2. 前端：连接方式与连通性测试（阶段 A）

- [x] 2.1 新增 `web-client/src/views/proxy/connect.js` 纯函数：`socks5Usage`、`fixedUsage`（输入 `{forwardId, clientKey, accessAddr, authUrl}`，输出命令与票据说明文案）与 `diagnoseForward`（输入 `{forward, host, taskLog, workerOnline}`，输出 `{conclusion, checks, actions}`）。验证：新增 `web-client/src/views/proxy/__tests__/connect.spec.js` 覆盖两类命令、换票地址为空、票据说明必含「60 秒 / 一次 / 同源 IP」，`cd web-client && npx vitest run src/views/proxy/__tests__/connect.spec.js` 通过。
- [x] 2.2 在 `web-client/src/api/proxy.js` 让 `createProxyForward` 与 `getProxyClientKey` 归一返回 `clientKeyAuthUrl`，并新增 `probeProxyForward(worker, forwardId, target)` 调用 `/c2/proxy/probe`。验证：`cd web-client && npm run lint && npm run test` 通过。
- [x] 2.3 新增 `web-client/src/views/proxy/ConnectionPanel.vue`：访问地址、转发标识、凭据、可复制命令、票据说明、「测试连通」按钮与结果、转发状态实时显示；凭据只在组件内存，关闭即清空。验证：新增 `ConnectionPanel.spec.js` 断言渲染命令含真实换票地址、关闭后凭据为空、`localStorage`/`sessionStorage` 无写入，`npx vitest run src/views/proxy/__tests__/ConnectionPanel.spec.js` 通过。
- [x] 2.4 在 `web-client/src/views/proxy/index.vue` 接入面板：创建成功后自动打开；行操作「连接方式」先调取回接口再打开；「测试连通」仅 `mode=socks5` 启用，`mode=port` 置灰并提示需升级代理节点。验证：改写 `ProxyManage.spec.js` 覆盖创建后展示、行操作取回、置灰三例，`npm run lint && npm run test` 通过。

## 3. 前端：场景化新建与主机选择（阶段 A）

- [x] 3.1 新增 `web-client/src/views/proxy/HostPicker.vue` 与 `web-client/src/api/hostGroups.js` 的 `listOnlineHostsAllListeners()`（独立模块，便于 mock 底层 `listAllHosts` 覆盖真实聚合逻辑）：对在线监听器并行调 `listAllHosts`、按监听器分组、只保留在线主机、附 `caps` 与内网叶子标记，单个监听器失败时该组标记「读取失败」。验证：新增 `HostPicker.spec.js` 覆盖分组、失败降级、离线主机不出现，`npx vitest run src/views/proxy/__tests__/HostPicker.spec.js` 通过。
- [x] 3.2 把 `index.vue` 的新建弹窗改为四个场景入口（进入主机内网 / 访问指定服务 / 代理节点直出 / 多节点级联）：主机一次选择、能力不满足置灰并给原因、内网叶子标注经父级中继、端口自动推荐与失焦校验保留、高级项可覆盖出口与传输方式、底部显示最终生效的 `mode`/`exit_mode`。验证：改写 `ProxyManage.spec.js` 断言每个场景提交的 `mode`/`exit_mode`/必填校验与现状一致，`npm run lint && npm run test` 通过。
- [x] 3.3 在 `index.vue` 增加行操作「复制为新代理」：以该行的主机、目标与模式预填新建弹窗。验证：`ProxyManage.spec.js` 覆盖预填与提交，`npm run test` 通过。

## 4. 前端：列表聚合、状态解释与诊断（阶段 A）

- [x] 4.1 `index.vue` 列表支持「全部代理节点」：对每个代理节点并行调 `listProxyForwards` 并按 `worker` 合并，单节点失败按节点名提示且不清空其余节点。验证：`ProxyManage.spec.js` 覆盖两节点合并与单节点失败，`npm run test` 通过。
- [x] 4.2 `index.vue` 列收敛为「状态 / 访问入口 / 通向 / 主机 / 流量 / 备注 / 操作」，创建时间、最近错误与转发标识移入行内详情，主机单元格可跳主机详情，窄屏沿用既有 `tableKey` 重建。验证：`ProxyManage.spec.js` 覆盖列渲染与跳转，`npm run lint && npm run test` 通过。
- [x] 4.3 `index.vue` 增加状态白话解释气泡与「诊断」抽屉（用 2.1 的 `diagnoseForward` 组合 `getHost`、`getTaskLog` 中最近一条 `0xB5`、行状态与节点在线）。验证：`ProxyManage.spec.js` 覆盖主机离线、后门回报失败、已下发无结果、缺数据四类输出，并断言未调用任何写接口，`npm run test` 通过。
- [x] 4.4 `index.vue` 增加静默自动刷新（页面可见且无弹窗时 5 秒；聚合且节点数超过 5 时 10 秒）与三类空状态（无代理节点 / 无转发 / 筛选无结果）。验证：`ProxyManage.spec.js` 用假定时器覆盖可见性切换与弹窗暂停，`npm run test` 通过。
- [x] 4.5 `index.vue` 工具条增加「高级」下拉收纳「节点级联」，`web-client/src/components/ProxyLinkDialog.vue` 标题与文案改为「节点级联」（本节点 / 上游节点）。验证：`ProxyLinkDialog.spec.js` 与 `ProxyManage.spec.js` 通过。

## 5. 前端：拓扑编排向导（阶段 A）

- [x] 5.1 `web-client/src/views/proxy/ProxyTopPanel.vue` 左栏改为操作面板：代理节点选择、待建主机勾选清单（搜索 / 全选）、连通性验证表单（源主机 → 目标主机:端口，默认端口按平台）、开始建立；勾选与表单写入同一份本地图并复用既有去重。验证：改写 `ProxyTopPanel.spec.js` 覆盖勾选生成计划节点、表单生成计划边、重复去重、未选单个节点时禁用，`npm run lint && npm run test` 通过。
- [x] 5.2 `ProxyTopPanel.vue` 文案白话化（待建主机 / 连通性验证 / 开始建立 / 撤销本次改动）、移除工具条里的「互联通道」按钮、执行期锁定覆盖勾选与表单。验证：`ProxyTopPanel.spec.js` 覆盖锁定与按钮调用参数不变，`npm run test` 通过。
- [x] 5.3 `web-client/src/views/proxy/ProxyTopGraph.vue` 更新空图引导文案并保留拖入 / 拖线 / 删除作为高级编辑。验证：`ProxyTopGraph.spec.js` 与 `proxyTopNormalize.spec.js` 通过。

## 6. 前端：主机详情入口与 e2e（阶段 A）

- [x] 6.1 `web-client/src/views/host/detail.vue` 顶部工具条加「建立代理」（仅 `proxy:danger` 展示），跳转 `/proxy?host=<id>&create=1`；`index.vue` 在 `created` 读取 query、预选主机与「进入主机内网」场景后 `router.replace` 清掉 query，主机离线时提示并允许改选。验证：新增/改写对应单测覆盖无权限不展示、预选、离线提示，`npm run lint && npm run test` 通过。
- [x] 6.2 新增 `web-client/e2e/proxy.spec.js`（`page.route` 拦截 `/api/v1/**`）：列表聚合与筛选、场景化新建、连接方式面板。验证：`cd web-client && npm run build && npm run test:e2e` 通过。

## 7. 阶段 B：proxy_worker 固定目标转发探测

- [x] 7.1 `internal/proxyworker/forward/manager.go`：`Forward` 增加探测观察者的登记与移除（按探测连接索引），不动 `pendingClient` 的 `ready` / `fail` 语义。验证：`go test ./internal/proxyworker/forward/ -run 'TestProbe' -count=1` 通过。
- [x] 7.2 `manager.go` 的 `handleExternal`、`data.go` 的 `handleData`、`socks5.go` 的 `handleFixedDirect` 在配对成功或失败时通知观察者。验证：新增单测覆盖后门配对成功、`error` 帧、等待超时、无控制连接、`worker`/`upstream` 拨号成功与失败六种结果，`go test ./internal/proxyworker/forward/ -count=1` 通过。
- [x] 7.3 `internal/proxyworker/forward/probe.go`：`ProbeForwardTarget` 支持 `mode=port`（为自身回连地址签发票据、连接本机监听口、等待通知或超时），不改转发记录与状态。验证：新增单测断言自签票据只被探测连接消费、探测前后转发状态与记录不变、应答不含凭据，`go test ./internal/proxyworker/forward/ -count=1` 通过。
- [x] 7.4 前端放开 `mode=port` 的「测试连通」按钮，并在节点返回「不是 SOCKS5 转发」时追加「需升级代理节点」提示。验证：`ProxyManage.spec.js` 与 `ConnectionPanel.spec.js` 通过。

## 8. 契约与文档同步

- [x] 8.1 阶段 B：把 `sdk/spec/` 中 ProxyWorkerService 的 `ProbeForwardTarget` 规范改为支持固定目标转发，并在 `sdk/CHANGELOG.md` 记一条。验证：`cd sdk && make spec && make check` 通过，且 `git diff --stat sdk/spec/rpc-manifest.json` 为空（proto 未改）。
- [x] 8.2 阶段 B：同步 `docs/rpc-spec.md` 与 `sdk/docs/rpc-spec.md` 中该方法的语义。验证：两份文档对应章节一致（`diff` 无差异）。
- [x] 8.3 确认 `sdk/proto/*.proto` 与 Beacons 模板无需改动。验证：`git status --short sdk/proto internal/httpworker/builder/beacons` 无输出。
- [x] 8.4 同步 `CLAUDE.md`（代理管理页描述、`permPost` 受保护路由数 126 → 127）与 `docs/mcp-tools.md`（补 `/c2/proxy/probe` → `proxy.forward.probe` 的路由映射行）。验证：`grep -c 'permPost(' internal/master/console.go` 与 `CLAUDE.md` 中的数字一致，映射表含该行。

## 9. 联调与实机验证

- [x] 9.1 本机联调：`/tmp/xt-run` 起六节点 + Vite dev + 无头 Chrome 走一遍列表聚合、场景化新建、连接方式、诊断、拓扑编排。验证：桌面与窄屏截图，量行间空洞与列错位（`scrollWidth > clientWidth` 为零），无控制台报错。
- [x] 9.2 实机（kali `172.16.234.132` + win7 `172.16.234.134`）：上线 Windows / Linux 后门，用「进入主机内网」建 SOCKS5 转发并按面板命令 `curl --socks5-hostname` 访问内网目标；用「访问指定服务」建固定目标转发，按面板换票命令换票后连接；两条链路各点一次「测试连通」。验证：状态由「等待主机接入」转「转发中」、面板命令可直接复制执行、探测返回时延或可读原因。
- [x] 9.3 收尾：`openspec validate --all` 通过（strict 模式下既有基线失败不计），本文件任务逐项勾选。

## Workflow follow-up

- 评审通过并完成全部任务后归档：`openspec archive proxy-console-usability -y`，归档后 grep 基线确认旧标识已替换。
