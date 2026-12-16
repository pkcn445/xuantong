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

  // 资源图表是 fill 模式：高度由面板弹性决定。首屏时异步数据还没回来、面板较矮，
  // 数据到达后容器变高，图表必须跟着长高，否则下方留一块空白。
  test('资源图表随容器撑高，不留空白', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/dashboard')
    await expect(page.locator('.chart-fill canvas').first()).toBeVisible()
    // 等过一轮资源轮询，让面板高度稳定下来。
    await page.waitForTimeout(1500)

    const gap = await page.evaluate(() => {
      const wrap = document.querySelector('.chart-fill')
      const canvas = wrap.querySelector('canvas')
      return {
        wrapH: Math.round(wrap.getBoundingClientRect().height),
        canvasH: Math.round(canvas.getBoundingClientRect().height)
      }
    })
    expect(gap.wrapH).toBeGreaterThan(200)
    // 画布高度贴合容器（允许 2px 取整误差）。
    expect(Math.abs(gap.wrapH - gap.canvasH)).toBeLessThanOrEqual(2)
  })
})
