import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言聚合拉取、场景化创建载荷、凭据取回、探测与诊断的只读调用
const listProxyForwards = vi.fn()
const createProxyForward = vi.fn()
const getProxyClientKey = vi.fn()
const recommendProxyPort = vi.fn()
const checkProxyPort = vi.fn()
const listProxyUpstreamLinks = vi.fn()
const probeProxyForward = vi.fn()
const listAllHosts = vi.fn()
const getHost = vi.fn()
const getTaskLog = vi.fn()

vi.mock('@/api/proxy', () => ({
  listProxyForwards: (...a) => listProxyForwards(...a),
  createProxyForward: (...a) => createProxyForward(...a),
  getProxyClientKey: (...a) => getProxyClientKey(...a),
  closeProxyForward: vi.fn(),
  removeProxyForward: vi.fn(),
  setProxyRemark: vi.fn(),
  redispatchProxyForward: vi.fn(),
  recommendProxyPort: (...a) => recommendProxyPort(...a),
  checkProxyPort: (...a) => checkProxyPort(...a),
  listProxyUpstreamLinks: (...a) => listProxyUpstreamLinks(...a),
  probeProxyForward: (...a) => probeProxyForward(...a),
  // 页面内挂载的编排面板需要的接口（本文件不激活编排页签，仅保证 import 可用）
  getProxyTopGraph: vi.fn(),
  saveProxyTopPlan: vi.fn(),
  runProxyTop: vi.fn(),
  getProxyTopStatus: vi.fn(),
  abortProxyTop: vi.fn(),
  restoreProxyTop: vi.fn()
}))

vi.mock('@/api/hosts', () => ({
  listAllHosts: (...a) => listAllHosts(...a),
  getHost: (...a) => getHost(...a),
  getTaskLog: (...a) => getTaskLog(...a)
}))

import ProxyManage from '../index.vue'

const KEY = 'ab'.repeat(16)
const AUTH_URL = 'http://10.0.0.9:27006/proxy/uuid/auth?forward_id=f1'

const proxyA = {
  id: 'proxy-a',
  name: 'proxy-a',
  kind: 'proxy',
  online: true,
  publicAddr: '10.0.0.9:27006',
  forwardPublicHost: '10.0.0.9',
  portMin: 20000,
  portMax: 20100
}
const proxyB = {
  id: 'proxy-b',
  name: 'proxy-b',
  kind: 'proxy',
  online: true,
  publicAddr: '10.0.0.8:27006',
  forwardPublicHost: '10.0.0.8',
  portMin: 20000,
  portMax: 20100
}
const listenerA = { id: 'listener-a', name: 'listener-a', kind: 'listener', online: true }

function makeStore(permissions = [], workers = [proxyA, proxyB, listenerA]) {
  return createStore({
    state: {
      mobile: false,
      tablet: false,
      user: { name: 'admin', permissions },
      workers
    },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key),
      workerByName: (s) => (name) => s.workers.find((w) => w.name === name) || null,
      listeners: (s) => s.workers.filter((w) => w.kind === 'listener'),
      proxyNodes: (s) => s.workers.filter((w) => w.kind === 'proxy')
    },
    actions: {
      ensureWorkers: (ctx) => ctx.state.workers
    }
  })
}

// 固定目标 / 后门出口 / 等待主机接入（proxy-a）
const portRow = {
  id: 'f1',
  worker: 'proxy-a',
  listenerWorker: 'listener-a',
  hostId: 'h1',
  hostName: 'WIN7',
  hostIp: '10.1.2.3',
  hostOs: 'windows',
  listenPort: 20001,
  target: '10.1.2.3:3389',
  status: 'waiting',
  publicAddr: '10.0.0.9:20001',
  mode: 'port',
  modeLabel: '固定目标',
  socks5: false,
  exitMode: 'beacon',
  exitLabel: '后门出口',
  relayTransport: 'direct',
  relayLabel: '直拨',
  activeConns: 0,
  bytesIn: 0,
  bytesOut: 0,
  remark: '',
  lastError: '',
  createdAtText: '2026-12-04 10:00:00',
  createdBy: 'admin'
}

