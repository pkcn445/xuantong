import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'

// 页面改成标签页组织：定位内容前先切到对应页签（懒加载页签未激活时不在 DOM 里）。
async function gotoTab(page, name) {
  await page.getByRole('tab', { name }).click()
}

test.describe('文件管理', () => {
  test('按桶展示文件并支持切换分区', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/file')
    await expect(page.getByText('loot.zip')).toBeVisible()
    await expect(page.getByText('共 1 项', { exact: false })).toBeVisible()

    await page.locator('.el-radio-button', { hasText: '插件' }).click()
    await expect(page.getByText('whoami', { exact: true })).toBeVisible()
    await expect(page.getByText('x64 · go · 0 参数')).toBeVisible()
  })

  // 四个对象分区（文件/生成物）都要能批量删除，且各走各的删除接口
  const batchBuckets = [
    { label: '回传文件', row: 'loot.zip', api: '/c2/syncfiledel' },
    { label: '文件存储', row: 'notes.txt', api: '/c2/filedel' },
    { label: '插件', row: 'whoami', api: '/c2/delplugin' },
    { label: '后门产物', row: 'win-x64.exe', api: '/c2/deltrojan' }
  ]
  for (const bucket of batchBuckets) {
    test(`勾选${bucket.label}后可批量删除当前分区选中项`, async ({ page }) => {
      const mock = await openConsole(page)
      await page.goto('/#/file')
      if (bucket.label !== '回传文件') {
        await page.locator('.el-radio-button', { hasText: bucket.label }).click()
      }
      await expect(page.getByText(bucket.row, { exact: false }).first()).toBeVisible()

      const delBtn = page.getByRole('button', { name: /批量删除/ })
      await expect(delBtn).toBeDisabled()

      await page.locator('#pane-objects .el-table__body .el-checkbox').first().click()
      await expect(delBtn).toBeEnabled()
      await expect(delBtn).toContainText('批量删除(1)')

      await delBtn.click()
      const dialog = page.locator('.el-message-box')
      await expect(dialog).toContainText('批量删除确认')
      await expect(dialog).toContainText(bucket.label)
      await dialog.getByRole('button', { name: '确认删除' }).click()
      await expect(page.getByText('已批量删除 1 项')).toBeVisible()
      expect(mock.requests.some((r) => r.path === bucket.api)).toBe(true)
    })
  }

  test('切换分区会清空勾选，批量删除只作用于当前分区', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/file')
    const delBtn = page.getByRole('button', { name: /批量删除/ })

    await page.locator('#pane-objects .el-table__body .el-checkbox').first().click()
    await expect(delBtn).toContainText('批量删除(1)')

    await page.locator('.el-radio-button', { hasText: '插件' }).click()
    await expect(page.getByText('whoami', { exact: true })).toBeVisible()
    await expect(delBtn).toBeDisabled()
    await expect(delBtn).toContainText('批量删除(0)')

    await page.locator('#pane-objects .el-table__body .el-checkbox').first().click()
    await expect(delBtn).toContainText('批量删除(1)')
  })

  test('页面按「文件对象 / curl 上传凭证 / 凭据本」三个页签分区', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/file')

    const tabs = page.getByRole('tab')
    await expect(tabs).toHaveCount(3)
    await expect(tabs.nth(0)).toHaveText('文件对象')
    await expect(tabs.nth(1)).toHaveText('curl 上传凭证')
    await expect(tabs.nth(2)).toHaveText('凭据本')

    // 文件管理节点在页头工具条：三个页签共用同一份选择。
    const head = page.locator('.page-head')
    await expect(head.locator('.node-select')).toHaveCount(1)
    await expect(head).toContainText('文件管理节点')
  })

  test('curl 临时上传凭证独立成页签，只在生成时回显一次', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/file')
    await expect(page.getByText('loot.zip')).toBeVisible()

    await gotoTab(page, 'curl 上传凭证')
    await page.getByRole('button', { name: /申请上传 key/ }).click()
    const applyDialog = page.locator('.el-dialog').filter({ hasText: '申请临时上传凭证' })
    await expect(applyDialog).toBeVisible()
    await applyDialog.getByRole('button', { name: '申请' }).click()

    const resultDialog = page.locator('.el-dialog').filter({ hasText: '临时上传凭证已生成' })
    await expect(resultDialog).toBeVisible()
    await expect(resultDialog.getByText('ABCDEF0123456789ABCDEF0123456789', { exact: true })).toBeVisible()
    await expect(resultDialog.getByText(/curl -X POST/).first()).toBeVisible()
    expect(mock.requests.some((r) => r.path === '/c2/curlkey/create')).toBe(true)

    await resultDialog.getByRole('button', { name: '我已保存' }).click()
    await expect(resultDialog).toBeHidden()
    await expect(page.getByText('ABCDEF0123456789ABCDEF0123456789', { exact: true })).toBeHidden()
  })

  test('凭据本独立成页签，没有文件名列，明文按需取回', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/file')
    await gotoTab(page, '凭据本')

    // 凭据不是文件对象：表头不含「文件名」，凭据材料列在位。
    // 定位到凭据本页签内——对象分区页签的表还留在 DOM 里（只是被隐藏）。
    const headers = (await page.locator('#pane-cred .el-table__header th').allInnerTexts()).join('|')
    expect(headers).not.toContain('文件名')
    expect(headers).toContain('凭据材料')

    await expect(page.getByText('dom\\ops', { exact: true }).first()).toBeVisible()
    // 列表默认不带明文。
    await expect(page.getByText('S3cret!', { exact: true })).toBeHidden()

    await page.getByRole('button', { name: '明文' }).first().click()
    await expect(page.getByText('S3cret!', { exact: true }).first()).toBeVisible()
    expect(mock.requests.some((r) => r.path === '/c2/cred/get')).toBe(true)
  })

  test('凭据本页签不提供下载与批量下载入口', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/file')
    await gotoTab(page, '凭据本')

    await expect(page.getByRole('button', { name: /批量下载/ })).toHaveCount(0)
    await expect(page.getByRole('button', { name: '下载', exact: true })).toHaveCount(0)
  })

  test('凭据本支持批量删除选中凭据', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/file')
    await gotoTab(page, '凭据本')
    const pane = page.locator('#pane-cred')
    await expect(pane.getByText('dom\\ops', { exact: true }).first()).toBeVisible()

    const delBtn = pane.getByRole('button', { name: /批量删除/ })
    await expect(delBtn).toBeDisabled()

    await pane.locator('.el-table__body .el-checkbox').first().click()
    await expect(delBtn).toBeEnabled()
    await expect(delBtn).toContainText('批量删除(1)')

    await delBtn.click()
    const dialog = page.locator('.el-message-box')
    await expect(dialog).toContainText('批量删除确认')
    await expect(dialog).toContainText('凭据')
    await dialog.getByRole('button', { name: '确认删除' }).click()
    await expect(page.getByText('已批量删除 1 条')).toBeVisible()
    expect(mock.requests.some((r) => r.path === '/c2/cred/del')).toBe(true)
  })
})
