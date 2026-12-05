import { test, expect } from '@playwright/test'
import { mockConsoleApi } from './fixtures/mockApi.js'
import { submitLogin } from './support/console.js'

test.describe('登录与会话', () => {
  test('未登录访问业务页跳登录，登录后回到原目标', async ({ page }) => {
    const mock = await mockConsoleApi(page)
    await page.goto('/#/host')

    await expect(page).toHaveURL(/#\/login\?redirect=/)
    await expect(page.getByText('操作员登录')).toBeVisible()

    await submitLogin(page)
    await expect(page).toHaveURL(/#\/host/)
    expect(await page.evaluate(() => window.localStorage.getItem('xuantong_token'))).toBe('e2e-token')
    expect(mock.requests.some((r) => r.path === '/login')).toBe(true)
    expect(mock.requests.some((r) => r.path === '/user/info')).toBe(true)
  })

  test('令牌失效时清除本地会话并回登录页', async ({ page }) => {
    await page.addInitScript(() => window.localStorage.setItem('xuantong_token', 'stale-token'))
    await mockConsoleApi(page, { unauthorized: ['/user/info'] })
    await page.goto('/#/dashboard')

    await expect(page).toHaveURL(/#\/login/)
    await expect(page.getByText('会话已失效，请重新登录')).toBeVisible()
    expect(await page.evaluate(() => window.localStorage.getItem('xuantong_token'))).toBeNull()
  })

  test('退出登录调用注销接口并清除本地令牌', async ({ page }) => {
    await page.addInitScript(() => window.localStorage.setItem('xuantong_token', 'e2e-token'))
    const mock = await mockConsoleApi(page)
    await page.goto('/#/dashboard')
    await expect(page.getByText('仪表盘', { exact: true }).first()).toBeVisible()

    await page.locator('.navbar .user').click()
    await page.getByRole('menuitem', { name: /退出登录/ }).click()
    await page.getByRole('button', { name: '退出' }).click()

    await expect(page).toHaveURL(/#\/login/)
    expect(mock.requests.some((r) => r.path === '/user/logout')).toBe(true)
    expect(await page.evaluate(() => window.localStorage.getItem('xuantong_token'))).toBeNull()
  })

  test('连续 3 次口令错误后要求图片验证码，验证码通过后可登录', async ({ page }) => {
    let loginAttempts = 0
    const captchaImage =
      'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='
    const mock = await mockConsoleApi(page, {
      overrides: {
        '/login': ({ body }) => {
          loginAttempts += 1
          if (loginAttempts <= 3) {
            // 第 3 次口令错误后，服务端标记下一次需要图片验证码。
            if (loginAttempts === 3) {
              return {
                code: 403,
                message: '用户名或密码错误！',
                data: { captcha_required: true }
              }
            }
            return { code: 403, message: '用户名或密码错误！' }
          }
          if (body && body.captcha_code === 'ABC234') {
            return { code: 200, message: 'ok', data: { token: 'e2e-token' } }
          }
          return {
            code: 428,
            message: '验证码错误或已过期，请重新获取！',
            data: { captcha_required: true }
          }
        },
        '/login/captcha': ({ requests }) => {
          const issued = requests.filter((r) => r.path === '/login/captcha').length
          return {
            code: 200,
            message: 'ok',
            data: { captcha_id: 'cid-' + issued, image: captchaImage, expires_in: 180 }
          }
        }
      }
    })

    // 只等待真正的登录请求（/login/captcha 也包含 /login 前缀，不能按子串匹配）。
    const waitLogin = () =>
      page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/api/v1/login'))
    const captchaCalls = () => mock.requests.filter((r) => r.path === '/login/captcha').length

    await page.goto('/#/login')
    for (let i = 0; i < 3; i++) {
      const responded = waitLogin()
      await page.getByPlaceholder('用户名').fill('admin')
      await page.getByPlaceholder('口令').fill('bad-password')
      await page.getByRole('button', { name: /登\s*录/ }).click()
      await responded
    }

    // 第 3 次失败后登录页自动展示验证码行并取一张图。
    await expect(page.locator('.captcha-row')).toBeVisible()
    await expect(page.locator('.captcha-image')).toHaveAttribute('src', /base64,/)
    await expect.poll(captchaCalls).toBeGreaterThanOrEqual(1)

    // 错误验证码：被拒、自动换一张，用户名与口令保留。
    const wrongResponded = waitLogin()
    await page.getByPlaceholder('图片验证码').fill('WRONG1')
    await page.getByRole('button', { name: /登\s*录/ }).click()
    await wrongResponded
    await expect.poll(captchaCalls).toBeGreaterThanOrEqual(2)
    await expect(page.getByPlaceholder('用户名')).toHaveValue('admin')
    await expect(page.getByPlaceholder('口令')).toHaveValue('bad-password')

    // 正确验证码 + 正确口令：登录成功并带上验证码字段。
    const okResponded = waitLogin()
    await page.getByPlaceholder('图片验证码').fill('ABC234')
    await page.getByRole('button', { name: /登\s*录/ }).click()
    await okResponded
    await expect(page).toHaveURL(/#\/dashboard/)
    const lastLogin = mock.requests.filter((r) => r.path === '/login').pop()
    expect(lastLogin.body.captcha_code).toBe('ABC234')
    expect(lastLogin.body.captcha_id).toMatch(/^cid-/)
  })
})
