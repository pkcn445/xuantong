# 主机管理网络拓扑动效 + 主机页操作逻辑优化（2026-12-05）

## 背景

主机管理「网络拓扑」Tab 此前用 ECharts `graph` 系列渲染：布局、3D 图标、图例和
点击跳转都正确，但存在三个体验问题：

1. **画面是静态的**：canvas 里的链路只有线型差异，看不出「链路在线 / 正在投递」，
   与代理管理页已上线的连接线粒子动效不一致；
2. **只能看、不能先看再点**：节点/链路的详情只能靠 ECharts tooltip 一闪而过，
   点击节点立刻跳走，想先确认父级/链路参数得靠猜；
3. **操作台信息过密**：工具栏一次铺开 8 项统计 + 图标提示条 + 图例；链路一多就
   只能靠肉眼在图里找某台主机；刷新失败会把整张图清空。

「受控主机」Tab 也积累了不少繁琐交互：每行 4 个文字按钮（详情/父级/下线/删除）
挤在 142px 里、删除与下线相邻易误触；批量按钮常驻但默认禁用；备注是常驻输入框，
清空后还会弹警告并整表刷新；没有自动刷新与最后刷新时间；页头的「刷新」在拓扑页签
下刷新的是隐藏的主机列表（无效操作）。

本次目标：在不改协议 / 路由 / 后端的前提下，把拓扑页做成「可动、可读、可定位」的
关系图，并把主机页的常用操作收敛成更少、更安全的入口。

## 改动

### 一、拓扑画布：自绘 SVG/HTML + 动画特效

`web-client/src/components/TopologyGraph.vue` 从 ECharts 改写为**纯前端自绘画布**
（与代理拓扑编排页同一套交互语言）：

- 分层树坐标仍由 `buildTopologyLayout` 计算；节点是绝对定位的 HTML（内联 3D 图标 +
  标签），边是覆盖层内联 SVG 的三次贝塞尔 path，统一在世界层做缩放/平移。
- 保留规格要求的全部要素：等距 3D 复合图标（直连显示器 / 内网机柜 / 孤儿悬浮机柜 /
  投递目标靶盘 + 在线/离线/待接入角标）、离线只换配色、节点名 + 地址 + 角色标签、
  传输/技术边标签与方向箭头、active 实线 / pending 虚线 / closed·expired·orphaned
  点线、顶部形状提示条 + 底部图例、全部/仅直连/仅内网聚焦、监听器过滤、手动 + 30s
  自动刷新、只读（图上无任何编排/危险操作入口）。
- **动画特效**（全部内联 SVG/CSS，未引入新依赖）：
  1. **活跃链路**：常亮 + 呼吸底光 + 沿贝塞尔路径移动的发光粒子
     （`animateMotion`，方向 = 父级 → 子级，即投递方向；长边多铺一颗）；
  2. **待接入链路**：虚线「蚂蚁线」流动 + 慢速粒子（速度约活跃链路一半，体现还没接上）；
  3. **在线节点**：角色色呼吸光晕（直连绿 / 内网紫 / 孤儿橙）；
  4. **待接入目标**：旋转虚线环；
  5. **入场与刷新提示**：节点按索引错峰淡入、边淡入；数据刷新时新增 / 上下线翻转的
     节点闪烁两下（`is-fresh`），已在图上的节点不重播动画；
  6. **画布右下角「✦」动效开关**：一键关闭全部动画，只留静态线型与状态图标，
     偏好写 `localStorage: xt_host_topology_motion` 跨会话记忆；默认尊重系统
     `prefers-reduced-motion: reduce`（未显式选择过时默认关闭）。
- **交互补强**（不新增危险入口）：右下角缩放 `+ / % / −`、适配视图（双击空白处同效）；
  悬停节点/链路给详情摘要卡片（主机基础信息、角色、父级/根、链路参数、投递终态、
  最近错误、创建时间）；点击主机节点跳详情、投递目标伪节点不跳转；刷新失败保留上次
  成功画布并给出可读错误，不再白屏。
- **定位搜索**：工具栏新增「定位主机 / IP / 备注」，纯本机计算——命中节点高亮、
  其余淡化、自动居中首个命中并显示「命中 N 台」，不重新请求、不改变布局；
  与「全部 / 仅直连 / 仅内网」聚焦叠加。
- 组件对外暴露 `load()`，主机页页头「刷新」按当前页签分发（受控主机 / NC / 拓扑）。

