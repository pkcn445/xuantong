# 代理管理页连接线动效恢复 + 编排操作逻辑优化（2026-12-05）

## 背景

同事重做代理管理页操作逻辑（commit `48b4d8e`）后，操作员反馈「连接线动画没了」。
排查结论：`ProxyTopGraph.vue` 里原有的流动虚线（`.edge-active` 的 `ptg-flow` dash 动画）
代码并未被删除，但存在两个让动效「看起来消失」的因素：

1. **动效过弱**：只有细虚线在慢速平移，边多/缩放小时几乎看不出在动；
2. **首屏适配问题**：`拓扑编排`页签未激活时组件就已挂载，`clientWidth=0` 触发
   960×560 兜底视口，`fit()` 按兜底尺寸缩放；页签激活后不再重新适配，右侧节点被裁掉，
   画面像「静态截图」。本次用 ResizeObserver 拿到首个真实尺寸后补一次 `fit()` 修复。

另外若浏览器/系统开启「减少动效」（`prefers-reduced-motion: reduce`），旧实现会直接
关掉全部边动画，且画布上没有任何开关提示。

## 改动

### 连接线动效（`web-client/src/views/proxy/ProxyTopGraph.vue`）

- 活跃 / 执行中 / 横向边在流动虚线之外，新增**沿贝塞尔路径移动的发光粒子**
  （内联 SVG `animateMotion`，方向 = 源 → 目标，即流量方向；执行中为 3 颗、更长边多铺一颗）。
- 新增**活跃边底光**（加宽模糊描边 + 呼吸动画），活跃虚线速度 1.4s → 1.2s。
- 画布右上角新增「✦」**动效开关**：关闭后停止粒子/流动/呼吸/抖动动画、保留静态线型；
  偏好写 `localStorage: xt_proxy_top_motion`，跨会话记忆；默认尊重系统
  `prefers-reduced-motion`。
- 图例补「· 粒子方向 = 流量方向」提示，关闭动效时不显示。
- 修复隐藏页签挂载时按兜底视口 fit、激活后不重算导致节点被裁的问题（`measureViewport`）。
- 动效全部为内联 SVG/CSS，未引入依赖。

### 代理列表页（`web-client/src/views/proxy/index.vue`、`ConnectionPanel.vue`）

- 状态筛选新增「端口异常」（`bind_error`），统计条新增「端口异常」计数（琥珀色）。
- 关闭/删除后当前页为空时自动回退到最后一页，避免表格空白。
- 「连接方式」面板补充 `bind_error` / `closed` 的状态说明与处理建议
  （端口异常展示节点给出的原因 + 每 30 秒重试/换端口重建提示；已关闭提示只剩历史信息）。

### 拓扑编排操作逻辑（`web-client/src/views/proxy/ProxyTopPanel.vue`）

- **单在线代理节点自动选中**：进入页签即可编排；多节点默认「全部代理节点（只读总览）」，
  左侧给出「选节点开始编排」快捷按钮；选择结果跨会话记忆（`xt_proxy_top_worker`）。
- **切换代理节点前确认**：画布有未保存改动时先确认，取消则回退到原节点；执行期（running）
  锁定节点选择下拉，避免把执行中的图切走。
- **验证目标可编辑**：选中计划验证关系后，工具条出现「验证目标 host:port」编辑框，
  可直接改端口（如 445 → 8443），保存草稿/开始建立时提交；非法目标拦截并提示。
  （恢复 `proxy-console-usability` 规格中「计划边探测目标可在保存前修改」的要求。）
- **开始建立前校验**：空画布、非法探测目标直接拦截并定位到问题边；只有非法值才拦截，
  留空仍交给后端按目标平台生成默认探测目标。
- **待建节点落点**：勾选主机生成的 planned 节点统一铺在已有真实拓扑下方（3 列），
  不再压在左上角代理节点卡片上。

## 验证

