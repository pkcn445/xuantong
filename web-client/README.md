# 玄同控制台 WebUI

基于原型 `原型/` 的深色控制台，技术栈为 **Vue 3.5 + Vite 5 + Element Plus + ECharts**。
页面通过 master 的 `/api/v1` 控制台接口取数，文件字节流经操作员直传凭证由浏览器直连 fileworker；
NC 终端字节流经一次性操作员凭证由浏览器直连 nc_worker。

> 本版由 Vue 2.7 + Element UI 升级而来：路由、权限点、接口字段与页面行为保持不变，
> 迁移规则见 `openspec/changes/upgrade-web-vue3/design.md`。

## 环境

- Node.js 18+（项目 `mise.toml` 固定为 22）
- 本机 master 默认 `http://localhost:8080`
- e2e 默认使用本机 Chrome（`channel: chrome`），也可用 `E2E_CHANNEL=msedge`；无 Chrome 时先 `npx playwright install chromium` 并把 `E2E_CHANNEL` 置空。

```bash
mise install
cd web-client && npm install

npm run dev        # http://localhost:9528
npm run build      # 产物输出到 dist/
npm run lint       # ESLint（flat config + eslint-plugin-vue）
npm run test       # Vitest：纯函数单元测试 + 组件测试（jsdom）
npm run test:e2e   # 构建后跑 Playwright e2e（API 由页面路由拦截注入，不需要 master）
npm run test:all   # lint + unit/component + e2e
```

开发服务器把 `/api/v1` 与 `/mcp` 代理到 `VITE_PROXY_TARGET`（默认 `http://localhost:8080`）。
生产构建使用相对资源路径与 hash 路由，可直接放在 master 的 `/<console_path>/` 下。

## 质量门禁

| 入口 | 覆盖范围 | 说明 |
| --- | --- | --- |
| `npm run lint` | `src/**`、`e2e/**`、配置文件 | ESLint 9 flat config；Vue 2 残留写法（`.sync` / `slot` / `beforeDestroy`）为 error |
| `npm run test` | `src/api/__tests__`、`src/components/__tests__`、`src/router/__tests__` | Vitest + jsdom + `@vue/test-utils`，不发起真实请求 |
| `npm run test:e2e` | `e2e/*.spec.js` | Playwright 启动 `vite preview`，用 `page.route` 拦截 `/api/v1/**` 注入夹具 |

e2e 覆盖：登录 / 401 失效 / 退出、侧栏权限过滤与 403 不跳登录、仪表盘、
节点添加的 16 位密钥校验、主机列表分页与删除二次确认、NC 反弹主机 Tab、
文件桶切换与 curl 凭证一次性回显、执行日志筛选与清空权限、MCP 统计 / 审批 / key 创建。

## 页面

| 路由 | 模块 |
| --- | --- |
| `#/login` | 登录 |
| `#/dashboard` | 仪表盘：节点/主机/任务统计、master 资源、7 日趋势 |
| `#/worker` | 节点管理：http/pty/file/nc/proxy 台账、添加/探活/移除 |
| `#/host` | 主机管理：受控主机与 NC 反弹主机双 Tab；备注、终端、下线/删除 |
| `#/host/:id` | 主机详情：指令执行、任务日志、文件投递/回传/目录浏览 |
| `#/proxy` | 代理管理：端口转发列表、新建/关闭/删除/备注/重新下发 |
| `#/implant` | 后门生成器：真实编译参数、产物历史、shellcode |
| `#/file` | 文件管理：回传/文件存储/插件/后门产物分区、直传下载、上传、curl 凭证 |
| `#/log` | 执行日志：分页/筛选查询、管理员清空 |
| `#/mcp` | MCP 服务管理：服务开关、调用统计、key、审批与危险命令追加模式 |
| `#/user` / `#/role` | 用户管理与角色权限矩阵 |

## 目录约定

```text
src/
  api/             # master 接口封装与 normalize；__tests__ 为纯函数单测
  components/      # 通用组件；__tests__ 为组件测试
  layout/          # 侧栏 / 顶栏 / 响应式抽屉
  router/          # 路由表与守卫（guard.js 可单测）
  store/           # Vuex 4：会话、权限点、节点缓存
  styles/          # global.css 设计令牌；element-dark.css 为 Element Plus 暗色适配
  test/setup.js    # Vitest 全局插件与 jsdom 补齐
  views/           # 十个一级模块
e2e/
  fixtures/        # API 夹具与 mock 安装器
  support/         # 登录辅助
```

## 数据来源

- `VITE_API_BASE` 默认为 `/api/v1`，所有数据来自真实 master；原型内置的 mock 网关未随迁移保留。
- 未登录访问业务页会跳转到登录页；业务码 401 会清除本地会话并回到登录页，403 只提示、不清会话。

## 说明

- 节点接入密钥不会由 master 回显，页面只展示拨号地址、规范标识与版本；nc 节点额外展示反弹监听端口，proxy 节点额外展示转发绑定地址、对外主机与端口区间。代理转发列表不回显 16 位转发 key 与控制 WS 地址。
- 文件页按 fileworker 的逻辑分区组织，不提供目录树/新建文件夹/任意对象上传。
- 临时上传凭证只在申请响应中回显一次；列表只展示标识、申请人、有效期与状态，关闭弹窗后无法再次读取。
- 主机文件投递与回传沿用 0xA5/0xA6 一次性凭证链路，字节流不经过 master。
- NC 终端弹窗不发送 resize 控制帧；关闭弹窗只断开操作员，不终止反弹 shell（终止请用列表“下线”）。