// SOCKS5 / 级联出口 / 转发中（proxy-b）
const socks5Row = {
  ...portRow,
  id: 'f2',
  worker: 'proxy-b',
  hostId: 'h2',
  hostName: 'KALI',
  hostIp: '10.1.2.4',
  hostOs: 'linux',
  listenPort: 20002,
  target: '-',
  status: 'forwarding',
  publicAddr: '10.0.0.8:20002',
  mode: 'socks5',
  modeLabel: 'SOCKS5',
  socks5: true,
  exitMode: 'upstream',
  exitLabel: '上游互联通道',
  upstreamLinkName: 'proxy-b',
  activeConns: 2,
  bytesIn: 1024,
  bytesOut: 2048
}

const onlineHost = {
  id: 'h1',
  hostname: 'WIN7',
  localIp: '10.1.2.3',
  osType: 'windows',
  online: true,
  capsList: ['proxy_socks_v1', 'proxy_stream_key_v1'],
  entry: 'direct',
  depth: 0
}

function messageMock() {
  const fn = vi.fn()
  fn.error = vi.fn()
  fn.success = vi.fn()
  fn.warning = vi.fn()
  fn.info = vi.fn()
  return fn
}

function routerMock() {
  return { push: vi.fn(), replace: vi.fn() }
}

async function mountPage(permissions = ['proxy:danger'], opts = {}) {
  const wrapper = mount(ProxyManage, {
    global: {
      plugins: [makeStore(permissions, opts.workers)],
      mocks: {
        $message: messageMock(),
        $confirm: vi.fn(() => Promise.resolve()),
        $prompt: vi.fn(() => Promise.resolve({ value: opts.promptValue ?? '10.1.2.3:445' })),
        $route: { query: opts.query || {} },
        $router: routerMock()
      }
    }
  })
  await flushPromises()
  return wrapper
}

function renderedValues() {
  return [...document.body.querySelectorAll('input, textarea')].map((el) => el.value).join('\n')
}

// 填好一个可提交的新建表单（绕过弹窗交互，直接给页面状态）
function fillForm(wrapper, overrides = {}) {
  wrapper.vm.form = {
    scenario: 'socks',
    worker: 'proxy-a',
    hostId: 'host-1',
    listenPort: 20001,
    target: '',
    remark: '',
    mode: 'socks5',
    exitMode: 'beacon',
    relayTransport: 'direct',
    upstreamLinkId: '',
    ...overrides
  }
  wrapper.vm.hostListener = overrides.hostListener ?? 'listener-a'
}

beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  sessionStorage.clear()
  document.body.innerHTML = ''
  listProxyForwards.mockImplementation(async (name) => (name === 'proxy-a' ? [portRow] : [socks5Row]))
  listProxyUpstreamLinks.mockResolvedValue([])
  listAllHosts.mockResolvedValue([onlineHost])
  getHost.mockResolvedValue(onlineHost)
  getTaskLog.mockResolvedValue([])
  recommendProxyPort.mockResolvedValue({
    port: 20005,
    available: true,
    reason: '',
    portMin: 20000,
    portMax: 20100
  })
  checkProxyPort.mockResolvedValue({
    port: 20001,
    available: true,
    reason: '',
    portMin: 20000,
    portMax: 20100
  })
  getProxyClientKey.mockImplementation(async (worker, id) => ({
    forwardId: id,
    clientKey: KEY,
    hint: '先换票再连端口',
    authUrl: AUTH_URL,
    message: '已取回客户端凭据'
  }))
})

afterEach(() => {
  vi.useRealTimers()
})

describe('ProxyManage 页面结构与权限', () => {
  it('渲染「代理列表 / 拓扑编排」两个页签', async () => {
    const wrapper = await mountPage()
    const html = wrapper.html()
    expect(html).toContain('代理列表')
    expect(html).toContain('拓扑编排')
  })

  it('列表渲染不含客户端凭据', async () => {
    const wrapper = await mountPage()
    expect(wrapper.html()).not.toContain(KEY)
    expect(renderedValues()).not.toContain(KEY)
  })

  it('「连接方式」与「新建代理」仅在具备 proxy:danger 时可见', async () => {
    const buttons = (w, text) => w.findAll('button').filter((b) => b.text() === text)
    const danger = await mountPage(['proxy:danger'])
    expect(buttons(danger, '连接方式')).toHaveLength(2)
    expect(buttons(danger, '新建代理')).toHaveLength(1)

    const viewer = await mountPage(['proxy:view'])
    expect(buttons(viewer, '连接方式')).toHaveLength(0)
    expect(buttons(viewer, '新建代理')).toHaveLength(0)
    // 只读账号仍可测试连通
    expect(buttons(viewer, '测试连通')).toHaveLength(2)
  })
})

