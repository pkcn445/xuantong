# Proposal

## Why

控制台登录是玄同唯一的口令入口，而控制台默认以**明文 HTTP** 对外提供服务（`ssl.enabled` 缺省 false）：链路上的口令没有任何传输层保护，唯一能阻止在线爆破的就是口令强度与进程内的失败计数。当前只有 `pkg/auth.LoginThrottle` 一道闸——同一「账号 + 来源」连续失败 5 次后冷却 15 分钟。它拦得住持续试错，但拦不住两件事：

1. **慢速字典攻击**：每次冷却结束后再试 4 次、再等 15 分钟，按字典逐个试口令，全程不触发任何额外成本；
2. **分布式试错**：失败计数按「账号 + 报文字段 `ip`」双键计，而 `ip` 是登录请求体里由调用方自报的（前端固定传空串、服务端归一成「未知」），改一个字段就能换一组计数键。限流可以被绕开，等于没有。

口令强度规则（长度 ≥ 8、不等于公开默认值）只能排除最差的几个口令，无法保证不可枚举。一旦账号被在线爆破成功，master 的会话令牌直接等于整个平台的控制权（用户库、worker 台账、文件节点、后门编排都在它后面）。

不做的后果：控制台继续只靠「口令 + 可绕开的失败计数」把门，一个持续运行的字典任务就能在无人察觉的情况下拿到管理员口令，而审计日志里只会留下一串看似正常的登录失败记录。

## What Changes

- **新增公开接口** `POST /api/v1/login/captcha`：签发一张 6 位字母数字图片验证码，返回 `captcha_id`、`data:image/png;base64` 形式的图片与有效期；响应带 `Cache-Control: no-store`。按来源 IP 令牌桶限流，并对全局未消费验证码数量设上限，避免被用来刷图片生成。
- **新增失败计数闸门**：按用户名统计**连续口令失败次数**，达到 3 次后，该用户名后续每次登录都必须携带并通过图片验证码；登录成功清零，静默 30 分钟后自动失效。计数只在 master 进程内存，master 重启即清空（与既有失败限流同一取舍）。
- **登录接口扩展**（`POST /api/v1/login`）：请求体新增 `captcha_id` / `captcha_code`；失败响应 `data` 新增 `captcha_required` 布尔（前端据此展示验证码行）。需要验证码但未提供、或验证码错误/过期时返回业务码 **428**，并且**不校验口令**——验证码不通过时口令根本不会被比对，不产生任何口令正确与否的侧信道。
- **验证码校验语义**：服务端只保存答案与过期时间，不保存图片；验证码一次性使用（无论答对答错，校验即消费）、有效期 3 分钟、大小写不敏感、常量时间比较。验证码错误计入登录日志但**不计入口令失败次数**（避免攻击者靠猜验证码把账号拖进冷却）。
- **验证码图片**：6 位、字符集 `23456789ABCDEFGHJKLMNPQRSTUVWXYZ`（排除 0/O/1/I/L 等易混字符），强制至少含一个字母与一个数字；240×80 PNG，深色背景 + 每字符随机旋转/错切/偏移/颜色 + 全图正弦扭曲 + 干扰曲线/直线/噪点/边框。服务端只用标准库 `image` / `image/png` 绘制，不引入字体、图像处理等新依赖（离线 `vendor/` 构建不受影响）。
- **控制台登录页**：仅在服务端要求时出现验证码行（输入框 + 图片 + 「换一张」），图片可点击刷新；提交时带上 `captcha_id` / `captcha_code`；业务码 428 时清空输入并自动刷新一张；窄屏下验证码行换行不溢出。
- **文档同步**：`CLAUDE.md` 的鉴权/Web UI 描述补充登录验证码；`openspec/specs/auth-session` 与 `openspec/specs/console-webui` 的行为增量写入本次变更的 delta，归档时合并。

## Capabilities

### New Capabilities

无。登录验证码是既有鉴权域的一部分，归入 `auth-session`；登录页展示归入 `console-webui`。

### Modified Capabilities

- `auth-session`：新增「登录失败达阈值后强制图片验证码」「图片验证码的签发与校验」「验证码图片内容与干扰」三组 requirement；既有 requirement 的令牌结构、签名方式、会话有效期、失败语义统一（不暴露账号存在性）均不变，验证码校验失败与口令错误必须保持同一种对外失败语义。
- `console-webui`：新增「登录页在服务端要求时展示图片验证码」requirement；既有「控制台访问必须先登录并携带会话令牌」的跳转与令牌行为不变。

## Impact

**受影响的进程**：仅 master（控制台 HTTP API、登录鉴权域、控制台前端）。五类 worker 与后门模板、`sdk/proto`、`sdk/spec/`、`docs/rpc-spec.md` **不受影响**——本次不触碰任何 RPC、路由下标、任务类型、token 传输位置与桶权限。

**受影响的代码/文件**：
- `pkg/captcha/`（新增）：`glyph.go`（32 个字形的 5×7 点阵表）、`image.go`（PNG 渲染：背景、逐字变换、正弦扭曲、干扰线/噪点、边框）、`store.go`（一次性验证码存储 + 签发限流 + 回收）。
- `pkg/auth/captcha.go`（新增）：`CaptchaGate` 连续失败计数闸门（阈值 3、成功清零、静默 30 分钟失效、条数上限）。
- `internal/master/api/login.go`：登录流程接入闸门与验证码校验，失败响应带 `captcha_required`，新增 428 语义。
- `internal/master/api/captcha.go`（新增）：验证码签发 handler。
- `internal/master/api/handler.go`：`CaptchaStore` / `CaptchaGate` 依赖（零值可用、惰性构造，既有测试的 `&Handler{}` 装配不受影响）。
- `internal/master/console.go`：注册 `POST /api/v1/login/captcha`（公开路由）。
- `internal/master/api/perm.go`：`exemptPermPaths` 增加 `/api/v1/login/captcha`，否则启动期权限自检拒绝启动。
- 后端测试：`pkg/captcha/*_test.go`、`pkg/auth/captcha_test.go`、`internal/master/api/login_captcha_test.go`。
- 前端：`web-client/src/api/request.js`（业务失败时把完整响应挂到 error 上，登录页据此读 `captcha_required`）、`web-client/src/api/auth.js`（`getLoginCaptcha`）、`web-client/src/store/index.js`（登录透传验证码字段）、`web-client/src/views/login/index.vue`（验证码行与交互）、`web-client/src/views/login/__tests__/Login.spec.js`（新增）、`web-client/e2e/login.spec.js` + `e2e/fixtures/mockApi.js`（验证码流程用例）。
- 文档：`CLAUDE.md`（鉴权与 Web UI 小节）。

**协议面**：不涉及 RPC / 后门模板 / `sdk/spec`。前端与 master 同批交付（前端内嵌进 master 二进制），接口为 additive：旧前端不带验证码字段时行为与今天一致，只有在失败达阈值后才会收到 428 并提示重新登录（升级窗口内旧页面必须刷新一次控制台资源，与既有「前端内嵌、同批升级」的发布口径一致）。

**安全取舍**：验证码只抬高自动化试错的单位成本，不承诺对抗专业 OCR/打码平台；它补的是既有失败限流被绕过与慢速试错这两个缺口，不替代口令强度与 TLS 部署建议。
