import { test, expect } from '@playwright/test'
import { openConsole } from './support/console.js'
import { fx } from './fixtures/mockApi.js'

const KEY = 'ab'.repeat(16)
const AUTH_URL = 'http://10.10.0.15:27006/proxy/uuid/auth?forward_id=fwd-new'

// 拓扑编排画布夹具：2 条活跃边（带流动粒子）、1 条待执行边、1 条计划验证边
const topGraph = {
  workers: [{ name: 'proxy-01', public_addr: '10.10.0.15:27006', online: true }],
  nodes: [
    { id: 'w:proxy-01', kind: 'worker', worker: 'proxy-01', name: 'proxy-01', x: 120, y: 90, meta: { public_addr: '10.10.0.15:27006', port_min: 20000, port_max: 20100 } },
    { id: 'h:host-a', kind: 'host', worker: 'proxy-01', host_id: 'host-a', name: 'WIN-ACTIVE', x: 460, y: 90, meta: { os: 'windows', local_ip: '10.0.0.11', listener: 'http-01', forward_id: 'f1', listen_port: 20001, mode: 'socks5', exit_mode: 'beacon', status: 'forwarding' } },
    { id: 'h:host-b', kind: 'host', worker: 'proxy-01', host_id: 'host-b', name: 'WIN-WAIT', x: 460, y: 240, meta: { os: 'windows', local_ip: '10.0.0.12', listener: 'http-01', forward_id: 'f2', listen_port: 20002, mode: 'port', exit_mode: 'beacon', status: 'waiting' } },
    { id: 'h:host-c', kind: 'host', worker: 'proxy-01', host_id: 'host-c', name: 'LINUX-LAT', x: 720, y: 240, meta: { os: 'linux', local_ip: '10.0.0.13', listener: 'http-01', lateral_parent: 'host-b', lateral_depth: 1, status: 'active' } },
    { id: 'plan:1', kind: 'host', worker: 'proxy-01', name: 'PLANNED-01', x: 460, y: 400, meta: { planned: true, os: 'windows', local_ip: '10.0.0.14' } }
  ],
  edges: [
    { id: 'e:attach:f1', from: 'w:proxy-01', to: 'h:host-a', kind: 'attach', status: 'active', label: '20001 → SOCKS5' },
    { id: 'e:attach:f2', from: 'w:proxy-01', to: 'h:host-b', kind: 'attach', status: 'pending', label: '20002 → 10.0.0.12:445' },
    { id: 'e:lateral:l1', from: 'h:host-b', to: 'h:host-c', kind: 'lateral', status: 'active' },
    { id: 'plan:e:probe', from: 'h:host-b', to: 'plan:1', kind: 'probe', planned: true, probe_target: '10.0.0.14:445' }
  ],
  unproxied_hosts: [],
  plan: { id: '', status: 'draft', progress: {} },
  stats: { workers: 1, hosts: 4, proxied: 1, unproxied: 0, socks5: 1, links: 1 }
}

// 代理节点在线且自述数据面地址与隧道路由；主机具备代理面能力。
const proxyWorker = {
  ...fx.workers.find((w) => w.kind === 'proxy'),
  online: true,
  last_error: '',
  public_addr: '10.10.0.15:27006',
  route_path: '/proxy/uuid',
  features: ['proxy_stream_key_v1', 'socks5_v1', 'upstream_v1', 'port_probe_v1']
}

const onlineHost = {
  ...fx.hosts[0],
  caps: 'proc_list_v2,proxy_socks_v1,proxy_stream_key_v1,proxy_relay_v1'
}

function overrides() {
  return {
    '/c2/worker/list': () => ({
      code: 200,
      message: 'ok',
      data: fx.workers.map((w) => (w.kind === 'proxy' ? proxyWorker : w))
    }),
    '/c2/gethostinfo': () => ({
      code: 200,
      message: 'ok',
      data: [onlineHost],
      total: 1,
      all: 1,
      online: 1,
      offline: 0,
      page: 1,
      page_size: 200
    }),
    '/c2/proxy/port/recommend': () => ({
      code: 200,
      message: 'ok',
      data: { port: 20005, available: true, port_min: 20000, port_max: 20100 }
    }),
    '/c2/proxy/port/check': ({ body }) => ({
      code: 200,
      message: 'ok',
      data: { port: body.listen_port, available: true, port_min: 20000, port_max: 20100 }
    }),
    '/c2/proxy/create': ({ body }) => ({
      code: 200,
      message: '转发已创建，等待后门接入',
      data: {
        forward_id: 'fwd-new',
        listen_port: body.listen_port,
        public_addr: '10.10.0.15:' + body.listen_port,
        target: body.target,
        status: 'waiting',
        mode: body.mode,
        socks5: body.mode === 'socks5',
        client_key: KEY,
        client_key_hint: '',
        client_key_auth_url: AUTH_URL
      }
    }),
    '/c2/proxy/clientkey': ({ body }) => ({
      code: 200,
      message: '已取回客户端凭据',
      data: {
        forward_id: body.forward_id,
        client_key: KEY,
        client_key_hint: '',
        client_key_auth_url: 'http://10.10.0.15:27006/proxy/uuid/auth?forward_id=' + body.forward_id
      }
    }),
    '/c2/proxy/probe': ({ body }) => ({
      code: 200,
      message: '探测成功',
      data: { forward_id: body.forward_id, target: body.target, rtt_ms: 12 }
    }),
    '/c2/proxy/top/graph': () => ({ code: 200, message: 'ok', data: topGraph })
  }
}