`web-client/src/api/normalize.js`：删除仅供 ECharts graph 使用的
`buildTopologyOption` / `topologyTooltip` / `topologyIconSymbol` 及补丁锚点逻辑，
新增可单测的纯函数 `buildTopologyScene`（角色/淡化/坐标/边路径/标签）、
`topologyEdgePath`、`topologyNodeTip`、`topologyEdgeTip`；根主机名在旧节点只带
`parent_host_id` 时沿父指针回溯兜底。

### 二、主机管理页操作逻辑优化

`web-client/src/views/host/index.vue`：

| 原交互 | 问题 | 现在 |
|---|---|---|
| 行内 4 个文字按钮（详情/父级/下线/删除） | 142px 内挤 4 个按钮；删除与下线相邻，误触代价高；「父级」与入口路径列的父级链接重复 | 只留「详情」+「更多」菜单（跳到父级〔仅内网行〕/ 下线 / 删除主机），危险项分隔并标红 |
| 批量下线/删除常驻面板头 | 未勾选时是禁用状态，占位且制造噪音 | 勾选后才出现批量条：`已选 N 台（M 台在线）` + 批量下线（只作用于在线主机）+ 批量删除 + 取消选择 |
| 备注是常驻输入框 | 每行一个输入框视觉噪音大；清空备注会弹「备注不能为空」并整表刷新 | 默认展示文本，点击进入编辑；回车/失焦保存，空白或未改动静默还原（不警告、不刷新） |
| 无自动刷新 / 无刷新时间 | 主机上下线要手动点刷新，操作员不知道列表新旧 | 30s 自动刷新开关 +「更新于 HH:MM:SS」；正在编辑备注、页面隐藏、加载中时自动暂停；刷新后按 id 恢复勾选 |
| 多筛选条件无复位入口 | 清空要逐个改回去 | 有筛选时出现「清空筛选」，一键回全部 |
| 页头「刷新」在拓扑页签下刷新主机列表 | 看不见的列表被刷新，拓扑没变化，操作无效 | 页头刷新按当前页签分发到主机列表 / NC 面板 / 拓扑画布 |
| 只能通过「详情」按钮进主机 | 少一个更快的入口 | 双击行打开主机详情 |

备注 / 批量 / 删除等既有要求保持不变：删除仍需二次确认、批量只作用于当前页已勾选
主机、备注更新仍走 `/c2/setremark`，权限点与接口契约未变。

## 验证

环境：本机（Windows，Node 22.23.4，Chrome 用于 Playwright），前端构建产物由
Playwright 启动 `vite preview`，所有 `/api/v1/**` 用 `e2e/fixtures` 夹具拦截
（不依赖 master/worker；本次无后端改动）。

- `npm run lint`：**0 error**。
- `npm run test`：**43 个文件 / 398 用例全部通过**。新增/重写用例覆盖：
  - `normalize.test.js`：场景构建（正象限坐标、父子右移、聚焦/关键字只淡化、坐标稳定）、
    边路径外移端点、节点/边 tooltip 转义与链路参数、根主机名回溯；
  - `TopologyGraph.spec.js`：节点/边/标签渲染、活跃边粒子 + 底光、pending 蚂蚁线与慢速
    粒子、closed 无边粒子、✦ 动效开关与 localStorage 记忆、聚焦不请求不重排、关键字
    定位、点击跳转、悬停摘要、刷新闪一下且保持视野、刷新失败保留画布、空态/截断/跳过
    告警、图例与提示条图标数量、fit/平移/双击适配。
- `npm run build`：构建通过（host chunk 约 58.9 kB gzip 19.1 kB）。
- Playwright e2e：**全量 56 用例通过**，其中本次相关：
  - `e2e/topology.spec.js`：拓扑加载渲染（HTML 节点标签可直接断言）、动效粒子 +
    `animateMotion`、✦ 关闭后粒子为 0 且 `localStorage` 记忆跨刷新、定位搜索不触发
    新请求、悬停 tooltip、点击跳详情、聚焦检查；
  - `e2e/hosts.spec.js`：行内「更多」菜单删除二次确认、勾选后批量条、备注点击编辑
    回车保存、自动刷新与刷新时间、清空筛选、双击行打开详情，以及原有用例
    （会话树/Nc/平铺/关键字下推/入口筛选/进程浏览器）全部保持通过。
