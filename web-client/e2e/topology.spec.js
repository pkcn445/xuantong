import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'

test.describe('网络拓扑与进程树', () => {
  test('网络拓扑 Tab 加载聚合并渲染带 3D 图标的关系图', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    await page.getByRole('tab', { name: '网络拓扑' }).click()

    // 请求打到聚合接口。
    await expect
      .poll(() => mock.requests.some((r) => r.path === '/c2/topology/graph'))
      .toBe(true)

    // 统计条呈现主机/链路/角色计数（限定在拓扑面板内，避免命中受控主机 Tab 的同名数字）。
    await expect(page.locator('.topology .lb-stats')).toContainText('台主机')
    await expect(page.locator('.topology .lb-stats')).toContainText('直连')
    await expect(page.locator('.topology .lb-stats')).toContainText('内网')
    await expect(page.locator('.topology .lb-stats')).toContainText('条链路')
    await expect(page.locator('.topology .lb-stats')).toContainText('活跃')

    // 关系图容器存在，节点是可直接阅读的 HTML 标签（不再是 canvas）。
    await expect(page.locator('.htg-viewport')).toBeVisible()
    await expect(page.locator('.htg-node', { hasText: 'WIN-DEV-01' })).toBeVisible()
    await expect(page.locator('.htg-node', { hasText: 'WIN-LEAF-01' })).toBeVisible()
    await expect(page.locator('.htg-node', { hasText: 'WIN-ORPHAN-01' })).toBeVisible()
    await expect(page.locator('.htg-node', { hasText: 'WIN-OFFLINE-01' })).toBeVisible()
    // 夹具里 3 条链路（活跃 / 孤儿 / 待接入）都画成 SVG 贝塞尔边。
    await expect(page.locator('.htg-edge')).toHaveCount(3)
    await expect(page.locator('.htg-edge-label').first()).toContainText('SMB · psexec')

    // 图例说明节点角色与边的状态含义。
    await expect(page.locator('.topo-legend')).toContainText('直连主机')
    await expect(page.locator('.topo-legend')).toContainText('内网主机')
    await expect(page.locator('.topo-legend')).toContainText('活跃链路')
    // 图例条目用与图上节点同源的真实图标，而不是色块。
    await expect(page.locator('.topo-legend .ico svg').first()).toBeVisible()
    // 图例图标是带渐变的等距 3D SVG（不是纯色块，也不是 2D 线稿）。
    const legendSvg = await page.locator('.topo-legend .ico svg').first().innerHTML()
    expect(legendSvg).toContain('linearGradient')
    expect(legendSvg).toContain('radialGradient')
    expect(legendSvg).toContain('vt3d-')

    // 聚焦开关存在，切到仅内网后非直连角色被淡化（位置保留）。
    const lateralRadio = page.locator('.topology .el-radio-button', { hasText: '仅内网' })
    await lateralRadio.click()
    await expect(lateralRadio.locator('input')).toBeChecked()
    await expect(page.locator('.htg-node.is-dim').first()).toBeVisible()
  })

  test('拓扑动效：活跃链路有流动粒子，✦ 可关闭并跨会话记忆', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host')
    await page.getByRole('tab', { name: '网络拓扑' }).click()
    await expect(page.locator('.htg-edge')).toHaveCount(3)

    // 活跃 / 待接入边渲染沿路径移动的 SMIL 粒子；活跃边另有呼吸底光。
    await expect(page.locator('.htg-edge-flow').first()).toBeVisible()
    expect(await page.locator('.htg-edge-flow').first().evaluate((el) => el.querySelectorAll('animateMotion').length)).toBe(1)
    expect(await page.locator('.htg-edge-glow').count()).toBeGreaterThan(0)
    // 在线节点有呼吸光晕，待接入目标是旋转虚线环。
    expect(await page.locator('.htg-halo').count()).toBeGreaterThan(0)
    await expect(page.locator('.htg-target-ring')).toHaveCount(1)

    // 关闭动效：粒子消失、偏好写入 localStorage，刷新后仍然关闭。
    await page.locator('.htg-ctrl-motion').click()
    await expect(page.locator('.topology')).toHaveClass(/is-motion-off/)
    await expect(page.locator('.htg-edge-flow')).toHaveCount(0)
    expect(await page.evaluate(() => window.localStorage.getItem('xt_host_topology_motion'))).toBe('0')

    await page.reload()
    await page.getByRole('tab', { name: '网络拓扑' }).click()
    await expect(page.locator('.topology')).toHaveClass(/is-motion-off/)

    // 再打开动效，恢复粒子。
    await page.locator('.htg-ctrl-motion').click()
    await expect(page.locator('.htg-edge-flow').first()).toBeVisible()
  })

  test('拓扑定位与悬停摘要：搜索命中、悬停看链路参数、点击跳详情', async ({ page }) => {
    const mock = await openConsole(page)
    await page.goto('/#/host')
    await page.getByRole('tab', { name: '网络拓扑' }).click()
    await expect(page.locator('.htg-node', { hasText: 'WIN-LEAF-01' })).toBeVisible()

    // 关键字定位只在本机淡化，不重新请求。
    const graphRequests = () => mock.requests.filter((r) => r.path === '/c2/topology/graph').length
    const before = graphRequests()
    await page.getByPlaceholder('定位主机 / IP / 备注').fill('LEAF')
    await expect(page.locator('.locate-hint')).toContainText('命中')
    await expect(page.locator('.htg-node.is-match')).toHaveCount(1)
    await expect(page.locator('.htg-node.is-dim').first()).toBeVisible()
    expect(graphRequests()).toBe(before)

    // 悬停内网主机：摘要展示角色 / 父级 / 链路。
    await page.locator('.htg-node', { hasText: 'WIN-LEAF-01' }).hover()
    await expect(page.locator('.htg-tip')).toContainText('内网 L1')
    await expect(page.locator('.htg-tip')).toContainText('父级')

    // 清空定位后点击直连节点进入主机详情。
    await page.getByPlaceholder('定位主机 / IP / 备注').fill('')
    await page.locator('.htg-node', { hasText: 'WIN-DEV-01' }).click()
    await expect(page).toHaveURL(/#\/host\/host-win-01/)
  })

  test('进程浏览器默认进入进程树并高亮后门进程链', async ({ page }) => {
    await openConsole(page)
    await page.goto('/#/host/host-win-01')
    await page.getByRole('button', { name: /进程浏览器/ }).click()

    const dialog = page.locator('.el-dialog').filter({ hasText: '进程浏览器' })
    await expect(dialog).toBeVisible()

    // v2 快照：默认树视图，进程以父子关系呈现。
    await expect(dialog.locator('.pb-tree')).toBeVisible()
    await expect(dialog.getByText('beacon.exe', { exact: true })).toBeVisible()
    await expect(dialog.getByText('System', { exact: true })).toBeVisible()
    await expect(dialog.getByText('cmd.exe', { exact: true })).toBeVisible()

    // 后门进程（PID 4321）带 Beacon 标记。
    await expect(dialog.locator('.pb-tree .pb-beacon')).toHaveCount(1)

    // 切回列表才出现行级操作入口（树视图是观察视图）。
    await dialog.locator('.el-radio-button', { hasText: '列表' }).click()
    await expect(dialog.getByRole('button', { name: '注入' }).first()).toBeVisible()
  })
})
