# Tasks

## 1. 协议面（proto）

- [x] 1.1 `pkg/proto/httpworker.proto`：在 `HttpWorkerService` 增加 `ListHostsPaged(ListHostsReq) returns (ListHostsRsp)`，并新增消息 `ListHostsReq { int64 limit = 1; int64 offset = 2; string keyword = 3; string status = 4; }` 与 `ListHostsRsp { repeated HostInfoMsg hosts = 1; int64 total = 2; int64 all = 3; int64 online = 4; int64 offline = 5; }`；注释写明各字段口径（`total`=关键字+状态命中数、`all`=关键字过滤总数、`online`/`offline`=关键字过滤后的在线/离线数）（验证：`grep -n "ListHostsPaged" pkg/proto/httpworker.proto` 可见方法与两条消息）
- [x] 1.2 运行 `pkg/proto/protogen.sh` 重新生成 `httpworker.pb.go` 与 `httpworker_grpc.pb.go`（验证：`go build ./...` 通过且 `httpworker_grpc.pb.go` 中出现 `ListHostsPaged` 客户端与服务端方法）
- [x] 1.3 核对后门协议面未受影响：确认 `pkg/routes/layout.go`、四棵 Beacons 模板树 `internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}` 与 C stager 源码树本次**无需改动**，在交付说明里写明理由（管理面 RPC 不涉及 `API[6]`/`RAPI[7]`/任务类型/token 位置）（验证：`git diff --stat` 显示 Beacons 模板树与 `pkg/routes` 无改动）

## 2. http_bind_worker 侧：分页列举主机

- [x] 2.1 `internal/httpworker/rpcserver/server.go`：实现 `ListHostsPaged`——轻量扫描只取 `id`/`alive_time`/`sleep_time`/`jitter_percent`（`alive_time desc` 排序），逐行复用现成 `hostOnline` 判在线；关键字在 SQL 侧用 `LIKE` 过滤 `local_ip`/`remote_ip`/`hostname`/`username`/`remark`；状态过滤在 Go 侧按 `hostOnline` 结果做；统计出 `total`/`all`/`online`/`offline`；切片 `[offset, offset+limit)` 后只对当页主机取完整行并走 `toProto`（验证：`internal/httpworker/rpcserver` 单测覆盖「分页只返回当页」「关键字过滤」「状态过滤」「统计口径」四类）
- [x] 2.2 `internal/httpworker/rpcserver/server.go`：`limit` 缺省 20、上限 200；`offset < 0` 归零；`status` 只认 `online`/`offline`，其余值按不过滤处理（验证：单测断言超大 `limit` 被截断到 200、非法 `status` 不报错）

## 3. master 侧：分页转发与降级

- [x] 3.1 `internal/master/api/host.go`：`collectHosts` 改签名接收分页与过滤参数，优先调用 `ListHostsPaged`（经 `Registry.CallHttpOptional`）；旧节点回 `UNIMPLEMENTED` 时降级为 `ListHosts` 全量 + master 侧本地关键字/状态过滤与切片，状态过滤 MUST 用节点返回的 `online` 布尔值（验证：单测用假节点返回 `UNIMPLEMENTED`，断言降级后返回页大小、总数与统计口径与新节点一致）
- [x] 3.2 `internal/master/api/host.go`：`UNIMPLEMENTED` MUST NOT 污染节点台账离线原因——按 `rpc-contract`「可选能力探测不污染节点离线原因」，确认该路径不把错误写进台账 `last_error`（验证：单测断言台账 `last_error` 未被该错误覆盖）
- [x] 3.3 `internal/master/api/host.go`：`/c2/gethostinfo` 解析 `page`/`page_size`/`keyword`/`status`，`data` 仍为主机数组，并追加 `total`/`all`/`online`/`offline`/`page`/`page_size` 顶层字段（验证：单测断言 `data` 为数组且新字段存在）
- [x] 3.4 `pkg/config/config.go`：master 配置新增 `master.rpc_timeout_seconds`（缺省 30 秒）；`internal/master/api/host.go` 的主机列表链路改用该超时，取代硬编码的 8 秒（验证：单测断言缺省为 30 秒、显式配置生效）
- [x] 3.5 `internal/master/api/mcp_tools_host.go`：`host.list` 增加可选 `page`/`page_size`/`keyword`/`status` 参数并透出 `total`/`all`/`online`/`offline`/`page`/`page_size` 字段（验证：`go test ./internal/master/api/ -run TestMcp` 全绿）

