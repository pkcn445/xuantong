import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'
import { observerUser, mcpStats } from './fixtures/index.js'

// 页面改成标签页组织：定位内容前先切到对应页签（懒加载页签未激活时不在 DOM 里）。
async function gotoTab(page, name) {
  await page.getByRole('tab', { name }).click()
}

test.describe('MCP 服务管理', () => {
  test('展示服务状态、调用统计与审批记录', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/mcp')
    await expect(page.getByText('120', { exact: true }).first()).toBeVisible()
    await expect(page.getByText('89.3', { exact: false })).toBeVisible()

    await gotoTab(page, '审批与拦截')
    const approvals = page.locator('.panel').filter({ hasText: '拦截与审批记录' })
    await expect(approvals.getByText('host.cmd').first()).toBeVisible()
    await expect(approvals.getByRole('button', { name: '批准' }).first()).toBeVisible()
  })

  test('批准危险操作先二次确认再调用接口', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/mcp')
    await gotoTab(page, '审批与拦截')
    const approvals = page.locator('.panel').filter({ hasText: '拦截与审批记录' })
    await approvals.getByRole('button', { name: '批准' }).first().click()

    const box = page.locator('.el-message-box')
    await expect(box).toBeVisible()
    await expect(box).toContainText('批准后将立即')
    await box.getByRole('button', { name: '批准并执行' }).click()

    await expect(box).toBeHidden()
    const decide = mock.requests.find((r) => r.path === '/mcp/approval/decide')
    expect(decide.body).toMatchObject({ id: 'ap-1', decision: 'approve' })
  })

  test('创建 MCP key 只回显一次明文', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/mcp')
    await gotoTab(page, '调用 Key')
    await page.getByRole('button', { name: /创建 key/ }).click()

    const createDialog = page.locator('.el-dialog').filter({ hasText: '创建 MCP key' })
    await expect(createDialog).toBeVisible()
    await createDialog.getByPlaceholder(/例如：Claude Code/).fill('E2E key')
    await createDialog.getByRole('button', { name: '创建' }).click()

    const resultDialog = page.locator('.el-dialog').filter({ hasText: 'MCP key 创建成功' })
    await expect(resultDialog).toBeVisible()
    await expect(resultDialog.getByText('0123456789ABCDEF', { exact: true })).toBeVisible()

    await resultDialog.getByRole('button', { name: '我已保存' }).click()
    await expect(resultDialog).toBeHidden()
    await expect(page.getByText('0123456789ABCDEF', { exact: true })).toBeHidden()
  })

  test('观察者看不到创建 key 与审批操作', async ({ page }) => {
    await openConsole(page, { user: observerUser })
    await page.goto('/#/mcp')

    await gotoTab(page, '调用 Key')
    expect(await page.getByRole('button', { name: /创建 key/ }).count()).toBe(0)

    await gotoTab(page, '审批与拦截')
    expect(await page.getByRole('button', { name: '批准' }).count()).toBe(0)
  })

  test('危险命令模式逐条展示既有规则并可删除', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/mcp')
    await gotoTab(page, '危险命令模式')

    await expect(page.getByText('mysqldump\\s+--all-databases')).toBeVisible()
    await expect(page.getByText('递归删除（rm -r/-f）')).toBeVisible()

    await page.getByRole('button', { name: '删除' }).first().click()
    const box = page.locator('.el-message-box')
    await expect(box).toBeVisible()
    await expect(box).toContainText('mysqldump')
    await box.getByRole('button', { name: '删除' }).click()

    await expect(box).toBeHidden()
    const del = mock.requests.find((r) => r.path === '/mcp/danger/del')
    expect(del).toBeTruthy()
    expect(del.body).toMatchObject({ pattern: 'mysqldump\\s+--all-databases' })
  })

  test('危险命令模式可按条追加', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/mcp')
    await gotoTab(page, '危险命令模式')

    await page.getByPlaceholder(/mysqldump/).fill('rm -rf /')
    await page.getByRole('button', { name: '添加' }).click()

    const add = mock.requests.find((r) => r.path === '/mcp/danger/add')
    expect(add).toBeTruthy()
    expect(add.body).toMatchObject({ pattern: 'rm -rf /' })
  })

  test('内置危险模式只读，没有修改入口', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/mcp')
    await gotoTab(page, '危险命令模式')

    const builtin = page.locator('.panel').filter({ hasText: '内置危险模式' })
    await expect(builtin.getByText('递归删除（rm -r/-f）')).toBeVisible()
    expect(await builtin.getByRole('button', { name: '删除' }).count()).toBe(0)
  })

  test('只读操作员看不到追加清单', async ({ page }) => {
    await openConsole(page, { user: observerUser })
    await page.goto('/#/mcp')
    await gotoTab(page, '危险命令模式')

    await expect(page.getByText('mcp:danger')).toBeVisible()
    await expect(page.getByText('mysqldump\\s+--all-databases')).toBeHidden()
    expect(await page.getByRole('button', { name: '添加' }).count()).toBe(0)
    // 内置清单仍然可读。
    await expect(page.getByText('递归删除（rm -r/-f）')).toBeVisible()
  })

  test('按工具明细条数很多时在表格内部滚动，不撑长页面', async ({ page }) => {
    // 工具数会随版本增长（实际过百条），明细表必须限高滚动。
    const ops = Array.from({ length: 80 }, (_, i) => ({
      op_id: `host.op.${i}`,
      total: 100 - i,
      success: 90 - i,
      failure: 1,
      intercept: 0
    }))
    await openConsole(page, {
      overrides: {
        '/mcp/stats': () => ({
          code: 200,
          message: 'ok',
          data: { ...mcpStats, ops }
        })
      }
    })
    await page.goto('/#/mcp')

    const wrap = page.locator('.call-stat-body .el-table__body-wrapper .el-scrollbar__wrap').first()
    await expect(wrap).toBeVisible()
    // 表体自身出滚动条：内容远高于可视区域，可视高度仍被限制在趋势图同高附近。
    const metrics = await wrap.evaluate((el) => ({
      scroll: el.scrollHeight,
      client: el.clientHeight
    }))
    expect(metrics.scroll).toBeGreaterThan(metrics.client + 50)
    // 面板高度不被 80 行明细撑开（图表 250 + 标题/间距，远小于明细行的总高）。
    const panel = await page.locator('.call-stat-body').first().evaluate((el) => el.getBoundingClientRect().height)
    expect(panel).toBeLessThan(420)
  })
})
