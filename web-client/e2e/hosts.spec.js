import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'

test.describe('主机管理', () => {
  test('会话树展示直连入口与内网子级', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    // 两个入口根 + 一个挂在其下的内网子级
    await expect(page.locator('.el-table__row')).toHaveCount(3)
    const text = await page.locator('.page').innerText()
    expect(text).toContain('3 台主机')
    expect(text).toContain('2 在线')
    expect(text).toContain('1 离线')
    expect(text).toContain('2 直连')
    expect(text).toContain('1 内网')
    expect(text).toContain('WIN-LEAF-01')
    expect(text).toContain('内网 L1')
    expect(text).toContain('psexec')
  })

  test('内网行展示父级并可跳转', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    const leafRow = page.locator('.el-table__row').filter({ hasText: 'WIN-LEAF-01' })
    await expect(leafRow).toContainText('父级 WIN-DEV-01')
    await expect(leafRow).toContainText('SMB · bind')
    await leafRow.locator('.entry-parent .parent-link').click()
    await expect(page).toHaveURL(/#\/host\/host-win-01/)
  })

  test('内网主机详情显示入口横幅并可跳父级', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host/host-leaf-01')
    const banner = page.locator('.lateral-banner')
    await expect(banner).toContainText('经父级横向链路接入')
    await expect(banner).toContainText('WIN-DEV-01（192.168.1.20）')
    await expect(banner).toContainText('SMB · bind · psexec')
    await expect(banner).toContainText('入口 192.168.1.30')
    await banner.locator('.lb-link').click()
    await expect(page).toHaveURL(/#\/host\/host-win-01/)
  })

  test('平铺视图回退到按主机分页', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    await expect(page.locator('.el-table__row')).toHaveCount(3)
    await page.locator('.el-radio-button', { hasText: '平铺' }).click()
    await expect(page.locator('.el-table__row')).toHaveCount(2)
    expect(mock.requests.some((r) => r.path === '/c2/gethostinfo')).toBe(true)
    const text = await page.locator('.page').innerText()
    expect(text).toContain('2 台主机')
    expect(text).not.toContain('内网 L1')
  })

  test('关键字搜索下推服务端并回到第一页', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    await expect(page.locator('.el-table__row')).toHaveCount(3)

    await page.getByPlaceholder('搜索 IP / 主机名 / 账户 / 备注').fill('WIN')
    await page.waitForTimeout(500)

    const query = mock.requests
      .filter((r) => r.path === '/c2/host/tree')
      .map((r) => r.url.searchParams)
      .find((p) => p.get('keyword') === 'WIN')
    expect(query).toBeTruthy()
    expect(query.get('page')).toBe('1')
  })

  test('入口筛选把 via 下推服务端', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    await expect(page.locator('.el-table__row')).toHaveCount(3)
    await page.locator('.el-radio-button', { hasText: /^内网$/ }).click()
    await expect
      .poll(() =>
        mock.requests
          .filter((r) => r.path === '/c2/host/tree')
          .map((r) => r.url.searchParams)
          .some((p) => p.get('via') === 'lateral')
      )
      .toBe(true)
    const query = mock.requests
      .filter((r) => r.path === '/c2/host/tree')
      .map((r) => r.url.searchParams)
      .find((p) => p.get('via') === 'lateral')
    expect(query.get('page')).toBe('1')
  })

  test('删除主机必须先二次确认（行内「更多」菜单）', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    const firstRow = page.locator('.el-table__row').first()

    await firstRow.getByRole('button', { name: '更多' }).click()
    await page.locator('.el-dropdown-menu:visible').getByText('删除主机').click()
    const box = page.locator('.el-message-box')
    await expect(box).toBeVisible()
    await box.getByRole('button', { name: '取消' }).click()
    expect(mock.requests.some((r) => r.path === '/c2/hostremove')).toBe(false)

    await firstRow.getByRole('button', { name: '更多' }).click()
    await page.locator('.el-dropdown-menu:visible').getByText('删除主机').click()
    await page.locator('.el-message-box').getByRole('button', { name: '确认删除' }).click()
    await expect(page.getByText('主机已移除')).toBeVisible()
    expect(mock.requests.some((r) => r.path === '/c2/hostremove')).toBe(true)
  })

  test('行操作「详情 / 更多」在同一水平线上', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    const row = page.locator('.el-table__row.row-direct').filter({ hasText: 'WIN-DEV-01' }).first()
    const detail = await row.getByRole('button', { name: '详情' }).boundingBox()
    const more = await row.getByRole('button', { name: '更多' }).boundingBox()
    expect(detail).not.toBeNull()
    expect(more).not.toBeNull()
    // Element Plus 的 .el-dropdown 默认 vertical-align: top，会让「更多」比
    // 相邻按钮高出约 5px；行内操作必须共享同一条中线。
    const detailCenter = detail.y + detail.height / 2
    const moreCenter = more.y + more.height / 2
    expect(Math.abs(detailCenter - moreCenter)).toBeLessThan(1)
  })

  test('批量操作条只在勾选主机后出现', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    await expect(page.locator('.bulk-bar')).toHaveCount(0)

    await page.locator('.el-table__body .el-checkbox').first().click()
    const bar = page.locator('.bulk-bar')
    await expect(bar).toBeVisible()
    await expect(bar).toContainText('已选')
    await expect(bar).toContainText('批量下线')

    await bar.getByRole('button', { name: '取消选择' }).click()
    await expect(page.locator('.bulk-bar')).toHaveCount(0)
  })

  test('备注点击编辑，回车保存且不整表刷新', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    // 只取直连入口行：内网子级行文本里也带父级主机名，会命中同一过滤器。
    const row = page.locator('.el-table__row.row-direct').filter({ hasText: 'WIN-DEV-01' }).first()
    await row.locator('.remark-tap').click()
    const input = row.getByPlaceholder('备注（回车保存）')
    await expect(input).toBeVisible()
    await input.fill('核心跳板')
    await input.press('Enter')
    await expect(page.getByText('备注已保存')).toBeVisible()
    const saved = mock.requests.find((r) => r.path === '/c2/setremark')
    expect(saved.body).toMatchObject({ remark: '核心跳板' })
    await expect(row.locator('.remark-tap')).toContainText('核心跳板')
  })

  test('自动刷新开关与最后刷新时间可见', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    await expect(page.locator('.listener-bar')).toContainText('自动刷新')
    await expect(page.locator('.refresh-meta')).toContainText('更新于')
  })

  test('清空筛选一键回到全部主机', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    await page.getByPlaceholder('搜索 IP / 主机名 / 账户 / 备注').fill('WIN')
    await page.waitForTimeout(500)
    const reset = page.getByRole('button', { name: '清空筛选' })
    await expect(reset).toBeVisible()
    await reset.click()
    await expect(page.getByPlaceholder('搜索 IP / 主机名 / 账户 / 备注')).toHaveValue('')
    const query = mock.requests
      .filter((r) => r.path === '/c2/host/tree')
      .map((r) => r.url.searchParams)
      .pop()
    expect(query.get('keyword')).toBeNull()
  })

  test('双击行打开主机详情', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    await page.locator('.el-table__row.row-direct').filter({ hasText: 'WIN-DEV-01' }).first().dblclick()
    await expect(page).toHaveURL(/#\/host\/host-win-01/)
  })

  test('进程浏览器展示 v2 快照与操作列', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host/host-win-01')
    await page.getByRole('button', { name: /进程浏览器/ }).click()

    const dialog = page.locator('.el-dialog').filter({ hasText: '进程浏览器' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByText('v2', { exact: true })).toBeVisible()

    // v2 快照默认进进程树（观察视图）：进程按父子关系呈现，操作入口不在树里。
    await expect(dialog.locator('.pb-tree')).toBeVisible()
    await expect(dialog.getByText('beacon.exe', { exact: true })).toBeVisible()
    await expect(dialog.getByText('cmd.exe', { exact: true })).toBeVisible()

    // 切回列表视图才出现行级操作入口。
    await dialog.locator('.el-radio-button', { hasText: '列表' }).click()
    await expect(dialog.getByRole('button', { name: '注入' }).first()).toBeVisible()
    await expect(dialog.getByRole('button', { name: '终止' }).first()).toBeVisible()
  })

  test('切换 NC 反弹主机 Tab 加载 nc 节点数据', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    await page.getByRole('tab', { name: 'NC 反弹主机' }).click()
    await expect(page.getByText('198.51.100.7', { exact: false })).toBeVisible()
    await expect(page.locator('.nc-panel .el-table__row')).toHaveCount(2)
  })

  test('主机详情把插件任务的截图标记块渲染成图片', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host/host-win-01')
    await page.getByRole('tab', { name: '指令执行' }).click()
    const box = page.locator('.log-box')
    await expect(box).toContainText('加载插件')
    await expect(box).toContainText('user   : DESKTOP\\administrator')
    await expect(box).toContainText('notepad.exe')
    // 截图标记块不按 base64 原文呈现，而是渲染成图片
    await expect(box).not.toContainText('VB-SCREENSHOT')
    const img = box.locator('.log-shot img')
    await expect(img).toHaveCount(1)
    await expect(img).toHaveAttribute('src', /^data:image\/png;base64,/)
  })

  test('文件管理等待目录回显：等待上限按休眠间隔计算且旋转指示保持转动', async ({ page }) => {
    await openConsole(page, {
      overrides: {
        // 无缓存：master 会下发 0xA4 异步任务，前端进入等待回显状态
        '/c2/getfilelist': () => ({ code: 200, message: 'ok', data: '' })
      }
    })
    // 模拟系统开启「减少动态效果」：等待指示属于状态反馈，必须继续旋转
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.goto('/#/host/host-win-01')
    await page.getByRole('tab', { name: /文件管理/ }).click()

    const wait = page.locator('.dir-wait')
    await expect(wait).toBeVisible()
    // 夹具主机 sleep_time=60 -> 2×60s + 30s = 150s
    await expect(wait).toContainText('休眠间隔 60s')
    await expect(wait).toContainText('最长 150s')
    const spinDuration = await wait
      .locator('.dw-spinner')
      .evaluate((el) => getComputedStyle(el).animationDuration)
    expect(spinDuration).toBe('0.9s')

    // Element Plus 的表格 loading 圈同样要保持转动
    const loadingSpin = page.locator('.el-table .el-loading-spinner .circular').first()
    await expect(loadingSpin).toBeVisible()
    const loadingDuration = await loadingSpin.evaluate((el) => getComputedStyle(el).animationDuration)
    expect(loadingDuration).toBe('2s')

    // 等待必须有出口：点「取消等待」立即收起等待条，不留下悬挂的轮询
    await wait.getByRole('button', { name: '取消等待' }).click()
    await expect(page.locator('.dir-wait')).toHaveCount(0)
    await expect(page.locator('.dir-stale')).toHaveCount(0)
    await expect(page.locator('.dir-error')).toContainText('已取消等待')
  })

  test('文件管理：大目录按每页 100 条分页，可过滤也可翻页', async ({ page }) => {
    const dirs = Array.from({ length: 250 }, (_, i) => `dir-${String(i).padStart(3, '0')}*0*drwxr-xr-x`)
    await openConsole(page, {
      overrides: {
        '/c2/getfilelist': () => ({ code: 200, message: 'ok', data: { path: 'C:\\', content: [dirs, []] } })
      }
    })
    await page.goto('/#/host/host-win-01')
    await page.getByRole('tab', { name: /文件管理/ }).click()

    const dirTable = page.locator('.file-table').first()
    await expect(page.locator('.dt-count')).toContainText('共 250 项')
    await expect(dirTable.locator('.el-table__row')).toHaveCount(100)

    // 过滤后只剩命中项，并回到第一页
    await page.locator('.dir-filter input').fill('dir-249')
    await expect(dirTable.locator('.el-table__row')).toHaveCount(1)
    await page.locator('.dir-filter input').fill('')
    await expect(dirTable.locator('.el-table__row')).toHaveCount(100)

    // 翻到最后一页只剩 50 条
    await page.locator('.dir-pager .btn-next').click()
    await page.locator('.dir-pager .btn-next').click()
    await expect(dirTable.locator('.el-table__row')).toHaveCount(50)
  })
})
