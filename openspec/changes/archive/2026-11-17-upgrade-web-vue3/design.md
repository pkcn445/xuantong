# Design

## Context

- `web-client` 是 master 静态托管的深色控制台：30 个 SFC、29 个 JS 模块，hash 路由、相对资源路径，API 一律走 `/api/v1`，权限点由 `/user/info` 下发、路由 `meta.perm` 与 `hasPerm` 判定。
- 页面大量使用 Element UI 的表格、对话框、抽屉、表单、分页与 `$message`/`$confirm`；暗色主题通过 1080 行 `element-dark.css` 覆盖 Element UI 的硬编码颜色。
- 现有测试只有 `src/api/__tests__` 下 5 个 `node:test` 用例，覆盖 builder 菜单、格式化、主机查询、归一化、进程解析；无组件测试、无 e2e、无 lint。
- 仓库内 `CLAUDE.md` 与 `openspec/config.yaml` 把"Vue 2.7 + Element UI"写成事实，升级后必须同步，否则后续 AI/人工都会按旧栈写代码。

## Goals / Non-Goals

**Goals:**

- 在**不改任何后端契约、不改页面行为**的前提下，把前端迁到仍受维护的运行时与组件库。
- 建立三道可自动执行的质量门禁：ESLint、Vitest（单元 + 组件）、Playwright e2e；三者都不依赖 master/worker 进程。
- 暗色主题在 Element Plus 下恢复原有视觉层级（背景、描边、文本、主色、语义色），不出现白底弹窗、白底表格或不可读的浅色控件。
- 迁移方式可审计：模板写法按固定规则批量替换，剩余差异由编译器与测试兜底。

**Non-Goals:**

- 不把 Options API 重写成 `<script setup>` / Composition API——迁移的是运行时，不是编程范式；逐页重写会把"框架升级"变成"业务重写"，风险与 Review 成本都不可控。
- 不迁移 Pinia：Vuex 4 仍受支持，store 结构（state/getters/mutations/actions）原样保留，减少改动面。
- 不引入 TypeScript、Storybook、视觉回归（Percy/Chromatic 类）工具。
- 不升级 Vite 大版本（仍为 5.x），不引入 `unplugin-auto-import` / `unplugin-vue-components` 按需导入——控制台是内部管理面，全量引入 Element Plus 的体积可接受，按需导入会引入额外插件与解析规则。
- 不改后端、`pkg/proto`、`docs/rpc-spec.md`、Beacons 模板、任务类型、路由下标与权限点目录。
- 不做视觉改版：布局、间距、配色以现有 `global.css` 令牌为准，只重写 Element Plus 适配层。

## Decisions

### D1. 保留 Options API，逐文件迁移

**选择**：所有页面继续使用 `export default { data(), computed, methods, mounted }`，只替换 Vue 3 不兼容的 API（`beforeDestroy`、`$set`、`$delete`、`$listeners` 等）。

**理由**：30 个 SFC 中大部分是表格 + 对话框的重复结构，Options API 在 Vue 3 中完全支持；重写为 `<script setup>` 会让 diff 覆盖每一行业务逻辑，无法区分"框架适配"与"行为改动"。保留 Options API 也让 `mixins/responsive.js`、`mapState` 等既有模式零改动。

### D2. Element Plus 全量引入 + 全局图标注册

**选择**：`app.use(ElementPlus, { size: 'small', zIndex: 3000 })`，同时把用到的 `@element-plus/icons-vue` 图标以 **PascalCase 名**与 **旧 `el-icon-*` 别名**两种名字注册到全局。

**理由**：
- 旧代码里 `icon="el-icon-refresh"` 是字符串属性。Element Plus 的 `icon` / `prefix-icon` 属性接受 `string | Component`，字符串会走 `resolveDynamicComponent`，全局注册同名组件即可让这些属性**零模板改动**继续工作。
- `<i class="el-icon-refresh">` 这类**类名图标**在 Element Plus 下没有图标字体，必须改写为 `<el-icon><Refresh /></el-icon>`；全局注册 PascalCase 名后模板不需要逐文件 import。
- 只注册实际用到的图标（约 45 个），避免把整个图标包打进产物。

### D3. 暗色主题以 Element Plus 官方暗色变量为底座

**选择**：`import 'element-plus/theme-chalk/dark/css-vars.css'`，在 `element-dark.css` 顶部把 `--el-*` 变量映射到项目 `--c2-*` 令牌（`--el-bg-color`、`--el-fill-color-*`、`--el-border-color-*`、`--el-text-color-*`、`--el-color-primary` 等），再保留少量结构选择器覆盖（输入框 wrapper、下拉浮层、表格行 hover、分页、对话框、抽屉、日期面板）。

**理由**：Element Plus 的组件颜色已全面变量化，逐条覆盖硬编码颜色既冗长又易漏；把项目令牌映射到 EP 变量能一次覆盖绝大多数组件。EP 的暗色主题还处理了 `color-scheme`、滚动条、浮层等细节。仅对变量覆盖不到的结构（如 `.el-input__wrapper` 的 box-shadow 边框、`.el-select__wrapper`、`.el-table` 的斑马纹）保留选择器。

**备选**：继续逐条覆盖 EP 的组件类名——工作量更大且升级 EP 小版本就可能失效，放弃。