describe('ProxyManage 列表聚合与列', () => {
  it('「全部代理节点」并行拉取各节点并合并', async () => {
    const wrapper = await mountPage()
    expect(listProxyForwards.mock.calls.map((c) => c[0]).sort()).toEqual(['proxy-a', 'proxy-b'])
    expect(wrapper.vm.all.map((r) => r.id).sort()).toEqual(['f1', 'f2'])
    expect(wrapper.vm.nodeErrors).toEqual([])
  })

  it('单节点读取失败按节点名提示，且不清空其余节点', async () => {
    listProxyForwards.mockImplementation(async (name) => {
      if (name === 'proxy-a') return [portRow]
      throw new Error('代理节点不可用')
    })
    const wrapper = await mountPage()
    expect(wrapper.vm.all.map((r) => r.id)).toEqual(['f1'])
    expect(wrapper.vm.nodeErrors).toEqual([{ worker: 'proxy-b', message: '代理节点不可用' }])
    expect(wrapper.html()).toContain('代理节点 proxy-b 读取失败')
  })

  it('选择单个代理节点后只拉该节点', async () => {
    const wrapper = await mountPage()
    listProxyForwards.mockClear()
    wrapper.vm.nodeId = 'proxy-b'
    await wrapper.vm.onNodeChange()
    await flushPromises()
    expect(listProxyForwards.mock.calls.map((c) => c[0])).toEqual(['proxy-b'])
    expect(wrapper.vm.all.map((r) => r.id)).toEqual(['f2'])
  })

  it('列收敛：状态白话、模式标记、出口白话与主机链接', async () => {
    const wrapper = await mountPage()
    const html = wrapper.html()
    expect(html).toContain('等待主机接入')
    expect(html).toContain('转发中')
    expect(html).toContain('SOCKS5')
    expect(html).toContain('端口转发')
    expect(html).toContain('动态目标（客户端指定）')
    expect(html).toContain('10.1.2.3:3389')
    expect(html).toContain('经主机后门拨出')
    expect(html).toContain('级联 → proxy-b')
    // 不再有监听器节点、创建时间独立列
    expect(wrapper.findAll('.el-table__header th').map((th) => th.text()).filter(Boolean)).toEqual([
      '状态',
      '访问入口',
      '通向',
      '主机',
      '连接 / 流量',
      '备注',
      '操作'
    ])

    const hostLink = wrapper.findAll('button').find((b) => b.text() === 'WIN7')
    await hostLink.trigger('click')
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith('/host/h1')
  })
})

describe('ProxyManage 空状态与自动刷新', () => {
  it('空状态按「无代理节点 / 无转发 / 筛选无结果」分别引导', async () => {
    const noNode = await mountPage(['proxy:danger'], { workers: [listenerA] })
    expect(noNode.html()).toContain('还没有代理节点')
    expect(noNode.html()).toContain('去节点管理')

    listProxyForwards.mockResolvedValue([])
    const noForward = await mountPage()
    expect(noForward.html()).toContain('还没有代理')

    listProxyForwards.mockImplementation(async () => [portRow])
    const noMatch = await mountPage()
    noMatch.vm.query.keyword = 'zzz'
    await noMatch.vm.$nextTick()
    expect(noMatch.html()).toContain('没有匹配的代理')
    noMatch.vm.clearFilter()
    await noMatch.vm.$nextTick()
    expect(noMatch.html()).not.toContain('没有匹配的代理')
  })

  it('页面可见且无弹窗时每 5 秒静默刷新；弹窗打开或页面不可见时暂停', async () => {
    vi.useFakeTimers()
    const wrapper = await mountPage()
    const before = listProxyForwards.mock.calls.length
    expect(before).toBe(2)

    vi.advanceTimersByTime(5000)
    await flushPromises()
    expect(listProxyForwards.mock.calls.length).toBe(before + 2)

    wrapper.vm.dialogVisible = true
    vi.advanceTimersByTime(15000)
    await flushPromises()
    expect(listProxyForwards.mock.calls.length).toBe(before + 2)

    wrapper.vm.dialogVisible = false
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' })
    vi.advanceTimersByTime(15000)
    await flushPromises()
    expect(listProxyForwards.mock.calls.length).toBe(before + 2)
    delete document.visibilityState
  })

  it('聚合视图下代理节点超过 5 个时刷新间隔降到 10 秒', async () => {
    vi.useFakeTimers()
    const many = Array.from({ length: 6 }, (_, i) => ({ ...proxyA, id: 'proxy-' + i, name: 'proxy-' + i }))
    await mountPage(['proxy:danger'], { workers: [...many, listenerA] })
    const before = listProxyForwards.mock.calls.length
    vi.advanceTimersByTime(5000)
    await flushPromises()
    expect(listProxyForwards.mock.calls.length).toBe(before)
    vi.advanceTimersByTime(5000)
    await flushPromises()
    expect(listProxyForwards.mock.calls.length).toBe(before + 6)
  })
})

