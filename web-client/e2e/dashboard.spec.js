import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'

test.describe('仪表盘', () => {
  test('Worker 节点统计按台账类别显示在线与总数', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/dashboard')

    const rows = page.locator('.wt-item')
    await expect(rows).toHaveCount(5)

    // 每类节点的总数取自台账分类计数，在线数取自节点清单：
    // 代理节点离线，故显示 0/1。
    const counts = {}
    for (const label of ['监听器节点', 'NC 节点', '终端节点', '文件管理节点', '代理节点']) {
      const row = rows.filter({ hasText: label })
      counts[label] = (await row.locator('.wt-count').innerText()).trim()
    }
    expect(counts).toEqual({
      监听器节点: '1/1',
      'NC 节点': '1/1',
      终端节点: '1/1',
      文件管理节点: '1/1',
      代理节点: '0/1'
    })
  })
})
