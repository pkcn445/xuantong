import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'

// 页面改成标签页组织：定位内容前先切到对应页签（懒加载页签未激活时不在 DOM 里）。
async function gotoTab(page, name) {
  await page.getByRole('tab', { name }).click()
}

test.describe('后门生成器', () => {
  test('按「载荷生成 / 生成历史」两个页签分区，历史在第二个页签', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/implant')

    const tabs = page.getByRole('tab')
    await expect(tabs).toHaveCount(2)
    await expect(tabs.nth(0)).toHaveText('载荷生成')
    await expect(tabs.nth(1)).toHaveText('生成历史')

    // 首屏只有生成表单，历史表格不在 DOM 里
    await expect(page.locator('.el-table')).toHaveCount(0)

    await gotoTab(page, '生成历史')
    await expect(page.locator('.el-table')).toBeVisible()
    // 样本名在生成页的「最近生成结果」卡片里也会出现，定位到历史页签内
    const history = page.getByRole('tabpanel', { name: '生成历史' })
    await expect(history.getByText('win-x64.exe')).toBeVisible()
  })

  test('文件管理节点在页头工具条，两个页签共用同一份选择', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/implant')

    const head = page.locator('.page-head')
    await expect(head.locator('.node-select')).toHaveCount(1)
    await expect(head).toContainText('文件管理节点')

    // 生成页头部的「刷新菜单」与历史页头部的「刷新记录」按页签切换
    await expect(head.getByRole('button', { name: '刷新菜单' })).toBeVisible()
    await expect(head.getByRole('button', { name: '刷新记录' })).toHaveCount(0)

    await gotoTab(page, '生成历史')
    await expect(page.locator('.page-head').getByRole('button', { name: '刷新记录' })).toBeVisible()
    await expect(page.locator('.page-head').getByRole('button', { name: '刷新菜单' })).toHaveCount(0)
  })

  test('历史列表按样本名称过滤', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/implant')
    await gotoTab(page, '生成历史')

    const history = page.getByRole('tabpanel', { name: '生成历史' })
    await expect(history.getByText('win-x64.exe')).toBeVisible()
    await page.getByPlaceholder('按样本名称过滤').fill('不存在的名字')
    await expect(history.getByText('win-x64.exe')).toHaveCount(0)
    await expect(history.getByText('没有匹配的样本')).toBeVisible()
  })

  test('生成历史支持批量删除选中样本', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/implant')
    await gotoTab(page, '生成历史')
    const history = page.getByRole('tabpanel', { name: '生成历史' })
    await expect(history.getByText('win-x64.exe')).toBeVisible()

    const delBtn = history.getByRole('button', { name: /批量删除/ })
    await expect(delBtn).toBeDisabled()

    await history.locator('.el-table__body .el-checkbox').first().click()
    await expect(delBtn).toBeEnabled()
    await expect(delBtn).toContainText('批量删除(1)')

    await delBtn.click()
    const dialog = page.locator('.el-message-box')
    await expect(dialog).toContainText('批量删除确认')
    await expect(dialog).toContainText('样本')
    await dialog.getByRole('button', { name: '确认删除' }).click()
    await expect(page.getByText('已批量删除 1 项')).toBeVisible()
    expect(mock.requests.some((r) => r.path === '/c2/deltrojan')).toBe(true)
  })

  test('载荷类型先选后生成，底部只有一个生成入口', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/implant')

    const cards = page.locator('.payload-card')
    await expect(cards).toHaveCount(4)
    await expect(cards.nth(0)).toHaveClass(/is-selected/)
    await expect(page.getByRole('button', { name: '生成载荷' })).toBeEnabled()

    const shellcode = cards.filter({ hasText: 'Windows Shellcode' })
    await shellcode.click()
    await expect(shellcode).toHaveClass(/is-selected/)
    await expect(page.locator('.foot-summary')).toContainText('Windows Shellcode')

    await page.getByRole('button', { name: '生成载荷' }).click()
    await expect(page.getByText('生成成功！产物已保存到文件管理节点的后门产物分区')).toBeVisible()
    const req = mock.requests.find((r) => r.path === '/c2/builder/generate')
    expect(req.body.payload).toBe('shellcode')
  })

  test('不可用载荷卡片置灰并说明原因', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/implant')
    const perl = page.locator('.payload-card').filter({ hasText: 'Linux Perl 加载器' })
    await expect(perl).toBeDisabled()
    await expect(perl).toContainText('仅支持 Linux 目标')
  })

  test('特殊参数默认收起，展开后显示输入框', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/implant')
    const toggle = page.getByRole('button', { name: /展开/ })
    await expect(toggle).toBeVisible()
    await expect(page.getByPlaceholder('每行 key=value')).toBeHidden()
    await toggle.click()
    await expect(page.getByPlaceholder('每行 key=value')).toBeVisible()
  })
})
