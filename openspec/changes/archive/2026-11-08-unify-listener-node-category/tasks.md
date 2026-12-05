# Tasks

## 1. 前端类别映射与节点管理

- [x] 1.1 在 `web-client/src/utils/format.js` 增加 `WORKER_CATEGORY`（listener 含 http/nc、terminal 含 pty、file 含 file），并把 `WORKER_TYPE.nc` 的 label/short/color 调整为与 http 一致的监听器节点；验证：`cd web-client && npm run build` 通过，且代码评审确认 nc 不再映射到独立类型。
- [x] 1.2 修改 `web-client/src/views/worker/index.vue`：概览统计按类别求和（监听器 = http + nc），类型筛选值改为类别并让 listener 同时匹配 http/nc，列表与详情标签使用监听器节点；验证：构建后添加 http 与 nc 节点，筛选“监听器节点”时两者同时出现，概览三类之和等于节点总数。
- [x] 1.3 修改 `web-client/src/views/dashboard/index.vue`：Worker 节点统计卡与类型分布图按 listener/terminal/file 三类汇总，nc 计入监听器；验证：构建后仪表盘类型分布只显示三类，监听器数量等于 http 节点数与 nc 节点数之和。

## 2. NC 专属场景与选择器文案

- [x] 2.1 调整 `web-client/src/views/host/index.vue`、`web-client/src/views/host/NcHostPanel.vue`、`web-client/src/components/NcTerminalDialog.vue` 的文案为“监听器节点（nc）”等协议限定表述，保留 NC 反弹主机视图与 nc 节点筛选；验证：构建后 NC 反弹主机 Tab 仍只列出 nc 节点，下拉标签不再出现独立分类的“NC 监听器节点”。
- [x] 2.2 在 `web-client/src/store/index.js` 为 `listeners` / `ncNodes` 补注释，明确 `listeners` 仅指 http 监听器（后门编译与受控主机视图使用），UI 的“监听器节点”类别由 `WORKER_CATEGORY` 表达；验证：代码评审确认能力选择仍按协议 kind 过滤，未被类别映射替换。

## 3. 文档口径同步

- [x] 3.1 更新 `CLAUDE.md` 的节点类型映射说明：http 与 nc 均呈现为监听器节点，pty 为终端节点，file 为文件节点，协议用规范标识区分；验证：`grep -n "NC 监听器节点" CLAUDE.md` 不再命中分类口径，通读映射段落语义一致。
- [x] 3.2 更新 `README.md` 的内置节点类型说明，把 nc 描述为监听器节点（裸 TCP 反弹）而非第四类；验证：`grep -n "节点类型" README.md` 后的分类描述为三类。
- [x] 3.3 更新 `docs/deployment.md` 与 `build/README.md` 的节点角色表述，把“NC 监听器（nc）”改为“监听器（nc，裸 TCP 反弹）”等协议限定表述；验证：`grep -n "NC 监听器" docs/deployment.md build/README.md` 不再出现独立分类措辞。
- [x] 3.4 复核 `docs/rpc-spec.md` 与 `openspec/specs/worker-registry/spec.md` 中的“nc 监听器节点”仅作为协议/服务标识使用，不涉及 UI 分类；验证：通读相关段落，确认无需改动（若有分类口径则一并修正）。

## 4. 集成验证与收尾

- [x] 4.1 运行 `cd web-client && npm run build`，确认 Vite 构建通过且无新增告警；验证：命令退出码为 0，产物生成于 `web-client/dist`。
- [x] 4.2 启动前端与后端，冒烟节点管理与仪表盘：同时添加 http、nc、pty、file 节点后，节点页筛选“监听器节点”同时命中 http/nc，仪表盘显示三类且监听器计数为两者之和；验证：页面观察结果与节点总数一致。
- [x] 4.3 运行 `openspec validate --all`，确认 delta 合法；验证：命令退出码为 0。
- [x] 4.4 全仓复核 `grep -rn "NC 监听器节点" --include="*.vue" --include="*.js" web-client/src` 无输出，且剩余文档中的相关表述均为协议限定而非独立类别；验证：命令输出为空或仅为 `docs/rpc-spec.md` 等服务标识上下文。

## Workflow follow-up

- 提案与 delta 经人工评审后，再执行 `/opsx:apply unify-listener-node-category`。
- 实施完成、tasks 逐项勾选后执行 `/opsx:archive unify-listener-node-category`。
