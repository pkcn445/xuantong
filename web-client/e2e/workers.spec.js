import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'

test.describe('节点管理', () => {
  test('按台账展示五类节点与资源摘要', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/worker')
    await expect(page.locator('.el-table__row')).toHaveCount(5)
    const text = await page.locator('.el-table').innerText()
    expect(text).toContain('http-01')
    expect(text).toContain('file-01')
    expect(text).toContain('pty-01')
    expect(text).toContain('nc-01')
    expect(text).toContain('proxy-01')
    expect(text).toContain('监听器节点')
    expect(text).toContain('文件管理节点')
    expect(text).toContain('NC 节点')
  })

  test('添加节点校验 16 位接入密钥，合法后提交', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/worker')
    await page.getByRole('button', { name: /添加节点/ }).click()
    const dialog = page.locator('.el-dialog').filter({ hasText: '添加 Worker 节点' })
    await expect(dialog).toBeVisible()

    await dialog.getByPlaceholder('如 10.10.12.11').fill('10.10.0.99')
    await dialog.getByPlaceholder('worker 启动时终端输出的 16 位密钥').fill('abc123')
    await dialog.getByRole('button', { name: '保存节点' }).click()

    await expect(dialog.getByText('接入密钥必须为 16 位字母或数字')).toBeVisible()
    expect(mock.requests.some((r) => r.path === '/c2/worker/add')).toBe(false)

    // 真实接入密钥是 16 位字母数字串（含 a-f 之外的字母），不是十六进制。
    await dialog.getByPlaceholder('worker 启动时终端输出的 16 位密钥').fill('Kx7mPq2Rst9Vw4Za')
    await dialog.getByRole('button', { name: '保存节点' }).click()

    await expect(page.getByText('节点已添加，台账已刷新')).toBeVisible()
    const add = mock.requests.find((r) => r.path === '/c2/worker/add')
    expect(add.body).toMatchObject({ ip: '10.10.0.99', key: 'Kx7mPq2Rst9Vw4Za' })
  })

  test('探活与移除入口按权限渲染', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/worker')
    await expect(page.getByRole('button', { name: '测试' }).first()).toBeVisible()
    await expect(page.getByRole('button', { name: '移除' }).first()).toBeVisible()

    await page.getByRole('button', { name: '测试' }).first().click()
    await expect(page.getByText(/探活成功|在线/).first()).toBeVisible()
  })
})
