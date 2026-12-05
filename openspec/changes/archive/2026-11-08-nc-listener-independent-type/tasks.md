# Tasks

## 1. 前置与类别映射

- [x] 1.1 确认基线并处理进行中变更的重叠：主规格当前为「节点管理按台账展示三类节点」，本变更直接 REMOVE 三类并 ADD 五类；同时移除 `add-proxy-forward-worker` console-webui delta 中过时的节点类型/仪表盘改动。验证：`openspec validate --all` 通过，代理变更仍可独立归档。
- [x] 1.2 `web-client/src/utils/format.js`：五类展示名称固定为「监听器节点」（`kind=http`）、「NC 节点」（`kind=nc`）、「终端节点」（`kind=pty`）、「文件管理节点」（`kind=file`）、「代理节点」（`kind=proxy`）；`WORKER_CATEGORY` 键为 `listener` / `nc` / `terminal` / `file` / `proxy`，`listener.kinds` 只含 `http`。验证：新增/更新 `web-client/src/api/__tests__/format.test.js`，断言五类键、`workerCategoryKey('http')==='listener'`、`workerCategoryKey('nc')==='nc'`、`file` 标签为「文件管理节点」、未知 kind 返回空串，`npm test` 通过。
- [x] 1.3 `web-client/src/store/index.js`：更新 `ncNodes` 与 `listeners` 的注释，移除「UI 的监听器节点类别还包含 nc」的旧说明；getter 过滤逻辑不变。验证：`grep -n "还包含 nc\|同属" web-client/src/store/index.js` 无结果，`npm run build` 通过。

## 2. 节点管理页

- [x] 2.1 `web-client/src/views/worker/index.vue`：`calcStat` 的 `byCategory` 改为 `{ listener, nc, terminal, file, proxy }`；节点总数卡副标题展示监听器、NC、终端、文件管理、代理；类型筛选与标签继续由 `WORKER_CATEGORY`/`WORKER_TYPE` 派生，确认选择「监听器节点」只命中 `kind=http`、选择「NC 节点」只命中 `kind=nc`。验证：`npm run build` 通过；浏览器用至少一个 `kind=http` 与一个 `kind=nc` 节点检查统计卡、筛选与标签。
- [x] 2.2 `web-client/src/views/worker/index.vue` 详情区：确认 `kind==='nc'` 区块展示反弹监听端口与终端端点，`kind==='http'` 区块展示主机与任务；两者不再共用类别文案。验证：浏览器分别打开 http 与 nc 节点详情，字段与标签正确。

## 3. 仪表盘

- [x] 3.1 `web-client/src/views/dashboard/index.vue`：`workerByCategory` 改为 `{ listener, nc, terminal, file, proxy }`（`listener` 取 `byKind.http`），`typeStats` 为五类分别计数；为 NC 分配独立颜色（紫色 `#a78bfa`）与图标；节点统计卡副标题同步展示五类名称。验证：`npm run build` 通过；浏览器检查类型分布饼图与列表出现五项，监听器与 NC 数量分别与节点管理一致。

## 4. 文档

- [x] 4.1 `CLAUDE.md`：把「节点类型按真实台账映射并归为四类展示：`http` 与 `nc` → 监听器节点」改为五类口径（监听器节点 / NC 节点 / 终端节点 / 文件管理节点 / 代理节点），删除「不把 nc 单列」的表述。验证：`grep -n "四类展示\|不把 .nc. 单列" CLAUDE.md` 无结果，`grep -n "监听器节点\|NC 节点\|文件管理节点" CLAUDE.md` 能看到五类名称。
- [x] 4.2 `docs/deployment.md`：节点管理验收描述由「四类节点（监听器 http/nc、终端 pty、文件 file、代理 proxy）」改为五类（监听器 http、NC 节点 nc、终端 pty、文件管理 file、代理 proxy）。验证：`grep -n "四类节点" docs/deployment.md` 无结果，五类名称齐全。
- [x] 4.3 `README.md` 与 `build/README.md`：节点类型表按五类命名并对齐顺序（监听器、NC、终端、文件管理、代理），补齐代理节点行。验证：`grep -n "文件节点\|监听器（nc" README.md build/README.md` 无结果。

## 5. 集成验证

- [x] 5.1 前端回归：`cd web-client && npm test && npm run build`，确认测试与构建均通过，`web-client/dist/index.html` 生成。
- [x] 5.2 手工联调：启动 master 与至少一个 http_bind_worker、一个 nc_worker、一个 proxy_worker，在节点管理检查五类统计/筛选/详情，在仪表盘检查类型分布五项；确认主机管理「受控主机」仍只列 http 节点、「NC 反弹主机」仍只列 nc 节点。
- [x] 5.3 规格校验：`openspec validate --all` 通过；`openspec show nc-listener-independent-type` 的 delta 包含五类统计与 HTTP/NC 独立筛选场景。

## Workflow follow-up

- 在 `add-proxy-forward-worker` 归档后，按评审意见执行本变更。
- 归档后复查 `openspec/specs/console-webui/spec.md`，确认旧的「三类/四类节点」requirement 已被五类版本替换。
