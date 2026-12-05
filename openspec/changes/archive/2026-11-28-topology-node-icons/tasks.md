# Tasks

## 1. 图标生成（前端纯函数）

- [x] 1.1 `web-client/src/api/normalize.js`：新增拓扑图标常量与纯函数——角色调色板（direct/lateral/orphan/target/offline）、角色容器（圆角矩形/圆/虚线圆/虚线菱形）、角色字形（显示器/服务器机架/虚线模块机架/准星）、状态角标锚点；导出 `topologyIconSvg(role, { online })`（整张 SVG 文本）与 `topologyIconSymbol(role, { online })`（`image://data:image/svg+xml;base64,...`）。验证：`npm run test` 新增用例断言四类角色图标 SVG 各自包含预期容器形状与字形元素、离线图标轮廓与在线一致仅配色不同
- [x] 1.2 `web-client/src/api/normalize.js`：`buildTopologyOption` 的节点改用图标 symbol（尺寸 58，目标菱形 62）、`itemStyle` 只保留角色色与 `opacity`（聚焦淡化），标签位置与富文本徽标保持不变；`active` 边加同色 `shadowBlur` 辉光。验证：单测断言节点 `symbol` 以 `image://` 开头、聚焦淡化 `opacity` 仍为 0.32、活跃边带辉光

## 2. 图例与提示条

- [x] 2.1 `web-client/src/components/TopologyGraph.vue`：底部图例与顶部「形状即角色」提示条改用 `topologyIconSvg` 的真实图标缩略（CSS 方块类移除），提示语改为「图标即角色」。验证：组件测试断言图例条目文本存在且含内联 `<svg>`；`npm run lint` 通过

## 3. 门禁与文档

- [x] 3.1 `web-client/src/components/__tests__/TopologyGraph.spec.js` 旧的形状断言改为图标断言；`web-client/src/api/__tests__/normalize.test.js` 补图标纯函数用例；`web-client/e2e/topology.spec.js` 补图例图标可见断言。验证：`cd web-client && npm run lint && npm run test` 全绿（191 用例）
- [x] 3.2 无头浏览器实机渲染自检：用 Playwright 驱动构建后的控制台，打开主机管理「网络拓扑」Tab 并截图，确认直连/内网/孤儿/投递目标/离线五类图标成型、标签不压图、图例与提示条用同一套图标。验证：截图人工复核
- [x] 3.3 CLAUDE.md「网络拓扑」条目同步图标构成与图例口径。验证：与实现逐项比对
- [x] 3.4 `openspec validate --all` 通过；tasks 逐项勾选后归档（`openspec archive 2026-11-28-topology-node-icons -y`）。验证：归档后 grep 基线规格确认新场景已落位

## Workflow follow-up

- 实机验证：本机为 Linux，已完成无头浏览器渲染自检与全量 e2e（33 用例通过）；Windows 实机与真实监听器数据不在本次范围内（纯前端呈现层改动，不涉及协议与后端）。