describe('ProxyManage 场景化新建', () => {
  it('打开弹窗默认「进入主机内网」并自动推荐端口', async () => {
    const wrapper = await mountPage()
    await wrapper.vm.openCreate()
    await flushPromises()

    expect(recommendProxyPort).toHaveBeenCalledWith('proxy-a')
    expect(wrapper.vm.form.scenario).toBe('socks')
    expect(wrapper.vm.form.mode).toBe('socks5')
    expect(wrapper.vm.form.exitMode).toBe('beacon')
    expect(wrapper.vm.form.listenPort).toBe(20005)
    expect(wrapper.vm.formPortMin).toBe(20000)
    expect(wrapper.vm.formPortMax).toBe(20100)
    expect(wrapper.vm.portOk).toBe(true)
  })

  it('端口失焦校验：不可用显示行内错误并禁用创建', async () => {
    checkProxyPort.mockResolvedValue({
      port: 20001,
      available: false,
      reason: '端口已被节点自身占用',
      portMin: 20000,
      portMax: 20100
    })
    const wrapper = await mountPage()
    await wrapper.vm.openCreate()
    await flushPromises()

    wrapper.vm.form.listenPort = 20001
    wrapper.vm.checkedPort = 0
    await wrapper.vm.onPortBlur()
    await flushPromises()

    expect(checkProxyPort).toHaveBeenCalledWith('proxy-a', 20001)
    expect(wrapper.vm.portError).toContain('端口已被节点自身占用')
    expect(wrapper.vm.portOk).toBe(false)
    expect(wrapper.vm.createDisabled).toBe(true)
  })

  it('场景①进入主机内网：提交 socks5/beacon，不带目标', async () => {
    createProxyForward.mockResolvedValue({ forward_id: 'f9', mode: 'socks5', public_addr: '10.0.0.9:20005' })
    const wrapper = await mountPage()
    fillForm(wrapper)
    await wrapper.vm.submitCreate()
    await flushPromises()

    expect(checkProxyPort).toHaveBeenCalledWith('proxy-a', 20001)
    const payload = createProxyForward.mock.calls[0][0]
    expect(payload.mode).toBe('socks5')
    expect(payload.exit_mode).toBe('beacon')
    expect(payload.target).toBe('')
    expect(payload.listener_worker).toBe('listener-a')
    expect(payload.host_id).toBe('host-1')
    expect(payload.relay_transport).toBe('direct')
  })

  it('场景②访问指定服务：提交 port/beacon 与目标地址', async () => {
    createProxyForward.mockResolvedValue({ forward_id: 'f9', mode: 'port', public_addr: '10.0.0.9:20001' })
    const wrapper = await mountPage()
    await wrapper.vm.openCreate()
    await flushPromises()
    wrapper.vm.onScenarioChange('port')
    expect(wrapper.vm.form.mode).toBe('port')
    expect(wrapper.vm.form.exitMode).toBe('beacon')
    wrapper.vm.form.target = '10.1.2.3:3389'
    wrapper.vm.form.hostId = 'host-1'
    wrapper.vm.hostListener = 'listener-a'
    await wrapper.vm.submitCreate()
    await flushPromises()

    const payload = createProxyForward.mock.calls[0][0]
    expect(payload.mode).toBe('port')
    expect(payload.exit_mode).toBe('beacon')
    expect(payload.target).toBe('10.1.2.3:3389')
  })

  it('场景③代理节点直出：不需要主机', async () => {
    createProxyForward.mockResolvedValue({ forward_id: 'f9', mode: 'socks5', public_addr: '10.0.0.9:20007' })
    const wrapper = await mountPage()
    await wrapper.vm.openCreate()
    await flushPromises()
    wrapper.vm.onScenarioChange('worker')
    expect(wrapper.vm.needsHost).toBe(false)
    wrapper.vm.form.listenPort = 20007
    await wrapper.vm.submitCreate()
    await flushPromises()

    const payload = createProxyForward.mock.calls[0][0]
    expect(payload.mode).toBe('socks5')
    expect(payload.exit_mode).toBe('worker')
    expect(payload.listener_worker).toBe('')
    expect(payload.host_id).toBe('')
  })

  it('场景④多节点级联：加载通道并提交 upstream_link_id', async () => {
    listProxyUpstreamLinks.mockResolvedValue([{ id: 'l1', name: 'to-proxy-b', peerAddr: '10.0.0.8:30002' }])
    createProxyForward.mockResolvedValue({ forward_id: 'f10', mode: 'port', public_addr: '10.0.0.9:20008' })
    const wrapper = await mountPage()
    await wrapper.vm.openCreate()
    await flushPromises()
    wrapper.vm.onScenarioChange('upstream')
    await flushPromises()
    expect(listProxyUpstreamLinks).toHaveBeenCalledWith('proxy-a')

    wrapper.vm.form.upstreamLinkId = 'l1'
    wrapper.vm.form.mode = 'port'
    wrapper.vm.form.target = '10.1.2.3:22'
    wrapper.vm.form.listenPort = 20008
    await wrapper.vm.submitCreate()
    await flushPromises()

    const payload = createProxyForward.mock.calls[0][0]
    expect(payload.exit_mode).toBe('upstream')
    expect(payload.upstream_link_id).toBe('l1')
    expect(payload.host_id).toBe('')
  })

  it('缺少主机、目标或级联通道时不提交', async () => {
    const wrapper = await mountPage()
    fillForm(wrapper, { hostId: '' })
    await wrapper.vm.submitCreate()
    fillForm(wrapper, { mode: 'port', target: '' })
    await wrapper.vm.submitCreate()
    fillForm(wrapper, { exitMode: 'upstream', upstreamLinkId: '' })
    await wrapper.vm.submitCreate()
    expect(createProxyForward).not.toHaveBeenCalled()
    expect(wrapper.vm.$message.error).toHaveBeenCalledTimes(3)
  })

  it('端口可用性在提交前再校验一次，不可用则不创建', async () => {
    checkProxyPort.mockResolvedValue({
      port: 20001,
      available: false,
      reason: '创建前端口已被占用',
      portMin: 20000,
      portMax: 20100
    })
    const wrapper = await mountPage()
    fillForm(wrapper)
    await wrapper.vm.submitCreate()
    await flushPromises()

    expect(createProxyForward).not.toHaveBeenCalled()
    expect(wrapper.vm.portError).toContain('创建前端口已被占用')
  })

  it('复制为新代理：以该行的主机、目标与模式预填弹窗', async () => {
    const wrapper = await mountPage()
    await wrapper.vm.openCreate({ from: portRow })
    await flushPromises()
    expect(wrapper.vm.form.scenario).toBe('port')
    expect(wrapper.vm.form.mode).toBe('port')
    expect(wrapper.vm.form.exitMode).toBe('beacon')
    expect(wrapper.vm.form.hostId).toBe('h1')
    expect(wrapper.vm.hostListener).toBe('listener-a')
    expect(wrapper.vm.form.target).toBe('10.1.2.3:3389')
    expect(wrapper.vm.form.remark).toBe('')
  })
})