### D4. 测试分层：纯函数 → 组件 → e2e

**选择**：
- **Vitest（jsdom）**：`src/api/__tests__` 的既有用例从 `node:test` 迁到 Vitest；新增 `src/components/__tests__` 与 `src/views/__tests__` 组件测试，用 `@vue/test-utils` + 全局 stub（Element Plus 组件可真实挂载）。
- **Playwright**：`e2e/` 下按模块组织，`webServer` 启动 `vite preview`（构建产物）或 `vite dev`，用 `page.route('**/api/v1/**')` 注入夹具，覆盖登录、RBAC 导航、仪表盘、主机列表、文件页、日志页与危险操作确认框。
- **不引入后端**：e2e 只验证浏览器侧行为与 API 调用形状，不 mock WebSocket 终端（终端交互已由 pty/nc 侧单测与实机验收覆盖）。

**理由**：组件测试能在秒级给出反馈，e2e 负责"构建产物 + 路由 + 权限 + 真实 DOM"的跨页回归；两者都不需要起六进程，CI 与本地都能跑。

### D5. ESLint 9 flat config，规则以"发现真实问题"为目标

**选择**：`eslint.config.js` 使用 `@eslint/js` recommended + `eslint-plugin-vue` flat/recommended，忽略 `dist/`、`node_modules/`、`e2e/` 的 Playwright 夹具；对 `vue/multi-word-component-names`、`vue/attributes-order` 等风格规则关闭或降为 warn；`no-unused-vars`、`no-undef`、`vue/no-use-v-if-with-v-for`、`vue/no-mutating-props` 等保持 error。

**理由**：全库风格重排会产生巨大且无意义的 diff；门禁的价值是拦住未定义变量、Vue 2 残留写法与真正的逻辑错误。

### D6. e2e 使用本机浏览器通道

**选择**：`playwright.config.js` 的 `use.channel` 缺省 `chrome`，可用 `E2E_CHANNEL=msedge` 覆盖；不把浏览器二进制纳入依赖安装。

**理由**：本机已安装 Chrome/Edge，`@playwright/test` 安装包不自动下载浏览器；CI 或无浏览器环境可显式 `npx playwright install chromium` 后再跑。

## Risks / Trade-offs

- **暗色主题回归**：Element Plus 的 DOM 结构与 Element UI 不同，部分页面可能出现白底控件。缓解：e2e 截图冒烟 + 逐页人工核对（本次交付附截图）；主题层集中在一个文件，便于后续修复。
- **模板批量替换误伤**：`slot-scope`、`.sync` 等替换是机械的，可能改到字符串字面量。缓解：替换后以 `vue-tsc` 之外的编译期检查（Vite build 编译全部 SFC）+ ESLint + 组件测试兜底；逐文件 review diff。
- **Element Plus 行为差异**：`el-select` 空值、`el-pagination` 事件、`el-dialog` 关闭时机、`el-table` 选择事件等语义有细微变化。缓解：组件测试覆盖分页/对话框/空态，e2e 覆盖主流程；发现差异按 EP 语义修正而不是绕过。
- **e2e 稳定性**：网络 mock 与动画可能引入 flaky。缓解：统一 `data-test` 选择器、禁用动画（`prefers-reduced-motion` 或 CSS）、等待 API 响应而不是固定 sleep。
- **体积增大**：Element Plus + 图标全量比 Element UI 略大。缓解：`manualChunks` 拆分 vendor/element/charts，`chunkSizeWarningLimit` 调整；管理面首屏可接受。

## Migration Checklist（模板级替换规则）

| Vue 2 / Element UI | Vue 3 / Element Plus |
|---|---|
| `new Vue({...}).$mount` | `createApp(App).use(...).mount` |
| `Vue.use(X)` | `app.use(X)` |
| `new VueRouter({ mode: 'hash' })` | `createRouter({ history: createWebHashHistory() })` |
| `path: '*'` | `path: '/:pathMatch(.*)*'` |
| `new Vuex.Store` | `createStore` |
| `:visible.sync="x"`（el-dialog/el-drawer/自定义弹窗） | `v-model="x"` |
| `:current-page.sync` / `:page-size.sync` | `v-model:current-page` / `v-model:page-size` |
| `slot-scope="{ row }"` | `#default="{ row }"` |
| `slot="footer"` / `slot="title"` / `slot="dropdown"` / `slot="label"` | `#footer` / `#title` / `#dropdown` / `#label` |
| `@keyup.enter.native` / `@submit.native.prevent` | `@keyup.enter` / `@submit.prevent` |
| `size="mini"` | `size="small"` |
| `type="text"`（按钮） | `link` |
| `$set(obj, k, v)` / `$delete(obj, k)` | `obj[k] = v` / `delete obj[k]` |
| `beforeDestroy` / `destroyed` | `beforeUnmount` / `unmounted` |
| `<i class="el-icon-x" />` | `<el-icon><X /></el-icon>` |
| `import { Message } from 'element-ui'` | `import { ElMessage } from 'element-plus'` |
| `el-radio-button label="v"` | `el-radio-button value="v"`（EP 2.6+） |
| `el-dropdown-menu slot="dropdown"` | `<template #dropdown>` |
