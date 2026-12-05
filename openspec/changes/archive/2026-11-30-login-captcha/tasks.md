# Tasks

## 1. 验证码渲染包 `pkg/captcha`

- [x] 1.1 新建 `pkg/captcha/glyph.go`：内嵌 32 个字符（`23456789ABCDEFGHJKLMNPQRSTUVWXYZ`）的 5×7 点阵字形表（`#`/`.` 的 7 行字符串），提供按字符取点阵的内部函数。验证：`go build ./pkg/captcha/` 通过。
- [x] 1.2 新建 `pkg/captcha/image.go`：`RenderPNG(code string, width, height int) ([]byte, error)` 逐像素渲染——深色渐变背景、逐字符随机颜色/缩放/旋转/错切/位移、4×4 超采样抗锯齿、全图正弦位移扭曲、底层与顶层随机贝塞尔干扰曲线、细直线、噪点、边框，输出 PNG。验证：`go test ./pkg/captcha/ -run TestRender` 通过；实机图片目视清晰可辨（见 8.4）。
- [x] 1.3 新建 `pkg/captcha/store.go`：`Store` 保存 `id -> {code, expiresAt}`，提供 `Issue()`（32 位 hex 标识 + 6 位答案，强制含字母与数字）、`Verify(id, answer)`（一次性消费、大小写不敏感、常量时间比较）、过期回收与全局容量上限；内建按来源键的签发限流。验证：`go test ./pkg/captcha/ -run TestStore` 通过。

## 2. 失败计数闸门 `pkg/auth`

- [x] 2.1 新建 `pkg/auth/captcha.go`：`CaptchaGate` 按用户名统计连续口令失败，阈值 3；`Required` / `Fail` / `Reset` 三个方法；静默 30 分钟失效、条数上限与过期回收、时钟可注入以便测试。验证：`go test ./pkg/auth/ -run TestCaptchaGate` 通过。

## 3. 后端接入

- [x] 3.1 改 `internal/master/api/handler.go`：新增 `CaptchaStore *captcha.Store` / `CaptchaGate *auth.CaptchaGate` 字段（零值可用、`sync.Once` 惰性构造），`NewHandler` 直接注入。验证：`go build ./...` 通过。
- [x] 3.2 新建 `internal/master/api/captcha.go`：`LoginCaptcha` 签发 handler——按 `c.ClientIP()` 限流、渲染 PNG、回 `captcha_id` / `image` / `expires_in`，响应头 `Cache-Control: no-store`。验证：`go test ./internal/master/api/ -run TestLoginCaptchaIssue` 通过。
- [x] 3.3 改 `internal/master/api/login.go`：请求体增加 `captcha_id` / `captcha_code`；判定顺序为参数 → 冷却 → 验证码（闸门开启时）→ 口令；428 只在验证码问题出现且不进入口令比对；口令错误响应带 `data.captcha_required`；成功时同时清零闸门与限流计数；验证码失败写登录日志与失败审计但不计口令失败。验证：`go test ./internal/master/api/ -run TestLoginCaptcha` 通过。
- [x] 3.4 改 `internal/master/console.go` 与 `internal/master/api/perm.go`：注册公开路由 `POST /api/v1/login/captcha` 并把路径加入 `exemptPermPaths`。验证：`go test ./internal/master/ -run TestConsoleRoutes` 与启动期权限自检通过（实机启动日志「路由权限声明自检通过」）。

## 4. 后端测试

- [x] 4.1 `pkg/captcha/image_test.go`：PNG 可解码、尺寸固定、非纯色、字符集/长度/字母数字混合断言。验证：`go test ./pkg/captcha/` 通过。
- [x] 4.2 `pkg/captcha/store_test.go`：签发-校验往返、大小写不敏感、一次性消费、过期失效、容量上限与限流。验证：同上。
- [x] 4.3 `pkg/auth/captcha_test.go`：阈值 3、成功清零、静默失效、空用户名与并发安全。验证：`go test ./pkg/auth/` 通过。
- [x] 4.4 `internal/master/api/login_captcha_test.go`：完整 HTTP 流程——前 2 次错误无验证码要求、第 3 次错误标记需要验证码、第 4 次不带验证码返回 428 且不比对口令、错误验证码返回 428 且不增加失败计数、正确验证码 + 正确口令登录成功、成功后再登录不再要求验证码；不存在的用户名触发同样的验证码要求。验证：`go test ./internal/master/api/ -run TestLoginCaptcha -v` 通过。

