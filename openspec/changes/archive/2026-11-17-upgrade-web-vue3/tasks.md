# Tasks

> 实施顺序：依赖与构建 → 入口/路由/store → 布局与通用组件 → 业务页面 → 主题 → 质量门禁 → 测试 → 文档。
> 每个任务都可独立验证；模板迁移类任务以「`npm run build` 编译通过 + 对应页面在 e2e/截图中可打开」为验证方式。
>
> 状态：**全部已完成**（2026-11-17）。验证结果：`npm run lint` 0 error；
> `npm run test` 13 个测试文件 / 74 个用例通过；`npm run test:e2e` 23 个用例通过；
> `npm run build` 产出 `dist/index.html` + 静态资源；`openspec validate --all` 31 项通过。

## 1. 依赖与构建配置

- [x] 1.1 更新 `web-client/package.json`：Vue 3.5、vue-router 4、vuex 4、element-plus 2、`@element-plus/icons-vue`；移除 `vue@2`、`vue-router@3`、`vuex@3`、`element-ui`、`@vitejs/plugin-vue2`；新增 `lint` / `test` / `test:e2e` 脚本。验证：`npm install` 成功且 `node_modules/vue/package.json` 的 `version` 为 3.x。
- [x] 1.2 更新 `vite.config.js`：`@vitejs/plugin-vue`，`manualChunks` 改为 `vendor` / `element` / `charts` 三组，保留 `base: './'`、`/api/v1` 与 `/mcp` 代理。验证：`npm run build` 产出 `dist/index.html` 与三个 vendor chunk。
- [x] 1.3 新增 Vitest 配置（`vitest.config.js`）：jsdom 环境、`@` 别名、`src/test/setup.js` 注册 Element Plus 与图标。验证：`npm run test` 启动并运行全部单元/组件用例。
- [x] 1.4 新增 Playwright 配置（`playwright.config.js`）：`webServer` 启动 `vite preview --port 4173`、`use.channel` 支持 `E2E_CHANNEL`、失败截图与 trace。验证：`npm run test:e2e -- --list` 能列出 23 个用例。

## 2. 应用入口、路由与 Vuex

- [x] 2.1 `src/main.js`：`createApp(App).use(ElementPlus).use(router).use(store).mount('#app')`，注册 Element Plus 图标与旧 `el-icon-*` 别名，保留 `size: 'small'`、`zIndex: 3000` 与 zh-cn locale。验证：登录页与十个业务页在 Chrome 中正常渲染且控制台零 warning/error。
- [x] 2.2 `src/router/index.js`：`createRouter` + `createWebHashHistory`，catch-all 改 `/:pathMatch(.*)*`，`scrollBehavior` 返回 `{ top: 0 }`；守卫抽到 `src/router/guard.js`。验证：e2e 覆盖未登录跳登录、401 清会话、403 不跳转、权限不足回仪表盘。
- [x] 2.3 `src/store/index.js`：`createStore`，action 内 `this.state` 改用上下文 `state`；`hasPerm` / `hasAnyPerm` / 节点分类 getter 保持不变。验证：组件测试断言 `hasPerm` 与节点选择过滤。
- [x] 2.4 `src/api/request.js`、`src/api/files.js`：`Message` 改为 `ElMessage`；401/403 语义、`silent` 行为不变。验证：e2e 模拟 401 清令牌并跳登录、403 只提示。

## 3. 布局与通用组件

- [x] 3.1 `src/layout/index.vue`、`Navbar.vue`、`Sidebar.vue`：`el-menu` / `el-dropdown` / `el-breadcrumb` / 修改口令对话框迁移（`#dropdown`、`v-model`、图标、`beforeUnmount`）。验证：桌面与 <992px 抽屉可开合，面包屑与退出登录 e2e 通过。
- [x] 3.2 通用组件迁移：`StatCard`、`CountDown`、`BaseChart`、`NodeSelect`、`FilePickDialog`、`BofLoadDialog`、`BuilderMenuForm`、`BuilderHelpPanel`、`McpGuidePanel`。验证：组件测试逐个挂载并通过，图标与空态可见。
- [x] 3.3 终端与进程类组件迁移：`TerminalDialog`、`NcTerminalDialog`、`ProcessBrowserDialog`、`ProfileShapingEditor`。验证：组件测试覆盖「离线禁用 / 权限门槛 / legacy 降级」；`$set` 改直接赋值后 profile 编辑仍能新增键值。

## 4. 业务页面

