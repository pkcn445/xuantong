# Proposal

## Why

控制台前端仍停留在 **Vue 2.7 + Element UI 2.x**。Vue 2 已于 2023-12-31 结束官方维护，Element UI 2.x 同样停止更新：继续留在这一栈上意味着**不再有安全修复**，且新版本浏览器/构建工具链一旦破坏兼容，只能靠锁死依赖硬撑。红队控制台是操作员每天直接面对的界面，却跑在一个不再收补丁的运行时上，这是当前前端最大的技术债。

同时前端**没有任何自动化质量门禁**：现有 `npm test` 只覆盖 `src/api` 下几个纯函数，30 个 `.vue` 组件与十个业务页面完全靠人工点击回归；没有 ESLint，模板里 Vue 2 专有写法（`.sync`、`slot-scope`、`.native`）与 Element UI 私有类名散落在各页，任何一次改动都可能在别处静默漏渲染。

不做的后果：控制台将无法接收 Vue 生态的安全修复；新组件/新工具（Vite 新版本、现代测试库）无法接入；页面回归继续依赖"点一遍看看"，一次重构就可能把某个权限态或空态悄悄弄坏而无人发现。

## What Changes

- **运行时升级**：Vue `2.7` → `3.5`（保留 Options API 写法，逐页迁移，不重写业务逻辑）；Vue Router `3` → `4`（`createRouter` + `createWebHashHistory`，hash 路由与路由表不变）；Vuex `3` → `4`（`createStore`，state/getters/mutations/actions 结构不变）。
- **组件库升级**：Element UI `2.15` → Element Plus `2.14`。同步迁移模板写法：`.sync` → `v-model`、`slot-scope` → `#default`、具名 `slot` → `#name`、`.native` 修饰符移除、`size="mini"` → `size="small"`、`type="text"` 按钮 → `link`、`$set/$delete` → 直接赋值、`beforeDestroy` → `beforeUnmount`。
- **图标策略**：不再依赖 Element UI 的图标字体。引入 `@element-plus/icons-vue`，全局注册 Element Plus 图标名**以及**旧 `el-icon-*` 别名（`icon="el-icon-refresh"` 等字符串属性继续可用），模板中 `<i class="el-icon-*">` 改为 `<el-icon><Refresh /></el-icon>`；不引入图标字体、不复制字体文件。
- **暗色主题重建**：以 Element Plus 官方暗色 CSS 变量为基础，把项目既有的青绿主色与深色面板令牌映射到 EP 变量；仅对 CSS 变量覆盖不到的 DOM 结构（输入框 wrapper、下拉浮层、表格、分页、对话框）保留选择器覆盖。视觉基调保持不变，不重做设计。
- **构建配置**：`@vitejs/plugin-vue2` → `@vitejs/plugin-vue`；Vite 5 保持不升大版本；`manualChunks` 按新依赖重新分组（`vue` / `element-plus` / `echarts`）。
- **ESLint**：接入 ESLint 9 flat config + `eslint-plugin-vue` 的 Vue 3 推荐规则，新增 `npm run lint` / `lint:fix`；对既有代码只修真实错误与 Vue 2 残留写法，不做全库风格重排。
- **单元与组件测试**：`node --test` 迁移到 Vitest（jsdom 环境），保留并迁移 `src/api/__tests__` 的纯函数用例；新增 `@vue/test-utils` 组件测试，覆盖图表容器、倒计时、统计卡、节点选择等通用组件与关键交互（权限态、空态、对话框）。
- **e2e 测试**：新增 Playwright 测试，用 `page.route` 拦截 `/api/v1/**` 返回固定夹具，不依赖 master/worker 后端即可验证登录、导航与权限过滤、仪表盘、主机列表、文件页、日志页等主流程；同时可作为"构建产物可跑"的冒烟回归。
- **文档同步**：`web-client/README.md`、`CLAUDE.md`、`openspec/config.yaml` 的技术栈描述与命令更新；补充测试与 lint 的运行方式。

## Capabilities

### New Capabilities

（无新增能力。）

### Modified Capabilities

- `console-webui`: 新增"控制台前端技术栈与质量门禁"要求——前端 MUST 运行在 Vue 3 与 Element Plus 上，MUST 提供 ESLint、单元/组件测试与 e2e 测试入口，且这些入口 MUST 在 CI 可无后端运行；原有页面行为、路由、权限与接口契约要求不变。

## Impact

- **仅前端**：`web-client/package.json`、`package-lock.json`、`vite.config.js`、`index.html`、`src/**`（30 个 `.vue`、29 个 `.js`、2 个 `.css`）、新增 `eslint.config.js`、`vitest.config.js`、`playwright.config.js`、`e2e/**`、组件测试。
- **不涉及**：Go 后端、`pkg/proto`、`docs/rpc-spec.md`、Beacons 模板、任务类型、路由下标、token 传输位置、桶权限、控制台 API 契约、权限点目录。前端对 master 的请求路径与请求/响应字段一字不改。
- **部署**：构建命令与产物布局不变（`cd web-client && npm run build` → `dist/`，相对资源路径 + hash 路由，master 的 `/<console_path>/` 静态托管不变）。Node 版本要求仍为 18+（本项目固定 22）。
- **依赖面**：新增 `element-plus`、`@element-plus/icons-vue`、`eslint`、`eslint-plugin-vue`、`vitest`、`@vue/test-utils`、`jsdom`、`@playwright/test`；移除 `element-ui`、`@vitejs/plugin-vue2`。e2e 浏览器使用本机 Chrome/Edge 通道，不强制下载 Playwright 浏览器包。
- **非目标（详见 design.md）**：不重写为 Composition API / TypeScript，不迁移 Pinia，不做视觉改版，不改后端与协议，不引入 Storybook 或视觉回归工具，不升级 Vite 大版本。