describe('ProxyManage 连接方式与连通性测试', () => {
  it('创建成功后自动打开连接方式面板，关闭后清空凭据', async () => {
    createProxyForward.mockResolvedValue({
      forward_id: 'f9',
      client_key: KEY,
      clientKeyAuthUrl: AUTH_URL,
      public_addr: '10.0.0.9:20001',
      mode: 'socks5',
      target: '-'
    })
    const wrapper = await mountPage()
    fillForm(wrapper)
    await wrapper.vm.submitCreate()
    await flushPromises()

    expect(wrapper.vm.connVisible).toBe(true)
    expect(wrapper.vm.conn.clientKey).toBe(KEY)
    expect(wrapper.vm.conn.authUrl).toBe(AUTH_URL)
    expect(wrapper.vm.conn.status).toBe('waiting')
    expect(renderedValues()).toContain(AUTH_URL)

    wrapper.vm.onConnVisible(false)
    await flushPromises()
    expect(wrapper.vm.conn).toBeNull()
    expect(localStorage.length).toBe(0)
    expect(sessionStorage.length).toBe(0)
  })

  it('行操作「连接方式」先取回凭据再展示', async () => {
    const wrapper = await mountPage()
    await wrapper.vm.openConn(portRow)
    await flushPromises()

    expect(getProxyClientKey).toHaveBeenCalledWith('proxy-a', 'f1')
    expect(wrapper.vm.connVisible).toBe(true)
    expect(wrapper.vm.conn.clientKey).toBe(KEY)
    expect(wrapper.vm.conn.authUrl).toBe(AUTH_URL)
    expect(wrapper.vm.conn.mode).toBe('port')
    wrapper.vm.onConnVisible(false)
  })

  it('面板内测试连通：成功显示时延，失败显示可读原因', async () => {
    probeProxyForward.mockResolvedValue({ forwardId: 'f2', target: '10.1.2.3:445', rttMs: 12 })
    const wrapper = await mountPage()
    await wrapper.vm.openConn(socks5Row)
    await wrapper.vm.runProbe('10.1.2.3:445')
    expect(probeProxyForward).toHaveBeenCalledWith('proxy-b', 'f2', '10.1.2.3:445')
    expect(wrapper.vm.probe.ok).toBe(true)
    expect(wrapper.vm.probe.message).toContain('12 ms')

    probeProxyForward.mockRejectedValue(new Error('目标不可达'))
    await wrapper.vm.runProbe('10.1.2.3:445')
    expect(wrapper.vm.probe.ok).toBe(false)
    expect(wrapper.vm.probe.message).toBe('目标不可达')
    wrapper.vm.onConnVisible(false)
  })

  it('行操作「测试连通」：SOCKS5 填目标后探测并提示结果', async () => {
    probeProxyForward.mockResolvedValue({ forwardId: 'f2', target: '10.1.2.3:445', rttMs: 8 })
    const wrapper = await mountPage()
    await wrapper.vm.quickProbe(socks5Row)
    await flushPromises()

    expect(wrapper.vm.$prompt).toHaveBeenCalled()
    expect(probeProxyForward).toHaveBeenCalledWith('proxy-b', 'f2', '10.1.2.3:445')
    const msg = wrapper.vm.$message.mock.calls[0][0]
    expect(msg.type).toBe('success')
    expect(msg.message).toContain('8 ms')
  })

  it('行操作「测试连通」：固定目标转发直接探测它自己的目标', async () => {
    probeProxyForward.mockResolvedValue({ forwardId: 'f1', target: '10.1.2.3:3389', rttMs: 5 })
    const wrapper = await mountPage()
    await wrapper.vm.quickProbe(portRow)
    await flushPromises()

    expect(wrapper.vm.$prompt).not.toHaveBeenCalled()
    expect(probeProxyForward).toHaveBeenCalledWith('proxy-a', 'f1', '10.1.2.3:3389')
    const msg = wrapper.vm.$message.mock.calls[0][0]
    expect(msg.type).toBe('success')
    expect(msg.message).toContain('5 ms')
  })

  it('旧代理节点拒绝固定目标探测时提示升级', async () => {
    probeProxyForward.mockRejectedValue(
      new Error('该转发不是 SOCKS5 转发（mode=port），无法经它探测动态目标')
    )
    const wrapper = await mountPage()
    await wrapper.vm.quickProbe(portRow)
    await flushPromises()

    const msg = wrapper.vm.$message.mock.calls[0][0]
    expect(msg.type).toBe('error')
    expect(msg.message).toContain('需升级代理节点')
  })

  it('面板内测试连通：固定目标转发忽略输入框、只探测自身目标', async () => {
    probeProxyForward.mockResolvedValue({ forwardId: 'f1', target: '10.1.2.3:3389', rttMs: 7 })
    const wrapper = await mountPage()
    await wrapper.vm.openConn(portRow)
    await wrapper.vm.runProbe('1.2.3.4:80')

    expect(probeProxyForward).toHaveBeenCalledWith('proxy-a', 'f1', '10.1.2.3:3389')
    expect(wrapper.vm.probe.ok).toBe(true)
    wrapper.vm.onConnVisible(false)
  })
})