## 4. 前端：主机列表改服务端分页

- [x] 4.1 `web-client/src/api/hosts.js`：`listHostsPage(workerName, params)` 带 `page`/`page_size`/`keyword`/`status` 查询参数，返回 `{items, total, all, online, offline, page, pageSize}`；另提供 `listAllHosts(workerName)` 按页翻到底，给下拉选主机这类需要完整集合的场景（原先只有 `listHosts`，现拆成两个以免调用方误用）。（验证：`node --test web-client/src/api/__tests__/*.test.js` 全绿）
- [x] 4.2 `web-client/src/views/host/index.vue`：表格数据源改为服务端返回的当页数据；分页器总数取服务端 `total`；统计条取服务端 `all`/`online`/`offline`；关键字输入去抖后按 `page=1` 重新请求；状态筛选按 `page=1` 重新请求；翻页与改页大小只重新请求、不重置页码（验证：真机打开主机管理页，翻页/搜索/切状态各触发一次带对应参数的请求，表格行数等于页大小）
- [x] 4.3 `web-client/src/views/host/index.vue`：删除前端本地的 `filtered`/`paged` 过滤切片逻辑，`all` 状态改为只保留当页数据（验证：`grep -n "paged\|filtered" web-client/src/views/host/index.vue` 无残留；DOM 断言表格行数 = 当前页条数）

## 5. 文档

- [x] 5.1 `docs/rpc-spec.md` §3.1：在 `HttpWorkerService` 方法表新增 `ListHostsPaged` 行，补一段分页/过滤语义、统计口径与旧节点降级规则（`UNIMPLEMENTED` → master 本地分页，不写台账离线原因）（验证：`grep -n "ListHostsPaged" docs/rpc-spec.md` 命中方法行与语义段）
- [x] 5.2 `CLAUDE.md`：Web UI 主机管理一行补「服务端分页」，配置段补 `master.rpc_timeout_seconds`（验证：通读改动段落，表述与 `docs/rpc-spec.md` 一致）

## 6. 集成验证

- [x] 6.1 `go build ./...`、`gofmt -l internal pkg`、`go test ./internal/... ./pkg/...` 全绿；`cd web-client && npm run build` 通过、`npm test` 全绿；`openspec validate --all` 通过（不得新增失败）（验证：各命令输出）
- [x] 6.2 真机验证（`/tmp/xt-run` 六节点）：造出 30 台以上主机后打开主机管理页，确认请求带 `page`/`page_size`、表格只渲染当页、翻页与搜索结果正确、统计条数字与节点实际台数一致（验证：无头 Chrome + CDP 的 DOM 断言脚本 `/tmp/xt-run/dom-hostpage.js`：36 台主机 → 首屏请求 `page=1&page_size=10`、表格渲染 10 行、分页器「共 36 条」、统计条「36 台主机 / 1 在线 / 35 离线」、翻页请求 `page=2`、搜索请求带 `keyword=web-07` 且结果 1 行、状态筛选请求带 `status=offline`）
- [x] 6.3 降级验证：把监听器节点换成未实现新方法的旧版本，确认列表仍可用（master 本地分页）、节点台账离线原因不被 `UNIMPLEMENTED` 污染（验证：起一个只实现 `GetStatus` + `ListHosts` 的假旧节点并入台账 → `page=1&page_size=5` 返回 5 行 / `total=12`，`page=3` 返回 2 行，关键字与状态过滤口径与新节点一致，台账 `last_error` 为空）

## Workflow follow-up

- 人工评审通过后按 `/opsx:archive host-list-pagination` 归档：delta 合并回 `openspec/specs/rpc-contract/` 与 `openspec/specs/console-webui/`。