- 截图见本目录（1440×900，e2e 夹具数据）：
  - `host-topology.png`：拓扑总览（3D 图标 + 粒子 + 统计 + 聚焦条）
  - `host-topology-tooltip.png`：悬停内网主机的详情摘要
  - `host-topology-focus-search.png`：仅内网聚焦 + 关键字定位（命中 1 台）
  - `host-topology-motion-off.png`：「✦」关闭动效后的静态线型
  - `host-list.png` / `host-list-bulk.png` / `host-list-more-menu.png`：
    主机列表、勾选后批量条、行内「更多」菜单

## 测试平台替换（2026-12-05 已执行）

在测试平台 `192.168.178.155` 上按工作区源码重建并替换了 **master（控制台二进制，内嵌本次前端）**，
本地浏览器可直接查看效果。

1. 本机 `web-client/dist` 同步到 `internal/master/webui/dist`（`build.sh frontend` 的同款动作），
   再用 `tools_scratch/pack-deploy.py` 按工作区源码打包（36.6 MB，sha256
   `38e8d1e8…12b28f`），scp 上传后解压到 VM `/opt/xt-build-hostonly-20261205`；
2. VM 自带 Go 1.27.4，`GOFLAGS=-mod=vendor CGO_ENABLED=1 go build -trimpath -p 2` 构建
   `./cmd/master`（产物 sha256 `abcac9f8…9001fb`）；构建前校验
   `internal/master/webui/dist/assets/host-*.js` 含 `xt_host_topology_motion` 标记；
3. 替换前备份：`xuantong-master.bak-hostonly-20261205-084103`、
   `master.db.bak-hostonly-20261205-084103`（含 wal/shm 同名备份）；
4. `systemctl stop xuantong-master` → 安装新二进制 → `systemctl start`；启动 2s 后
   `/app/` 200、服务 `active`、`:8080` 正常监听；
5. 新前端内嵌校验：入口资源变为 `assets/index-BtGDi8Jy.js`；直接请求
   `/app/assets/host-qG0zTKQM.js` 返回 200 且含 `xt_host_topology_motion` 标记；
6. API 冒烟：admin 登录 200、节点 7/7 在线、拓扑聚合 5 节点 / 2 边、
   `/c2/host/tree` 2 个入口根 / 4 台主机；
7. 真机浏览器验收（headless Chrome，1440×900，登录后）：
   - 受控主机列表正常：行操作「详情 / 更多」、备注点击编辑、自动刷新与「更新于」、
     「双击行打开主机详情」提示都在；
   - 网络拓扑正常：5 个 3D 图标节点、2 条离线/孤立链路、顶部提示条与图例、
     缩放/适配/✦ 开关，悬停摘要与定位搜索可用；
   - 定位搜索输入后命中 1 台、**未产生新的 `/c2/topology/graph` 请求**；
     「✦」关闭动效后 `is-motion-off` 生效；控制台无 JS 报错；
   - 说明：测试平台当前 `active_links=0 / pending=0`，所以边上没有流动粒子，
     动画可见的是在线节点呼吸光晕、节点入场与悬停/交互动效；等有活跃横向链路时
     粒子会自动出现。

访问入口：`http://192.168.178.155:8080/app/`（明文 http，控制台启动日志会提示）。
**master 已重启，原有登录会话失效，需要重新登录**。

真机截图见本目录：`deployed-host-list.png`、`deployed-host-topology.png`、
`deployed-host-topology-tooltip.png`、`deployed-host-topology-search.png`。

回滚方式：在 VM 上把
`/opt/xt-final/deploy/master/xuantong-master.bak-hostonly-20261205-084103` 拷回
`xuantong-master`（数据库三件套同名备份），`systemctl restart xuantong-master`。
本次只替换了 master，worker 未升级（无后端协议改动）。

## 范围与限制

- 本次仅改 `web-client/` 前端与文档，**未改协议 / 路由 / 后端 / 权限点**；拓扑数据仍
  来自 `POST /c2/topology/graph`，主机列表接口不变，旧 master/worker 组合可用。
- 动画偏好是浏览器本地偏好（localStorage），不进用户配置/数据库；关闭后只保留静态
  线型与状态图标，不影响信息可读性。
- 自绘画布不保留 ECharts graph 的节点拖拽（旧图可拖节点位置但无持久化意义）；
  缩放/平移/适配视图能力保留并补了按钮。`normalize.js` 中 ECharts 专用 option 构建器
  已移除，ECharts 仍用于仪表盘等其它图表。
- 测试平台已验证「新前端已内嵌 + 页面可交互」；测试平台没有活跃横向链路，
  链路粒子动效由本机 e2e 夹具截图（`host-topology*.png`）展示。

