# Spec Delta

## ADDED Requirements

### Requirement: 控制台前端运行在受维护的框架栈上

控制台前端 MUST 使用 Vue 3 运行时、Vue Router 4、Vuex 4 与 Element Plus 组件库；MUST NOT 再引入 Vue 2 专有的模板语法（`.sync`、`slot-scope`、`.native` 修饰符）或 Element UI 的类名图标字体。图标 MUST 来自 `@element-plus/icons-vue` 并以组件形式渲染；为兼容既有 `icon="el-icon-*"` 字符串属性，实现 MAY 在应用安装时注册旧图标名别名。控制台 MUST 保持 Options API 与现有页面结构，升级 MUST NOT 改变路由路径、权限点判定、请求路径或请求/响应字段。

#### Scenario: 页面使用 Vue 3 写法

- **WHEN** 开发者打开任一控制台页面
- **THEN** 该页面 MUST 能在 Vue 3 运行时下挂载并渲染
- **AND** MUST NOT 依赖 `Vue.set` / `Vue.delete` / `$set` / `$delete` / `beforeDestroy` 等 Vue 2 专有 API

#### Scenario: 图标不再依赖字体

- **WHEN** 任意页面渲染按钮、菜单或统计卡图标
- **THEN** 图标 MUST 由 `@element-plus/icons-vue` 的 SVG 组件渲染
- **AND** 构建产物 MUST NOT 包含 Element UI 的图标字体文件

#### Scenario: 升级不改变外部契约

- **WHEN** 前端访问 master 控制台接口
- **THEN** 请求路径、方法与请求体字段 MUST 与升级前一致
- **AND** 路由路径、`meta.perm` 权限点与 401/403 处理 MUST 与升级前一致

### Requirement: 控制台前端具备可无后端运行的质量门禁

前端工程 MUST 提供四个可独立执行的命令入口：ESLint 检查、单元测试、组件测试与端到端测试。ESLint MUST 使用 flat config 并覆盖 `src/**` 的 `.js` 与 `.vue` 文件；单元与组件测试 MUST 在 jsdom 环境中运行且 MUST NOT 依赖 master/worker 进程；端到端测试 MUST 通过拦截控制台 API 请求注入夹具，在只启动前端开发/预览服务器的条件下完成登录、导航、权限过滤与关键交互验证。

#### Scenario: 运行 lint

- **WHEN** 开发者执行 lint 命令
- **THEN** ESLint MUST 检查 `src/**` 且以 0 error 退出
- **AND** 构建产物、依赖目录与测试报告目录 MUST 被忽略

#### Scenario: 运行单元与组件测试

- **WHEN** 开发者执行测试命令且本机没有运行 master
- **THEN** 纯函数、通用组件与路由守卫用例 MUST 全部执行并通过
- **AND** 测试进程 MUST NOT 发起真实的控制台 API 请求

#### Scenario: 运行 e2e

- **WHEN** 开发者执行 e2e 命令且本机没有运行 master
- **THEN** Playwright MUST 启动前端服务器、拦截 `/api/v1/**` 并跑完登录与主流程用例
- **AND** 用例 MUST 覆盖未认证跳登录、权限不足不跳登录以及至少一个危险操作二次确认

## MODIFIED Requirements

### Requirement: 控制台构建与静态托管约束

控制台 MUST 使用 hash 路由与相对资源路径，使构建产物可在 master 的 `/<console_path>/` 子路径下直接访问；构建命令 MUST 产出包含 `index.html` 的 dist 目录；开发服务器 MUST 把 `/api/v1` 与 `/mcp` 代理到 master；构建工具链 MUST 运行在 Node 18 及以上版本，并使用 Vue 3 对应的构建插件。

#### Scenario: 部署到子路径

- **WHEN** master 以 `/<console_path>/` 提供静态资源且浏览器打开该地址
- **THEN** 前端资源按相对路径加载成功，hash 路由可直接进入各业务页

#### Scenario: 本地开发

- **WHEN** 开发者启动前端开发服务器
- **THEN** 前端的 `/api/v1` 与 `/mcp` 请求被代理到本机 master，无需额外跨域配置

#### Scenario: 生产构建

- **WHEN** 执行前端生产构建
- **THEN** dist 目录生成 `index.html` 与静态资源，供发版脚本同步到 master 的静态目录