describe('ProxyManage 状态诊断', () => {
  it('主机离线：结论为收不到任务，只调用只读接口', async () => {
    getHost.mockResolvedValue({ id: 'h1', online: false })
    const wrapper = await mountPage()
    await wrapper.vm.openDiagnose(portRow)
    await flushPromises()

    expect(getHost).toHaveBeenCalledWith('h1', 'listener-a')
    expect(getTaskLog).toHaveBeenCalledWith('h1', true)
    expect(wrapper.vm.diagResult.conclusion).toContain('主机已离线')
    expect(createProxyForward).not.toHaveBeenCalled()
    expect(getProxyClientKey).not.toHaveBeenCalled()
    expect(probeProxyForward).not.toHaveBeenCalled()
  })

  it('后门回报失败：展示回报内容', async () => {
    getTaskLog.mockResolvedValue([{ type: '0xB5', result: '端口转发参数错误：目标非法', time: 2, timeText: '12:00:02' }])
    const wrapper = await mountPage()
    await wrapper.vm.openDiagnose(portRow)
    expect(wrapper.vm.diagResult.level).toBe('error')
    expect(wrapper.vm.diagResult.conclusion).toContain('端口转发参数错误')
  })

  it('0xB5 已下发无结果：结论为后门尚未连回，并可跳主机任务日志', async () => {
    getTaskLog.mockResolvedValue([{ type: '0xB5', result: '', time: 3, timeText: '12:00:03' }])
    const wrapper = await mountPage()
    await wrapper.vm.openDiagnose(portRow)
    expect(wrapper.vm.diagResult.conclusion).toContain('后门尚未连回代理节点')
    wrapper.vm.onDiagAction('tasklog')
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith('/host/h1')
  })

  it('任务日志读取失败：不给确定性结论', async () => {
    getTaskLog.mockRejectedValue(new Error('节点不可用'))
    const wrapper = await mountPage()
    await wrapper.vm.openDiagnose(portRow)
    expect(wrapper.vm.diagResult.level).toBe('unknown')
    expect(wrapper.vm.diagResult.conclusion).toContain('缺少主机任务日志')
  })
})