- `cd web-client && npx eslint src e2e`：0 error。
- `npx vitest run`：43 个文件 / **390 用例全部通过**
  （新增动效粒子、动效开关、隐藏页签重适配、单节点自动选中、快捷选节点、
  切换节点确认、验证目标编辑与校验、待建节点落点、连接方式状态告警等用例）。
- `e2e/proxy.spec.js`：4 个用例通过，其中「拓扑编排」用例在真实 Chromium 中验证
  粒子数量、两帧截图不同（确实在动）、动效开关关闭后粒子为 0、验证目标改完标签同步。
- **真实后端数据验证**：用本地静态服务 + `/api/v1` 反代到测试部署平台
  `192.168.178.155:8080`（不改动被验证环境），登录后实测代理列表与拓扑编排：
  - 列表 7 条转发、SOCKS5/横向中继/等待接入等状态与「端口异常」筛选正常；
  - 拓扑编排聚合视图 6 节点 / 6 边 / 8 颗粒子、截图两帧不同；
  - 2 个在线代理节点时默认总览 + 快捷按钮；点 `proxy-final` 后图与统计刷新、
    「开始建立」可用；
  - 「✦」关闭动效后粒子归零并写入 `localStorage`。
- 截图见本目录：
  - `top-real-aggregate.png`：真实数据聚合总览（粒子 + 快捷选节点）
  - `top-real-worker.png`：选中 `proxy-final` 后可编排
  - `list-real.png`：代理列表（端口异常筛选/统计）
  - `top-probe-edit.png`：计划验证关系探测目标编辑
  - `top-motion-off.png`：关闭动效后的静态线型

## 测试部署平台替换（2026-12-05）

在 `192.168.178.155` 上按 HEAD 源码重新编译并替换了 **master（控制台二进制，内嵌前端）**：

1. 本机 `web-client/dist` 同步到 `internal/master/webui/dist` 后打包源码（go.mod/go.sum/vendor/cmd/internal/pkg/sdk）；
2. 上传到 VM `/root/xt-build-20261205`，用 VM 自带 Go 1.27.4 + gcc 执行
   `go build -mod=vendor -p 2 -o xuantong-master.new ./cmd/master`；
3. 新二进制先在 `:18099` 冒烟（临时 config/db）：`/app/` 200、新入口
   `assets/index-MN1en4ST.js` 200、登录接口 200；
4. 正式替换前备份 `xuantong-master.bak-proxyanim-20261205-063135` 与
   `master.db.bak-proxyanim-20261205-063135`（连同 wal/shm），随后
   `systemctl stop/start xuantong-master`，启动失败时脚本自动回滚旧二进制；
5. 启动后校验：服务 `active`、`/app/` 与 `assets/index-MN1en4ST.js` 均为 200、
   admin 登录 200、`/c2/worker/list` 7 个节点、`/c2/proxy/list` 6 条转发、
   `/c2/proxy/top/graph` 6 节点 / 6 边；
6. 浏览器实测新控制台：列表 7 行、「新建代理」与「端口异常」筛选在；拓扑编排聚合视图
   6 节点 / 6 边 / 9 颗粒子、两帧截图不同、「✦」关闭后粒子归零、快捷选 `proxy-final`
   后图刷新且「开始建立」可用。截图见 `deployed-list.png`、`deployed-top.png`。

未替换代理 / 监听器 / 文件等 worker 二进制（本次无后端协议改动；旧 worker 下
「固定目标转发的测试连通」仍会提示需升级代理节点，其余页面能力不受影响）。

## 范围与限制

- 本次仅改前端，未改协议 / 路由 / 后端；测试平台 master 已按 HEAD 重建替换，
  worker 未升级。
- 动效开关与节点记忆是前端本地偏好，不进用户配置/数据库。
- 回滚方式：把 `/opt/xt-final/deploy/master/xuantong-master.bak-proxyanim-20261205-063135`
  拷回 `xuantong-master`（数据库备份同名 `.bak-proxyanim-20261205-063135`）后重启服务。
- 若后续要完整部署 HEAD 的全部节点：`./build.sh` 构建镜像或
  `./build.sh release` 出交付包，按各节点 systemd 单元替换。