test.describe('代理管理', () => {
  test('列表聚合展示转发，按状态筛选', async ({ page }) => {
    await openConsole(page, { overrides: overrides() })
    await page.goto('/#/proxy')

    await expect(page.locator('.el-table__row')).toHaveCount(1)
    const text = await page.locator('.el-table').innerText()
    expect(text).toContain('10.10.0.15:20001')
    expect(text).toContain('端口转发')
    expect(text).toContain('转发中')
    expect(text).toContain('WIN-DEV-01')
    expect(text).toContain('127.0.0.1:3389')

    await page.locator('.el-radio-button', { hasText: '等待主机接入' }).click()
    await expect(page.getByText('没有匹配的代理')).toBeVisible()
    await page.locator('.el-radio-button', { hasText: '全部' }).click()
    await expect(page.locator('.el-table__row')).toHaveCount(1)
  })

  test('场景化新建：选主机、端口自动推荐、创建后展示连接方式并测试连通', async ({ page }) => {
    const mock = await openConsole(page, { overrides: overrides() })
    await page.goto('/#/proxy')

    await page.getByRole('button', { name: '新建代理' }).click()
    const dialog = page.locator('.el-dialog').filter({ hasText: '新建代理' })
    await expect(dialog).toBeVisible()
    await expect(dialog.locator('.scenario-card')).toHaveCount(4)
    await expect(dialog.locator('.scenario-card.active')).toContainText('进入主机内网')

    await dialog.locator('.host-picker .el-select').click()
    await page.locator('.el-select-dropdown__item:visible').filter({ hasText: 'WIN-DEV-01' }).click()
    await expect(dialog.locator('.port-row input')).toHaveValue('20005')

    await dialog.getByRole('button', { name: '创建' }).click()

    // 创建前会再校验一次端口，请求是异步的：等连接方式面板出现后再核对请求体
    const panel = page.locator('.el-dialog').filter({ hasText: '连接方式' })
    await expect(panel).toBeVisible()

    const create = mock.requests.find((r) => r.path === '/c2/proxy/create')
    expect(create.body).toMatchObject({
      worker: 'proxy-01',
      listener_worker: 'http-01',
      host_id: 'host-win-01',
      listen_port: 20005,
      mode: 'socks5',
      exit_mode: 'beacon',
      target: ''
    })

    await expect(panel.locator('textarea').first()).toHaveValue(
      new RegExp(`--socks5-hostname fwd-new:${KEY}@10.10.0.15:20005`)
    )
    await expect(panel.locator('textarea').nth(1)).toHaveValue(/\/proxy\/uuid\/auth\?forward_id=fwd-new/)
    await expect(panel).toContainText('60 秒')

    await panel.getByRole('button', { name: '测试' }).click()
    await expect(panel).toContainText('可达')
    await expect(panel).toContainText('12 ms')
    const probe = mock.requests.find((r) => r.path === '/c2/proxy/probe')
    expect(probe.body).toMatchObject({ worker: 'proxy-01', forward_id: 'fwd-new', target: '192.168.1.20:445' })
  })

  test('行操作「连接方式」取回凭据后展示换票命令', async ({ page }) => {
    const mock = await openConsole(page, { overrides: overrides() })
    await page.goto('/#/proxy')

    await page.getByRole('button', { name: '连接方式' }).first().click()
    const panel = page.locator('.el-dialog').filter({ hasText: '连接方式' })
    await expect(panel).toBeVisible()
    await expect(panel.locator('textarea').first()).toHaveValue(/\/proxy\/uuid\/auth\?forward_id=fwd-1/)
    await expect(panel.locator('textarea').nth(1)).toHaveValue(/mstsc \/v:10\.10\.0\.15:20001/)
    expect(mock.requests.some((r) => r.path === '/c2/proxy/clientkey')).toBe(true)
  })

  test('拓扑编排：单节点自动选中、连接线粒子动效可开关、验证目标可编辑', async ({ page }) => {
    await openConsole(page, { overrides: overrides() })
    await page.goto('/#/proxy')
    await page.locator('.el-tabs__item', { hasText: '拓扑编排' }).click()

    // 只有一个在线代理节点时自动选中，画布直接可编排
    await expect(page.getByRole('button', { name: '开始建立' })).toBeEnabled()
    await expect(page.locator('.rail-quick')).toHaveCount(0)

    // 活跃边渲染沿路径移动的粒子（2 条活跃边 × 2 颗粒子），且动的帧不同
    await expect(page.locator('.ptg-edge-flow')).toHaveCount(4)
    expect(await page.locator('.ptg-edge-flow animateMotion').count()).toBe(4)
    await expect(page.locator('.ptg-edge-glow')).toHaveCount(2)
    const clip = { x: 470, y: 300, width: 900, height: 520 }
    const frameA = await page.screenshot({ clip })
    await page.waitForTimeout(350)
    const frameB = await page.screenshot({ clip })
    expect(Buffer.compare(frameA, frameB)).not.toBe(0)

    // 画布「✦」关闭动效：粒子消失
    await page.locator('.ptg-ctrl-motion').click()
    await expect(page.locator('.proxy-top-graph')).toHaveClass(/is-motion-off/)
    await expect(page.locator('.ptg-edge-flow')).toHaveCount(0)
    await page.locator('.ptg-ctrl-motion').click()
    await expect(page.locator('.ptg-edge-flow')).toHaveCount(4)

    // 选中计划验证关系：工具条出现「验证目标」编辑框，改完标签同步
    await page.locator('.ptg-edge-label', { hasText: '10.0.0.14:445' }).click()
    const editor = page.locator('.tt-probe-input input')
    await expect(editor).toHaveValue('10.0.0.14:445')
    await editor.fill('10.0.0.14:8443')
    await page.getByRole('button', { name: '应用', exact: true }).click()
    await expect(page.locator('.ptg-edge-label', { hasText: '10.0.0.14:8443' })).toBeVisible()
  })
})