describe('ProxyManage 节点级联与主机详情入口', () => {
  it('「高级」下拉里的节点级联按当前节点加载通道', async () => {
    const wrapper = await mountPage()
    wrapper.vm.onAdvanced('link')
    await flushPromises()
    expect(wrapper.vm.linkVisible).toBe(true)
    expect(listProxyUpstreamLinks).toHaveBeenCalledWith('proxy-a')
  })

  it('主机详情入口：预选主机打开弹窗并清掉 query', async () => {
    const wrapper = await mountPage(['proxy:danger'], { query: { create: '1', host: 'h1' } })
    expect(wrapper.vm.dialogVisible).toBe(true)
    expect(wrapper.vm.form.hostId).toBe('h1')
    expect(wrapper.vm.form.scenario).toBe('socks')
    expect(wrapper.vm.$router.replace).toHaveBeenCalledWith({ path: '/proxy' })
    expect(wrapper.vm.hostListener).toBe('listener-a')
    expect(wrapper.vm.$message.warning).not.toHaveBeenCalled()
  })

  it('主机详情入口：主机不在线时提示，仍可改选', async () => {
    const wrapper = await mountPage(['proxy:danger'], { query: { create: '1', host: 'h-offline' } })
    expect(wrapper.vm.dialogVisible).toBe(true)
    expect(wrapper.vm.$message.mock.calls.some((c) => c[0] && c[0].type === 'warning')).toBe(true)
    expect(wrapper.vm.$refs.hostPicker.hint).toContain('不在线')
  })
})
