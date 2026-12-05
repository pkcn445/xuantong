import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'
import { observerUser } from './fixtures/index.js'

test.describe('导航与权限过滤', () => {
  test('管理员侧栏按固定顺序展示十个模块', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/dashboard')
    await expect(page.locator('.nav .el-menu-item').first()).toBeVisible()

    const labels = (await page.locator('.nav .el-menu-item').allInnerTexts()).map((s) => s.trim())
    expect(labels).toEqual([
      '仪表盘',
      '节点管理',
      '主机管理',
      '代理管理',
      '后门生成器',
      '文件管理',
      '执行日志',
      'MCP 服务管理',
      '用户管理',
      '角色管理'
    ])
  })

  test('观察者看不到管理模块，直接访问被守卫拦回仪表盘', async ({ page }) => {
    await openConsole(page, { user: observerUser })
    await page.goto('/#/dashboard')
    await expect(page.locator('.nav .el-menu-item').first()).toBeVisible()

    const navText = await page.locator('.nav').innerText()
    expect(navText).not.toContain('用户管理')
    expect(navText).not.toContain('角色管理')

    await page.goto('/#/user')
    await expect(page).toHaveURL(/#\/dashboard/)
    await expect(page.getByText('没有访问该页面的权限')).toBeVisible()
  })

  test('权限不足（403）只提示，不清理会话也不跳登录页', async ({ page }) => {
    await openConsole(page, { forbidden: ['/c2/worker/list'] })
    await page.goto('/#/worker')
    await expect(page).toHaveURL(/#\/worker/)
    await expect(page.getByText('权限不足').first()).toBeVisible()
    expect(await page.evaluate(() => window.localStorage.getItem('xuantong_token'))).toBe('e2e-token')
  })
})
