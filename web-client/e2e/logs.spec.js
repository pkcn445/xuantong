import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'
import { observerUser } from './fixtures/index.js'

test.describe('执行日志', () => {
  test('展示全局日志与操作类型筛选', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/log')
    await expect(page.locator('.el-table__row')).toHaveCount(2)
    const text = await page.locator('.el-table').innerText()
    expect(text).toContain('admin')
    expect(text).toContain('主机命令')
    expect(text).toContain('测试主机')

    await page.locator('.filter-bar .el-select').first().click()
    await page.getByRole('option', { name: '登录' }).click()
    await expect(page.locator('.filter-bar .el-select').first()).toContainText('登录')
  })

  test('清空入口只对持有 log:danger 的账号展示', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/log')
    await expect(page.getByRole('button', { name: '清空日志' })).toBeVisible()
  })

  test('观察者没有清空入口', async ({ page }) => {
    await openConsole(page, { user: observerUser })
    await page.goto('/#/log')
    await expect(page.getByText('主机命令').first()).toBeVisible()
    expect(await page.getByRole('button', { name: '清空日志' }).count()).toBe(0)
  })
})