## 5. 前端

- [x] 5.1 改 `web-client/src/api/request.js`：业务码非 200 时把完整响应挂到抛出的错误上（`payload` / `businessCode`），不改变原有提示与 reject 行为。验证：`npm run lint` 通过。
- [x] 5.2 改 `web-client/src/api/auth.js`：新增 `getLoginCaptcha()`（`POST /login/captcha`）。验证：`npm run lint` 通过。
- [x] 5.3 改 `web-client/src/store/index.js`：登录 action 透传 `captcha_id` / `captcha_code`（缺省空串）。验证：组件测试断言登录请求体。
- [x] 5.4 改 `web-client/src/views/login/index.vue`：需要时展示验证码行（输入框 + 图片 + 换一张），图片可点击刷新、刷新清空输入；提交带验证码字段；428 或 `captcha_required` 时自动换一张并保留用户名口令；窄屏换行不溢出。验证：`npm run lint` 与 `npm run test` 通过。

## 6. 前端测试

- [x] 6.1 新建 `web-client/src/views/login/__tests__/Login.spec.js`：初始不请求验证码；服务端标记需要时展示验证码行并自动取图；点击图片换取新图；提交登录请求体带验证码字段；验证码错误 428 后自动刷新且保留用户名口令；成功后跳转。验证：`npx vitest run src/views/login` 通过。
- [x] 6.2 改 `web-client/e2e/fixtures/mockApi.js` 与 `web-client/e2e/login.spec.js`：新增验证码签发 mock 与「连续 3 次错误后出现验证码、错误验证码被拒、正确验证码登录成功」端到端用例。验证：`npx playwright test e2e/login.spec.js` 通过（整套 43 条全绿）。

## 7. 文档

- [x] 7.1 改 `CLAUDE.md`：鉴权说明与 Web UI 小节补充「登录失败 3 次后要求 6 位图片验证码、验证码由 master 进程内签发与校验、仅影响登录接口」。验证：`grep -n "验证码" CLAUDE.md` 命中。

## 8. 构建与实机验证

- [x] 8.1 本机跑前端质量门禁：`cd web-client && npm run lint && npm run test` 全绿（205 条单测/组件测试）。
- [x] 8.2 同步源码到测试虚拟机（`root@192.168.178.155`），在 VM 上跑 `go build ./... && go vet ./... && go test ./...` 全绿（0 条 FAIL）。
- [x] 8.3 在 VM 上构建 master（前端产物同批嵌入）并部署替换 `/opt/xt-final/deploy/master/xuantong-master`，重启 `xuantong-master` 服务。验证：`systemctl is-active xuantong-master` 为 active，8080 端口可访问，启动日志「路由权限声明自检通过」。
- [x] 8.4 实机走真实登录流程：连续 3 次错误口令 → 第 3 次响应 `data.captcha_required=true`；第 4 次正确口令但不带验证码 → 428 且无 token；错误验证码 + 正确口令 → 428 且无 token；签发图片带 `Cache-Control: no-store`、有效期 180 秒；人工识图后「正确验证码 + 正确口令」→ 200 且签发令牌；随后再登录不再要求验证码（闸门清零）。真实浏览器（Chrome headless）打开 `http://192.168.178.155:8080/app/#/login` 连错 3 次后出现验证码行、自动取图、输错自动换图、输入正确验证码后进入仪表盘（截图留存）。
- [x] 8.5 跑 `openspec validate --all` 确认 delta 合法（Totals: 42 passed, 0 failed），逐项勾选本 tasks。
