# Tasks

## 1. OpenSpec 提案

- [x] 1.1 提案工件齐备：`proposal.md` / `design.md` / `specs/console-webui/spec.md` / `tasks.md` / `.openspec.yaml`。验证：`openspec validate 2026-11-30-topology-3d-node-icons` 通过
- [x] 1.2 delta 覆盖既有 requirement「主机管理提供网络拓扑视图」：形状约定段改为「立体轮廓」段，场景「直连与内网可辨」「节点图标表达角色与状态」同步改写，其余场景原样保留。验证：`openspec show 2026-11-30-topology-3d-node-icons` 中 MODIFIED requirement 完整（含全部 11 个场景）

## 2. 等距图元库与配色数学（`web-client/src/api/normalize.js`）

- [x] 2.1 新增 `mixHex()` 颜色混合、`isoBox()` 等距盒图元（X 轴 `(w, w/2)`、Y 轴 `(-d, d/2)`、Z 轴 `(0,-h)`，返回顶面 / 左前大面 / 右前窄面三个面的点数组）、`facePoint()` / `faceQuad()` 面上参数化（u 沿 X、v 沿 Z）、`scalePoly()` 同心缩放、`isoDisc()` 等距圆柱。验证：`npm run test` 通过；用 Playwright 把四类实体渲染成 PNG 预览逐张核对造型
- [x] 2.2 定义角色基色到各面配色的派生规则（顶面亮→基色渐变 / 左前正面 / 右前侧面 / 轮廓高光 / 发光件 / 凹槽 / 接地投影），离线态基色整体换成 `#5f6f85` 而几何不变。验证：单测断言离线图标与在线图标的实体几何逐字相同、仅配色不同

## 3. 四类 3D 角色实体与 3D 状态角标

- [x] 3.1 `direct` 直连 = 等距显示器：接地投影 + 底座 + 立柱 + 屏幕板 + 发光屏幕面 + 反光条。验证：单测断言含三面结构、发光面与反光条
- [x] 3.2 `lateral` 内网 = 等距服务器机柜：柜体 + 顶面散热凹槽 + **三层**模块槽 + 每层一颗模块指示灯。验证：单测断言模块槽数量为 3 且存在指示灯
- [x] 3.3 `orphan` 孤儿 = 顶层模块悬浮的机柜：模块整块上移、虚线描边、与柜顶留出可见空隙、柜顶留虚线空槽、空隙里一段断链虚线。验证：单测断言悬浮模块、断链虚线与空槽三者俱在
- [x] 3.4 `target` 投递目标 = 等距靶盘：扁圆柱 + 两圈实线同心环 + 四向刻度 + 中心立针与针头球；**最外圈保留虚线描边**（满足规格「目标伪节点 MUST 使用独立形状与虚线边框」）。验证：单测断言最外圈为虚线描边且存在立针
- [x] 3.5 状态角标 3D 化并补齐三态：角标**按角色分锚点**（显示器 / 机柜 / 孤儿 `(39,11)`、靶盘 `(40,13)`）；在线 = 高光小球 + 柔光晕，待接入 = 实心球 + 虚线外环，离线 = 空心虚线玻璃圈；三态共用同一套几何，只换 paint。验证：单测断言三态角标几何签名逐字相同、离线含虚线玻璃圈、待接入含虚线外环
- [x] 3.6 `topologyIconSvg(role, { online, state })` 改为按角色构造器分派（构造器返回 `{ focus, body }`）；实体组按 `translate(24 - fx*k, 24 - fy*k) scale(k)` 放大并对齐画布中心（`k`：显示器 / 机柜 / 孤儿 1.3、靶盘 1.15）；渐变 id 按「角色 + 状态」确定性命名 `vt3d-{role}-{on|off|pending}-*`；`topologyIconSvg` / `topologyIconSymbol` / `topologyIconDataUri` 的对外签名与返回形态不变。验证：单测断言 SVG 输出为纯 ASCII、同角色同态两次调用结果完全一致、渐变 id 按角色+态唯一

## 4. 接入点

- [x] 4.1 `buildTopologyOption` 的节点 symbol 改用 3D 图标并显式传角标状态（离线 `off`、投递目标 `pending`、其余 `on`），尺寸维持 58 / 62；标签、聚焦淡化、边样式不动。验证：单测断言节点 `symbol` 仍以 `image://` 开头、聚焦淡化 `opacity` 仍为 0.32
- [x] 4.2 `web-client/src/components/TopologyGraph.vue`：顶部提示条文案改为「3D 显示器 = 直连入口 / 3D 机柜 = 内网主机 / 悬浮模块 = 孤儿内网 / 靶盘 = 待接入目标」，角标说明改为「角标实心球 = 在线，虚线环 = 离线 / 待接入」；图例缩略 `.ico` 由 17×17 放大到 20×20，离线条目文案改为「离线（保留角色实体，仅换配色）」。验证：组件测试断言图例 5 条 / 提示条 4 条的内联 SVG 计数不变

## 5. 测试

- [x] 5.1 `web-client/src/api/__tests__/normalize.test.js`：删除旧的具体 path 断言（`<rect x="8" ... rx="9"/` / `<circle cx="24" ... r="17"/` / `M24 5.5 42.5 24...` 等），改为断言——四类角色几何互不相同、离线实体几何与角标几何逐字一致、角标三态几何一致、base64 往返无损且 viewBox 正确、输出纯 ASCII、渐变 id 按角色+态唯一。验证：`npm run test` 通过
- [x] 5.2 `web-client/src/components/__tests__/TopologyGraph.spec.js`：`buildTopologyOption` 的解码 SVG 断言同步改写（按 `vt3d-*` class 断言部件，而不是硬编码 path）。验证：`npm run test` 通过
- [x] 5.3 `web-client/e2e/fixtures/index.js`：拓扑夹具补一个孤儿内网节点与一个离线主机节点（连带一条 orphaned 链路与统计口径），使实机自检能一次看全五类图标；`web-client/e2e/topology.spec.js` 补图例图标带渐变（`linearGradient` / `radialGradient`）的断言。验证：`npx playwright test e2e/topology.spec.js` 通过

## 6. 门禁与文档

- [x] 6.1 `cd web-client && npm run lint && npm run test` 全绿（200 用例）；`npx playwright test e2e/topology.spec.js` 通过。验证：命令退出码 0
- [x] 6.2 实机视觉自检：构建后用 Playwright 打开 `#/host` → 网络拓扑 Tab 截图，逐张复核四类实体在图上（58px × 图表缩放）与图例缩略（20px）下均成型、标签不压图、离线灰化后仍看得出角色、孤儿节点的悬浮模块与断链读得出来。验证：截图人工复核
- [x] 6.3 `CLAUDE.md`「网络拓扑」条目同步图标构成、角标三态与图例口径。验证：与实现逐项比对
- [x] 6.4 `openspec validate --all` 通过；tasks 逐项勾选后归档。验证：归档后 grep 基线规格确认新场景已落位

## Workflow follow-up

- 实机验证：本机为 Windows，已完成浏览器渲染自检（Playwright 截图复核图上节点、图例与提示条三处）。真实监听器数据不在本次范围内（纯前端呈现层改动，不涉及协议与后端）。
- 已知无关失败：`web-client/e2e/hosts.spec.js`「主机详情把插件任务的截图标记块渲染成图片」在本次改动前即失败（`git stash` 后复现），与拓扑图标无关，未在本次范围内修复。