- [x] 4.1 `views/login`、`views/dashboard`：表单提交、资源卡片、ECharts 容器、进程表格迁移。验证：e2e 登录后仪表盘渲染统计卡与图表；截图见 `.preview/after-dashboard.png`。
- [x] 4.2 `views/worker`：节点表格、添加节点对话框、详情抽屉、塑形编辑器入口迁移。验证：e2e 打开节点页并打开「添加节点」对话框，16 位密钥规则仍在。
- [x] 4.3 `views/host/index.vue` 与 `NcHostPanel.vue`：双 Tab、服务端分页、批量操作、NC 终端入口迁移。验证：e2e 主机列表统计、关键字下推与 NC Tab 切换。
- [x] 4.4 `views/host/detail.vue`：基本信息、命令执行、文件管理、超级终端、加载插件、任务日志迁移。验证：主机详情在 Chrome 中渲染且无控制台错误。
- [x] 4.5 `views/proxy`、`views/implant`：新建转发、重新下发、生成器五段菜单与帮助面板迁移。验证：两页在 Chrome 中渲染且无控制台错误。
- [x] 4.6 `views/file`、`views/log`、`views/mcp`、`views/user`、`views/role`：桶列表、curl 凭证面板、日志筛选/自动刷新、MCP 审批、用户与角色权限矩阵迁移。验证：e2e 覆盖文件桶切换、curl 凭证一次性回显、日志清空权限、MCP 审批与 key 创建。

## 5. 暗色主题

- [x] 5.1 重写 `src/styles/element-dark.css` 的 Element Plus 适配层：用项目 `--c2-*` 映射 `--el-*` 变量，覆盖输入框 wrapper、下拉浮层、表格、分页、对话框、抽屉、link 按钮。验证：逐页截图无白底控件，正文对比度可读。
- [x] 5.2 调整与 Element UI 结构耦合的规则（`.el-*` 类名、表格/分页/对话框），保留设计令牌与通用工具类；`>>>` 深选择器全部改为 `:deep()`。验证：`npm run build` 无 CSS 报错，页面布局与升级前一致。

## 6. ESLint

- [x] 6.1 新增 `eslint.config.js`（flat config，`@eslint/js` + `eslint-plugin-vue`），忽略 `dist/`、`node_modules/`、`playwright-report/`、`test-results/`。验证：`npm run lint` 可执行。
- [x] 6.2 修复 lint 报出的真实问题；风格规则关闭或降级，Vue 2 残留写法保持 error。验证：`npm run lint` 以 0 error 退出。

## 7. 单元与组件测试

- [x] 7.1 把 `src/api/__tests__/*.test.js` 从 `node:test` 迁到 Vitest，保持断言语义不变。验证：`npm run test:unit` 5 个文件 / 42 个用例全绿。
- [x] 7.2 新增组件测试：`StatCard`、`CountDown`、`NodeSelect`、`BaseChart`、`BuilderMenuForm`、`ProcessBrowserDialog`、`Navbar`。验证：`npm run test:components` 全绿且覆盖交互分支。
- [x] 7.3 新增路由守卫测试：`src/router/__tests__/guard.spec.js` 覆盖未登录、登录页、身份拉取失败、权限不足与放行。验证：7 个用例通过。

## 8. e2e 测试

- [x] 8.1 建立 `e2e/` 目录、API 夹具（`e2e/fixtures`）与登录辅助（`e2e/support`）。验证：单个登录用例通过。
- [x] 8.2 编写主流程用例：登录 → 仪表盘 → 侧栏按权限过滤 → 节点页 → 主机页 → 文件页 → 日志页 → MCP 页；含 401 回登录与 403 只提示不跳转。验证：`npm run test:e2e` 23 个用例全绿。
- [x] 8.3 编写关键交互用例：添加节点 16 位密钥校验、主机删除二次确认、文件 curl 凭证一次性回显、MCP 审批按钮按权限显隐。验证：连续两次 `npm run test:e2e` 均通过（23/23，无 flaky）。

## 9. 构建与全量验证

- [x] 9.1 `npm run lint && npm run test && npm run build` 串行通过。验证：命令退出码 0，`dist/` 含 `index.html`、`assets/*`。
- [x] 9.2 用 Playwright 打开构建产物逐页截图，对照升级前基线（`.preview/before-*.png`）确认布局无回归。验证：截图人工核对，桌面与 500px/900px 视口均正常。
- [x] 9.3 `cd .. && go build ./...` 确认前端改动未影响 Go 侧静态托管。验证：Go 构建通过（前端只改 `web-client/`，预期零影响）。

## 10. 文档与 OpenSpec 收尾

- [x] 10.1 更新 `web-client/README.md`：技术栈、`npm run` 命令（dev/build/lint/test/test:e2e）、浏览器通道与质量门禁说明。
- [x] 10.2 更新根 `CLAUDE.md` 的技术栈、前端构建命令与测试说明（Vue 3 + Element Plus + ESLint + Vitest + Playwright），并补充 `mise` 的 lint/test 任务。
- [x] 10.3 更新 `openspec/config.yaml` 的技术栈描述；勾选本文件全部任务并运行 `openspec validate --all`。验证：31 项全部通过。
